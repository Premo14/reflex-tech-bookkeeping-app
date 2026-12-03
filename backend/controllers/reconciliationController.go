package controllers

import (
	"errors"
	"fmt"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func broadcastReconciliationSync() {
	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("RECONCILIATION_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)
}

func normalizeOptionalID(id *uint) *uint {
	if id != nil && *id == 0 {
		return nil
	}
	return id
}

func sumLinkedExpenseAbsCents(d *gorm.DB, txID uint) int64 {
	var items []models.Expense
	d.Model(&models.Expense{}).
		Select("expenses.amount").
		Joins("JOIN expense_bank_transactions ebt ON ebt.expense_id = expenses.id").
		Where("ebt.bank_transaction_id = ? AND ebt.status = 'confirmed'", txID).
		Find(&items)
	var total int64
	for _, item := range items {
		total += item.Amount.Abs().Cents
	}
	return total
}

func sumLinkedTxAbsCents(d *gorm.DB, expID uint) int64 {
	var items []models.BankTransaction
	d.Model(&models.BankTransaction{}).
		Select("bank_transactions.amount").
		Joins("JOIN expense_bank_transactions ebt ON ebt.bank_transaction_id = bank_transactions.id").
		Where("ebt.expense_id = ? AND ebt.status = 'confirmed'", expID).
		Find(&items)
	var total int64
	for _, item := range items {
		total += item.Amount.Abs().Cents
	}
	return total
}

// ReconciliationTriggerResponse returns the status of the reconciliation run.
type ReconciliationTriggerResponse struct {
	Status      string `json:"status"`
	RunStatus   string `json:"runStatus"`
	PreviousRun string `json:"previousRun,omitempty"`
}

var (
	reconciliationLastRun time.Time
	reconciliationMutex   sync.Mutex
	reconciliationRunning bool
)

// TriggerReconciliation runs the matching/reconciliation engine on demand.
func TriggerReconciliation(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	reconciliationMutex.Lock()
	running := reconciliationRunning
	prevRun := reconciliationLastRun
	if !running {
		reconciliationRunning = true
	}
	reconciliationMutex.Unlock()

	if running {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"status":    "success",
			"runStatus": "running",
			"message":   "Reconciliation is already running. Please wait and try again.",
		})
	}

	go func() {
		utils.RunReconciliation()
		reconciliationMutex.Lock()
		reconciliationLastRun = time.Now()
		reconciliationRunning = false
		reconciliationMutex.Unlock()
		broadcastReconciliationSync()
	}()

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":      "success",
		"runStatus":   "started",
		"message":     "Reconciliation has been queued.",
		"previousRun": prevRun.Format(time.RFC3339),
	})
}

// GetFlaggedItems fetches all UNLINKED BankTransactions and all orphaned Expenses.
func GetFlaggedItems(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	startDate := c.Query("startDate")
	endDate := c.Query("endDate")

	var txs []models.BankTransaction
	txsQuery := db.DB.Model(&models.BankTransaction{}).
		Where(unbalancedClause).
		Where(needsAttentionClause)

	var expenses []models.Expense
	expenseQuery := db.DB.Model(&models.Expense{}).
		Where(notCashClause).
		Where(unbalancedClause).
		Where(needsAttentionClause)

	// Filter by date range if provided
	txsQuery = ApplyDateRange(txsQuery, "date", startDate, endDate)
	expenseQuery = ApplyDateRange(expenseQuery, "timestamp", startDate, endDate)

	txsQuery.Order("date DESC").Preload("Expenses", func(db *gorm.DB) *gorm.DB {
		return db.Where("expenses.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = ?)", "confirmed")
	}).Preload("Expenses.Receipts").Preload("Expenses.LineItems").Preload("Expenses.LineItems.ChartAccount").Preload("DirectSplits").Preload("DirectSplits.ChartAccount").Preload("ChartAccount").Preload("Category").Find(&txs)
	expenseQuery.Order("timestamp DESC").Preload("Receipts").Preload("LineItems").Preload("LineItems.ChartAccount").Preload("ChartAccount").Find(&expenses)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":       "success",
		"transactions": txs,
		"expenses":     expenses,
	})
}

// LinkExpenseToTransaction manually forces an Expense to link to a BankTransaction.
func LinkExpenseToTransaction(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	type LinkRequest struct {
		ExpenseID              uint  `json:"expenseId"`
		TransactionID          uint  `json:"transactionId"`
		OverrideChartAccountID *uint `json:"overrideChartAccountId"`
		Force                  bool  `json:"force"`
	}

	var req LinkRequest
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid payload"})
	}
	req.OverrideChartAccountID = normalizeOptionalID(req.OverrideChartAccountID)

	var txToLink models.BankTransaction
	if err := db.DB.Where("id = ?", req.TransactionID).First(&txToLink).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "transaction not found"})
	}

	var expenseToLink models.Expense
	if err := db.DB.Preload("LineItems").Where("id = ?", req.ExpenseID).First(&expenseToLink).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "expense not found"})
	}

	// Validate override chart account if provided: must be an active EXPENSE or valid expense-line account
	if req.OverrideChartAccountID != nil {
		var account models.ChartAccount
		if err := db.DB.First(&account, *req.OverrideChartAccountID).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "override chart account not found"})
		}
		if err := ValidateExpenseLineCategory(&account); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
	}

	// Guard: pending/ignored/deleted
	if txToLink.ReviewStatus == "PENDING" || txToLink.ReviewStatus == "IGNORED" || txToLink.ReviewStatus == "DELETED" ||
		expenseToLink.ReviewStatus == "PENDING" || expenseToLink.ReviewStatus == "IGNORED" || expenseToLink.ReviewStatus == "DELETED" {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot link items that are pending review, ignored, or deleted."})
	}

	// Guard: neither side can be in a closed period
	if utils.IsDateInClosedPeriod(txToLink.Date) || utils.IsDateInClosedPeriod(expenseToLink.Timestamp) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot modify links for items in a closed accounting period."})
	}

	// Guard: cash expenses
	if utils.IsCashTender(expenseToLink.Tender) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot link a cash expense to a bank transaction."})
	}

	// Guard: deposits
	if txToLink.Amount.Cents > 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot link an expense to a deposit/income transaction."})
	}

	// Check if already linked as 'confirmed'
	var ebtCount int64
	db.DB.Model(&models.ExpenseBankTransaction{}).
		Where("expense_id = ? AND bank_transaction_id = ? AND status = 'confirmed'", req.ExpenseID, req.TransactionID).
		Count(&ebtCount)
	if ebtCount > 0 {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "already linked"})
	}

	// Guard: M:N web. An expense linked to multiple transactions cannot link to a transaction linked to multiple expenses.
	var txLinkCount int64
	db.DB.Model(&models.ExpenseBankTransaction{}).Where("bank_transaction_id = ? AND status = 'confirmed'", req.TransactionID).Count(&txLinkCount)
	var expLinkCount int64
	db.DB.Model(&models.ExpenseBankTransaction{}).Where("expense_id = ? AND status = 'confirmed'", req.ExpenseID).Count(&expLinkCount)

	if txLinkCount > 0 && expLinkCount > 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot link this expense and transaction because both are already linked to other items. This would create a many-to-many relationship."})
	}

	// Constraint: an expense with multiple receipt files may only link to one transaction.
	var receiptCount int64
	db.DB.Model(&models.Receipt{}).Where("expense_id = ?", req.ExpenseID).Count(&receiptCount)
	if receiptCount > 1 && expLinkCount > 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "this expense has multiple receipt files and is already linked to a transaction — split-payment links are only allowed for single-receipt expenses",
		})
	}

	if !req.Force {
		txAbsCents := txToLink.Amount.Abs().Cents
		expAbsCents := expenseToLink.Amount.Abs().Cents

		// Determine split orientation:
		// - 1:N split: One transaction split across multiple expenses (txLinkCount > 0 or expense is smaller/equal than tx)
		// - N:1 split: Multiple transactions funding one expense (expLinkCount > 0 or tx is smaller than expense)
		is1toN := txLinkCount > 0 || (expLinkCount == 0 && expAbsCents <= txAbsCents)

		if is1toN {
			currentlyLinkedCents := sumLinkedExpenseAbsCents(db.DB, req.TransactionID)
			if currentlyLinkedCents+expAbsCents > txAbsCents {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error":   "OVER_ALLOCATED",
					"message": "This link would over-allocate the transaction. The transaction amount is less than the sum of the linked expenses.",
				})
			}
		} else {
			currentlyLinkedTxCents := sumLinkedTxAbsCents(db.DB, req.ExpenseID)
			if currentlyLinkedTxCents+txAbsCents > expAbsCents {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error":   "OVER_ALLOCATED",
					"message": "This link would over-allocate the expense. The expense amount is less than the sum of the linked bank transactions.",
				})
			}
		}
	}

	// Wrap in a DB transaction
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		// Delete any existing row for this pair first (e.g. "suggested")
		tx.Where("expense_id = ? AND bank_transaction_id = ?", req.ExpenseID, req.TransactionID).
			Delete(&models.ExpenseBankTransaction{})

		// Ensure categories match. Split transactions allow different categories on the expenses,
		// but if it's a 1:1 link or the first link, or if the user provides an override, we apply it.
		// For 1:many (1 Tx -> Many Expenses), the Tx's category might not match the new Expense,
		// but since it's a split, we allow it UNLESS the Expense has NO category.
		isMultiCategoryExpense := len(expenseToLink.LineItems) > 1 && expenseToLink.ChartAccountID == nil

		if req.OverrideChartAccountID != nil {
			txToLink.CategoryAccountID = req.OverrideChartAccountID
			expenseToLink.ChartAccountID = req.OverrideChartAccountID
			tx.Omit(clause.Associations).Save(&txToLink)
			tx.Omit(clause.Associations).Save(&expenseToLink)
			if len(expenseToLink.LineItems) <= 1 {
				tx.Model(&models.ExpenseLineItem{}).Where("expense_id = ?", expenseToLink.ID).Update("chart_account_id", req.OverrideChartAccountID)
			} else {
				tx.Model(&models.ExpenseLineItem{}).Where("expense_id = ? AND is_unknown_item = ? AND chart_account_id IS NULL", expenseToLink.ID, false).Update("chart_account_id", req.OverrideChartAccountID)
			}
		} else if txLinkCount == 0 && expLinkCount == 0 { // 1:1 linking rules
			if isMultiCategoryExpense {
				// Multi-category receipt linked 1:1 to a bank transaction: transaction inherits all ExpenseLineItems
				txToLink.CategoryAccountID = nil
				tx.Omit(clause.Associations).Save(&txToLink)
			} else if txToLink.CategoryAccountID != nil && expenseToLink.ChartAccountID != nil {
				if *txToLink.CategoryAccountID != *expenseToLink.ChartAccountID {
					// We return a specific error that the handler checks to return the 400 response
					return errors.New("CATEGORY_MISMATCH")
				}
			} else if txToLink.CategoryAccountID != nil && expenseToLink.ChartAccountID == nil {
				expenseToLink.ChartAccountID = txToLink.CategoryAccountID
				tx.Omit(clause.Associations).Save(&expenseToLink)
				tx.Model(&models.ExpenseLineItem{}).
					Where("expense_id = ? AND is_unknown_item = ? AND chart_account_id IS NULL", expenseToLink.ID, false).
					Update("chart_account_id", txToLink.CategoryAccountID)
			} else if expenseToLink.ChartAccountID != nil && txToLink.CategoryAccountID == nil {
				txToLink.CategoryAccountID = expenseToLink.ChartAccountID
				tx.Omit(clause.Associations).Save(&txToLink)
			}
		} else if txLinkCount > 0 { // Split transaction (1 Tx -> Many Exp)
			// Expense must have a category if it's part of a split
			if expenseToLink.ChartAccountID == nil && !isMultiCategoryExpense {
				if txToLink.CategoryAccountID != nil {
					expenseToLink.ChartAccountID = txToLink.CategoryAccountID
					tx.Omit(clause.Associations).Save(&expenseToLink)
					tx.Model(&models.ExpenseLineItem{}).
						Where("expense_id = ? AND is_unknown_item = ? AND chart_account_id IS NULL", expenseToLink.ID, false).
						Update("chart_account_id", txToLink.CategoryAccountID)
				}
			}
			// If it has a category, we let it be different (Split)
		} else if expLinkCount > 0 { // Split expense (1 Exp -> Many Tx)
			// Tx must have a category if it's part of a split
			if txToLink.CategoryAccountID == nil {
				if expenseToLink.ChartAccountID != nil {
					txToLink.CategoryAccountID = expenseToLink.ChartAccountID
					tx.Omit(clause.Associations).Save(&txToLink)
				}
			}
			// Strict category match for 1 Exp -> Many Tx (when single-category receipt)
			if !isMultiCategoryExpense && txToLink.CategoryAccountID != nil && expenseToLink.ChartAccountID != nil {
				if *txToLink.CategoryAccountID != *expenseToLink.ChartAccountID {
					return errors.New("CATEGORY_MISMATCH")
				}
			}
		}

		allocatedCents := expenseToLink.Amount.Abs().Cents
		if txToLink.Amount.Abs().Cents < allocatedCents {
			allocatedCents = txToLink.Amount.Abs().Cents
		}

		// Create or update the confirmed link atomically using OnConflict
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "expense_id"}, {Name: "bank_transaction_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"status", "allocated_amount", "updated_at"}),
		}).Create(&models.ExpenseBankTransaction{
			ExpenseID:         req.ExpenseID,
			BankTransactionID: req.TransactionID,
			Status:            "confirmed",
			AllocatedAmount:   models.Money{Cents: allocatedCents},
			UpdatedAt:         time.Now(),
		}).Error; err != nil {
			return err
		}
		if tx.Migrator().HasTable(&models.Receipt{}) {
			_ = tx.Model(&models.Receipt{}).Where("expense_id = ?", req.ExpenseID).Update("extraction_status", "LINKED").Error
		}
		return nil
	})

	if err != nil {
		if err.Error() == "CATEGORY_MISMATCH" {
			var txAcc, expAcc models.ChartAccount
			db.DB.First(&txAcc, *txToLink.CategoryAccountID)
			db.DB.First(&expAcc, *expenseToLink.ChartAccountID)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error":               "CATEGORY_MISMATCH",
				"message":             "The Bank Transaction and Expense have different categories. Which one should both items use?",
				"transactionCategory": txAcc,
				"expenseCategory":     expAcc,
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to link items: " + err.Error()})
	}

	_ = utils.SyncExpenseJournalEntry(db.DB, req.ExpenseID)
	_ = utils.SyncBankTransactionJournalEntry(db.DB, req.TransactionID)
	utils.RunReconciliation()
	broadcastReconciliationSync()

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "successfully linked receipt to expense",
	})
}

// UnlinkExpense removes a specific confirmed link between an Expense and a BankTransaction.
func UnlinkExpense(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	type UnlinkRequest struct {
		ExpenseID uint `json:"expenseId"`
		// TransactionID is required because an expense can be linked to multiple
		// transactions (split payments), so we need to know which specific link to remove.
		TransactionID  uint   `json:"transactionId"`
		OverrideReason string `json:"overrideReason"`
		Reason         string `json:"reason"`
	}

	var req UnlinkRequest
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid payload"})
	}

	var tx models.BankTransaction
	if err := db.DB.First(&tx, req.TransactionID).Error; err == nil {
		if utils.IsDateInClosedPeriod(tx.Date) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot unlink items in a closed accounting period.",
			})
		}
		if strings.EqualFold(tx.ClearedStatus, "RECONCILED") {
			reason := firstTrimmedReason(&req.OverrideReason, &req.Reason)
			if handled, rErr := enforceReconciledTransactionOverride(c, &tx, reason, false); handled {
				return rErr
			}
		}
	}

	var exp models.Expense
	if err := db.DB.First(&exp, req.ExpenseID).Error; err == nil {
		if utils.IsDateInClosedPeriod(exp.Timestamp) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot unlink items in a closed accounting period.",
			})
		}
	}

	// Update the join row to "unlinked" status so the background reconciler respects
	// the user's manual unlink decision and does not auto-match or auto-suggest this pair again.
	result := db.DB.Model(&models.ExpenseBankTransaction{}).
		Where("expense_id = ? AND bank_transaction_id = ?", req.ExpenseID, req.TransactionID).
		Updates(map[string]interface{}{
			"status":     "unlinked",
			"updated_at": time.Now(),
		})

	if result.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "link not found"})
	}

	_ = utils.SyncExpenseJournalEntry(db.DB, req.ExpenseID)
	_ = utils.SyncBankTransactionJournalEntry(db.DB, req.TransactionID)
	utils.RunReconciliation()
	broadcastReconciliationSync()

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "successfully unlinked expense",
	})
}

// MarkExpenseAsCash flags an Expense's tender as "cash" so it doesn't need reconciliation.
func MarkExpenseAsCash(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	id := c.Params("id")

	var expense models.Expense
	if err := db.DB.Where("id = ?", id).First(&expense).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Expense not found",
		})
	}
	if expense.ReviewStatus == "DELETED" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Cannot mark a deleted expense as cash.",
		})
	}
	if utils.IsDateInClosedPeriod(expense.Timestamp) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot modify an expense in a closed accounting period.",
		})
	}

	if err := db.DB.Transaction(func(tx *gorm.DB) error {
		// Delete any bank transaction links since cash expenses settle out-of-band
		if err := tx.Where("expense_id = ?", expense.ID).Delete(&models.ExpenseBankTransaction{}).Error; err != nil {
			return err
		}
		return tx.Model(&expense).Updates(map[string]interface{}{
			"tender":            "cash",
			"allocation_status": "BALANCED",
			"payment_status":    "PAID",
		}).Error
	}); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to mark expense as cash"})
	}

	_ = utils.SyncExpenseJournalEntry(db.DB, expense.ID)
	utils.RunReconciliation()
	broadcastReconciliationSync()

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "successfully marked expense tender as cash",
	})
}

func unlinkedScoreOrder(dateCol string, absDollars float64, parsedDate *time.Time) clause.Expr {
	if parsedDate != nil {
		formattedDate := parsedDate.Format("2006-01-02 15:04:05")
		if db.DB != nil && db.DB.Dialector.Name() == "sqlite" {
			return clause.Expr{
				SQL:  fmt.Sprintf("(ABS(ABS(amount) - ?) * 100) + ABS(JULIANDAY(%s) - JULIANDAY(?)) ASC", dateCol),
				Vars: []interface{}{absDollars, formattedDate},
			}
		}
		return clause.Expr{
			SQL:  fmt.Sprintf("(ABS(ABS(amount) - ?) * 100) + ABS(EXTRACT(EPOCH FROM (%s - ?::timestamp)) / 86400.0) ASC", dateCol),
			Vars: []interface{}{absDollars, formattedDate},
		}
	}
	return clause.Expr{
		SQL:  "ABS(ABS(amount) - ?) ASC",
		Vars: []interface{}{absDollars},
	}
}

// GetUnlinkedItems fetches unlinked items with pagination, search, and "best match" sorting.
func GetUnlinkedItems(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	type QueryParam struct {
		Search       string  `query:"search"`
		Page         int     `query:"page"`
		Limit        int     `query:"limit"`
		TargetAmount float64 `query:"targetAmount"`
		TargetDate   string  `query:"targetDate"`
		StartDate    string  `query:"startDate"`
		EndDate      string  `query:"endDate"`
	}
	var params QueryParam
	if err := c.Bind().Query(&params); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid query params"})
	}

	page := params.Page
	if page < 1 {
		page = 1
	}
	limit := params.Limit
	if limit < 1 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	offset := (page - 1) * limit

	// Base queries: exclude items already OVER_ALLOCATED (they cannot accept more links)
	txQuery := db.DB.Model(&models.BankTransaction{}).
		Where(needsAttentionClause).
		Where("COALESCE(allocation_status, '') != 'OVER_ALLOCATED'")
	expQuery := db.DB.Model(&models.Expense{}).
		Where(notCashClause).
		Where(needsAttentionClause).
		Where("COALESCE(allocation_status, '') != 'OVER_ALLOCATED'")

	// Date Range
	txQuery = ApplyDateRange(txQuery, "date", params.StartDate, params.EndDate)
	expQuery = ApplyDateRange(expQuery, "timestamp", params.StartDate, params.EndDate)

	// Search (case-insensitive portable LIKE + exact dollar lookup against decimal(12,2) column)
	if params.Search != "" {
		searchStr := strings.TrimSpace(params.Search)
		searchLower := "%" + strings.ToLower(searchStr) + "%"
		if val, err := strconv.ParseFloat(strings.TrimPrefix(searchStr, "$"), 64); err == nil {
			targetDollars := models.NewMoney(val).Abs().Dollars()
			txQuery = txQuery.Where("LOWER(description) LIKE ? OR ABS(ABS(amount) - ?) < 0.005", searchLower, targetDollars)
			expQuery = expQuery.Where("LOWER(vendor) LIKE ? OR LOWER(description) LIKE ? OR ABS(ABS(amount) - ?) < 0.005", searchLower, searchLower, targetDollars)
		} else {
			txQuery = txQuery.Where("LOWER(description) LIKE ?", searchLower)
			expQuery = expQuery.Where("LOWER(vendor) LIKE ? OR LOWER(description) LIKE ?", searchLower, searchLower)
		}
	}

	// Counts
	var totalTxs int64
	var totalExps int64
	txQuery.Count(&totalTxs)
	expQuery.Count(&totalExps)

	// Sorting: Sort by match score if target amounts/dates are provided and user is not actively searching/filtering.
	isSearchingOrFiltering := params.Search != "" || params.StartDate != "" || params.EndDate != ""
	if !isSearchingOrFiltering && (params.TargetAmount != 0 || params.TargetDate != "") {
		absDollars := models.NewMoney(params.TargetAmount).Abs().Dollars()

		var parsedTargetDate *time.Time
		if params.TargetDate != "" {
			cleanDate := strings.TrimSpace(params.TargetDate)
			if t, err := time.Parse("2006-01-02", cleanDate); err == nil {
				parsedTargetDate = &t
			} else if t, err := time.Parse(time.RFC3339, cleanDate); err == nil {
				parsedTargetDate = &t
			}
		}

		txQuery = txQuery.Order(unlinkedScoreOrder("date", absDollars, parsedTargetDate))
		expQuery = expQuery.Order(unlinkedScoreOrder("timestamp", absDollars, parsedTargetDate))
	} else {
		txQuery = txQuery.Order("date DESC")
		expQuery = expQuery.Order("timestamp DESC")
	}

	// Fetch
	var txs []models.BankTransaction
	txQuery.Preload("ChartAccount").Preload("DirectSplits").Preload("DirectSplits.ChartAccount").Offset(offset).Limit(limit).Find(&txs)

	var expenses []models.Expense
	expQuery.Preload("Receipts").Preload("LineItems").Preload("LineItems.ChartAccount").Preload("ChartAccount").Offset(offset).Limit(limit).Find(&expenses)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":        "success",
		"transactions":  txs,
		"totalTxs":      totalTxs,
		"expenses":      expenses,
		"totalExpenses": totalExps,
		"page":          page,
		"limit":         limit,
	})
}

// ValidateAccountForRole checks if an account is active and matches one of the allowed types.
func ValidateAccountForRole(acc *models.ChartAccount, allowedTypes ...string) error {
	if acc == nil {
		return nil
	}
	if !acc.Active {
		return fmt.Errorf("cannot assign deactivated account '%s' (%s)", acc.Name, acc.Code)
	}
	for _, t := range allowedTypes {
		if acc.Type == t {
			return nil
		}
	}
	return fmt.Errorf("account must be one of %v, but '%s' is %s", allowedTypes, acc.Name, acc.Type)
}

// ValidateCreateAndLinkRoles validates account types for creating linked items.
// When itemType is "receipt", a bank account (ASSET or LIABILITY) is required, and category (if provided) must be EXPENSE or REVENUE.
// When itemType is "transaction", category must be EXPENSE.
func ValidateCreateAndLinkRoles(itemType string, bankAcc *models.ChartAccount, catAcc *models.ChartAccount) error {
	switch itemType {
	case "receipt":
		if bankAcc == nil {
			return errors.New("bank account is required when creating a transaction")
		}
		if err := ValidateAccountForRole(bankAcc, "ASSET", "LIABILITY"); err != nil {
			return fmt.Errorf("bank account error: %w", err)
		}
		if catAcc != nil {
			if err := ValidateAccountForRole(catAcc, "EXPENSE", "REVENUE"); err != nil {
				return fmt.Errorf("category error: %w", err)
			}
		}
		return nil
	case "transaction":
		if catAcc != nil {
			if err := ValidateAccountForRole(catAcc, "EXPENSE"); err != nil {
				return fmt.Errorf("category error: %w", err)
			}
		}
		return nil
	}
	return fmt.Errorf("unknown link type: %s", itemType)
}

// CreateAndLink creates a new Transaction or Expense and immediately links it.
// If any step fails, the creation is rolled back (atomic).
func CreateAndLink(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	type createLinkReq struct {
		Type                   string                 `json:"type"`     // "transaction" or "receipt"
		TargetID               uint                   `json:"targetId"` // The ID of the item being linked to
		OverrideChartAccountID *uint                  `json:"overrideChartAccountId"`
		Timestamp              time.Time              `json:"timestamp"` // for expense
		Date                   time.Time              `json:"date"`      // for transaction
		Vendor                 string                 `json:"vendor"`
		Description            string                 `json:"description"`
		Amount                 models.Money           `json:"amount"`
		Subtotal               models.Money           `json:"subtotal"`
		TaxAmount              models.Money           `json:"taxAmount"`
		TipAmount              models.Money           `json:"tipAmount"`
		DiscountAmount         models.Money           `json:"discountAmount"`
		Tender                 string                 `json:"tender"`
		TransactionType        string                 `json:"transactionType"`
		Notes                  string                 `json:"notes"`
		ChartAccountID         *uint                  `json:"chartAccountId"`    // Bank Account for transaction / Category for expense
		CategoryAccountID      *uint                  `json:"categoryAccountId"` // Category for transaction
		LineItems              []ExpenseLineItemInput `json:"lineItems"`
		Force                  bool                   `json:"force"`
	}

	var req createLinkReq
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid payload"})
	}
	req.ChartAccountID = normalizeOptionalID(req.ChartAccountID)
	req.CategoryAccountID = normalizeOptionalID(req.CategoryAccountID)
	req.OverrideChartAccountID = normalizeOptionalID(req.OverrideChartAccountID)

	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	if req.Type != "transaction" && req.Type != "receipt" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "type must be 'transaction' or 'receipt'"})
	}
	if req.TargetID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "targetId is required"})
	}
	if req.Amount.Cents == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "amount must be non-zero"})
	}

	// Validate category / override account if provided
	checkAccount := func(acctID *uint, allowedTypes ...string) error {
		if acctID == nil {
			return nil
		}
		var acc models.ChartAccount
		if err := db.DB.First(&acc, *acctID).Error; err != nil {
			return errors.New("account not found")
		}
		// Allow valid expense-line Balance Sheet accounts (1200 Inventory, 1300 Equipment, 3110 Owner's Draw) when EXPENSE is among allowedTypes
		for _, t := range allowedTypes {
			if t == "EXPENSE" {
				if ValidateExpenseLineCategory(&acc) == nil {
					return nil
				}
				break
			}
		}
		return ValidateAccountForRole(&acc, allowedTypes...)
	}

	switch req.Type {
	case "transaction":
		if err := checkAccount(req.ChartAccountID, "EXPENSE"); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		if err := checkAccount(req.OverrideChartAccountID, "EXPENSE"); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		for i := range req.LineItems {
			req.LineItems[i].ChartAccountID = normalizeOptionalID(req.LineItems[i].ChartAccountID)
			if err := checkAccount(req.LineItems[i].ChartAccountID, "EXPENSE"); err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
			}
		}
	case "receipt":
		if req.ChartAccountID == nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Bank account is required when creating a transaction"})
		}
		if err := checkAccount(req.ChartAccountID, "ASSET", "LIABILITY"); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("Bank account error: %v", err)})
		}
		if err := checkAccount(req.CategoryAccountID, "EXPENSE", "REVENUE"); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("Category error: %v", err)})
		}
		if err := checkAccount(req.OverrideChartAccountID, "EXPENSE", "REVENUE"); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
	}

	var newExpenseID, newTxID uint

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		switch req.Type {
		case "transaction":
			var existingTx models.BankTransaction
			if err := tx.First(&existingTx, req.TargetID).Error; err != nil {
				return errors.New("TARGET_NOT_FOUND")
			}
			if existingTx.ReviewStatus == "PENDING" || existingTx.ReviewStatus == "IGNORED" || existingTx.ReviewStatus == "DELETED" {
				return errors.New("TARGET_INVALID_STATUS")
			}
			if utils.IsDateInClosedPeriod(existingTx.Date) || utils.IsDateInClosedPeriod(req.Timestamp) {
				return errors.New("CLOSED_PERIOD")
			}
			if utils.IsCashTender(req.Tender) {
				return errors.New("NO_CASH_LINKS")
			}
			if existingTx.Amount.Cents > 0 {
				return errors.New("NO_DEPOSIT_LINKS")
			}

			expAbs := req.Amount.Abs()
			linkedCents := sumLinkedExpenseAbsCents(tx, req.TargetID)
			if !req.Force && linkedCents+expAbs.Cents > existingTx.Amount.Abs().Cents {
				return errors.New("OVER_ALLOCATED")
			}

			expense := models.Expense{
				Timestamp:        req.Timestamp,
				Vendor:           req.Vendor,
				Description:      req.Description,
				Amount:           expAbs,
				Subtotal:         req.Subtotal.Abs(),
				TaxAmount:        req.TaxAmount.Abs(),
				TipAmount:        req.TipAmount.Abs(),
				DiscountAmount:   req.DiscountAmount.Abs(),
				AmountPaid:       expAbs,
				BalanceDue:       models.NewMoney(0),
				PaymentStatus:    "PAID",
				Tender:           utils.NormalizeTender(req.Tender),
				ChartAccountID:   req.ChartAccountID,
				Notes:            req.Notes,
				AllocationStatus: "UNLINKED",
				ReviewStatus:     "APPROVED",
			}

			var txLinkCount int64
			tx.Model(&models.ExpenseBankTransaction{}).Where("bank_transaction_id = ? AND status = 'confirmed'", req.TargetID).Count(&txLinkCount)

			if len(req.LineItems) > 0 {
				for idx, in := range req.LineItems {
					desc := strings.TrimSpace(in.Description)
					if desc == "" {
						desc = req.Description
						if desc == "" {
							desc = req.Vendor
						}
					}
					qty := in.Quantity
					if qty <= 0 {
						qty = 1
					}
					expense.LineItems = append(expense.LineItems, models.ExpenseLineItem{
						LineOrder:      idx,
						Description:    desc,
						Quantity:       qty,
						UnitPrice:      in.UnitPrice.Abs(),
						Amount:         in.Amount.Abs(),
						IsTaxExempt:    in.IsTaxExempt,
						IsPersonal:     in.IsPersonal,
						IsUnknownItem:  in.IsUnknownItem,
						ChartAccountID: in.ChartAccountID,
					})
				}
			}

			sys := utils.LoadSystemAccountIDs(tx)
			utils.RecalculateExpenseLineAllocations(&expense, sys.OwnerDrawID)
			isMultiCategoryExpense := len(expense.LineItems) > 1 && expense.ChartAccountID == nil

			if req.OverrideChartAccountID != nil {
				existingTx.CategoryAccountID = req.OverrideChartAccountID
				expense.ChartAccountID = req.OverrideChartAccountID
				if len(expense.LineItems) <= 1 && len(expense.LineItems) > 0 {
					expense.LineItems[0].ChartAccountID = req.OverrideChartAccountID
				}
				tx.Omit(clause.Associations).Save(&existingTx)
			} else if txLinkCount == 0 {
				if isMultiCategoryExpense {
					existingTx.CategoryAccountID = nil
					tx.Omit(clause.Associations).Save(&existingTx)
				} else if existingTx.CategoryAccountID != nil && expense.ChartAccountID != nil {
					if *existingTx.CategoryAccountID != *expense.ChartAccountID {
						return errors.New("CATEGORY_MISMATCH")
					}
				} else if existingTx.CategoryAccountID != nil && expense.ChartAccountID == nil {
					if err := checkAccount(existingTx.CategoryAccountID, "EXPENSE"); err != nil {
						return fmt.Errorf("transaction category error: %w", err)
					}
					expense.ChartAccountID = existingTx.CategoryAccountID
					for liIdx := range expense.LineItems {
						if !expense.LineItems[liIdx].IsUnknownItem && expense.LineItems[liIdx].ChartAccountID == nil {
							expense.LineItems[liIdx].ChartAccountID = existingTx.CategoryAccountID
						}
					}
				} else if expense.ChartAccountID != nil && existingTx.CategoryAccountID == nil {
					existingTx.CategoryAccountID = expense.ChartAccountID
					tx.Omit(clause.Associations).Save(&existingTx)
				}
			} else {
				if !isMultiCategoryExpense && expense.ChartAccountID == nil && existingTx.CategoryAccountID != nil {
					if err := checkAccount(existingTx.CategoryAccountID, "EXPENSE"); err != nil {
						return fmt.Errorf("transaction category error: %w", err)
					}
					expense.ChartAccountID = existingTx.CategoryAccountID
					for liIdx := range expense.LineItems {
						if !expense.LineItems[liIdx].IsUnknownItem && expense.LineItems[liIdx].ChartAccountID == nil {
							expense.LineItems[liIdx].ChartAccountID = existingTx.CategoryAccountID
						}
					}
				}
			}

			if err := tx.Create(&expense).Error; err != nil {
				return err
			}
			newExpenseID = expense.ID
			newTxID = req.TargetID
		case "receipt":
			var existingExp models.Expense
			if err := tx.First(&existingExp, req.TargetID).Error; err != nil {
				return errors.New("TARGET_NOT_FOUND")
			}
			if existingExp.ReviewStatus == "PENDING" || existingExp.ReviewStatus == "IGNORED" || existingExp.ReviewStatus == "DELETED" {
				return errors.New("TARGET_INVALID_STATUS")
			}
			if utils.IsDateInClosedPeriod(existingExp.Timestamp) || utils.IsDateInClosedPeriod(req.Date) {
				return errors.New("CLOSED_PERIOD")
			}
			if utils.IsCashTender(existingExp.Tender) {
				return errors.New("NO_CASH_LINKS")
			}
			if req.Amount.Cents > 0 {
				return errors.New("NO_DEPOSIT_LINKS")
			}

			var expLinkCount int64
			tx.Model(&models.ExpenseBankTransaction{}).Where("expense_id = ? AND status = 'confirmed'", req.TargetID).Count(&expLinkCount)

			var receiptCount int64
			tx.Model(&models.Receipt{}).Where("expense_id = ?", req.TargetID).Count(&receiptCount)
			if receiptCount > 1 && expLinkCount > 0 {
				return errors.New("MULTI_RECEIPT_SPLIT")
			}

			effectiveCatID := req.CategoryAccountID
			if effectiveCatID == nil {
				effectiveCatID = existingExp.ChartAccountID
			}
			if effectiveCatID != nil {
				if err := checkAccount(effectiveCatID, "EXPENSE", "REVENUE"); err != nil {
					return fmt.Errorf("category account error: %w", err)
				}
			}

			txType := strings.ToUpper(strings.TrimSpace(req.TransactionType))
			if txType == "" {
				txType = "DEBIT"
			}
			txMoney := models.Money{Cents: -req.Amount.Abs().Cents}

			bankTx := models.BankTransaction{
				Date:              req.Date,
				Description:       req.Description,
				Amount:            txMoney,
				TransactionType:   txType,
				ChartAccountID:    req.ChartAccountID,
				CategoryAccountID: effectiveCatID,
				Notes:             req.Notes,
				FITID:             fmt.Sprintf("MANUAL-%d", time.Now().UnixNano()),
				AllocationStatus:  "UNLINKED",
				ReviewStatus:      "APPROVED",
				IsManual:          true,
			}

			linkedTxCents := sumLinkedTxAbsCents(tx, existingExp.ID)
			if !req.Force && (linkedTxCents+txMoney.Abs().Cents) > existingExp.Amount.Abs().Cents {
				return errors.New("OVER_ALLOCATED_EXPENSE")
			}

			if err := tx.Create(&bankTx).Error; err != nil {
				return err
			}
			newTxID = bankTx.ID
			newExpenseID = req.TargetID

			if req.OverrideChartAccountID != nil {
				bankTx.CategoryAccountID = req.OverrideChartAccountID
				existingExp.ChartAccountID = req.OverrideChartAccountID
				tx.Omit(clause.Associations).Save(&bankTx)
				tx.Omit(clause.Associations).Save(&existingExp)
			} else if expLinkCount == 0 {
				if bankTx.CategoryAccountID != nil && existingExp.ChartAccountID != nil {
					if *bankTx.CategoryAccountID != *existingExp.ChartAccountID {
						return errors.New("CATEGORY_MISMATCH")
					}
				} else if bankTx.CategoryAccountID != nil && existingExp.ChartAccountID == nil {
					existingExp.ChartAccountID = bankTx.CategoryAccountID
					tx.Omit(clause.Associations).Save(&existingExp)
				} else if existingExp.ChartAccountID != nil && bankTx.CategoryAccountID == nil {
					bankTx.CategoryAccountID = existingExp.ChartAccountID
					tx.Omit(clause.Associations).Save(&bankTx)
				}
			} else {
				if bankTx.CategoryAccountID == nil && existingExp.ChartAccountID != nil {
					bankTx.CategoryAccountID = existingExp.ChartAccountID
					tx.Omit(clause.Associations).Save(&bankTx)
				}
				if bankTx.CategoryAccountID != nil && existingExp.ChartAccountID != nil && *bankTx.CategoryAccountID != *existingExp.ChartAccountID {
					return errors.New("CATEGORY_MISMATCH")
				}
			}
		}

		// Delete any existing row (e.g. "suggested")
		tx.Where("expense_id = ? AND bank_transaction_id = ?", newExpenseID, newTxID).
			Delete(&models.ExpenseBankTransaction{})

		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "expense_id"}, {Name: "bank_transaction_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"status", "allocated_amount", "updated_at"}),
		}).Create(&models.ExpenseBankTransaction{
			ExpenseID:         newExpenseID,
			BankTransactionID: newTxID,
			Status:            "confirmed",
			AllocatedAmount:   req.Amount.Abs(),
			UpdatedAt:         time.Now(),
		}).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		switch err.Error() {
		case "TARGET_NOT_FOUND":
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Target item not found"})
		case "TARGET_INVALID_STATUS":
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot link to an item that is pending review or ignored"})
		case "CLOSED_PERIOD":
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot modify items in a closed accounting period"})
		case "NO_CASH_LINKS":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot link a cash expense to a bank transaction"})
		case "NO_DEPOSIT_LINKS":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot link an expense to a deposit/income transaction"})
		case "MULTI_RECEIPT_SPLIT":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "This expense has multiple receipt files and is already linked to a transaction. Split-payment links are only allowed for single-receipt expenses."})
		case "OVER_ALLOCATED":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error":   "OVER_ALLOCATED",
				"message": "This link would over-allocate the transaction. The transaction amount is less than the sum of the linked expenses.",
			})
		case "OVER_ALLOCATED_EXPENSE":
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error":   "OVER_ALLOCATED",
				"message": "The transaction amount you are creating is smaller than the expense you are linking it to.",
			})
		case "CATEGORY_MISMATCH":
			var txAcc, expAcc models.ChartAccount
			if req.Type == "transaction" {
				var existingTx models.BankTransaction
				db.DB.First(&existingTx, req.TargetID)
				if existingTx.CategoryAccountID != nil {
					db.DB.First(&txAcc, *existingTx.CategoryAccountID)
				}
				if req.ChartAccountID != nil {
					db.DB.First(&expAcc, *req.ChartAccountID)
				}
			} else {
				var exp models.Expense
				db.DB.First(&exp, req.TargetID)
				catID := req.CategoryAccountID
				if catID == nil {
					catID = req.OverrideChartAccountID
				}
				if catID != nil {
					db.DB.First(&txAcc, *catID)
				}
				if exp.ChartAccountID != nil {
					db.DB.First(&expAcc, *exp.ChartAccountID)
				}
			}
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error":               "CATEGORY_MISMATCH",
				"message":             "The Bank Transaction and Expense have different categories. Which one should both items use?",
				"transactionCategory": txAcc,
				"expenseCategory":     expAcc,
			})
		default:
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create and link items: " + err.Error()})
		}
	}

	_ = utils.SyncExpenseJournalEntry(db.DB, newExpenseID)
	_ = utils.SyncBankTransactionJournalEntry(db.DB, newTxID)
	utils.RunReconciliation()
	broadcastReconciliationSync()

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":        "successfully created and linked",
		"expenseId":     newExpenseID,
		"transactionId": newTxID,
	})
}

// LinkExpenseToInvoice associates an expense/receipt with a client invoice (e.g. billable expense or project receipt).
func LinkExpenseToInvoice(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	type linkInvReq struct {
		ExpenseID uint `json:"expenseId"`
		InvoiceID uint `json:"invoiceId"`
	}
	var req linkInvReq
	if err := c.Bind().JSON(&req); err != nil || req.ExpenseID == 0 || req.InvoiceID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "expenseId and invoiceId are required"})
	}

	var expense models.Expense
	if err := db.DB.First(&expense, req.ExpenseID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Expense not found"})
	}
	if expense.ReviewStatus == "DELETED" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot link a deleted expense to an invoice"})
	}
	if utils.IsDateInClosedPeriod(expense.Timestamp) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot modify an expense in a closed accounting period."})
	}

	var invoice models.Invoice
	if err := db.DB.First(&invoice, req.InvoiceID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}
	if invoice.Status == "VOID" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot link an expense to a VOID invoice"})
	}

	if err := db.DB.Model(&expense).Update("invoice_id", invoice.ID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to link expense to invoice"})
	}

	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("INVOICES_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":    "success",
		"expenseId": expense.ID,
		"invoiceId": invoice.ID,
	})
}

// UnlinkExpenseFromInvoice removes the invoice association from an expense/receipt.
func UnlinkExpenseFromInvoice(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	type unlinkInvReq struct {
		ExpenseID uint `json:"expenseId"`
	}
	var req unlinkInvReq
	if err := c.Bind().JSON(&req); err != nil || req.ExpenseID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "expenseId is required"})
	}

	var expense models.Expense
	if err := db.DB.First(&expense, req.ExpenseID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Expense not found"})
	}
	if utils.IsDateInClosedPeriod(expense.Timestamp) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot modify an expense in a closed accounting period."})
	}

	if err := db.DB.Model(&expense).Update("invoice_id", nil).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to unlink expense from invoice"})
	}

	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("INVOICES_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":    "success",
		"expenseId": expense.ID,
	})
}

// PairInterAccountTransfer pairs an outflow transaction on one bank/card account with an inflow transaction
// on another bank/card account so only 1 canonical transfer JournalEntry is posted (zero double-counting).
func PairInterAccountTransfer(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	var req struct {
		OutflowTransactionID uint `json:"outflowTransactionId"`
		InflowTransactionID  uint `json:"inflowTransactionId"`
	}
	if err := c.Bind().JSON(&req); err != nil || req.OutflowTransactionID == 0 || req.InflowTransactionID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "outflowTransactionId and inflowTransactionId are required"})
	}
	if req.OutflowTransactionID == req.InflowTransactionID {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "cannot pair a transaction with itself"})
	}

	var outflowTx, inflowTx models.BankTransaction
	if err := db.DB.First(&outflowTx, req.OutflowTransactionID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "outflow transaction not found"})
	}
	if err := db.DB.First(&inflowTx, req.InflowTransactionID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "inflow transaction not found"})
	}

	// Swap if caller passed inflow/outflow in reverse order
	if outflowTx.Amount.Cents > 0 && inflowTx.Amount.Cents < 0 {
		outflowTx, inflowTx = inflowTx, outflowTx
	}

	if outflowTx.Amount.Cents >= 0 || inflowTx.Amount.Cents <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "one transaction must be an outflow (< 0) and one must be an inflow (> 0)"})
	}
	if outflowTx.Amount.Abs().Cents != inflowTx.Amount.Abs().Cents {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "transfer legs must have equal absolute dollar amounts"})
	}
	if outflowTx.ChartAccountID == nil || inflowTx.ChartAccountID == nil || *outflowTx.ChartAccountID == *inflowTx.ChartAccountID {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "transfer legs must belong to two distinct bank/card accounts"})
	}
	if utils.IsDateInClosedPeriod(outflowTx.Date) || utils.IsDateInClosedPeriod(inflowTx.Date) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot pair transactions in a closed accounting period."})
	}

	if err := db.DB.Transaction(func(tx *gorm.DB) error {
		outflowID := outflowTx.ID
		inflowID := inflowTx.ID
		if err := tx.Model(&models.BankTransaction{}).Where("id = ?", outflowID).Updates(map[string]interface{}{
			"paired_transaction_id": inflowID,
			"category_account_id":   inflowTx.ChartAccountID,
			"allocation_status":     "BALANCED",
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.BankTransaction{}).Where("id = ?", inflowID).Updates(map[string]interface{}{
			"paired_transaction_id": outflowID,
			"category_account_id":   outflowTx.ChartAccountID,
			"allocation_status":     "BALANCED",
		}).Error; err != nil {
			return err
		}
		return nil
	}); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to pair transfer: " + err.Error()})
	}

	_ = utils.SyncBankTransactionJournalEntry(db.DB, outflowTx.ID)
	_ = utils.SyncBankTransactionJournalEntry(db.DB, inflowTx.ID)
	broadcastReconciliationSync()

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":               "success",
		"outflowTransactionId": outflowTx.ID,
		"inflowTransactionId":  inflowTx.ID,
	})
}

// GetStatementReconciliation returns statement reconciliation summary (beginning balance, ending balance, cleared sum, difference).
func GetStatementReconciliation(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	id := c.Params("id")
	var stmt models.BankStatement
	if err := db.DB.Preload("ChartAccount").Preload("Transactions").First(&stmt, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Bank statement not found"})
	}

	var beginningCents int64
	if stmt.ChartAccount != nil {
		beginningCents = stmt.ChartAccount.OpeningBalance.Cents
	}

	var clearedCents int64
	for _, tx := range stmt.Transactions {
		if tx.ReviewStatus == "DELETED" || tx.ReviewStatus == "IGNORED" {
			continue
		}
		clearedCents += tx.Amount.Cents
	}

	computedEndingCents := beginningCents + clearedCents
	var endingCents int64
	if stmt.EndingBalance != nil {
		endingCents = stmt.EndingBalance.Cents
	}
	diffCents := endingCents - computedEndingCents

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":           "success",
		"statement":        stmt,
		"beginningBalance": models.Money{Cents: beginningCents},
		"endingBalance":    models.Money{Cents: endingCents},
		"clearedNetAmount": models.Money{Cents: clearedCents},
		"computedEnding":   models.Money{Cents: computedEndingCents},
		"difference":       models.Money{Cents: diffCents},
		"isBalanced":       diffCents == 0,
	})
}

// FinishStatementReconciliation marks transactions on a bank statement as RECONCILED when difference == 0.
func FinishStatementReconciliation(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	id := c.Params("id")
	var stmt models.BankStatement
	if err := db.DB.Preload("ChartAccount").First(&stmt, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Bank statement not found"})
	}

	var req struct {
		BeginningBalance      *models.Money `json:"beginningBalance"`
		EndingBalance         *models.Money `json:"endingBalance"`
		ClearedTransactionIDs []uint        `json:"clearedTransactionIds"`
	}
	_ = c.Bind().JSON(&req)

	if req.EndingBalance != nil {
		stmt.EndingBalance = req.EndingBalance
		db.DB.Model(&stmt).Update("ending_balance", *req.EndingBalance)
	}

	beginningCents := int64(0)
	if req.BeginningBalance != nil {
		beginningCents = req.BeginningBalance.Cents
	} else if stmt.ChartAccount != nil {
		beginningCents = stmt.ChartAccount.OpeningBalance.Cents
	}

	var txs []models.BankTransaction
	if len(req.ClearedTransactionIDs) > 0 {
		db.DB.Where("id IN ? AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED')", req.ClearedTransactionIDs).Find(&txs)
	} else {
		db.DB.Where("bank_statement_id = ? AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED')", stmt.ID).Find(&txs)
	}

	var clearedCents int64
	var txIDs []uint
	for _, t := range txs {
		clearedCents += t.Amount.Cents
		txIDs = append(txIDs, t.ID)
	}

	var endingCents int64
	if stmt.EndingBalance != nil {
		endingCents = stmt.EndingBalance.Cents
	}
	diffCents := endingCents - (beginningCents + clearedCents)
	if diffCents != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error":      "STATEMENT_OUT_OF_BALANCE",
			"message":    fmt.Sprintf("Statement reconciliation is off by $%.2f. Beginning + Cleared Transactions must equal Ending Balance.", float64(diffCents)/100.0),
			"difference": models.Money{Cents: diffCents},
		})
	}

	if len(txIDs) > 0 {
		db.DB.Model(&models.BankTransaction{}).Where("id IN ?", txIDs).Updates(map[string]interface{}{
			"cleared_status":          "RECONCILED",
			"reconciled_statement_id": stmt.ID,
		})
	}

	broadcastReconciliationSync()
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":          "success",
		"statementId":     stmt.ID,
		"reconciledCount": len(txIDs),
		"endingBalance":   stmt.EndingBalance,
	})
}

// GetReconciliationWorkspace loads the beginning balance, uncleared/unreconciled lines, and past snapshots for an account.
func GetReconciliationWorkspace(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	accID := c.Query("chartAccountId")
	if strings.TrimSpace(accID) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "chartAccountId query parameter is required"})
	}

	var account models.ChartAccount
	if err := db.DB.First(&account, accID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Account not found"})
	}

	var history []models.StatementReconciliation
	db.DB.Where("chart_account_id = ?", account.ID).Order("statement_date DESC, id DESC").Find(&history)

	beginningCents := account.OpeningBalance.Cents
	if beginningCents == 0 {
		if obCents, _ := getAccountOpeningBalanceFromJE(db.DB, account); obCents != 0 {
			beginningCents = obCents
		}
	}
	var lastCompleted *models.StatementReconciliation
	for i := range history {
		if history[i].Status == "COMPLETED" {
			lastCompleted = &history[i]
			beginningCents = history[i].EndingBalance.Cents
			break
		}
	}

	var txs []models.BankTransaction
	q := db.DB.Preload("Category").
		Where("deleted_at IS NULL AND chart_account_id = ? AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED', 'PENDING')", account.ID).
		Where("COALESCE(cleared_status, 'UNRECONCILED') != 'RECONCILED'")
	if asOf := strings.TrimSpace(c.Query("statementDate")); asOf != "" {
		if parsed, err := parseDateFlexible(asOf); err == nil {
			endOfDay := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 23, 59, 59, 0, time.UTC)
			q = q.Where("date <= ?", endOfDay)
		}
	}
	q.Order("date ASC, id ASC").Find(&txs)

	return c.JSON(fiber.Map{
		"account":          account,
		"beginningBalance": models.Money{Cents: beginningCents},
		"lastCompleted":    lastCompleted,
		"transactions":     txs,
		"history":          history,
	})
}

// ListStatementReconciliations returns formal statement reconciliation history.
func ListStatementReconciliations(c fiber.Ctx) error {
	var list []models.StatementReconciliation
	q := db.DB.Preload("ChartAccount").Order("statement_date DESC, id DESC")
	if accID := c.Query("chartAccountId"); accID != "" {
		q = q.Where("chart_account_id = ?", accID)
	}
	if err := q.Find(&list).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"reconciliations": list})
}

// SaveStatementReconciliation saves an IN_PROGRESS or COMPLETED formal account reconciliation snapshot.
// When COMPLETED (requires Difference == $0.00), cleared transactions are marked RECONCILED and locked against mutation.
func SaveStatementReconciliation(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var req struct {
		ChartAccountID        uint          `json:"chartAccountId"`
		BankStatementID       *uint         `json:"bankStatementId"`
		StatementDate         string        `json:"statementDate"`
		BeginningBalance      *models.Money `json:"beginningBalance"`
		EndingBalance         models.Money  `json:"endingBalance"`
		ClearedTransactionIDs []uint        `json:"clearedTransactionIds"`
		Status                string        `json:"status"`
		Notes                 string        `json:"notes"`
	}
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	if req.ChartAccountID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "chartAccountId is required"})
	}

	var account models.ChartAccount
	if err := db.DB.First(&account, req.ChartAccountID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Account not found"})
	}

	stmtDate := time.Now().UTC()
	if strings.TrimSpace(req.StatementDate) != "" {
		parsed, err := parseDateFlexible(req.StatementDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid statementDate format"})
		}
		stmtDate = parsed
	}
	if utils.IsDateInClosedPeriod(stmtDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot save statement reconciliation in a closed accounting period"})
	}

	begCents := account.OpeningBalance.Cents
	if begCents == 0 {
		if obCents, _ := getAccountOpeningBalanceFromJE(db.DB, account); obCents != 0 {
			begCents = obCents
		}
	}
	if req.BeginningBalance != nil {
		begCents = req.BeginningBalance.Cents
	} else {
		var prev models.StatementReconciliation
		if err := db.DB.Where("chart_account_id = ? AND status = 'COMPLETED'", account.ID).Order("statement_date DESC, id DESC").First(&prev).Error; err == nil {
			begCents = prev.EndingBalance.Cents
		}
	}

	var txs []models.BankTransaction
	if len(req.ClearedTransactionIDs) > 0 {
		db.DB.Where("id IN ? AND chart_account_id = ? AND deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED', 'PENDING') AND COALESCE(cleared_status, 'UNRECONCILED') != 'RECONCILED'", req.ClearedTransactionIDs, account.ID).
			Find(&txs)
	}

	var depCents, payCents, rawNetCents int64
	var validIDs []uint
	for _, t := range txs {
		rawNetCents += t.Amount.Cents
		if t.Amount.Cents >= 0 {
			depCents += t.Amount.Cents
		} else {
			payCents += -t.Amount.Cents
		}
		validIDs = append(validIDs, t.ID)
	}

	var totalOpenCount int64
	db.DB.Model(&models.BankTransaction{}).
		Where("chart_account_id = ? AND deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED', 'PENDING') AND COALESCE(cleared_status, 'UNRECONCILED') != 'RECONCILED'", account.ID).
		Count(&totalOpenCount)
	unclearedCount := int(totalOpenCount) - len(validIDs)
	if unclearedCount < 0 {
		unclearedCount = 0
	}

	// For LIABILITY accounts (credit cards), negative bank_transaction amounts (charges) increase owed balance
	computedEnding := begCents + rawNetCents
	if account.Type == "LIABILITY" {
		computedEnding = begCents - rawNetCents
	}
	diffCents := req.EndingBalance.Cents - computedEnding

	status := strings.ToUpper(strings.TrimSpace(req.Status))
	if status == "" {
		status = "COMPLETED"
	}
	if status == "COMPLETED" && diffCents != 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error":          "STATEMENT_OUT_OF_BALANCE",
			"message":        fmt.Sprintf("Statement reconciliation is off by $%.2f. Difference must be $0.00 before finishing.", float64(diffCents)/100.0),
			"computedEnding": models.Money{Cents: computedEnding},
			"difference":     models.Money{Cents: diffCents},
		})
	}

	var rec models.StatementReconciliation
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		var completedAt *time.Time
		if status == "COMPLETED" {
			now := time.Now().UTC()
			completedAt = &now
		}
		rec = models.StatementReconciliation{
			ChartAccountID:   account.ID,
			BankStatementID:  req.BankStatementID,
			StatementDate:    stmtDate,
			BeginningBalance: models.Money{Cents: begCents},
			EndingBalance:    req.EndingBalance,
			ClearedDeposits:  models.Money{Cents: depCents},
			ClearedPayments:  models.Money{Cents: payCents},
			ComputedEnding:   models.Money{Cents: computedEnding},
			Difference:       models.Money{Cents: diffCents},
			ReconciledCount:  len(validIDs),
			UnclearedCount:   unclearedCount,
			Status:           status,
			Notes:            strings.TrimSpace(req.Notes),
			CompletedAt:      completedAt,
		}
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}

		if len(validIDs) > 0 {
			if status == "COMPLETED" {
				if err := tx.Model(&models.BankTransaction{}).Where("id IN ?", validIDs).Updates(map[string]interface{}{
					"cleared_status":          "RECONCILED",
					"reconciled_statement_id": rec.ID,
				}).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Model(&models.BankTransaction{}).Where("id IN ?", validIDs).Update("cleared_status", "CLEARED").Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("ChartAccount").First(&rec, rec.ID)
	broadcastReconciliationSync()
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"reconciliation": rec})
}

// ReopenStatementReconciliation unlocks transactions from a previously COMPLETED reconciliation snapshot.
func ReopenStatementReconciliation(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var rec models.StatementReconciliation
	if err := db.DB.First(&rec, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Reconciliation not found"})
	}
	if utils.IsDateInClosedPeriod(rec.StatementDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot reopen reconciliation in a closed accounting period"})
	}
	if rec.Status != "COMPLETED" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Only COMPLETED reconciliations can be reopened"})
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		rec.Status = "REOPENED"
		if err := tx.Save(&rec).Error; err != nil {
			return err
		}
		return tx.Model(&models.BankTransaction{}).
			Where("reconciled_statement_id = ?", rec.ID).
			Updates(map[string]interface{}{
				"cleared_status":          "CLEARED",
				"reconciled_statement_id": nil,
			}).Error
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	broadcastReconciliationSync()
	return c.JSON(fiber.Map{"reconciliation": rec})
}

// SettleProcessorClearing sweeps funds from 1090 Payment Processor Clearing or 1040 Undeposited Funds
// into a depository bank account, optionally booking a merchant settlement fee to 5810 Merchant Processing Fees.
func SettleProcessorClearing(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var req struct {
		SourceAccountID      uint         `json:"sourceAccountId"`
		DestinationAccountID uint         `json:"destinationAccountId"`
		BankTransactionID    *uint        `json:"bankTransactionId"`
		SettlementDate       string       `json:"settlementDate"`
		NetDepositAmount     models.Money `json:"netDepositAmount"`
		FeeAmount            models.Money `json:"feeAmount"`
		FeeAccountID         *uint        `json:"feeAccountId"`
		Description          string       `json:"description"`
	}
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	sys := utils.LoadSystemAccountIDs(db.DB)
	if req.SourceAccountID == 0 {
		req.SourceAccountID = sys.ProcessorClearingID
	}
	if req.SourceAccountID == 0 {
		req.SourceAccountID = sys.UndepositedFundsID
	}
	if req.DestinationAccountID == 0 {
		req.DestinationAccountID = sys.CheckingID
	}
	if req.SourceAccountID == 0 || req.DestinationAccountID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "sourceAccountId and destinationAccountId are required"})
	}

	settleDate := time.Now().UTC()
	if strings.TrimSpace(req.SettlementDate) != "" {
		parsed, err := parseDateFlexible(req.SettlementDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid settlementDate"})
		}
		settleDate = parsed
	}
	if utils.IsDateInClosedPeriod(settleDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot settle clearing funds in a closed accounting period"})
	}

	var bankTx models.BankTransaction
	var feeExpense *models.Expense
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		desc = "Payment Processor Payout Settlement"
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		srcID := req.SourceAccountID
		if req.BankTransactionID != nil && *req.BankTransactionID > 0 {
			if err := tx.First(&bankTx, *req.BankTransactionID).Error; err != nil {
				return fmt.Errorf("bank transaction not found")
			}
			if utils.IsDateInClosedPeriod(bankTx.Date) {
				return fmt.Errorf("linked bank transaction is in a closed accounting period")
			}
			if bankTx.Amount.Cents <= 0 {
				return fmt.Errorf("linked bank transaction must be a positive deposit")
			}
			bankTx.CategoryAccountID = &srcID
			bankTx.AllocationStatus = "BALANCED"
			bankTx.ReviewStatus = "APPROVED"
			if err := tx.Save(&bankTx).Error; err != nil {
				return err
			}
		} else {
			if req.NetDepositAmount.Cents <= 0 {
				return fmt.Errorf("netDepositAmount must be positive when no bankTransactionId is provided")
			}
			bankTx = models.BankTransaction{
				FITID:             fmt.Sprintf("SETTLE-%d", time.Now().UnixNano()),
				ChartAccountID:    &req.DestinationAccountID,
				CategoryAccountID: &srcID,
				Date:              settleDate,
				Description:       desc,
				Amount:            req.NetDepositAmount.Abs(),
				IsManual:          true,
				ReviewStatus:      "APPROVED",
				AllocationStatus:  "BALANCED",
			}
			if err := tx.Create(&bankTx).Error; err != nil {
				return err
			}
		}

		if err := utils.SyncBankTransactionJournalEntry(tx, bankTx.ID); err != nil {
			return err
		}

		if req.FeeAmount.Abs().Cents > 0 {
			feeCatID := sys.MerchantFeesID
			if req.FeeAccountID != nil && *req.FeeAccountID > 0 {
				feeCatID = *req.FeeAccountID
			}
			var feeCatPtr *uint
			if feeCatID > 0 {
				feeCatPtr = &feeCatID
			}
			srcPtr := srcID
			feeAmt := req.FeeAmount.Abs()
			exp := models.Expense{
				Timestamp:        bankTx.Date,
				Vendor:           "Payment Processor",
				Description:      desc + " — Processing Fee",
				Subtotal:         feeAmt,
				Amount:           feeAmt,
				AmountPaid:       feeAmt,
				PaymentStatus:    "PAID",
				PaymentAccountID: &srcPtr,
				ChartAccountID:   feeCatPtr,
				Tender:           "transfer",
				IsManual:         true,
				AllocationStatus: "BALANCED",
				ReviewStatus:     "APPROVED",
				LineItems: []models.ExpenseLineItem{
					{
						Description:     "Merchant Processing Fee",
						Quantity:        1,
						UnitPrice:       feeAmt,
						Amount:          feeAmt,
						TotalLineAmount: feeAmt,
						ChartAccountID:  feeCatPtr,
					},
				},
			}
			if err := tx.Create(&exp).Error; err != nil {
				return err
			}
			if err := utils.SyncExpenseJournalEntry(tx, exp.ID); err != nil {
				return err
			}
			feeExpense = &exp
		}
		return nil
	})
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	broadcastReconciliationSync()
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"status":          "success",
		"bankTransaction": bankTx,
		"feeExpense":      feeExpense,
	})
}
