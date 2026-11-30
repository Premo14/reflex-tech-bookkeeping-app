package controllers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

func setupPhase2TestApp(t *testing.T) (*fiber.App, map[string]models.ChartAccount) {
	t.Helper()
	database := setupTestDB(t)
	t.Cleanup(teardownTestDB)
	db.InitSchemaAndSeed(database)

	var accounts []models.ChartAccount
	require.NoError(t, database.Find(&accounts).Error)
	byCode := make(map[string]models.ChartAccount, len(accounts))
	for _, a := range accounts {
		byCode[a.Code] = a
	}

	app := newTestApp()
	api := app.Group("/api")
	api.Get("/vendors", GetVendors)
	api.Post("/vendors", CreateVendor)
	api.Put("/vendors/:id", UpdateVendor)
	api.Delete("/vendors/:id", DeleteVendor)
	api.Get("/customers", GetCustomers)
	api.Post("/customers", CreateCustomer)
	api.Put("/customers/:id", UpdateCustomer)
	api.Delete("/customers/:id", DeleteCustomer)
	api.Post("/counterparties/sync", SyncCounterpartiesFromHistory)

	api.Get("/retainers", GetCustomerRetainers)
	api.Post("/retainers", CreateCustomerRetainer)
	api.Post("/retainers/:id/apply", ApplyCustomerRetainerToInvoice)
	api.Post("/retainers/:id/void", VoidCustomerRetainer)

	api.Get("/bills/unpaid", GetUnpaidBills)
	api.Get("/bill-payments", GetBillPayments)
	api.Post("/bill-payments", CreateBillPayment)
	api.Post("/bill-payments/:id/void", VoidBillPayment)

	api.Post("/invoices/:id/match-payment", MatchInvoicePayment)
	api.Post("/invoices/:id/credit-memo", CreateInvoiceCreditMemo)
	api.Post("/invoices/:id/write-off", WriteOffInvoiceBadDebt)

	api.Patch("/transactions/:id", UpdateTransaction)
	api.Delete("/transactions/:id", DeleteTransaction)
	api.Get("/reconciliations/workspace", GetReconciliationWorkspace)
	api.Get("/reconciliations", ListStatementReconciliations)
	api.Post("/reconciliations", SaveStatementReconciliation)
	api.Post("/reconciliations/:id/reopen", ReopenStatementReconciliation)
	api.Post("/reconciliation/settle-clearing", SettleProcessorClearing)

	api.Get("/reports/tie-out-health", GetTieOutDiagnostics)
	api.Get("/reports/trial-balance", GetTrialBalance)
	api.Get("/reports/pl", GetProfitLoss)
	api.Get("/system/backup/export", ExportSystemBackupJSON)
	api.Post("/system/backup/restore", RestoreSystemBackupJSON)

	return app, byCode
}

func doPhase2JSONReq(t *testing.T, app *fiber.App, method, path string, body interface{}) (int, map[string]interface{}) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var out map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func getGLNetCents(t *testing.T, code, basis string) int64 {
	t.Helper()
	var acc models.ChartAccount
	require.NoError(t, db.DB.Where("code = ?", code).First(&acc).Error)
	var sums struct {
		DR models.Money `gorm:"column:dr"`
		CR models.Money `gorm:"column:cr"`
	}
	err := db.DB.Table("journal_lines jl").
		Select("COALESCE(SUM(jl.debit), 0) as dr, COALESCE(SUM(jl.credit), 0) as cr").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Where("jl.chart_account_id = ? AND je.status != 'DRAFT'", acc.ID).
		Where("je.basis_scope IN ?", glBasisFilter(basis)).
		Scan(&sums).Error
	require.NoError(t, err)
	if acc.Type == "ASSET" || acc.Type == "EXPENSE" || acc.Type == "COGS" {
		return sums.DR.Cents - sums.CR.Cents
	}
	return sums.CR.Cents - sums.DR.Cents
}

func TestPhase2_CounterpartyCRUDAndHistoryBackfill(t *testing.T) {
	app, byCode := setupPhase2TestApp(t)
	swAcc := byCode["5120"].ID
	revAcc := byCode["4010"].ID

	// Seed historical expense & invoice without counterparty FKs
	exp := models.Expense{
		Timestamp:      time.Date(2026, 2, 10, 12, 0, 0, 0, time.UTC),
		Vendor:         "CloudHost Inc",
		Description:    "February Hosting Bill",
		Amount:         models.NewMoney(250.00),
		BalanceDue:     models.NewMoney(250.00),
		PaymentStatus:  "UNPAID",
		ChartAccountID: &swAcc,
		ReviewStatus:   "APPROVED",
	}
	require.NoError(t, db.DB.Create(&exp).Error)

	inv := models.Invoice{
		InvoiceNumber:     "INV-2026-001",
		ClientName:        "Acme Manufacturing",
		ClientEmail:       "ap@acme.example",
		IssueDate:         time.Date(2026, 2, 12, 12, 0, 0, 0, time.UTC),
		DueDate:           time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC),
		Subtotal:          models.NewMoney(800.00),
		TotalAmount:       models.NewMoney(800.00),
		BalanceDue:        models.NewMoney(800.00),
		Status:            "SENT",
		CategoryAccountID: &revAcc,
	}
	require.NoError(t, db.DB.Create(&inv).Error)

	// Run Backfill Sync
	status, syncResp := doPhase2JSONReq(t, app, http.MethodPost, "/api/counterparties/sync", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(1), syncResp["createdVendors"])
	require.Equal(t, float64(1), syncResp["linkedExpenses"])
	require.Equal(t, float64(1), syncResp["createdCustomers"])
	require.Equal(t, float64(1), syncResp["linkedInvoices"])

	// Verify open balances computed on GetVendors & GetCustomers
	status, vResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/vendors", nil)
	require.Equal(t, http.StatusOK, status)
	vendors := vResp["vendors"].([]interface{})
	require.Len(t, vendors, 1)
	vObj := vendors[0].(map[string]interface{})
	require.Equal(t, "CloudHost Inc", vObj["name"])
	require.Equal(t, float64(250), vObj["openBalance"])
	vendorID := uint(vObj["id"].(float64))

	status, cResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/customers", nil)
	require.Equal(t, http.StatusOK, status)
	customers := cResp["customers"].([]interface{})
	require.Len(t, customers, 1)
	cObj := customers[0].(map[string]interface{})
	require.Equal(t, "Acme Manufacturing", cObj["name"])
	require.Equal(t, float64(800), cObj["openBalance"])
	customerID := uint(cObj["id"].(float64))

	// Update 1099 metadata & W-9 on vendor
	status, _ = doPhase2JSONReq(t, app, http.MethodPut, fmt.Sprintf("/api/vendors/%d", vendorID), map[string]interface{}{
		"is1099Eligible": true,
		"w9Status":       "ON_FILE",
		"tinLast4":       "4821",
	})
	require.Equal(t, http.StatusOK, status)

	// Referenced vendor & customer cannot be deleted (409 Conflict)
	status, _ = doPhase2JSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/vendors/%d", vendorID), nil)
	require.Equal(t, http.StatusConflict, status)
	status, _ = doPhase2JSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/customers/%d", customerID), nil)
	require.Equal(t, http.StatusConflict, status)

	// Unused vendor can be created & deleted
	status, newV := doPhase2JSONReq(t, app, http.MethodPost, "/api/vendors", map[string]interface{}{"name": "Temp Vendor"})
	require.Equal(t, http.StatusCreated, status)
	tempID := uint(newV["vendor"].(map[string]interface{})["id"].(float64))
	status, _ = doPhase2JSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/vendors/%d", tempID), nil)
	require.Equal(t, http.StatusOK, status)
}

func TestPhase2_BillPayPartialVendorCreditDiscountVoidAndGLTieOut(t *testing.T) {
	app, byCode := setupPhase2TestApp(t)
	swAcc := byCode["5120"].ID
	chkAcc := byCode["1010"].ID

	// 1. Create UNPAID bill ($500) + open Vendor Credit ($100)
	bill := models.Expense{
		Timestamp:      time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC),
		Vendor:         "ServerPro",
		Description:    "Dedicated Cluster",
		Amount:         models.NewMoney(500.00),
		BalanceDue:     models.NewMoney(500.00),
		PaymentStatus:  "UNPAID",
		ChartAccountID: &swAcc,
		ReviewStatus:   "APPROVED",
		LineItems: []models.ExpenseLineItem{
			{Description: "Nodes", Quantity: 1, UnitPrice: models.NewMoney(500.00), Amount: models.NewMoney(500.00), TotalLineAmount: models.NewMoney(500.00), ChartAccountID: &swAcc},
		},
	}
	credit := models.Expense{
		Timestamp:      time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC),
		Vendor:         "ServerPro",
		Description:    "SLA Credit Memo",
		Amount:         models.NewMoney(100.00),
		BalanceDue:     models.NewMoney(100.00),
		PaymentStatus:  "UNPAID",
		IsRefund:       true,
		ChartAccountID: &swAcc,
		ReviewStatus:   "APPROVED",
		LineItems: []models.ExpenseLineItem{
			{Description: "SLA Credit", Quantity: 1, UnitPrice: models.NewMoney(100.00), Amount: models.NewMoney(100.00), TotalLineAmount: models.NewMoney(100.00), ChartAccountID: &swAcc},
		},
	}
	require.NoError(t, db.DB.Create(&bill).Error)
	require.NoError(t, db.DB.Create(&credit).Error)
	require.NoError(t, utils.SyncExpenseJournalEntry(db.DB, bill.ID))
	require.NoError(t, utils.SyncExpenseJournalEntry(db.DB, credit.ID))

	// Net A/P 2010 = $400.00 accrual, $0.00 cash
	require.Equal(t, int64(40000), getGLNetCents(t, "2010", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "2010", "CASH"))
	require.Equal(t, int64(40000), getGLNetCents(t, "5120", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "5120", "CASH"))

	// Verify A/P tie-out diagnostic passes with open bill + open vendor credit
	status, tieResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/tie-out-health?basis=ACCRUAL&asOfDate=2026-03-31", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(0), tieResp["diagnostics"].(map[string]interface{})["errorCount"])

	// 2. Partial payment ($150 cash + $20 early discount = $170 settled -> $330 remaining)
	status, bp1Resp := doPhase2JSONReq(t, app, http.MethodPost, "/api/bill-payments", map[string]interface{}{
		"paymentAccountId": chkAcc,
		"paidDate":         "2026-03-10",
		"paymentMethod":    "ACH",
		"allocations": []map[string]interface{}{
			{"expenseId": bill.ID, "amountApplied": 150.00, "discountApplied": 20.00},
		},
	})
	require.Equal(t, http.StatusCreated, status)
	bp1ID := uint(bp1Resp["billPayment"].(map[string]interface{})["id"].(float64))

	var billReload models.Expense
	require.NoError(t, db.DB.First(&billReload, bill.ID).Error)
	require.Equal(t, "PARTIALLY_PAID", billReload.PaymentStatus)
	require.Equal(t, int64(33000), billReload.BalanceDue.Cents)

	// Cash basis now recognizes $150 expense
	require.Equal(t, int64(15000), getGLNetCents(t, "5120", "CASH"))
	require.Equal(t, int64(23000), getGLNetCents(t, "2010", "ACCRUAL")) // 400 - 170 = 230

	// 3. Final Bill Payment Run settling remaining $330 bill + applying $100 Vendor Credit -> $230 cash check
	status, bp2Resp := doPhase2JSONReq(t, app, http.MethodPost, "/api/bill-payments", map[string]interface{}{
		"paymentAccountId": chkAcc,
		"paidDate":         "2026-03-20",
		"paymentMethod":    "CHECK",
		"checkNumber":      "1042",
		"allocations": []map[string]interface{}{
			{"expenseId": bill.ID, "amountApplied": 330.00, "discountApplied": 0},
			{"expenseId": credit.ID, "amountApplied": 100.00, "discountApplied": 0},
		},
	})
	require.Equal(t, http.StatusCreated, status)
	require.Equal(t, float64(230), bp2Resp["billPayment"].(map[string]interface{})["totalPaid"])

	require.NoError(t, db.DB.First(&billReload, bill.ID).Error)
	require.Equal(t, "PAID", billReload.PaymentStatus)
	require.Equal(t, int64(0), billReload.BalanceDue.Cents)

	// Accrual A/P 2010 clears to $0.00, Cash 5120 = 150 + (330 - 100) = 380 ($500 - $100 credit - $20 discount = $380 cash)
	require.Equal(t, int64(0), getGLNetCents(t, "2010", "ACCRUAL"))
	require.Equal(t, int64(38000), getGLNetCents(t, "5120", "CASH"))

	// Full GL Rebuild preserves settled A/P bills cleanly!
	require.NoError(t, utils.SyncAllJournalEntries(db.DB))
	require.Equal(t, int64(0), getGLNetCents(t, "2010", "ACCRUAL"))
	require.Equal(t, int64(38000), getGLNetCents(t, "5120", "CASH"))

	// Trial Balance & Tie-Out balanced on both bases
	for _, basis := range []string{"ACCRUAL", "CASH"} {
		st, tb := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/trial-balance?basis="+basis, nil)
		require.Equal(t, http.StatusOK, st)
		require.Equal(t, true, tb["report"].(map[string]interface{})["isBalanced"])
		st2, to := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/tie-out-health?basis="+basis, nil)
		require.Equal(t, http.StatusOK, st2)
		require.Equal(t, float64(0), to["diagnostics"].(map[string]interface{})["errorCount"])
	}

	// 4. Void first payment -> restores partial balance ($170) back onto bill
	status, _ = doPhase2JSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/bill-payments/%d/void", bp1ID), nil)
	require.Equal(t, http.StatusOK, status)
	require.NoError(t, db.DB.First(&billReload, bill.ID).Error)
	require.Equal(t, "PARTIALLY_PAID", billReload.PaymentStatus)
	require.Equal(t, int64(17000), billReload.BalanceDue.Cents)
	require.Equal(t, int64(17000), getGLNetCents(t, "2010", "ACCRUAL"))
}

func TestPhase2_CustomerRetainerCreditMemoBadDebtAndClearingSettlement(t *testing.T) {
	app, byCode := setupPhase2TestApp(t)
	chkAcc := byCode["1010"].ID
	clrAcc := byCode["1090"].ID
	revAcc := byCode["4010"].ID

	// Create Customer
	status, cResp := doPhase2JSONReq(t, app, http.MethodPost, "/api/customers", map[string]interface{}{"name": "Beacon Health"})
	require.Equal(t, http.StatusCreated, status)
	custID := uint(cResp["customer"].(map[string]interface{})["id"].(float64))

	// 1. Receive $1,000 Customer Retainer into Checking (1010 -> CR 2200 Deferred Revenue)
	status, retResp := doPhase2JSONReq(t, app, http.MethodPost, "/api/retainers", map[string]interface{}{
		"customerId":       custID,
		"depositAccountId": chkAcc,
		"receivedDate":     "2026-04-01",
		"amount":           1000.00,
		"paymentMethod":    "WIRE",
	})
	require.Equal(t, http.StatusCreated, status)
	retID := uint(retResp["retainer"].(map[string]interface{})["id"].(float64))

	require.Equal(t, int64(100000), getGLNetCents(t, "2200", "ACCRUAL"))
	require.Equal(t, int64(100000), getGLNetCents(t, "2200", "CASH"))
	require.Equal(t, int64(0), getGLNetCents(t, "4010", "CASH")) // Not earned yet!

	// 2. Send Invoice ($600) & apply $600 of Retainer -> Retainer left = $400, Revenue recognized = $600
	inv1 := models.Invoice{
		InvoiceNumber:     "INV-RET-1",
		CustomerID:        &custID,
		ClientName:        "Beacon Health",
		IssueDate:         time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC),
		DueDate:           time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
		Subtotal:          models.NewMoney(600.00),
		TotalAmount:       models.NewMoney(600.00),
		BalanceDue:        models.NewMoney(600.00),
		Status:            "SENT",
		CategoryAccountID: &revAcc,
	}
	require.NoError(t, db.DB.Create(&inv1).Error)
	require.NoError(t, utils.SyncInvoiceJournalEntries(db.DB, inv1.ID))

	status, appResp := doPhase2JSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/retainers/%d/apply", retID), map[string]interface{}{
		"invoiceId":   inv1.ID,
		"appliedDate": "2026-04-12",
		"amount":      600.00,
	})
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(400), appResp["retainer"].(map[string]interface{})["remainingAmount"])
	require.Equal(t, "PAID", appResp["invoice"].(map[string]interface{})["status"])
	require.Equal(t, int64(40000), getGLNetCents(t, "2200", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "1100", "ACCRUAL"))
	require.Equal(t, int64(60000), getGLNetCents(t, "4010", "CASH"))

	// 3. Invoice ($500) -> Credit Memo ($100) + Bad Debt Write-Off ($400) -> $0 A/R
	inv2 := models.Invoice{
		InvoiceNumber:     "INV-CM-2",
		CustomerID:        &custID,
		ClientName:        "Beacon Health",
		IssueDate:         time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC),
		DueDate:           time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC),
		Subtotal:          models.NewMoney(500.00),
		TotalAmount:       models.NewMoney(500.00),
		BalanceDue:        models.NewMoney(500.00),
		Status:            "SENT",
		CategoryAccountID: &revAcc,
	}
	require.NoError(t, db.DB.Create(&inv2).Error)
	require.NoError(t, utils.SyncInvoiceJournalEntries(db.DB, inv2.ID))

	status, cmResp := doPhase2JSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/invoices/%d/credit-memo", inv2.ID), map[string]interface{}{
		"amount":     100.00,
		"creditDate": "2026-04-16",
		"reason":     "Service hour dispute",
	})
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(400), cmResp["invoice"].(map[string]interface{})["balanceDue"])

	status, woResp := doPhase2JSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/invoices/%d/write-off", inv2.ID), map[string]interface{}{
		"amount":       400.00,
		"writeOffDate": "2026-04-20",
		"reason":       "Customer bankrupt",
	})
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "WRITTEN_OFF", woResp["invoice"].(map[string]interface{})["status"])
	require.Equal(t, int64(-10000), getGLNetCents(t, "4090", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "1100", "ACCRUAL"))

	// 4. Invoice ($1,000) -> Match payment via Payment Processor Clearing (1090) with $30 fee, then Settle to Checking (1010)
	inv3 := models.Invoice{
		InvoiceNumber:     "INV-CLR-3",
		CustomerID:        &custID,
		ClientName:        "Beacon Health",
		IssueDate:         time.Date(2026, 4, 22, 12, 0, 0, 0, time.UTC),
		DueDate:           time.Date(2026, 5, 22, 12, 0, 0, 0, time.UTC),
		Subtotal:          models.NewMoney(1000.00),
		TotalAmount:       models.NewMoney(1000.00),
		BalanceDue:        models.NewMoney(1000.00),
		Status:            "SENT",
		CategoryAccountID: &revAcc,
	}
	require.NoError(t, db.DB.Create(&inv3).Error)
	require.NoError(t, utils.SyncInvoiceJournalEntries(db.DB, inv3.ID))

	status, _ = doPhase2JSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/invoices/%d/match-payment", inv3.ID), map[string]interface{}{
		"depositAccountId": clrAcc,
		"grossAmount":      1000.00,
		"feeAmount":        30.00,
		"paidDate":         "2026-04-23",
		"paymentMethod":    "STRIPE",
	})
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, int64(97000), getGLNetCents(t, "1090", "ACCRUAL"))
	require.Equal(t, int64(3000), getGLNetCents(t, "5810", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "1100", "ACCRUAL"))

	// Sweep $970 from 1090 Clearing to 1010 Checking ($965 net deposit + $5 payout fee) -> 1090 hits $0.00!
	status, _ = doPhase2JSONReq(t, app, http.MethodPost, "/api/reconciliation/settle-clearing", map[string]interface{}{
		"sourceAccountId":      clrAcc,
		"destinationAccountId": chkAcc,
		"settlementDate":       "2026-04-25",
		"netDepositAmount":     965.00,
		"feeAmount":            5.00,
		"description":          "Stripe Payout #991",
	})
	require.Equal(t, http.StatusCreated, status)
	require.Equal(t, int64(0), getGLNetCents(t, "1090", "ACCRUAL"))
	require.Equal(t, int64(3500), getGLNetCents(t, "5810", "ACCRUAL"))

	// Verify Tie-Out Diagnostics Healthy on Accrual
	status, tieHealth := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/tie-out-health?basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(0), tieHealth["diagnostics"].(map[string]interface{})["errorCount"])
}

func TestPhase2_StatementReconciliationLockReopenPeriodGuardAndBackup(t *testing.T) {
	app, byCode := setupPhase2TestApp(t)
	chkAcc := byCode["1010"].ID
	revAcc := byCode["4010"].ID
	swAcc := byCode["5120"].ID

	// Seed 2 bank transactions in Checking
	tx1 := models.BankTransaction{
		FITID:             "P2-TX-1",
		ChartAccountID:    &chkAcc,
		CategoryAccountID: &revAcc,
		Date:              time.Date(2026, 5, 5, 12, 0, 0, 0, time.UTC),
		Description:       "Client Wire In",
		Amount:            models.NewMoney(1200.00),
		IsManual:          true,
		ReviewStatus:      "APPROVED",
	}
	tx2 := models.BankTransaction{
		FITID:             "P2-TX-2",
		ChartAccountID:    &chkAcc,
		CategoryAccountID: &swAcc,
		Date:              time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
		Description:       "AWS Hosting",
		Amount:            models.NewMoney(-200.00),
		IsManual:          true,
		ReviewStatus:      "APPROVED",
	}
	require.NoError(t, db.DB.Create(&tx1).Error)
	require.NoError(t, db.DB.Create(&tx2).Error)

	// Workspace check
	status, wsResp := doPhase2JSONReq(t, app, http.MethodGet, fmt.Sprintf("/api/reconciliations/workspace?chartAccountId=%d", chkAcc), nil)
	require.Equal(t, http.StatusOK, status)
	require.Len(t, wsResp["transactions"].([]interface{}), 2)

	// Out-of-balance COMPLETED reconciliation rejects cleanly (400)
	status, oobResp := doPhase2JSONReq(t, app, http.MethodPost, "/api/reconciliations", map[string]interface{}{
		"chartAccountId":        chkAcc,
		"statementDate":         "2026-05-31",
		"beginningBalance":      0.00,
		"endingBalance":         950.00,
		"clearedTransactionIds": []uint{tx1.ID, tx2.ID},
		"status":                "COMPLETED",
	})
	require.Equal(t, http.StatusBadRequest, status)
	require.Equal(t, "STATEMENT_OUT_OF_BALANCE", oobResp["error"])

	// Balanced COMPLETED reconciliation ($1,200 - $200 = $1,000.00)
	status, recResp := doPhase2JSONReq(t, app, http.MethodPost, "/api/reconciliations", map[string]interface{}{
		"chartAccountId":        chkAcc,
		"statementDate":         "2026-05-31",
		"beginningBalance":      0.00,
		"endingBalance":         1000.00,
		"clearedTransactionIds": []uint{tx1.ID, tx2.ID},
		"status":                "COMPLETED",
		"notes":                 "May 2026 Bank Statement",
	})
	require.Equal(t, http.StatusCreated, status)
	recID := uint(recResp["reconciliation"].(map[string]interface{})["id"].(float64))

	// Mutating amount or deleting a RECONCILED transaction returns 403 Forbidden
	status, _ = doPhase2JSONReq(t, app, http.MethodPatch, fmt.Sprintf("/api/transactions/%d", tx1.ID), map[string]interface{}{
		"amount": 999.00,
	})
	require.Equal(t, http.StatusForbidden, status)
	status, _ = doPhase2JSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/transactions/%d", tx1.ID), nil)
	require.Equal(t, http.StatusForbidden, status)

	// Reopening unlocks transactions so category/amount can be edited
	status, _ = doPhase2JSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/reconciliations/%d/reopen", recID), nil)
	require.Equal(t, http.StatusOK, status)
	status, _ = doPhase2JSONReq(t, app, http.MethodPatch, fmt.Sprintf("/api/transactions/%d", tx1.ID), map[string]interface{}{
		"notes": "Reopened note update",
	})
	require.Equal(t, http.StatusOK, status)

	// Closed-period lock enforcement (BooksClosedDate = 2026-05-15 blocks May 10 entries)
	require.NoError(t, db.DB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-05-15"}).Error)
	status, _ = doPhase2JSONReq(t, app, http.MethodPost, "/api/bill-payments", map[string]interface{}{
		"paymentAccountId": chkAcc,
		"paidDate":         "2026-05-10",
		"allocations":      []map[string]interface{}{{"expenseId": 1, "amountApplied": 10}},
	})
	require.Equal(t, http.StatusForbidden, status)

	// Backup Export includes Phase 2 counts
	status, bkpResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/system/backup/export", nil)
	require.Equal(t, http.StatusOK, status)
	counts := bkpResp["counts"].(map[string]interface{})
	require.Equal(t, float64(1), counts["statementReconciliations"])
}
