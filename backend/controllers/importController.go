package controllers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/middleware"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxImportFileBytes int64 = 20 * 1024 * 1024

type bankStatementMapping struct {
	DateColumn        string `json:"dateColumn"`
	DescriptionColumn string `json:"descriptionColumn"`
	AmountColumn      string `json:"amountColumn"`
	DebitColumn       string `json:"debitColumn"`
	CreditColumn      string `json:"creditColumn"`
	MemoColumn        string `json:"memoColumn"`
	FitIdColumn       string `json:"fitIdColumn"`
	DateFormat        string `json:"dateFormat"`
	InvertSign        bool   `json:"invertSign"`
	SkipHeaderRows    int    `json:"skipHeaderRows"`
}

type coaMapping struct {
	Code           string `json:"code"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	SubType        string `json:"subType"`
	ParentCode     string `json:"parentCode"`
	Description    string `json:"description"`
	ScheduleCLine  string `json:"scheduleCLine"`
	SkipHeaderRows int    `json:"skipHeaderRows"`
}

type trialBalanceMapping struct {
	AccountCode    string `json:"accountCode"`
	AccountName    string `json:"accountName"`
	Debit          string `json:"debit"`
	Credit         string `json:"credit"`
	Balance        string `json:"balance"`
	SkipHeaderRows int    `json:"skipHeaderRows"`
}

type counterpartyMapping struct {
	Name                 string `json:"name"`
	LegalName            string `json:"legalName"`
	CompanyName          string `json:"companyName"`
	Email                string `json:"email"`
	Phone                string `json:"phone"`
	Address              string `json:"address"`
	BillingAddress       string `json:"billingAddress"`
	ShippingAddress      string `json:"shippingAddress"`
	DefaultTerms         string `json:"defaultTerms"`
	Is1099Eligible       string `json:"is1099Eligible"`
	EntityClassification string `json:"entityClassification"`
	W9Status             string `json:"w9Status"`
	TINLast4             string `json:"tinLast4"`
	IsTaxExempt          string `json:"isTaxExempt"`
	TaxExemptionNotes    string `json:"taxExemptionNotes"`
	Notes                string `json:"notes"`
	SkipHeaderRows       int    `json:"skipHeaderRows"`
}

func readUploadedSpreadsheet(c fiber.Ctx, skipHeaderRows int) ([][]string, []byte, string, string, error) {
	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		return nil, nil, "", "", fmt.Errorf("missing required multipart spreadsheet file")
	}
	if fh.Size > maxImportFileBytes {
		return nil, nil, "", "", fmt.Errorf("file exceeds 20MB maximum import limit")
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	if ext != ".csv" && ext != ".xlsx" {
		return nil, nil, "", "", fmt.Errorf("unsupported file format %q (expected .csv or .xlsx)", ext)
	}
	f, err := fh.Open()
	if err != nil {
		return nil, nil, "", "", fmt.Errorf("failed to open uploaded file: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxImportFileBytes+1))
	if err != nil {
		return nil, nil, "", "", fmt.Errorf("failed to read uploaded file: %w", err)
	}
	if int64(len(raw)) > maxImportFileBytes {
		return nil, nil, "", "", fmt.Errorf("file exceeds 20MB maximum import limit")
	}

	rows, err := utils.ReadSpreadsheetRowsFromBytes(raw, ext)
	if err != nil {
		return nil, nil, "", "", err
	}
	if skipHeaderRows > 0 {
		if skipHeaderRows >= len(rows) {
			return nil, nil, "", "", fmt.Errorf("skipHeaderRows (%d) exceeds row count (%d)", skipHeaderRows, len(rows))
		}
		rows = rows[skipHeaderRows:]
	}
	if len(rows) == 0 {
		return nil, nil, "", "", fmt.Errorf("spreadsheet contains no rows")
	}
	return rows, raw, ext, fh.Filename, nil
}

func sampleSpreadsheetRows(rows [][]string, limit int) [][]string {
	if len(rows) <= 1 {
		return [][]string{}
	}
	end := len(rows)
	if end > limit+1 {
		end = limit + 1
	}
	return rows[1:end]
}

func cellAt(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func guessHeaderByAliases(headers []string, aliases ...string) string {
	for _, alias := range aliases {
		for _, h := range headers {
			clean := strings.TrimSpace(h)
			if strings.EqualFold(clean, alias) {
				return clean
			}
		}
	}
	for _, alias := range aliases {
		for _, h := range headers {
			clean := strings.TrimSpace(h)
			if strings.Contains(strings.ToLower(clean), strings.ToLower(alias)) {
				return clean
			}
		}
	}
	return ""
}

func guessBankMapping(headers []string, profile *models.CsvMappingProfile) bankStatementMapping {
	if profile != nil {
		return bankStatementMapping{
			DateColumn:        profile.DateColumn,
			DescriptionColumn: profile.DescriptionColumn,
			AmountColumn:      profile.AmountColumn,
			DebitColumn:       profile.DebitColumn,
			CreditColumn:      profile.CreditColumn,
			MemoColumn:        profile.MemoColumn,
			FitIdColumn:       profile.FitIdColumn,
			DateFormat:        profile.DateFormat,
			InvertSign:        profile.InvertSign,
			SkipHeaderRows:    profile.SkipHeaderRows,
		}
	}
	return bankStatementMapping{
		DateColumn:        guessHeaderByAliases(headers, "date", "posted date", "transaction date", "postingdt"),
		DescriptionColumn: guessHeaderByAliases(headers, "description", "payee", "merchant", "narrative", "name", "details"),
		AmountColumn:      guessHeaderByAliases(headers, "amount", "net amount", "total"),
		DebitColumn:       guessHeaderByAliases(headers, "debit", "withdrawal", "spent"),
		CreditColumn:      guessHeaderByAliases(headers, "credit", "deposit", "received"),
		MemoColumn:        guessHeaderByAliases(headers, "memo", "note", "notes"),
		FitIdColumn:       guessHeaderByAliases(headers, "fitid", "reference", "transaction id", "ref"),
	}
}

// GetCsvMappingProfiles lists saved bank spreadsheet column-mapping profiles.
func GetCsvMappingProfiles(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	var profiles []models.CsvMappingProfile
	if err := db.DB.Order("updated_at DESC, id DESC").Find(&profiles).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to load mapping profiles"})
	}
	return c.JSON(fiber.Map{"profiles": profiles})
}

// SaveCsvMappingProfile creates or updates a saved CsvMappingProfile.
func SaveCsvMappingProfile(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	var input models.CsvMappingProfile
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid JSON payload"})
	}
	input.Name = strings.TrimSpace(input.Name)
	input.DateColumn = strings.TrimSpace(input.DateColumn)
	input.DescriptionColumn = strings.TrimSpace(input.DescriptionColumn)
	if input.Name == "" || input.DateColumn == "" || input.DescriptionColumn == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name, dateColumn, and descriptionColumn are required"})
	}
	if input.ID != 0 {
		var existing models.CsvMappingProfile
		if err := db.DB.First(&existing, input.ID).Error; err == nil {
			if err := db.DB.Model(&existing).Select("*").Omit("id", "created_at").Updates(&input).Error; err != nil {
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
			}
			_ = db.DB.First(&existing, input.ID).Error
			return c.JSON(existing)
		}
	}
	if err := db.DB.Create(&input).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
		ctx.EntityID = strconv.FormatUint(uint64(input.ID), 10)
		ctx.Summary = fmt.Sprintf("Saved CSV mapping profile %q", input.Name)
	})
	return c.Status(fiber.StatusCreated).JSON(input)
}

// DeleteCsvMappingProfile removes a saved CsvMappingProfile by ID.
func DeleteCsvMappingProfile(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid profile ID"})
	}
	res := db.DB.Delete(&models.CsvMappingProfile{}, id)
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": res.Error.Error()})
	}
	if res.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "mapping profile not found"})
	}
	return c.JSON(fiber.Map{"status": "deleted", "id": id})
}

type parsedBankPreviewRow struct {
	RowNumber   int          `json:"rowNumber"`
	Date        string       `json:"date"`
	Description string       `json:"description"`
	Amount      models.Money `json:"amount"`
	AmountCents int64        `json:"amountCents"`
	Memo        string       `json:"memo"`
	FitID       string       `json:"fitId"`
	Valid       bool         `json:"valid"`
	Error       string       `json:"error,omitempty"`
}

func parseBankStatementRowsWithMapping(
	rows [][]string,
	m bankStatementMapping,
	acctRef uint,
) ([]models.BankTransaction, []parsedBankPreviewRow, []string) {
	headers := rows[0]
	dateCol := utils.FindColIndex(headers, m.DateColumn)
	descCol := utils.FindColIndex(headers, m.DescriptionColumn)
	amtCol := utils.FindColIndex(headers, m.AmountColumn)
	debitCol := utils.FindColIndex(headers, m.DebitColumn)
	creditCol := utils.FindColIndex(headers, m.CreditColumn)
	memoCol := utils.FindColIndex(headers, m.MemoColumn)
	fitCol := utils.FindColIndex(headers, m.FitIdColumn)

	var errs []string
	if dateCol == -1 {
		errs = append(errs, "Date column mapping is required")
	}
	if descCol == -1 {
		errs = append(errs, "Description column mapping is required")
	}
	if amtCol == -1 && debitCol == -1 && creditCol == -1 {
		errs = append(errs, "Map either Amount column or Debit/Credit columns")
	}
	if len(errs) > 0 {
		return nil, nil, errs
	}

	var txs []models.BankTransaction
	var previewRows []parsedBankPreviewRow
	sameDayOccurrences := make(map[string]int)

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		dateStr := cellAt(row, dateCol)
		desc := cellAt(row, descCol)
		memo := cellAt(row, memoCol)
		if dateStr == "" && desc == "" && cellAt(row, amtCol) == "" && cellAt(row, debitCol) == "" && cellAt(row, creditCol) == "" {
			continue
		}

		pr := parsedBankPreviewRow{
			RowNumber:   rIdx + 1,
			Date:        dateStr,
			Description: desc,
			Memo:        memo,
		}

		txDate, dErr := utils.ParseFlexibleDate(dateStr, m.DateFormat)
		if dErr != nil {
			pr.Error = dErr.Error()
			errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, pr.Error))
			previewRows = append(previewRows, pr)
			continue
		}
		if desc == "" {
			if memo != "" {
				desc = memo
			} else {
				pr.Error = "missing description"
				errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, pr.Error))
				previewRows = append(previewRows, pr)
				continue
			}
		}

		var amountCents int64
		if amtCol != -1 {
			cVal, aErr := utils.ParseDecimalCents(cellAt(row, amtCol))
			if aErr != nil {
				pr.Error = aErr.Error()
				errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, pr.Error))
				previewRows = append(previewRows, pr)
				continue
			}
			amountCents = cVal
		} else {
			var debCents, credCents int64
			if debitCol != -1 && cellAt(row, debitCol) != "" {
				cVal, aErr := utils.ParseDecimalCents(cellAt(row, debitCol))
				if aErr != nil {
					pr.Error = aErr.Error()
					errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, pr.Error))
					previewRows = append(previewRows, pr)
					continue
				}
				debCents = cVal
			}
			if creditCol != -1 && cellAt(row, creditCol) != "" {
				cVal, aErr := utils.ParseDecimalCents(cellAt(row, creditCol))
				if aErr != nil {
					pr.Error = aErr.Error()
					errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, pr.Error))
					previewRows = append(previewRows, pr)
					continue
				}
				credCents = cVal
			}
			if debCents != 0 {
				if debCents < 0 {
					amountCents = debCents
				} else {
					amountCents = -debCents
				}
			} else if credCents != 0 {
				if credCents < 0 {
					amountCents = -credCents
				} else {
					amountCents = credCents
				}
			}
		}

		if amountCents == 0 {
			pr.Error = "zero amount"
			errs = append(errs, fmt.Sprintf("Row %d: zero amount", rIdx+1))
			previewRows = append(previewRows, pr)
			continue
		}
		if m.InvertSign {
			amountCents = -amountCents
		}

		fitID := cellAt(row, fitCol)
		if fitID == "" {
			absCents := amountCents
			if absCents < 0 {
				absCents = -absCents
			}
			dupKey := fmt.Sprintf("%s|%s|%d", txDate.Format("2006-01-02"), strings.ToUpper(strings.TrimSpace(desc)), absCents)
			sameDayOccurrences[dupKey]++
			fitID = utils.GenerateCSVFitIDCents(txDate, desc, amountCents, sameDayOccurrences[dupKey], acctRef)
		}

		txType := "DEBIT"
		if amountCents > 0 {
			txType = "DEP"
		}
		pr.Date = txDate.Format("2006-01-02")
		pr.Description = desc
		pr.Amount = models.Money{Cents: amountCents}
		pr.AmountCents = amountCents
		pr.FitID = fitID
		pr.Valid = true
		previewRows = append(previewRows, pr)

		notes := ""
		if memo != "" && !strings.EqualFold(memo, desc) {
			notes = memo
		}
		txs = append(txs, models.BankTransaction{
			Date:            txDate,
			Description:     desc,
			RawDescription:  desc,
			Amount:          models.Money{Cents: amountCents},
			TransactionType: txType,
			FITID:           fitID,
			Notes:           notes,
		})
	}
	return txs, previewRows, errs
}

// PreviewMappedBankImport previews mapped bank statement rows and matches saved profiles.
func PreviewMappedBankImport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	var m bankStatementMapping
	if rawMap := strings.TrimSpace(c.FormValue("mappingJson")); rawMap != "" {
		if err := json.Unmarshal([]byte(rawMap), &m); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid mappingJson"})
		}
	}
	rows, _, _, _, err := readUploadedSpreadsheet(c, m.SkipHeaderRows)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	matchedProfile, matchedRowIdx := utils.LookupMatchingCsvProfile(db.DB, rows)
	if matchedProfile != nil && matchedRowIdx > 0 && matchedRowIdx < len(rows) && strings.TrimSpace(c.FormValue("mappingJson")) == "" {
		rows = rows[matchedRowIdx:]
	}
	headers := rows[0]
	if m.DateColumn == "" && m.DescriptionColumn == "" {
		m = guessBankMapping(headers, matchedProfile)
	}

	var acctID uint
	if acctStr := strings.TrimSpace(c.FormValue("chartAccountId")); acctStr != "" {
		if parsedID, pErr := strconv.ParseUint(acctStr, 10, 64); pErr == nil {
			acctID = uint(parsedID)
		}
	}

	txs, previewRows, errs := parseBankStatementRowsWithMapping(rows, m, acctID)
	capped := previewRows
	if len(capped) > 25 {
		capped = capped[:25]
	}
	errorCount := len(previewRows) - len(txs)
	if errorCount < 0 {
		errorCount = len(errs)
	}
	return c.JSON(fiber.Map{
		"headers":        headers,
		"sampleRows":     sampleSpreadsheetRows(rows, 8),
		"autoMapping":    m,
		"mappedRows":     capped,
		"validCount":     len(txs),
		"errorCount":     errorCount,
		"errors":         errs,
		"matchedProfile": matchedProfile,
	})
}

// CommitMappedBankImport imports a mapped bank statement and optionally saves the mapping profile.
func CommitMappedBankImport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	var m bankStatementMapping
	if rawMap := strings.TrimSpace(c.FormValue("mappingJson")); rawMap != "" {
		if err := json.Unmarshal([]byte(rawMap), &m); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid mappingJson"})
		}
	}
	acctStr := strings.TrimSpace(c.FormValue("chartAccountId"))
	acctParsed, err := strconv.ParseUint(acctStr, 10, 64)
	if err != nil || acctParsed == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "valid chartAccountId is required"})
	}
	var targetAcct models.ChartAccount
	if err := db.DB.Where("id = ? AND active = ?", uint(acctParsed), true).First(&targetAcct).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "target bank chart account not found or inactive"})
	}

	rows, rawBytes, ext, origName, err := readUploadedSpreadsheet(c, m.SkipHeaderRows)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if len(rows) < 2 {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": "spreadsheet has no data rows"})
	}

	txs, _, parseErrs := parseBankStatementRowsWithMapping(rows, m, targetAcct.ID)
	if len(txs) == 0 {
		msg := "no valid transactions found"
		if len(parseErrs) > 0 {
			msg = parseErrs[0]
		}
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": msg, "errors": parseErrs})
	}

	acctIDCopy := targetAcct.ID
	var minDate, maxDate time.Time
	for _, t := range txs {
		if minDate.IsZero() || t.Date.Before(minDate) {
			minDate = t.Date
		}
		if maxDate.IsZero() || t.Date.After(maxDate) {
			maxDate = t.Date
		}
	}

	_ = os.MkdirAll(constants.GetProcessedPath(), 0755)
	savedPath := filepath.Join(constants.GetProcessedPath(), fmt.Sprintf("mapped-%d%s", time.Now().UTC().UnixNano(), ext))
	if wErr := os.WriteFile(savedPath, rawBytes, 0644); wErr != nil {
		savedPath = origName
	}

	subType := targetAcct.SubType
	if subType == "" {
		if targetAcct.Type == "LIABILITY" {
			subType = "CREDIT_CARD"
		} else {
			subType = "CHECKING"
		}
	}
	institution := strings.TrimSpace(c.FormValue("institution"))
	if institution == "" {
		institution = targetAcct.Name
	}

	var stmt models.BankStatement
	var newCount, dupCount int
	var savedProfileID *uint

	if txErr := db.DB.Transaction(func(tx *gorm.DB) error {
		stmt = models.BankStatement{
			DocumentURI:    savedPath,
			FileExt:        ext,
			AccountID:      fmt.Sprintf("CSV-%s", targetAcct.Code),
			Institution:    institution,
			AccountSubType: subType,
			StartDate:      minDate,
			EndDate:        maxDate,
			ChartAccountID: &acctIDCopy,
		}
		if err := tx.Create(&stmt).Error; err != nil {
			return err
		}

		for i := range txs {
			txs[i].ChartAccountID = &acctIDCopy
			txs[i].BankStatementID = &stmt.ID
			if utils.IsDateInClosedPeriod(txs[i].Date) {
				txs[i].ReviewStatus = "PENDING"
			} else {
				txs[i].ReviewStatus = "APPROVED"
			}
			if txs[i].Amount.Cents >= 0 {
				txs[i].AllocationStatus = "BALANCED"
			} else {
				txs[i].AllocationStatus = "UNLINKED"
			}
			utils.ApplyBankRulesToTransaction(&txs[i], tx)
		}

		res := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "chart_account_id"}, {Name: "fit_id"}},
			DoNothing: true,
		}).Create(&txs)
		if res.Error != nil {
			return res.Error
		}
		newCount = int(res.RowsAffected)
		dupCount = len(txs) - newCount

		if saveName := strings.TrimSpace(c.FormValue("saveProfileName")); saveName != "" {
			sig := utils.ComputeHeaderSignature(rows[0])
			prof := models.CsvMappingProfile{
				Name:              saveName,
				Institution:       institution,
				ChartAccountID:    &acctIDCopy,
				HeaderSignature:   sig,
				DateColumn:        strings.TrimSpace(m.DateColumn),
				DescriptionColumn: strings.TrimSpace(m.DescriptionColumn),
				AmountColumn:      strings.TrimSpace(m.AmountColumn),
				DebitColumn:       strings.TrimSpace(m.DebitColumn),
				CreditColumn:      strings.TrimSpace(m.CreditColumn),
				MemoColumn:        strings.TrimSpace(m.MemoColumn),
				FitIdColumn:       strings.TrimSpace(m.FitIdColumn),
				DateFormat:        strings.TrimSpace(m.DateFormat),
				InvertSign:        m.InvertSign,
				SkipHeaderRows:    m.SkipHeaderRows,
			}
			var existing models.CsvMappingProfile
			if tx.Where("header_signature = ? AND name = ?", sig, saveName).First(&existing).Error == nil {
				if uErr := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&prof).Error; uErr != nil {
					return uErr
				}
				idCopy := existing.ID
				savedProfileID = &idCopy
			} else {
				if cErr := tx.Create(&prof).Error; cErr != nil {
					return cErr
				}
				idCopy := prof.ID
				savedProfileID = &idCopy
			}
		}
		return nil
	}); txErr != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": txErr.Error()})
	}

	events.Broadcast("TRANSACTION_CREATED", nil)
	utils.RunReconciliation()

	middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
		ctx.EntityID = strconv.FormatUint(uint64(stmt.ID), 10)
		ctx.Summary = fmt.Sprintf("Imported %d bank transactions (%d duplicates skipped) into %s", newCount, dupCount, targetAcct.Code)
	})

	return c.JSON(fiber.Map{
		"status":            "success",
		"imported":          newCount,
		"skippedDuplicates": dupCount,
		"accountId":         targetAcct.ID,
		"statementId":       stmt.ID,
		"profileId":         savedProfileID,
	})
}

// ── Chart of Accounts Import ──────────────────────────────────────────────

type coaParsedRow struct {
	RowNumber     int    `json:"rowNumber"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	RawType       string `json:"rawType"`
	Type          string `json:"type"`
	SubType       string `json:"subType"`
	ParentCode    string `json:"parentCode"`
	Description   string `json:"description"`
	ScheduleCLine string `json:"scheduleCLine"`
	Action        string `json:"action"` // create | update | error
	Error         string `json:"error,omitempty"`
}

func normalizeCoAType(rawType string, rawSubType string) (string, string, bool) {
	t := strings.ToUpper(strings.TrimSpace(rawType))
	sub := strings.TrimSpace(rawSubType)
	switch t {
	case "ASSET", "ASSETS", "BANK", "ACCOUNTS RECEIVABLE", "FIXED ASSET", "OTHER CURRENT ASSET":
		return "ASSET", sub, true
	case "LIABILITY", "LIABILITIES", "ACCOUNTS PAYABLE", "CREDIT CARD", "LONG TERM LIABILITY", "OTHER CURRENT LIABILITY":
		return "LIABILITY", sub, true
	case "EQUITY":
		return "EQUITY", sub, true
	case "REVENUE", "INCOME", "OTHER INCOME", "SALES":
		return "REVENUE", sub, true
	case "EXPENSE", "EXPENSES", "OTHER EXPENSE":
		return "EXPENSE", sub, true
	case "COGS", "COST OF GOODS SOLD", "COST_OF_GOODS_SOLD":
		if sub == "" {
			sub = "COGS"
		}
		return "EXPENSE", sub, true
	default:
		return t, sub, false
	}
}

func guessCoAMapping(headers []string) coaMapping {
	return coaMapping{
		Code:          guessHeaderByAliases(headers, "code", "account code", "account number", "acct no", "number"),
		Name:          guessHeaderByAliases(headers, "name", "account name", "account", "title"),
		Type:          guessHeaderByAliases(headers, "type", "account type", "category"),
		SubType:       guessHeaderByAliases(headers, "subtype", "sub_type", "sub type", "detail type"),
		ParentCode:    guessHeaderByAliases(headers, "parentcode", "parent code", "parent", "parent account"),
		Description:   guessHeaderByAliases(headers, "description", "notes", "memo"),
		ScheduleCLine: guessHeaderByAliases(headers, "schedulecline", "schedule c", "tax line"),
	}
}

func evaluateCoAImport(rows [][]string, m coaMapping) ([]coaParsedRow, []string, int, int, int) {
	headers := rows[0]
	codeCol := utils.FindColIndex(headers, m.Code)
	nameCol := utils.FindColIndex(headers, m.Name)
	typeCol := utils.FindColIndex(headers, m.Type)
	subCol := utils.FindColIndex(headers, m.SubType)
	parentCol := utils.FindColIndex(headers, m.ParentCode)
	descCol := utils.FindColIndex(headers, m.Description)
	schedCol := utils.FindColIndex(headers, m.ScheduleCLine)

	var errs []string
	if codeCol == -1 {
		errs = append(errs, "Account Code column mapping is required")
	}
	if nameCol == -1 {
		errs = append(errs, "Account Name column mapping is required")
	}
	if typeCol == -1 {
		errs = append(errs, "Account Type column mapping is required")
	}
	if len(errs) > 0 {
		return nil, errs, 0, 0, len(errs)
	}

	existingByCode := map[string]models.ChartAccount{}
	var existingList []models.ChartAccount
	if db.DB != nil {
		_ = db.DB.Find(&existingList).Error
		for _, a := range existingList {
			existingByCode[strings.ToUpper(strings.TrimSpace(a.Code))] = a
		}
	}

	seenCodes := map[string]bool{}
	var parsed []coaParsedRow
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		code := cellAt(row, codeCol)
		name := cellAt(row, nameCol)
		rawType := cellAt(row, typeCol)
		if code == "" && name == "" && rawType == "" {
			continue
		}
		item := coaParsedRow{
			RowNumber:     rIdx + 1,
			Code:          code,
			Name:          name,
			RawType:       rawType,
			SubType:       cellAt(row, subCol),
			ParentCode:    cellAt(row, parentCol),
			Description:   cellAt(row, descCol),
			ScheduleCLine: cellAt(row, schedCol),
		}
		if code == "" || name == "" {
			item.Action = "error"
			item.Error = "code and name are required"
			errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, item.Error))
			parsed = append(parsed, item)
			continue
		}
		normKey := strings.ToUpper(code)
		if seenCodes[normKey] {
			item.Action = "error"
			item.Error = fmt.Sprintf("duplicate account code %q in file", code)
			errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, item.Error))
			parsed = append(parsed, item)
			continue
		}
		seenCodes[normKey] = true

		normType, normSub, ok := normalizeCoAType(rawType, item.SubType)
		if !ok {
			item.Action = "error"
			item.Error = fmt.Sprintf("invalid account type %q", rawType)
			errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, item.Error))
			parsed = append(parsed, item)
			continue
		}
		item.Type = normType
		item.SubType = normSub
		if _, exists := existingByCode[normKey]; exists {
			item.Action = "update"
		} else {
			item.Action = "create"
		}
		parsed = append(parsed, item)
	}

	createCount, updateCount, errorCount := 0, 0, 0
	for i := range parsed {
		if parsed[i].Action == "error" {
			errorCount++
			continue
		}
		if pCode := strings.ToUpper(strings.TrimSpace(parsed[i].ParentCode)); pCode != "" {
			_, inExisting := existingByCode[pCode]
			if !inExisting && !seenCodes[pCode] {
				parsed[i].Action = "error"
				parsed[i].Error = fmt.Sprintf("unresolved parentCode %q", parsed[i].ParentCode)
				errs = append(errs, fmt.Sprintf("Row %d: %s", parsed[i].RowNumber, parsed[i].Error))
				errorCount++
				continue
			}
		}
		if parsed[i].Action == "create" {
			createCount++
		} else if parsed[i].Action == "update" {
			updateCount++
		}
	}

	return parsed, errs, createCount, updateCount, errorCount
}

// PreviewCoAImport previews Chart of Accounts CSV/XLSX import rows.
func PreviewCoAImport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	var m coaMapping
	if rawMap := strings.TrimSpace(c.FormValue("mappingJson")); rawMap != "" {
		if err := json.Unmarshal([]byte(rawMap), &m); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid mappingJson"})
		}
	}
	rows, _, _, _, err := readUploadedSpreadsheet(c, m.SkipHeaderRows)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	headers := rows[0]
	if m.Code == "" && m.Name == "" {
		m = guessCoAMapping(headers)
	}
	parsed, errs, createCount, updateCount, errorCount := evaluateCoAImport(rows, m)
	return c.JSON(fiber.Map{
		"headers":     headers,
		"sampleRows":  sampleSpreadsheetRows(rows, 8),
		"autoMapping": m,
		"rows":        parsed,
		"createCount": createCount,
		"updateCount": updateCount,
		"validCount":  createCount + updateCount,
		"errorCount":  errorCount,
		"errors":      errs,
	})
}

// CommitCoAImport imports Chart of Accounts rows in two passes (accounts then parent links).
func CommitCoAImport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	var m coaMapping
	if rawMap := strings.TrimSpace(c.FormValue("mappingJson")); rawMap != "" {
		if err := json.Unmarshal([]byte(rawMap), &m); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid mappingJson"})
		}
	}
	rows, _, _, _, err := readUploadedSpreadsheet(c, m.SkipHeaderRows)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if m.Code == "" && m.Name == "" {
		m = guessCoAMapping(rows[0])
	}
	parsed, errs, _, _, errorCount := evaluateCoAImport(rows, m)
	if errorCount > 0 || len(parsed) == 0 {
		msg := "Chart of Accounts import contains validation errors"
		if len(errs) > 0 {
			msg = errs[0]
		}
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": msg, "errors": errs})
	}

	created, updated, skipped := 0, 0, 0
	if txErr := db.DB.Transaction(func(tx *gorm.DB) error {
		idByCode := map[string]uint{}
		var existingAll []models.ChartAccount
		_ = tx.Find(&existingAll).Error
		for _, a := range existingAll {
			idByCode[strings.ToUpper(strings.TrimSpace(a.Code))] = a.ID
		}

		// Pass 1: Create or update accounts
		for _, row := range parsed {
			isContra := models.InferIsContra(row.Code)
			normalBal := models.InferNormalBalance(row.Type, isContra)
			isControl := models.InferIsControlAccount(row.Code)

			var existing models.ChartAccount
			if tx.Where("UPPER(code) = ?", strings.ToUpper(row.Code)).First(&existing).Error == nil {
				updates := map[string]interface{}{
					"name":            row.Name,
					"sub_type":        row.SubType,
					"description":     row.Description,
					"schedule_c_line": row.ScheduleCLine,
					"active":          true,
				}
				if !existing.IsDefault {
					updates["type"] = row.Type
					updates["normal_balance"] = normalBal
				}
				if err := tx.Model(&existing).Updates(updates).Error; err != nil {
					return err
				}
				idByCode[strings.ToUpper(row.Code)] = existing.ID
				updated++
			} else {
				acc := models.ChartAccount{
					Code:             row.Code,
					Name:             row.Name,
					Type:             row.Type,
					NormalBalance:    normalBal,
					IsContra:         isContra,
					SubType:          row.SubType,
					Description:      row.Description,
					ScheduleCLine:    row.ScheduleCLine,
					Active:           true,
					IsControlAccount: isControl,
				}
				if err := tx.Create(&acc).Error; err != nil {
					return err
				}
				idByCode[strings.ToUpper(row.Code)] = acc.ID
				created++
			}
		}

		// Pass 2: Link parent relationships
		for _, row := range parsed {
			pKey := strings.ToUpper(strings.TrimSpace(row.ParentCode))
			if pKey == "" {
				continue
			}
			childID := idByCode[strings.ToUpper(row.Code)]
			parentID := idByCode[pKey]
			if childID != 0 && parentID != 0 && childID != parentID {
				if err := tx.Model(&models.ChartAccount{}).Where("id = ?", childID).Update("parent_id", parentID).Error; err != nil {
					return err
				}
			}
		}
		return nil
	}); txErr != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": txErr.Error()})
	}

	events.Broadcast("ACCOUNTS_UPDATED", nil)
	middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
		ctx.Summary = fmt.Sprintf("Imported Chart of Accounts (%d created, %d updated)", created, updated)
	})

	return c.JSON(fiber.Map{
		"status":  "success",
		"created": created,
		"updated": updated,
		"skipped": skipped,
	})
}

// ── Opening Trial Balance Import ──────────────────────────────────────────

type tbPreviewRow struct {
	RowNumber      int          `json:"rowNumber"`
	AccountCode    string       `json:"accountCode"`
	AccountName    string       `json:"accountName"`
	ChartAccountID uint         `json:"chartAccountId"`
	Debit          models.Money `json:"debit"`
	Credit         models.Money `json:"credit"`
	DebitCents     int64        `json:"debitCents"`
	CreditCents    int64        `json:"creditCents"`
	Resolved       bool         `json:"resolved"`
	Error          string       `json:"error,omitempty"`
}

func guessTBMapping(headers []string) trialBalanceMapping {
	return trialBalanceMapping{
		AccountCode: guessHeaderByAliases(headers, "accountcode", "account code", "code", "acct no", "account number"),
		AccountName: guessHeaderByAliases(headers, "accountname", "account name", "account", "name"),
		Debit:       guessHeaderByAliases(headers, "debit", "dr", "debits"),
		Credit:      guessHeaderByAliases(headers, "credit", "cr", "credits"),
		Balance:     guessHeaderByAliases(headers, "balance", "net balance", "amount"),
	}
}

func evaluateTrialBalanceImport(rows [][]string, m trialBalanceMapping) ([]tbPreviewRow, int64, int64, []string, []string) {
	headers := rows[0]
	codeCol := utils.FindColIndex(headers, m.AccountCode)
	nameCol := utils.FindColIndex(headers, m.AccountName)
	drCol := utils.FindColIndex(headers, m.Debit)
	crCol := utils.FindColIndex(headers, m.Credit)
	balCol := utils.FindColIndex(headers, m.Balance)

	var errs []string
	var unknownCodes []string
	if codeCol == -1 {
		errs = append(errs, "Account Code column mapping is required")
	}
	if drCol == -1 && crCol == -1 && balCol == -1 {
		errs = append(errs, "Map Debit/Credit columns or Balance column")
	}
	if len(errs) > 0 {
		return nil, 0, 0, unknownCodes, errs
	}

	acctByCode := map[string]models.ChartAccount{}
	var allAccts []models.ChartAccount
	if db.DB != nil {
		_ = db.DB.Find(&allAccts).Error
		for _, a := range allAccts {
			acctByCode[strings.ToUpper(strings.TrimSpace(a.Code))] = a
		}
	}

	var resultRows []tbPreviewRow
	var totalDebitCents, totalCreditCents int64

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		code := cellAt(row, codeCol)
		name := cellAt(row, nameCol)
		drStr := cellAt(row, drCol)
		crStr := cellAt(row, crCol)
		balStr := cellAt(row, balCol)
		if code == "" && name == "" && drStr == "" && crStr == "" && balStr == "" {
			continue
		}

		item := tbPreviewRow{
			RowNumber:   rIdx + 1,
			AccountCode: code,
			AccountName: name,
		}
		acc, found := acctByCode[strings.ToUpper(code)]
		if !found {
			item.Error = fmt.Sprintf("unknown account code %q", code)
			unknownCodes = append(unknownCodes, code)
			errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, item.Error))
			resultRows = append(resultRows, item)
			continue
		}
		item.Resolved = true
		item.ChartAccountID = acc.ID
		if item.AccountName == "" {
			item.AccountName = acc.Name
		}

		var drCents, crCents int64
		if drStr != "" {
			cVal, pErr := utils.ParseDecimalCents(drStr)
			if pErr != nil {
				item.Error = pErr.Error()
				errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, item.Error))
				resultRows = append(resultRows, item)
				continue
			}
			drCents = cVal
		}
		if crStr != "" {
			cVal, pErr := utils.ParseDecimalCents(crStr)
			if pErr != nil {
				item.Error = pErr.Error()
				errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, item.Error))
				resultRows = append(resultRows, item)
				continue
			}
			crCents = cVal
		}
		if drCents == 0 && crCents == 0 && balStr != "" {
			balCents, pErr := utils.ParseDecimalCents(balStr)
			if pErr != nil {
				item.Error = pErr.Error()
				errs = append(errs, fmt.Sprintf("Row %d: %s", rIdx+1, item.Error))
				resultRows = append(resultRows, item)
				continue
			}
			normalBal := acc.NormalBalance
			if normalBal == "" {
				normalBal = models.InferNormalBalance(acc.Type, acc.IsContra || models.InferIsContra(acc.Code))
			}
			if balCents >= 0 {
				if normalBal == "CREDIT" {
					crCents = balCents
				} else {
					drCents = balCents
				}
			} else {
				abs := -balCents
				if normalBal == "CREDIT" {
					drCents = abs
				} else {
					crCents = abs
				}
			}
		}

		if drCents < 0 {
			crCents += -drCents
			drCents = 0
		}
		if crCents < 0 {
			drCents += -crCents
			crCents = 0
		}
		if drCents == 0 && crCents == 0 {
			continue
		}

		item.DebitCents = drCents
		item.CreditCents = crCents
		item.Debit = models.Money{Cents: drCents}
		item.Credit = models.Money{Cents: crCents}
		totalDebitCents += drCents
		totalCreditCents += crCents
		resultRows = append(resultRows, item)
	}

	return resultRows, totalDebitCents, totalCreditCents, unknownCodes, errs
}

// PreviewTrialBalanceImport validates an Opening Trial Balance CSV/XLSX against ChartAccounts.
func PreviewTrialBalanceImport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	var m trialBalanceMapping
	if rawMap := strings.TrimSpace(c.FormValue("mappingJson")); rawMap != "" {
		if err := json.Unmarshal([]byte(rawMap), &m); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid mappingJson"})
		}
	}
	rows, _, _, _, err := readUploadedSpreadsheet(c, m.SkipHeaderRows)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	headers := rows[0]
	if m.AccountCode == "" {
		m = guessTBMapping(headers)
	}
	parsedRows, drCents, crCents, unknownCodes, errs := evaluateTrialBalanceImport(rows, m)
	diffCents := drCents - crCents
	isBalanced := diffCents == 0 && drCents > 0 && len(errs) == 0

	return c.JSON(fiber.Map{
		"headers":      headers,
		"sampleRows":   sampleSpreadsheetRows(rows, 8),
		"autoMapping":  m,
		"rows":         parsedRows,
		"totalDebit":   models.Money{Cents: drCents},
		"totalCredit":  models.Money{Cents: crCents},
		"difference":   models.Money{Cents: diffCents},
		"isBalanced":   isBalanced,
		"unknownCodes": unknownCodes,
		"errors":       errs,
	})
}

// CommitTrialBalanceImport posts a single balanced OPENING_BALANCE JournalEntry from CSV/XLSX.
func CommitTrialBalanceImport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	asOfDateStr := strings.TrimSpace(c.FormValue("asOfDate"))
	if asOfDateStr == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "asOfDate (YYYY-MM-DD) is required"})
	}
	asOfDate, err := utils.ParseFlexibleDate(asOfDateStr, "YYYY-MM-DD")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid asOfDate (expected YYYY-MM-DD)"})
	}
	if utils.IsDateInClosedPeriod(asOfDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "CLOSED_PERIOD: cannot post opening trial balance inside a locked accounting period",
		})
	}

	var m trialBalanceMapping
	if rawMap := strings.TrimSpace(c.FormValue("mappingJson")); rawMap != "" {
		if err := json.Unmarshal([]byte(rawMap), &m); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid mappingJson"})
		}
	}
	rows, _, _, _, err := readUploadedSpreadsheet(c, m.SkipHeaderRows)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if m.AccountCode == "" {
		m = guessTBMapping(rows[0])
	}

	parsedRows, drCents, crCents, unknownCodes, errs := evaluateTrialBalanceImport(rows, m)
	if len(errs) > 0 || len(parsedRows) == 0 {
		msg := "trial balance contains validation errors"
		if len(errs) > 0 {
			msg = errs[0]
		}
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{
			"error":        msg,
			"unknownCodes": unknownCodes,
			"errors":       errs,
		})
	}

	autoPlug := strings.EqualFold(strings.TrimSpace(c.FormValue("autoPlugTo3090")), "true")
	diffCents := drCents - crCents
	if diffCents != 0 && !autoPlug {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{
			"error":       fmt.Sprintf("Opening Trial Balance is out of balance by $%.2f (DR %.2f vs CR %.2f)", float64(diffCents)/100.0, float64(drCents)/100.0, float64(crCents)/100.0),
			"totalDebit":  models.Money{Cents: drCents},
			"totalCredit": models.Money{Cents: crCents},
			"difference":  models.Money{Cents: diffCents},
		})
	}

	var createdJE models.JournalEntry
	plugged := false

	if txErr := db.DB.Transaction(func(tx *gorm.DB) error {
		lines := make([]models.JournalLine, 0, len(parsedRows)+1)
		for idx, row := range parsedRows {
			lines = append(lines, models.JournalLine{
				LineOrder:      idx,
				ChartAccountID: row.ChartAccountID,
				Debit:          models.Money{Cents: row.DebitCents},
				Credit:         models.Money{Cents: row.CreditCents},
				Description:    fmt.Sprintf("Opening TB — %s %s", row.AccountCode, row.AccountName),
			})
		}

		if diffCents != 0 && autoPlug {
			var obeAcc models.ChartAccount
			if err := tx.Where("code = ?", "3090").First(&obeAcc).Error; err != nil {
				obeAcc = models.ChartAccount{
					Code:          "3090",
					Name:          "Opening Balance Equity",
					Type:          "EQUITY",
					NormalBalance: "CREDIT",
					SubType:       "OPENING_EQUITY",
					Description:   "Temporary bootstrap offset for historical opening balances (should equal $0.00)",
					Active:        true,
					IsDefault:     true,
				}
				if cErr := tx.Create(&obeAcc).Error; cErr != nil {
					return cErr
				}
			}
			var plugDR, plugCR int64
			if diffCents > 0 {
				plugCR = diffCents
				crCents += plugCR
			} else {
				plugDR = -diffCents
				drCents += plugDR
			}
			lines = append(lines, models.JournalLine{
				LineOrder:      len(lines),
				ChartAccountID: obeAcc.ID,
				Debit:          models.Money{Cents: plugDR},
				Credit:         models.Money{Cents: plugCR},
				Description:    "Auto-plug to 3090 Opening Balance Equity",
			})
			plugged = true
		}

		cashDate := asOfDate
		createdJE = models.JournalEntry{
			EntryNumber: fmt.Sprintf("JE-OPEN-TB-%d", time.Now().UTC().UnixNano()/1e6),
			EntryDate:   asOfDate,
			CashDate:    &cashDate,
			SourceType:  "OPENING_BALANCE",
			Memo:        fmt.Sprintf("Opening Trial Balance as of %s", asOfDate.Format("2006-01-02")),
			Status:      "POSTED",
			BasisScope:  "BOTH",
			IsManual:    false,
			Lines:       lines,
		}
		return tx.Create(&createdJE).Error
	}); txErr != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": txErr.Error()})
	}

	events.Broadcast("JOURNAL_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)
	middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
		ctx.EntityID = strconv.FormatUint(uint64(createdJE.ID), 10)
		ctx.Summary = fmt.Sprintf("Posted Opening Trial Balance %s (%d lines)", createdJE.EntryNumber, len(createdJE.Lines))
	})

	return c.JSON(fiber.Map{
		"status":         "success",
		"journalEntryId": createdJE.ID,
		"entryNumber":    createdJE.EntryNumber,
		"lineCount":      len(createdJE.Lines),
		"totalDebit":     models.Money{Cents: drCents},
		"totalCredit":    models.Money{Cents: crCents},
		"pluggedTo3090":  plugged,
	})
}

// ── Vendors & Customers Contact List Import ──────────────────────────────

type counterpartyPreviewRow struct {
	RowNumber            int    `json:"rowNumber"`
	Name                 string `json:"name"`
	LegalName            string `json:"legalName,omitempty"`
	CompanyName          string `json:"companyName,omitempty"`
	Email                string `json:"email,omitempty"`
	Phone                string `json:"phone,omitempty"`
	Address              string `json:"address,omitempty"`
	BillingAddress       string `json:"billingAddress,omitempty"`
	ShippingAddress      string `json:"shippingAddress,omitempty"`
	DefaultTerms         string `json:"defaultTerms,omitempty"`
	Is1099Eligible       bool   `json:"is1099Eligible,omitempty"`
	EntityClassification string `json:"entityClassification,omitempty"`
	W9Status             string `json:"w9Status,omitempty"`
	TINLast4             string `json:"tinLast4,omitempty"`
	IsTaxExempt          bool   `json:"isTaxExempt,omitempty"`
	TaxExemptionNotes    string `json:"taxExemptionNotes,omitempty"`
	Notes                string `json:"notes,omitempty"`
	Action               string `json:"action"` // create | update | error
	Error                string `json:"error,omitempty"`
}

func guessCounterpartyMapping(headers []string, kind string) counterpartyMapping {
	m := counterpartyMapping{
		Name:         guessHeaderByAliases(headers, "name", "display name", "vendor", "customer", "company", "payee"),
		Email:        guessHeaderByAliases(headers, "email", "e-mail", "email address"),
		Phone:        guessHeaderByAliases(headers, "phone", "telephone", "mobile"),
		DefaultTerms: guessHeaderByAliases(headers, "defaultterms", "terms", "payment terms"),
		Notes:        guessHeaderByAliases(headers, "notes", "memo", "comments"),
	}
	if kind == "vendors" {
		m.LegalName = guessHeaderByAliases(headers, "legalname", "legal name", "dba")
		m.Address = guessHeaderByAliases(headers, "address", "street", "mailing address")
		m.Is1099Eligible = guessHeaderByAliases(headers, "1099", "is1099", "is_1099_eligible", "track 1099")
		m.EntityClassification = guessHeaderByAliases(headers, "entityclassification", "entity", "tax classification")
		m.W9Status = guessHeaderByAliases(headers, "w9status", "w9", "w-9")
		m.TINLast4 = guessHeaderByAliases(headers, "tinlast4", "tin", "tax id", "ein", "ssn")
	} else {
		m.CompanyName = guessHeaderByAliases(headers, "companyname", "company name", "company")
		m.BillingAddress = guessHeaderByAliases(headers, "billingaddress", "billing address", "address")
		m.ShippingAddress = guessHeaderByAliases(headers, "shippingaddress", "shipping address")
		m.IsTaxExempt = guessHeaderByAliases(headers, "istaxexempt", "tax exempt", "exempt")
		m.TaxExemptionNotes = guessHeaderByAliases(headers, "taxexemptionnotes", "exemption notes", "resale cert")
	}
	return m
}

func parseImportBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "y", "x", "eligible", "exempt":
		return true
	default:
		return false
	}
}

func normalizeTINLast4(raw string) string {
	digits := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] >= '0' && raw[i] <= '9' {
			digits = append(digits, raw[i])
		}
	}
	if len(digits) > 4 {
		return string(digits[len(digits)-4:])
	}
	if len(digits) > 0 {
		return string(digits)
	}
	clean := strings.TrimSpace(raw)
	if len(clean) > 4 {
		return clean[len(clean)-4:]
	}
	return clean
}

func evaluateCounterpartyImport(rows [][]string, kind string, m counterpartyMapping) ([]counterpartyPreviewRow, []string, int, int, int) {
	headers := rows[0]
	nameCol := utils.FindColIndex(headers, m.Name)
	legalCol := utils.FindColIndex(headers, m.LegalName)
	compCol := utils.FindColIndex(headers, m.CompanyName)
	emailCol := utils.FindColIndex(headers, m.Email)
	phoneCol := utils.FindColIndex(headers, m.Phone)
	addrCol := utils.FindColIndex(headers, m.Address)
	billCol := utils.FindColIndex(headers, m.BillingAddress)
	shipCol := utils.FindColIndex(headers, m.ShippingAddress)
	termsCol := utils.FindColIndex(headers, m.DefaultTerms)
	i1099Col := utils.FindColIndex(headers, m.Is1099Eligible)
	entCol := utils.FindColIndex(headers, m.EntityClassification)
	w9Col := utils.FindColIndex(headers, m.W9Status)
	tinCol := utils.FindColIndex(headers, m.TINLast4)
	exemptCol := utils.FindColIndex(headers, m.IsTaxExempt)
	exemptNotesCol := utils.FindColIndex(headers, m.TaxExemptionNotes)
	notesCol := utils.FindColIndex(headers, m.Notes)

	var errs []string
	if nameCol == -1 {
		errs = append(errs, "Name column mapping is required")
		return nil, errs, 0, 0, len(errs)
	}

	existingNames := map[string]bool{}
	if db.DB != nil {
		if kind == "vendors" {
			var list []models.Vendor
			_ = db.DB.Select("id, name").Find(&list).Error
			for _, v := range list {
				existingNames[strings.ToLower(strings.TrimSpace(v.Name))] = true
			}
		} else {
			var list []models.Customer
			_ = db.DB.Select("id, name").Find(&list).Error
			for _, cust := range list {
				existingNames[strings.ToLower(strings.TrimSpace(cust.Name))] = true
			}
		}
	}

	var result []counterpartyPreviewRow
	createCount, updateCount, errorCount := 0, 0, 0
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		name := cellAt(row, nameCol)
		email := cellAt(row, emailCol)
		if name == "" && email == "" && cellAt(row, phoneCol) == "" {
			continue
		}
		item := counterpartyPreviewRow{
			RowNumber:            rIdx + 1,
			Name:                 name,
			LegalName:            cellAt(row, legalCol),
			CompanyName:          cellAt(row, compCol),
			Email:                email,
			Phone:                cellAt(row, phoneCol),
			Address:              cellAt(row, addrCol),
			BillingAddress:       cellAt(row, billCol),
			ShippingAddress:      cellAt(row, shipCol),
			DefaultTerms:         cellAt(row, termsCol),
			Is1099Eligible:       parseImportBool(cellAt(row, i1099Col)),
			EntityClassification: strings.ToUpper(cellAt(row, entCol)),
			W9Status:             strings.ToUpper(cellAt(row, w9Col)),
			TINLast4:             normalizeTINLast4(cellAt(row, tinCol)),
			IsTaxExempt:          parseImportBool(cellAt(row, exemptCol)),
			TaxExemptionNotes:    cellAt(row, exemptNotesCol),
			Notes:                cellAt(row, notesCol),
		}
		if name == "" {
			item.Action = "error"
			item.Error = "name is required"
			errs = append(errs, fmt.Sprintf("Row %d: name is required", rIdx+1))
			errorCount++
			result = append(result, item)
			continue
		}
		if existingNames[strings.ToLower(name)] {
			item.Action = "update"
			updateCount++
		} else {
			item.Action = "create"
			createCount++
			existingNames[strings.ToLower(name)] = true
		}
		result = append(result, item)
	}
	return result, errs, createCount, updateCount, errorCount
}

// PreviewCounterpartiesImport previews vendor or customer CSV/XLSX rows.
func PreviewCounterpartiesImport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	kind := strings.ToLower(strings.TrimSpace(c.FormValue("kind")))
	if kind != "vendors" && kind != "customers" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": `kind must be "vendors" or "customers"`})
	}
	var m counterpartyMapping
	if rawMap := strings.TrimSpace(c.FormValue("mappingJson")); rawMap != "" {
		if err := json.Unmarshal([]byte(rawMap), &m); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid mappingJson"})
		}
	}
	rows, _, _, _, err := readUploadedSpreadsheet(c, m.SkipHeaderRows)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	headers := rows[0]
	if m.Name == "" {
		m = guessCounterpartyMapping(headers, kind)
	}
	parsed, errs, createCount, updateCount, errorCount := evaluateCounterpartyImport(rows, kind, m)
	return c.JSON(fiber.Map{
		"headers":     headers,
		"sampleRows":  sampleSpreadsheetRows(rows, 8),
		"autoMapping": m,
		"rows":        parsed,
		"createCount": createCount,
		"updateCount": updateCount,
		"validCount":  createCount + updateCount,
		"errorCount":  errorCount,
		"errors":      errs,
	})
}

// CommitCounterpartiesImport upserts Vendors or Customers by LOWER(name) inside one transaction.
func CommitCounterpartiesImport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	kind := strings.ToLower(strings.TrimSpace(c.FormValue("kind")))
	if kind != "vendors" && kind != "customers" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": `kind must be "vendors" or "customers"`})
	}
	var m counterpartyMapping
	if rawMap := strings.TrimSpace(c.FormValue("mappingJson")); rawMap != "" {
		if err := json.Unmarshal([]byte(rawMap), &m); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid mappingJson"})
		}
	}
	rows, _, _, _, err := readUploadedSpreadsheet(c, m.SkipHeaderRows)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if m.Name == "" {
		m = guessCounterpartyMapping(rows[0], kind)
	}
	parsed, errs, _, _, _ := evaluateCounterpartyImport(rows, kind, m)
	if len(parsed) == 0 && len(errs) > 0 {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{"error": errs[0], "errors": errs})
	}

	created, updated, skipped := 0, 0, 0
	if txErr := db.DB.Transaction(func(tx *gorm.DB) error {
		for _, row := range parsed {
			if row.Action == "error" {
				skipped++
				continue
			}
			terms := row.DefaultTerms
			if terms == "" {
				terms = "Net 30"
			}
			if kind == "vendors" {
				var existing models.Vendor
				if tx.Where("LOWER(name) = ?", strings.ToLower(row.Name)).First(&existing).Error == nil {
					updates := map[string]interface{}{
						"email":            row.Email,
						"phone":            row.Phone,
						"address":          row.Address,
						"default_terms":    terms,
						"is_1099_eligible": row.Is1099Eligible,
						"notes":            row.Notes,
						"active":           true,
					}
					if row.LegalName != "" {
						updates["legal_name"] = row.LegalName
					}
					if row.EntityClassification != "" {
						updates["entity_classification"] = row.EntityClassification
					}
					if row.W9Status != "" {
						updates["w9_status"] = row.W9Status
					}
					if row.TINLast4 != "" {
						updates["tin_last4"] = row.TINLast4
					}
					if err := tx.Model(&existing).Updates(updates).Error; err != nil {
						return err
					}
					updated++
				} else {
					entClass := row.EntityClassification
					if entClass == "" {
						entClass = "INDIVIDUAL"
					}
					w9 := row.W9Status
					if w9 == "" {
						w9 = "MISSING"
					}
					v := models.Vendor{
						Name:                 row.Name,
						LegalName:            row.LegalName,
						Email:                row.Email,
						Phone:                row.Phone,
						Address:              row.Address,
						DefaultTerms:         terms,
						Is1099Eligible:       row.Is1099Eligible,
						EntityClassification: entClass,
						W9Status:             w9,
						TINLast4:             row.TINLast4,
						Notes:                row.Notes,
						Active:               true,
					}
					if err := tx.Create(&v).Error; err != nil {
						return err
					}
					created++
				}
			} else {
				var existing models.Customer
				if tx.Where("LOWER(name) = ?", strings.ToLower(row.Name)).First(&existing).Error == nil {
					updates := map[string]interface{}{
						"company_name":        row.CompanyName,
						"email":               row.Email,
						"phone":               row.Phone,
						"billing_address":     row.BillingAddress,
						"shipping_address":    row.ShippingAddress,
						"default_terms":       terms,
						"is_tax_exempt":       row.IsTaxExempt,
						"tax_exemption_notes": row.TaxExemptionNotes,
						"notes":               row.Notes,
						"active":              true,
					}
					if err := tx.Model(&existing).Updates(updates).Error; err != nil {
						return err
					}
					updated++
				} else {
					cust := models.Customer{
						Name:              row.Name,
						CompanyName:       row.CompanyName,
						Email:             row.Email,
						Phone:             row.Phone,
						BillingAddress:    row.BillingAddress,
						ShippingAddress:   row.ShippingAddress,
						DefaultTerms:      terms,
						IsTaxExempt:       row.IsTaxExempt,
						TaxExemptionNotes: row.TaxExemptionNotes,
						Notes:             row.Notes,
						Active:            true,
					}
					if err := tx.Create(&cust).Error; err != nil {
						return err
					}
					created++
				}
			}
		}
		return nil
	}); txErr != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": txErr.Error()})
	}

	if kind == "vendors" {
		events.Broadcast("VENDORS_UPDATED", nil)
	} else {
		events.Broadcast("CUSTOMERS_UPDATED", nil)
	}
	middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
		ctx.EntityType = kind
		ctx.Summary = fmt.Sprintf("Imported %s (%d created, %d updated, %d skipped)", kind, created, updated, skipped)
	})

	return c.JSON(fiber.Map{
		"status":  "success",
		"created": created,
		"updated": updated,
		"skipped": skipped,
	})
}
