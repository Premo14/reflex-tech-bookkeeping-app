package controllers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/stretchr/testify/require"
)

func TestGetClosePreflight_MissingDate(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Get("/close-preflight", GetClosePreflight)

	req := httptest.NewRequest(http.MethodGet, "/close-preflight", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestGetClosePreflight_InvalidDate(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Get("/close-preflight", GetClosePreflight)

	req := httptest.NewRequest(http.MethodGet, "/close-preflight?date=not-a-date", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestGetClosePreflight_OK(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Get("/close-preflight", GetClosePreflight)

	req := httptest.NewRequest(http.MethodGet, "/close-preflight?date=2026-12-31", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestBrowseDirectories_NonExistent(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Get("/browse", BrowseDirectories)

	req := httptest.NewRequest(http.MethodGet, "/browse?path=/nonexistent/path", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestGetSettings(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	// Pre-insert a setting (including a legacy ./document-data path that should normalize to default)
	db.DB.Create(&models.AppSetting{Key: "CompanyName", Value: "TestCo"})
	db.DB.Create(&models.AppSetting{Key: "DocumentDropboxPath", Value: "./document-data"})

	app := newTestApp()
	app.Get("/settings", GetSettings)

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var settings map[string]string
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&settings))
	require.Equal(t, "TestCo", settings["CompanyName"])
	require.Equal(t, constants.DefaultDropboxHostPath(), settings["DefaultDocumentDropboxPath"])
	require.NotEqual(t, "./document-data", settings["DocumentDropboxPath"])
}

func TestUpdateSettings_ValidKey(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Put("/settings", UpdateSettings)

	payload := `{"key":"CompanyName","value":"NewCo"}`
	req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestUpdateSettings_InvalidKey(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Put("/settings", UpdateSettings)

	// Not in the allowed keys whitelist
	payload := `{"key":"SecretAPIKey","value":"sneaky"}`
	req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)

	var body map[string]string
	json.NewDecoder(resp.Body).Decode(&body)
	require.Contains(t, body["error"], "not allowed for updates")
}

func TestUpdateSettings_EmptyKey(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Put("/settings", UpdateSettings)

	payload := `{"key":"","value":"test"}`
	req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUpdateSettings_BooksClosedDateHappyPath(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Put("/settings", UpdateSettings)

	// Set books closed date — preflight should pass with no transactions/expenses
	payload := `{"key":"BooksClosedDate","value":"2026-12-31"}`
	req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	// Verify setting was saved
	var setting models.AppSetting
	require.NoError(t, db.DB.Where("key = ?", "BooksClosedDate").First(&setting).Error)
	require.Equal(t, "2026-12-31", setting.Value)
}

func TestUpdateSettings_BooksClosedDate_FailsPreflight(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	// Create a transaction with PENDING review to block closing
	db.DB.Create(&models.BankTransaction{
		Description:      "Uncategorized",
		Amount:           models.NewMoney(50.00),
		ReviewStatus:     "PENDING",
		AllocationStatus: "UNLINKED",
	})

	app := newTestApp()
	app.Put("/settings", UpdateSettings)

	payload := `{"key":"BooksClosedDate","value":"2026-12-31"}`
	req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestGetAuditLogs(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	// Pre-insert audit logs
	db.DB.Create(&models.PeriodAuditLog{Action: "LOCKED", PreviousDate: "", NewDate: "2025-01-01", Reason: "Manual Update"})
	db.DB.Create(&models.PeriodAuditLog{Action: "MODIFIED", PreviousDate: "2025-01-01", NewDate: "2025-06-01", Reason: "Manual Update"})

	app := newTestApp()
	app.Get("/audit-logs", GetAuditLogs)

	req := httptest.NewRequest(http.MethodGet, "/audit-logs", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var logs []models.PeriodAuditLog
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&logs))
	require.Equal(t, 2, len(logs))
}

func TestGetClosePreflight_HappyPath(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Get("/close-preflight", GetClosePreflight)

	req := httptest.NewRequest(http.MethodGet, "/close-preflight?date=2026-12-31", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var pf ClosePreflight
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&pf))
	require.Equal(t, "2026-12-31", pf.Date)
	require.True(t, pf.CanClose)
	require.Equal(t, int64(0), pf.UnlinkedTxCount)
	require.Equal(t, int64(0), pf.UnlinkedExpCount)
}

func TestGetSettings_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Get("/settings", GetSettings)

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestUpdateSettings_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Put("/settings", UpdateSettings)

	payload := `{"key":"CompanyName","value":"Test"}`
	req := httptest.NewRequest(http.MethodPut, "/settings", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestGetClosePreflight_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Get("/close-preflight", GetClosePreflight)

	req := httptest.NewRequest(http.MethodGet, "/close-preflight?date=2026-12-31", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestGetAuditLogs_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Get("/audit-logs", GetAuditLogs)

	req := httptest.NewRequest(http.MethodGet, "/audit-logs", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestBrowseDirectories_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Get("/browse", BrowseDirectories)

	req := httptest.NewRequest(http.MethodGet, "/browse", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestSettings_EntityTypeLLCAndBusinessProfileKeys(t *testing.T) {
	testDB := setupTestDB(t)
	t.Cleanup(teardownTestDB)
	db.InitSchemaAndSeed(testDB)

	app := newTestApp()
	app.Get("/api/settings", GetSettings)
	app.Post("/api/settings", UpdateSettings)

	for _, kv := range []map[string]string{
		{"key": "EntityType", "value": "LLC"},
		{"key": "CompanyEIN", "value": "12-3456789"},
		{"key": "CompanyDBA", "value": "Reflex Studio"},
		{"key": "CompanyWebsite", "value": "https://reflex.example"},
	} {
		code, resp := doJSONMap(t, app, http.MethodPost, "/api/settings", kv)
		require.Equal(t, 200, code, "failed setting %v: %v", kv, resp)
	}

	code, allSettings := doJSONMap(t, app, http.MethodGet, "/api/settings", nil)
	require.Equal(t, 200, code)
	require.Equal(t, "LLC", allSettings["EntityType"])
	require.Equal(t, "12-3456789", allSettings["CompanyEIN"])
	require.Equal(t, "Reflex Studio", allSettings["CompanyDBA"])
	require.Equal(t, "https://reflex.example", allSettings["CompanyWebsite"])

	var capAcc models.ChartAccount
	require.NoError(t, testDB.Where("code = ?", "3010").First(&capAcc).Error)
	require.Equal(t, "Member's Capital / Contributions", capAcc.Name)
}

func TestClosePreflight_DetectsDueAccrualsAndDepreciation(t *testing.T) {
	testDB := setupTestDB(t)
	t.Cleanup(teardownTestDB)
	byCode := seedPhase1Accounts(t, testDB)

	checking := byCode["1010"]
	prepaid := byCode["1400"]
	equip := byCode["1300"]
	accumDepr := byCode["1350"]
	deprExp := byCode["5720"]
	softExp := byCode["5210"]

	app := newTestApp()
	app.Get("/close-preflight", GetClosePreflight)

	// 1. Active accrual schedule with 1 due PENDING period line on 2026-04-30
	sched := models.AccrualSchedule{
		ScheduleNumber:       "SCH-001",
		ScheduleType:         "PREPAID_EXPENSE",
		Name:                 "Annual Insurance",
		SourceType:           "MANUAL",
		TotalAmount:          models.NewMoneyFromCents(120000),
		RemainingAmount:      models.NewMoneyFromCents(120000),
		StartDate:            time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
		EndDate:              time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC),
		BalanceAccountID:     prepaid.ID,
		RecognitionAccountID: softExp.ID,
		Status:               "ACTIVE",
	}
	require.NoError(t, testDB.Create(&sched).Error)
	require.NoError(t, testDB.Create(&models.AccrualPeriodLine{
		ScheduleID:    sched.ID,
		PeriodIndex:   1,
		PeriodEndDate: time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC),
		Amount:        models.NewMoneyFromCents(10000),
		Status:        "PENDING",
	}).Error)

	// 2. JournalEntry with due AutoReverseDate on 2026-04-15 (unreversed)
	revDate := time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)
	entryDate := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	require.NoError(t, testDB.Create(&models.JournalEntry{
		EntryNumber:     "JE-ADJ-PREF-1",
		EntryDate:       entryDate,
		SourceType:      "MANUAL",
		Status:          "POSTED",
		Memo:            "March accrual awaiting reversal",
		AutoReverseDate: &revDate,
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: softExp.ID, Debit: models.NewMoneyFromCents(5000)},
			{LineOrder: 2, ChartAccountID: checking.ID, Credit: models.NewMoneyFromCents(5000)},
		},
	}).Error)

	// 3. Active FixedAsset placed in service 2026-04-01 without April depreciation posted
	require.NoError(t, testDB.Create(&models.FixedAsset{
		AssetCode:            "FA-001",
		Name:                 "Mac Studio",
		AssetClass:           "EQUIPMENT",
		PurchaseDate:         time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
		PlacedInServiceDate:  time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
		CostBasis:            models.NewMoneyFromCents(240000),
		SalvageValue:         models.NewMoneyFromCents(0),
		AssetAccountID:       equip.ID,
		AccumDeprAccountID:   accumDepr.ID,
		DeprExpenseAccountID: deprExp.ID,
		Status:               "ACTIVE",
	}).Error)

	req := httptest.NewRequest(http.MethodGet, "/close-preflight?date=2026-04-30", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var pf ClosePreflight
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&pf))
	require.Equal(t, int64(1), pf.DueAccrualPeriodsCount)
	require.Equal(t, int64(1), pf.DueAutoReversalsCount)
	require.Equal(t, int64(1), pf.UnpostedDepreciationAssetsCount)
	require.True(t, pf.CanClose)
}
