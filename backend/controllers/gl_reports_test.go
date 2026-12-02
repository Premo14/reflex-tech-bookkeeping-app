package controllers

import (
	"net/http"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
)

func TestDualBasisAndIndirectCashFlowAndYearEndClose(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	byCode := seedPhase1Accounts(t, testDB)
	checking := byCode["1010"]
	equip := byCode["1300"]
	accumDepr := byCode["1350"]
	loan := byCode["2510"]
	svcRev := byCode["4110"]
	softExp := byCode["5210"]
	deprExp := byCode["5720"]

	app := fiber.New()
	api := app.Group("/api")
	api.Get("/reports/pl", GetProfitLoss)
	api.Get("/reports/balance-sheet", GetBalanceSheet)
	api.Get("/reports/cash-flow", GetCashFlowSummary)
	api.Get("/reports/trial-balance", GetTrialBalance)
	api.Get("/reports/tie-out-health", GetTieOutDiagnostics)
	api.Get("/reports/drilldown", GetReportDrilldown)
	api.Post("/journal-entries", CreateManualJournalEntry)
	api.Post("/journal-entries/year-end-close", ExecuteYearEndClose)

	d1 := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 2, 18, 0, 0, 0, 0, time.UTC)

	// 1. Loan proceeds: $5,000 deposited into Checking
	btLoan := models.BankTransaction{
		Date: d1, Description: "Term Loan Proceeds", Amount: models.NewMoney(5000.00),
		TransactionType: "DEP", FITID: "PH1-LOAN-1", ChartAccountID: &checking.ID,
		CategoryAccountID: &loan.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	// 2. CapEx Equipment Purchase: -$2,000
	btCapex := models.BankTransaction{
		Date: d1, Description: "MacBook Pro Equipment", Amount: models.NewMoney(-2000.00),
		TransactionType: "DEBIT", FITID: "PH1-CAPEX-1", ChartAccountID: &checking.ID,
		CategoryAccountID: &equip.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	testDB.Create(&btLoan)
	testDB.Create(&btCapex)

	// 3. Accrual Invoice: $1,000 service + $80 tax ($1,080 total), half paid ($540 gross, $15 fee -> $525 net bank deposit)
	inv := models.Invoice{
		InvoiceNumber: "INV-PH1-1", ClientName: "Acme Corp", IssueDate: d1, DueDate: d1.AddDate(0, 0, 30),
		Subtotal: models.NewMoney(1000.00), TaxRate: 8.0, TaxAmount: models.NewMoney(80.00),
		TotalAmount: models.NewMoney(1080.00), AmountPaid: models.NewMoney(540.00), BalanceDue: models.NewMoney(540.00),
		Status: "PARTIALLY_PAID", PaidDate: &d2, CategoryAccountID: &svcRev.ID, ReviewStatus: "APPROVED",
		LineItems: []models.InvoiceLineItem{
			{LineOrder: 0, Description: "Advisory", Quantity: 1, UnitPrice: 1000.00, Amount: models.NewMoney(1000.00), IsTaxable: true, ChartAccountID: &svcRev.ID},
		},
		Payments: []models.InvoicePayment{
			{DepositAccountID: &checking.ID, PaidDate: d2, GrossAmount: models.NewMoney(540.00), FeeAmount: models.NewMoney(15.00), NetDepositAmount: models.NewMoney(525.00), PaymentMethod: "BANK"},
		},
	}
	testDB.Create(&inv)

	// 4. Unpaid Vendor Bill (A/P): $300 Software expense
	bill := models.Expense{
		Timestamp: d1, Vendor: "Datadog", Description: "Monitoring Bill",
		Amount: models.NewMoney(300.00), BalanceDue: models.NewMoney(300.00),
		PaymentStatus: "UNPAID", Tender: "other", ChartAccountID: &softExp.ID,
		AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	testDB.Create(&bill)

	// 5. Non-cash Monthly Depreciation JE: DR 5720 $100 / CR 1350 $100
	code, _ := doJSONMap(t, app, "POST", "/api/journal-entries", map[string]interface{}{
		"entryDate":   "2026-02-28",
		"memo":        "Feb Depreciation",
		"isAdjusting": true,
		"lines": []map[string]interface{}{
			{"chartAccountId": deprExp.ID, "debit": 100.00, "description": "Feb Depr"},
			{"chartAccountId": accumDepr.ID, "credit": 100.00, "description": "Accum Depr"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 creating depreciation JE, got %d", code)
	}

	// Verify Control Account Lock blocks direct manual JE to 1100 A/R
	arAcc := byCode["1100"]
	code, lockResp := doJSONMap(t, app, "POST", "/api/journal-entries", map[string]interface{}{
		"entryDate": "2026-02-28",
		"memo":      "Direct AR hack",
		"lines": []map[string]interface{}{
			{"chartAccountId": arAcc.ID, "debit": 50.00},
			{"chartAccountId": svcRev.ID, "credit": 50.00},
		},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 CONTROL_ACCOUNT_LOCKED on direct 1100 edit, got %d (%v)", code, lockResp)
	}

	// Sync all GL postings cleanly
	if err := utils.SyncAllJournalEntries(testDB); err != nil {
		t.Fatalf("SyncAllJournalEntries failed: %v", err)
	}

	// Check ACCRUAL P&L: Revenue = 1000, Expenses = 300 (bill) + 15 (fee) + 100 (depr) = 415 -> NetIncome = 585
	code, plAccrual := doJSONMap(t, app, "GET", "/api/reports/pl?startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL", nil)
	if code != 200 || plAccrual["totalRevenue"].(float64) != 1000.0 || plAccrual["totalExpenses"].(float64) != 415.0 || plAccrual["netIncome"].(float64) != 585.0 {
		t.Fatalf("unexpected ACCRUAL P&L: code=%d resp=%v", code, plAccrual)
	}

	// Check CASH P&L: Revenue = 500 (50% of 1000 pre-tax collected), Expenses = 15 (fee) + 100 (depr) = 115 -> NetIncome = 385
	code, plCash := doJSONMap(t, app, "GET", "/api/reports/pl?startDate=2026-01-01&endDate=2026-12-31&basis=CASH", nil)
	if code != 200 || plCash["totalRevenue"].(float64) != 500.0 || plCash["totalExpenses"].(float64) != 115.0 || plCash["netIncome"].(float64) != 385.0 {
		t.Fatalf("unexpected CASH P&L: code=%d resp=%v", code, plCash)
	}

	// Check ACCRUAL Balance Sheet balanced
	code, bsResp := doJSONMap(t, app, "GET", "/api/reports/balance-sheet?asOfDate=2026-12-31&basis=ACCRUAL", nil)
	if code != 200 {
		t.Fatalf("expected 200 BS, got %d", code)
	}
	bs := bsResp["report"].(map[string]interface{})
	if bs["isBalanced"] != true {
		t.Fatalf("expected Accrual Balance Sheet to balance, got %v", bs)
	}

	// Check GAAP Indirect Cash Flow reconciles exactly:
	// Cash movements: +5000 (loan) -2000 (equip) +525 (net invoice deposit) = $3,525.00
	code, cfResp := doJSONMap(t, app, "GET", "/api/reports/cash-flow?startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL", nil)
	if code != 200 {
		t.Fatalf("expected 200 Cash Flow, got %d", code)
	}
	cf := cfResp["report"].(map[string]interface{})
	icf := cf["indirectCashFlow"].(map[string]interface{})
	if icf["isReconciled"] != true || icf["endingCash"].(float64) != 3525.0 || icf["netChangeInCash"].(float64) != 3525.0 {
		t.Fatalf("expected Indirect Cash Flow reconciled at $3525.00, got %v", icf)
	}

	// Check Tie-Out Diagnostics: all 6 checks should pass
	code, diagResp := doJSONMap(t, app, "GET", "/api/reports/tie-out-health?asOfDate=2026-12-31&basis=ACCRUAL", nil)
	if code != 200 {
		t.Fatalf("expected 200 tie-out-health, got %d", code)
	}
	diag := diagResp["diagnostics"].(map[string]interface{})
	if diag["allHealthy"] != true || int(diag["errorCount"].(float64)) != 0 {
		t.Fatalf("expected allHealthy=true with 0 errors, got %v", diag)
	}

	// Check Drilldown ("Explain This Number") for 5210 Software
	code, ddResp := doJSONMap(t, app, "GET", "/api/reports/drilldown?accountCode=5210&startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL", nil)
	if code != 200 || ddResp["totalNet"].(float64) != 300.0 {
		t.Fatalf("unexpected drilldown for 5210: code=%d resp=%v", code, ddResp)
	}

	// Execute Year-End Close for 2026
	code, yecResp := doJSONMap(t, app, "POST", "/api/journal-entries/year-end-close", map[string]interface{}{
		"fiscalYear": 2026,
	})
	if code != http.StatusCreated || yecResp["netClosedTotal"].(float64) != 585.0 {
		t.Fatalf("expected 201 Year-End Close with net 585.0, got code=%d resp=%v", code, yecResp)
	}

	// Balance Sheet MUST remain balanced after Year-End Close (Retained Earnings = 585, Current Net Income = 0)
	code, bsAfter := doJSONMap(t, app, "GET", "/api/reports/balance-sheet?asOfDate=2026-12-31&basis=ACCRUAL", nil)
	if code != 200 {
		t.Fatalf("expected 200 BS after YEC, got %d", code)
	}
	bsAfterReport := bsAfter["report"].(map[string]interface{})
	if bsAfterReport["isBalanced"] != true || bsAfterReport["netIncome"].(float64) != 0.0 {
		t.Fatalf("expected post-YEC Balance Sheet balanced with 0 current net income (closed to Retained Earnings), got %v", bsAfterReport)
	}

	// P&L for 2026 must still preserve $585.00 net income (YEAR_END_CLOSE excluded from P&L)
	code, plAfter := doJSONMap(t, app, "GET", "/api/reports/pl?startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL", nil)
	if code != 200 || plAfter["netIncome"].(float64) != 585.0 {
		t.Fatalf("expected 2026 P&L preserved at 585.0 after YEC, got %v", plAfter)
	}
}

func TestExecuteYearEndClose_RespectsNonJanuaryFiscalYearStart(t *testing.T) {
	testDB := setupTestDB(t)
	t.Cleanup(teardownTestDB)

	byCode := seedPhase1Accounts(t, testDB)
	checking := byCode["1010"]
	svcRev := byCode["4110"]
	softExp := byCode["5210"]

	// Configure non-January fiscal year starting July 1 (month "07")
	testDB.Save(&models.AppSetting{Key: "FiscalYearStart", Value: "07"})

	app := fiber.New()
	app.Post("/api/journal-entries/year-end-close", ExecuteYearEndClose)

	// Entry BEFORE July 1, 2025 (prior fiscal year FY2025): $999 revenue -> MUST NOT be included in FY2026 (Jul 1, 2025 - Jun 30, 2026)
	priorDate := time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC)
	if err := testDB.Create(&models.JournalEntry{
		EntryNumber: "JE-PRIOR-FY",
		EntryDate:   priorDate,
		SourceType:  "MANUAL",
		Status:      "POSTED",
		Memo:        "Prior fiscal year revenue",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: checking.ID, Debit: models.NewMoneyFromCents(99900)},
			{LineOrder: 2, ChartAccountID: svcRev.ID, Credit: models.NewMoneyFromCents(99900)},
		},
	}).Error; err != nil {
		t.Fatalf("create prior JE: %v", err)
	}

	// Entries inside FY2026 (Jul 1, 2025 - Jun 30, 2026): $1,200 revenue in Oct 2025 and $450 expense in Feb 2026 -> net $750
	if err := testDB.Create(&models.JournalEntry{
		EntryNumber: "JE-FY26-REV",
		EntryDate:   time.Date(2025, 10, 10, 0, 0, 0, 0, time.UTC),
		SourceType:  "MANUAL",
		Status:      "POSTED",
		Memo:        "FY26 revenue",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: checking.ID, Debit: models.NewMoneyFromCents(120000)},
			{LineOrder: 2, ChartAccountID: svcRev.ID, Credit: models.NewMoneyFromCents(120000)},
		},
	}).Error; err != nil {
		t.Fatalf("create fy26 rev JE: %v", err)
	}

	if err := testDB.Create(&models.JournalEntry{
		EntryNumber: "JE-FY26-EXP",
		EntryDate:   time.Date(2026, 2, 12, 0, 0, 0, 0, time.UTC),
		SourceType:  "MANUAL",
		Status:      "POSTED",
		Memo:        "FY26 expense",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: softExp.ID, Debit: models.NewMoneyFromCents(45000)},
			{LineOrder: 2, ChartAccountID: checking.ID, Credit: models.NewMoneyFromCents(45000)},
		},
	}).Error; err != nil {
		t.Fatalf("create fy26 exp JE: %v", err)
	}

	code, yecResp := doJSONMap(t, app, http.MethodPost, "/api/journal-entries/year-end-close", map[string]interface{}{
		"fiscalYear": 2026,
		"closeDate":  "2026-06-30",
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %v", code, yecResp)
	}
	if yecResp["netClosedTotal"].(float64) != 750.0 {
		t.Fatalf("expected netClosedTotal=750.0 (excluding Jun 2025 prior-FY $999), got %v", yecResp["netClosedTotal"])
	}
}
