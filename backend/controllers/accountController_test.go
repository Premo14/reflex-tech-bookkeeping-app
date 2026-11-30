package controllers

import (
	"bytes"
	"fmt"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"
	"testing"
	"time"
)

func TestValidateAccountCode(t *testing.T) {
	tests := []struct {
		name        string
		code        string
		accountType string
		wantErr     bool
		errMsgPart  string
	}{
		// Valid ASSET codes
		{"Valid ASSET 1010", "1010", "ASSET", false, ""},
		{"Valid ASSET 1100", "1100", "ASSET", false, ""},
		{"Valid ASSET 1250", "1250", "ASSET", false, ""},
		{"Valid ASSET 1399", "1399", "ASSET", false, ""},
		{"Valid ASSET 1410", "1410", "ASSET", false, ""},
		{"Valid ASSET 1590", "1590", "ASSET", false, ""},

		// Valid LIABILITY codes
		{"Valid LIABILITY 2010", "2010", "LIABILITY", false, ""},
		{"Valid LIABILITY 2030", "2030", "LIABILITY", false, ""},
		{"Valid LIABILITY 2100", "2100", "LIABILITY", false, ""},
		{"Valid LIABILITY 2250", "2250", "LIABILITY", false, ""},
		{"Valid LIABILITY 2300", "2300", "LIABILITY", false, ""},
		{"Valid LIABILITY 2510", "2510", "LIABILITY", false, ""},

		// Valid EQUITY codes
		{"Valid EQUITY 3010", "3010", "EQUITY", false, ""},
		{"Valid EQUITY 3110", "3110", "EQUITY", false, ""},

		// Valid REVENUE codes
		{"Valid REVENUE 4010", "4010", "REVENUE", false, ""},
		{"Valid REVENUE 4110", "4110", "REVENUE", false, ""},
		{"Valid REVENUE 4210", "4210", "REVENUE", false, ""},

		// Valid EXPENSE codes
		{"Valid EXPENSE 5010", "5010", "EXPENSE", false, ""},
		{"Valid EXPENSE 5110", "5110", "EXPENSE", false, ""},
		{"Valid EXPENSE 5210", "5210", "EXPENSE", false, ""},
		{"Valid EXPENSE 5310", "5310", "EXPENSE", false, ""},
		{"Valid EXPENSE 5410", "5410", "EXPENSE", false, ""},
		{"Valid EXPENSE 5510", "5510", "EXPENSE", false, ""},
		{"Valid EXPENSE 5610", "5610", "EXPENSE", false, ""},
		{"Valid EXPENSE 5710", "5710", "EXPENSE", false, ""},
		{"Valid EXPENSE 5810", "5810", "EXPENSE", false, ""},
		{"Valid EXPENSE 5910", "5910", "EXPENSE", false, ""},

		// Non-numeric
		{"Non-numeric code", "10A0", "ASSET", true, "numbers only"},
		{"Alphabetical code", "abcd", "ASSET", true, "numbers only"},

		// Length checks
		{"Too short", "101", "ASSET", true, "exactly 4 digits"},
		{"Too long", "10100", "ASSET", true, "exactly 4 digits"},
		{"Empty string", "", "ASSET", true, "numbers only"},

		// Wrong type prefix (1st digit)
		{"Wrong 1st digit for ASSET", "2010", "ASSET", true, "must start with 1"},
		{"Wrong 1st digit for LIABILITY", "1010", "LIABILITY", true, "must start with 2"},
		{"Wrong 1st digit for EQUITY", "4010", "EQUITY", true, "must start with 3"},
		{"Wrong 1st digit for REVENUE", "5010", "REVENUE", true, "must start with 4"},
		{"Wrong 1st digit for EXPENSE", "1010", "EXPENSE", true, "must start with 5"},

		// Invalid 2nd digit / sub-category prefix
		{"Invalid ASSET prefix 16", "1600", "ASSET", true, "invalid sub-category prefix (16)"},
		{"Invalid ASSET prefix 19", "1999", "ASSET", true, "invalid sub-category prefix (19)"},
		{"Invalid LIABILITY prefix 24", "2400", "LIABILITY", true, "invalid sub-category prefix (24)"},
		{"Invalid EQUITY prefix 32", "3200", "EQUITY", true, "invalid sub-category prefix (32)"},
		{"Invalid REVENUE prefix 43", "4300", "REVENUE", true, "invalid sub-category prefix (43)"},

		// Unknown account type
		{"Unknown type", "1010", "UNKNOWN", true, "invalid account type"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateAccountCode(tt.code, tt.accountType)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateAccountCode(%q, %q) error = %v, wantErr = %v", tt.code, tt.accountType, err, tt.wantErr)
			}
			if tt.wantErr && tt.errMsgPart != "" {
				if !strings.Contains(err.Error(), tt.errMsgPart) {
					t.Errorf("ValidateAccountCode(%q, %q) error message = %q, expected to contain %q", tt.code, tt.accountType, err.Error(), tt.errMsgPart)
				}
			}
		})
	}
}

func setupAccountHardeningApp() *fiber.App {
	app := fiber.New()
	api := app.Group("/api")
	api.Get("/accounts", GetChartAccounts)
	api.Post("/accounts", CreateChartAccount)
	api.Patch("/accounts/:id", UpdateChartAccount)
	api.Delete("/accounts/:id", DeleteChartAccount)
	api.Get("/reports/balance-sheet", GetBalanceSheet)
	api.Get("/reports/trial-balance", GetTrialBalance)
	return app
}

func TestAccountHardening_EditSeeded2300PayrollLiabilities(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	byCode := seedPhase1Accounts(t, testDB)

	payroll := byCode["2300"]
	require.NotZero(t, payroll.ID)
	require.Equal(t, "PAYROLL_LIABILITY", payroll.SubType)

	app := setupAccountHardeningApp()
	code, resp := doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/accounts/%d", payroll.ID), map[string]interface{}{
		"name":        "Payroll Liabilities",
		"description": "Updated payroll withholding account",
	})
	require.Equal(t, http.StatusOK, code, "resp=%v", resp)

	var updated models.ChartAccount
	require.NoError(t, testDB.First(&updated, payroll.ID).Error)
	require.Equal(t, "Updated payroll withholding account", updated.Description)
	require.Equal(t, "2300", updated.Code)
}

func TestAccountHardening_ContraNormalBalanceRecomputeAndDefaultLock(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	byCode := seedPhase1Accounts(t, testDB)
	app := setupAccountHardeningApp()

	// Default account 1010 cannot change its code
	code, errResp := doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/accounts/%d", byCode["1010"].ID), map[string]interface{}{
		"code": "1015",
	})
	require.Equal(t, http.StatusBadRequest, code, "resp=%v", errResp)

	// Default account 1010 cannot change contra flag
	code, errResp = doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/accounts/%d", byCode["1010"].ID), map[string]interface{}{
		"isContra": true,
	})
	require.Equal(t, http.StatusBadRequest, code, "resp=%v", errResp)

	// Create custom contra-asset account (NormalBalance should be CREDIT)
	code, createResp := doJSONMap(t, app, http.MethodPost, "/api/accounts", map[string]interface{}{
		"code":     "1355",
		"name":     "Accumulated Amortization",
		"type":     "ASSET",
		"isContra": true,
	})
	require.Equal(t, http.StatusCreated, code, "resp=%v", createResp)
	createdMap := createResp["account"].(map[string]interface{})
	createdID := uint(createdMap["id"].(float64))
	require.Equal(t, true, createdMap["isContra"])
	require.Equal(t, "CREDIT", createdMap["normalBalance"])

	// Unused custom account changing Type + Code + IsContra recomputes NormalBalance & SubType
	code, patchResp := doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/accounts/%d", createdID), map[string]interface{}{
		"type":     "LIABILITY",
		"code":     "2310",
		"isContra": false,
	})
	require.Equal(t, http.StatusOK, code, "resp=%v", patchResp)
	patchedMap := patchResp["account"].(map[string]interface{})
	require.Equal(t, false, patchedMap["isContra"])
	require.Equal(t, "CREDIT", patchedMap["normalBalance"])
	require.Equal(t, "PAYROLL_LIABILITY", patchedMap["subType"])
}

func TestAccountHardening_BasisFilterAndContraParentRollup(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	byCode := seedPhase1Accounts(t, testDB)
	app := setupAccountHardeningApp()

	checking := byCode["1010"]
	equip := byCode["1300"]
	accumDepr := byCode["1350"]
	svcRev := byCode["4110"]

	// Nest 1350 Accumulated Depreciation under 1300 Equipment
	require.NoError(t, testDB.Model(&models.ChartAccount{}).Where("id = ?", accumDepr.ID).Update("parent_id", equip.ID).Error)

	// Post Equipment purchase ($1,000, BOTH), Accum Depr ($200, BOTH), Accrual-only Revenue ($500), Cash-only Revenue ($150)
	d := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	entries := []models.JournalEntry{
		{
			EntryNumber: "JE-EQ-1", EntryDate: d, SourceType: "MANUAL", Status: "POSTED", BasisScope: "BOTH",
			Lines: []models.JournalLine{
				{LineOrder: 0, ChartAccountID: equip.ID, Debit: models.NewMoney(1000)},
				{LineOrder: 1, ChartAccountID: checking.ID, Credit: models.NewMoney(1000)},
			},
		},
		{
			EntryNumber: "JE-DEP-1", EntryDate: d, SourceType: "MANUAL", Status: "POSTED", BasisScope: "BOTH",
			Lines: []models.JournalLine{
				{LineOrder: 0, ChartAccountID: byCode["5720"].ID, Debit: models.NewMoney(200)},
				{LineOrder: 1, ChartAccountID: accumDepr.ID, Credit: models.NewMoney(200)},
			},
		},
		{
			EntryNumber: "JE-REV-ACC", EntryDate: d, SourceType: "INVOICE", Status: "POSTED", BasisScope: "ACCRUAL_ONLY",
			Lines: []models.JournalLine{
				{LineOrder: 0, ChartAccountID: byCode["1100"].ID, Debit: models.NewMoney(500)},
				{LineOrder: 1, ChartAccountID: svcRev.ID, Credit: models.NewMoney(500)},
			},
		},
		{
			EntryNumber: "JE-REV-CASH", EntryDate: d, SourceType: "INVOICE_PAYMENT", Status: "POSTED", BasisScope: "CASH_ONLY",
			Lines: []models.JournalLine{
				{LineOrder: 0, ChartAccountID: checking.ID, Debit: models.NewMoney(150)},
				{LineOrder: 1, ChartAccountID: svcRev.ID, Credit: models.NewMoney(150)},
			},
		},
	}
	for i := range entries {
		require.NoError(t, testDB.Create(&entries[i]).Error)
	}

	// ACCRUAL basis: 4110 = $500 (not $650); 1300 RollupBalance = $1,000 - $200 = $800
	code, respAccrual := doJSONMap(t, app, http.MethodGet, "/api/accounts?basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, code)
	accs := respAccrual["accounts"].([]interface{})
	byCodeResp := make(map[string]map[string]interface{})
	for _, raw := range accs {
		m := raw.(map[string]interface{})
		byCodeResp[m["code"].(string)] = m
	}
	require.Equal(t, 500.0, byCodeResp["4110"]["balance"])
	require.Equal(t, 1000.0, byCodeResp["1300"]["balance"])
	require.Equal(t, 200.0, byCodeResp["1350"]["balance"])
	require.Equal(t, 800.0, byCodeResp["1300"]["rollupBalance"])

	// CASH basis: 4110 = $150
	code, respCash := doJSONMap(t, app, http.MethodGet, "/api/accounts?basis=CASH", nil)
	require.Equal(t, http.StatusOK, code)
	for _, raw := range respCash["accounts"].([]interface{}) {
		m := raw.(map[string]interface{})
		if m["code"] == "4110" {
			require.Equal(t, 150.0, m["balance"])
		}
	}
}

func TestAccountHardening_OpeningBalanceJournalAndValidation(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	byCode := seedPhase1Accounts(t, testDB)
	app := setupAccountHardeningApp()

	// Lock period through 2026-01-31
	require.NoError(t, testDB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-01-31"}).Error)

	// Closed period opening balance rejected (403)
	code, _ := doJSONMap(t, app, http.MethodPost, "/api/accounts", map[string]interface{}{
		"code":               "1015",
		"name":               "Payroll Checking",
		"type":               "ASSET",
		"openingBalance":     2500.00,
		"openingBalanceDate": "2026-01-15",
	})
	require.Equal(t, http.StatusForbidden, code)

	// Nominal (EXPENSE) opening balance rejected (400)
	code, _ = doJSONMap(t, app, http.MethodPost, "/api/accounts", map[string]interface{}{
		"code":               "5012",
		"name":               "Storage Rent",
		"type":               "EXPENSE",
		"openingBalance":     100.00,
		"openingBalanceDate": "2026-02-01",
	})
	require.Equal(t, http.StatusBadRequest, code)

	// Control account (1100) opening balance rejected (400)
	code, _ = doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/accounts/%d", byCode["1100"].ID), map[string]interface{}{
		"openingBalance":     300.00,
		"openingBalanceDate": "2026-02-01",
	})
	require.Equal(t, http.StatusBadRequest, code)

	// Valid ASSET opening balance creates balanced JE vs 3090
	code, createResp := doJSONMap(t, app, http.MethodPost, "/api/accounts", map[string]interface{}{
		"code":               "1015",
		"name":               "Payroll Checking",
		"type":               "ASSET",
		"openingBalance":     2500.00,
		"openingBalanceDate": "2026-02-01",
	})
	require.Equal(t, http.StatusCreated, code, "resp=%v", createResp)
	accMap := createResp["account"].(map[string]interface{})
	accID := uint(accMap["id"].(float64))
	require.Equal(t, 2500.0, accMap["openingBalance"])

	var jeCount int64
	testDB.Model(&models.JournalEntry{}).Where("source_type = 'OPENING_BALANCE' AND source_id = ? AND status = 'POSTED'", accID).Count(&jeCount)
	require.Equal(t, int64(1), jeCount)

	// Updating opening balance voids prior JE and creates new balanced JE
	code, patchResp := doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/accounts/%d", accID), map[string]interface{}{
		"openingBalance":     3200.00,
		"openingBalanceDate": "2026-02-01",
	})
	require.Equal(t, http.StatusOK, code, "resp=%v", patchResp)

	var voidedCount, postedCount int64
	testDB.Model(&models.JournalEntry{}).Where("source_type = 'OPENING_BALANCE' AND source_id = ? AND status = 'VOIDED'", accID).Count(&voidedCount)
	testDB.Model(&models.JournalEntry{}).Where("source_type = 'OPENING_BALANCE' AND source_id = ? AND status = 'POSTED'", accID).Count(&postedCount)
	require.Equal(t, int64(1), voidedCount)
	require.Equal(t, int64(1), postedCount)

	// Balance Sheet & Trial Balance remain strictly balanced
	code, bsResp := doJSONMap(t, app, http.MethodGet, "/api/reports/balance-sheet?asOfDate=2026-12-31&basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, code)
	bsReport := bsResp["report"].(map[string]interface{})
	require.Equal(t, true, bsReport["isBalanced"])

	code, tbResp := doJSONMap(t, app, http.MethodGet, "/api/reports/trial-balance?startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, code)
	tbReport := tbResp["report"].(map[string]interface{})
	require.Equal(t, true, tbReport["isBalanced"])
}

func TestAccountHardening_DeleteBlockedBySubledgerReferences(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	byCode := seedPhase1Accounts(t, testDB)
	app := setupAccountHardeningApp()

	// Create custom fixed asset account and link a FixedAsset
	assetAcc := models.ChartAccount{Code: "1310", Name: "Vehicles", Type: "ASSET", Active: true}
	require.NoError(t, testDB.Create(&assetAcc).Error)
	fa := models.FixedAsset{
		AssetCode:            "FA-001",
		Name:                 "Delivery Van",
		PurchaseDate:         time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC),
		PlacedInServiceDate:  time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC),
		CostBasis:            models.NewMoney(20000),
		BookUsefulLifeMonths: 60,
		BookMethod:           "STRAIGHT_LINE",
		AssetAccountID:       assetAcc.ID,
		AccumDeprAccountID:   byCode["1350"].ID,
		DeprExpenseAccountID: byCode["5720"].ID,
		Status:               "ACTIVE",
	}
	require.NoError(t, testDB.Create(&fa).Error)

	// Deactivation & Delete must both be blocked (409)
	code, _ := doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/accounts/%d", assetAcc.ID), map[string]interface{}{"active": false})
	require.Equal(t, http.StatusConflict, code)
	code, _ = doJSONMap(t, app, http.MethodDelete, fmt.Sprintf("/api/accounts/%d", assetAcc.ID), nil)
	require.Equal(t, http.StatusConflict, code)

	// Custom loan liability account linked to LoanAccount
	loanAcc := models.ChartAccount{Code: "2520", Name: "Equipment Note", Type: "LIABILITY", Active: true}
	require.NoError(t, testDB.Create(&loanAcc).Error)
	loan := models.LoanAccount{
		LoanNumber:         "LN-001",
		Name:               "Van Loan",
		LenderName:         "First Bank",
		ChartAccountID:     loanAcc.ID,
		InterestAccountID:  byCode["5710"].ID,
		OriginalPrincipal:  models.NewMoney(15000),
		RemainingPrincipal: models.NewMoney(15000),
		StartDate:          time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC),
		FirstPaymentDate:   time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC),
		TermMonths:         36,
		Status:             "ACTIVE",
	}
	require.NoError(t, testDB.Create(&loan).Error)

	code, _ = doJSONMap(t, app, http.MethodDelete, fmt.Sprintf("/api/accounts/%d", loanAcc.ID), nil)
	require.Equal(t, http.StatusConflict, code)

	// Custom accrual account linked to AccrualSchedule
	accrAcc := models.ChartAccount{Code: "1410", Name: "Prepaid Insurance", Type: "ASSET", Active: true}
	require.NoError(t, testDB.Create(&accrAcc).Error)
	sched := models.AccrualSchedule{
		ScheduleNumber:       "ACC-001",
		Name:                 "Annual Policy",
		ScheduleType:         "PREPAID_EXPENSE",
		TotalAmount:          models.NewMoney(1200),
		StartDate:            time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		EndDate:              time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		BalanceAccountID:     accrAcc.ID,
		RecognitionAccountID: byCode["5080"].ID,
		Status:               "ACTIVE",
	}
	require.NoError(t, testDB.Create(&sched).Error)

	code, _ = doJSONMap(t, app, http.MethodDelete, fmt.Sprintf("/api/accounts/%d", accrAcc.ID), nil)
	require.Equal(t, http.StatusConflict, code)
}

func TestGetChartAccounts(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	db.DB.Create(&models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET"})
	db.DB.Create(&models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE"})

	app := newTestApp()
	app.Get("/accounts", GetChartAccounts)
	app.Get("/accounts/type", GetChartAccounts)

	// No filter — should return all
	req := httptest.NewRequest(http.MethodGet, "/accounts", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	// Type filter
	req2 := httptest.NewRequest(http.MethodGet, "/accounts?type=EXPENSE", nil)
	resp2, err := app.Test(req2)
	require.NoError(t, err)
	require.Equal(t, 200, resp2.StatusCode)
}

func TestCreateChartAccount_Valid(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"5999","name":"Misc Expense","type":"EXPENSE"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
}

func TestCreateChartAccount_DuplicateCode(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	db.DB.Create(&models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET"})

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"1010","name":"Other Checking","type":"ASSET"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestCreateChartAccount_DuplicateName(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	db.DB.Create(&models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET"})

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"1020","name":"Checking","type":"ASSET"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestCreateChartAccount_InvalidType(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"1010","name":"Checking","type":"INVALID"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestCreateChartAccount_WrongPrefix(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	// EXPENSE must start with 5
	payload := `{"code":"1010","name":"Checking","type":"EXPENSE"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestCreateChartAccount_SubCategoryPrefix(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	// ASSET with prefix 19 is invalid
	payload := `{"code":"1900","name":"Bad Asset","type":"ASSET"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)

	// EXPENSE with prefix 58 (Merchant & Processing Fees) is valid
	payload2 := `{"code":"5800","name":"Good Merchant Fees","type":"EXPENSE"}`
	req2 := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload2)))
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := app.Test(req2)
	require.NoError(t, err)
	require.Equal(t, 201, resp2.StatusCode)
}

func TestCreateChartAccount_EmptyCode(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"","name":"No Code","type":"ASSET"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestCreateChartAccount_EmptyName(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"5999","name":"","type":"EXPENSE"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestCreateChartAccount_ValidParent(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	parent := models.ChartAccount{Code: "5000", Name: "Operating", Type: "EXPENSE", Active: true}
	db.DB.Create(&parent)

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"5010","name":"Rent","type":"EXPENSE","parentId":1}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 201, resp.StatusCode)
}

func TestCreateChartAccount_InactiveParent(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	parent := models.ChartAccount{Code: "5000", Name: "Operating", Type: "EXPENSE", Active: false}
	db.DB.Create(&parent)

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	// Controller blocks inactive parents — see CreateChartAccount line 98-100
	payload := `{"code":"5010","name":"Rent","type":"EXPENSE","parentId":1}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestCreateChartAccount_TypeMismatchParent(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	parent := models.ChartAccount{Code: "1000", Name: "Assets", Type: "ASSET"}
	db.DB.Create(&parent)

	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"5010","name":"Rent","type":"EXPENSE","parentId":1}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUpdateChartAccount_DeactivationWithUnlinkedTx(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	db.DB.Create(&account)

	tx := models.BankTransaction{
		ChartAccountID:   &account.ID,
		AllocationStatus: "UNLINKED",
		ReviewStatus:     "PENDING",
	}
	db.DB.Create(&tx)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"active":false}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_DeactivationWithActiveChildren(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	parent := models.ChartAccount{Code: "1000", Name: "Assets", Type: "ASSET", Active: true}
	db.DB.Create(&parent)

	child := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true, ParentID: &parent.ID}
	db.DB.Create(&child)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"active":false}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_TypeChangeWithTransactions(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	db.DB.Create(&account)

	tx := models.BankTransaction{ChartAccountID: &account.ID}
	db.DB.Create(&tx)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"type":"LIABILITY"}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_TypeChangeWithExpenses(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE", Active: true}
	db.DB.Create(&account)

	exp := models.Expense{ChartAccountID: &account.ID}
	db.DB.Create(&exp)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"type":"ASSET"}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_SelfParent(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET"}
	db.DB.Create(&account)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"parentId":1}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUpdateChartAccount_CircularParent(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	a := models.ChartAccount{Code: "1000", Name: "Assets", Type: "ASSET"}
	b := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", ParentID: &a.ID}
	db.DB.Create(&a)
	db.DB.Create(&b)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	// Set A's parent to B creates circular reference
	payload := `{"parentId":2}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUpdateChartAccount_InactiveParent(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	parent := models.ChartAccount{Code: "1000", Name: "Assets", Type: "ASSET", Active: false}
	db.DB.Create(&parent)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"parentId":1}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUpdateChartAccount_TypeChangeWithInvoices(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "4010", Name: "Sales", Type: "REVENUE", Active: true}
	db.DB.Create(&account)

	invoice := models.Invoice{InvoiceNumber: "INV-001", ClientName: "Client", CategoryAccountID: &account.ID}
	db.DB.Create(&invoice)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"type":"ASSET"}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_TypeChangeWithRules(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE", Active: true}
	db.DB.Create(&account)

	rule := models.BankRule{Name: "Auto Rent", CategoryAccountID: &account.ID}
	db.DB.Create(&rule)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"type":"ASSET"}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_OK(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE"}
	db.DB.Create(&account)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"name":"Office Rent"}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestUpdateChartAccount_DeactivateCleanAccount(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "5999", Name: "Misc", Type: "EXPENSE", Active: true}
	db.DB.Create(&account)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"active":false}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var updated models.ChartAccount
	db.DB.First(&updated, 1)
	require.False(t, updated.Active)
}

func TestDeleteChartAccount_DefaultBlocked(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", IsDefault: true}
	db.DB.Create(&account)

	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestDeleteChartAccount_WithLinkedTx(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET"}
	db.DB.Create(&account)

	tx := models.BankTransaction{ChartAccountID: &account.ID}
	db.DB.Create(&tx)

	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestDeleteChartAccount_WithSubAccounts(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	parent := models.ChartAccount{Code: "1000", Name: "Assets", Type: "ASSET"}
	child := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", ParentID: &parent.ID}
	db.DB.Create(&parent)
	db.DB.Create(&child)

	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestDeleteChartAccount_WithInvoices(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "4010", Name: "Sales", Type: "REVENUE"}
	db.DB.Create(&account)

	invoice := models.Invoice{InvoiceNumber: "INV-001", ClientName: "Client", CategoryAccountID: &account.ID, Status: "SENT"}
	db.DB.Create(&invoice)

	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestDeleteChartAccount_WithRules(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE"}
	db.DB.Create(&account)

	rule := models.BankRule{Name: "Auto Rent", CategoryAccountID: &account.ID}
	db.DB.Create(&rule)

	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestDeleteChartAccount_OK(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "5999", Name: "Misc", Type: "EXPENSE"}
	db.DB.Create(&account)

	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var count int64
	db.DB.Model(&models.ChartAccount{}).Count(&count)
	require.Equal(t, int64(0), count)
}

func TestIsNumericOnly(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"1234", true},
		{"0000", true},
		{"12a4", false},
		{"abcd", false},
		{"", false},
		{"1234 ", false},
		{" 1234", false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := isNumericOnly(tt.input)
			if got != tt.want {
				t.Errorf("isNumericOnly(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestGetPrefixForType(t *testing.T) {
	tests := []struct {
		accountType string
		want        string
	}{
		{"ASSET", "1"},
		{"LIABILITY", "2"},
		{"EQUITY", "3"},
		{"REVENUE", "4"},
		{"EXPENSE", "5"},
		{"UNKNOWN", ""},
	}
	for _, tt := range tests {
		t.Run(tt.accountType, func(t *testing.T) {
			got := getPrefixForType(tt.accountType)
			if got != tt.want {
				t.Errorf("getPrefixForType(%q) = %q, want %q", tt.accountType, got, tt.want)
			}
		})
	}
}

func TestIsNumericOnly_CyrillicDigits(t *testing.T) {
	// Cyrillic digits (U+0410 etc.) should NOT pass — only ASCII 0-9
	got := isNumericOnly("1234абвг")
	require.False(t, got)
}

func TestIsNumericOnly_NegativeSign(t *testing.T) {
	got := isNumericOnly("-1234")
	require.False(t, got)
}

func TestIsNumericOnly_Space(t *testing.T) {
	got := isNumericOnly("12 34")
	require.False(t, got)
}

func TestIsNumericOnly_Zeros(t *testing.T) {
	got := isNumericOnly("0000")
	require.True(t, got)
}

func TestGetChartAccounts_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Get("/accounts", GetChartAccounts)

	req := httptest.NewRequest(http.MethodGet, "/accounts", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestCreateChartAccount_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Post("/account", CreateChartAccount)

	payload := `{"code":"5999","name":"Test","type":"EXPENSE"}`
	req := httptest.NewRequest(http.MethodPost, "/account", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestUpdateChartAccount_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"name":"Updated"}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestDeleteChartAccount_NilDB(t *testing.T) {
	teardownTestDB()
	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestDeleteChartAccount_WithLinkedExpenses(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE"}
	db.DB.Create(&account)

	exp := models.Expense{ChartAccountID: &account.ID, Vendor: "Landlord", Description: "Monthly rent"}
	db.DB.Create(&exp)

	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestDeleteChartAccount_WithStatements(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET"}
	db.DB.Create(&account)

	stmt := models.BankStatement{ChartAccountID: &account.ID, FileExt: ".ofx", DocumentURI: "/processed/test.ofx"}
	db.DB.Create(&stmt)

	app := newTestApp()
	app.Delete("/account/:id", DeleteChartAccount)

	req := httptest.NewRequest(http.MethodDelete, "/account/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_TypeChangeWithStatements(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	db.DB.Create(&account)

	stmt := models.BankStatement{ChartAccountID: &account.ID}
	db.DB.Create(&stmt)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"type":"LIABILITY"}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_DeactivateWithUnpaidInvoices(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "4010", Name: "Sales", Type: "REVENUE", Active: true}
	db.DB.Create(&account)

	invoice := models.Invoice{InvoiceNumber: "INV-001", ClientName: "Client", CategoryAccountID: &account.ID, Status: "SENT"}
	db.DB.Create(&invoice)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"active":false}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_DeactivateWithActiveRules(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	account := models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE", Active: true}
	db.DB.Create(&account)

	rule := models.BankRule{Name: "Auto Rent", CategoryAccountID: &account.ID, Active: true}
	db.DB.Create(&rule)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	payload := `{"active":false}`
	req := httptest.NewRequest(http.MethodPut, "/account/1", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 409, resp.StatusCode)
}

func TestUpdateChartAccount_SetParentToNil(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	parent := models.ChartAccount{Code: "1000", Name: "Assets", Type: "ASSET"}
	child := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", ParentID: &parent.ID}
	db.DB.Create(&parent)
	db.DB.Create(&child)

	app := newTestApp()
	app.Put("/account/:id", UpdateChartAccount)

	// Set parentId to null/0 to make top-level
	payload := `{"parentId":null}`
	req := httptest.NewRequest(http.MethodPut, "/account/2", bytes.NewReader([]byte(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var updated models.ChartAccount
	db.DB.First(&updated, 2)
	require.Nil(t, updated.ParentID)
}

func TestValidateAccountCode_InvalidSubcategory(t *testing.T) {
	err := ValidateAccountCode("1900", "ASSET")
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid sub-category prefix")
}

func TestValidateAccountCode_UnknownType(t *testing.T) {
	err := ValidateAccountCode("1000", "UNKNOWN")
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid account type")
}
