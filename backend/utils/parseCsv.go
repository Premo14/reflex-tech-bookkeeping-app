package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// cleanCSVAmount regex — precompiled to avoid allocation per call
var csvAmountRegex = regexp.MustCompile(`[^\d.-]`)

// Supported date layout formats for CSV statement exports
var csvDateFormats = []string{
	"2006-01-02",
	"01/02/2006",
	"1/2/2006",
	"01-02-2006",
	"1-2-2006",
	"2006/01/02",
	"02/01/2006", // DD/MM/YYYY fallback
	time.RFC3339,
	"2006-01-02 15:04:05",
	"01/02/06",
}

// ComputeHeaderSignature computes a deterministic SHA-256 hex digest of a
// trimmed, lowercased, pipe-delimited header row.
func ComputeHeaderSignature(headers []string) string {
	norm := make([]string, len(headers))
	for i, h := range headers {
		norm[i] = strings.ToLower(strings.TrimSpace(h))
	}
	// Trim trailing empty cells so ragged CSV/XLSX rows normalize identically.
	for len(norm) > 0 && norm[len(norm)-1] == "" {
		norm = norm[:len(norm)-1]
	}
	sum := sha256.Sum256([]byte(strings.Join(norm, "|")))
	return hex.EncodeToString(sum[:])
}

// FindColIndex returns the 0-based index of a column header (case-insensitive, trimmed) or -1.
func FindColIndex(headers []string, target string) int {
	want := strings.ToLower(strings.TrimSpace(target))
	if want == "" {
		return -1
	}
	for i, h := range headers {
		if strings.ToLower(strings.TrimSpace(h)) == want {
			return i
		}
	}
	return -1
}

// LookupMatchingCsvProfile inspects up to the first 5 rows for a saved CsvMappingProfile matching header_signature.
func LookupMatchingCsvProfile(database *gorm.DB, rows [][]string) (*models.CsvMappingProfile, int) {
	if database == nil || len(rows) == 0 || !database.Migrator().HasTable(&models.CsvMappingProfile{}) {
		return nil, -1
	}
	limit := len(rows)
	if limit > 5 {
		limit = 5
	}
	for rIdx := 0; rIdx < limit; rIdx++ {
		if len(rows[rIdx]) == 0 {
			continue
		}
		sig := ComputeHeaderSignature(rows[rIdx])
		var profile models.CsvMappingProfile
		if err := database.Where("header_signature = ?", sig).Order("updated_at DESC, id DESC").First(&profile).Error; err == nil {
			return &profile, rIdx
		}
	}
	return nil, -1
}

// GenerateCSVFitID computes a deterministic SHA256 unique identifier for a CSV transaction.
// Uses integer-cent representation (abs(amount)*100) to avoid float64 precision issues.
func GenerateCSVFitID(txDate time.Time, desc string, amount float64, occurrenceIndex int, acctRef uint) string {
	// Use integer cents to guarantee exact determinism across parsing runs.
	cents := int64(math.Round(math.Abs(amount) * 100))
	if amount < 0 {
		cents = -cents
	}
	return GenerateCSVFitIDCents(txDate, desc, cents, occurrenceIndex, acctRef)
}

// GenerateCSVFitIDCents computes a deterministic SHA256 FITID from exact integer cents.
func GenerateCSVFitIDCents(txDate time.Time, desc string, cents int64, occurrenceIndex int, acctRef uint) string {
	dupKey := fmt.Sprintf("%s|%s|%d", txDate.Format("2006-01-02"), strings.ToUpper(strings.TrimSpace(desc)), cents)
	h := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d", dupKey, occurrenceIndex, acctRef))
	return fmt.Sprintf("CSV-%x", h[:8])
}

func resolveDateLayoutToken(preferred string) string {
	switch strings.ToUpper(strings.TrimSpace(preferred)) {
	case "":
		return ""
	case "YYYY-MM-DD":
		return "2006-01-02"
	case "MM/DD/YYYY":
		return "01/02/2006"
	case "M/D/YYYY":
		return "1/2/2006"
	case "DD/MM/YYYY":
		return "02/01/2006"
	case "MM-DD-YYYY":
		return "01-02-2006"
	case "DD-MM-YYYY":
		return "02-01-2006"
	case "YYYY/MM/DD":
		return "2006/01/02"
	case "MM/DD/YY":
		return "01/02/06"
	default:
		return strings.TrimSpace(preferred)
	}
}

// ParseFlexibleDate parses a date cell trying preferredFormat first, then standard bank export formats.
func ParseFlexibleDate(s string, preferredFormat string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty date")
	}
	if layout := resolveDateLayoutToken(preferredFormat); layout != "" {
		if t, err := time.Parse(layout, s); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
		}
	}
	return parseCSVDate(s)
}

func parseCSVDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	// Try ISO prefix if date has time attached (e.g. "2026-08-12T00:00:00")
	if len(s) > 10 && (s[10] == 'T' || s[10] == ' ') {
		prefix := s[:10]
		if t, err := time.Parse("2006-01-02", prefix); err == nil {
			return t, nil
		}
	}

	for _, format := range csvDateFormats {
		if t, err := time.Parse(format, s); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse date %q", s)
}

// ParseDecimalCents converts a currency or decimal string directly to integer cents without float sums.
func ParseDecimalCents(s string) (int64, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, nil
	}

	negative := false
	if strings.HasPrefix(raw, "(") && strings.HasSuffix(raw, ")") {
		negative = true
		raw = strings.TrimSpace(raw[1 : len(raw)-1])
	}

	cleaned := csvAmountRegex.ReplaceAllString(raw, "")
	if cleaned == "" || cleaned == "-" || cleaned == "." || cleaned == "-." {
		return 0, fmt.Errorf("invalid monetary value %q", s)
	}
	if strings.HasPrefix(cleaned, "-") {
		negative = !negative
		cleaned = cleaned[1:]
	}
	cleaned = strings.TrimPrefix(cleaned, "+")
	if strings.Contains(cleaned, "-") {
		return 0, fmt.Errorf("invalid monetary value %q", s)
	}

	parts := strings.Split(cleaned, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("invalid monetary value %q", s)
	}

	wholeStr := parts[0]
	if wholeStr == "" {
		wholeStr = "0"
	}
	whole, err := strconv.ParseInt(wholeStr, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid monetary value %q: %w", s, err)
	}

	var fracCents int64
	roundUp := false
	if len(parts) == 2 && parts[1] != "" {
		fracStr := parts[1]
		for len(fracStr) < 2 {
			fracStr += "0"
		}
		c2, err := strconv.ParseInt(fracStr[:2], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid monetary value %q: %w", s, err)
		}
		fracCents = c2
		if len(parts[1]) > 2 && parts[1][2] >= '5' && parts[1][2] <= '9' {
			roundUp = true
		}
	}

	total := whole*100 + fracCents
	if roundUp {
		total++
	}
	if negative && total != 0 {
		total = -total
	}
	return total, nil
}

func cleanCSVAmount(s string) (float64, error) {
	cents, err := ParseDecimalCents(s)
	if err != nil {
		return 0, err
	}
	return float64(cents) / 100.0, nil
}

// ParseCsvStatement imports bank transactions from standard bank CSV or XLSX exports.
func ParseCsvStatement(filePath string) (*StatementImportResult, error) {
	if db.DB == nil {
		return nil, fmt.Errorf("database connection is nil")
	}

	rows, err := ReadSpreadsheetRows(filePath)
	if err != nil {
		log.Printf("CSV/XLSX Import: failed to read rows from %s: %v", filePath, err)
		return nil, fmt.Errorf("failed to read spreadsheet statement: %w", err)
	}

	if len(rows) < 2 {
		log.Printf("CSV/XLSX Import: file has fewer than 2 rows (no data)")
		return nil, fmt.Errorf("spreadsheet file has fewer than 2 rows (no transaction data)")
	}

	// Check saved CsvMappingProfiles by header signature before heuristic detection.
	headerIdx := -1
	dateCol := -1
	descCol := -1
	amtCol := -1
	debitCol := -1
	creditCol := -1
	memoCol := -1
	idCol := -1
	preferredDateFormat := ""

	matchedProfile, profileHeaderIdx := LookupMatchingCsvProfile(db.DB, rows)
	if matchedProfile != nil && profileHeaderIdx >= 0 && profileHeaderIdx < len(rows) {
		hRow := rows[profileHeaderIdx]
		dC := FindColIndex(hRow, matchedProfile.DateColumn)
		descC := FindColIndex(hRow, matchedProfile.DescriptionColumn)
		aC := FindColIndex(hRow, matchedProfile.AmountColumn)
		debC := FindColIndex(hRow, matchedProfile.DebitColumn)
		credC := FindColIndex(hRow, matchedProfile.CreditColumn)
		mC := FindColIndex(hRow, matchedProfile.MemoColumn)
		iC := FindColIndex(hRow, matchedProfile.FitIdColumn)
		if dC != -1 && (aC != -1 || debC != -1 || credC != -1) {
			headerIdx = profileHeaderIdx
			dateCol = dC
			descCol = descC
			amtCol = aC
			debitCol = debC
			creditCol = credC
			memoCol = mC
			idCol = iC
			preferredDateFormat = matchedProfile.DateFormat
		} else {
			matchedProfile = nil
		}
	}

	// Heuristic header detection fallback when no saved profile matched.
	if headerIdx == -1 {
		for rIdx := 0; rIdx < int(math.Min(5, float64(len(rows)))); rIdx++ {
			row := rows[rIdx]
			dCol, descC, aCol, debC, credC, iCol := -1, -1, -1, -1, -1, -1

			for cIdx, cell := range row {
				headerName := strings.ToLower(strings.TrimSpace(cell))
				switch {
				case strings.Contains(headerName, "date") && dCol == -1:
					dCol = cIdx
				case (strings.Contains(headerName, "description") || strings.Contains(headerName, "payee") ||
					strings.Contains(headerName, "merchant") || strings.Contains(headerName, "memo") ||
					strings.Contains(headerName, "narrative") || strings.Contains(headerName, "name") ||
					headerName == "details") && descC == -1:
					descC = cIdx
				case (headerName == "amount" || strings.Contains(headerName, "total") || strings.Contains(headerName, "net")) && aCol == -1:
					aCol = cIdx
				case (strings.Contains(headerName, "debit") || strings.Contains(headerName, "withdrawal") || strings.Contains(headerName, "spent")) && debC == -1:
					debC = cIdx
				case (strings.Contains(headerName, "credit") || strings.Contains(headerName, "deposit") || strings.Contains(headerName, "received")) && credC == -1:
					credC = cIdx
				case (strings.Contains(headerName, "id") || strings.Contains(headerName, "fitid") || strings.Contains(headerName, "ref") || strings.Contains(headerName, "check")) && iCol == -1:
					iCol = cIdx
				}
			}

			// A valid header must have at least Date, Description, and either Amount or Debit/Credit
			if dCol != -1 && (descC != -1 || aCol != -1) && (aCol != -1 || (debC != -1 || credC != -1)) {
				headerIdx = rIdx
				dateCol = dCol
				descCol = descC
				amtCol = aCol
				debitCol = debC
				creditCol = credC
				idCol = iCol
				break
			}
		}
	}

	if headerIdx == -1 {
		log.Printf("CSV/XLSX Import: could not detect required bank statement headers in %s", filePath)
		var sample [][]string
		if len(rows) > 1 {
			end := len(rows)
			if end > 6 {
				end = 6
			}
			sample = rows[1:end]
		}
		return &StatementImportResult{
			NeedsColumnMapping: true,
			PreviewHeaders:     rows[0],
			SampleRows:         sample,
		}, nil
	}

	// Default description column if missing
	if descCol == -1 {
		descCol = 1
	}

	// Scan preamble rows before headerIdx for account metadata and credit card hints
	var preambleAccountID string
	var isCreditCard bool
	for rIdx := 0; rIdx < headerIdx; rIdx++ {
		rowStr := strings.ToLower(strings.Join(rows[rIdx], " "))
		if strings.Contains(rowStr, "credit card") || strings.Contains(rowStr, "card ending") {
			isCreditCard = true
		}
		for _, cell := range rows[rIdx] {
			re := regexp.MustCompile(`(?i)(?:account|acct|card)?\s*(?:number|no|#)?[:\s]+([A-Za-z0-9\-\*]{3,})`)
			if matches := re.FindStringSubmatch(cell); len(matches) > 1 {
				cleanNum := strings.Trim(matches[1], "* -")
				if len(cleanNum) >= 3 && !strings.EqualFold(cleanNum, "number") {
					preambleAccountID = cleanNum
					break
				}
			}
		}
	}

	accountType := "ASSET"
	accountLabel := "Bank (CSV)"
	subType := "CHECKING"
	if isCreditCard {
		accountType = "LIABILITY"
		accountLabel = "Credit Card (CSV)"
		subType = "CREDIT_CARD"
	}

	// Prepare stable account mapping
	baseName := filepath.Base(filePath)
	var accountID string
	var chartAccountID *uint
	if preambleAccountID != "" {
		accountID = "CSV-" + preambleAccountID
	}

	invertCSVSign := false
	if matchedProfile != nil {
		if matchedProfile.InvertSign {
			invertCSVSign = true
		}
		if strings.TrimSpace(matchedProfile.Institution) != "" {
			accountLabel = strings.TrimSpace(matchedProfile.Institution)
		}
		if matchedProfile.ChartAccountID != nil {
			var profAcc models.ChartAccount
			if err := db.DB.Where("id = ? AND active = ?", *matchedProfile.ChartAccountID, true).First(&profAcc).Error; err == nil {
				idCopy := profAcc.ID
				chartAccountID = &idCopy
				if accountID == "" {
					accountID = fmt.Sprintf("CSV-%s", profAcc.Code)
				}
			}
		}
	}

	// Evaluate Tier 1 BANK_FEED rules before Smart Adoption / default fallback
	matchedFeedRule := MatchBankFeedRule(db.DB, BankFeedMatchContext{
		AccountID:      accountID,
		Institution:    accountLabel,
		AccountSubType: subType,
		Filename:       baseName,
	})
	if matchedFeedRule != nil {
		if matchedFeedRule.InvertCSVSign {
			invertCSVSign = !invertCSVSign
		}
		if chartAccountID == nil && matchedFeedRule.TargetChartAccountID != nil {
			var targetAcc models.ChartAccount
			if err := db.DB.Where("id = ? AND active = ?", *matchedFeedRule.TargetChartAccountID, true).First(&targetAcc).Error; err == nil {
				updates := map[string]interface{}{}
				if cleanName := strings.TrimSpace(matchedFeedRule.NormalizedAccountName); cleanName != "" && targetAcc.Name != cleanName {
					updates["name"] = cleanName
				}
				if (targetAcc.OfxAccountID == nil || *targetAcc.OfxAccountID == "") && accountID != "" {
					updates["ofx_account_id"] = accountID
				}
				if len(updates) > 0 {
					db.DB.Model(&targetAcc).Updates(updates)
					events.Broadcast("ACCOUNTS_UPDATED", nil)
				}
				recordRuleApplyMetric(db.DB, matchedFeedRule.ID)
				idCopy := targetAcc.ID
				chartAccountID = &idCopy
				if accountID == "" {
					accountID = fmt.Sprintf("CSV-%s", targetAcc.Code)
				}
			}
		}
	}

	if chartAccountID == nil {
		if preambleAccountID != "" {
			chartAccountID = resolveOrCreateChartAccount(accountID, "", accountType, accountLabel, subType)
		} else {
			// Stable default account mapping: reuse primary 1010 Checking (or 2020 Credit Card)
			targetCode := "1010"
			if isCreditCard {
				targetCode = "2020"
			}
			var targetAccount models.ChartAccount
			if err := db.DB.Where("code = ?", targetCode).First(&targetAccount).Error; err == nil {
				chartAccountID = &targetAccount.ID
				accountID = fmt.Sprintf("CSV-%s", targetAccount.Code)
			} else {
				accountID = "CSV-DEFAULT"
				chartAccountID = resolveOrCreateChartAccount(accountID, "", accountType, accountLabel, subType)
			}
		}
		if chartAccountID != nil && matchedFeedRule != nil {
			if cleanName := strings.TrimSpace(matchedFeedRule.NormalizedAccountName); cleanName != "" {
				db.DB.Model(&models.ChartAccount{}).Where("id = ?", *chartAccountID).Update("name", cleanName)
				events.Broadcast("ACCOUNTS_UPDATED", nil)
			}
			recordRuleApplyMetric(db.DB, matchedFeedRule.ID)
		}
	}

	var parsedTransactions []models.BankTransaction
	var minDate, maxDate time.Time
	sameDayOccurrences := make(map[string]int)

	for rIdx := headerIdx + 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if len(row) <= dateCol {
			continue
		}

		dateStr := strings.TrimSpace(row[dateCol])
		if dateStr == "" {
			continue
		}

		txDate, err := ParseFlexibleDate(dateStr, preferredDateFormat)
		if err != nil {
			continue // Skip non-date rows
		}

		desc := "Transaction"
		if descCol >= 0 && descCol < len(row) && strings.TrimSpace(row[descCol]) != "" {
			desc = strings.TrimSpace(row[descCol])
		}
		notes := ""
		if memoCol != -1 && memoCol < len(row) {
			if memoVal := strings.TrimSpace(row[memoCol]); memoVal != "" && !strings.EqualFold(memoVal, desc) {
				notes = memoVal
			}
		}

		var amountCents int64
		if amtCol != -1 && amtCol < len(row) && strings.TrimSpace(row[amtCol]) != "" {
			cents, err := ParseDecimalCents(row[amtCol])
			if err != nil {
				continue
			}
			amountCents = cents
		} else {
			// Split debit/credit columns
			var debCents, credCents int64
			if debitCol != -1 && debitCol < len(row) {
				debCents, _ = ParseDecimalCents(row[debitCol])
			}
			if creditCol != -1 && creditCol < len(row) {
				credCents, _ = ParseDecimalCents(row[creditCol])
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

		// Skip zero-value or empty rows
		if amountCents == 0 {
			continue
		}
		if invertCSVSign {
			amountCents = -amountCents
		}

		// FITID generation: use column value or deterministic SHA256 invariant to row position
		fitID := ""
		if idCol != -1 && idCol < len(row) {
			fitID = strings.TrimSpace(row[idCol])
		}
		if fitID == "" {
			var acctRef uint = 0
			if chartAccountID != nil {
				acctRef = *chartAccountID
			}
			absCents := amountCents
			if absCents < 0 {
				absCents = -absCents
			}
			dupKey := fmt.Sprintf("%s|%s|%d", txDate.Format("2006-01-02"), strings.ToUpper(strings.TrimSpace(desc)), absCents)
			sameDayOccurrences[dupKey]++
			occurrenceIndex := sameDayOccurrences[dupKey]
			fitID = GenerateCSVFitIDCents(txDate, desc, amountCents, occurrenceIndex, acctRef)
		}

		txType := "DEBIT"
		if amountCents > 0 {
			txType = "DEP"
		}

		if minDate.IsZero() || txDate.Before(minDate) {
			minDate = txDate
		}
		if maxDate.IsZero() || txDate.After(maxDate) {
			maxDate = txDate
		}

		parsedTransactions = append(parsedTransactions, models.BankTransaction{
			Date:            txDate,
			Description:     desc,
			RawDescription:  desc,
			Amount:          models.Money{Cents: amountCents},
			TransactionType: txType,
			FITID:           fitID,
			ChartAccountID:  chartAccountID,
			Notes:           notes,
		})
	}

	if len(parsedTransactions) == 0 {
		log.Printf("CSV/XLSX Import: no valid transactions extracted from %s", filePath)
		return nil, fmt.Errorf("no valid transactions with parseable dates and amounts found in spreadsheet")
	}

	extLower := strings.ToLower(filepath.Ext(filePath))
	if extLower == "" {
		extLower = ".csv"
	}

	// Create BankStatement header record
	bankStatement := models.BankStatement{
		DocumentURI:    filePath,
		FileExt:        extLower,
		AccountID:      accountID,
		Institution:    accountLabel,
		AccountSubType: subType,
		StartDate:      minDate,
		EndDate:        maxDate,
		ChartAccountID: chartAccountID,
	}

	if err := db.DB.Create(&bankStatement).Error; err != nil {
		log.Printf("CSV Import: failed to create BankStatement record: %v", err)
		return nil, fmt.Errorf("failed to create bank statement record: %w", err)
	}

	// Link transactions to statement and apply automated bank rules
	for i := range parsedTransactions {
		parsedTransactions[i].BankStatementID = &bankStatement.ID
		if IsDateInClosedPeriod(parsedTransactions[i].Date) {
			parsedTransactions[i].ReviewStatus = "PENDING"
		} else {
			parsedTransactions[i].ReviewStatus = "APPROVED"
		}
		if parsedTransactions[i].Amount.Dollars() >= 0 {
			parsedTransactions[i].AllocationStatus = "BALANCED"
		} else {
			parsedTransactions[i].AllocationStatus = "UNLINKED"
		}

		// Automatically evaluate active bank rules (auto-categorization, clean renaming, notes)
		ApplyBankRulesToTransaction(&parsedTransactions[i], db.DB)
	}

	if chartAccountID == nil {
		log.Printf("CSV Import: aborting insert for %s because chartAccountID is nil", baseName)
		return nil, fmt.Errorf("could not resolve target chart account for spreadsheet statement")
	}

	// Insert ignoring duplicates via per-account (chart_account_id, fit_id) unique constraint
	res := db.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chart_account_id"}, {Name: "fit_id"}},
		DoNothing: true,
	}).Create(&parsedTransactions)

	if res.Error != nil {
		log.Printf("CSV Import: error saving transactions: %v", res.Error)
		return nil, fmt.Errorf("failed to store spreadsheet transactions: %w", res.Error)
	}

	newCount := int(res.RowsAffected)
	dupCount := len(parsedTransactions) - newCount
	log.Printf("CSV Import: successfully processed %d transactions (%d new, %d duplicates skipped) from %s into ChartAccount %v",
		len(parsedTransactions), newCount, dupCount, baseName, chartAccountID)

	// Trigger real-time live events and auto-reconciliation
	events.Broadcast("TRANSACTION_CREATED", nil)
	RunReconciliation()

	var acctIDUint uint
	var acctName string
	if chartAccountID != nil {
		acctIDUint = *chartAccountID
		var acct models.ChartAccount
		if findErr := db.DB.First(&acct, *chartAccountID).Error; findErr == nil {
			acctName = acct.Name
		}
	}
	return &StatementImportResult{
		Imported:          newCount,
		SkippedDuplicates: dupCount,
		StatementID:       bankStatement.ID,
		AccountID:         acctIDUint,
		AccountName:       acctName,
	}, nil
}
