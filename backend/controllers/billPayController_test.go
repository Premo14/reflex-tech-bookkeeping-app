package controllers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/stretchr/testify/require"
)

func TestBillPayPartialVendorCreditDiscountVoidAndGLTieOut(t *testing.T) {
	app, byCode := setupSubledgerTestApp(t)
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
	status, tieResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/tie-out-health?basis=ACCRUAL&asOfDate=2026-03-31", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(0), tieResp["diagnostics"].(map[string]interface{})["errorCount"])

	// 2. Partial payment ($150 cash + $20 early discount = $170 settled -> $330 remaining)
	status, bp1Resp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/bill-payments", map[string]interface{}{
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
	status, bp2Resp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/bill-payments", map[string]interface{}{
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
		st, tb := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/trial-balance?basis="+basis, nil)
		require.Equal(t, http.StatusOK, st)
		require.Equal(t, true, tb["report"].(map[string]interface{})["isBalanced"])
		st2, to := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/tie-out-health?basis="+basis, nil)
		require.Equal(t, http.StatusOK, st2)
		require.Equal(t, float64(0), to["diagnostics"].(map[string]interface{})["errorCount"])
	}

	// 4. Void first payment -> restores partial balance ($170) back onto bill
	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/bill-payments/%d/void", bp1ID), nil)
	require.Equal(t, http.StatusOK, status)
	require.NoError(t, db.DB.First(&billReload, bill.ID).Error)
	require.Equal(t, "PARTIALLY_PAID", billReload.PaymentStatus)
	require.Equal(t, int64(17000), billReload.BalanceDue.Cents)
	require.Equal(t, int64(17000), getGLNetCents(t, "2010", "ACCRUAL"))
}

func TestBillPayment_WithLinkedBankTransactionAndVoid(t *testing.T) {
	app, byCode := setupSubledgerTestApp(t)
	chkAcc := byCode["1010"].ID
	swAcc := byCode["5120"].ID

	// Seed unpaid AP bill ($500) + negative bank outflow ($-500) with an existing category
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
	require.NoError(t, db.DB.Create(&bill).Error)
	require.NoError(t, utils.SyncExpenseJournalEntry(db.DB, bill.ID))

	bt := models.BankTransaction{
		Date:              time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC),
		Description:       "ACH TO SERVERPRO",
		Amount:            models.NewMoney(-500.00),
		TransactionType:   "DEBIT",
		FITID:             "F-BP-LINK",
		ChartAccountID:    &chkAcc,
		CategoryAccountID: &swAcc,
	}
	require.NoError(t, db.DB.Create(&bt).Error)

	// Pay the bill linked to the bank transaction -> 201
	status, bpResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/bill-payments", map[string]interface{}{
		"paymentAccountId":  chkAcc,
		"bankTransactionId": bt.ID,
		"paidDate":          "2026-03-10",
		"paymentMethod":     "ACH",
		"allocations": []map[string]interface{}{
			{"expenseId": bill.ID, "amountApplied": 500.00, "discountApplied": 0},
		},
	})
	require.Equal(t, http.StatusCreated, status)
	bpID := uint(bpResp["billPayment"].(map[string]interface{})["id"].(float64))

	// Linked bank transaction is approved, balanced, and un-categorized
	var btReload models.BankTransaction
	require.NoError(t, db.DB.First(&btReload, bt.ID).Error)
	require.Equal(t, "APPROVED", btReload.ReviewStatus)
	require.Equal(t, "BALANCED", btReload.AllocationStatus)
	require.Nil(t, btReload.CategoryAccountID)

	// Void the payment -> 200; bank transaction returns to UNLINKED allocation
	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/bill-payments/%d/void", bpID), nil)
	require.Equal(t, http.StatusOK, status)

	require.NoError(t, db.DB.First(&btReload, bt.ID).Error)
	require.Equal(t, "APPROVED", btReload.ReviewStatus)
	require.Equal(t, "UNLINKED", btReload.AllocationStatus)
}

func TestAPBills_BillNumberAutoGen_OverdueFilter_AndDraftExcludesGL(t *testing.T) {
	app, byCode := setupSubledgerTestApp(t)
	app.Post("/api/expenses", CreateExpense)
	expAcc := byCode["5120"].ID

	pastDue := time.Now().UTC().AddDate(0, 0, -10).Format("2006-01-02")
	futureDue := time.Now().UTC().AddDate(0, 0, 15).Format("2006-01-02")
	billDate := time.Now().UTC().Format("2006-01-02")

	// 1. Draft bill must not post to GL
	st, draftResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/expenses", map[string]interface{}{
		"vendor":         "Draft Vendor",
		"description":    "Draft Electric Bill",
		"amount":         250.00,
		"timestamp":      billDate,
		"dueDate":        futureDue,
		"recordType":     "BILL",
		"paymentStatus":  "UNPAID",
		"ledgerStatus":   "DRAFT",
		"chartAccountId": expAcc,
	})
	require.Equal(t, http.StatusCreated, st)
	draftExp := draftResp["expense"].(map[string]interface{})
	draftID := uint(draftExp["id"].(float64))
	require.True(t, strings.HasPrefix(draftExp["billNumber"].(string), "BILL-"))

	var jeCount int64
	require.NoError(t, db.DB.Model(&models.JournalEntry{}).Where("source_type = ? AND source_id = ?", "EXPENSE", draftID).Count(&jeCount).Error)
	require.Equal(t, int64(0), jeCount)

	// 2. Overdue UNPAID bill
	st, overdueResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/expenses", map[string]interface{}{
		"vendor":         "Overdue Supply Co",
		"description":    "Past Due Materials",
		"amount":         400.00,
		"timestamp":      billDate,
		"dueDate":        pastDue,
		"recordType":     "BILL",
		"paymentStatus":  "UNPAID",
		"chartAccountId": expAcc,
	})
	require.Equal(t, http.StatusCreated, st)
	overdueExp := overdueResp["expense"].(map[string]interface{})
	require.Equal(t, true, overdueExp["isOverdue"])
	require.True(t, strings.HasPrefix(overdueExp["billNumber"].(string), "BILL-"))

	// 3. Upcoming UNPAID bill
	st, upcomingResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/expenses", map[string]interface{}{
		"vendor":         "Future Telecom",
		"description":    "Upcoming Fiber Bill",
		"amount":         120.00,
		"timestamp":      billDate,
		"dueDate":        futureDue,
		"recordType":     "BILL",
		"paymentStatus":  "UNPAID",
		"chartAccountId": expAcc,
	})
	require.Equal(t, http.StatusCreated, st)
	require.Equal(t, false, upcomingResp["expense"].(map[string]interface{})["isOverdue"])

	// Verify filters + summary counts
	st, ovRes := doSubledgerJSONReq(t, app, http.MethodGet, "/api/bills/unpaid?filter=overdue", nil)
	require.Equal(t, http.StatusOK, st)
	require.Len(t, ovRes["bills"].([]interface{}), 1)
	require.Equal(t, float64(1), ovRes["overdueCount"])
	require.Equal(t, float64(1), ovRes["upcomingCount"])
	require.Equal(t, float64(1), ovRes["draftCount"])

	st, upRes := doSubledgerJSONReq(t, app, http.MethodGet, "/api/bills/unpaid?filter=upcoming", nil)
	require.Equal(t, http.StatusOK, st)
	require.Len(t, upRes["bills"].([]interface{}), 1)

	st, drRes := doSubledgerJSONReq(t, app, http.MethodGet, "/api/bills/unpaid?filter=draft", nil)
	require.Equal(t, http.StatusOK, st)
	require.Len(t, drRes["bills"].([]interface{}), 1)

	// Tie-out check still passes with DRAFT bill present!
	st, tieRes := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/tie-out-health?basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, st)
	require.Equal(t, float64(0), tieRes["diagnostics"].(map[string]interface{})["errorCount"])
}
