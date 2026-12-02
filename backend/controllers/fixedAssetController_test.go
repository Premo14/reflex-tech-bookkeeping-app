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

func TestFixedAssetDepreciationDisposalLoansAndAIHints(t *testing.T) {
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
	api.Get("/fixed-assets", GetFixedAssets)
	api.Post("/fixed-assets", CreateFixedAsset)
	api.Post("/fixed-assets/post-depreciation", PostMonthlyAssetDepreciation)
	api.Post("/fixed-assets/:id/dispose", DisposeFixedAssetHandler)
	api.Get("/loans", GetLoans)
	api.Post("/loans", CreateLoan)
	api.Post("/loans/lines/:lineId/pay", RecordLoanPayment)
	api.Delete("/loans/:id", DeleteLoan)
	api.Get("/reports/trial-balance", GetTrialBalance)
	api.Get("/system/backup/export", ExportSystemBackupJSON)

	chk := byCode["1010"].ID
	equipAcc := byCode["1300"].ID
	accumAcc := byCode["1350"].ID
	deprExp := byCode["5720"].ID
	swAcc := byCode["5120"].ID
	loanLiab := byCode["2510"].ID
	intExp := byCode["5710"].ID

	// 1. Create an Expense >= $2,500 initially coded to 5120 Contract Labor -> verifies IRS CapEx Hint
	capExp := models.Expense{
		Timestamp:        time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC),
		Vendor:           "Apple Store",
		Description:      "Mac Studio Workstation Cluster",
		Amount:           models.NewMoney(6000.00),
		PaymentStatus:    "PAID",
		PaymentAccountID: &chk,
		ChartAccountID:   &swAcc,
		ReviewStatus:     "APPROVED",
		LineItems: []models.ExpenseLineItem{
			{Description: "Workstation", Quantity: 1, UnitPrice: models.NewMoney(6000), Amount: models.NewMoney(6000), TotalLineAmount: models.NewMoney(6000), ChartAccountID: &swAcc},
		},
	}
	require.NoError(t, db.DB.Create(&capExp).Error)
	require.NoError(t, utils.SyncExpenseJournalEntry(db.DB, capExp.ID))
	var reloadedCap models.Expense
	require.NoError(t, db.DB.First(&reloadedCap, capExp.ID).Error)
	require.Contains(t, reloadedCap.CapexHint, "$2,500")

	// Capitalize Expense as a Fixed Asset (Book 60m SL $100/mo vs Tax Section 179 full $6,000)
	status, faResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/fixed-assets", map[string]interface{}{
		"name":                  "Mac Studio Cluster",
		"assetClass":            "EQUIPMENT",
		"sourceExpenseId":       capExp.ID,
		"purchaseDate":          "2026-01-10",
		"placedInServiceDate":   "2026-01-15",
		"costBasis":             6000.00,
		"salvageValue":          0.00,
		"bookMethod":            "STRAIGHT_LINE",
		"bookUsefulLifeMonths":  60,
		"taxMethod":             "SECTION_179",
		"section179Amount":      6000.00,
		"assetAccountId":        equipAcc,
		"accumDeprAccountId":    accumAcc,
		"deprExpenseAccountId":  deprExp,
		"capitalizeFromExpense": true,
	})
	require.Equal(t, http.StatusCreated, status)
	assetID := uint(faResp["asset"].(map[string]interface{})["id"].(float64))
	require.Equal(t, int64(600000), getGLNetCents(t, "1300", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "5120", "ACCRUAL"))

	// Post 3 months depreciation through 2026-03-31
	status, depResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/fixed-assets/post-depreciation?throughDate=2026-03-31", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(3), depResp["entriesPosted"])
	require.Equal(t, float64(300), depResp["totalBookDepr"])
	require.Equal(t, float64(6000), depResp["totalTaxDepr"])
	require.Equal(t, int64(30000), getGLNetCents(t, "5720", "ACCRUAL"))
	// 1350 is ASSET contra-account with CR credit balance -> getGLNetCents returns DR - CR = -30000
	require.Equal(t, int64(-30000), getGLNetCents(t, "1350", "ACCRUAL"))

	// Dispose asset on 2026-04-15 for $5,900 -> NBV $5,700 -> +$200 Gain (4290)
	status, dispResp := doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/fixed-assets/%d/dispose", assetID), map[string]interface{}{
		"disposalDate":     "2026-04-15",
		"proceeds":         5900.00,
		"depositAccountId": chk,
	})
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "DISPOSED", dispResp["asset"].(map[string]interface{})["status"])
	require.Equal(t, int64(0), getGLNetCents(t, "1300", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "1350", "ACCRUAL"))
	require.Equal(t, int64(20000), getGLNetCents(t, "4290", "ACCRUAL"))

	// 2. Loan Account & Amortization Schedule ($12,000, 6.00% = 600 bps, 12 months)
	status, loanResp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/loans", map[string]interface{}{
		"name":                  "Equipment Term Loan",
		"lenderName":            "First Regional Bank",
		"chartAccountId":        loanLiab,
		"interestAccountId":     intExp,
		"paymentBankAccountId":  chk,
		"originalPrincipal":     12000.00,
		"annualInterestRateBps": 600,
		"termMonths":            12,
		"startDate":             "2026-01-01",
		"firstPaymentDate":      "2026-02-01",
	})
	require.Equal(t, http.StatusCreated, status)
	loanObj := loanResp["loan"].(map[string]interface{})
	loanID := uint(loanObj["id"].(float64))
	schedLines := loanObj["scheduleLines"].([]interface{})
	require.Len(t, schedLines, 12)
	lastLine := schedLines[11].(map[string]interface{})
	require.Equal(t, float64(0), lastLine["endingBalance"])

	// Pay line #1 ($12,000 * 0.5% = $60.00 interest; remainder principal)
	firstLine := schedLines[0].(map[string]interface{})
	firstLineID := uint(firstLine["id"].(float64))
	firstPrincipal := firstLine["principalAmount"].(float64)
	status, payResp := doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/loans/lines/%d/pay", firstLineID), map[string]interface{}{
		"paymentBankAccountId": chk,
		"paidDate":             "2026-02-01",
	})
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "PAID", payResp["line"].(map[string]interface{})["status"])
	require.Equal(t, int64(6000), getGLNetCents(t, "5710", "ACCRUAL"))
	require.InDelta(t, -firstPrincipal*100, float64(getGLNetCents(t, "2510", "ACCRUAL")), 1.0)

	// Cannot delete loan once a payment is PAID (409 Conflict)
	status, _ = doSubledgerJSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/loans/%d", loanID), nil)
	require.Equal(t, http.StatusConflict, status)

	// Closed-period guard blocks Phase 3 postings inside locked dates
	require.NoError(t, db.DB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-05-01"}).Error)
	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, "/api/fixed-assets/post-depreciation?throughDate=2026-04-30", nil)
	require.Equal(t, http.StatusForbidden, status)

	// Trial balance balanced across BOTH bases + Backup includes Phase 3 counts
	for _, basis := range []string{"ACCRUAL", "CASH"} {
		st, tb := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/trial-balance?basis="+basis, nil)
		require.Equal(t, http.StatusOK, st)
		require.Equal(t, true, tb["report"].(map[string]interface{})["isBalanced"])
	}
	status, bkpResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/system/backup/export", nil)
	require.Equal(t, http.StatusOK, status)
	counts := bkpResp["counts"].(map[string]interface{})
	require.Equal(t, float64(1), counts["fixedAssets"])
	require.Equal(t, float64(1), counts["loans"])
	require.Equal(t, float64(12), counts["loanScheduleLines"])
}

func TestLoanPayoff_AndDepreciationReversal(t *testing.T) {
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
	api.Post("/fixed-assets", CreateFixedAsset)
	api.Patch("/fixed-assets/:id", UpdateFixedAsset)
	api.Delete("/fixed-assets/:id", DeleteFixedAsset)
	api.Post("/fixed-assets/post-depreciation", PostMonthlyAssetDepreciation)
	api.Post("/fixed-assets/depreciation/:entryId/reverse", ReverseAssetDepreciationHandler)
	api.Post("/loans", CreateLoan)
	api.Patch("/loans/:id", UpdateLoan)
	api.Post("/loans/:id/payoff", PayoffLoanHandler)
	api.Post("/loans/lines/:lineId/pay", RecordLoanPayment)
	api.Post("/loans/lines/:lineId/reverse", ReverseLoanPaymentHandler)
	api.Get("/reports/trial-balance", GetTrialBalance)

	chk := byCode["1010"].ID
	equipAcc := byCode["1300"].ID
	accumAcc := byCode["1350"].ID
	deprExp := byCode["5720"].ID
	loanLiab := byCode["2510"].ID
	intExp := byCode["5710"].ID

	// 1. Loan creation & early payoff with prepayment interest/penalty
	st, loanRes := doSubledgerJSONReq(t, app, http.MethodPost, "/api/loans", map[string]interface{}{
		"name":                  "Early Payoff Equipment Loan",
		"lenderName":            "Metro Bank",
		"chartAccountId":        loanLiab,
		"interestAccountId":     intExp,
		"paymentBankAccountId":  chk,
		"originalPrincipal":     6000.00,
		"annualInterestRateBps": 600,
		"termMonths":            12,
		"startDate":             "2026-01-01",
		"firstPaymentDate":      "2026-02-01",
	})
	require.Equal(t, http.StatusCreated, st)
	loanObj := loanRes["loan"].(map[string]interface{})
	loanID := uint(loanObj["id"].(float64))

	// Post Loan Balance Sheet liability opening JE so payoff zeroes liability cleanly
	require.NoError(t, db.DB.Create(&models.JournalEntry{
		EntryNumber: "JE-OPEN-LOAN-TEST",
		EntryDate:   time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
		Memo:        "Initial loan proceeds",
		SourceType:  "MANUAL",
		BasisScope:  "BOTH",
		Status:      "POSTED",
		Lines: []models.JournalLine{
			{LineOrder: 0, ChartAccountID: chk, Debit: models.NewMoney(6000)},
			{LineOrder: 1, ChartAccountID: loanLiab, Credit: models.NewMoney(6000)},
		},
	}).Error)

	st, payoffRes := doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/loans/%d/payoff", loanID), map[string]interface{}{
		"payoffDate":           "2026-02-15",
		"prepayInterest":       25.00,
		"prepayPenalty":        50.00,
		"paymentBankAccountId": chk,
		"notes":                "Settled early",
	})
	require.Equal(t, http.StatusOK, st)
	require.Equal(t, "PAID_OFF", payoffRes["loan"].(map[string]interface{})["status"])
	require.Equal(t, float64(0), payoffRes["loan"].(map[string]interface{})["remainingPrincipal"])
	require.Equal(t, int64(0), getGLNetCents(t, "2510", "ACCRUAL"))

	var skippedCount int64
	db.DB.Model(&models.LoanScheduleLine{}).Where("loan_id = ? AND status = 'SKIPPED'", loanID).Count(&skippedCount)
	require.Equal(t, int64(12), skippedCount)

	// 2. Fixed Asset depreciation posting & open-period reversal
	st, faRes := doSubledgerJSONReq(t, app, http.MethodPost, "/api/fixed-assets", map[string]interface{}{
		"name":                 "Server Rack",
		"purchaseDate":         "2026-01-05",
		"placedInServiceDate":  "2026-01-05",
		"costBasis":            1200.00,
		"bookMethod":           "STRAIGHT_LINE",
		"bookUsefulLifeMonths": 12,
		"taxMethod":            "STRAIGHT_LINE",
		"assetAccountId":       equipAcc,
		"accumDeprAccountId":   accumAcc,
		"deprExpenseAccountId": deprExp,
	})
	require.Equal(t, http.StatusCreated, st)
	assetID := uint(faRes["asset"].(map[string]interface{})["id"].(float64))

	st, depRes := doSubledgerJSONReq(t, app, http.MethodPost, "/api/fixed-assets/post-depreciation?throughDate=2026-01-31", nil)
	require.Equal(t, http.StatusOK, st)
	require.Equal(t, float64(1), depRes["entriesPosted"])
	require.Equal(t, int64(10000), getGLNetCents(t, "5720", "ACCRUAL"))

	var depEntry models.FixedAssetDepreciationEntry
	require.NoError(t, db.DB.Where("fixed_asset_id = ? AND status = 'POSTED'", assetID).First(&depEntry).Error)

	// Editing financial fields while depreciation posted -> 409 Conflict
	st, _ = doSubledgerJSONReq(t, app, http.MethodPatch, fmt.Sprintf("/api/fixed-assets/%d", assetID), map[string]interface{}{
		"costBasis": 2400.00,
	})
	require.Equal(t, http.StatusConflict, st)

	// Reverse depreciation entry -> voids JE-DEP & clears accum depr
	st, revRes := doSubledgerJSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/fixed-assets/depreciation/%d/reverse", depEntry.ID), nil)
	require.Equal(t, http.StatusOK, st)
	require.Equal(t, "REVERSED", revRes["entry"].(map[string]interface{})["status"])
	require.Equal(t, int64(0), getGLNetCents(t, "5720", "ACCRUAL"))

	var assetAfter models.FixedAsset
	require.NoError(t, db.DB.First(&assetAfter, assetID).Error)
	require.Equal(t, int64(0), assetAfter.AccumulatedBookDepr.Cents)

	// Now deleting the undepreciated asset succeeds!
	st, _ = doSubledgerJSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/fixed-assets/%d", assetID), nil)
	require.Equal(t, http.StatusOK, st)

	// Trial Balance balanced on BOTH bases
	for _, basis := range []string{"ACCRUAL", "CASH"} {
		st, tb := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/trial-balance?basis="+basis, nil)
		require.Equal(t, http.StatusOK, st)
		require.Equal(t, true, tb["report"].(map[string]interface{})["isBalanced"])
	}
}
