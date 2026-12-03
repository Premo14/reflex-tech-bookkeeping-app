package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/middleware"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

func firstTrimmedReason(values ...*string) string {
	for _, v := range values {
		if v != nil && strings.TrimSpace(*v) != "" {
			return strings.TrimSpace(*v)
		}
	}
	return ""
}

// enforceReconciledTransactionOverride guards reconciled transactions unless a non-empty overrideReason
// is supplied, returning 403 RECONCILED_OVERRIDE_REASON_REQUIRED or logging an immutable override audit.
func enforceReconciledTransactionOverride(
	c fiber.Ctx,
	tx *models.BankTransaction,
	reason string,
	reopenStatement bool,
) (handled bool, respErr error) {
	if tx == nil || !strings.EqualFold(tx.ClearedStatus, "RECONCILED") {
		return false, nil
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return true, c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"code":  "RECONCILED_OVERRIDE_REASON_REQUIRED",
			"error": "Transaction is reconciled to a statement. Provide an overrideReason to record an audited override, or reopen the statement reconciliation.",
		})
	}

	beforeSnap, _ := json.Marshal(tx)
	db.DB.Create(&models.ItemAuditLog{
		ItemType:     "transaction",
		ItemID:       tx.ID,
		Action:       "RECONCILED_OVERRIDE",
		Reason:       trimmed,
		Note:         "Audited override of reconciled transaction",
		SnapshotJSON: string(beforeSnap),
	})
	middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
		ctx.Action = "RECONCILED_OVERRIDE"
		if ctx.Metadata == nil {
			ctx.Metadata = map[string]interface{}{}
		}
		ctx.Metadata["overrideReason"] = trimmed
	})
	if reopenStatement && tx.ReconciledStatementID != nil {
		db.DB.Model(&models.StatementReconciliation{}).
			Where("id = ?", *tx.ReconciledStatementID).
			Update("status", "REOPENED")
	}
	return false, nil
}

// GetTransactions fetches all BankTransactions along with their linked
// Expenses and the physical Receipts, so the frontend can display them.
//
// Optional query parameters:
//   - ?periodId=123     filter to transactions within that period's date range
//   - ?accountId=5      filter by ChartAccountID (which bank account)
//   - ?search=walmart   ILIKE search on description
func GetTransactions(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	accountId := c.Query("accountId")
	search := c.Query("search")

	var txs []models.BankTransaction
	query := db.DB.Model(&models.BankTransaction{}).Where("COALESCE(review_status, '') NOT IN ('IGNORED', 'DELETED')")

	// Filter by date range if provided
	query = ApplyDateRange(query, "date", startDate, endDate)

	if accountId != "" {
		if parsedID, err := strconv.ParseUint(accountId, 10, 32); err == nil {
			accountIDs := GetAccountAndDescendantIDs(uint(parsedID))
			query = query.Where(
				"chart_account_id IN ? OR category_account_id IN ? OR EXISTS (SELECT 1 FROM bank_transaction_splits bts WHERE bts.bank_transaction_id = bank_transactions.id AND bts.chart_account_id IN ?) OR EXISTS (SELECT 1 FROM expense_bank_transactions ebt JOIN expense_line_items eli ON eli.expense_id = ebt.expense_id WHERE ebt.bank_transaction_id = bank_transactions.id AND ebt.status = 'confirmed' AND eli.chart_account_id IN ?)",
				accountIDs, accountIDs, accountIDs, accountIDs,
			)
		} else {
			query = query.Where("chart_account_id = ? OR category_account_id = ?", accountId, accountId)
		}
	}

	search = strings.TrimSpace(search)
	if search != "" {
		lowerSearch := "%" + strings.ToLower(search) + "%"
		if val, err := strconv.ParseFloat(strings.TrimPrefix(search, "$"), 64); err == nil {
			absVal := math.Abs(val)
			query = query.Where("LOWER(description) LIKE ? OR LOWER(notes) LIKE ? OR LOWER(fit_id) LIKE ? OR ABS(ABS(amount) - ?) < 0.005", lowerSearch, lowerSearch, lowerSearch, absVal)
		} else {
			query = query.Where("LOWER(description) LIKE ? OR LOWER(notes) LIKE ? OR LOWER(fit_id) LIKE ?", lowerSearch, lowerSearch, lowerSearch)
		}
	}

	statusFilter := strings.ToUpper(strings.TrimSpace(c.Query("status")))
	switch statusFilter {
	case "NEEDS_ATTENTION":
		query = query.Where(needsAttentionClause)
	case "UNLINKED":
		query = query.Where("amount < 0 AND (allocation_status IS NULL OR allocation_status = '' OR allocation_status = 'UNLINKED')")
	case "BALANCED":
		query = query.Where("allocation_status = 'BALANCED' OR amount >= 0")
	case "LINKED":
		query = query.Where("allocation_status = 'BALANCED'")
	case "PARTIALLY_ALLOCATED", "PARTIAL":
		query = query.Where("allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL')")
	case "OVER_ALLOCATED":
		query = query.Where("allocation_status = 'OVER_ALLOCATED'")
	case "UNCATEGORIZED":
		query = query.Where("amount != 0").
			Where("category_account_id IS NULL").
			Where("(id NOT IN (SELECT bank_transaction_id FROM expense_bank_transactions WHERE status = 'confirmed') OR (amount < 0 AND allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL')))").
			Where("NOT (amount > 0 AND chart_account_id IN (SELECT id FROM chart_accounts WHERE type = 'LIABILITY'))")
	}

	pageStr := c.Query("page", "1")
	limitStr := c.Query("limit", "50")
	page, _ := strconv.Atoi(pageStr)
	limit, _ := strconv.Atoi(limitStr)
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 50
	}
	offset := (page - 1) * limit

	var total int64
	query.Count(&total)

	sortBy := strings.ToLower(strings.TrimSpace(c.Query("sortBy", "date")))
	sortOrder := strings.ToUpper(strings.TrimSpace(c.Query("sortOrder", "desc")))
	if sortOrder != "ASC" {
		sortOrder = "DESC"
	}
	secondaryOrder := "date " + sortOrder

	priorityOrder := `CASE
		WHEN COALESCE(review_status, '') IN ('WARNINGS_IGNORED', 'IGNORED') THEN 5
		WHEN COALESCE(allocation_status, 'UNLINKED') = 'UNLINKED' AND has_suggestions = true THEN 0
		WHEN allocation_status = 'OVER_ALLOCATED' THEN 1
		WHEN allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL') THEN 2
		WHEN amount < 0 AND COALESCE(allocation_status, 'UNLINKED') = 'UNLINKED' THEN 3
		ELSE 4
	END ASC, ` + secondaryOrder

	orderClause := priorityOrder
	if sortBy == "amount" {
		orderClause = "ABS(amount) " + sortOrder + ", date DESC"
	} else if sortOrder == "ASC" {
		orderClause = "date ASC"
	}

	query.Order(orderClause).
		Preload("DirectSplits", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("DirectSplits.ChartAccount").
		Preload("Expenses", func(db *gorm.DB) *gorm.DB {
			return db.Where("expenses.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = ?)", "confirmed")
		}).
		Preload("Expenses.Receipts").
		Preload("Expenses.ChartAccount").
		Preload("Expenses.LineItems", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("Expenses.LineItems.ChartAccount").
		Preload("ChartAccount").
		Preload("Category").
		Offset(offset).Limit(limit).Find(&txs)

	sys := utils.LoadSystemAccountIDs(db.DB)
	for i := range txs {
		inherited, unalloc := utils.ResolveInheritedLineItemsForTransaction(db.DB, &txs[i], txs[i].Expenses, sys)
		txs[i].InheritedLineItems = inherited
		txs[i].UnallocatedAmount = unalloc
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":       "success",
		"transactions": txs,
		"total":        total,
		"page":         page,
		"limit":        limit,
	})
}

// GetTransaction fetches a single BankTransaction and returns confirmed and suggested
// expense links as separate arrays so the UI can distinguish them without ambiguity.
func GetTransaction(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var tx models.BankTransaction

	if err := db.DB.
		Preload("ChartAccount").
		Preload("Category").
		Preload("DirectSplits", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("DirectSplits.ChartAccount").
		First(&tx, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Transaction not found"})
	}

	// Load confirmed expenses with their physical receipt files and child LineItems.
	var confirmedExpenses []models.Expense
	db.DB.Joins("JOIN expense_bank_transactions ebt ON ebt.expense_id = expenses.id").
		Where("ebt.bank_transaction_id = ? AND ebt.status = ?", tx.ID, "confirmed").
		Preload("Receipts").
		Preload("ChartAccount").
		Preload("LineItems", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("LineItems.ChartAccount").
		Preload("BankTransactions", func(db *gorm.DB) *gorm.DB {
			return db.Where("bank_transactions.id IN (SELECT bank_transaction_id FROM expense_bank_transactions WHERE status = ?)", "confirmed").
				Order("bank_transactions.date ASC, bank_transactions.id ASC")
		}).Preload("BankTransactions.ChartAccount").Preload("BankTransactions.Category").
		Order("expenses.timestamp ASC, expenses.id ASC").
		Find(&confirmedExpenses)

	sys := utils.LoadSystemAccountIDs(db.DB)
	for i := range confirmedExpenses {
		if len(confirmedExpenses[i].LineItems) == 0 {
			utils.RecalculateExpenseLineAllocations(&confirmedExpenses[i], sys.OwnerDrawID)
		}
	}
	inherited, unalloc := utils.ResolveInheritedLineItemsForTransaction(db.DB, &tx, confirmedExpenses, sys)
	tx.InheritedLineItems = inherited
	tx.UnallocatedAmount = unalloc

	// Attach General Ledger JournalEntries for DetailDrawer inspector
	db.DB.Preload("Lines", func(gdb *gorm.DB) *gorm.DB {
		return gdb.Order("line_order ASC, id ASC")
	}).Preload("Lines.ChartAccount").
		Where("(source_type IN ('BANK_TRANSACTION', 'TRANSFER', 'BILL_PAYMENT') AND source_id = ?) OR (source_type = 'INVOICE_PAYMENT' AND source_id IN (SELECT id FROM invoice_payments WHERE bank_transaction_id = ?))", tx.ID, tx.ID).
		Order("entry_date DESC, id DESC").
		Find(&tx.JournalEntries)

	// Load ranked suggested expenses (persisted reconciler guesses + scored open candidates).
	suggestedExpenseCandidates, suggestedExpenses := utils.FindTransactionMatchCandidates(db.DB, tx, confirmedExpenses)

	// Load linked invoice (if this bank transaction is matched to an invoice payment)
	var linkedInvoice *models.Invoice
	var inv models.Invoice
	if err := db.DB.Preload("CategoryAccount").Where("bank_transaction_id = ?", tx.ID).First(&inv).Error; err == nil {
		linkedInvoice = &inv
	}

	// Load suggested invoices for incoming deposits that are not yet linked to an invoice
	var suggestedInvoices []models.Invoice
	if linkedInvoice == nil && (tx.Amount.Dollars() > 0 || tx.TransactionType == "DEP") {
		var openInvoices []models.Invoice
		db.DB.Preload("CategoryAccount").Where("status IN ('SENT', 'PARTIALLY_PAID', 'OVERDUE')").Find(&openInvoices)
		txAmt := tx.Amount.Dollars()
		descLower := strings.ToLower(tx.Description)
		for _, oInv := range openInvoices {
			invBal := oInv.BalanceDue.Dollars()
			if invBal <= 0 {
				invBal = oInv.TotalAmount.Dollars() - oInv.AmountPaid.Dollars()
			}
			isExactAmount := math.Abs(invBal-txAmt) < 0.005 || math.Abs(oInv.TotalAmount.Dollars()-txAmt) < 0.005
			isNameMatch := strings.Contains(descLower, strings.ToLower(oInv.ClientName)) || (len(oInv.ClientName) > 2 && strings.Contains(descLower, strings.ToLower(oInv.ClientName)))
			if isExactAmount || isNameMatch {
				suggestedInvoices = append(suggestedInvoices, oInv)
			}
		}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":                     "success",
		"transaction":                tx,
		"confirmedExpenses":          confirmedExpenses,
		"suggestedExpenses":          suggestedExpenses,
		"suggestedExpenseCandidates": suggestedExpenseCandidates,
		"linkedInvoice":              linkedInvoice,
		"suggestedInvoices":          suggestedInvoices,
	})
}

// ValidateBankAccount verifies that an account is active and belongs to ASSET or LIABILITY.
func ValidateBankAccount(acc *models.ChartAccount) error {
	if acc == nil {
		return errors.New("bank account is required")
	}
	if !acc.Active {
		return fmt.Errorf("cannot assign deactivated bank account '%s' (%s)", acc.Name, acc.Code)
	}
	if acc.Type != "ASSET" && acc.Type != "LIABILITY" {
		return fmt.Errorf("bank account must be an ASSET or LIABILITY account (e.g. Checking or Credit Card), but '%s' is an %s account (%s)", acc.Name, acc.Type, acc.Code)
	}
	return nil
}

// ValidateTransactionCategory verifies that an account is active and belongs to a valid account type.
func ValidateTransactionCategory(acc *models.ChartAccount) error {
	if acc == nil {
		return nil
	}
	if !acc.Active {
		return fmt.Errorf("cannot assign deactivated category '%s' (%s)", acc.Name, acc.Code)
	}
	validTypes := map[string]bool{
		"EXPENSE":   true,
		"REVENUE":   true,
		"EQUITY":    true,
		"ASSET":     true,
		"LIABILITY": true,
	}
	if !validTypes[acc.Type] {
		return fmt.Errorf("transaction category must be a valid account type, but '%s' is an unknown %s account (%s)", acc.Name, acc.Type, acc.Code)
	}
	return nil
}

// CreateTransaction creates a manually entered bank transaction (no OFX import required).
// BankStatementID is intentionally left null for manual entries.
// The FITID is auto-generated to satisfy the unique constraint.
// chartAccountId specifies the financial bank/credit card account (ASSET or LIABILITY).
// categoryAccountId optionally specifies the transaction category (EXPENSE or REVENUE).
func CreateTransaction(c fiber.Ctx) error {
	type createInput struct {
		Date              *string `json:"date"`
		Description       string  `json:"description"`
		Amount            models.Money   `json:"amount"`
		TransactionType   string  `json:"transactionType"`
		ChartAccountID    *uint   `json:"chartAccountId"`
		CategoryAccountID *uint   `json:"categoryAccountId"`
		Notes             string  `json:"notes"`
	}

	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	var input createInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	var txTime time.Time
	if input.Date != nil && *input.Date != "" {
		if t, err := time.Parse(time.RFC3339, *input.Date); err == nil {
			txTime = t
		} else if t, err := time.Parse("2006-01-02", *input.Date); err == nil {
			txTime = t
		}
	}
	if txTime.IsZero() {
		txTime = time.Now().UTC()
	}

	// Guard against creating transactions in a closed period
	if utils.IsDateInClosedPeriod(txTime) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot create a transaction in a closed accounting period.",
		})
	}

	// Validate bank/source account (must be active ASSET or LIABILITY)
	if input.ChartAccountID == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Bank / Card account is required for transactions",
		})
	}
	var bankAccount models.ChartAccount
	if err := db.DB.First(&bankAccount, *input.ChartAccountID).Error; err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Bank account not found"})
	}
	if err := ValidateBankAccount(&bankAccount); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	// Validate category account if provided: must be active EXPENSE (5xxx) or REVENUE (4xxx)
	if input.CategoryAccountID != nil {
		var catAccount models.ChartAccount
		if err := db.DB.First(&catAccount, *input.CategoryAccountID).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Category account not found"})
		}
		if err := ValidateTransactionCategory(&catAccount); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
	}

	allocationStatus := "UNLINKED"
	if input.Amount.Dollars() >= 0 {
		allocationStatus = "BALANCED"
	}

	tx := models.BankTransaction{
		Date:              txTime,
		Description:       input.Description,
		RawDescription:    input.Description,
		Amount:            input.Amount,
		TransactionType:   input.TransactionType,
		ChartAccountID:    input.ChartAccountID,
		CategoryAccountID: input.CategoryAccountID,
		Notes:             input.Notes,
		// Synthetic FITID satisfies the unique constraint on manually entered rows.
		FITID:            fmt.Sprintf("MANUAL-%d", time.Now().UnixNano()),
		IsManual:         true,
		AllocationStatus: allocationStatus,
		ReviewStatus:     "APPROVED",
		// BankStatementID left nil — manual entries don't belong to an imported statement.
	}

	// Evaluate bank rules (preserving explicit user category if already supplied)
	explicitCat := tx.CategoryAccountID
	utils.ApplyBankRulesToTransaction(&tx, db.DB)
	if explicitCat != nil {
		tx.CategoryAccountID = explicitCat
		tx.DirectSplits = nil
	}

	if err := db.DB.Create(&tx).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create transaction"})
	}

	_ = utils.SyncBankTransactionJournalEntry(db.DB, tx.ID)
	utils.RunReconciliation()

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"status": "success", "transaction": tx})
}

type BankTransactionSplitInput struct {
	Description    string       `json:"description"`
	Amount         models.Money `json:"amount"`
	IsPersonal     bool         `json:"isPersonal"`
	ChartAccountID *uint        `json:"chartAccountId"`
	Notes          string       `json:"notes"`
}

// UpdateTransaction allows updating fields on a transaction, including direct multi-line splits and transfer pairing.
func UpdateTransaction(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var tx models.BankTransaction

	if err := db.DB.First(&tx, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Transaction not found"})
	}

	if utils.IsDateInClosedPeriod(tx.Date) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot update a transaction in a closed accounting period.",
		})
	}

	type updateInput struct {
		Date                *string                     `json:"date"`
		Description         *string                     `json:"description"`
		Amount              *models.Money               `json:"amount"`
		ChartAccountID      *uint                       `json:"chartAccountId"`
		CategoryAccountID   *uint                       `json:"categoryAccountId"`
		PairedTransactionID *uint                       `json:"pairedTransactionId"`
		ClearedStatus       *string                     `json:"clearedStatus"`
		DirectSplits        []BankTransactionSplitInput `json:"directSplits"`
		Notes               *string                     `json:"notes"`
		OverrideReason      *string                     `json:"overrideReason"`
		Reason              *string                     `json:"reason"`
	}

	var input updateInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	if strings.EqualFold(tx.ClearedStatus, "RECONCILED") {
		modifiesAccounting := input.Amount != nil ||
			input.Date != nil ||
			input.ChartAccountID != nil ||
			input.CategoryAccountID != nil ||
			len(input.DirectSplits) > 0 ||
			input.PairedTransactionID != nil ||
			(input.ClearedStatus != nil && !strings.EqualFold(*input.ClearedStatus, "RECONCILED"))
		if modifiesAccounting {
			reason := firstTrimmedReason(input.OverrideReason, input.Reason)
			reopen := tx.IsManual && (input.Amount != nil || input.Date != nil || input.ChartAccountID != nil)
			if handled, rErr := enforceReconciledTransactionOverride(c, &tx, reason, reopen); handled {
				return rErr
			}
		}
	}

	updates := map[string]interface{}{}
	if input.Description != nil {
		updates["description"] = *input.Description
	}
	if input.Notes != nil {
		updates["notes"] = *input.Notes
	}
	if input.ClearedStatus != nil {
		cs := strings.ToUpper(strings.TrimSpace(*input.ClearedStatus))
		if cs == "UNRECONCILED" || cs == "CLEARED" || cs == "RECONCILED" {
			updates["cleared_status"] = cs
		}
	}
	if input.PairedTransactionID != nil {
		if *input.PairedTransactionID == 0 {
			updates["paired_transaction_id"] = nil
		} else {
			updates["paired_transaction_id"] = input.PairedTransactionID
		}
	}

	// For imported transactions, prevent tampering with statement data (amount, date, source account)
	if !tx.IsManual {
		if input.Amount != nil && (*input.Amount).Dollars() != tx.Amount.Dollars() {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Cannot modify amount of an imported bank statement transaction",
			})
		}
		if input.ChartAccountID != nil && (tx.ChartAccountID == nil || *input.ChartAccountID != *tx.ChartAccountID) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Cannot modify source bank account of an imported bank statement transaction",
			})
		}
	} else {
		if input.Amount != nil {
			updates["amount"] = *input.Amount
		}
	}

	// Validate bank/source account if provided (must be active ASSET or LIABILITY)
	if tx.IsManual && input.ChartAccountID != nil {
		var bankAccount models.ChartAccount
		if err := db.DB.First(&bankAccount, *input.ChartAccountID).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Bank account not found"})
		}
		if err := ValidateBankAccount(&bankAccount); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		updates["chart_account_id"] = input.ChartAccountID
	}

	// Validate category account or support clearing category to Uncategorized
	// Use the parsed input struct to detect if categoryAccountId was provided,
	// avoiding reliance on raw body parsing which may be consumed by c.Bind().
	if input.CategoryAccountID != nil && *input.CategoryAccountID > 0 {
		var catAccount models.ChartAccount
		if err := db.DB.First(&catAccount, *input.CategoryAccountID).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Category account not found"})
		}
		if err := ValidateTransactionCategory(&catAccount); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		updates["category_account_id"] = input.CategoryAccountID

		// Sync category to linked expenses ONLY if it's a 1:1 link (not a split) and the category is an EXPENSE account
		if catAccount.Type == "EXPENSE" {
			var linkedExpCount int64
			db.DB.Model(&models.ExpenseBankTransaction{}).Where("bank_transaction_id = ? AND status = 'confirmed'", tx.ID).Count(&linkedExpCount)
			if linkedExpCount == 1 {
				db.DB.Exec("UPDATE expenses SET chart_account_id = ? WHERE id IN (SELECT expense_id FROM expense_bank_transactions WHERE bank_transaction_id = ? AND status = 'confirmed')", input.CategoryAccountID, tx.ID)
			}
		}
	} else if input.CategoryAccountID != nil && *input.CategoryAccountID == 0 {
		// Explicit null or 0 means un-categorize
		updates["category_account_id"] = nil
		var linkedExpCount int64
		db.DB.Model(&models.ExpenseBankTransaction{}).Where("bank_transaction_id = ? AND status = 'confirmed'", tx.ID).Count(&linkedExpCount)
		if linkedExpCount == 1 {
			db.DB.Exec("UPDATE expenses SET chart_account_id = NULL WHERE id IN (SELECT expense_id FROM expense_bank_transactions WHERE bank_transaction_id = ? AND status = 'confirmed')", tx.ID)
		}
	}

	if input.Date != nil && *input.Date != "" {
		var newDate time.Time
		if t, err := time.Parse(time.RFC3339, *input.Date); err == nil {
			newDate = t
		} else if t, err := time.Parse("2006-01-02", *input.Date); err == nil {
			newDate = t
		}

		if !newDate.IsZero() {
			if !tx.IsManual && !newDate.Equal(tx.Date) {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": "Cannot modify date of an imported bank statement transaction",
				})
			}
			if utils.IsDateInClosedPeriod(newDate) {
				return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
					"error": "Cannot change transaction date into a closed accounting period.",
				})
			}
			updates["date"] = newDate
		}
	}

	db.DB.Model(&tx).Updates(updates)

	// Record an immutable OVERRIDE audit when the user supplied a change reason.
	if reasonText := firstTrimmedReason(input.Reason); reasonText != "" {
		middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
			if ctx.Metadata == nil {
				ctx.Metadata = map[string]interface{}{}
			}
			ctx.Metadata["reason"] = reasonText
		})
		db.DB.Create(&models.ItemAuditLog{
			ItemType: "transaction",
			ItemID:   tx.ID,
			Action:   "OVERRIDE",
			Reason:   reasonText,
			Note:     "Manual override recorded by user",
		})
	}

	if len(input.DirectSplits) > 0 {
		db.DB.Where("bank_transaction_id = ?", tx.ID).Delete(&models.BankTransactionSplit{})
		for idx, sp := range input.DirectSplits {
			if sp.Amount.Abs().Cents == 0 {
				continue
			}
			catID := sp.ChartAccountID
			if catID != nil && *catID == 0 {
				catID = nil
			}
			if catID != nil {
				var catAcc models.ChartAccount
				if err := db.DB.First(&catAcc, *catID).Error; err != nil {
					return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("Split line %d account not found", idx+1)})
				}
				if err := ValidateTransactionCategory(&catAcc); err != nil {
					return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("Split line %d: %s", idx+1, err.Error())})
				}
			}
			row := models.BankTransactionSplit{
				BankTransactionID: tx.ID,
				LineOrder:         idx,
				Description:       strings.TrimSpace(sp.Description),
				Amount:            sp.Amount.Abs(),
				IsPersonal:        sp.IsPersonal,
				ChartAccountID:    catID,
				Notes:             strings.TrimSpace(sp.Notes),
			}
			db.DB.Create(&row)
		}
	}

	_ = utils.SyncBankTransactionJournalEntry(db.DB, tx.ID)
	utils.RunReconciliation()

	_ = db.DB.Preload("ChartAccount").Preload("Category").Preload("DirectSplits.ChartAccount").First(&tx, tx.ID).Error
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "success", "transaction": tx})
}

// DeleteTransaction soft-deletes a transaction, unlinks it, and moves it to Deleted Items.
func DeleteTransaction(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var tx models.BankTransaction

	if err := db.DB.First(&tx, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Transaction not found"})
	}

	if utils.IsDateInClosedPeriod(tx.Date) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot delete a transaction in a closed accounting period.",
		})
	}
	if strings.EqualFold(tx.ClearedStatus, "RECONCILED") {
		overrideReason := strings.TrimSpace(c.Query("overrideReason"))
		if overrideReason == "" {
			var body struct {
				OverrideReason string `json:"overrideReason"`
				Reason         string `json:"reason"`
			}
			_ = c.Bind().JSON(&body)
			overrideReason = firstTrimmedReason(&body.OverrideReason, &body.Reason)
		}
		if handled, rErr := enforceReconciledTransactionOverride(c, &tx, overrideReason, true); handled {
			return rErr
		}
	}

	// Revert any linked InvoicePayments or legacy Invoice.BankTransactionID before deleting (#28)
	var affectedInvIDs []uint
	db.DB.Model(&models.InvoicePayment{}).Where("bank_transaction_id = ?", tx.ID).Pluck("invoice_id", &affectedInvIDs)
	db.DB.Where("bank_transaction_id = ?", tx.ID).Delete(&models.InvoicePayment{})
	var legacyInvs []models.Invoice
	db.DB.Where("bank_transaction_id = ?", tx.ID).Find(&legacyInvs)
	for _, inv := range legacyInvs {
		affectedInvIDs = append(affectedInvIDs, inv.ID)
		db.DB.Model(&models.Invoice{}).Where("id = ?", inv.ID).Updates(map[string]interface{}{
			"bank_transaction_id": nil,
			"amount_paid":         models.Money{Cents: 0},
			"balance_due":         inv.TotalAmount,
			"status":              "SENT",
			"paid_date":           nil,
		})
	}

	// Delete all join table rows for this transaction so it's unlinked from active books
	db.DB.Where("bank_transaction_id = ?", id).Delete(&models.ExpenseBankTransaction{})

	now := time.Now()
	if err := db.DB.Model(&tx).Updates(map[string]interface{}{
		"review_status": "DELETED",
		"deleted_at":    now,
	}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete transaction"})
	}

	for _, invID := range affectedInvIDs {
		_ = utils.SyncInvoiceJournalEntries(db.DB, invID)
	}
	_ = utils.SyncBankTransactionJournalEntry(db.DB, tx.ID)

	db.DB.Create(&models.ItemAuditLog{
		ItemType: "transaction",
		ItemID:   tx.ID,
		Action:   "DELETED",
		GroupID:  fmt.Sprintf("G%d", time.Now().UnixNano()),
	})

	utils.RunReconciliation()

	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "success"})
}
