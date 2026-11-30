package controllers

import (
	"net/http"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/stretchr/testify/require"
)

func TestPrepaidDeferredAutoReversalAndRebuildPersistence(t *testing.T) {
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

	status, s1Resp := doSubledgerJSONReq(t, app, http.MethodPost, "/api/accruals", map[string]interface{}{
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
	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, "/api/accruals", map[string]interface{}{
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
	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, "/api/journal-entries", map[string]interface{}{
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
	status, post1 := doSubledgerJSONReq(t, app, http.MethodPost, "/api/accruals/post-due?throughDate=2026-03-31", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, float64(6), post1["postedPeriods"])
	require.Equal(t, float64(0), post1["reversedEntries"])

	require.Equal(t, int64(90000), getGLNetCents(t, "1400", "ACCRUAL"))  // $1200 - $300
	require.Equal(t, int64(30000), getGLNetCents(t, "5080", "ACCRUAL"))  // $300 recognized
	require.Equal(t, int64(30000), getGLNetCents(t, "4010", "ACCRUAL"))  // $300 revenue recognized
	require.Equal(t, int64(200000), getGLNetCents(t, "2050", "ACCRUAL")) // Legal accrual open

	// Post on 2026-04-01 -> triggers Auto-Reversal of 2050 Accrued Expenses!
	status, post2 := doSubledgerJSONReq(t, app, http.MethodPost, "/api/accruals/post-due?throughDate=2026-04-01", nil)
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
	status, tbResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/trial-balance?basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, true, tbResp["report"].(map[string]interface{})["isBalanced"])
}
