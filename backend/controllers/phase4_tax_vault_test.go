package controllers

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/stretchr/testify/require"
)

func TestPhase4_MultiEntityTaxSummaryM1ScheduleLAnd1099KFilter(t *testing.T) {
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
	api.Get("/settings", GetSettings)
	api.Post("/settings", UpdateSettings)
	api.Get("/reports/tax-summary", GetEntityTaxSummary)
	api.Get("/reports/vendor-spend", GetVendorSpendReport)
	api.Get("/reports/tax-pack", ExportTaxPackZip)

	chk := byCode["1010"].ID
	ccAcc := byCode["2020"].ID
	revAcc := byCode["4010"].ID
	mealsAcc := byCode["5090"].ID
	contractAcc := byCode["5120"].ID
	equipAcc := byCode["1300"].ID
	accumAcc := byCode["1350"].ID
	deprAcc := byCode["5720"].ID

	// 1. Switch EntityType to S_CORP and verify 3010/3110 Equity labels update automatically
	status, _ := doPhase2JSONReq(t, app, http.MethodPost, "/api/settings", map[string]interface{}{
		"key":   "EntityType",
		"value": "S_CORP",
	})
	require.Equal(t, http.StatusOK, status)
	var eq3010, eq3110 models.ChartAccount
	require.NoError(t, db.DB.Where("code = '3010'").First(&eq3010).Error)
	require.NoError(t, db.DB.Where("code = '3110'").First(&eq3110).Error)
	require.Equal(t, "Common Stock & APIC", eq3010.Name)
	require.Equal(t, "Shareholder Distributions", eq3110.Name)

	// Reject unknown EntityType
	status, _ = doPhase2JSONReq(t, app, http.MethodPost, "/api/settings", map[string]interface{}{
		"key":   "EntityType",
		"value": "INVALID_CORP",
	})
	require.Equal(t, http.StatusBadRequest, status)

	// 2. Seed Accrual Open Invoice ($5,000), 50% Nondeductible Meals ($400), and Fixed Asset ($6,000, Book $300 vs Tax §179 $6,000)
	inv := models.Invoice{
		InvoiceNumber:     "INV-M1-1",
		ClientName:        "Enterprise Client",
		IssueDate:         time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC),
		DueDate:           time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC),
		Subtotal:          models.NewMoney(5000.00),
		TotalAmount:       models.NewMoney(5000.00),
		BalanceDue:        models.NewMoney(5000.00),
		Status:            "SENT",
		CategoryAccountID: &revAcc,
	}
	require.NoError(t, db.DB.Create(&inv).Error)
	require.NoError(t, utils.SyncInvoiceJournalEntries(db.DB, inv.ID))

	mealsExp := models.Expense{
		Timestamp:        time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC),
		Vendor:           "Bistro 50",
		Description:      "Client Strategy Dinner",
		Amount:           models.NewMoney(400.00),
		PaymentStatus:    "PAID",
		PaymentAccountID: &chk,
		ChartAccountID:   &mealsAcc,
		ReviewStatus:     "APPROVED",
		LineItems: []models.ExpenseLineItem{
			{Description: "Dinner", Quantity: 1, UnitPrice: models.NewMoney(400), Amount: models.NewMoney(400), TotalLineAmount: models.NewMoney(400), ChartAccountID: &mealsAcc},
		},
	}
	require.NoError(t, db.DB.Create(&mealsExp).Error)
	require.NoError(t, utils.SyncExpenseJournalEntry(db.DB, mealsExp.ID))

	fa := models.FixedAsset{
		AssetCode:            "FA-M1-1",
		Name:                 "Server Rack",
		PurchaseDate:         time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC),
		PlacedInServiceDate:  time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC),
		CostBasis:            models.NewMoney(6000.00),
		BookMethod:           "STRAIGHT_LINE",
		BookUsefulLifeMonths: 60,
		TaxMethod:            "SECTION_179",
		Section179Amount:     models.NewMoney(6000.00),
		AssetAccountID:       equipAcc,
		AccumDeprAccountID:   accumAcc,
		DeprExpenseAccountID: deprAcc,
		Status:               "ACTIVE",
	}
	require.NoError(t, db.DB.Create(&fa).Error)
	_, _, _, err := utils.PostMonthlyDepreciation(db.DB, time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)

	// Verify S_CORP Cash-Method Tax Summary & Schedule M-1 Book-to-Tax Reconciliation
	status, taxResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/tax-summary?year=2026&entityType=S_CORP&taxMethod=CASH", nil)
	require.Equal(t, http.StatusOK, status)
	rep := taxResp["report"].(map[string]interface{})
	require.Equal(t, "Form 1120-S", rep["formCode"])
	m1 := rep["scheduleM1"].(map[string]interface{})
	require.Equal(t, float64(4300), m1["bookNetIncomeGaap"])        // 5000 - 400 - 300
	require.Equal(t, float64(200), m1["nondeductibleMeals"])        // 50% of 400
	require.Equal(t, float64(-5700), m1["depreciationTiming"])      // 300 book - 6000 §179
	require.Equal(t, float64(-5000), m1["cashVsAccrualDelta"])      // -$5,000 unpaid A/R invoice
	require.Equal(t, float64(-6200), m1["estimatedTaxableIncome"])  // 4300 + 200 - 5700 - 5000
	require.Equal(t, float64(0), m1["reconciliationVariance"])
	schedL := rep["scheduleL"].(map[string]interface{})
	require.Equal(t, true, schedL["isBalanced"])

	// 3. Test 1099-K Separation & Corporate Exemption Filtering
	require.NoError(t, db.DB.Create(&models.Vendor{Name: "Jane Freelancer", EntityClassification: "INDIVIDUAL", W9Status: "ON_FILE", TINLast4: "9876", Is1099Eligible: true, Active: true}).Error)
	require.NoError(t, db.DB.Create(&models.Vendor{Name: "TechAgency SCorp", EntityClassification: "S_CORP", W9Status: "EXEMPT", Active: true}).Error)
	require.NoError(t, db.DB.Create(&models.Vendor{Name: "Mike Designer", EntityClassification: "INDIVIDUAL", W9Status: "MISSING", Is1099Eligible: true, Active: true}).Error)

	// Jane: $1,000 ACH + $900 Card -> Reportable 1099-NEC ($1,000)
	janeACH := models.Expense{Timestamp: time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC), Vendor: "Jane Freelancer", Description: "Dev sprint", Amount: models.NewMoney(1000), PaymentStatus: "PAID", Tender: "transfer", PaymentAccountID: &chk, ChartAccountID: &contractAcc, ReviewStatus: "APPROVED"}
	janeCard := models.Expense{Timestamp: time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC), Vendor: "Jane Freelancer", Description: "Audit card", Amount: models.NewMoney(900), PaymentStatus: "PAID", Tender: "card", PaymentAccountID: &ccAcc, ChartAccountID: &contractAcc, ReviewStatus: "APPROVED"}
	// TechAgency: $2,000 Check -> S-Corp Exempt (not reportable 1099-NEC!)
	corpCheck := models.Expense{Timestamp: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC), Vendor: "TechAgency SCorp", Description: "Retainer", Amount: models.NewMoney(2000), PaymentStatus: "PAID", Tender: "check", PaymentAccountID: &chk, ChartAccountID: &contractAcc, ReviewStatus: "APPROVED"}
	// Mike: $400 Cash + $800 PayPal -> $400 < $600 non-card threshold -> Exempt from 1099-NEC (covered by 1099-K)
	mikeCash := models.Expense{Timestamp: time.Date(2026, 4, 4, 12, 0, 0, 0, time.UTC), Vendor: "Mike Designer", Description: "Logo draft", Amount: models.NewMoney(400), PaymentStatus: "PAID", Tender: "cash", ChartAccountID: &contractAcc, ReviewStatus: "APPROVED"}
	mikePP := models.Expense{Timestamp: time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC), Vendor: "Mike Designer", Description: "Mockups PayPal", Amount: models.NewMoney(800), PaymentStatus: "PAID", Tender: "paypal", PaymentAccountID: &chk, ChartAccountID: &contractAcc, ReviewStatus: "APPROVED"}
	for _, ex := range []models.Expense{janeACH, janeCard, corpCheck, mikeCash, mikePP} {
		require.NoError(t, db.DB.Create(&ex).Error)
	}

	status, vsResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/vendor-spend?startDate=2026-01-01&endDate=2026-12-31", nil)
	require.Equal(t, http.StatusOK, status)
	vsReport := vsResp["report"].(map[string]interface{})
	require.Equal(t, float64(1), vsReport["contractorsOver600Nec"]) // Only Jane!
	require.Equal(t, float64(1000), vsReport["total1099NecSpend"])
	require.Equal(t, float64(1700), vsReport["total1099KSpend"]) // 900 card + 800 paypal

	// 4. Download Upgraded 4-Folder CPA Audit Vault ZIP and verify workpapers
	req := httptest.NewRequest(http.MethodGet, "/api/reports/tax-pack?year=2026", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	zipBytes, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	require.NoError(t, err)
	entries := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		rc, openErr := f.Open()
		require.NoError(t, openErr)
		b, _ := io.ReadAll(rc)
		rc.Close()
		entries[f.Name] = string(b)
	}

	require.Contains(t, entries, "01_Executive_Financials/Adjusted_Trial_Balance_2026.csv")
	require.Contains(t, entries, "01_Executive_Financials/Profit_And_Loss_Accrual_2026.csv")
	require.Contains(t, entries, "01_Executive_Financials/Profit_And_Loss_Cash_2026.csv")
	require.Contains(t, entries, "01_Executive_Financials/Balance_Sheet_Accrual_2026.csv")
	require.Contains(t, entries, "02_Tax_Workpapers/Entity_Tax_Summary_Form_1120-S_2026.csv")
	require.Contains(t, entries, "02_Tax_Workpapers/Schedule_M1_Book_To_Tax_2026.csv")
	require.Contains(t, entries, "02_Tax_Workpapers/Form_4562_Fixed_Assets_2026.csv")
	require.Contains(t, entries, "02_Tax_Workpapers/Form_1099_NEC_Contractors_2026.csv")
	require.Contains(t, entries, "04_General_Ledger_And_Receipts/Full_General_Ledger_2026.csv")
	require.Contains(t, entries, "All_Transactions_2026.csv")
	require.Contains(t, entries, "Trial_Balance_2026.csv")
	require.True(t, strings.Contains(entries["02_Tax_Workpapers/Schedule_M1_Book_To_Tax_2026.csv"], "Book vs. Tax Depreciation"))
}

func TestPhase4_VoidExclusionAndScheduleLContraSigns(t *testing.T) {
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
	api.Get("/reports/tax-summary", GetEntityTaxSummary)
	api.Get("/reports/balance-sheet", GetBalanceSheet)

	chk := byCode["1010"].ID
	revAcc := byCode["4010"].ID
	accumDepr := byCode["1350"].ID
	equipAcc := byCode["1300"].ID
	drawsAcc := byCode["3110"].ID

	d := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	// $10,000 Cash & Revenue
	require.NoError(t, database.Create(&models.JournalEntry{
		EntryNumber: "JE-SCHL-1",
		EntryDate:   d,
		SourceType:  "MANUAL",
		Status:      "POSTED",
		BasisScope:  "BOTH",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: chk, Debit: models.NewMoney(10000), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: revAcc, Debit: models.NewMoney(0), Credit: models.NewMoney(10000)},
		},
	}).Error)
	// $2,000 Equipment & -$500 Accum Depr (contra asset), offset by cash
	require.NoError(t, database.Create(&models.JournalEntry{
		EntryNumber: "JE-SCHL-ASSET",
		EntryDate:   d,
		SourceType:  "MANUAL",
		Status:      "POSTED",
		BasisScope:  "BOTH",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: equipAcc, Debit: models.NewMoney(2000), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: chk, Debit: models.NewMoney(0), Credit: models.NewMoney(2000)},
		},
	}).Error)
	require.NoError(t, database.Create(&models.JournalEntry{
		EntryNumber: "JE-SCHL-DEPR",
		EntryDate:   d,
		SourceType:  "MANUAL",
		Status:      "POSTED",
		BasisScope:  "BOTH",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: drawsAcc, Debit: models.NewMoney(500), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: chk, Debit: models.NewMoney(0), Credit: models.NewMoney(500)},
		},
	}).Error)
	require.NoError(t, database.Create(&models.JournalEntry{
		EntryNumber: "JE-SCHL-CONTRA",
		EntryDate:   d,
		SourceType:  "MANUAL",
		Status:      "POSTED",
		BasisScope:  "BOTH",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: chk, Debit: models.NewMoney(300), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: accumDepr, Debit: models.NewMoney(0), Credit: models.NewMoney(300)},
		},
	}).Error)
	// VOIDED entry must be ignored completely by Tax Summary & Schedule L
	require.NoError(t, database.Create(&models.JournalEntry{
		EntryNumber: "JE-SCHL-VOID",
		EntryDate:   d,
		SourceType:  "MANUAL",
		Status:      "VOIDED",
		BasisScope:  "BOTH",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: chk, Debit: models.NewMoney(50000), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: revAcc, Debit: models.NewMoney(0), Credit: models.NewMoney(50000)},
		},
	}).Error)

	status, taxResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/tax-summary?year=2026&entityType=SOLE_PROP&taxMethod=CASH", nil)
	require.Equal(t, http.StatusOK, status)
	taxRep := taxResp["report"].(map[string]interface{})
	require.Equal(t, float64(10000), taxRep["grossReceipts"])
	schedL := taxRep["scheduleL"].(map[string]interface{})

	status, bsResp := doPhase2JSONReq(t, app, http.MethodGet, "/api/reports/balance-sheet?asOfDate=2026-12-31&basis=CASH", nil)
	require.Equal(t, http.StatusOK, status)
	bsRep := bsResp["report"].(map[string]interface{})

	require.Equal(t, bsRep["totalAssets"], schedL["totalAssets"])
	require.Equal(t, bsRep["totalLiabilities"], schedL["totalLiabilities"])
	require.Equal(t, bsRep["totalEquity"], schedL["totalEquity"])
	require.Equal(t, true, schedL["isBalanced"])
}
