package controllers

import (
	"fmt"
	"github.com/gofiber/fiber/v3"
	"net/http"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"
	"testing"
	"time"
)

func TestInvoiceWritePathMoneyArithmetic(t *testing.T) {
	// 1. Repeated partial payments: 3 payments of $0.10 on a $0.30 invoice
	inv := models.Invoice{
		TotalAmount: models.NewMoney(0.30),
		AmountPaid:  models.NewMoney(0),
		BalanceDue:  models.NewMoney(0.30),
		Status:      "SENT",
	}

	payment := models.NewMoney(0.10)
	for i := 1; i <= 3; i++ {
		inv.AmountPaid = inv.AmountPaid.Add(payment)
		inv.BalanceDue = inv.TotalAmount.Sub(inv.AmountPaid)
	}

	if inv.BalanceDue.Cents != 0 {
		t.Errorf("Expected BalanceDue to be exactly 0 cents after 3x$0.10 payments, got %d cents", inv.BalanceDue.Cents)
	}
	if inv.AmountPaid.Cents != 30 {
		t.Errorf("Expected AmountPaid to be exactly 30 cents, got %d cents", inv.AmountPaid.Cents)
	}

	// 2. Tax rate calculation via PercentOf
	subtotal := models.NewMoney(100.00) // 10000 cents
	taxRate := 8.25                     // 8.25%
	tax := subtotal.PercentOf(taxRate)
	if tax.Cents != 825 {
		t.Errorf("Expected tax of 825 cents ($8.25), got %d cents", tax.Cents)
	}
	total := subtotal.Add(tax)
	if total.Cents != 10825 {
		t.Errorf("Expected total of 10825 cents ($108.25), got %d cents", total.Cents)
	}
}

func setupInvoiceRulesRoutes(app *fiber.App) {
	api := app.Group("/api")
	// Invoices
	api.Get("/invoices", GetInvoices)
	api.Post("/invoices", CreateInvoice)
	api.Get("/invoices/:id", GetInvoice)
	api.Patch("/invoices/:id", UpdateInvoice)
	api.Delete("/invoices/:id", DeleteInvoice)
	api.Post("/invoices/:id/match-payment", MatchInvoicePayment)
	api.Post("/invoices/:id/pay-cash", MarkInvoicePaidCash)
	api.Post("/invoices/:id/unmatch-payment", UnmatchInvoicePayment)
	api.Get("/invoices/:id/candidates", GetMatchingDeposits)
	// Rules
	api.Get("/rules", GetRules)
	api.Get("/rules/suggestions", GetRuleSuggestions)
	api.Post("/rules", CreateRule)
	api.Get("/rules/:id", GetRule)
	api.Patch("/rules/:id", UpdateRule)
	api.Delete("/rules/:id", DeleteRule)
	api.Post("/rules/reorder", ReorderRules)
	api.Post("/rules/apply-all", ApplyAllRules)
	api.Post("/rules/preview", TestRulePreview)
}

func TestInvoiceDateAndOverdueHelpers(t *testing.T) {
	if _, err := parseDateFlexible("   "); err == nil {
		t.Fatal("expected error for empty date")
	}
	if _, err := parseDateFlexible("not-a-date"); err == nil {
		t.Fatal("expected error for malformed date")
	}
	parsedRFC, err := parseDateFlexible("2026-04-10T15:30:00Z")
	if err != nil || parsedRFC.Day() != 10 {
		t.Fatalf("unexpected RFC3339 parse: %v %v", parsedRFC, err)
	}
	parsedShort, err := parseDateFlexible("2026-05-01 extra")
	if err != nil || parsedShort.Month() != 5 {
		t.Fatalf("unexpected short date parse: %v %v", parsedShort, err)
	}

	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	if got := calculateDueDate(base, "Net 30", "2026-03-12"); got.Day() != 12 {
		t.Fatalf("expected explicit due date 12th, got %v", got)
	}
	if got := calculateDueDate(base, "Due on Receipt", ""); !got.Equal(base) {
		t.Fatalf("expected Due on Receipt to match base date, got %v", got)
	}
	if got := calculateDueDate(base, "Net 15", ""); !got.Equal(base.AddDate(0, 0, 15)) {
		t.Fatalf("expected +15 days, got %v", got)
	}
	if got := calculateDueDate(base, "Net 60", ""); !got.Equal(base.AddDate(0, 0, 60)) {
		t.Fatalf("expected +60 days, got %v", got)
	}
	if got := calculateDueDate(base, "", ""); !got.Equal(base.AddDate(0, 0, 30)) {
		t.Fatalf("expected default +30 days, got %v", got)
	}

	// Nil DB check on SweepOverdueInvoices
	origDB := db.DB
	db.DB = nil
	if count := SweepOverdueInvoices(); count != 0 {
		db.DB = origDB
		t.Fatalf("expected 0 from SweepOverdueInvoices with nil DB, got %d", count)
	}
	db.DB = origDB

	testDB := setupTestDB(t)
	defer teardownTestDB()

	past := time.Now().UTC().AddDate(0, 0, -5)
	future := time.Now().UTC().AddDate(0, 0, 10)
	testDB.Create(&models.Invoice{InvoiceNumber: "INV-PAST-1", ClientName: "A", IssueDate: past.AddDate(0, 0, -30), DueDate: past, TotalAmount: models.NewMoney(100), BalanceDue: models.NewMoney(100), Status: "SENT"})
	testDB.Create(&models.Invoice{InvoiceNumber: "INV-PAST-2", ClientName: "B", IssueDate: past.AddDate(0, 0, -30), DueDate: past, TotalAmount: models.NewMoney(100), BalanceDue: models.NewMoney(50), Status: "PARTIALLY_PAID"})
	testDB.Create(&models.Invoice{InvoiceNumber: "INV-FUT-1", ClientName: "C", IssueDate: time.Now().UTC(), DueDate: future, TotalAmount: models.NewMoney(100), BalanceDue: models.NewMoney(100), Status: "SENT"})

	if updated := SweepOverdueInvoices(); updated != 2 {
		t.Fatalf("expected 2 invoices swept to OVERDUE, got %d", updated)
	}
}

func TestInvoiceAndRulesNilDBGuards(t *testing.T) {
	origDB := db.DB
	db.DB = nil
	defer func() { db.DB = origDB }()

	app := fiber.New()
	setupInvoiceRulesRoutes(app)

	endpoints := [][2]string{
		{"GET", "/api/invoices"},
		{"GET", "/api/invoices/1"},
		{"POST", "/api/invoices"},
		{"PATCH", "/api/invoices/1"},
		{"DELETE", "/api/invoices/1"},
		{"POST", "/api/invoices/1/match-payment"},
		{"POST", "/api/invoices/1/pay-cash"},
		{"POST", "/api/invoices/1/unmatch-payment"},
		{"GET", "/api/invoices/1/candidates"},
		{"GET", "/api/rules"},
		{"GET", "/api/rules/1"},
		{"POST", "/api/rules"},
		{"PATCH", "/api/rules/1"},
		{"DELETE", "/api/rules/1"},
		{"POST", "/api/rules/reorder"},
		{"POST", "/api/rules/apply-all"},
		{"POST", "/api/rules/preview"},
		{"GET", "/api/rules/suggestions"},
	}

	for _, ep := range endpoints {
		code, _ := doJSONMap(t, app, ep[0], ep[1], nil)
		if code != http.StatusInternalServerError {
			t.Errorf("%s %s with nil DB: expected 500, got %d", ep[0], ep[1], code)
		}
	}
}

func TestInvoiceCRUDFiltersAndDelete(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := fiber.New()
	setupInvoiceRulesRoutes(app)

	// Seed ChartAccounts
	rev := models.ChartAccount{Code: "4010", Name: "Service Revenue", Type: "REVENUE", Active: true}
	inactiveRev := models.ChartAccount{Code: "4099", Name: "Old Revenue", Type: "REVENUE", Active: false}
	testDB.Create(&rev)
	testDB.Create(&inactiveRev)

	// Bad JSON & missing clientName & invalid dueDate & inactive/missing category
	if code, _ := doJSONMap(t, app, "POST", "/api/invoices", "{bad"); code != 400 {
		t.Fatalf("expected 400 invalid JSON, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{"clientName": "  "}); code != 400 {
		t.Fatalf("expected 400 empty client, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"clientName": "Acme Corp", "issueDate": "2026-04-10", "dueDate": "2026-04-01",
	}); code != 400 {
		t.Fatalf("expected 400 dueDate before issueDate, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"clientName": "Acme Corp", "categoryAccountId": 999999,
	}); code != 400 {
		t.Fatalf("expected 400 unknown category, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"clientName": "Acme Corp", "categoryAccountId": inactiveRev.ID,
	}); code != 400 {
		t.Fatalf("expected 400 inactive category, got %d", code)
	}

	// Create first invoice with quantity*unitPrice + explicit Amount + TaxRate -> auto number INV-2026-001
	code, created1 := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"clientName":   "Northstar Labs",
		"clientEmail":  "billing@northstar.test",
		"issueDate":    "2026-04-05",
		"paymentTerms": "Net 15",
		"taxRate":      8.0,
		"status":       "SENT",
		"items": []map[string]interface{}{
			{"description": "Consulting", "quantity": 2, "unitPrice": 500.0},
			{"description": "Setup Fee", "amount": 250.0},
		},
	})
	if code != 201 {
		t.Fatalf("expected 201 create invoice, got %d: %v", code, created1)
	}
	inv1 := created1["invoice"].(map[string]interface{})
	inv1ID := uint(inv1["id"].(float64))
	if inv1["invoiceNumber"] != "INV-2026-001" {
		t.Fatalf("expected INV-2026-001, got %v", inv1["invoiceNumber"])
	}
	// 1250 + 8% (100) = 1350
	if inv1["totalAmount"].(float64) != 1350.0 {
		t.Fatalf("expected total 1350.0, got %v", inv1["totalAmount"])
	}

	// Second auto-numbered invoice in 2026 marked PAID on creation + VOID invoice
	code, created2 := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"clientName": "Beta Builders",
		"issueDate":  "2026-04-12",
		"status":     "PAID",
		"items":      []map[string]interface{}{{"description": "Sprint", "quantity": 1, "unitPrice": 400.0}},
	})
	if code != 201 {
		t.Fatalf("expected 201 create second invoice, got %d", code)
	}
	inv2 := created2["invoice"].(map[string]interface{})
	inv2ID := uint(inv2["id"].(float64))
	if inv2["invoiceNumber"] != "INV-2026-002" {
		t.Fatalf("expected INV-2026-002, got %v", inv2["invoiceNumber"])
	}

	// Third VOID invoice in 2025
	code, _ = doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"invoiceNumber": "INV-VOID-1",
		"clientName":    "Voided LLC",
		"issueDate":     "2025-11-15",
		"dueDate":       "2025-11-30",
		"status":        "VOID",
		"items":         []map[string]interface{}{{"description": "Canceled", "amount": 999.0}},
	})
	if code != 201 {
		t.Fatalf("expected 201 VOID invoice, got %d", code)
	}

	// List all + summary checks (VOID excluded from totalInvoiced & totalUnpaid)
	code, listResp := doJSONMap(t, app, "GET", "/api/invoices", nil)
	if code != 200 {
		t.Fatalf("expected 200 GET /invoices, got %d", code)
	}
	summary := listResp["summary"].(map[string]interface{})
	if summary["totalInvoiced"].(float64) != 1750.0 || summary["totalPaid"].(float64) != 400.0 || summary["totalUnpaid"].(float64) != 1350.0 {
		t.Fatalf("unexpected invoice summary: %v", summary)
	}

	// Filters: status (SweepOverdueInvoices transitions past-due SENT -> OVERDUE), search, year
	code, filtered := doJSONMap(t, app, "GET", "/api/invoices?status=OVERDUE&search=northstar&year=2026", nil)
	if code != 200 || len(filtered["invoices"].([]interface{})) != 1 {
		t.Fatalf("expected 1 filtered overdue invoice, got code=%d resp=%v", code, filtered)
	}
	// Search by invoice amount (both integer and formatted currency)
	code, amtFiltered := doJSONMap(t, app, "GET", "/api/invoices?search=$1,350.00", nil)
	if code != 200 || len(amtFiltered["invoices"].([]interface{})) != 1 {
		t.Fatalf("expected 1 invoice matching $1,350.00, got code=%d resp=%v", code, amtFiltered)
	}
	code, amtFiltered2 := doJSONMap(t, app, "GET", "/api/invoices?search=400", nil)
	if code != 200 || len(amtFiltered2["invoices"].([]interface{})) != 1 {
		t.Fatalf("expected 1 invoice matching amount 400, got code=%d resp=%v", code, amtFiltered2)
	}
	// Date range filter (April 10–30, 2026 includes inv2 issued 2026-04-12 and excludes inv1 on 2026-04-05 & 2025 VOID)
	code, dateFiltered := doJSONMap(t, app, "GET", "/api/invoices?startDate=2026-04-10&endDate=2026-04-30", nil)
	if code != 200 || len(dateFiltered["invoices"].([]interface{})) != 1 {
		t.Fatalf("expected 1 invoice in 2026-04-10..2026-04-30 date range, got code=%d resp=%v", code, dateFiltered)
	}

	// GetInvoice 200 & 404
	if code, _ = doJSONMap(t, app, "GET", "/api/invoices/"+itoa(inv1ID), nil); code != 200 {
		t.Fatalf("expected 200 GetInvoice, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "GET", "/api/invoices/999999", nil); code != 404 {
		t.Fatalf("expected 404 missing invoice, got %d", code)
	}

	// UpdateInvoice validations & recalculations
	if code, _ = doJSONMap(t, app, "PATCH", "/api/invoices/999999", map[string]interface{}{}); code != 404 {
		t.Fatalf("expected 404 UpdateInvoice missing, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(inv1ID), "{bad"); code != 400 {
		t.Fatalf("expected 400 UpdateInvoice bad JSON, got %d", code)
	}

	// Invoice number INV-{...} normalization, validation & uniqueness checks
	code, normResp := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"invoiceNumber": "2026-77",
		"clientName":    "Norm Client",
		"issueDate":     "2026-05-01",
		"status":        "DRAFT",
		"items":         []map[string]interface{}{{"description": "Audit", "amount": 100.0}},
	})
	if code != 201 {
		t.Fatalf("expected 201 normalized create, got %d: %v", code, normResp)
	}
	normInv := normResp["invoice"].(map[string]interface{})
	normID := uint(normInv["id"].(float64))
	if normInv["invoiceNumber"] != "INV-2026-77" {
		t.Fatalf("expected INV-2026-77, got %v", normInv["invoiceNumber"])
	}

	code, normResp2 := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"invoiceNumber": "  #inv_custom 09 ",
		"clientName":    "Norm Client 2",
		"issueDate":     "2026-05-01",
		"status":        "DRAFT",
		"items":         []map[string]interface{}{{"description": "Setup", "amount": 50.0}},
	})
	if code != 201 || normResp2["invoice"].(map[string]interface{})["invoiceNumber"] != "INV-CUSTOM-09" {
		t.Fatalf("expected INV-CUSTOM-09, got code=%d resp=%v", code, normResp2)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"invoiceNumber": "INV-",
		"clientName":    "Bad Inv",
		"items":         []map[string]interface{}{{"description": "Bad", "amount": 10.0}},
	}); code != 400 {
		t.Fatalf("expected 400 for bare INV-, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"invoiceNumber": "2026-77",
		"clientName":    "Dup Client",
		"items":         []map[string]interface{}{{"description": "Dup", "amount": 10.0}},
	}); code != 400 {
		t.Fatalf("expected 400 for duplicate normalized INV-2026-77, got %d", code)
	}
	if code, putResp := doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(normID), map[string]interface{}{
		"invoiceNumber": "8801",
	}); code != 200 || putResp["invoice"].(map[string]interface{})["invoiceNumber"] != "INV-8801" {
		t.Fatalf("expected PATCH to normalize invoiceNumber to INV-8801, got code=%d resp=%v", code, putResp)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(normID), map[string]interface{}{
		"invoiceNumber": "INV-",
	}); code != 400 {
		t.Fatalf("expected 400 for PATCH with bare INV-, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(normID), map[string]interface{}{
		"invoiceNumber": "INV-CUSTOM-09",
	}); code != 400 {
		t.Fatalf("expected 400 for PATCH duplicate invoiceNumber, got %d", code)
	}
	_, _ = doJSONMap(t, app, "DELETE", "/api/invoices/"+itoa(normID), nil)
	norm2ID := uint(normResp2["invoice"].(map[string]interface{})["id"].(float64))
	_, _ = doJSONMap(t, app, "DELETE", "/api/invoices/"+itoa(norm2ID), nil)
	if code, _ = doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(inv1ID), map[string]interface{}{
		"dueDate": "2026-01-01",
	}); code != 400 {
		t.Fatalf("expected 400 UpdateInvoice dueDate < issueDate, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(inv1ID), map[string]interface{}{
		"categoryAccountId": inactiveRev.ID,
	}); code != 400 {
		t.Fatalf("expected 400 UpdateInvoice inactive category, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(inv1ID), map[string]interface{}{
		"categoryAccountId": 999999,
	}); code != 400 {
		t.Fatalf("expected 400 UpdateInvoice missing category, got %d", code)
	}

	// Partial paid update then shrinking total so Paid >= Total transitions to PAID
	testDB.Model(&models.Invoice{}).Where("id = ?", inv1ID).Update("amount_paid", 600.0)
	code, updated := doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(inv1ID), map[string]interface{}{
		"clientName":        "Northstar Labs LLC",
		"clientEmail":       "ap@northstar.test",
		"clientAddress":     "123 Utica Ave",
		"issueDate":         "2026-04-06",
		"dueDate":           "2026-04-20",
		"notes":             "Updated terms",
		"paymentTerms":      "Net 15",
		"categoryAccountId": 0, // clears category cleanly
		"taxRate":           0,
		"items": []map[string]interface{}{
			{"description": "Reduced Scope", "amount": 500.0},
		},
	})
	if code != 200 || updated["invoice"].(map[string]interface{})["status"] != "PAID" {
		t.Fatalf("expected shrinking total below amountPaid to transition to PAID, got %d %v", code, updated)
	}

	// Update draft invoice to SENT (and increase items on existing invoice)
	code, createdDraft := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"clientName": "Gamma Draft Co",
		"issueDate":  "2026-11-10",
		"dueDate":    "2026-12-10",
		"status":     "DRAFT",
		"items":      []map[string]interface{}{{"description": "Setup", "quantity": 1, "unitPrice": 200.0}},
	})
	if code != 201 {
		t.Fatalf("expected 201 create draft invoice, got %d", code)
	}
	draftID := uint(createdDraft["invoice"].(map[string]interface{})["id"].(float64))
	code, updated2 := doJSONMap(t, app, "PATCH", "/api/invoices/"+itoa(draftID), map[string]interface{}{
		"status": "SENT",
	})
	if code != 200 || updated2["invoice"].(map[string]interface{})["status"] != "SENT" {
		t.Fatalf("expected 200 UpdateInvoice status=SENT, got %d %v", code, updated2)
	}

	// DeleteInvoice on normal & 404
	if code, _ = doJSONMap(t, app, "DELETE", "/api/invoices/999999", nil); code != 404 {
		t.Fatalf("expected 404 DeleteInvoice missing, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "DELETE", "/api/invoices/"+itoa(inv2ID), nil); code != 200 {
		t.Fatalf("expected 200 DeleteInvoice, got %d", code)
	}
}

func TestInvoicePaymentMatchCashUnmatchAndCandidates(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := fiber.New()
	setupInvoiceRulesRoutes(app)

	bankAcc := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	cashAcc := models.ChartAccount{Code: "1030", Name: "Cash on Hand", Type: "ASSET", Active: true}
	revAcc := models.ChartAccount{Code: "4010", Name: "Consulting Revenue", Type: "REVENUE", Active: true}
	testDB.Create(&bankAcc)
	testDB.Create(&cashAcc)
	testDB.Create(&revAcc)

	// Closed accounting period <= 2026-02-28
	testDB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-02-28"})

	issueDate := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	inv := models.Invoice{
		InvoiceNumber:     "INV-PAY-1",
		ClientName:        "Mohawk Valley Co",
		IssueDate:         issueDate,
		DueDate:           issueDate.AddDate(0, 0, 30),
		TotalAmount:       models.NewMoney(1000.00),
		BalanceDue:        models.NewMoney(1000.00),
		Status:            "SENT",
		CategoryAccountID: &revAcc.ID,
		DeclinedTxIDs:     ",888,",
	}
	voidInv := models.Invoice{
		InvoiceNumber: "INV-VOID-PAY",
		ClientName:    "Void Client",
		IssueDate:     issueDate,
		DueDate:       issueDate.AddDate(0, 0, 30),
		TotalAmount:   models.NewMoney(100.00),
		BalanceDue:    models.NewMoney(100.00),
		Status:        "VOID",
	}
	testDB.Create(&inv)
	testDB.Create(&voidInv)

	// Bank txs: debit, closed-period deposit, partial deposit, remaining balance deposit, extra deposits for scoring/ranking
	debitTx := models.BankTransaction{Date: time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), Description: "BANK FEE", Amount: models.NewMoney(-25.00), FITID: "F-DEB", ChartAccountID: &bankAcc.ID}
	closedTx := models.BankTransaction{Date: time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC), Description: "OLD DEP", Amount: models.NewMoney(1000.00), FITID: "F-CLS", ChartAccountID: &bankAcc.ID}
	partialTx := models.BankTransaction{Date: time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC), Description: "MOHAWK PARTIAL ACH", Amount: models.NewMoney(400.00), FITID: "F-PART", ChartAccountID: &bankAcc.ID}
	remainderTx := models.BankTransaction{Date: time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC), Description: "MOHAWK VALLEY FINAL", Amount: models.NewMoney(600.00), FITID: "F-REM", ChartAccountID: &bankAcc.ID}
	closeAmtTx := models.BankTransaction{Date: time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC), Description: "ACH DEP", Amount: models.NewMoney(999.00), FITID: "F-CLOSE", ChartAccountID: &bankAcc.ID}
	pct10Tx := models.BankTransaction{Date: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Description: "WIRE DEP", Amount: models.NewMoney(950.00), FITID: "F-PCT10", ChartAccountID: &bankAcc.ID}
	otherMatchedTx := models.BankTransaction{Date: time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC), Description: "TAKEN DEP", Amount: models.NewMoney(500.00), FITID: "F-TAKEN", ChartAccountID: &bankAcc.ID}
	testDB.Create(&debitTx)
	testDB.Create(&closedTx)
	testDB.Create(&partialTx)
	testDB.Create(&remainderTx)
	testDB.Create(&closeAmtTx)
	testDB.Create(&pct10Tx)
	testDB.Create(&otherMatchedTx)

	// Extra invoices to occupy otherMatchedTx + test >8 truncation
	testDB.Create(&models.Invoice{
		InvoiceNumber: "INV-TAKEN", ClientName: "Taken", IssueDate: issueDate, DueDate: issueDate.AddDate(0, 0, 30),
		TotalAmount: models.NewMoney(500), BankTransactionID: &otherMatchedTx.ID, Status: "PAID",
	})
	for i := 0; i < 6; i++ {
		testDB.Create(&models.BankTransaction{
			Date: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), Description: fmt.Sprintf("MISC DEP %d", i),
			Amount: models.NewMoney(50.00 + float64(i)), FITID: fmt.Sprintf("F-EXTRA-%d", i), ChartAccountID: &bankAcc.ID,
		})
	}

	// Candidate scoring checks (404 + ranked list capped at 8, excluding otherMatchedTx)
	if code, _ := doJSONMap(t, app, "GET", "/api/invoices/999999/candidates", nil); code != 404 {
		t.Fatalf("expected 404 GetMatchingDeposits, got %d", code)
	}
	code, candResp := doJSONMap(t, app, "GET", "/api/invoices/"+itoa(inv.ID)+"/candidates", nil)
	if code != 200 {
		t.Fatalf("expected 200 candidates, got %d", code)
	}
	cands := candResp["candidates"].([]interface{})
	if len(cands) != 8 {
		t.Fatalf("expected top 8 candidates, got %d", len(cands))
	}
	for _, raw := range cands {
		txObj := raw.(map[string]interface{})["transaction"].(map[string]interface{})
		if uint(txObj["id"].(float64)) == otherMatchedTx.ID {
			t.Fatal("candidate list should exclude deposits already matched to other invoices")
		}
	}

	// Match validations
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/999999/match-payment", map[string]interface{}{"bankTransactionId": partialTx.ID}); code != 404 {
		t.Fatalf("expected 404 match missing invoice, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(voidInv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": partialTx.ID}); code != 400 {
		t.Fatalf("expected 400 match VOID invoice, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": 0}); code != 400 {
		t.Fatalf("expected 400 zero tx id, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": 999999}); code != 404 {
		t.Fatalf("expected 404 missing tx, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": debitTx.ID}); code != 400 {
		t.Fatalf("expected 400 debit tx, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": closedTx.ID}); code != 403 {
		t.Fatalf("expected 403 closed period tx, got %d", code)
	}

	// Partial match $400 -> PARTIALLY_PAID, BalanceDue $600
	code, partResp := doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": partialTx.ID})
	if code != 200 || partResp["invoice"].(map[string]interface{})["status"] != "PARTIALLY_PAID" {
		t.Fatalf("expected PARTIALLY_PAID, got %d %v", code, partResp)
	}

	// Idempotent duplicate match on partialTx -> stays $400 paid without double-counting
	code, dupResp := doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": partialTx.ID})
	if code != 200 || dupResp["invoice"].(map[string]interface{})["amountPaid"].(float64) != 400.0 {
		t.Fatalf("expected idempotent 200 without double-counting, got %d %v", code, dupResp)
	}

	// Candidate scoring should now recognize remainderTx ($600) as exact remaining balance
	code, candResp2 := doJSONMap(t, app, "GET", "/api/invoices/"+itoa(inv.ID)+"/candidates", nil)
	if code != 200 {
		t.Fatalf("expected 200 second candidates check, got %d", code)
	}
	topCand := candResp2["candidates"].([]interface{})[0].(map[string]interface{})
	if !strings.Contains(topCand["reason"].(string), "Exact remaining balance match") {
		t.Fatalf("expected top candidate reason to include exact remaining balance match, got %v", topCand["reason"])
	}

	// Complete match with remainderTx ($600) -> PAID
	testDB.Model(&models.Invoice{}).Where("id = ?", inv.ID).Update("declined_tx_ids", fmt.Sprintf(",%d,", remainderTx.ID))
	code, fullResp := doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": remainderTx.ID})
	if code != 200 || fullResp["invoice"].(map[string]interface{})["status"] != "PAID" {
		t.Fatalf("expected PAID after remainder match, got %d %v", code, fullResp)
	}

	// Unmatch in closed period blocked
	closedPaid := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
	testDB.Model(&models.Invoice{}).Where("id = ?", inv.ID).Update("paid_date", &closedPaid)
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/unmatch-payment", nil); code != 403 {
		t.Fatalf("expected 403 unmatch closed paidDate, got %d", code)
	}
	openPaid := time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC)
	testDB.Model(&models.Invoice{}).Where("id = ?", inv.ID).Update("paid_date", &openPaid)

	// Multi-payment unmatch without explicit selection must return 409, then unmatchAll: true unmatches to SENT
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/unmatch-payment", nil); code != 409 {
		t.Fatalf("expected 409 multi-payment guard without selection, got %d", code)
	}
	code, unmatched := doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/unmatch-payment", map[string]interface{}{"unmatchAll": true})
	if code != 200 || unmatched["invoice"].(map[string]interface{})["status"] != "SENT" {
		t.Fatalf("expected 200 unmatch to SENT, got %d %v", code, unmatched)
	}
	var refreshedInv models.Invoice
	testDB.First(&refreshedInv, inv.ID)
	if !strings.Contains(refreshedInv.DeclinedTxIDs, fmt.Sprintf(",%d,", remainderTx.ID)) {
		t.Fatalf("expected DeclinedTxIDs to contain ,%d,, got %q", remainderTx.ID, refreshedInv.DeclinedTxIDs)
	}

	// Second deposit match + Unmatch appending to existing DeclinedTxIDs + DeleteInvoice cleanup
	testDB.Model(&models.Invoice{}).Where("id = ?", inv.ID).Update("status", "SENT")
	doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/match-payment", map[string]interface{}{"bankTransactionId": partialTx.ID})
	doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/unmatch-payment", nil)
	testDB.First(&refreshedInv, inv.ID)
	if !strings.Contains(refreshedInv.DeclinedTxIDs, fmt.Sprintf(",%d,", partialTx.ID)) {
		t.Fatalf("expected DeclinedTxIDs to record second declined tx, got %q", refreshedInv.DeclinedTxIDs)
	}

	// MarkInvoicePaidCash validation & happy path
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/999999/pay-cash", map[string]interface{}{}); code != 404 {
		t.Fatalf("expected 404 pay-cash missing, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(voidInv.ID)+"/pay-cash", map[string]interface{}{}); code != 400 {
		t.Fatalf("expected 400 pay-cash VOID, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/pay-cash", map[string]interface{}{"paidDate": "bad-date"}); code != 400 {
		t.Fatalf("expected 400 pay-cash invalid date, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/pay-cash", map[string]interface{}{"paidDate": "2026-02-20"}); code != 403 {
		t.Fatalf("expected 403 pay-cash closed date, got %d", code)
	}

	code, cashResp := doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/pay-cash", map[string]interface{}{
		"paidDate": "2026-03-15",
		"notes":    "Cash envelope",
	})
	if code != 200 || cashResp["invoice"].(map[string]interface{})["status"] != "PAID" {
		t.Fatalf("expected 200 pay-cash, got %d %v", code, cashResp)
	}
	cashTxID := uint(cashResp["invoice"].(map[string]interface{})["bankTransactionId"].(float64))

	// Already PAID check
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/pay-cash", map[string]interface{}{}); code != 400 {
		t.Fatalf("expected 400 pay-cash already PAID, got %d", code)
	}

	// Unmatch synthetic cash payment deletes synthetic BankTransaction
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/unmatch-payment", nil); code != 200 {
		t.Fatalf("expected 200 unmatch synthetic cash, got %d", code)
	}
	var count int64
	testDB.Model(&models.BankTransaction{}).Where("id = ?", cashTxID).Count(&count)
	if count != 0 {
		t.Fatalf("expected synthetic cash tx %d to be deleted on unmatch, count=%d", cashTxID, count)
	}

	// Re-pay in cash then DeleteInvoice cleans up synthetic cash tx too
	code, cashResp2 := doJSONMap(t, app, "POST", "/api/invoices/"+itoa(inv.ID)+"/pay-cash", map[string]interface{}{"paidDate": "2026-03-16"})
	if code != 200 {
		t.Fatalf("expected 200 second pay-cash, got %d", code)
	}
	cashTx2ID := uint(cashResp2["invoice"].(map[string]interface{})["bankTransactionId"].(float64))
	if code, _ = doJSONMap(t, app, "DELETE", "/api/invoices/"+itoa(inv.ID), nil); code != 200 {
		t.Fatalf("expected 200 delete cash-paid invoice, got %d", code)
	}
	testDB.Model(&models.BankTransaction{}).Where("id = ?", cashTx2ID).Count(&count)
	if count != 0 {
		t.Fatalf("expected synthetic cash tx %d to be deleted on DeleteInvoice, count=%d", cashTx2ID, count)
	}

	// Unmatch 404 check
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/999999/unmatch-payment", nil); code != 404 {
		t.Fatalf("expected 404 unmatch missing invoice, got %d", code)
	}
}

func TestUnmatchInvoicePayment_MultiPaymentGuardAndSingleUnmatch(t *testing.T) {
	testDB := setupTestDB(t)
	t.Cleanup(teardownTestDB)
	byCode := seedPhase1Accounts(t, testDB)
	chkID := byCode["1010"].ID
	revID := byCode["4010"].ID

	app := newTestApp()
	app.Post("/api/invoices", CreateInvoice)
	app.Post("/api/invoices/:id/match-payment", MatchInvoicePayment)
	app.Post("/api/invoices/:id/unmatch-payment", UnmatchInvoicePayment)

	code, createResp := doJSONMap(t, app, "POST", "/api/invoices", map[string]interface{}{
		"clientName":    "MultiPay Client",
		"issueDate":     "2026-04-01",
		"dueDate":       "2026-05-01",
		"status":        "SENT",
		"invoiceNumber": "INV-MP-01",
		"lineItems": []map[string]interface{}{
			{"description": "Consulting", "quantity": 1, "unitPrice": 1000.00, "chartAccountId": revID},
		},
	})
	if code != 201 {
		t.Fatalf("expected 201 create invoice, got %d", code)
	}
	invID := uint(createResp["invoice"].(map[string]interface{})["id"].(float64))

	tx1 := models.BankTransaction{Date: time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC), Description: "Installment 1", Amount: models.NewMoney(400), TransactionType: "DEP", FITID: "MP-1", ChartAccountID: &chkID, ReviewStatus: "APPROVED", AllocationStatus: "BALANCED"}
	tx2 := models.BankTransaction{Date: time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC), Description: "Installment 2", Amount: models.NewMoney(600), TransactionType: "DEP", FITID: "MP-2", ChartAccountID: &chkID, ReviewStatus: "APPROVED", AllocationStatus: "BALANCED"}
	testDB.Create(&tx1)
	testDB.Create(&tx2)

	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(invID)+"/match-payment", map[string]interface{}{"bankTransactionId": tx1.ID, "amount": 400.00, "paidDate": "2026-04-05"}); code != 200 {
		t.Fatalf("expected 200 match tx1, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/invoices/"+itoa(invID)+"/match-payment", map[string]interface{}{"bankTransactionId": tx2.ID, "amount": 600.00, "paidDate": "2026-04-15"}); code != 200 {
		t.Fatalf("expected 200 match tx2, got %d", code)
	}

	// Empty unmatch must return 409 Conflict requiring paymentId or unmatchAll
	code, guardResp := doJSONMap(t, app, "POST", "/api/invoices/"+itoa(invID)+"/unmatch-payment", nil)
	if code != 409 || guardResp["code"] != "MULTI_PAYMENT_REQUIRES_SELECTION" {
		t.Fatalf("expected 409 MULTI_PAYMENT_REQUIRES_SELECTION, got code=%d resp=%v", code, guardResp)
	}

	var payments []models.InvoicePayment
	testDB.Where("invoice_id = ?", invID).Order("id ASC").Find(&payments)
	if len(payments) != 2 {
		t.Fatalf("expected 2 InvoicePayment rows, got %d", len(payments))
	}

	// Unmatch only payment #1
	code, singleResp := doJSONMap(t, app, "POST", "/api/invoices/"+itoa(invID)+"/unmatch-payment", map[string]interface{}{"paymentId": payments[0].ID})
	if code != 200 {
		t.Fatalf("expected 200 single unmatch, got %d: %v", code, singleResp)
	}
	invMap := singleResp["invoice"].(map[string]interface{})
	if invMap["status"] != "PARTIALLY_PAID" {
		t.Fatalf("expected status PARTIALLY_PAID, got %v", invMap["status"])
	}

	var rem []models.InvoicePayment
	testDB.Where("invoice_id = ?", invID).Find(&rem)
	if len(rem) != 1 || rem[0].ID != payments[1].ID {
		t.Fatalf("expected only payment #2 (%d) to remain, got %+v", payments[1].ID, rem)
	}
}
