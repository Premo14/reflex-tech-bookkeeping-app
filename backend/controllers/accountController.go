package controllers

import (
	"encoding/json"
	"fmt"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

func getOpeningBalanceByAccount(database *gorm.DB, accByID map[uint]models.ChartAccount) (map[uint]int64, map[uint]*time.Time) {
	amounts := make(map[uint]int64)
	dates := make(map[uint]*time.Time)
	if database == nil || !database.Migrator().HasTable(&models.JournalEntry{}) || !database.Migrator().HasTable(&models.JournalLine{}) {
		return amounts, dates
	}

	type obRow struct {
		AccountID uint
		EntryDate time.Time
		Debit     models.Money
		Credit    models.Money
	}
	var rows []obRow
	_ = database.Table("journal_entries je").
		Select("je.source_id as account_id, je.entry_date, jl.debit, jl.credit").
		Joins("JOIN journal_lines jl ON jl.journal_entry_id = je.id AND jl.chart_account_id = je.source_id").
		Where("je.source_type = 'OPENING_BALANCE' AND je.source_id IS NOT NULL AND COALESCE(je.status, '') != 'VOIDED'").
		Order("je.entry_date ASC, je.id ASC").
		Scan(&rows).Error

	for _, r := range rows {
		acc, ok := accByID[r.AccountID]
		if !ok {
			continue
		}
		normBal := acc.NormalBalance
		if normBal == "" {
			normBal = models.InferNormalBalance(acc.Type, acc.IsContra || models.InferIsContra(acc.Code))
		}
		if normBal == "CREDIT" {
			amounts[r.AccountID] += r.Credit.Cents - r.Debit.Cents
		} else {
			amounts[r.AccountID] += r.Debit.Cents - r.Credit.Cents
		}
		d := r.EntryDate
		dates[r.AccountID] = &d
	}
	return amounts, dates
}

func getAccountOpeningBalanceFromJE(database *gorm.DB, account models.ChartAccount) (int64, *time.Time) {
	accMap := map[uint]models.ChartAccount{account.ID: account}
	amounts, dates := getOpeningBalanceByAccount(database, accMap)
	return amounts[account.ID], dates[account.ID]
}

func syncAccountOpeningBalanceJE(tx *gorm.DB, account *models.ChartAccount, amountCents int64, dateStr string) error {
	if tx == nil || account == nil {
		return nil
	}
	if account.Type != "ASSET" && account.Type != "LIABILITY" && account.Type != "EQUITY" {
		return fmt.Errorf("opening balances are only supported for ASSET, LIABILITY, and EQUITY accounts")
	}
	if account.Code == "3090" {
		return fmt.Errorf("cannot post an opening balance directly on 3090 Opening Balance Equity")
	}
	if account.IsControlAccount || models.InferIsControlAccount(account.Code) {
		return fmt.Errorf("cannot set opening balance directly on sub-ledger control account %s (%s); manage A/R and A/P via Invoices/Bills or a manual journal entry", account.Code, account.Name)
	}

	entryDate := time.Now().UTC().Truncate(24 * time.Hour)
	cleanDate := strings.TrimSpace(dateStr)
	if cleanDate != "" {
		parsed, err := time.Parse("2006-01-02", cleanDate)
		if err != nil {
			if parsedRFC, rErr := time.Parse(time.RFC3339, cleanDate); rErr == nil {
				parsed = parsedRFC.UTC()
			} else {
				return fmt.Errorf("invalid openingBalanceDate (expected YYYY-MM-DD)")
			}
		}
		entryDate = parsed.UTC()
	}
	if utils.IsDateInClosedPeriod(entryDate) {
		return fmt.Errorf("CLOSED_PERIOD: cannot set an opening balance inside a locked accounting period")
	}

	// Void any active OPENING_BALANCE journal entries previously posted for this account
	if tx.Migrator().HasTable(&models.JournalEntry{}) {
		_ = tx.Model(&models.JournalEntry{}).
			Where("source_type = 'OPENING_BALANCE' AND source_id = ? AND COALESCE(status, '') != 'VOIDED'", account.ID).
			Update("status", "VOIDED").Error
	}

	// Clear legacy opening_balance column so it never double-counts with journal_lines
	if err := tx.Model(&models.ChartAccount{}).Where("id = ?", account.ID).Updates(map[string]interface{}{
		"opening_balance":      models.Money{Cents: 0},
		"opening_balance_date": nil,
	}).Error; err != nil {
		return err
	}
	account.OpeningBalance = models.Money{Cents: 0}
	account.OpeningBalanceDate = nil

	if amountCents == 0 {
		return nil
	}

	// Ensure 3090 Opening Balance Equity exists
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
			return fmt.Errorf("failed to resolve 3090 Opening Balance Equity: %w", cErr)
		}
	}

	normalBal := account.NormalBalance
	if normalBal == "" {
		normalBal = models.InferNormalBalance(account.Type, account.IsContra || models.InferIsContra(account.Code))
	}

	absCents := amountCents
	if absCents < 0 {
		absCents = -absCents
	}

	accountIsDebit := (normalBal == "DEBIT" && amountCents > 0) || (normalBal == "CREDIT" && amountCents < 0)
	var accDR, accCR, obeDR, obeCR int64
	if accountIsDebit {
		accDR = absCents
		obeCR = absCents
	} else {
		accCR = absCents
		obeDR = absCents
	}

	cashDate := entryDate
	je := models.JournalEntry{
		EntryNumber: fmt.Sprintf("JE-OPEN-%d-%d", account.ID, time.Now().UTC().UnixNano()/1e6),
		EntryDate:   entryDate,
		CashDate:    &cashDate,
		SourceType:  "OPENING_BALANCE",
		SourceID:    &account.ID,
		Memo:        fmt.Sprintf("Opening Balance — %s %s", account.Code, account.Name),
		Status:      "POSTED",
		BasisScope:  "BOTH",
		IsManual:    false,
		Lines: []models.JournalLine{
			{
				LineOrder:      0,
				ChartAccountID: account.ID,
				Debit:          models.Money{Cents: accDR},
				Credit:         models.Money{Cents: accCR},
				Description:    fmt.Sprintf("Opening balance for %s — %s", account.Code, account.Name),
			},
			{
				LineOrder:      1,
				ChartAccountID: obeAcc.ID,
				Debit:          models.Money{Cents: obeDR},
				Credit:         models.Money{Cents: obeCR},
				Description:    fmt.Sprintf("Opening balance offset (%s)", account.Code),
			},
		},
	}
	return tx.Create(&je).Error
}

// GetChartAccounts returns all chart of accounts entries.
// Supports optional ?type= filter to fetch only accounts of a specific type
// (e.g. ?type=EXPENSE to populate an expense category picker).
// Returns a flat list sorted by code. The frontend builds any tree structure it needs.
func GetChartAccounts(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	accountType := c.Query("type")
	basis := strings.ToUpper(strings.TrimSpace(c.Query("basis", "ACCRUAL")))
	if basis != "CASH" {
		basis = "ACCRUAL"
	}

	var accounts []models.ChartAccount
	query := db.DB.Model(&models.ChartAccount{})

	if accountType != "" {
		query = query.Where("type = ?", accountType)
	}

	if err := query.Order("code ASC").Find(&accounts).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "failed to fetch chart of accounts",
		})
	}

	// Compute live posted General Ledger balances per account (and parent-child rollups)
	type jlSumRow struct {
		ChartAccountID uint
		Debit          models.Money
		Credit         models.Money
	}
	var jlRows []jlSumRow
	if db.DB.Migrator().HasTable(&models.JournalLine{}) && db.DB.Migrator().HasTable(&models.JournalEntry{}) {
		_ = db.DB.Table("journal_lines jl").
			Select("jl.chart_account_id, jl.debit, jl.credit").
			Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
			Where("COALESCE(je.status, '') != 'VOIDED'").
			Where("COALESCE(je.basis_scope, 'BOTH') IN ?", glBasisFilter(basis)).
			Find(&jlRows).Error
	}

	debitByAcc := make(map[uint]int64)
	creditByAcc := make(map[uint]int64)
	for _, r := range jlRows {
		debitByAcc[r.ChartAccountID] += r.Debit.Cents
		creditByAcc[r.ChartAccountID] += r.Credit.Cents
	}

	accByID := make(map[uint]models.ChartAccount, len(accounts))
	for i := range accounts {
		a := &accounts[i]
		if a.NormalBalance == "" {
			a.NormalBalance = models.InferNormalBalance(a.Type, a.IsContra || models.InferIsContra(a.Code))
		}
		if a.SubType == "" {
			a.SubType = models.InferAccountSubType(a.Code, a.Type)
		}
		accByID[a.ID] = *a
		dr := debitByAcc[a.ID]
		cr := creditByAcc[a.ID]
		var netCents int64
		if a.NormalBalance == "CREDIT" {
			netCents = a.OpeningBalance.Cents + (cr - dr)
		} else {
			netCents = a.OpeningBalance.Cents + (dr - cr)
		}
		a.Balance = models.Money{Cents: netCents}
		a.RollupBalance = a.Balance
	}

	// Populate OpeningBalance/OpeningBalanceDate for UI display from active OPENING_BALANCE JEs
	// after computing Balance so there is zero double-counting.
	obAmounts, obDates := getOpeningBalanceByAccount(db.DB, accByID)
	for i := range accounts {
		a := &accounts[i]
		if a.OpeningBalance.Cents == 0 {
			if amt, ok := obAmounts[a.ID]; ok && amt != 0 {
				a.OpeningBalance = models.Money{Cents: amt}
				if dt, dOk := obDates[a.ID]; dOk {
					a.OpeningBalanceDate = dt
				}
			}
		}
	}

	// Roll up child sub-account balances into parent accounts, honoring contra normal-balance polarity
	accIdxByID := make(map[uint]int, len(accounts))
	for i := range accounts {
		accIdxByID[accounts[i].ID] = i
	}
	for i := range accounts {
		currParentID := accounts[i].ParentID
		visited := make(map[uint]bool)
		for currParentID != nil && !visited[*currParentID] {
			visited[*currParentID] = true
			if pIdx, ok := accIdxByID[*currParentID]; ok {
				if accounts[i].NormalBalance == accounts[pIdx].NormalBalance {
					accounts[pIdx].RollupBalance = accounts[pIdx].RollupBalance.Add(accounts[i].Balance)
				} else {
					accounts[pIdx].RollupBalance = models.Money{Cents: accounts[pIdx].RollupBalance.Cents - accounts[i].Balance.Cents}
				}
				currParentID = accounts[pIdx].ParentID
			} else {
				break
			}
		}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":   "success",
		"accounts": accounts,
	})
}

// CreateChartAccount creates a new account in the chart of accounts.
func CreateChartAccount(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	type createInput struct {
		Code               string        `json:"code"`
		Name               string        `json:"name"`
		Type               string        `json:"type"`
		ParentID           *uint         `json:"parentId"`
		Description        string        `json:"description"`
		ScheduleCLine      string        `json:"scheduleCLine"`
		IsContra           *bool         `json:"isContra"`
		OpeningBalance     *models.Money `json:"openingBalance"`
		OpeningBalanceDate *string       `json:"openingBalanceDate"`
	}

	var input createInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid payload"})
	}

	input.Code = strings.TrimSpace(input.Code)
	input.Name = strings.TrimSpace(input.Name)

	// Validate required fields
	if input.Code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Account code is required"})
	}
	if !isNumericOnly(input.Code) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Account code must contain numbers only"})
	}
	if input.Name == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Account name is required"})
	}

	validTypes := map[string]bool{
		"ASSET": true, "LIABILITY": true, "EQUITY": true, "REVENUE": true, "EXPENSE": true,
	}
	if !validTypes[input.Type] {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "type must be one of: ASSET, LIABILITY, EQUITY, REVENUE, EXPENSE",
		})
	}

	// Validate code length and prefix matching the type (1xxx, 2xxx, 3xxx, 4xxx, 5xxx)
	if err := validateAccountCode(input.Code, input.Type); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	// Validate parent exists and has matching type if provided
	if input.ParentID != nil {
		var parent models.ChartAccount
		if err := db.DB.First(&parent, input.ParentID).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "parent account not found"})
		}
		if !parent.Active {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "cannot assign an inactive account as a parent"})
		}
		if parent.Type != input.Type {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": fmt.Sprintf("parent account type (%s) must match sub-account type (%s)", parent.Type, input.Type),
			})
		}
	}

	// Check code uniqueness
	var existingCode models.ChartAccount
	if err := db.DB.Where("code = ?", input.Code).First(&existingCode).Error; err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": fmt.Sprintf("An account with code %s already exists (%s)", input.Code, existingCode.Name),
		})
	}

	// Check name uniqueness (case-insensitive)
	var existingName models.ChartAccount
	if err := db.DB.Where("LOWER(TRIM(name)) = LOWER(?)", input.Name).First(&existingName).Error; err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": fmt.Sprintf("An account with name '%s' already exists (code %s)", input.Name, existingName.Code),
		})
	}

	isContra := models.InferIsContra(input.Code)
	if input.IsContra != nil {
		isContra = *input.IsContra
	}
	account := models.ChartAccount{
		Code:          input.Code,
		Name:          input.Name,
		Type:          input.Type,
		NormalBalance: models.InferNormalBalance(input.Type, isContra),
		IsContra:      isContra,
		SubType:       models.InferAccountSubType(input.Code, input.Type),
		ParentID:      input.ParentID,
		Description:   strings.TrimSpace(input.Description),
		ScheduleCLine: strings.TrimSpace(input.ScheduleCLine),
		Active:        true,
	}

	postedOB := false
	txErr := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&account).Error; err != nil {
			return fmt.Errorf("INTERNAL: failed to create account")
		}
		if input.OpeningBalance != nil && input.OpeningBalance.Cents != 0 {
			dateStr := ""
			if input.OpeningBalanceDate != nil {
				dateStr = *input.OpeningBalanceDate
			}
			if err := syncAccountOpeningBalanceJE(tx, &account, input.OpeningBalance.Cents, dateStr); err != nil {
				return err
			}
			postedOB = true
		}
		return nil
	})
	if txErr != nil {
		msg := txErr.Error()
		if strings.HasPrefix(msg, "CLOSED_PERIOD:") {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": strings.TrimPrefix(msg, "CLOSED_PERIOD: ")})
		}
		if strings.HasPrefix(msg, "INTERNAL:") {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to create account"})
		}
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": msg})
	}

	if postedOB {
		amt, dt := getAccountOpeningBalanceFromJE(db.DB, account)
		account.OpeningBalance = models.Money{Cents: amt}
		account.OpeningBalanceDate = dt
		account.Balance = models.Money{Cents: amt}
		account.RollupBalance = models.Money{Cents: amt}
		events.Broadcast("JOURNAL_UPDATED", nil)
	}

	events.Broadcast("ACCOUNTS_UPDATED", nil)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"status":  "success",
		"account": account,
	})
}

// UpdateChartAccount updates an existing chart of accounts entry.
// The Type field cannot be changed if the account has existing transactions or expenses.
func UpdateChartAccount(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	id := c.Params("id")

	var account models.ChartAccount
	if err := db.DB.First(&account, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "account not found"})
	}

	type updateInput struct {
		Code               *string       `json:"code"`
		Name               *string       `json:"name"`
		Type               *string       `json:"type"`
		ParentID           *uint         `json:"parentId"`
		Description        *string       `json:"description"`
		ScheduleCLine      *string       `json:"scheduleCLine"`
		OfxAccountID       *string       `json:"ofxAccountId"`
		Active             *bool         `json:"active"`
		IsContra           *bool         `json:"isContra"`
		OpeningBalance     *models.Money `json:"openingBalance"`
		OpeningBalanceDate *string       `json:"openingBalanceDate"`
	}

	var input updateInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid payload"})
	}

	var raw map[string]interface{}
	hasExplicitParent := false
	hasExplicitOpeningBalance := false
	if err := json.Unmarshal(c.Body(), &raw); err == nil {
		if _, exists := raw["parentId"]; exists {
			hasExplicitParent = true
		}
		if _, exists := raw["openingBalance"]; exists {
			hasExplicitOpeningBalance = true
		}
	}

	// Default system accounts cannot change Type, Code, or Contra classification
	if account.IsDefault && input.Type != nil && *input.Type != account.Type {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "cannot change type on a default account",
		})
	}
	if account.IsDefault && input.Code != nil && strings.TrimSpace(*input.Code) != account.Code {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "cannot change account code on a default system account",
		})
	}
	if account.IsDefault && input.IsContra != nil && *input.IsContra != account.IsContra {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "cannot change contra classification on a default system account",
		})
	}

	isSuspenseAccount := account.SubType == "SUSPENSE" || account.Code == "9998" || account.Code == "9999"
	isProtectedCoreAccount := isSuspenseAccount || account.Code == "3020" || account.Code == "3090"

	typeChanged := false
	codeChanged := false

	// If changing type, ensure no transactions or expenses reference this account
	if input.Type != nil && *input.Type != account.Type {
		validTypes := map[string]bool{
			"ASSET": true, "LIABILITY": true, "EQUITY": true, "REVENUE": true, "EXPENSE": true,
		}
		if !validTypes[*input.Type] {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "type must be one of: ASSET, LIABILITY, EQUITY, REVENUE, EXPENSE",
			})
		}

		var txCount, expCount, expLineCount, stmtCount, invCount, invLineCount, splitCount, jlCount, ruleCount int64
		db.DB.Model(&models.BankTransaction{}).Where("chart_account_id = ? OR category_account_id = ?", account.ID, account.ID).Count(&txCount)
		db.DB.Model(&models.Expense{}).Where("chart_account_id = ? OR payment_account_id = ?", account.ID, account.ID).Count(&expCount)
		if db.DB.Migrator().HasTable(&models.ExpenseLineItem{}) {
			db.DB.Model(&models.ExpenseLineItem{}).Where("chart_account_id = ?", account.ID).Count(&expLineCount)
		}
		db.DB.Model(&models.BankStatement{}).Where("chart_account_id = ?", account.ID).Count(&stmtCount)
		db.DB.Model(&models.Invoice{}).Where("category_account_id = ?", account.ID).Count(&invCount)
		if db.DB.Migrator().HasTable(&models.InvoiceLineItem{}) {
			db.DB.Model(&models.InvoiceLineItem{}).Where("chart_account_id = ?", account.ID).Count(&invLineCount)
		}
		if db.DB.Migrator().HasTable(&models.BankTransactionSplit{}) {
			db.DB.Model(&models.BankTransactionSplit{}).Where("chart_account_id = ?", account.ID).Count(&splitCount)
		}
		if db.DB.Migrator().HasTable(&models.JournalLine{}) {
			db.DB.Model(&models.JournalLine{}).Where("chart_account_id = ?", account.ID).Count(&jlCount)
		}
		db.DB.Model(&models.BankRule{}).Where("category_account_id = ? OR target_chart_account_id = ? OR transfer_account_id = ?", account.ID, account.ID, account.ID).Count(&ruleCount)
		if txCount > 0 || expCount > 0 || expLineCount > 0 || stmtCount > 0 || invCount > 0 || invLineCount > 0 || splitCount > 0 || jlCount > 0 || ruleCount > 0 {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"error": "cannot change type — this account has existing transactions, expenses, invoices, rules, or statements linked to it",
			})
		}
		account.Type = *input.Type
		typeChanged = true
	}

	// Validate effective code against effective type
	effectiveType := account.Type
	effectiveCode := account.Code
	if input.Code != nil {
		cleanCode := strings.TrimSpace(*input.Code)
		if cleanCode == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Account code cannot be empty"})
		}
		if !isNumericOnly(cleanCode) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Account code must contain numbers only"})
		}
		if cleanCode != account.Code {
			var existingCode models.ChartAccount
			if err := db.DB.Where("code = ? AND id != ?", cleanCode, account.ID).First(&existingCode).Error; err == nil {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"error": fmt.Sprintf("An account with code %s already exists (%s)", cleanCode, existingCode.Name),
				})
			}
			codeChanged = true
		}
		effectiveCode = cleanCode
	}

	if !(isSuspenseAccount && effectiveCode == account.Code) {
		if err := validateAccountCode(effectiveCode, effectiveType); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
	}
	account.Code = effectiveCode

	if input.IsContra != nil && *input.IsContra != account.IsContra {
		var jlCount int64
		if db.DB.Migrator().HasTable(&models.JournalLine{}) {
			db.DB.Model(&models.JournalLine{}).Where("chart_account_id = ?", account.ID).Count(&jlCount)
		}
		if jlCount > 0 {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"error": "cannot change contra classification — this account has posted journal entries",
			})
		}
		account.IsContra = *input.IsContra
	}

	if typeChanged || codeChanged || input.IsContra != nil || account.NormalBalance == "" {
		account.NormalBalance = models.InferNormalBalance(account.Type, account.IsContra)
	}
	if typeChanged || codeChanged || account.SubType == "" {
		account.SubType = models.InferAccountSubType(account.Code, account.Type)
	}

	if input.Name != nil {
		cleanName := strings.TrimSpace(*input.Name)
		if cleanName == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Account name cannot be empty"})
		}
		if !strings.EqualFold(cleanName, account.Name) {
			var existingName models.ChartAccount
			if err := db.DB.Where("LOWER(TRIM(name)) = LOWER(?) AND id != ?", cleanName, account.ID).First(&existingName).Error; err == nil {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"error": fmt.Sprintf("An account with name '%s' already exists (code %s)", cleanName, existingName.Code),
				})
			}
			account.Name = cleanName
		}
	}

	if input.Description != nil {
		account.Description = strings.TrimSpace(*input.Description)
	}
	if input.ScheduleCLine != nil {
		account.ScheduleCLine = strings.TrimSpace(*input.ScheduleCLine)
	}
	if input.OfxAccountID != nil {
		cleanOfx := strings.TrimSpace(*input.OfxAccountID)
		if cleanOfx == "" {
			account.OfxAccountID = nil
		} else {
			account.OfxAccountID = &cleanOfx
		}
	}
	if input.Active != nil {
		if !*input.Active && account.Active {
			if isSuspenseAccount {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": "system suspense accounts cannot be deactivated",
				})
			}
			if isProtectedCoreAccount {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": "core system equity accounts cannot be deactivated",
				})
			}

			// Check if account has unlinked or pending review transactions
			var unlinkedCount int64
			db.DB.Model(&models.BankTransaction{}).Where("(chart_account_id = ? OR category_account_id = ?) AND (allocation_status = 'UNLINKED' OR review_status = 'PENDING')", account.ID, account.ID).Count(&unlinkedCount)

			// Check if account has unlinked or pending review expenses
			var unlinkedExpCount int64
			db.DB.Model(&models.Expense{}).Where("chart_account_id = ? AND (allocation_status = 'UNLINKED' OR review_status = 'PENDING')", account.ID).Count(&unlinkedExpCount)

			if unlinkedCount > 0 || unlinkedExpCount > 0 {
				var msgs []string
				if unlinkedCount > 0 {
					msgs = append(msgs, fmt.Sprintf("%d unlinked or pending transaction(s)", unlinkedCount))
				}
				if unlinkedExpCount > 0 {
					msgs = append(msgs, fmt.Sprintf("%d unlinked or pending expense(s)", unlinkedExpCount))
				}
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"error":                fmt.Sprintf("cannot deactivate account — it has %s. Please allocate or resolve them first.", strings.Join(msgs, " and ")),
					"unlinkedTransactions": unlinkedCount,
					"unlinkedExpenses":     unlinkedExpCount,
				})
			}

			// Check for unpaid vendor bills assigned to this account
			var unpaidBills int64
			db.DB.Model(&models.Expense{}).Where("chart_account_id = ? AND COALESCE(payment_status, 'PAID') IN ('UNPAID', 'PARTIALLY_PAID') AND deleted_at IS NULL", account.ID).Count(&unpaidBills)
			if unpaidBills > 0 {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"error":       fmt.Sprintf("cannot deactivate account — it is assigned to %d unpaid vendor bill(s). Please pay or reassign them first.", unpaidBills),
					"unpaidBills": unpaidBills,
				})
			}

			// Check for active child sub-accounts
			var activeChildren int64
			db.DB.Model(&models.ChartAccount{}).Where("parent_id = ? AND active = ?", account.ID, true).Count(&activeChildren)
			if activeChildren > 0 {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"error":             fmt.Sprintf("cannot deactivate account — it has %d active sub-account(s). Please deactivate or reassign them first.", activeChildren),
					"activeSubAccounts": activeChildren,
				})
			}

			// Check for unpaid invoices using this category account
			var unpaidInvoices int64
			db.DB.Model(&models.Invoice{}).Where("category_account_id = ? AND status NOT IN ('PAID', 'VOID')", account.ID).Count(&unpaidInvoices)
			if unpaidInvoices > 0 {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"error":          fmt.Sprintf("cannot deactivate account — it is assigned to %d active/unpaid invoice(s). Please reassign them first.", unpaidInvoices),
					"unpaidInvoices": unpaidInvoices,
				})
			}

			// Check for active bank rules targeting this account
			var activeRules int64
			db.DB.Model(&models.BankRule{}).Where("(category_account_id = ? OR target_chart_account_id = ? OR transfer_account_id = ?) AND active = ?", account.ID, account.ID, account.ID, true).Count(&activeRules)
			if activeRules > 0 {
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"error":       fmt.Sprintf("cannot deactivate account — it is used by %d active bank categorization rule(s). Please update or disable those rules first.", activeRules),
					"activeRules": activeRules,
				})
			}

			// Check for active Phase 3 accrual schedules, fixed assets, and loans
			if db.DB.Migrator().HasTable(&models.AccrualSchedule{}) {
				var activeAccruals int64
				db.DB.Model(&models.AccrualSchedule{}).Where("(balance_account_id = ? OR recognition_account_id = ?) AND status = 'ACTIVE'", account.ID, account.ID).Count(&activeAccruals)
				if activeAccruals > 0 {
					return c.Status(fiber.StatusConflict).JSON(fiber.Map{
						"error": fmt.Sprintf("cannot deactivate account — it is linked to %d active accrual schedule(s).", activeAccruals),
					})
				}
			}
			if db.DB.Migrator().HasTable(&models.FixedAsset{}) {
				var activeAssets int64
				db.DB.Model(&models.FixedAsset{}).Where("(asset_account_id = ? OR accum_depr_account_id = ? OR depr_expense_account_id = ?) AND status = 'ACTIVE'", account.ID, account.ID, account.ID).Count(&activeAssets)
				if activeAssets > 0 {
					return c.Status(fiber.StatusConflict).JSON(fiber.Map{
						"error": fmt.Sprintf("cannot deactivate account — it is linked to %d active fixed asset(s).", activeAssets),
					})
				}
			}
			if db.DB.Migrator().HasTable(&models.LoanAccount{}) {
				var activeLoans int64
				db.DB.Model(&models.LoanAccount{}).Where("(chart_account_id = ? OR interest_account_id = ? OR payment_bank_account_id = ?) AND status = 'ACTIVE'", account.ID, account.ID, account.ID).Count(&activeLoans)
				if activeLoans > 0 {
					return c.Status(fiber.StatusConflict).JSON(fiber.Map{
						"error": fmt.Sprintf("cannot deactivate account — it is linked to %d active loan account(s).", activeLoans),
					})
				}
			}
		}
		account.Active = *input.Active
	}
	// ParentID update (allow setting to nil/0 to make top-level)
	if hasExplicitParent {
		if raw["parentId"] == nil || (input.ParentID != nil && *input.ParentID == 0) {
			account.ParentID = nil
		} else if input.ParentID != nil && *input.ParentID > 0 {
			if *input.ParentID == account.ID {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": "an account cannot be its own parent",
				})
			}
			var parent models.ChartAccount
			if err := db.DB.First(&parent, input.ParentID).Error; err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "parent account not found"})
			}
			if !parent.Active {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "cannot assign an inactive account as a parent"})
			}
			if parent.Type != effectiveType {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": fmt.Sprintf("parent account type (%s) must match account type (%s)", parent.Type, effectiveType),
				})
			}

			// Prevent circular hierarchy
			currID := parent.ParentID
			for currID != nil {
				if *currID == account.ID {
					return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
						"error": "circular parent-child relationship detected",
					})
				}
				var p models.ChartAccount
				if err := db.DB.Select("id, parent_id").First(&p, *currID).Error; err != nil {
					break
				}
				currID = p.ParentID
			}
			account.ParentID = input.ParentID
		}
	}

	obUpdated := false
	txErr := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Select("*").Save(&account).Error; err != nil {
			return fmt.Errorf("INTERNAL: failed to update account")
		}
		if hasExplicitOpeningBalance {
			amountCents := int64(0)
			if input.OpeningBalance != nil {
				amountCents = input.OpeningBalance.Cents
			}
			dateStr := ""
			if input.OpeningBalanceDate != nil {
				dateStr = *input.OpeningBalanceDate
			} else if account.OpeningBalanceDate != nil {
				dateStr = account.OpeningBalanceDate.Format("2006-01-02")
			}
			if err := syncAccountOpeningBalanceJE(tx, &account, amountCents, dateStr); err != nil {
				return err
			}
			obUpdated = true
		}
		return nil
	})
	if txErr != nil {
		msg := txErr.Error()
		if strings.HasPrefix(msg, "CLOSED_PERIOD:") {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": strings.TrimPrefix(msg, "CLOSED_PERIOD: ")})
		}
		if strings.HasPrefix(msg, "INTERNAL:") {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to update account"})
		}
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": msg})
	}

	if obUpdated {
		amt, dt := getAccountOpeningBalanceFromJE(db.DB, account)
		account.OpeningBalance = models.Money{Cents: amt}
		account.OpeningBalanceDate = dt
		events.Broadcast("JOURNAL_UPDATED", nil)
	}

	events.Broadcast("ACCOUNTS_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"account": account,
	})
}

// DeleteChartAccount deletes an account only if no transactions or expenses reference it.
// Default accounts cannot be deleted.
// If references exist, returns a 409 Conflict with a count breakdown.
// For accounts with history or defaults, use UpdateChartAccount to set active=false instead.
func DeleteChartAccount(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	id := c.Params("id")

	var account models.ChartAccount
	if err := db.DB.First(&account, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "account not found"})
	}

	if account.IsDefault {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "default system accounts cannot be deleted. You can deactivate them instead (set active=false).",
		})
	}
	if account.IsControlAccount || models.InferIsControlAccount(account.Code) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "sub-ledger control accounts cannot be deleted.",
		})
	}

	// Check for linked transactions
	var txCount int64
	db.DB.Model(&models.BankTransaction{}).Where("chart_account_id = ? OR category_account_id = ?", account.ID, account.ID).Count(&txCount)

	// Check for linked expenses & expense line items
	var expCount, expLineCount int64
	db.DB.Model(&models.Expense{}).Where("chart_account_id = ? OR payment_account_id = ?", account.ID, account.ID).Count(&expCount)
	if db.DB.Migrator().HasTable(&models.ExpenseLineItem{}) {
		db.DB.Model(&models.ExpenseLineItem{}).Where("chart_account_id = ?", account.ID).Count(&expLineCount)
	}
	expCount += expLineCount

	// Check for linked statements
	var stmtCount int64
	db.DB.Model(&models.BankStatement{}).Where("chart_account_id = ?", account.ID).Count(&stmtCount)

	// Check for linked invoices & invoice line items
	var invCount, invLineCount int64
	db.DB.Model(&models.Invoice{}).Where("category_account_id = ?", account.ID).Count(&invCount)
	if db.DB.Migrator().HasTable(&models.InvoiceLineItem{}) {
		db.DB.Model(&models.InvoiceLineItem{}).Where("chart_account_id = ?", account.ID).Count(&invLineCount)
	}
	invCount += invLineCount

	// Check for direct bank splits & journal lines
	var splitCount, jlCount int64
	if db.DB.Migrator().HasTable(&models.BankTransactionSplit{}) {
		db.DB.Model(&models.BankTransactionSplit{}).Where("chart_account_id = ?", account.ID).Count(&splitCount)
	}
	if db.DB.Migrator().HasTable(&models.JournalLine{}) {
		db.DB.Model(&models.JournalLine{}).Where("chart_account_id = ?", account.ID).Count(&jlCount)
	}
	txCount += splitCount + jlCount

	// Check for linked bank rules
	var ruleCount int64
	db.DB.Model(&models.BankRule{}).Where("category_account_id = ? OR target_chart_account_id = ? OR transfer_account_id = ?", account.ID, account.ID, account.ID).Count(&ruleCount)

	// Check for sub-accounts
	var childCount int64
	db.DB.Model(&models.ChartAccount{}).Where("parent_id = ?", account.ID).Count(&childCount)

	// Check Phase 2 & 3 sub-ledger / schedule references
	var subledgerRefs int64
	if db.DB.Migrator().HasTable(&models.FixedAsset{}) {
		var c1 int64
		db.DB.Model(&models.FixedAsset{}).Where("asset_account_id = ? OR accum_depr_account_id = ? OR depr_expense_account_id = ? OR disposal_deposit_account_id = ?", account.ID, account.ID, account.ID, account.ID).Count(&c1)
		subledgerRefs += c1
	}
	if db.DB.Migrator().HasTable(&models.LoanAccount{}) {
		var c2 int64
		db.DB.Model(&models.LoanAccount{}).Where("chart_account_id = ? OR interest_account_id = ? OR payment_bank_account_id = ?", account.ID, account.ID, account.ID).Count(&c2)
		subledgerRefs += c2
	}
	if db.DB.Migrator().HasTable(&models.AccrualSchedule{}) {
		var c3 int64
		db.DB.Model(&models.AccrualSchedule{}).Where("balance_account_id = ? OR recognition_account_id = ?", account.ID, account.ID).Count(&c3)
		subledgerRefs += c3
	}
	if db.DB.Migrator().HasTable(&models.CustomerRetainer{}) {
		var c4 int64
		db.DB.Model(&models.CustomerRetainer{}).Where("deposit_account_id = ?", account.ID).Count(&c4)
		subledgerRefs += c4
	}
	if db.DB.Migrator().HasTable(&models.InvoicePayment{}) {
		var c5 int64
		db.DB.Model(&models.InvoicePayment{}).Where("deposit_account_id = ?", account.ID).Count(&c5)
		subledgerRefs += c5
	}
	if db.DB.Migrator().HasTable(&models.BillPayment{}) {
		var c6 int64
		db.DB.Model(&models.BillPayment{}).Where("payment_account_id = ?", account.ID).Count(&c6)
		subledgerRefs += c6
	}
	if db.DB.Migrator().HasTable(&models.StatementReconciliation{}) {
		var c7 int64
		db.DB.Model(&models.StatementReconciliation{}).Where("chart_account_id = ?", account.ID).Count(&c7)
		subledgerRefs += c7
	}
	if db.DB.Migrator().HasTable(&models.Vendor{}) {
		var c8 int64
		db.DB.Model(&models.Vendor{}).Where("default_account_id = ?", account.ID).Count(&c8)
		subledgerRefs += c8
	}
	if db.DB.Migrator().HasTable(&models.Customer{}) {
		var c9 int64
		db.DB.Model(&models.Customer{}).Where("default_account_id = ?", account.ID).Count(&c9)
		subledgerRefs += c9
	}

	if txCount > 0 || expCount > 0 || stmtCount > 0 || invCount > 0 || ruleCount > 0 || childCount > 0 || subledgerRefs > 0 {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error":              "cannot delete account — it has linked records, invoices, rules, schedules, or sub-accounts. Deactivate it instead (set active=false).",
			"linkedTransactions": txCount,
			"linkedExpenses":     expCount,
			"linkedStatements":   stmtCount,
			"linkedInvoices":     invCount,
			"linkedRules":        ruleCount,
			"childAccounts":      childCount,
			"subledgerRefs":      subledgerRefs,
		})
	}

	if err := db.DB.Delete(&account).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to delete account"})
	}

	events.Broadcast("ACCOUNTS_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "success"})
}

// isNumericOnly checks that a string contains only ASCII digits 0-9
func isNumericOnly(s string) bool {
	if len(s) == 0 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ValidSubcategoryPrefixes maps each account type to its allowed 2-digit sub-category prefixes.
var ValidSubcategoryPrefixes = map[string][]string{
	"ASSET":     {"10", "11", "12", "13", "14", "15"},
	"LIABILITY": {"20", "21", "22", "23", "25"},
	"EQUITY":    {"30", "31"},
	"REVENUE":   {"40", "41", "42"},
	"EXPENSE":   {"50", "51", "52", "53", "54", "55", "56", "57", "58", "59"},
}

// ValidateAccountCode enforces standard 4-digit numeric code, 1st digit type matching,
// and 2-digit sub-category prefix matching:
// ASSET -> 10xx-15xx, LIABILITY -> 20xx-22xx, 25xx, EQUITY -> 30xx-31xx, REVENUE -> 40xx-42xx, EXPENSE -> 50xx-59xx
func ValidateAccountCode(code, accountType string) error {
	if !isNumericOnly(code) {
		return fmt.Errorf("Account code must contain numbers only")
	}
	if len(code) != 4 {
		return fmt.Errorf("Account code must be exactly 4 digits (e.g. %s000-%s999)", getPrefixForType(accountType), getPrefixForType(accountType))
	}
	expectedPrefix := getPrefixForType(accountType)
	if expectedPrefix == "" {
		return fmt.Errorf("invalid account type: %s", accountType)
	}
	if !strings.HasPrefix(code, expectedPrefix) {
		return fmt.Errorf("Account code for %s must start with %s (e.g. %s000-%s999)", accountType, expectedPrefix, expectedPrefix, expectedPrefix)
	}

	prefixes, ok := ValidSubcategoryPrefixes[accountType]
	if !ok || len(prefixes) == 0 {
		return fmt.Errorf("invalid account type: %s", accountType)
	}
	prefix2 := code[:2]
	matched := false
	for _, p := range prefixes {
		if prefix2 == p {
			matched = true
			break
		}
	}
	if !matched {
		return fmt.Errorf("Account code %s has an invalid sub-category prefix (%s) for %s. Valid sub-category prefixes: %s",
			code, prefix2, accountType, strings.Join(prefixes, ", "))
	}
	return nil
}

func validateAccountCode(code, accountType string) error {
	return ValidateAccountCode(code, accountType)
}

func getPrefixForType(accountType string) string {
	switch accountType {
	case "ASSET":
		return "1"
	case "LIABILITY":
		return "2"
	case "EQUITY":
		return "3"
	case "REVENUE":
		return "4"
	case "EXPENSE":
		return "5"
	default:
		return ""
	}
}

// GetAccountAndDescendantIDs returns rootID and all recursive child sub-account IDs.
func GetAccountAndDescendantIDs(rootID uint) []uint {
	if db.DB == nil {
		return []uint{rootID}
	}

	result := []uint{rootID}
	visited := map[uint]bool{rootID: true}
	queue := []uint{rootID}

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]

		var childIDs []uint
		db.DB.Model(&models.ChartAccount{}).Where("parent_id = ?", curr).Pluck("id", &childIDs)
		for _, cid := range childIDs {
			if !visited[cid] {
				visited[cid] = true
				result = append(result, cid)
				queue = append(queue, cid)
			}
		}
	}
	return result
}
