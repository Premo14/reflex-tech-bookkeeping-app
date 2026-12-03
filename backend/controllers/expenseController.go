package controllers

import (
	"encoding/json"
	"fmt"
	"math"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/middleware"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// GetExpense fetches a single Expense and returns confirmed and suggested transaction
// links as separate arrays so the UI can distinguish them without ambiguity.
func GetExpense(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	id := c.Params("id")
	var expense models.Expense

	if err := db.DB.
		Preload("Receipts").
		Preload("ChartAccount").
		Preload("PaymentAccount").
		Preload("LineItems", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("LineItems.ChartAccount").
		Preload("Invoice").
		Preload("Invoice.CategoryAccount").
		First(&expense, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Expense not found"})
	}

	if len(expense.LineItems) == 0 {
		sys := utils.LoadSystemAccountIDs(db.DB)
		utils.RecalculateExpenseLineAllocations(&expense, sys.OwnerDrawID)
	}

	// Attach General Ledger JournalEntries for DetailDrawer inspector
	db.DB.Preload("Lines", func(gdb *gorm.DB) *gorm.DB {
		return gdb.Order("line_order ASC, id ASC")
	}).Preload("Lines.ChartAccount").
		Where("(source_type = 'EXPENSE' AND source_id = ?) OR id IN (SELECT jl.journal_entry_id FROM journal_lines jl WHERE jl.source_line_type = 'EXPENSE_LINE' AND jl.source_line_id IN (SELECT id FROM expense_line_items WHERE expense_id = ?))", expense.ID, expense.ID).
		Order("entry_date DESC, id DESC").
		Find(&expense.JournalEntries)

	// Load confirmed transactions — these are fully reconciled links.
	var confirmedTransactions []models.BankTransaction
	db.DB.Joins("JOIN expense_bank_transactions ebt ON ebt.bank_transaction_id = bank_transactions.id").
		Where("ebt.expense_id = ? AND ebt.status = ?", expense.ID, "confirmed").
		Preload("ChartAccount").Preload("Category").Preload("Expenses", func(db *gorm.DB) *gorm.DB {
			return db.Where("expenses.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = ?)", "confirmed").
				Order("expenses.timestamp ASC, expenses.id ASC")
		}).Preload("Expenses.Receipts").Preload("Expenses.ChartAccount").Preload("Expenses.LineItems.ChartAccount").
		Order("bank_transactions.date ASC, bank_transactions.id ASC").
		Find(&confirmedTransactions)

	// Load ranked suggested transactions (persisted reconciler guesses + scored open debit candidates).
	suggestedTransactionCandidates, suggestedTransactions := utils.FindExpenseMatchCandidates(db.DB, expense, confirmedTransactions)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":                         "success",
		"expense":                        expense,
		"confirmedTransactions":          confirmedTransactions,
		"suggestedTransactions":          suggestedTransactions,
		"suggestedTransactionCandidates": suggestedTransactionCandidates,
	})
}

// ValidateExpenseCategory verifies that an account is active and belongs to EXPENSE.
func ValidateExpenseCategory(acc *models.ChartAccount) error {
	if acc == nil {
		return nil
	}
	if !acc.Active {
		return fmt.Errorf("cannot assign deactivated expense category '%s' (%s)", acc.Name, acc.Code)
	}
	if acc.Type != "EXPENSE" {
		return fmt.Errorf("expense category must be an EXPENSE account (5xxx), but '%s' is an %s account (%s)", acc.Name, acc.Type, acc.Code)
	}
	return nil
}

// ValidateExpenseLineCategory verifies that a line item's account is active and is a valid purchase destination:
// 5xxx EXPENSE, 1200 Inventory, 1300 Equipment/Fixed Asset, 3110 Owner's Draw, or a non-card LIABILITY.
func ValidateExpenseLineCategory(acc *models.ChartAccount) error {
	if acc == nil {
		return nil
	}
	if !acc.Active {
		return fmt.Errorf("cannot assign deactivated account '%s' (%s)", acc.Name, acc.Code)
	}
	if acc.Type == "EXPENSE" {
		return nil
	}
	st := acc.SubType
	if st == "" {
		st = models.InferAccountSubType(acc.Code, acc.Type)
	}
	switch st {
	case "INVENTORY", "FIXED_ASSET", "OWNER_DRAW", "LOAN", "SALES_TAX_PAYABLE", "ACCRUED_LIABILITY":
		return nil
	}
	if acc.Code == "1200" || acc.Code == "1300" || acc.Code == "3110" {
		return nil
	}
	return fmt.Errorf("expense line category must be an EXPENSE (5xxx), Fixed Asset (1300), Inventory (1200), or Owner's Draw (3110) account, but '%s' is an %s account (%s)", acc.Name, acc.Type, acc.Code)
}

type ExpenseLineItemInput struct {
	ID             uint         `json:"id,omitempty"`
	Description    string       `json:"description"`
	Quantity       float64      `json:"quantity"`
	UnitPrice      models.Money `json:"unitPrice"`
	Amount         models.Money `json:"amount"`
	IsTaxExempt    bool         `json:"isTaxExempt"`
	IsPersonal     bool         `json:"isPersonal"`
	IsUnknownItem  bool         `json:"isUnknownItem"`
	ChartAccountID *uint        `json:"chartAccountId"`
	TaxRateID      *uint        `json:"taxRateId,omitempty"`
	InvoiceID      *uint        `json:"invoiceId,omitempty"`
}

func generateNextBillNumber(database *gorm.DB, dt time.Time) string {
	yr := dt.Year()
	if yr == 0 {
		yr = time.Now().UTC().Year()
	}
	var count int64
	database.Model(&models.Expense{}).Where("bill_number LIKE ?", fmt.Sprintf("BILL-%d-%%", yr)).Count(&count)
	seq := count + 1
	for {
		candidate := fmt.Sprintf("BILL-%d-%04d", yr, seq)
		var existing int64
		database.Model(&models.Expense{}).Where("bill_number = ?", candidate).Count(&existing)
		if existing == 0 {
			return candidate
		}
		seq++
	}
}

// CreateExpense creates a manually entered expense (parent container + 1..N child ExpenseLineItems).
func CreateExpense(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	type createInput struct {
		Date             *string                `json:"date"`
		Timestamp        *string                `json:"timestamp"`
		VendorID         *uint                  `json:"vendorId"`
		Vendor           string                 `json:"vendor"`
		Description      string                 `json:"description"`
		Subtotal         models.Money           `json:"subtotal"`
		Amount           models.Money           `json:"amount"`
		TaxAmount        models.Money           `json:"taxAmount"`
		TipAmount        models.Money           `json:"tipAmount"`
		DiscountAmount   models.Money           `json:"discountAmount"`
		PaymentStatus    string                 `json:"paymentStatus"`
		RecordType       string                 `json:"recordType"`
		BillNumber       string                 `json:"billNumber"`
		ReferenceNumber  string                 `json:"referenceNumber"`
		LedgerStatus     string                 `json:"ledgerStatus"`
		DueDate          *string                `json:"dueDate"`
		PaymentAccountID *uint                  `json:"paymentAccountId"`
		CurrencyCode     string                 `json:"currencyCode"`
		Tender           string                 `json:"tender"`
		IsRefund         bool                   `json:"isRefund"`
		ChartAccountID   *uint                  `json:"chartAccountId"`
		LineItems        []ExpenseLineItemInput `json:"lineItems"`
		Notes            string                 `json:"notes"`
	}

	var input createInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	var expenseTime time.Time
	dateStr := ""
	if input.Timestamp != nil && *input.Timestamp != "" {
		dateStr = *input.Timestamp
	} else if input.Date != nil && *input.Date != "" {
		dateStr = *input.Date
	}

	if dateStr != "" {
		if t, err := time.Parse(time.RFC3339, dateStr); err == nil {
			expenseTime = t
		} else if t, err := time.Parse("2006-01-02", dateStr); err == nil {
			expenseTime = t
		}
	}
	if expenseTime.IsZero() {
		expenseTime = time.Now().UTC()
	}

	// Guard against creating expenses in a closed period
	if utils.IsDateInClosedPeriod(expenseTime) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot create an expense in a closed accounting period.",
		})
	}

	if input.ChartAccountID != nil && *input.ChartAccountID > 0 {
		var account models.ChartAccount
		if err := db.DB.First(&account, *input.ChartAccountID).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Category account not found"})
		}
		if len(input.LineItems) == 0 {
			if err := ValidateExpenseCategory(&account); err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
			}
		} else if err := ValidateExpenseLineCategory(&account); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
	}

	var builtLines []models.ExpenseLineItem
	for idx, li := range input.LineItems {
		if li.ChartAccountID != nil && *li.ChartAccountID == 0 {
			li.ChartAccountID = nil
		}
		if li.ChartAccountID != nil {
			var acc models.ChartAccount
			if err := db.DB.First(&acc, *li.ChartAccountID).Error; err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("Line item %d account not found", idx+1)})
			}
			if err := ValidateExpenseLineCategory(&acc); err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("Line item %d: %s", idx+1, err.Error())})
			}
		}
		qty := li.Quantity
		if qty <= 0 {
			qty = 1
		}
		desc := strings.TrimSpace(li.Description)
		if desc == "" {
			desc = input.Description
		}
		if desc == "" {
			desc = input.Vendor
		}
		builtLines = append(builtLines, models.ExpenseLineItem{
			LineOrder:      idx,
			Description:    desc,
			Quantity:       qty,
			UnitPrice:      li.UnitPrice.Abs(),
			Amount:         li.Amount.Abs(),
			IsTaxExempt:    li.IsTaxExempt,
			IsPersonal:     li.IsPersonal,
			IsUnknownItem:  li.IsUnknownItem || utils.IsUnknownItemDescription(desc),
			TaxRateID:      li.TaxRateID,
			ChartAccountID: li.ChartAccountID,
			InvoiceID:      li.InvoiceID,
		})
	}

	normTender := utils.NormalizeTender(input.Tender)
	initialAllocation := "UNLINKED"
	if utils.IsCashTender(normTender) {
		initialAllocation = "BALANCED"
	}

	recordType := strings.ToUpper(strings.TrimSpace(input.RecordType))
	if recordType != "BILL" && recordType != "EXPENSE" {
		recordType = ""
	}
	paymentStatus := strings.ToUpper(strings.TrimSpace(input.PaymentStatus))
	if paymentStatus != "PAID" && paymentStatus != "UNPAID" && paymentStatus != "PARTIALLY_PAID" {
		if recordType == "BILL" {
			paymentStatus = "UNPAID"
		} else {
			paymentStatus = "PAID"
		}
	}
	if recordType == "" {
		if paymentStatus == "UNPAID" || paymentStatus == "PARTIALLY_PAID" {
			recordType = "BILL"
		} else {
			recordType = "EXPENSE"
		}
	}
	ledgerStatus := strings.ToUpper(strings.TrimSpace(input.LedgerStatus))
	if ledgerStatus != "DRAFT" {
		ledgerStatus = "POSTED"
	}
	billNumber := strings.TrimSpace(input.BillNumber)
	if recordType == "BILL" && billNumber == "" {
		billNumber = generateNextBillNumber(db.DB, expenseTime)
	}
	var dueDatePtr *time.Time
	if input.DueDate != nil && strings.TrimSpace(*input.DueDate) != "" {
		if t, err := time.Parse("2006-01-02", strings.TrimSpace(*input.DueDate)); err == nil {
			dueDatePtr = &t
		} else if t, err := time.Parse(time.RFC3339, strings.TrimSpace(*input.DueDate)); err == nil {
			dueDatePtr = &t
		}
	}

	currCode := strings.ToUpper(strings.TrimSpace(input.CurrencyCode))
	if currCode == "" {
		currCode = "USD"
	}

	amtPaid := input.Amount.Abs()
	var balDue models.Money
	if paymentStatus == "UNPAID" || paymentStatus == "PARTIALLY_PAID" {
		amtPaid = models.Money{Cents: 0}
		balDue = input.Amount.Abs()
	}

	resolvedVendor := strings.TrimSpace(input.Vendor)
	if input.VendorID != nil && *input.VendorID > 0 && resolvedVendor == "" {
		var v models.Vendor
		if err := db.DB.First(&v, *input.VendorID).Error; err == nil {
			resolvedVendor = v.Name
		}
	}

	expense := models.Expense{
		Timestamp:        expenseTime,
		VendorID:         input.VendorID,
		Vendor:           resolvedVendor,
		RawVendor:        resolvedVendor,
		Description:      input.Description,
		Subtotal:         input.Subtotal.Abs(),
		Amount:           input.Amount.Abs(),
		TaxAmount:        input.TaxAmount.Abs(),
		TipAmount:        input.TipAmount.Abs(),
		DiscountAmount:   input.DiscountAmount.Abs(),
		AmountPaid:       amtPaid,
		BalanceDue:       balDue,
		PaymentStatus:    paymentStatus,
		RecordType:       recordType,
		BillNumber:       billNumber,
		ReferenceNumber:  strings.TrimSpace(input.ReferenceNumber),
		DueDate:          dueDatePtr,
		PaymentAccountID: input.PaymentAccountID,
		CurrencyCode:     currCode,
		Tender:           normTender,
		IsRefund:         input.IsRefund,
		ChartAccountID:   input.ChartAccountID,
		LineItems:        builtLines,
		Notes:            input.Notes,
		IsManual:         true,
		AllocationStatus: initialAllocation,
		LedgerStatus:     ledgerStatus,
		ReviewStatus:     "APPROVED",
	}

	sys := utils.LoadSystemAccountIDs(db.DB)
	utils.RecalculateExpenseLineAllocations(&expense, sys.OwnerDrawID)

	// Evaluate bank rules (preserving explicit user-assigned categories)
	explicitLineCats := make([]*uint, len(expense.LineItems))
	explicitLinePersonal := make([]bool, len(expense.LineItems))
	for i := range expense.LineItems {
		expense.LineItems[i].RawDescription = expense.LineItems[i].Description
		explicitLineCats[i] = expense.LineItems[i].ChartAccountID
		explicitLinePersonal[i] = expense.LineItems[i].IsPersonal
	}
	utils.ApplyBankRulesToExpense(&expense, db.DB)
	if input.ChartAccountID != nil {
		expense.ChartAccountID = input.ChartAccountID
	}
	if len(explicitLineCats) == len(expense.LineItems) {
		for i := range expense.LineItems {
			if explicitLineCats[i] != nil {
				expense.LineItems[i].ChartAccountID = explicitLineCats[i]
			}
			if explicitLinePersonal[i] {
				expense.LineItems[i].IsPersonal = true
			}
		}
	}
	utils.RecalculateExpenseLineAllocations(&expense, sys.OwnerDrawID)

	if err := db.DB.Create(&expense).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create expense"})
	}

	_ = utils.SyncExpenseJournalEntry(db.DB, expense.ID)
	_ = db.DB.Preload("LineItems.ChartAccount").Preload("ChartAccount").Preload("PaymentAccount").First(&expense, expense.ID).Error

	utils.RunReconciliation()
	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("RECONCILIATION_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"status": "success", "expense": expense})
}

// GetExpenses fetches all expenses, optionally filtered by period or chart account.
//
// Optional query parameters:
//   - ?periodId=123    filter to expenses within that period's date range
//   - ?accountId=5     filter by ChartAccountID (which expense category)
func GetExpenses(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	accountId := c.Query("accountId")

	var expenses []models.Expense
	query := db.DB.Model(&models.Expense{}).Where("COALESCE(review_status, '') NOT IN ('IGNORED', 'DELETED')")

	// Filter by date range if provided
	query = ApplyDateRange(query, "timestamp", startDate, endDate)

	if accountId != "" {
		parsedID, err := strconv.ParseUint(accountId, 10, 32)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid accountId"})
		}
		accountIDs := GetAccountAndDescendantIDs(uint(parsedID))
		query = query.Where(
			"chart_account_id IN ? OR payment_account_id IN ? OR EXISTS (SELECT 1 FROM expense_line_items eli WHERE eli.expense_id = expenses.id AND eli.chart_account_id IN ?) OR id IN (SELECT ebt.expense_id FROM expense_bank_transactions ebt JOIN bank_transactions bt ON bt.id = ebt.bank_transaction_id WHERE ebt.status = 'confirmed' AND bt.chart_account_id IN ?)",
			accountIDs, accountIDs, accountIDs, accountIDs,
		)
	}

	search := strings.TrimSpace(c.Query("search"))
	if search != "" {
		lowerSearch := "%" + strings.ToLower(search) + "%"
		if val, err := strconv.ParseFloat(strings.TrimPrefix(search, "$"), 64); err == nil {
			absVal := math.Abs(val)
			query = query.Where(
				"LOWER(vendor) LIKE ? OR LOWER(description) LIKE ? OR LOWER(notes) LIKE ? OR ABS(amount - ?) < 0.005 OR EXISTS (SELECT 1 FROM expense_line_items eli WHERE eli.expense_id = expenses.id AND (LOWER(eli.description) LIKE ? OR ABS(eli.amount - ?) < 0.005 OR ABS(eli.total_line_amount - ?) < 0.005))",
				lowerSearch, lowerSearch, lowerSearch, absVal, lowerSearch, absVal, absVal,
			)
		} else {
			query = query.Where(
				"LOWER(vendor) LIKE ? OR LOWER(description) LIKE ? OR LOWER(notes) LIKE ? OR EXISTS (SELECT 1 FROM expense_line_items eli WHERE eli.expense_id = expenses.id AND LOWER(eli.description) LIKE ?)",
				lowerSearch, lowerSearch, lowerSearch, lowerSearch,
			)
		}
	}

	statusFilter := strings.ToUpper(strings.TrimSpace(c.Query("status")))
	switch statusFilter {
	case "NEEDS_ATTENTION":
		query = query.Where(notCashClause).Where(needsAttentionClause)
	case "UNLINKED":
		query = query.Where(notCashClause).Where("allocation_status IS NULL OR allocation_status = '' OR allocation_status = 'UNLINKED'")
	case "BALANCED":
		query = query.Where("allocation_status = 'BALANCED' OR " + isCashClause)
	case "PARTIALLY_ALLOCATED", "PARTIAL":
		query = query.Where("allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL')")
	case "OVER_ALLOCATED":
		query = query.Where("allocation_status = 'OVER_ALLOCATED'")
	case "UNCATEGORIZED":
		query = query.Where("chart_account_id IS NULL OR EXISTS (SELECT 1 FROM expense_line_items eli WHERE eli.expense_id = expenses.id AND (eli.chart_account_id IS NULL OR eli.is_unknown_item = true))")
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
	if limit > 200 {
		limit = 200
	}
	offset := (page - 1) * limit

	var total int64
	query.Count(&total)

	sortBy := strings.ToLower(strings.TrimSpace(c.Query("sortBy", "date")))
	sortOrder := strings.ToUpper(strings.TrimSpace(c.Query("sortOrder", "desc")))
	if sortOrder != "ASC" {
		sortOrder = "DESC"
	}
	secondaryOrder := "timestamp " + sortOrder

	priorityOrder := `CASE
		WHEN COALESCE(review_status, '') IN ('WARNINGS_IGNORED', 'IGNORED') THEN 5
		WHEN COALESCE(allocation_status, 'UNLINKED') = 'UNLINKED' AND has_suggestions = true THEN 0
		WHEN allocation_status = 'OVER_ALLOCATED' THEN 1
		WHEN allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL') THEN 2
		WHEN ` + notCashClause + ` AND COALESCE(allocation_status, 'UNLINKED') = 'UNLINKED' THEN 3
		ELSE 4
	END ASC, ` + secondaryOrder

	orderClause := priorityOrder
	if sortBy == "amount" {
		orderClause = "amount " + sortOrder + ", timestamp DESC"
	} else if sortOrder == "ASC" {
		orderClause = "timestamp ASC"
	}

	// Preload confirmed BankTransactions and child LineItems so the frontend has full line-item breakdowns
	query.Order(orderClause).
		Preload("Receipts").
		Preload("LineItems", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("LineItems.ChartAccount").
		Preload("PaymentAccount").
		Preload("BankTransactions", func(db *gorm.DB) *gorm.DB {
			return db.Where("bank_transactions.id IN (SELECT bank_transaction_id FROM expense_bank_transactions WHERE status = ?)", "confirmed")
		}).Preload("BankTransactions.Category").Preload("BankTransactions.ChartAccount").Preload("ChartAccount").Preload("Invoice").
		Offset(offset).Limit(limit).Find(&expenses)

	sys := utils.LoadSystemAccountIDs(db.DB)
	for i := range expenses {
		if len(expenses[i].LineItems) == 0 {
			utils.RecalculateExpenseLineAllocations(&expenses[i], sys.OwnerDrawID)
		}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":   "success",
		"expenses": expenses,
		"total":    total,
		"page":     page,
		"limit":    limit,
	})
}

// UpdateExpense allows updating fields on an expense, including its COA category.
func UpdateExpense(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	id := c.Params("id")
	var expense models.Expense

	if err := db.DB.First(&expense, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Expense not found"})
	}

	if utils.IsDateInClosedPeriod(expense.Timestamp) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot update an expense in a closed accounting period.",
		})
	}

	type updateInput struct {
		Vendor           *string                `json:"vendor"`
		Description      *string                `json:"description"`
		Subtotal         *models.Money          `json:"subtotal"`
		Amount           *models.Money          `json:"amount"`
		TaxAmount        *models.Money          `json:"taxAmount"`
		TipAmount        *models.Money          `json:"tipAmount"`
		DiscountAmount   *models.Money          `json:"discountAmount"`
		PaymentStatus    *string                `json:"paymentStatus"`
		RecordType       *string                `json:"recordType"`
		BillNumber       *string                `json:"billNumber"`
		ReferenceNumber  *string                `json:"referenceNumber"`
		LedgerStatus     *string                `json:"ledgerStatus"`
		DueDate          *string                `json:"dueDate"`
		PaymentAccountID *uint                  `json:"paymentAccountId"`
		CurrencyCode     *string                `json:"currencyCode"`
		Tender           *string                `json:"tender"`
		IsRefund         *bool                  `json:"isRefund"`
		Timestamp        *string                `json:"timestamp"`
		ChartAccountID   *uint                  `json:"chartAccountId"`
		LineItems        []ExpenseLineItemInput `json:"lineItems"`
		Notes            *string                `json:"notes"`
		Reason           *string                `json:"reason"`
	}

	var input updateInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	var raw map[string]interface{}
	_ = json.Unmarshal(c.Body(), &raw)

	updates := map[string]interface{}{}
	if input.Vendor != nil {
		updates["vendor"] = *input.Vendor
		expense.Vendor = *input.Vendor
	}
	if input.Description != nil {
		updates["description"] = *input.Description
		expense.Description = *input.Description
	}
	if input.Subtotal != nil {
		updates["subtotal"] = input.Subtotal.Abs()
		expense.Subtotal = input.Subtotal.Abs()
	}
	if input.Amount != nil {
		updates["amount"] = input.Amount.Abs()
		expense.Amount = input.Amount.Abs()
	}
	if input.TaxAmount != nil {
		updates["tax_amount"] = input.TaxAmount.Abs()
		expense.TaxAmount = input.TaxAmount.Abs()
	}
	if input.TipAmount != nil {
		updates["tip_amount"] = input.TipAmount.Abs()
		expense.TipAmount = input.TipAmount.Abs()
	}
	if input.DiscountAmount != nil {
		updates["discount_amount"] = input.DiscountAmount.Abs()
		expense.DiscountAmount = input.DiscountAmount.Abs()
	}
	if input.PaymentStatus != nil {
		ps := strings.ToUpper(strings.TrimSpace(*input.PaymentStatus))
		if ps == "PAID" || ps == "UNPAID" || ps == "PARTIALLY_PAID" {
			updates["payment_status"] = ps
			expense.PaymentStatus = ps
		}
	}
	if input.RecordType != nil {
		rt := strings.ToUpper(strings.TrimSpace(*input.RecordType))
		if rt == "BILL" || rt == "EXPENSE" {
			updates["record_type"] = rt
			expense.RecordType = rt
		}
	}
	if input.BillNumber != nil {
		bn := strings.TrimSpace(*input.BillNumber)
		updates["bill_number"] = bn
		expense.BillNumber = bn
	}
	if input.ReferenceNumber != nil {
		rn := strings.TrimSpace(*input.ReferenceNumber)
		updates["reference_number"] = rn
		expense.ReferenceNumber = rn
	}
	if input.LedgerStatus != nil {
		ls := strings.ToUpper(strings.TrimSpace(*input.LedgerStatus))
		if ls == "DRAFT" || ls == "POSTED" {
			updates["ledger_status"] = ls
			expense.LedgerStatus = ls
		}
	}
	if expense.RecordType == "" && (expense.PaymentStatus == "UNPAID" || expense.PaymentStatus == "PARTIALLY_PAID") {
		updates["record_type"] = "BILL"
		expense.RecordType = "BILL"
	}
	if expense.RecordType == "BILL" && strings.TrimSpace(expense.BillNumber) == "" {
		bn := generateNextBillNumber(db.DB, expense.Timestamp)
		updates["bill_number"] = bn
		expense.BillNumber = bn
	}
	if input.PaymentStatus != nil || input.Amount != nil {
		totalAbs := expense.Amount.Abs().Cents
		switch expense.PaymentStatus {
		case "PAID":
			updates["amount_paid"] = models.NewMoneyFromCents(totalAbs)
			updates["balance_due"] = models.NewMoneyFromCents(0)
			expense.AmountPaid = models.NewMoneyFromCents(totalAbs)
			expense.BalanceDue = models.NewMoneyFromCents(0)
		case "UNPAID", "PARTIALLY_PAID":
			paidCents := expense.AmountPaid.Abs().Cents
			if expense.PaymentStatus == "UNPAID" && input.PaymentStatus != nil {
				paidCents = 0
				updates["amount_paid"] = models.NewMoneyFromCents(0)
				expense.AmountPaid = models.NewMoneyFromCents(0)
			}
			balCents := totalAbs - paidCents
			if balCents < 0 {
				balCents = 0
			}
			updates["balance_due"] = models.NewMoneyFromCents(balCents)
			expense.BalanceDue = models.NewMoneyFromCents(balCents)
		}
	}
	if _, hasDueDate := raw["dueDate"]; hasDueDate {
		if input.DueDate == nil || strings.TrimSpace(*input.DueDate) == "" {
			updates["due_date"] = nil
			expense.DueDate = nil
		} else if t, pErr := time.Parse("2006-01-02", strings.TrimSpace(*input.DueDate)); pErr == nil {
			updates["due_date"] = t
			expense.DueDate = &t
		} else if t, pErr := time.Parse(time.RFC3339, strings.TrimSpace(*input.DueDate)); pErr == nil {
			updates["due_date"] = t
			expense.DueDate = &t
		}
	}
	if _, hasPayAcc := raw["paymentAccountId"]; hasPayAcc {
		if input.PaymentAccountID == nil || *input.PaymentAccountID == 0 {
			updates["payment_account_id"] = nil
			expense.PaymentAccountID = nil
		} else {
			updates["payment_account_id"] = input.PaymentAccountID
			expense.PaymentAccountID = input.PaymentAccountID
		}
	}
	if input.IsRefund != nil {
		updates["is_refund"] = *input.IsRefund
		expense.IsRefund = *input.IsRefund
	}
	if input.CurrencyCode != nil {
		updates["currency_code"] = *input.CurrencyCode
		expense.CurrencyCode = *input.CurrencyCode
	}
	if input.Tender != nil {
		normTender := utils.NormalizeTender(*input.Tender)
		updates["tender"] = normTender
		expense.Tender = normTender
		if utils.IsCashTender(normTender) {
			updates["allocation_status"] = "BALANCED"
			db.DB.Where("expense_id = ?", expense.ID).Delete(&models.ExpenseBankTransaction{})
		} else if utils.IsCashTender(expense.Tender) {
			// Changed from cash to non-cash: becomes UNLINKED
			updates["allocation_status"] = "UNLINKED"
		}
	}
	if input.Notes != nil {
		updates["notes"] = *input.Notes
		expense.Notes = *input.Notes
	}

	// Validate chartAccountId if provided, or support un-categorizing
	if _, exists := raw["chartAccountId"]; exists {
		if input.ChartAccountID != nil && *input.ChartAccountID > 0 {
			var account models.ChartAccount
			if err := db.DB.First(&account, *input.ChartAccountID).Error; err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Category account not found"})
			}
			if err := ValidateExpenseCategory(&account); err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
			}
			updates["chart_account_id"] = input.ChartAccountID

			// Sync category to linked bank transactions (1:1 or N:1) as long as the transaction isn't a 1:N split across multiple expenses
			var parentTxIDs []uint
			db.DB.Model(&models.ExpenseBankTransaction{}).
				Where("expense_id = ? AND status = 'confirmed'", expense.ID).
				Pluck("bank_transaction_id", &parentTxIDs)
			for _, parentTxID := range parentTxIDs {
				var siblingsCount int64
				db.DB.Model(&models.ExpenseBankTransaction{}).
					Where("bank_transaction_id = ? AND status = 'confirmed'", parentTxID).
					Count(&siblingsCount)
				if siblingsCount <= 1 {
					db.DB.Exec("UPDATE bank_transactions SET category_account_id = ? WHERE id = ?", input.ChartAccountID, parentTxID)
				}
			}
		} else {
			// Explicit null or 0 clears category
			updates["chart_account_id"] = nil
			var parentTxIDs []uint
			db.DB.Model(&models.ExpenseBankTransaction{}).
				Where("expense_id = ? AND status = 'confirmed'", expense.ID).
				Pluck("bank_transaction_id", &parentTxIDs)
			for _, parentTxID := range parentTxIDs {
				var siblingsCount int64
				db.DB.Model(&models.ExpenseBankTransaction{}).
					Where("bank_transaction_id = ? AND status = 'confirmed'", parentTxID).
					Count(&siblingsCount)
				if siblingsCount <= 1 {
					db.DB.Exec("UPDATE bank_transactions SET category_account_id = NULL WHERE id = ?", parentTxID)
				}
			}
		}
	}

	effectiveAmtCents := expense.Amount.Abs().Cents
	if input.Amount != nil {
		effectiveAmtCents = input.Amount.Abs().Cents
	}
	effectiveTimestamp := expense.Timestamp
	if input.Timestamp != nil && *input.Timestamp != "" {
		var newDate time.Time
		if t, err := time.Parse(time.RFC3339, *input.Timestamp); err == nil {
			newDate = t
		} else if t, err := time.Parse("2006-01-02", *input.Timestamp); err == nil {
			newDate = t
		}

		if !newDate.IsZero() {
			if utils.IsDateInClosedPeriod(newDate) {
				return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
					"error": "Cannot change expense date into a closed accounting period.",
				})
			}
			updates["timestamp"] = newDate
			effectiveTimestamp = newDate
		}
	}

	// Promote open-period PENDING missing-data receipts once edited with a valid non-zero amount and valid date.
	if expense.ReviewStatus == "PENDING" && !effectiveTimestamp.IsZero() && !utils.IsDateInClosedPeriod(effectiveTimestamp) && effectiveAmtCents > 0 {
		updates["review_status"] = "APPROVED"
	}

	if err := db.DB.Model(&expense).Updates(updates).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update expense"})
	}

	// Record an immutable OVERRIDE audit when the user supplied a change reason.
	if input.Reason != nil && strings.TrimSpace(*input.Reason) != "" {
		reasonText := strings.TrimSpace(*input.Reason)
		middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
			if ctx.Metadata == nil {
				ctx.Metadata = map[string]interface{}{}
			}
			ctx.Metadata["reason"] = reasonText
		})
		db.DB.Create(&models.ItemAuditLog{
			ItemType: "expense",
			ItemID:   expense.ID,
			Action:   "OVERRIDE",
			Reason:   reasonText,
			Note:     "Manual override recorded by user",
		})
	}

	// Reload updated header fields and synchronize child ExpenseLineItems
	_ = db.DB.Preload("LineItems").First(&expense, expense.ID).Error
	sys := utils.LoadSystemAccountIDs(db.DB)

	if _, hasLineItems := raw["lineItems"]; hasLineItems && len(input.LineItems) > 0 {
		var newLines []models.ExpenseLineItem
		for idx, li := range input.LineItems {
			if li.ChartAccountID != nil && *li.ChartAccountID == 0 {
				li.ChartAccountID = nil
			}
			if li.ChartAccountID != nil {
				var acc models.ChartAccount
				if err := db.DB.First(&acc, *li.ChartAccountID).Error; err != nil {
					return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("Line item %d account not found", idx+1)})
				}
				if err := ValidateExpenseLineCategory(&acc); err != nil {
					return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("Line item %d: %s", idx+1, err.Error())})
				}
			}
			qty := li.Quantity
			if qty <= 0 {
				qty = 1
			}
			desc := strings.TrimSpace(li.Description)
			if desc == "" {
				desc = expense.Description
			}
			newLines = append(newLines, models.ExpenseLineItem{
				ExpenseID:      expense.ID,
				LineOrder:      idx,
				Description:    desc,
				Quantity:       qty,
				UnitPrice:      li.UnitPrice.Abs(),
				Amount:         li.Amount.Abs(),
				IsTaxExempt:    li.IsTaxExempt,
				IsPersonal:     li.IsPersonal,
				IsUnknownItem:  li.IsUnknownItem || utils.IsUnknownItemDescription(desc),
				ChartAccountID: li.ChartAccountID,
				InvoiceID:      li.InvoiceID,
			})
		}
		expense.LineItems = newLines
		utils.RecalculateExpenseLineAllocations(&expense, sys.OwnerDrawID)
		db.DB.Where("expense_id = ?", expense.ID).Delete(&models.ExpenseLineItem{})
		for i := range expense.LineItems {
			expense.LineItems[i].ID = 0
			expense.LineItems[i].ExpenseID = expense.ID
			db.DB.Create(&expense.LineItems[i])
		}
		db.DB.Model(&models.Expense{}).Where("id = ?", expense.ID).Updates(map[string]interface{}{
			"subtotal":         expense.Subtotal,
			"chart_account_id": expense.ChartAccountID,
			"ledger_status":    expense.LedgerStatus,
		})
	} else {
		// If single-line or header category/amounts were updated, sync the child line item(s)
		if _, hasCat := raw["chartAccountId"]; hasCat && len(expense.LineItems) <= 1 {
			if len(expense.LineItems) == 1 {
				expense.LineItems[0].ChartAccountID = expense.ChartAccountID
				if expense.ChartAccountID != nil {
					expense.LineItems[0].IsUnknownItem = false
				}
			}
		}
		utils.RecalculateExpenseLineAllocations(&expense, sys.OwnerDrawID)
		db.DB.Where("expense_id = ?", expense.ID).Delete(&models.ExpenseLineItem{})
		for i := range expense.LineItems {
			expense.LineItems[i].ID = 0
			expense.LineItems[i].ExpenseID = expense.ID
			db.DB.Create(&expense.LineItems[i])
		}
		db.DB.Model(&models.Expense{}).Where("id = ?", expense.ID).Updates(map[string]interface{}{
			"subtotal":         expense.Subtotal,
			"chart_account_id": expense.ChartAccountID,
			"ledger_status":    expense.LedgerStatus,
		})
	}

	_ = utils.SyncExpenseJournalEntry(db.DB, expense.ID)

	utils.RunReconciliation()
	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("RECONCILIATION_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)

	_ = db.DB.
		Preload("Receipts").
		Preload("ChartAccount").
		Preload("PaymentAccount").
		Preload("LineItems", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("LineItems.ChartAccount").
		Preload("Invoice").
		First(&expense, "id = ?", expense.ID)
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "success", "expense": expense})
}

// DeleteExpense soft-deletes an expense, unlinks it, and moves it to Deleted Items.
func DeleteExpense(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	id := c.Params("id")
	var expense models.Expense

	if err := db.DB.First(&expense, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Expense not found"})
	}

	// Guard against deleting in a closed period
	if utils.IsDateInClosedPeriod(expense.Timestamp) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot delete an expense in a closed accounting period.",
		})
	}

	now := time.Now()
	if err := db.DB.Transaction(func(tx *gorm.DB) error {
		// Delete join table relationships so it is unlinked from active books
		if err := tx.Where("expense_id = ?", id).Delete(&models.ExpenseBankTransaction{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&expense).Updates(map[string]interface{}{
			"review_status": "DELETED",
			"deleted_at":    now,
		}).Error; err != nil {
			return err
		}
		return tx.Create(&models.ItemAuditLog{
			ItemType: "expense",
			ItemID:   expense.ID,
			Action:   "DELETED",
			GroupID:  fmt.Sprintf("G%d", time.Now().UnixNano()),
		}).Error
	}); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete expense"})
	}

	utils.RunReconciliation()
	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("RECONCILIATION_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "success"})
}

type SplitLineInput struct {
	Amount          models.Money `json:"amount"`
	ChartAccountID  *uint   `json:"chartAccountId"`
	Description     string  `json:"description"`
	Vendor          string  `json:"vendor"`
	IsPersonal      bool    `json:"isPersonal"`
	ExclusionReason string  `json:"exclusionReason"`
}

type SplitExpenseInput struct {
	Splits []SplitLineInput `json:"splits"`
}

// SplitExpense splits an existing expense (receipt) into multiple distinct items (e.g. for co-mingled personal/business purchases).
func SplitExpense(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	id := c.Params("id")
	var expense models.Expense

	if err := db.DB.Preload("Receipts").First(&expense, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Expense not found"})
	}

	if expense.ReviewStatus == "DELETED" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Cannot split a deleted expense.",
		})
	}

	if utils.IsDateInClosedPeriod(expense.Timestamp) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot split an expense in a closed accounting period.",
		})
	}

	var input SplitExpenseInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid input"})
	}

	if len(input.Splits) < 2 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "A receipt split requires at least two lines",
		})
	}

	var totalSplitCents int64
	for i := range input.Splits {
		s := &input.Splits[i]
		if s.Amount.Cents <= 0 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": fmt.Sprintf("Split line %d must have an amount greater than 0", i+1),
			})
		}
		if s.ChartAccountID != nil && *s.ChartAccountID == 0 {
			s.ChartAccountID = nil
		}
		// Validate chart account if provided: must exist, be active, and be EXPENSE (5xxx)
		if s.ChartAccountID != nil {
			var acc models.ChartAccount
			if err := db.DB.Select("id, code, name, active, type").First(&acc, *s.ChartAccountID).Error; err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": fmt.Sprintf("Split line %d chart account not found", i+1),
				})
			}
			if err := ValidateExpenseCategory(&acc); err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"error": fmt.Sprintf("Split line %d: %s", i+1, err.Error()),
				})
			}
		}
		totalSplitCents += s.Amount.Cents
	}

	if totalSplitCents != expense.Amount.Cents {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fmt.Sprintf("Total of split lines ($%.2f) does not match receipt total ($%.2f)", float64(totalSplitCents)/100, expense.Amount.Dollars()),
		})
	}

	// Begin DB transaction
	tx := db.DB.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Check if this expense is already linked to bank transactions
	var existingLinks []models.ExpenseBankTransaction
	tx.Where("expense_id = ?", expense.ID).Find(&existingLinks)

	origCents := expense.Amount.Cents
	origTaxCents := expense.TaxAmount.Cents

	// Pre-calculate tax distribution across splits in exact integer cents
	splitTaxCents := make([]int64, len(input.Splits))
	if origCents > 0 && origTaxCents != 0 {
		var allocatedTaxSum int64
		for i := 0; i < len(input.Splits)-1; i++ {
			t := (input.Splits[i].Amount.Cents * origTaxCents) / origCents
			splitTaxCents[i] = t
			allocatedTaxSum += t
		}
		// Remainder allocated to the final line to avoid any penny drift
		splitTaxCents[len(input.Splits)-1] = origTaxCents - allocatedTaxSum
	}

	// 1. Update the original expense to become Split Line 1
	first := input.Splits[0]
	expense.Amount = first.Amount
	if first.Description != "" {
		expense.Description = strings.TrimSpace(first.Description)
	}
	if first.Vendor != "" {
		expense.Vendor = strings.TrimSpace(first.Vendor)
	}
	expense.ChartAccountID = first.ChartAccountID
	expense.TaxAmount = models.Money{Cents: splitTaxCents[0]}

	if first.IsPersonal {
		expense.ReviewStatus = "IGNORED"
		expense.ExclusionReason = "PERSONAL"
		expense.ExclusionNote = "Personal portion of split receipt"
	}

	if err := tx.Save(&expense).Error; err != nil {
		tx.Rollback()
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update primary expense line"})
	}

	var createdExpenses []models.Expense

	// 2. Create child expenses for the remaining splits
	for i := 1; i < len(input.Splits); i++ {
		split := input.Splits[i]
		vendor := split.Vendor
		if vendor == "" {
			vendor = expense.Vendor
		}
		desc := split.Description
		if desc == "" {
			desc = fmt.Sprintf("%s (split item %d)", expense.Description, i+1)
		}

		child := models.Expense{
			IsManual:         false,
			Timestamp:        expense.Timestamp,
			Vendor:           vendor,
			Description:      desc,
			Amount:           split.Amount,
			TaxAmount:        models.Money{Cents: splitTaxCents[i]},
			CurrencyCode:     expense.CurrencyCode,
			Tender:           expense.Tender,
			ChartAccountID:   split.ChartAccountID,
			AllocationStatus: expense.AllocationStatus,
			ReviewStatus:     "APPROVED",
			Notes:            fmt.Sprintf("Split from Expense #%d", expense.ID),
		}

		if split.IsPersonal {
			child.ReviewStatus = "IGNORED"
			child.ExclusionReason = "PERSONAL"
			child.ExclusionNote = "Personal portion of split receipt"
		}

		if err := tx.Create(&child).Error; err != nil {
			tx.Rollback()
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create child expense split"})
		}

		// Propagate bank transaction link so bank debit remains balanced
		for _, l := range existingLinks {
			childLink := models.ExpenseBankTransaction{
				ExpenseID:         child.ID,
				BankTransactionID: l.BankTransactionID,
				Status:            l.Status,
			}
			if err := tx.Create(&childLink).Error; err != nil {
				tx.Rollback()
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to link split item to bank transaction"})
			}
		}

		// Attach shared receipt files so user can view original receipt image from child expense
		for _, r := range expense.Receipts {
			sharedReceipt := models.Receipt{
				ExpenseID:   &child.ID,
				DocumentURI: r.DocumentURI,
				FileExt:     r.FileExt,
				FileHash:    r.FileHash,
			}
			if err := tx.Create(&sharedReceipt).Error; err != nil {
				tx.Rollback()
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to link receipt to split item"})
			}
		}

		createdExpenses = append(createdExpenses, child)
	}

	if err := tx.Commit().Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to commit expense split"})
	}

	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("RECONCILIATION_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)
	utils.RunReconciliation()

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":          "success",
		"originalExpense": expense,
		"createdExpenses": createdExpenses,
		"message":         fmt.Sprintf("Successfully split receipt into %d lines", len(input.Splits)),
	})
}

// MergeExpenses combines 2 or more separate Expense records (e.g., multiple photos of a long receipt
// uploaded separately) into a single parent Expense with all Receipts and ExpenseLineItems attached.
func MergeExpenses(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	var req struct {
		ExpenseIDs []uint `json:"expenseIds"`
	}
	if err := c.Bind().JSON(&req); err != nil || len(req.ExpenseIDs) < 2 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "At least 2 expenseIds are required to merge"})
	}

	var expenses []models.Expense
	if err := db.DB.Preload("Receipts").Preload("LineItems").Where("id IN ?", req.ExpenseIDs).Order("id ASC").Find(&expenses).Error; err != nil || len(expenses) < 2 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Could not load selected expenses to merge"})
	}

	for _, e := range expenses {
		if utils.IsDateInClosedPeriod(e.Timestamp) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot merge expenses from a closed accounting period."})
		}
	}

	primary := expenses[0]
	sys := utils.LoadSystemAccountIDs(db.DB)
	if len(primary.LineItems) == 0 {
		utils.RecalculateExpenseLineAllocations(&primary, sys.OwnerDrawID)
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		var combinedLines []models.ExpenseLineItem
		for _, li := range primary.LineItems {
			if li.Description != "Unknown Item (Unitemized Receipt Balance)" {
				combinedLines = append(combinedLines, li)
			}
		}

		for idx := 1; idx < len(expenses); idx++ {
			sec := expenses[idx]
			if len(sec.LineItems) == 0 {
				utils.RecalculateExpenseLineAllocations(&sec, sys.OwnerDrawID)
			}
			if primary.Vendor == "" && sec.Vendor != "" {
				primary.Vendor = sec.Vendor
			}
			if (primary.Timestamp.IsZero() || primary.Timestamp.Year() <= 1) && !sec.Timestamp.IsZero() {
				primary.Timestamp = sec.Timestamp
			}
			if sec.Amount.Cents > primary.Amount.Cents {
				primary.Amount = sec.Amount
			}
			if sec.TaxAmount.Cents > primary.TaxAmount.Cents {
				primary.TaxAmount = sec.TaxAmount
			}
			if sec.TipAmount.Cents > primary.TipAmount.Cents {
				primary.TipAmount = sec.TipAmount
			}
			for _, li := range sec.LineItems {
				if li.Description != "Unknown Item (Unitemized Receipt Balance)" {
					combinedLines = append(combinedLines, li)
				}
			}
			// Reassign receipts and bank transaction links to primary
			tx.Model(&models.Receipt{}).Where("expense_id = ?", sec.ID).Update("expense_id", primary.ID)
			tx.Model(&models.ExpenseBankTransaction{}).Where("expense_id = ?", sec.ID).Update("expense_id", primary.ID)
			tx.Where("expense_id = ?", sec.ID).Delete(&models.ExpenseLineItem{})
			tx.Delete(&models.Expense{}, sec.ID)
		}

		primary.LineItems = combinedLines
		utils.RecalculateExpenseLineAllocations(&primary, sys.OwnerDrawID)
		tx.Where("expense_id = ?", primary.ID).Delete(&models.ExpenseLineItem{})
		for i := range primary.LineItems {
			primary.LineItems[i].ID = 0
			primary.LineItems[i].ExpenseID = primary.ID
			primary.LineItems[i].LineOrder = i
			if err := tx.Create(&primary.LineItems[i]).Error; err != nil {
				return err
			}
		}
		return tx.Save(&primary).Error
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to merge expenses"})
	}

	_ = utils.SyncExpenseJournalEntry(db.DB, primary.ID)
	utils.RunReconciliation()
	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("RECONCILIATION_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)

	_ = db.DB.Preload("Receipts").Preload("LineItems.ChartAccount").First(&primary, primary.ID).Error
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"expense": primary,
	})
}
