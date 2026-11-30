package controllers

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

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
