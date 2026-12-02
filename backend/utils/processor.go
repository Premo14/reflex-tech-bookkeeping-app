package utils

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"
	"time"
)

// HashFile exports the hash function
func HashFile(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ProcessBankStatementImmediate moves a bank statement (.ofx/.qfx/.qbo/.csv/.xlsx) from inbox to
// processed and parses it immediately on the caller goroutine, bypassing the AI receipt queue.
func ProcessBankStatementImmediate(filePath string) (*StatementImportResult, error) {
	if db.DB == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	if !acquireInFlight(filePath) {
		return nil, nil
	}
	defer releaseInFlight(filePath)

	fileExt := strings.ToLower(filepath.Ext(filePath))
	if !constants.IsAllowedBankStatementExt(fileExt) {
		return nil, fmt.Errorf("file extension %s is not a bank statement", fileExt)
	}
	tempPath := filepath.Join(constants.GetProcessedPath(), fmt.Sprintf("%d%s", time.Now().UnixNano(), fileExt))
	if err := constants.SafeMove(filePath, tempPath); err != nil {
		return nil, err
	}
	_ = os.Chmod(tempPath, 0644)

	var res *StatementImportResult
	var parseErr error
	if fileExt == ".csv" || fileExt == ".xlsx" {
		res, parseErr = ParseCsvStatement(tempPath)
	} else {
		res, parseErr = ParseOfx(tempPath)
	}
	if parseErr != nil {
		_ = os.Remove(tempPath)
		return nil, parseErr
	}
	broadcastDataUpdated()
	return res, nil
}

// processFile routes incoming files from the inbox.
// it checks extensions, hashes to prevent duplicates, handles HEIC conversion,
// and routes bank statements to the parser or images to the DB.
func processFile(filePath string) error {
	// Guard against nil DB — if DB is unavailable, cannot process files
	if db.DB == nil {
		return fmt.Errorf("database connection is nil")
	}

	fileExt := strings.ToLower(filepath.Ext(filePath))

	// Is it supported?
	if !constants.IsAllowedReceiptExt(fileExt) && !constants.IsAllowedBankStatementExt(fileExt) {
		log.Printf("File '%s' with extension '%s' is not supported. Retaining in inbox without processing.", filepath.Base(filePath), fileExt)
		return fmt.Errorf("file extension %s not allowed", fileExt)
	}

	// If ext is bank statement, route to spreadsheet/OFX parser (.ofx/.qfx/.qbo/.csv/.xlsx)
	if constants.IsAllowedBankStatementExt(fileExt) {
		tempPath := filepath.Join(constants.GetProcessedPath(), fmt.Sprintf("%d%s", time.Now().UnixNano(), fileExt))
		if err := constants.SafeMove(filePath, tempPath); err != nil {
			return err
		}
		_ = os.Chmod(tempPath, 0644) // Restrict permissions (owner rw, world readable only)
		var parseErr error
		if fileExt == ".csv" || fileExt == ".xlsx" {
			_, parseErr = ParseCsvStatement(tempPath)
		} else {
			_, parseErr = ParseOfx(tempPath)
		}
		return parseErr
	}

	// Receipts need the local AI. While it is still downloading models / starting up, hold the
	// file in the inbox queue; it is drained automatically once the AI reports ready.
	if ShouldQueueForAI() {
		EnqueueForAI(filePath)
		cancelExtractingOnly(filePath)
		return ErrQueuedForAI
	}
	dequeueFromAI(filePath)
	defer dequeueFromAI(filePath)
	MarkExtracting(filePath, "")

	extractStatus := "error"
	extractMsg := "Extraction failed"
	defer func() {
		FinishExtracting(filePath, extractStatus, extractMsg)
	}()

	// Receipt path: normalize HEIC to PNG BEFORE hashing so duplicate detection matches browser uploads.
	finalExt := fileExt
	sourcePath := filePath
	var tempConvertedPNG string
	if fileExt == ".heic" {
		finalExt = ".png"
		tempConvertedPNG = filepath.Join(constants.GetProcessedPath(), fmt.Sprintf("tmp_heic_%d.png", time.Now().UnixNano()))
		if err := ConvertHeicToPng(filePath, tempConvertedPNG); err != nil {
			_ = os.Remove(tempConvertedPNG)
			extractMsg = fmt.Sprintf("HEIC conversion failed: %v", err)
			return err
		}
		sourcePath = tempConvertedPNG
	}

	// Compute SHA-256 of the final stored artifact bytes for deduplication.
	fileHash, err := HashFile(sourcePath)
	if err != nil {
		if tempConvertedPNG != "" {
			_ = os.Remove(tempConvertedPNG)
		}
		extractMsg = fmt.Sprintf("Failed to read file: %v", err)
		return err
	}

	// Check if hash already exists on an active (non-deleted) expense.
	database := db.DB
	if database == nil {
		if tempConvertedPNG != "" {
			_ = os.Remove(tempConvertedPNG)
		}
		return fmt.Errorf("database connection is nil")
	}
	var existing models.Receipt
	if err := database.Joins("JOIN expenses ON expenses.id = receipts.expense_id").
		Where("receipts.file_hash = ? AND expenses.deleted_at IS NULL AND COALESCE(expenses.review_status, '') != 'DELETED'", fileHash).
		First(&existing).Error; err == nil {
		// If existing record was a failed AI placeholder, purge it so fresh processing can proceed.
		isPlaceholder := false
		if existing.ExpenseID != nil {
			var oldExp models.Expense
			if errOld := database.First(&oldExp, *existing.ExpenseID).Error; errOld == nil {
				if oldExp.Amount.Cents == 0 && strings.Contains(oldExp.Description, "Receipt uploaded; AI extraction unavailable") {
					isPlaceholder = true
					log.Printf("Purging failed AI placeholder (Receipt=%d, Expense=%d) to allow fresh extraction.", existing.ID, oldExp.ID)
					_ = os.Remove(existing.DocumentURI)
					database.Delete(&existing)
					database.Delete(&oldExp)
				}
			}
		}

		if !isPlaceholder {
			if tempConvertedPNG != "" {
				_ = os.Remove(tempConvertedPNG)
			}
			_ = os.Remove(filePath)
			log.Printf("Duplicate file upload detected (hash: %s). Rejected.", fileHash)
			extractStatus = "duplicate"
			extractMsg = "Duplicate receipt skipped"
			return nil
		}
	}

	database = db.DB
	if database == nil {
		return fmt.Errorf("database connection is nil")
	}

	origName, docType, fileSize := consumeFileMeta(filePath)
	if origName == "" {
		origName = filepath.Base(filePath)
	}
	if docType == "" {
		docType = "RECEIPT"
	}
	if fileSize <= 0 {
		if st, sErr := os.Stat(sourcePath); sErr == nil {
			fileSize = st.Size()
		}
	}

	// Create Receipt record first to obtain its auto-increment ID for final naming.
	receipt := models.Receipt{
		DocumentURI:      "",
		FileExt:          finalExt,
		FileHash:         fileHash,
		OriginalFilename: origName,
		DocumentType:     docType,
		ExtractionStatus: "EXTRACTING",
		UploadedBy:       "Owner",
		FileSizeBytes:    fileSize,
	}
	if err := database.Create(&receipt).Error; err != nil {
		if tempConvertedPNG != "" {
			_ = os.Remove(tempConvertedPNG)
		}
		extractMsg = fmt.Sprintf("Failed to create receipt record: %v", err)
		return err
	}

	processedPath := filepath.Join(constants.GetProcessedPath(), fmt.Sprintf("%d%s", receipt.ID, finalExt))
	if tempConvertedPNG != "" {
		if err := constants.SafeMove(tempConvertedPNG, processedPath); err != nil {
			_ = os.Remove(tempConvertedPNG)
			db.DB.Delete(&receipt)
			extractMsg = fmt.Sprintf("Failed to store receipt: %v", err)
			return err
		}
		_ = os.Remove(filePath)
	} else {
		if err := constants.SafeMove(filePath, processedPath); err != nil {
			db.DB.Delete(&receipt)
			extractMsg = fmt.Sprintf("Failed to store receipt: %v", err)
			return err
		}
	}
	_ = os.Chmod(processedPath, 0644) // Restrict permissions (owner rw, world readable only)

	receipt.DocumentURI = processedPath
	if db.DB == nil {
		return fmt.Errorf("database connection is nil")
	}
	db.DB.Save(&receipt)

	if err := sendReceiptToScript(processedPath, &receipt); err != nil {
		log.Printf("sendReceiptToScript failed (%v). Creating fallback expense with ReviewStatus=PENDING for manual review.\n", err)
		receipt.ExtractionStatus = "FAILED"
		receipt.ConfidenceScore = 0
		fallbackExpense := models.Expense{
			Timestamp:        time.Time{},
			Vendor:           fmt.Sprintf("Receipt %d", receipt.ID),
			Description:      "Receipt uploaded; AI extraction unavailable. Please enter details manually.",
			Amount:           models.NewMoney(0),
			TaxAmount:        models.NewMoney(0),
			CurrencyCode:     "USD",
			Tender:           "card",
			ChartAccountID:   nil,
			IsManual:         false,
			AllocationStatus: "UNLINKED",
			ReviewStatus:     "PENDING",
		}
		if db.DB != nil {
			if createErr := db.DB.Create(&fallbackExpense).Error; createErr == nil {
				receipt.ExpenseID = &fallbackExpense.ID
				if db.DB != nil {
					db.DB.Save(&receipt)
				}
			}
		}
		extractStatus = "fallback"
		extractMsg = fmt.Sprintf("AI extraction failed (%v) — added to Action Required", err)
	} else {
		log.Println("Successfully processed and sent receipt to remote server")
		extractStatus = "success"
		extractMsg = "Extracted receipt"
		if receipt.ExpenseID != nil && db.DB != nil {
			var savedExp models.Expense
			if findErr := db.DB.First(&savedExp, *receipt.ExpenseID).Error; findErr == nil {
				switch {
				case savedExp.Vendor != "" && savedExp.Amount.Cents > 0:
					extractMsg = fmt.Sprintf("Extracted %s ($%.2f)", savedExp.Vendor, savedExp.Amount.Dollars())
				case savedExp.Vendor != "":
					extractMsg = fmt.Sprintf("Extracted %s (needs review)", savedExp.Vendor)
				case savedExp.Amount.Cents > 0:
					extractMsg = fmt.Sprintf("Extracted $%.2f (needs review)", savedExp.Amount.Dollars())
				}
			}
		}
	}

	return nil
}

// FetchActiveExpenseAccounts returns all active EXPENSE accounts sorted by code ascending.
func FetchActiveExpenseAccounts() ([]models.ChartAccount, error) {
	if db.DB == nil {
		return nil, fmt.Errorf("database connection is nil")
	}
	var accounts []models.ChartAccount
	if err := db.DB.Where("type = ? AND active = true", "EXPENSE").Order("code ASC").Find(&accounts).Error; err != nil {
		return nil, err
	}
	return accounts, nil
}

// BuildReceiptPrompt generates a dynamic LLM prompt with strict JSON schema rules
// and active Chart of Accounts expense categories.
func BuildReceiptPrompt(accounts []models.ChartAccount) string {
	var catStrings []string
	for _, acc := range accounts {
		catStrings = append(catStrings, fmt.Sprintf("%d:%s", acc.ID, acc.Name))
	}

	categoriesList := strings.Join(catStrings, ", ")
	if len(catStrings) == 0 {
		categoriesList = "none"
	}

	return fmt.Sprintf(`You are a receipt data extractor.
STRICT EXTRACTION RULES — follow exactly:
1. Return ONLY the JSON object below: same keys, same order, no extra keys, no explanation, no markdown.
2. Fill each field ONLY from text that is actually printed on this receipt. Do NOT guess, infer, estimate, or invent anything. The values shown are DEFAULTS meaning "unknown".
3. If you are not at least 95%% sure of a field, leave that field at its default. A default is always better than a wrong answer.
4. Never copy values from these instructions. Every value must come from the receipt itself.
Field rules:
- timestamp: the receipt's printed date/time in RFC3339 (e.g. 2026-07-15T14:30:00Z). Use T00:00:00Z if only a date is printed. Default "" if no date is clearly visible.
- vendor: the merchant/business name exactly as printed. Never a street address, city, phone number, URL or store number. Default "" if the name is not printed as text.
- description: a 3-6 word summary of what was bought, only from items actually listed. Default "".
- amount: the final grand total paid (including tax and tip; NOT subtotal, NOT change due, NOT cash tendered), positive number, no currency symbol. Default 0.
- taxAmount: total tax printed on the receipt. Default 0.
- currencyCode: 3-letter ISO code only if a currency is printed or unmistakable from the symbol/address. Default "USD".
- tender: one of CARD, CASH, CHECK, TRANSFER, PAYPAL, VENMO, ZELLE, OTHER, only if the payment method is printed. Default "".
- chartAccountId: the best matching integer ID from [%s] ONLY if the receipt clearly fits one category, otherwise null.

Return exactly this JSON, filled in from the receipt:
{
  "timestamp": "",
  "vendor": "",
  "description": "",
  "amount": 0,
  "taxAmount": 0,
  "currencyCode": "USD",
  "tender": "",
  "chartAccountId": null
}`, categoriesList)
}

// CleanAIJSON removes markdown fences and extra commentary, isolating the outer JSON object.
func CleanAIJSON(raw string) string {
	s := strings.TrimSpace(raw)
	// Strip markdown fences if present
	if strings.Contains(s, "```") {
		if idx := strings.Index(s, "```"); idx != -1 {
			remainder := s[idx+3:]
			if newline := strings.Index(remainder, "\n"); newline != -1 {
				remainder = remainder[newline+1:]
			}
			if endIdx := strings.Index(remainder, "```"); endIdx != -1 {
				s = strings.TrimSpace(remainder[:endIdx])
			} else {
				s = strings.TrimSpace(remainder)
			}
		}
	}

	// Isolate JSON object between outermost '{' and '}'
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start != -1 && end != -1 && end > start {
		s = s[start : end+1]
	}

	return strings.TrimSpace(s)
}

// ParseExtractedAmount converts any numeric or string amount value into a positive float64.
func ParseExtractedAmount(val interface{}) float64 {
	if val == nil {
		return 0
	}
	switch v := val.(type) {
	case float64:
		return math.Abs(v)
	case float32:
		return math.Abs(float64(v))
	case int:
		return math.Abs(float64(v))
	case int64:
		return math.Abs(float64(v))
	case string:
		clean := strings.TrimSpace(v)
		for _, sym := range []string{"$", "€", "£", ","} {
			clean = strings.ReplaceAll(clean, sym, "")
		}
		// Strip trailing or leading currency codes (e.g. "USD 10.00", "10.00 USD")
		upper := strings.ToUpper(clean)
		for _, code := range []string{"USD", "CAD", "EUR", "GBP", "AUD", "CHF", "MXN"} {
			if strings.HasPrefix(upper, code) {
				clean = strings.TrimSpace(clean[len(code):])
				upper = strings.ToUpper(clean)
			} else if strings.HasSuffix(upper, code) {
				clean = strings.TrimSpace(clean[:len(clean)-len(code)])
				upper = strings.ToUpper(clean)
			}
		}
		var f float64
		if _, err := fmt.Sscanf(clean, "%f", &f); err == nil {
			return math.Abs(f)
		}
	}
	return 0
}

// ParseExtractedTimestampStrict attempts multiple standard date and datetime formats,
// returning the parsed UTC time and whether parsing succeeded (false when empty or unparseable).
// Never fabricates time.Now() so missing receipt dates are visibly blank/flagged instead of
// silently recorded as today's date.
func ParseExtractedTimestampStrict(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}

	formats := []string{
		time.RFC3339,
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04Z",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
		"01/02/2006 15:04:05",
		"01/02/2006",
		"1/2/2006",
		"01/02/06 15:04:05",
		"01/02/06",
		"1/2/06",
		"2006/01/02",
		"01-02-2006",
		"1-2-2006",
		"Jan 2, 2006",
		"Jan 2 2006",
		"January 2, 2006",
		"02-Jan-2006",
		"2-Jan-2006",
	}

	for _, layout := range formats {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.UTC(), true
		}
	}

	log.Printf("Could not parse extracted timestamp '%s', leaving date unset (zero)\n", raw)
	return time.Time{}, false
}

// ParseExtractedTimestamp attempts multiple standard date and datetime formats.
// If unparseable or empty, it returns the zero time (0001-01-01) rather than fabricating today's date.
func ParseExtractedTimestamp(raw string) time.Time {
	t, _ := ParseExtractedTimestampStrict(raw)
	return t
}

// ParseExtractedChartAccountID parses chartAccountId from float64, int, or string representations.
// Float values are rounded (not truncated) to nearest integer before conversion, preventing
// e.g. 42.99 from silently becoming uint(42). Values with a fractional component > 0.5 are
// rounded up; values with < 0.5 are rounded down — consistent with JSON number expectations.
func ParseExtractedChartAccountID(val interface{}) *uint {
	if val == nil {
		return nil
	}
	switch v := val.(type) {
	case float64:
		rounded := int64(math.Round(v))
		if rounded > 0 {
			u := uint(rounded)
			return &u
		}
	case float32:
		rounded := int64(math.Round(float64(v)))
		if rounded > 0 {
			u := uint(rounded)
			return &u
		}
	case int:
		if v > 0 {
			u := uint(v)
			return &u
		}
	case int64:
		if v > 0 {
			u := uint(v)
			return &u
		}
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" || strings.EqualFold(trimmed, "null") {
			return nil
		}
		var u uint
		if _, err := fmt.Sscanf(trimmed, "%d", &u); err == nil && u > 0 {
			return &u
		}
	}
	return nil
}

// ValidateExtractedCategory verifies that the extracted chartAccountId exists, is active,
// and is an EXPENSE type account. If invalid or hallucinated, it logs a warning and returns nil.
func ValidateExtractedCategory(accountID *uint) *uint {
	if accountID == nil {
		return nil
	}
	// Guard against nil DB — if DB is unavailable, log and return nil (graceful degradation)
	if db.DB == nil {
		log.Printf("ValidateExtractedCategory: DB is nil, cannot validate account ID %d. Setting to uncategorized.\n", *accountID)
		return nil
	}
	var account models.ChartAccount
	if err := db.DB.First(&account, *accountID).Error; err != nil {
		log.Printf("AI auto-categorization suggested account ID %d, but account does not exist. Setting to uncategorized.\n", *accountID)
		return nil
	}
	if !account.Active {
		log.Printf("AI auto-categorization suggested account ID %d ('%s'), but account is deactivated/archived. Setting to uncategorized.\n", *accountID, account.Name)
		return nil
	}
	if account.Type != "EXPENSE" {
		log.Printf("AI auto-categorization suggested account ID %d ('%s') with type %s (expected EXPENSE). Setting to uncategorized.\n", *accountID, account.Name, account.Type)
		return nil
	}
	return accountID
}

// ResolveExtractedCategory looks up a chartAccountCode (e.g. "5050") or chartAccountId
// and verifies that the target account exists, is active, and has type EXPENSE.
func ResolveExtractedCategory(chartAccountID interface{}, chartAccountCode string) *uint {
	if id := ParseExtractedChartAccountID(chartAccountID); id != nil {
		if valid := ValidateExtractedCategory(id); valid != nil {
			return valid
		}
	}
	code := strings.TrimSpace(chartAccountCode)
	if code == "" || db.DB == nil {
		return nil
	}
	var account models.ChartAccount
	if err := db.DB.Where("code = ? AND active = true AND type = ?", code, "EXPENSE").First(&account).Error; err == nil {
		return &account.ID
	}
	return nil
}

type nonRetryableHTTPError struct {
	status int
	body   string
}

func (e nonRetryableHTTPError) Error() string {
	return fmt.Sprintf("AI script rejected upload with status %d: %s", e.status, e.body)
}

// coaCategoryPayload is the structured Chart of Accounts item sent to file-processor.
type coaCategoryPayload struct {
	ID          uint   `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

/*
sends the file path of the saved receipt to a CI/CD pipeline
*/
func sendReceiptToScript(filePath string, receipt *models.Receipt) error {
	scriptUrl := os.Getenv("FILE_PROCESSOR_URL")
	if scriptUrl == "" {
		scriptUrl = "http://file-processor:8081/process"
	}

	var bodyBuf bytes.Buffer
	var respBody []byte
	var err error
	maxRetries := 2

	// Fetch active EXPENSE categories once to send structured Chart of Accounts to file-processor
	var categoriesJSON []byte
	if accounts, fetchErr := FetchActiveExpenseAccounts(); fetchErr == nil && len(accounts) > 0 {
		cats := make([]coaCategoryPayload, 0, len(accounts))
		for _, a := range accounts {
			cats = append(cats, coaCategoryPayload{
				ID:          a.ID,
				Code:        a.Code,
				Name:        a.Name,
				Description: a.Description,
			})
		}
		categoriesJSON, _ = json.Marshal(cats)
	}

	// Use a custom HTTP client with 10-minute read timeout exceeding
	// file-processor's 5-minute ReadTimeout. This prevents slow CPU inference
	// from dropping the connection prematurely and spawning duplicate fallback expenses.
	httpClient := &http.Client{
		Timeout: 10 * time.Minute,
	}

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			log.Printf("Retrying AI receipt processing (attempt %d/%d) after error: %v", attempt, maxRetries, err)
			time.Sleep(3 * time.Second)
		}

		file, openErr := os.Open(filePath)
		if openErr != nil {
			return openErr
		}

		bodyBuf.Reset()
		w := multipart.NewWriter(&bodyBuf)

		if len(categoriesJSON) > 0 {
			catField, _ := w.CreateFormField("categories")
			catField.Write(categoriesJSON)
		}

		fileField, _ := w.CreateFormFile("document", filepath.Base(filePath))
		if _, err = io.Copy(fileField, file); err != nil {
			file.Close()
			w.Close()
			err = fmt.Errorf("failed to read file for upload: %w", err)
			continue
		}
		w.Close()
		file.Close()

		respBody, err = uploadWithTimeout(httpClient, scriptUrl, bodyBuf.Bytes(), w.FormDataContentType())
		if err == nil && len(respBody) > 0 {
			break
		}
		if err != nil {
			var nonRetry nonRetryableHTTPError
			if errors.As(err, &nonRetry) {
				return err
			}
		}
		if err == nil {
			err = fmt.Errorf("AI script returned empty response")
		}
	}

	if err != nil {
		return err
	}

	// Clean AI response body isolating JSON object
	rawBody := CleanAIJSON(string(respBody))

	// Unmarshal the JSON response into an intermediate struct
	var raw struct {
		Timestamp        string      `json:"timestamp"`
		Vendor           string      `json:"vendor"`
		Description      string      `json:"description"`
		Subtotal         interface{} `json:"subtotal"`
		Amount           interface{} `json:"amount"`
		TaxAmount        interface{} `json:"taxAmount"`
		TipAmount        interface{} `json:"tipAmount"`
		DiscountAmount   interface{} `json:"discountAmount"`
		CurrencyCode     string      `json:"currencyCode"`
		Tender           string      `json:"tender"`
		ChartAccountID   interface{} `json:"chartAccountId"`
		ChartAccountCode string      `json:"chartAccountCode"`
		LineItems        []struct {
			Description      string      `json:"description"`
			Quantity         float64     `json:"quantity"`
			UnitPrice        interface{} `json:"unitPrice"`
			Amount           interface{} `json:"amount"`
			IsTaxExempt      bool        `json:"isTaxExempt"`
			IsPersonal       bool        `json:"isPersonal"`
			IsUnknownItem    bool        `json:"isUnknownItem"`
			ChartAccountID   interface{} `json:"chartAccountId"`
			ChartAccountCode string      `json:"chartAccountCode"`
		} `json:"lineItems"`
		Warnings []string `json:"warnings"`
	}
	err = json.Unmarshal([]byte(rawBody), &raw)
	if err != nil {
		return fmt.Errorf("failed to parse JSON from AI: %w (raw response: %s)", err, rawBody)
	}

	finalAmount := ParseExtractedAmount(raw.Amount)
	subtotalAmount := ParseExtractedAmount(raw.Subtotal)
	taxAmount := ParseExtractedAmount(raw.TaxAmount)
	tipAmount := ParseExtractedAmount(raw.TipAmount)
	discountAmount := ParseExtractedAmount(raw.DiscountAmount)
	parsedTime, dateValid := ParseExtractedTimestampStrict(raw.Timestamp)

	batchGroupID := consumeFileBatchGroup(filePath)

	// Build extracted ExpenseLineItems
	var extractedLines []models.ExpenseLineItem
	for idx, li := range raw.LineItems {
		lineAmt := ParseExtractedAmount(li.Amount)
		unitAmt := ParseExtractedAmount(li.UnitPrice)
		if unitAmt == 0 {
			unitAmt = lineAmt
		}
		qty := li.Quantity
		if qty <= 0 {
			qty = 1
		}
		lineDesc := strings.TrimSpace(li.Description)
		if lineDesc == "" {
			lineDesc = "Unknown Item"
		}
		isUnk := li.IsUnknownItem || IsUnknownItemDescription(lineDesc)
		var lineCatID *uint
		if !isUnk {
			lineCatID = ResolveExtractedCategory(li.ChartAccountID, li.ChartAccountCode)
		}
		extractedLines = append(extractedLines, models.ExpenseLineItem{
			LineOrder:      idx,
			Description:    lineDesc,
			RawDescription: lineDesc,
			Quantity:       qty,
			UnitPrice:      models.NewMoney(unitAmt),
			Amount:         models.NewMoney(lineAmt),
			IsTaxExempt:    li.IsTaxExempt,
			IsPersonal:     li.IsPersonal,
			IsUnknownItem:  isUnk,
			ChartAccountID: lineCatID,
		})
	}

	// Check if this photo belongs to an existing Multi-Photo Receipt Batch
	if batchGroupID != "" && db.DB != nil {
		var existingBatchExp models.Expense
		if errBatch := db.DB.Preload("LineItems").Where("batch_group_id = ? AND COALESCE(review_status, '') != 'DELETED'", batchGroupID).First(&existingBatchExp).Error; errBatch == nil {
			stitchMultiPhotoIntoExpense(&existingBatchExp, strings.TrimSpace(raw.Vendor), parsedTime, dateValid, subtotalAmount, finalAmount, taxAmount, tipAmount, discountAmount, raw.Tender, extractedLines)
			sys := LoadSystemAccountIDs(db.DB)
			RecalculateExpenseLineAllocations(&existingBatchExp, sys.OwnerDrawID)
			ApplyBankRulesToExpense(&existingBatchExp, db.DB)
			RecalculateExpenseLineAllocations(&existingBatchExp, sys.OwnerDrawID)
			db.DB.Where("expense_id = ?", existingBatchExp.ID).Delete(&models.ExpenseLineItem{})
			for i := range existingBatchExp.LineItems {
				existingBatchExp.LineItems[i].ID = 0
				existingBatchExp.LineItems[i].ExpenseID = existingBatchExp.ID
			}
			db.DB.Save(&existingBatchExp)
			receipt.ExpenseID = &existingBatchExp.ID
			db.DB.Save(receipt)
			_ = SyncExpenseJournalEntry(db.DB, existingBatchExp.ID)
			go RunReconciliation()
			return nil
		}
	}

	// Flag expenses with missing/unparseable dates, zero amounts, or unresolved arithmetic mismatches
	// so they aren't silently booked and the user sees clearly why manual review is needed.
	warningFlags := []string{}
	if finalAmount == 0 && batchGroupID == "" {
		warningFlags = append(warningFlags, "[MISSING AMOUNT - AI could not read receipt total]")
	}
	if !dateValid && batchGroupID == "" {
		warningFlags = append(warningFlags, "[MISSING DATE - AI could not read receipt date]")
	}

	noteWarnings := []string{}
	for _, w := range raw.Warnings {
		w = strings.TrimSpace(w)
		if strings.HasPrefix(w, "[TOTALS MISMATCH") || strings.HasPrefix(w, "[LINE ITEMS INCOMPLETE") {
			cleanWarn := strings.TrimSuffix(strings.TrimPrefix(w, "["), "]")
			noteWarnings = append(noteWarnings, cleanWarn)
		}
	}

	reviewStatus := "APPROVED"
	if IsDateInClosedPeriod(parsedTime) {
		log.Printf("Extracted date (%s) falls within a closed period. Flagging for review.\n", parsedTime)
		reviewStatus = "PENDING"
	}
	if len(warningFlags) > 0 {
		reviewStatus = "PENDING"
	}

	validatedAccountID := ResolveExtractedCategory(raw.ChartAccountID, raw.ChartAccountCode)
	for i := range extractedLines {
		if extractedLines[i].ChartAccountID == nil && !extractedLines[i].IsUnknownItem && validatedAccountID != nil {
			extractedLines[i].ChartAccountID = validatedAccountID
		}
	}

	currCode := strings.ToUpper(strings.TrimSpace(raw.CurrencyCode))
	if currCode == "" {
		currCode = "USD"
	}

	normTender := NormalizeTender(raw.Tender)
	initialAllocation := "UNLINKED"
	if IsCashTender(normTender) && len(warningFlags) == 0 {
		initialAllocation = "BALANCED"
	}

	desc := strings.TrimSpace(raw.Description)
	if len(warningFlags) > 0 {
		desc = strings.TrimSpace(desc + " " + strings.Join(warningFlags, "; "))
	}

	newExpense := models.Expense{
		Timestamp:        parsedTime,
		Vendor:           strings.TrimSpace(raw.Vendor),
		RawVendor:        strings.TrimSpace(raw.Vendor),
		Description:      desc,
		Notes:            strings.Join(noteWarnings, "; "),
		Subtotal:         models.NewMoney(subtotalAmount),
		Amount:           models.NewMoney(finalAmount),
		TaxAmount:        models.NewMoney(taxAmount),
		TipAmount:        models.NewMoney(tipAmount),
		DiscountAmount:   models.NewMoney(discountAmount),
		AmountPaid:       models.NewMoney(finalAmount),
		PaymentStatus:    "PAID",
		CurrencyCode:     currCode,
		Tender:           normTender,
		ChartAccountID:   validatedAccountID,
		LineItems:        extractedLines,
		BatchGroupID:     batchGroupID,
		IsManual:         false,
		AllocationStatus: initialAllocation,
		ReviewStatus:     reviewStatus,
	}

	var ownerDrawID uint
	if db.DB != nil {
		sys := LoadSystemAccountIDs(db.DB)
		ownerDrawID = sys.OwnerDrawID
	}
	RecalculateExpenseLineAllocations(&newExpense, ownerDrawID)

	// Auto-evaluate bank rules against extracted receipt payee, description & amount
	ApplyBankRulesToExpense(&newExpense, db.DB)
	RecalculateExpenseLineAllocations(&newExpense, ownerDrawID)

	if db.DB == nil {
		return nil
	}

	if !db.DB.Migrator().HasTable(&models.ExpenseLineItem{}) {
		_ = db.DB.AutoMigrate(&models.ExpenseLineItem{})
	}

	// Save the brand new Expense (and its child LineItems) to the database
	if err := db.DB.Create(&newExpense).Error; err != nil {
		log.Println("Failed to save expense to DB:", err)
		return err
	}

	// Link the Receipt just uploaded to this new Expense and persist raw AI payload + confidence
	receipt.ExpenseID = &newExpense.ID
	receipt.RawExtractedJSON = rawBody
	var confScore float64
	if strings.TrimSpace(raw.Vendor) != "" {
		confScore += 0.25
	}
	if dateValid {
		confScore += 0.25
	}
	if finalAmount > 0 {
		confScore += 0.25
	}
	if validatedAccountID != nil || len(extractedLines) > 0 {
		confScore += 0.25
	}
	receipt.ConfidenceScore = confScore
	receipt.ExtractionStatus = "NEEDS_REVIEW"
	db.DB.Save(receipt)

	_ = SyncExpenseJournalEntry(db.DB, newExpense.ID)

	log.Printf(" Successfully extracted & saved Expense: ID=%d Vendor='%s', Amount=%.2f, Lines=%d\n",
		newExpense.ID, newExpense.Vendor, newExpense.Amount.Dollars(), len(newExpense.LineItems))

	go RunReconciliation()

	return nil
}

type uploadedFileMeta struct {
	OriginalFilename string
	DocumentType     string
	FileSizeBytes    int64
}

var batchGroupByFile syncMapString
var metaByFile = make(map[string]uploadedFileMeta)

type syncMapString struct {
	m map[string]string
}

// RegisterFileMeta records the original upload filename, document type, and byte size before queueing.
func RegisterFileMeta(filePath, origName, docType string, sizeBytes int64) {
	if filePath == "" {
		return
	}
	inFlightMu.Lock()
	defer inFlightMu.Unlock()
	metaByFile[filePath] = uploadedFileMeta{
		OriginalFilename: origName,
		DocumentType:     docType,
		FileSizeBytes:    sizeBytes,
	}
}

func consumeFileMeta(filePath string) (string, string, int64) {
	inFlightMu.Lock()
	defer inFlightMu.Unlock()
	m, ok := metaByFile[filePath]
	if !ok {
		return "", "", 0
	}
	delete(metaByFile, filePath)
	return m.OriginalFilename, m.DocumentType, m.FileSizeBytes
}

// RegisterFileBatchGroup associates an inbox file path with a multi-photo receipt batchGroupId.
func RegisterFileBatchGroup(filePath, batchGroupID string) {
	batchGroupID = strings.TrimSpace(batchGroupID)
	if filePath == "" || batchGroupID == "" {
		return
	}
	inFlightMu.Lock()
	defer inFlightMu.Unlock()
	if batchGroupByFile.m == nil {
		batchGroupByFile.m = make(map[string]string)
	}
	batchGroupByFile.m[filePath] = batchGroupID
}

func consumeFileBatchGroup(filePath string) string {
	inFlightMu.Lock()
	defer inFlightMu.Unlock()
	if batchGroupByFile.m == nil {
		return ""
	}
	id := batchGroupByFile.m[filePath]
	delete(batchGroupByFile.m, filePath)
	return id
}

// StitchMultiPhotoExpense merges a subsequent photo's extracted header/footer/line items into an existing parent Expense,
// deduplicating any overlapping seam items between the bottom of the previous photo and top of the new photo.
func stitchMultiPhotoIntoExpense(
	exp *models.Expense,
	newVendor string,
	newTime time.Time,
	newDateValid bool,
	newSubtotal, newTotal, newTax, newTip, newDiscount float64,
	newTender string,
	newLines []models.ExpenseLineItem,
) {
	if exp == nil {
		return
	}
	if strings.TrimSpace(exp.Vendor) == "" && newVendor != "" {
		exp.Vendor = newVendor
	}
	if (exp.Timestamp.IsZero() || exp.Timestamp.Year() <= 1) && newDateValid {
		exp.Timestamp = newTime
	}
	if normT := NormalizeTender(newTender); normT != "" && (exp.Tender == "" || exp.Tender == "other") {
		exp.Tender = normT
	}
	if newTotal > exp.Amount.Dollars() {
		exp.Amount = models.NewMoney(newTotal)
		exp.AmountPaid = exp.Amount
	}
	if newSubtotal > exp.Subtotal.Dollars() {
		exp.Subtotal = models.NewMoney(newSubtotal)
	}
	if newTax > exp.TaxAmount.Dollars() {
		exp.TaxAmount = models.NewMoney(newTax)
	}
	if newTip > exp.TipAmount.Dollars() {
		exp.TipAmount = models.NewMoney(newTip)
	}
	if newDiscount > exp.DiscountAmount.Dollars() {
		exp.DiscountAmount = models.NewMoney(newDiscount)
	}

	// Remove any placeholder "Unknown Item (Unitemized Receipt Balance)" from previous partial photo before stitching
	filteredExisting := make([]models.ExpenseLineItem, 0, len(exp.LineItems))
	for _, li := range exp.LineItems {
		if li.Description == "Unknown Item (Unitemized Receipt Balance)" || (len(exp.LineItems) == 1 && li.Description == "Unknown Item" && li.Amount.Cents == 0) {
			continue
		}
		filteredExisting = append(filteredExisting, li)
	}

	// Seam-overlap deduplication: compare suffix of filteredExisting (up to 3 items) with prefix of newLines
	overlapLen := 0
	maxK := 3
	if len(filteredExisting) < maxK {
		maxK = len(filteredExisting)
	}
	if len(newLines) < maxK {
		maxK = len(newLines)
	}
	for k := maxK; k >= 1; k-- {
		match := true
		for j := 0; j < k; j++ {
			a := filteredExisting[len(filteredExisting)-k+j]
			b := newLines[j]
			if !strings.EqualFold(strings.TrimSpace(a.Description), strings.TrimSpace(b.Description)) || a.Amount.Cents != b.Amount.Cents {
				match = false
				break
			}
		}
		if match {
			overlapLen = k
			break
		}
	}

	stitched := append(filteredExisting, newLines[overlapLen:]...)
	for i := range stitched {
		stitched[i].LineOrder = i
	}
	exp.LineItems = stitched

	// Rebuild concise summary description from stitched items
	var names []string
	for _, li := range exp.LineItems {
		if len(names) < 3 && !li.IsUnknownItem && li.Description != "" {
			names = append(names, li.Description)
		}
	}
	if len(names) > 0 {
		if len(exp.LineItems) > len(names) {
			exp.Description = fmt.Sprintf("%s + %d more items", strings.Join(names, ", "), len(exp.LineItems)-len(names))
		} else {
			exp.Description = strings.Join(names, ", ")
		}
	}
}

// ExtractAndStitchReceiptIntoExpense runs AI extraction on a newly attached Receipt file and merges
// its line items and totals into the existing target Expense.
func ExtractAndStitchReceiptIntoExpense(filePath string, receipt *models.Receipt, targetExpense *models.Expense) error {
	if db.DB == nil || targetExpense == nil || receipt == nil {
		return nil
	}
	groupID := targetExpense.BatchGroupID
	if groupID == "" {
		groupID = fmt.Sprintf("BATCH-EXP-%d", targetExpense.ID)
		targetExpense.BatchGroupID = groupID
		db.DB.Model(&models.Expense{}).Where("id = ?", targetExpense.ID).Update("batch_group_id", groupID)
	}
	RegisterFileBatchGroup(filePath, groupID)
	return sendReceiptToScript(filePath, receipt)
}

// uploadWithTimeout sends a multipart POST request with the given timeout,
// returning the response body as bytes or an error.
func uploadWithTimeout(client *http.Client, url string, body []byte, contentType string) ([]byte, error) {
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode >= http.StatusBadRequest && resp.StatusCode < http.StatusInternalServerError && resp.StatusCode != http.StatusTooManyRequests {
			return nil, nonRetryableHTTPError{status: resp.StatusCode, body: string(bodyBytes)}
		}
		return nil, fmt.Errorf("AI script failed with status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	return bodyBytes, nil
}
