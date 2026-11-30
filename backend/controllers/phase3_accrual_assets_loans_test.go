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

func TestPhase3_PrepaidDeferredAutoReversalAndRebuildPersistence(t *testing.T) {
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
	api.Post("/journal-entries", CreateManualJournalEntry)
	api.Get("/accruals", GetAccrualSchedules)
	api.Post("/accruals", CreateAccrualSchedule)
	api.Post("/accruals/post-due", PostDueAccruals)
	api.Post("/accruals/:id/cancel", CancelAccrualSchedule)
	api.Get("/reports/trial-balance", GetTrialBalance)

	chk := byCode["1010"].ID
	prepaid := byCode["1400"].ID
	insExp := byCode["5080"].ID
	defRev := byCode["2200"].ID
	salesRev := byCode["4010"].ID
	profExp := byCode["5110"].ID
	accruedLiab := byCode["2050"].ID

	// 1. Purchase 12-month Prepaid Insurance ($1,200) directly into 1400 Prepaid Expenses
	preExp := models.Expense{
		Timestamp:        time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
		Vendor:           "Hartford Insurance",
		Description:      "Annual 12-month Cyber Liability Policy",
		Amount:           models.NewMoney(1200.00),
		PaymentStatus:    "PAID",
		PaymentAccountID: &chk,
		ChartAccountID:   &prepaid,
		ReviewStatus:     "APPROVED",
		LineItems: []models.ExpenseLineItem{
			{Description: "Annual Policy", Quantity: 1, UnitPrice: models.NewMoney(1200), Amount: models.NewMoney(1200), TotalLineAmount: models.NewMoney(1200), ChartAccountID: &prepaid},
		},
	}
	require.NoError(t, db.DB.Create(&preExp).Error)
	require.NoError(t, utils.SyncExpenseJournalEntry(db.DB, preExp.ID))

	// Check AI hints populate automatically on Expense lookup
	var loadedExp models.Expense
	require.NoError(t, db.DB.First(&loadedExp, preExp.ID).Error)
	require.Contains(t, loadedExp.AccrualHint, "Prepaid Schedule (1400)")

	status, s1Resp := doPhase2JSONReq(t, app, http.MethodPost, "/api/accruals", map[string]interface{}{
		"scheduleType":         "PREPAID_EXPENSE",
		"name":                 "2026 Cyber Insurance",
		"sourceType":           "EXPENSE",
		"sourceId":             preExp.ID,
		"totalAmount":          1200.00,
		"startDate":            "2026-01-01",
		"endDate":              "2026-12-31",
		"method":               "STRAIGHT_LINE_MONTHLY",
		"balanceAccountId":     prepaid,
		"recognitionAccountId": insExp,
	})
	require.Equal(t, http.StatusCreated, status)
	schedObj := s1Resp["schedule"].(map[string]interface{})
	require.Len(t, schedObj["periodLines"].([]interface{}), 12)

	// 2. Create a Deferred Revenue Schedule ($600 over 6 months, already in 2200)
	status, _ = doPhase2JSONReq(t, app, http.MethodPost, "/api/accruals", map[string]interface{}{
		"scheduleType":         "DEFERRED_REVENUE",
		"name":                 "H1 Support Contract",
		"totalAmount":          600.00,
		"startDate":            "2026-01-01",
		"endDate":              "2026-06-30",
		"method":               "STRAIGHT_LINE_MONTHLY",
		"balanceAccountId":     defRev,
		"recognitionAccountId": salesRev,
	})
	require.Equal(t, http.StatusCreated, status)

	// 3. Create Month-End Auto-Reversing Accrual on 2026-03-31 reversing 2026-04-01
	status, _ = doPhase2JSONReq(t, app, http.MethodPost, "/api/journal-entries", map[string]interface{}{
		"entryDate":       "2026-03-31",
		"memo":            "March Unbilled Legal Accrual",
		"basisScope":      "ACCRUAL_ONLY",
		"isAdjusting":     true,
		"autoReverseDate": "2026-04-01",
		"lines": []map[string]interface{}{
			{"chartAccountId": profExp, "debit": 2000.00, "description": "March legal estimate"},
			{"chartAccountId": accruedLiab, "credit": 2000.00, "description": "Accrued legal payable"},
		},
	})
	require.Equal(t, http.StatusCreated, status)

	// Post due accruals through 2026-03-31 (3 prepaid + 3 deferred = 6 periods; auto-reverse not due yet)
	status, post1 := doPhase2JSONReq(t, app, http.MethodPost, "/api/accruals/post-due?throughDate=2026-03-31", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(6), post1["postedPeriods"])
	require.Equal(t, float64(0), post1["reversedEntries"])

	require.Equal(t, int64(90000), getGLNetCents(t, "1400", "ACCRUAL"))   // $1200 - $300
	require.Equal(t, int64(30000), getGLNetCents(t, "5080", "ACCRUAL"))   // $300 recognized
	require.Equal(t, int64(30000), getGLNetCents(t, "4010", "ACCRUAL"))   // $300 revenue recognized
	require.Equal(t, int64(200000), getGLNetCents(t, "2050", "ACCRUAL"))  // Legal accrual open

	// Post on 2026-04-01 -> triggers Auto-Reversal of 2050 Accrued Expenses!
	status, post2 := doPhase2JSONReq(t, app, http.MethodPost, "/api/accruals/post-due?throughDate=2026-04-01", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(1), post2["reversedEntries"])
	require.Equal(t, int64(0), getGLNetCents(t, "2050", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "5110", "ACCRUAL"))

	// Full GL Rebuild preserves posted ACCRUAL_SCHEDULE and AUTO_REVERSE entries
	require.NoError(t, utils.SyncAllJournalEntries(db.DB))
	require.Equal(t, int64(90000), getGLNetCents(t, "1400", "ACCRUAL"))
	require.Equal(t, int64(30000), getGLNetCents(t, "5080", "ACCRUAL"))
	require.Equal(t, int64(0), getGLNetCents(t, "2050", "ACCRUAL"))
	_ = chk

	// Verify Trial Balance remains balanced
	status, tbResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/trial-balance?basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, true, tbResp["report"].(map[string]interface{})["isBalanced"])
}

func TestPhase3_FixedAssetDepreciationDisposalLoansAndAIHints(t *testing.T) {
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
	status, faResp := doPhase2JSONReq(t, app, http.MethodPost, "/api/fixed-assets", map[string]interface{}{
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
	status, depResp := doPhase2JSONReq(t, app, http.MethodPost, "/api/fixed-assets/post-depreciation?throughDate=2026-03-31", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(3), depResp["entriesPosted"])
	require.Equal(t, float64(300), depResp["totalBookDepr"])
	require.Equal(t, float64(6000), depResp["totalTaxDepr"])
	require.Equal(t, int64(30000), getGLNetCents(t, "5720", "ACCRUAL"))
	// 1350 is ASSET contra-account with CR credit balance -> getGLNetCents returns DR - CR = -30000
	require.Equal(t, int64(-30000), getGLNetCents(t, "1350", "ACCRUAL"))

	// Dispose asset on 2026-04-15 for $5,900 -> NBV $5,700 -> +$200 Gain (4290)
	status, dispResp := doPhase2JSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/fixed-assets/%d/dispose", assetID), map[string]interface{}{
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
	status, loanResp := doPhase2JSONReq(t, app, http.MethodPost, "/api/loans", map[string]interface{}{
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
	status, payResp := doPhase2JSONReq(t, app, http.MethodPost, fmt.Sprintf("/api/loans/lines/%d/pay", firstLineID), map[string]interface{}{
		"paymentBankAccountId": chk,
		"paidDate":             "2026-02-01",
	})
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "PAID", payResp["line"].(map[string]interface{})["status"])
	require.Equal(t, int64(6000), getGLNetCents(t, "5710", "ACCRUAL"))
	require.InDelta(t, -firstPrincipal*100, float64(getGLNetCents(t, "2510", "ACCRUAL")), 1.0)

	// Cannot delete loan once a payment is PAID (409 Conflict)
	status, _ = doPhase2JSONReq(t, app, http.MethodDelete, fmt.Sprintf("/api/loans/%d", loanID), nil)
	require.Equal(t, http.StatusConflict, status)

	// Closed-period guard blocks Phase 3 postings inside locked dates
	require.NoError(t, db.DB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-05-01"}).Error)
	status, _ = doPhase2JSONReq(t, app, http.MethodPost, "/api/fixed-assets/post-depreciation?throughDate=2026-04-30", nil)
	require.Equal(t, http.StatusForbidden, status)

	// Trial balance balanced across BOTH bases + Backup includes Phase 3 counts
	for _, basis := range []string{"ACCRUAL", "CASH"} {
		st, tb := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/trial-balance?basis="+basis, nil)
		require.Equal(t, http.StatusOK, st)
		require.Equal(t, true, tb["report"].(map[string]interface{})["isBalanced"])
	}
	status, bkpResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/system/backup/export", nil)
	require.Equal(t, http.StatusOK, status)
	counts := bkpResp["counts"].(map[string]interface{})
	require.Equal(t, float64(1), counts["fixedAssets"])
	require.Equal(t, float64(1), counts["loans"])
	require.Equal(t, float64(12), counts["loanScheduleLines"])
}
