package controllers

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/stretchr/testify/require"
)

func TestCounterpartyCRUDAndHistoryBackfill(t *testing.T) {
	app, byCode := setupSubledgerTestApp(t)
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
	status, syncResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/counterparties/sync", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(1), syncResp["createdVendors"])
	require.Equal(t, float64(1), syncResp["linkedExpenses"])
	require.Equal(t, float64(1), syncResp["createdCustomers"])
	require.Equal(t, float64(1), syncResp["linkedInvoices"])

	// Verify open balances computed on GetVendors & GetCustomers
	status, vResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/vendors", nil)
	require.Equal(t, http.StatusOK, status)
	vendors := vResp["vendors"].([]interface{})
	require.Len(t, vendors, 1)
	vObj := vendors[0].(map[string]interface{})
	require.Equal(t, "CloudHost Inc", vObj["name"])
	require.Equal(t, float64(250), vObj["openBalance"])
	vendorID := uint(vObj["id"].(float64))

	status, cResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/customers", nil)
	require.Equal(t, http.StatusOK, status)
	customers := cResp["customers"].([]interface{})
	require.Len(t, customers, 1)
	cObj := customers[0].(map[string]interface{})
	require.Equal(t, "Acme Manufacturing", cObj["name"])
	require.Equal(t, float64(800), cObj["openBalance"])
	customerID := uint(cObj["id"].(float64))

	// Update 1099 metadata & W-9 on vendor
	status, _ = doSubledgerJSONReq(t, app, http.MethodPut, fmt.Sprintf("/api/vendors/%d", vendorID), map[string]interface{}{
		"is1099Eligible": true,
		"w9Status":       "ON_FILE",
		"tinLast4":       "4821",
	})
	require.Equal(t, http.StatusOK, status)

	// Referenced vendor & customer cannot be deleted (409 Conflict)
	status, _ = doSubledgerJSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/vendors/%d", vendorID), nil)
	require.Equal(t, http.StatusConflict, status)
	status, _ = doSubledgerJSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/customers/%d", customerID), nil)
	require.Equal(t, http.StatusConflict, status)

	// Unused vendor can be created & deleted
	status, newV := doSubledgerJSONReq(t, app, http.MethodPost, "/api/vendors", map[string]interface{}{"name": "Temp Vendor"})
	require.Equal(t, http.StatusCreated, status)
	tempID := uint(newV["vendor"].(map[string]interface{})["id"].(float64))
	status, _ = doSubledgerJSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/vendors/%d", tempID), nil)
	require.Equal(t, http.StatusOK, status)
}

func TestCustomerRetainerCreditMemoBadDebtAndClearingSettlement(t *testing.T) {
	app, byCode := setupSubledgerTestApp(t)
	chkAcc := byCode["1010"].ID
	clrAcc := byCode["1090"].ID
	revAcc := byCode["4010"].ID

	// Create Customer
	status, cResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/customers", map[string]interface{}{"name": "Beacon Health"})
	require.Equal(t, http.StatusCreated, status)
	custID := uint(cResp["customer"].(map[string]interface{})["id"].(float64))

	// 1. Receive $1,000 Customer Retainer into Checking (1010 -> CR 2200 Deferred Revenue)
	status, retResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/retainers", map[string]interface{}{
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

	status, appResp := doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/retainers/%d/apply", retID), map[string]interface{}{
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

	status, cmResp := doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/invoices/%d/credit-memo", inv2.ID), map[string]interface{}{
		"amount":     100.00,
		"creditDate": "2026-04-16",
		"reason":     "Service hour dispute",
	})
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(400), cmResp["invoice"].(map[string]interface{})["balanceDue"])

	status, woResp := doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/invoices/%d/write-off", inv2.ID), map[string]interface{}{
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

	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/invoices/%d/match-payment", inv3.ID), map[string]interface{}{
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
	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, "/api/reconciliation/settle-clearing", map[string]interface{}{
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
	status, tieHealth := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/tie-out-health?basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(0), tieHealth["diagnostics"].(map[string]interface{})["errorCount"])
}

func TestCustomerRetainer_WithLinkedBankTransactionAndVoid(t *testing.T) {
	app, byCode := setupSubledgerTestApp(t)
	chkAcc := byCode["1010"].ID
	revAcc := byCode["4010"].ID

	// Create customer + seed positive deposit bank transaction with an existing category
	status, cResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/customers", map[string]interface{}{"name": "Lighthouse Legal"})
	require.Equal(t, http.StatusCreated, status)
	custID := uint(cResp["customer"].(map[string]interface{})["id"].(float64))

	bt := models.BankTransaction{
		Date:              time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC),
		Description:       "WIRE DEP LIGHTHOUSE",
		Amount:            models.NewMoney(1000.00),
		TransactionType:   "DEP",
		FITID:             "F-RET-LINK",
		ChartAccountID:    &chkAcc,
		CategoryAccountID: &revAcc,
	}
	require.NoError(t, db.DB.Create(&bt).Error)

	// Receive retainer linked to the deposit -> 201
	status, retResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/retainers", map[string]interface{}{
		"customerId":        custID,
		"depositAccountId":  chkAcc,
		"receivedDate":      "2026-04-01",
		"amount":            1000.00,
		"paymentMethod":     "WIRE",
		"bankTransactionId": bt.ID,
	})
	require.Equal(t, http.StatusCreated, status)
	retID := uint(retResp["retainer"].(map[string]interface{})["id"].(float64))

	// Linked bank transaction is approved, balanced, and un-categorized
	var btReload models.BankTransaction
	require.NoError(t, db.DB.First(&btReload, bt.ID).Error)
	require.Equal(t, "APPROVED", btReload.ReviewStatus)
	require.Equal(t, "BALANCED", btReload.AllocationStatus)
	require.Nil(t, btReload.CategoryAccountID)

	// Void the retainer -> 200; bank transaction returns to UNLINKED allocation
	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/retainers/%d/void", retID), nil)
	require.Equal(t, http.StatusOK, status)

	require.NoError(t, db.DB.First(&btReload, bt.ID).Error)
	require.Equal(t, "APPROVED", btReload.ReviewStatus)
	require.Equal(t, "UNLINKED", btReload.AllocationStatus)
}

func TestUpdateVendor_PartialPatchPreservesOmittedFields(t *testing.T) {
	app, _ := setupSubledgerTestApp(t)
	app.Patch("/api/vendors/:id", UpdateVendor)

	status, createResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/vendors", map[string]interface{}{
		"name":           "Northstar Plumbing",
		"legalName":      "Northstar Plumbing LLC",
		"email":          "ap@northstar.example",
		"phone":          "315-555-0199",
		"address":        "100 Genesee St, Utica, NY",
		"w9DocumentUri":  "w9_northstar.pdf",
		"notes":          "Preferred contractor",
		"is1099Eligible": true,
	})
	require.Equal(t, http.StatusCreated, status)
	vID := uint(createResp["vendor"].(map[string]interface{})["id"].(float64))

	status, patchResp := doSubledgerJSONReq(t, app, http.MethodPatch, fmt.Sprintf("/api/vendors/%d", vID), map[string]interface{}{
		"tinLast4": "9876",
		"w9Status": "ON_FILE",
	})
	require.Equal(t, http.StatusOK, status)

	v := patchResp["vendor"].(map[string]interface{})
	require.Equal(t, "9876", v["tinLast4"])
	require.Equal(t, "ON_FILE", v["w9Status"])
	require.Equal(t, "Northstar Plumbing LLC", v["legalName"])
	require.Equal(t, "ap@northstar.example", v["email"])
	require.Equal(t, "315-555-0199", v["phone"])
	require.Equal(t, "100 Genesee St, Utica, NY", v["address"])
	require.Equal(t, "w9_northstar.pdf", v["w9DocumentUri"])
	require.Equal(t, "Preferred contractor", v["notes"])
	require.Equal(t, true, v["is1099Eligible"])
}
