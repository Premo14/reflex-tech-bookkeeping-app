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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	validInvoiceSuffixRe = regexp.MustCompile(`^[A-Z0-9]+(-[A-Z0-9]+)*$`)
	invoiceSepRe         = regexp.MustCompile(`[\s_/]+`)
	invoiceMultiHyphenRe = regexp.MustCompile(`-+`)
)

// normalizeInvoiceNumber enforces the canonical INV-{suffix} format for user-supplied invoice numbers.
func normalizeInvoiceNumber(raw string) (string, error) {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	cleaned = strings.TrimLeft(cleaned, "#")
	cleaned = strings.TrimSpace(cleaned)
	cleaned = invoiceSepRe.ReplaceAllString(cleaned, "-")
	cleaned = invoiceMultiHyphenRe.ReplaceAllString(cleaned, "-")

	if cleaned == "INV" || cleaned == "INV-" || cleaned == "" {
		return "", fmt.Errorf("Invoice number must follow INV-{number} format (e.g. INV-2026-001)")
	}
	for strings.HasPrefix(cleaned, "INV-") {
		cleaned = strings.TrimPrefix(cleaned, "INV-")
	}
	cleaned = strings.Trim(cleaned, "-")
	if cleaned == "" || !validInvoiceSuffixRe.MatchString(cleaned) || len("INV-"+cleaned) > 50 {
		return "", fmt.Errorf("Invoice number must follow INV-{number} format (e.g. INV-2026-001)")
	}
	return "INV-" + cleaned, nil
}

func generateNextInvoiceNumber(database *gorm.DB, issueDate time.Time) string {
	year := issueDate.Year()
	prefix := fmt.Sprintf("INV-%d-", year)
	var existingNumbers []string
	database.Unscoped().Model(&models.Invoice{}).Where("invoice_number LIKE ?", prefix+"%").Pluck("invoice_number", &existingNumbers)
	maxSeq := 0
	for _, num := range existingNumbers {
		var seq int
		if _, err := fmt.Sscanf(num, prefix+"%d", &seq); err == nil && seq > maxSeq {
			maxSeq = seq
		}
	}
	return fmt.Sprintf("INV-%d-%03d", year, maxSeq+1)
}

func checkInvoiceNumberUnique(database *gorm.DB, invoiceNumber string, excludeID uint) error {
	var count int64
	q := database.Unscoped().Model(&models.Invoice{}).Where("invoice_number = ?", invoiceNumber)
	if excludeID > 0 {
		q = q.Where("id <> ?", excludeID)
	}
	q.Count(&count)
	if count > 0 {
		return fmt.Errorf("Invoice number %s already exists", invoiceNumber)
	}
	return nil
}

func parseDateFlexible(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty date")
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if len(s) >= 10 {
		prefix := s[:10]
		if t, err := time.Parse("2006-01-02", prefix); err == nil {
			return t, nil
		}
	}
	return time.Parse("2006-01-02", s)
}

func calculateDueDate(issueDate time.Time, terms string, explicitDueDate string) time.Time {
	if explicitDueDate != "" {
		if t, err := parseDateFlexible(explicitDueDate); err == nil {
			return t
		}
	}
	switch strings.ToLower(strings.TrimSpace(terms)) {
	case "due on receipt":
		return issueDate
	case "net 15":
		return issueDate.AddDate(0, 0, 15)
	case "net 60":
		return issueDate.AddDate(0, 0, 60)
	default:
		return issueDate.AddDate(0, 0, 30) // Net 30 default
	}
}

// SweepOverdueInvoices updates any SENT or PARTIALLY_PAID invoice past its due date to OVERDUE.
func SweepOverdueInvoices() int64 {
	if db.DB == nil {
		return 0
	}
	res := db.DB.Model(&models.Invoice{}).
		Where("status IN ('SENT', 'PARTIALLY_PAID') AND due_date < ?", time.Now().UTC()).
		Update("status", "OVERDUE")
	if res.RowsAffected > 0 {
		events.Broadcast("INVOICES_UPDATED", nil)
		events.Broadcast("SUMMARY_UPDATED", nil)
	}
	return res.RowsAffected
}

func GetInvoices(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	// Automatically sweep overdue statuses before querying
	SweepOverdueInvoices()

	status := strings.TrimSpace(c.Query("status"))
	search := strings.TrimSpace(c.Query("search"))
	yearStr := strings.TrimSpace(c.Query("year"))
	startDate := strings.TrimSpace(c.Query("startDate"))
	endDate := strings.TrimSpace(c.Query("endDate"))

	query := db.DB.Model(&models.Invoice{}).Where("COALESCE(review_status, '') NOT IN ('IGNORED', 'DELETED')")

	if status != "" && status != "ALL" {
		query = query.Where("status = ?", status)
	}

	if startDate != "" {
		if t, err := parseDateFlexible(startDate); err == nil {
			query = query.Where("issue_date >= ?", t)
		}
	}
	if endDate != "" {
		if t, err := parseDateFlexible(endDate); err == nil {
			query = query.Where("issue_date < ?", t.AddDate(0, 0, 1))
		}
	}

	if search != "" {
		searchLike := "%" + strings.ToLower(search) + "%"
		amtClean := strings.NewReplacer("$", "", ",", "", " ", "").Replace(search)
		if parsedAmt, err := strconv.ParseFloat(amtClean, 64); err == nil && parsedAmt >= 0 {
			if !strings.Contains(amtClean, ".") {
				query = query.Where(
					"(LOWER(invoice_number) LIKE ? OR LOWER(client_name) LIKE ? OR LOWER(client_email) LIKE ? OR (total_amount >= ? AND total_amount < ?) OR (balance_due >= ? AND balance_due < ?))",
					searchLike, searchLike, searchLike, parsedAmt, parsedAmt+1, parsedAmt, parsedAmt+1,
				)
			} else {
				moneyAmt := models.NewMoney(parsedAmt)
				query = query.Where(
					"(LOWER(invoice_number) LIKE ? OR LOWER(client_name) LIKE ? OR LOWER(client_email) LIKE ? OR total_amount = ? OR balance_due = ?)",
					searchLike, searchLike, searchLike, moneyAmt, moneyAmt,
				)
			}
		} else {
			query = query.Where(
				"LOWER(invoice_number) LIKE ? OR LOWER(client_name) LIKE ? OR LOWER(client_email) LIKE ?",
				searchLike, searchLike, searchLike,
			)
		}
	}

	if yearStr != "" {
		if y, err := strconv.Atoi(yearStr); err == nil {
			start := time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
			end := start.AddDate(1, 0, 0)
			query = query.Where("issue_date >= ? AND issue_date < ?", start, end)
		}
	}

	var invoices []models.Invoice
	if err := query.Order("issue_date DESC, id DESC").
		Preload("CategoryAccount").
		Preload("BankTransaction").
		Preload("BankTransaction.ChartAccount").
		Preload("LinkedExpenses").
		Preload("LinkedExpenses.Receipts").
		Preload("LinkedExpenses.ChartAccount").
		Find(&invoices).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch invoices"})
	}

	// Exact integer-cent summary metrics
	now := time.Now()
	var totalInvoicedCents int64
	var totalPaidCents int64
	var totalUnpaidCents int64
	var overdueCount int64
	var activeInvoiceCount int

	statusCounts := map[string]int{
		"ALL":     0,
		"SENT":    0,
		"PAID":    0,
		"OVERDUE": 0,
		"DRAFT":   0,
	}

	var allInvoices []models.Invoice
	db.DB.Find(&allInvoices)
	for _, inv := range allInvoices {
		if inv.Status != "VOID" {
			totalInvoicedCents += inv.TotalAmount.Cents
			activeInvoiceCount++
			statusCounts["ALL"]++
		}
		if inv.Status == "PAID" {
			totalPaidCents += inv.TotalAmount.Cents
			statusCounts["PAID"]++
		} else {
			totalPaidCents += inv.AmountPaid.Cents
			unpaidCents := inv.BalanceDue.Cents
			if unpaidCents <= 0 && inv.TotalAmount.Cents > inv.AmountPaid.Cents {
				unpaidCents = inv.TotalAmount.Cents - inv.AmountPaid.Cents
			}
			if inv.Status != "VOID" {
				totalUnpaidCents += unpaidCents
			}
			if (inv.Status == "SENT" || inv.Status == "OVERDUE" || inv.Status == "PARTIALLY_PAID") && inv.DueDate.Before(now) {
				overdueCount++
				statusCounts["OVERDUE"]++
			} else if inv.Status == "SENT" || inv.Status == "PARTIALLY_PAID" {
				statusCounts["SENT"]++
			} else if inv.Status == "DRAFT" {
				statusCounts["DRAFT"]++
			}
		}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":   "success",
		"invoices": invoices,
		"summary": fiber.Map{
			"totalInvoiced": models.Money{Cents: totalInvoicedCents},
			"totalPaid":     models.Money{Cents: totalPaidCents},
			"totalUnpaid":   models.Money{Cents: totalUnpaidCents},
			"overdueCount":  overdueCount,
			"invoiceCount":  activeInvoiceCount,
			"statusCounts":  statusCounts,
		},
	})
}

// GetInvoice returns a single invoice by ID.
func GetInvoice(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice

	if err := db.DB.Preload("CategoryAccount").
		Preload("LineItems", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("LineItems.ChartAccount").
		Preload("LineItems.TaxRate").
		Preload("Payments", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("paid_date ASC, id ASC")
		}).
		Preload("Payments.BankTransaction").
		Preload("BankTransaction").
		Preload("BankTransaction.ChartAccount").
		Preload("LinkedExpenses").
		Preload("LinkedExpenses.Receipts").
		Preload("LinkedExpenses.ChartAccount").
		Preload("LinkedExpenses.LineItems.ChartAccount").
		First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}

	// Attach General Ledger JournalEntries for DetailDrawer inspector
	db.DB.Preload("Lines", func(gdb *gorm.DB) *gorm.DB {
		return gdb.Order("line_order ASC, id ASC")
	}).Preload("Lines.ChartAccount").
		Where("(source_type = 'INVOICE' AND source_id = ?) OR (source_type = 'INVOICE_PAYMENT' AND source_id IN (SELECT id FROM invoice_payments WHERE invoice_id = ?))", invoice.ID, invoice.ID).
		Order("entry_date DESC, id DESC").
		Find(&invoice.JournalEntries)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"invoice": invoice,
	})
}

type InvoiceLineItemInput struct {
	ID                      uint         `json:"id,omitempty"`
	InvoiceID               uint         `json:"invoiceId,omitempty"`
	LineOrder               int          `json:"lineOrder"`
	Description             string       `json:"description"`
	Quantity                float64      `json:"quantity"`
	UnitPrice               float64      `json:"unitPrice"`
	DiscountPercent         float64      `json:"discountPercent"`
	DiscountAmount          models.Money `json:"discountAmount"`
	Amount                  models.Money `json:"amount"`
	IsTaxable               *bool        `json:"isTaxable"`
	TaxRateID               *uint        `json:"taxRateId,omitempty"`
	TaxAmount               models.Money `json:"taxAmount"`
	ChartAccountID          *uint        `json:"chartAccountId,omitempty"`
	SourceExpenseLineItemID *uint        `json:"sourceExpenseLineItemId,omitempty"`
}

type CreateInvoiceInput struct {
	InvoiceNumber     string                 `json:"invoiceNumber"`
	CustomerID        *uint                  `json:"customerId"`
	ClientName        string                 `json:"clientName"`
	ClientEmail       string                 `json:"clientEmail"`
	ClientAddress     string                 `json:"clientAddress"`
	IssueDate         string                 `json:"issueDate"`
	DueDate           string                 `json:"dueDate"`
	Items             []InvoiceLineItemInput `json:"items"`
	LineItems         []InvoiceLineItemInput `json:"lineItems"`
	TaxRate           float64                `json:"taxRate"`
	Notes             string                 `json:"notes"`
	PaymentTerms      string                 `json:"paymentTerms"`
	Status            string                 `json:"status"`
	CategoryAccountID *uint                  `json:"categoryAccountId"`
	Reason            *string                `json:"reason"`
}

func resolveInvoiceLinesAndTotals(database *gorm.DB, customerID *uint, flatTaxRate float64, rawItems []InvoiceLineItemInput) ([]models.InvoiceLineItem, models.Money, models.Money, error) {
	customerExempt := false
	if customerID != nil && *customerID > 0 {
		var cust models.Customer
		if err := database.First(&cust, *customerID).Error; err == nil && cust.IsTaxExempt {
			customerExempt = true
		}
	}

	rateIDSet := make(map[uint]bool)
	hasLineTaxRates := false
	for _, in := range rawItems {
		if in.TaxRateID != nil && *in.TaxRateID > 0 {
			hasLineTaxRates = true
			rateIDSet[*in.TaxRateID] = true
		}
	}

	rateMap := make(map[uint]models.TaxRate)
	if len(rateIDSet) > 0 {
		ids := make([]uint, 0, len(rateIDSet))
		for id := range rateIDSet {
			ids = append(ids, id)
		}
		var rates []models.TaxRate
		if err := database.Where("id IN ?", ids).Find(&rates).Error; err != nil {
			return nil, models.Money{}, models.Money{}, fmt.Errorf("failed to resolve tax rates")
		}
		for _, r := range rates {
			rateMap[r.ID] = r
		}
		for _, id := range ids {
			if _, ok := rateMap[id]; !ok {
				return nil, models.Money{}, models.Money{}, fmt.Errorf("tax rate %d not found", id)
			}
		}
	}

	lines := make([]models.InvoiceLineItem, 0, len(rawItems))
	var subtotal models.Money
	var lineTaxTotal models.Money

	for i, in := range rawItems {
		isTaxable := true
		if in.IsTaxable != nil {
			isTaxable = *in.IsTaxable
		}

		grossCents := int64(math.Round(in.Quantity * in.UnitPrice * 100.0))
		discPercent := in.DiscountPercent
		if discPercent < 0 {
			discPercent = 0
		} else if discPercent > 100 {
			discPercent = 100
		}
		discCents := in.DiscountAmount.Cents
		if discCents <= 0 && discPercent > 0 {
			discCents = int64(math.Round(float64(grossCents) * discPercent / 100.0))
		}
		if discCents < 0 {
			discCents = 0
		} else if grossCents > 0 && discCents > grossCents {
			discCents = grossCents
		}

		var lineAmt models.Money
		if discCents > 0 || discPercent > 0 {
			lineAmt = models.NewMoneyFromCents(grossCents - discCents)
		} else if in.Amount.Cents > 0 {
			lineAmt = in.Amount
		} else {
			lineAmt = models.NewMoneyFromCents(grossCents)
		}

		var lineTax models.Money
		if hasLineTaxRates && isTaxable && !customerExempt && in.TaxRateID != nil && *in.TaxRateID > 0 {
			if rate, ok := rateMap[*in.TaxRateID]; ok && !rate.IsTaxExempt && rate.RatePercent > 0 {
				lineTax = models.NewMoneyFromCents(int64(math.Round(float64(lineAmt.Cents) * rate.RatePercent / 100.0)))
			}
		}

		line := models.InvoiceLineItem{
			LineOrder:               i,
			Description:             in.Description,
			Quantity:                in.Quantity,
			UnitPrice:               in.UnitPrice,
			DiscountPercent:         discPercent,
			DiscountAmount:          models.NewMoneyFromCents(discCents),
			Amount:                  lineAmt,
			IsTaxable:               isTaxable,
			TaxRateID:               normalizeOptionalID(in.TaxRateID),
			TaxAmount:               lineTax,
			ChartAccountID:          normalizeOptionalID(in.ChartAccountID),
			SourceExpenseLineItemID: normalizeOptionalID(in.SourceExpenseLineItemID),
		}
		subtotal = subtotal.Add(lineAmt)
		lineTaxTotal = lineTaxTotal.Add(lineTax)
		lines = append(lines, line)
	}

	var taxAmount models.Money
	if hasLineTaxRates {
		taxAmount = lineTaxTotal
	} else if flatTaxRate > 0 && !customerExempt {
		taxAmount = subtotal.PercentOf(flatTaxRate)
	}

	return lines, subtotal, taxAmount, nil
}

// CreateInvoice generates a new client invoice.
func CreateInvoice(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var input CreateInvoiceInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid payload"})
	}

	input.ClientName = strings.TrimSpace(input.ClientName)
	if input.ClientName == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Client name is required"})
	}

	// Issue & Due Dates
	issueDate := time.Now()
	if input.IssueDate != "" {
		if t, err := parseDateFlexible(input.IssueDate); err == nil {
			issueDate = t
		}
	}
	dueDate := calculateDueDate(issueDate, input.PaymentTerms, input.DueDate)
	if dueDate.Before(issueDate) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Due date cannot be earlier than issue date"})
	}

	// Invoice Number normalization & uniqueness (auto-generate INV-YYYY-NNN if blank)
	invoiceNumber := strings.TrimSpace(input.InvoiceNumber)
	if invoiceNumber == "" {
		invoiceNumber = generateNextInvoiceNumber(db.DB, issueDate)
	} else {
		var err error
		invoiceNumber, err = normalizeInvoiceNumber(invoiceNumber)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
	}
	if err := checkInvoiceNumberUnique(db.DB, invoiceNumber, 0); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	if len(input.Items) == 0 && len(input.LineItems) > 0 {
		input.Items = input.LineItems
	}

	// Calculate Line Items and Totals using exact integer-cent Money arithmetic
	resolvedLines, subtotal, taxAmount, err := resolveInvoiceLinesAndTotals(db.DB, normalizeOptionalID(input.CustomerID), input.TaxRate, input.Items)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	totalAmount := subtotal.Add(taxAmount)

	itemsJSON, _ := json.Marshal(resolvedLines)

	status := strings.ToUpper(strings.TrimSpace(input.Status))
	if status == "" {
		status = "DRAFT"
	}

	// Category revenue account validation or default (4010)
	catID := normalizeOptionalID(input.CategoryAccountID)
	if catID != nil {
		var catAcc models.ChartAccount
		if err := db.DB.First(&catAcc, *catID).Error; err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Category account not found"})
		}
		if !catAcc.Active {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot assign an inactive category account"})
		}
	} else {
		var revAccount models.ChartAccount
		if err := db.DB.Where("code = '4010'").First(&revAccount).Error; err == nil {
			catID = &revAccount.ID
		}
	}

	paymentTerms := input.PaymentTerms
	if paymentTerms == "" {
		paymentTerms = "Net 30"
	}

	invoice := models.Invoice{
		InvoiceNumber:     invoiceNumber,
		CustomerID:        normalizeOptionalID(input.CustomerID),
		ClientName:        input.ClientName,
		ClientEmail:       strings.TrimSpace(input.ClientEmail),
		ClientAddress:     strings.TrimSpace(input.ClientAddress),
		IssueDate:         issueDate,
		DueDate:           dueDate,
		Items:             string(itemsJSON),
		Subtotal:          subtotal,
		TaxRate:           input.TaxRate,
		TaxAmount:         taxAmount,
		TotalAmount:       totalAmount,
		AmountPaid:        models.NewMoney(0),
		BalanceDue:        totalAmount,
		Notes:             strings.TrimSpace(input.Notes),
		PaymentTerms:      paymentTerms,
		Status:            status,
		CategoryAccountID: catID,
	}
	if status == "PAID" {
		invoice.AmountPaid = invoice.TotalAmount
		invoice.BalanceDue = models.NewMoney(0)
		nowUTC := time.Now().UTC()
		invoice.PaidDate = &nowUTC
	}

	if err := db.DB.Create(&invoice).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create invoice: " + err.Error()})
	}

	// Persist relational InvoiceLineItems
	for _, row := range resolvedLines {
		row.InvoiceID = invoice.ID
		if row.ChartAccountID == nil {
			row.ChartAccountID = catID
		}
		db.DB.Create(&row)
	}

	_ = utils.SyncInvoiceJournalEntries(db.DB, invoice.ID)
	db.DB.Preload("CategoryAccount").Preload("LineItems.ChartAccount").Preload("LineItems.TaxRate").Preload("Payments").First(&invoice, invoice.ID)

	events.Broadcast("INVOICES_UPDATED", nil)
	if invoice.Status == "SENT" || invoice.Status == "OVERDUE" || invoice.Status == "PARTIALLY_PAID" {
		utils.RunReconciliation()
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"status":  "success",
		"invoice": invoice,
	})
}

// UpdateInvoice updates an existing invoice.
func UpdateInvoice(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice

	if err := db.DB.First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}

	var input CreateInvoiceInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid payload"})
	}

	if strings.TrimSpace(input.InvoiceNumber) != "" {
		normalizedNum, err := normalizeInvoiceNumber(input.InvoiceNumber)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		if err := checkInvoiceNumberUnique(db.DB, normalizedNum, invoice.ID); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		invoice.InvoiceNumber = normalizedNum
	} else if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(invoice.InvoiceNumber)), "INV-") {
		if normalizedNum, err := normalizeInvoiceNumber(invoice.InvoiceNumber); err == nil {
			invoice.InvoiceNumber = normalizedNum
		}
	}

	if input.ClientName != "" {
		invoice.ClientName = strings.TrimSpace(input.ClientName)
	}
	if input.ClientEmail != "" {
		invoice.ClientEmail = strings.TrimSpace(input.ClientEmail)
	}
	if input.ClientAddress != "" {
		invoice.ClientAddress = strings.TrimSpace(input.ClientAddress)
	}
	if input.IssueDate != "" {
		if t, err := parseDateFlexible(input.IssueDate); err == nil {
			invoice.IssueDate = t
		}
	}
	if input.DueDate != "" {
		if t, err := parseDateFlexible(input.DueDate); err == nil {
			invoice.DueDate = t
		}
	}
	if invoice.DueDate.Before(invoice.IssueDate) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Due date cannot be earlier than issue date"})
	}
	if input.Notes != "" {
		invoice.Notes = strings.TrimSpace(input.Notes)
	}
	if input.PaymentTerms != "" {
		invoice.PaymentTerms = strings.TrimSpace(input.PaymentTerms)
	}
	if input.Status != "" {
		invoice.Status = strings.ToUpper(strings.TrimSpace(input.Status))
	}
	if input.CategoryAccountID != nil {
		catID := normalizeOptionalID(input.CategoryAccountID)
		if catID != nil {
			var catAcc models.ChartAccount
			if err := db.DB.First(&catAcc, *catID).Error; err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Category account not found"})
			}
			if !catAcc.Active {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot assign an inactive category account"})
			}
		}
		invoice.CategoryAccountID = catID
	}
	if input.CustomerID != nil {
		invoice.CustomerID = normalizeOptionalID(input.CustomerID)
	}

	if len(input.Items) == 0 && len(input.LineItems) > 0 {
		input.Items = input.LineItems
	}

	var updatedResolvedLines []models.InvoiceLineItem
	if len(input.Items) > 0 {
		resolved, subtotal, taxAmount, rErr := resolveInvoiceLinesAndTotals(db.DB, invoice.CustomerID, input.TaxRate, input.Items)
		if rErr != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": rErr.Error()})
		}
		updatedResolvedLines = resolved
		invoice.Subtotal = subtotal
		invoice.TaxRate = input.TaxRate
		invoice.TaxAmount = taxAmount
		invoice.TotalAmount = subtotal.Add(taxAmount)
		itemsJSON, _ := json.Marshal(updatedResolvedLines)
		invoice.Items = string(itemsJSON)
	}

	if invoice.Status == "PAID" {
		invoice.AmountPaid = invoice.TotalAmount
		invoice.BalanceDue = models.NewMoney(0)
		if invoice.PaidDate == nil {
			nowUTC := time.Now().UTC()
			invoice.PaidDate = &nowUTC
		}
	} else if invoice.AmountPaid.Cents > 0 {
		invoice.BalanceDue = invoice.TotalAmount.Sub(invoice.AmountPaid)
		if invoice.BalanceDue.Cents <= 0 {
			invoice.Status = "PAID"
			invoice.BalanceDue = models.NewMoney(0)
		}
	} else {
		invoice.AmountPaid = models.NewMoney(0)
		invoice.BalanceDue = invoice.TotalAmount
	}

	if err := db.DB.Omit(clause.Associations).Save(&invoice).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update invoice"})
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
			ItemType: "invoice",
			ItemID:   invoice.ID,
			Action:   "OVERRIDE",
			Reason:   reasonText,
			Note:     "Manual override recorded by user",
		})
	}

	if len(updatedResolvedLines) > 0 {
		db.DB.Where("invoice_id = ?", invoice.ID).Delete(&models.InvoiceLineItem{})
		for _, row := range updatedResolvedLines {
			row.InvoiceID = invoice.ID
			if row.ChartAccountID == nil {
				row.ChartAccountID = invoice.CategoryAccountID
			}
			db.DB.Create(&row)
		}
	}

	_ = utils.SyncInvoiceJournalEntries(db.DB, invoice.ID)
	db.DB.Preload("CategoryAccount").Preload("LineItems.ChartAccount").Preload("LineItems.TaxRate").Preload("Payments").Preload("BankTransaction").Preload("BankTransaction.ChartAccount").Preload("LinkedExpenses").Preload("LinkedExpenses.Receipts").Preload("LinkedExpenses.ChartAccount").First(&invoice, invoice.ID)
	events.Broadcast("INVOICES_UPDATED", nil)
	if invoice.BalanceDue.Cents > 0 && (invoice.Status == "SENT" || invoice.Status == "OVERDUE" || invoice.Status == "PARTIALLY_PAID") {
		utils.RunReconciliation()
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"invoice": invoice,
	})
}

// DeleteInvoice voids or deletes an invoice.
// detachInvoiceBankTransaction detaches a linked bank transaction (or marks a synthetic CASH-INV
// deposit for hard deletion after the invoice FK is cleared/deleted). Returns a non-nil error response
// code/message via error when the transaction is in a closed accounting period.
func detachInvoiceBankTransaction(invoice *models.Invoice, recordDecline bool) (*uint, error) {
	return detachBankTxForInvoice(invoice, invoice.BankTransactionID, recordDecline)
}

func detachBankTxForInvoice(invoice *models.Invoice, txID *uint, recordDecline bool) (*uint, error) {
	if txID == nil {
		return nil, nil
	}
	var tx models.BankTransaction
	if err := db.DB.First(&tx, "id = ?", *txID).Error; err != nil {
		return nil, nil
	}
	if utils.IsDateInClosedPeriod(tx.Date) {
		return nil, fmt.Errorf("closed_period")
	}

	if tx.IsManual && strings.HasPrefix(tx.FITID, "CASH-INV-") {
		idCopy := tx.ID
		return &idCopy, nil
	}

	if recordDecline {
		// Record manual decline so 24/7 auto-reconciliation does not immediately re-link the same deposit
		token := fmt.Sprintf(",%d,", tx.ID)
		if !strings.Contains(invoice.DeclinedTxIDs, token) {
			if invoice.DeclinedTxIDs == "" {
				invoice.DeclinedTxIDs = token
			} else {
				invoice.DeclinedTxIDs = strings.TrimRight(invoice.DeclinedTxIDs, ",") + token
			}
		}
	}

	if strings.HasPrefix(tx.Notes, fmt.Sprintf("Payment for Invoice %s", invoice.InvoiceNumber)) {
		tx.Notes = ""
	}
	var expCount int64
	db.DB.Table("expense_bank_transactions").Where("bank_transaction_id = ?", tx.ID).Count(&expCount)
	if expCount == 0 {
		if tx.Amount.Cents >= 0 {
			tx.AllocationStatus = "BALANCED"
		} else {
			tx.AllocationStatus = "UNLINKED"
		}
		tx.ReviewStatus = "APPROVED"
	}
	db.DB.Save(&tx)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	return nil, nil
}

func DeleteInvoice(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice

	if err := db.DB.First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}

	if invoice.Status != "DRAFT" && utils.IsDateInClosedPeriod(invoice.IssueDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot delete an issued invoice in a closed accounting period.",
		})
	}

	syntheticCashTxID, err := detachInvoiceBankTransaction(&invoice, false)
	if err != nil {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot delete invoice linked to a transaction in a closed accounting period.",
		})
	}

	now := time.Now()
	if err := db.DB.Model(&invoice).Updates(map[string]interface{}{
		"review_status": "DELETED",
		"deleted_at":    now,
	}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete invoice"})
	}
	_ = utils.SyncInvoiceJournalEntries(db.DB, invoice.ID)

	db.DB.Create(&models.ItemAuditLog{
		ItemType: "invoice",
		ItemID:   invoice.ID,
		Action:   "DELETED",
		GroupID:  fmt.Sprintf("G%d", time.Now().UnixNano()),
	})

	if syntheticCashTxID != nil {
		db.DB.Unscoped().Delete(&models.BankTransaction{}, *syntheticCashTxID)
		events.Broadcast("TRANSACTIONS_UPDATED", nil)
	}

	events.Broadcast("INVOICES_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "success"})
}

// MatchInvoicePayment matches an incoming bank transaction deposit (credit) to an invoice.
// Automatically updates the invoice to PAID, records the paid date, and marks the bank transaction as revenue.
func MatchInvoicePayment(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice

	if err := db.DB.First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}
	if invoice.Status == "VOID" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot record payment on a VOID invoice"})
	}

	type matchInput struct {
		BankTransactionID uint         `json:"bankTransactionId"`
		DepositAccountID  *uint        `json:"depositAccountId"`
		FeeAmount         models.Money `json:"feeAmount"`
		GrossAmount       models.Money `json:"grossAmount"`
		PaidDate          string       `json:"paidDate"`
		PaymentMethod     string       `json:"paymentMethod"`
		Notes             string       `json:"notes"`
	}
	var input matchInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	if input.BankTransactionID == 0 && (input.DepositAccountID == nil || *input.DepositAccountID == 0) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "bankTransactionId or depositAccountId is required"})
	}

	if input.BankTransactionID != 0 && invoice.BankTransactionID != nil && *invoice.BankTransactionID == input.BankTransactionID {
		db.DB.Preload("CategoryAccount").Preload("BankTransaction").Preload("BankTransaction.ChartAccount").Preload("LinkedExpenses").First(&invoice, invoice.ID)
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"status":  "success",
			"invoice": invoice,
			"message": fmt.Sprintf("Invoice %s is already linked to this bank deposit.", invoice.InvoiceNumber),
		})
	}

	var hasTx bool
	var tx models.BankTransaction
	var paidDate time.Time
	var depAccID *uint
	var netDeposit, feeAmt, grossAmt models.Money

	if input.BankTransactionID != 0 {
		if err := db.DB.First(&tx, "id = ?", input.BankTransactionID).Error; err != nil {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Bank transaction not found"})
		}
		if tx.Amount.Cents <= 0 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot match invoice payment to a debit/withdrawal. Incoming deposits only."})
		}
		if utils.IsDateInClosedPeriod(tx.Date) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot match payment to a bank transaction in a closed accounting period.",
			})
		}
		hasTx = true
		paidDate = tx.Date
		depAccID = tx.ChartAccountID
		if input.DepositAccountID != nil && *input.DepositAccountID > 0 {
			depAccID = input.DepositAccountID
		}
		netDeposit = tx.Amount.Abs()
		feeAmt = input.FeeAmount.Abs()
		if input.GrossAmount.Cents > netDeposit.Cents {
			grossAmt = input.GrossAmount.Abs()
			feeAmt = models.Money{Cents: grossAmt.Cents - netDeposit.Cents}
		} else {
			grossAmt = models.Money{Cents: netDeposit.Cents + feeAmt.Cents}
		}
	} else {
		paidDate = time.Now().UTC()
		if strings.TrimSpace(input.PaidDate) != "" {
			parsed, err := parseDateFlexible(input.PaidDate)
			if err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid paidDate format"})
			}
			paidDate = parsed
		}
		if utils.IsDateInClosedPeriod(paidDate) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot record payment in a closed accounting period.",
			})
		}
		depAccID = input.DepositAccountID
		feeAmt = input.FeeAmount.Abs()
		grossAmt = input.GrossAmount.Abs()
		if grossAmt.Cents <= 0 {
			grossAmt = invoice.BalanceDue
		}
		if grossAmt.Cents <= feeAmt.Cents {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "grossAmount must be greater than feeAmount"})
		}
		netDeposit = models.Money{Cents: grossAmt.Cents - feeAmt.Cents}
	}

	// Begin DB transaction
	dbTx := db.DB.Begin()
	defer func() {
		if r := recover(); r != nil {
			dbTx.Rollback()
		}
	}()

	// 1. Update Invoice using exact integer-cent Money API
	appliedCents := grossAmt.Cents
	if appliedCents > invoice.BalanceDue.Cents && invoice.BalanceDue.Cents > 0 {
		appliedCents = invoice.BalanceDue.Cents
	}
	invoice.AmountPaid = invoice.AmountPaid.Add(models.Money{Cents: appliedCents})
	newBal := invoice.BalanceDue.Cents - appliedCents
	if newBal <= 0 {
		invoice.BalanceDue = models.NewMoney(0)
		invoice.Status = "PAID"
	} else {
		invoice.BalanceDue = models.Money{Cents: newBal}
		invoice.Status = "PARTIALLY_PAID"
	}
	if hasTx {
		invoice.BankTransactionID = &tx.ID
	}
	pdCopy := paidDate
	invoice.PaidDate = &pdCopy
	if hasTx && invoice.DeclinedTxIDs != "" {
		invoice.DeclinedTxIDs = strings.ReplaceAll(invoice.DeclinedTxIDs, fmt.Sprintf(",%d,", tx.ID), ",")
		if strings.Trim(invoice.DeclinedTxIDs, ",") == "" {
			invoice.DeclinedTxIDs = ""
		}
	}
	if err := dbTx.Omit(clause.Associations).Save(&invoice).Error; err != nil {
		dbTx.Rollback()
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update invoice payment"})
	}

	// 2. Update Bank Transaction to Category Revenue (if linked to bank deposit)
	if hasTx {
		if invoice.CategoryAccountID != nil {
			tx.CategoryAccountID = invoice.CategoryAccountID
		}
		tx.AllocationStatus = "BALANCED"
		tx.ReviewStatus = "APPROVED"
		tx.Notes = fmt.Sprintf("Payment for Invoice %s (%s)", invoice.InvoiceNumber, invoice.ClientName)

		if err := dbTx.Save(&tx).Error; err != nil {
			dbTx.Rollback()
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update transaction category"})
		}
	}

	// 3. Record relational InvoicePayment (supporting multiple partial payments, clearing accounts, and merchant processing fees)
	pm := strings.ToUpper(strings.TrimSpace(input.PaymentMethod))
	if pm == "" {
		if hasTx {
			pm = "BANK"
		} else {
			pm = "PROCESSOR"
		}
	}
	noteText := strings.TrimSpace(input.Notes)
	if noteText == "" {
		noteText = fmt.Sprintf("Payment for Invoice %s (%s)", invoice.InvoiceNumber, invoice.ClientName)
	}
	var btIDPtr *uint
	if hasTx {
		btIDPtr = &tx.ID
	}
	paymentRecord := models.InvoicePayment{
		InvoiceID:         invoice.ID,
		BankTransactionID: btIDPtr,
		DepositAccountID:  depAccID,
		PaidDate:          paidDate,
		GrossAmount:       grossAmt,
		FeeAmount:         feeAmt,
		NetDepositAmount:  netDeposit,
		PaymentMethod:     pm,
		Notes:             noteText,
	}
	if err := dbTx.Create(&paymentRecord).Error; err != nil {
		dbTx.Rollback()
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create invoice payment record"})
	}

	if err := dbTx.Commit().Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to commit payment match"})
	}

	_ = utils.SyncInvoiceJournalEntries(db.DB, invoice.ID)
	db.DB.Preload("CategoryAccount").Preload("LineItems.ChartAccount").Preload("Payments").Preload("BankTransaction").Preload("BankTransaction.ChartAccount").Preload("LinkedExpenses").First(&invoice, invoice.ID)

	events.Broadcast("INVOICES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)

	var msg string
	if invoice.Status == "PAID" {
		msg = fmt.Sprintf("Invoice %s marked as PAID (gross $%.2f, fee $%.2f)", invoice.InvoiceNumber, grossAmt.Dollars(), feeAmt.Dollars())
	} else {
		msg = fmt.Sprintf("Payment of $%.2f applied to Invoice %s. Remaining balance: $%.2f", grossAmt.Dollars(), invoice.InvoiceNumber, invoice.BalanceDue.Dollars())
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"invoice": invoice,
		"message": msg,
	})
}

// MarkInvoicePaidCash marks an open or partially-paid invoice as PAID via Cash.
// Creates a balanced manual deposit entry on Cash on Hand (1030) so P&L, Schedule C,
// Cash Flow, and Trial Balance reflect the cash revenue cleanly.
func MarkInvoicePaidCash(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice

	if err := db.DB.First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}
	if invoice.Status == "PAID" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invoice is already marked as PAID"})
	}
	if invoice.Status == "VOID" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot record payment on a VOID invoice"})
	}

	type cashPayInput struct {
		PaidDate string `json:"paidDate"`
		Notes    string `json:"notes"`
	}
	var input cashPayInput
	_ = c.Bind().JSON(&input)

	paidDate := time.Now().UTC()
	if strings.TrimSpace(input.PaidDate) != "" {
		if parsed, err := parseDateFlexible(input.PaidDate); err == nil {
			paidDate = parsed
		} else {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid paidDate format"})
		}
	}

	if utils.IsDateInClosedPeriod(paidDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot record cash payment in a closed accounting period.",
		})
	}

	cashAmount := invoice.BalanceDue
	if cashAmount.Cents <= 0 {
		cashAmount = invoice.TotalAmount
	}

	// Find Cash on Hand (1030) or fallback asset cash account
	var cashAccount models.ChartAccount
	var cashAccountID *uint
	if err := db.DB.Where("code = ? AND active = ?", "1030", true).First(&cashAccount).Error; err == nil {
		cashAccountID = &cashAccount.ID
	} else if err := db.DB.Where("type = ? AND LOWER(name) LIKE ? AND active = ?", "ASSET", "%cash%", true).Order("code ASC").First(&cashAccount).Error; err == nil {
		cashAccountID = &cashAccount.ID
	} else if err := db.DB.Where("code = ? AND active = ?", "1010", true).First(&cashAccount).Error; err == nil {
		cashAccountID = &cashAccount.ID
	}

	// Determine revenue category account
	revCatID := invoice.CategoryAccountID
	if revCatID == nil {
		var revAcc models.ChartAccount
		if err := db.DB.Where("code = ? AND active = ?", "4010", true).First(&revAcc).Error; err == nil {
			revCatID = &revAcc.ID
		} else if err := db.DB.Where("type = ? AND active = ?", "REVENUE", true).Order("code ASC").First(&revAcc).Error; err == nil {
			revCatID = &revAcc.ID
		}
	}

	cashNote := strings.TrimSpace(input.Notes)
	if cashNote == "" {
		cashNote = fmt.Sprintf("Paid in Cash — Invoice %s (%s)", invoice.InvoiceNumber, invoice.ClientName)
	}

	dbTx := db.DB.Begin()
	defer func() {
		if r := recover(); r != nil {
			dbTx.Rollback()
		}
	}()

	cashTx := models.BankTransaction{
		Date:              paidDate,
		Description:       fmt.Sprintf("Cash Payment — %s (%s)", invoice.InvoiceNumber, invoice.ClientName),
		Amount:            cashAmount,
		TransactionType:   "DEP",
		FITID:             fmt.Sprintf("CASH-INV-%d-%d", invoice.ID, time.Now().UnixNano()),
		IsManual:          true,
		ChartAccountID:    cashAccountID,
		CategoryAccountID: revCatID,
		AllocationStatus:  "BALANCED",
		ReviewStatus:      "APPROVED",
		Notes:             cashNote,
	}
	if err := dbTx.Create(&cashTx).Error; err != nil {
		dbTx.Rollback()
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to record cash payment transaction"})
	}

	invoice.BankTransactionID = &cashTx.ID
	invoice.PaidDate = &paidDate
	invoice.AmountPaid = invoice.TotalAmount
	invoice.BalanceDue = models.NewMoney(0)
	invoice.Status = "PAID"
	if err := dbTx.Omit(clause.Associations).Save(&invoice).Error; err != nil {
		dbTx.Rollback()
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update invoice cash payment status"})
	}

	paymentRecord := models.InvoicePayment{
		InvoiceID:         invoice.ID,
		BankTransactionID: &cashTx.ID,
		DepositAccountID:  cashAccountID,
		PaidDate:          paidDate,
		GrossAmount:       cashAmount,
		NetDepositAmount:  cashAmount,
		PaymentMethod:     "CASH",
		Notes:             cashNote,
	}
	_ = dbTx.Create(&paymentRecord).Error

	if err := dbTx.Commit().Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to commit cash payment"})
	}

	_ = utils.SyncInvoiceJournalEntries(db.DB, invoice.ID)
	db.DB.Preload("CategoryAccount").Preload("LineItems.ChartAccount").Preload("Payments").Preload("BankTransaction").Preload("BankTransaction.ChartAccount").Preload("LinkedExpenses").First(&invoice, invoice.ID)

	events.Broadcast("INVOICES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"invoice": invoice,
		"message": fmt.Sprintf("Invoice %s marked as PAID IN CASH ($%.2f recorded to Cash on Hand)", invoice.InvoiceNumber, cashAmount.Dollars()),
	})
}

// UnmatchInvoicePayment removes the link between an invoice and bank transaction (or synthetic cash payment).
func UnmatchInvoicePayment(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice

	if err := db.DB.First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}

	// Guard: if invoice has a paid date in a closed period, do not allow unmatch
	if invoice.PaidDate != nil && utils.IsDateInClosedPeriod(*invoice.PaidDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot unmatch payment for an invoice paid in a closed accounting period.",
		})
	}

	var req struct {
		PaymentID  *uint `json:"paymentId"`
		UnmatchAll bool  `json:"unmatchAll"`
	}
	_ = c.Bind().JSON(&req)

	var payments []models.InvoicePayment
	db.DB.Where("invoice_id = ?", invoice.ID).Order("paid_date ASC, id ASC").Find(&payments)

	if len(payments) > 1 && req.PaymentID == nil && !req.UnmatchAll {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"code":         "MULTI_PAYMENT_REQUIRES_SELECTION",
			"error":        "Invoice has multiple payments. Specify paymentId to unmatch one payment or pass unmatchAll: true.",
			"paymentCount": len(payments),
		})
	}

	if req.PaymentID != nil {
		var target *models.InvoicePayment
		for i := range payments {
			if payments[i].ID == *req.PaymentID {
				target = &payments[i]
				break
			}
		}
		if target == nil {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice payment not found"})
		}
		if utils.IsDateInClosedPeriod(target.PaidDate) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot unmatch a payment recorded in a closed accounting period.",
			})
		}

		syntheticCashTxID, err := detachBankTxForInvoice(&invoice, target.BankTransactionID, true)
		if err != nil {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot unmatch payment for a transaction in a closed accounting period.",
			})
		}

		db.DB.Delete(&models.InvoicePayment{}, target.ID)
		if syntheticCashTxID != nil {
			db.DB.Unscoped().Delete(&models.BankTransaction{}, *syntheticCashTxID)
			events.Broadcast("TRANSACTIONS_UPDATED", nil)
		}

		var remaining []models.InvoicePayment
		db.DB.Where("invoice_id = ?", invoice.ID).Order("paid_date ASC, id ASC").Find(&remaining)
		var paidCents int64
		var latestPaid *time.Time
		var latestTxID *uint
		for i := range remaining {
			paidCents += remaining[i].GrossAmount.Cents
			pDate := remaining[i].PaidDate
			latestPaid = &pDate
			if remaining[i].BankTransactionID != nil {
				txCopy := *remaining[i].BankTransactionID
				latestTxID = &txCopy
			}
		}
		balCents := invoice.TotalAmount.Cents - paidCents - invoice.CreditMemoAmount.Cents - invoice.WrittenOffAmount.Cents
		if balCents < 0 {
			balCents = 0
		}
		invoice.AmountPaid = models.Money{Cents: paidCents}
		invoice.BalanceDue = models.Money{Cents: balCents}
		invoice.PaidDate = latestPaid
		invoice.BankTransactionID = latestTxID
		if paidCents > 0 && balCents > 0 {
			invoice.Status = "PARTIALLY_PAID"
		} else if paidCents > 0 && balCents == 0 {
			invoice.Status = "PAID"
		} else {
			invoice.Status = "SENT"
		}
		if err := db.DB.Omit(clause.Associations).Save(&invoice).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to unmatch payment"})
		}
		_ = utils.SyncInvoiceJournalEntries(db.DB, invoice.ID)
		events.Broadcast("INVOICES_UPDATED", nil)
		events.Broadcast("SUMMARY_UPDATED", nil)
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"status":  "success",
			"invoice": invoice,
		})
	}

	var syntheticCashTxIDs []uint
	seenTx := make(map[uint]bool)
	for i := range payments {
		if utils.IsDateInClosedPeriod(payments[i].PaidDate) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot unmatch a payment recorded in a closed accounting period.",
			})
		}
		if payments[i].BankTransactionID != nil && !seenTx[*payments[i].BankTransactionID] {
			seenTx[*payments[i].BankTransactionID] = true
			synID, err := detachBankTxForInvoice(&invoice, payments[i].BankTransactionID, true)
			if err != nil {
				return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
					"error": "Cannot unmatch payment for a transaction in a closed accounting period.",
				})
			}
			if synID != nil {
				syntheticCashTxIDs = append(syntheticCashTxIDs, *synID)
			}
		}
	}
	if invoice.BankTransactionID != nil && !seenTx[*invoice.BankTransactionID] {
		syntheticCashTxID, err := detachInvoiceBankTransaction(&invoice, true)
		if err != nil {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Cannot unmatch payment for a transaction in a closed accounting period.",
			})
		}
		if syntheticCashTxID != nil {
			syntheticCashTxIDs = append(syntheticCashTxIDs, *syntheticCashTxID)
		}
	}

	invoice.BankTransactionID = nil
	invoice.Status = "SENT"
	invoice.PaidDate = nil
	invoice.AmountPaid = models.NewMoney(0)
	invoice.BalanceDue = invoice.TotalAmount

	if err := db.DB.Omit(clause.Associations).Save(&invoice).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to unmatch invoice"})
	}

	// Clean up synthetic cash payment transaction and InvoicePayment rows after FK on invoice is cleared
	db.DB.Where("invoice_id = ?", invoice.ID).Delete(&models.InvoicePayment{})
	if len(syntheticCashTxIDs) > 0 {
		for _, synID := range syntheticCashTxIDs {
			db.DB.Unscoped().Delete(&models.BankTransaction{}, synID)
		}
		events.Broadcast("TRANSACTIONS_UPDATED", nil)
	}
	_ = utils.SyncInvoiceJournalEntries(db.DB, invoice.ID)

	events.Broadcast("INVOICES_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"invoice": invoice,
	})
}

// GetMatchingDeposits finds candidate bank deposits that match this invoice.
func GetMatchingDeposits(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice

	if err := db.DB.First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}

	// 1. Exclude bank transactions already matched to any other active invoice
	var matchedTxIDs []uint
	db.DB.Model(&models.Invoice{}).
		Where("bank_transaction_id IS NOT NULL AND id != ?", invoice.ID).
		Pluck("bank_transaction_id", &matchedTxIDs)

	// 2. Query credit deposits (amount > 0)
	query := db.DB.Where(inBooksClause).Where("amount > 0")
	if len(matchedTxIDs) > 0 {
		query = query.Where("id NOT IN (?)", matchedTxIDs)
	}

	var candidates []models.BankTransaction
	query.Order("date DESC").
		Limit(25).
		Preload("ChartAccount").
		Preload("Category").
		Find(&candidates)

	type ScoredCandidate struct {
		Transaction models.BankTransaction `json:"transaction"`
		Score       int                    `json:"score"`
		Reason      string                 `json:"reason"`
	}

	clientTokens := strings.Fields(strings.ToLower(invoice.ClientName))

	var results []ScoredCandidate
	for _, cand := range candidates {
		score := 40
		var reasons []string

		// Amount match checks using exact integer-cent arithmetic
		diffTotalCents := cand.Amount.Sub(invoice.TotalAmount).Abs().Cents
		targetMoney := invoice.TotalAmount
		if invoice.BalanceDue.Cents > 0 && invoice.BalanceDue.Cents < invoice.TotalAmount.Cents {
			targetMoney = invoice.BalanceDue
		}
		diffTargetCents := cand.Amount.Sub(targetMoney).Abs().Cents
		amtDiffCents := diffTotalCents
		if diffTargetCents < amtDiffCents {
			amtDiffCents = diffTargetCents
		}
		if amtDiffCents <= 1 {
			score += 45
			if diffTotalCents <= 1 {
				reasons = append(reasons, "Exact amount match")
			} else {
				reasons = append(reasons, "Exact remaining balance match")
			}
		} else if amtDiffCents < 200 {
			score += 25
			reasons = append(reasons, "Close amount match (within $2)")
		} else if invoice.TotalAmount.Cents > 0 && amtDiffCents*10 < invoice.TotalAmount.Cents {
			score += 15
			reasons = append(reasons, "Similar amount (~10%)")
		}

		// Client name check in description
		descLower := strings.ToLower(cand.Description)
		nameMatched := false
		for _, token := range clientTokens {
			if len(token) >= 3 && strings.Contains(descLower, token) {
				nameMatched = true
				break
			}
		}
		if nameMatched {
			score += 25
			reasons = append(reasons, "Client name in transaction description")
		}

		// Date proximity
		if !cand.Date.Before(invoice.IssueDate) {
			score += 10
		}

		if len(reasons) == 0 {
			reasons = append(reasons, "Recent incoming bank deposit")
		}

		results = append(results, ScoredCandidate{
			Transaction: cand,
			Score:       score,
			Reason:      strings.Join(reasons, " • "),
		})
	}

	// Sort candidates by highest match score descending
	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	// Return top 8 best candidates
	if len(results) > 8 {
		results = results[:8]
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":     "success",
		"candidates": results,
	})
}

// CreateInvoiceCreditMemo applies a sales return / credit memo reduction against an open invoice (DR 4090 / CR 1100 A/R).
func CreateInvoiceCreditMemo(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice
	if err := db.DB.First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}
	if invoice.Status == "VOID" || invoice.Status == "DRAFT" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot issue credit memo against a DRAFT or VOID invoice"})
	}
	var req struct {
		Amount     models.Money `json:"amount"`
		CreditDate string       `json:"creditDate"`
		Reason     string       `json:"reason"`
	}
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	if req.Amount.Cents <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Credit memo amount must be positive"})
	}
	if req.Amount.Cents > invoice.BalanceDue.Cents {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Credit memo amount cannot exceed invoice balance due"})
	}
	creditDate := invoice.IssueDate
	if strings.TrimSpace(req.CreditDate) != "" {
		parsed, err := parseDateFlexible(req.CreditDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid creditDate format"})
		}
		creditDate = parsed
	}
	if utils.IsDateInClosedPeriod(creditDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot record credit memo in a closed accounting period"})
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		invoice.CreditMemoAmount = invoice.CreditMemoAmount.Add(req.Amount)
		invoice.BalanceDue = models.Money{Cents: invoice.BalanceDue.Cents - req.Amount.Cents}
		if invoice.BalanceDue.Cents <= 0 {
			invoice.BalanceDue = models.NewMoney(0)
			invoice.Status = "PAID"
			if invoice.PaidDate == nil {
				d := creditDate
				invoice.PaidDate = &d
			}
		}
		if strings.TrimSpace(req.Reason) != "" {
			prefix := strings.TrimSpace(invoice.Notes)
			noteLine := fmt.Sprintf("[Credit Memo $%.2f]: %s", req.Amount.Dollars(), strings.TrimSpace(req.Reason))
			if prefix == "" {
				invoice.Notes = noteLine
			} else {
				invoice.Notes = prefix + "\n" + noteLine
			}
		}
		if err := tx.Omit(clause.Associations).Save(&invoice).Error; err != nil {
			return err
		}
		return utils.SyncInvoiceJournalEntries(tx, invoice.ID)
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("CategoryAccount").Preload("LineItems.ChartAccount").Preload("Payments").First(&invoice, invoice.ID)
	events.Broadcast("INVOICES_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "invoice": invoice})
}

// WriteOffInvoiceBadDebt writes off uncollectible invoice A/R balance (DR 1150 Allowance for Doubtful Accounts / CR 1100 A/R).
func WriteOffInvoiceBadDebt(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var invoice models.Invoice
	if err := db.DB.First(&invoice, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Invoice not found"})
	}
	if invoice.Status == "VOID" || invoice.Status == "DRAFT" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot write off a DRAFT or VOID invoice"})
	}
	if invoice.BalanceDue.Cents <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invoice has no open balance due to write off"})
	}

	var req struct {
		Amount       models.Money `json:"amount"`
		WriteOffDate string       `json:"writeOffDate"`
		Reason       string       `json:"reason"`
	}
	_ = c.Bind().JSON(&req)
	woAmt := req.Amount
	if woAmt.Cents <= 0 {
		woAmt = invoice.BalanceDue
	}
	if woAmt.Cents > invoice.BalanceDue.Cents {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Write-off amount cannot exceed open balance due"})
	}

	woDate := time.Now().UTC()
	if strings.TrimSpace(req.WriteOffDate) != "" {
		parsed, err := parseDateFlexible(req.WriteOffDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid writeOffDate format"})
		}
		woDate = parsed
	}
	if utils.IsDateInClosedPeriod(woDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot write off bad debt in a closed accounting period"})
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		invoice.WrittenOffAmount = invoice.WrittenOffAmount.Add(woAmt)
		invoice.WrittenOffDate = &woDate
		invoice.BalanceDue = models.Money{Cents: invoice.BalanceDue.Cents - woAmt.Cents}
		if invoice.BalanceDue.Cents <= 0 {
			invoice.BalanceDue = models.NewMoney(0)
			invoice.Status = "WRITTEN_OFF"
		}
		if strings.TrimSpace(req.Reason) != "" {
			prefix := strings.TrimSpace(invoice.Notes)
			noteLine := fmt.Sprintf("[Bad Debt Write-Off $%.2f]: %s", woAmt.Dollars(), strings.TrimSpace(req.Reason))
			if prefix == "" {
				invoice.Notes = noteLine
			} else {
				invoice.Notes = prefix + "\n" + noteLine
			}
		}
		if err := tx.Omit(clause.Associations).Save(&invoice).Error; err != nil {
			return err
		}
		return utils.SyncInvoiceJournalEntries(tx, invoice.ID)
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("CategoryAccount").Preload("LineItems.ChartAccount").Preload("Payments").First(&invoice, invoice.ID)
	events.Broadcast("INVOICES_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "invoice": invoice})
}
