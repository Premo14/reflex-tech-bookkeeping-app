package controllers

import (
	"fmt"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"reflex-tech-bookkeeping-app-api/models"
	"testing"
	"time"
)

func TestRulesControllerFullLifecycle(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := fiber.New()
	setupInvoiceRulesRoutes(app)

	expCat := models.ChartAccount{Code: "5010", Name: "Software & SaaS", Type: "EXPENSE", Active: true}
	inactiveCat := models.ChartAccount{Code: "5099", Name: "Retired Cat", Type: "EXPENSE", Active: false}
	bankAcc := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	testDB.Create(&expCat)
	testDB.Create(&inactiveCat)
	testDB.Create(&bankAcc)

	// Create unmatched transactions + recurring categorized payee (including long unicode description)
	txDate := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	testDB.Create(&models.BankTransaction{Date: txDate, Description: "VERCEL PRO PLAN", Amount: models.NewMoney(-20.00), FITID: "R-1", ChartAccountID: &bankAcc.ID, ReviewStatus: "PENDING", AllocationStatus: "UNLINKED"})
	testDB.Create(&models.BankTransaction{Date: txDate, Description: "VERCEL HOBBY", Amount: models.NewMoney(-10.00), FITID: "R-2", ChartAccountID: &bankAcc.ID, ReviewStatus: "PENDING", AllocationStatus: "UNLINKED"})

	longPayee := "SUPER LONG CLOUD INFRASTRUCTURE VENDOR NAME EXCEEDING 24 CHARS"
	testDB.Create(&models.BankTransaction{Date: txDate, Description: longPayee, Amount: models.NewMoney(-99.00), FITID: "S-1", ChartAccountID: &bankAcc.ID, CategoryAccountID: &expCat.ID, ReviewStatus: "APPROVED"})
	testDB.Create(&models.BankTransaction{Date: txDate, Description: longPayee, Amount: models.NewMoney(-99.00), FITID: "S-2", ChartAccountID: &bankAcc.ID, CategoryAccountID: &expCat.ID, ReviewStatus: "APPROVED"})

	// CreateRule validation errors
	if code, _ := doJSONMap(t, app, "POST", "/api/rules", "{bad"); code != 400 {
		t.Fatalf("expected 400 bad JSON, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/rules", map[string]interface{}{"name": " ", "conditions": []models.RuleCondition{{Field: "description", Operator: "contains", Value: "x"}}}); code != 400 {
		t.Fatalf("expected 400 empty name, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/rules", map[string]interface{}{"name": "EmptyCond"}); code != 400 {
		t.Fatalf("expected 400 no conditions, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/rules", map[string]interface{}{
		"name":       "EmptyRegex",
		"conditions": []models.RuleCondition{{Field: "description", Operator: "regex", Value: "  "}},
	}); code != 400 {
		t.Fatalf("expected 400 empty regex, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/rules", map[string]interface{}{
		"name":       "BadRegex",
		"conditions": []models.RuleCondition{{Field: "description", Operator: "regex", Value: "[unclosed"}},
	}); code != 400 {
		t.Fatalf("expected 400 invalid regex, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/rules", map[string]interface{}{
		"name":              "InactiveCat",
		"conditions":        []models.RuleCondition{{Field: "description", Operator: "contains", Value: "VERCEL"}},
		"categoryAccountId": inactiveCat.ID,
	}); code != 400 {
		t.Fatalf("expected 400 inactive category, got %d", code)
	}

	// CreateRule with OR logic + applyImmediately
	code, cr1 := doJSONMap(t, app, "POST", "/api/rules", map[string]interface{}{
		"name":              "Vercel Hosting",
		"matchLogic":        "OR",
		"conditions":        []models.RuleCondition{{Field: "description", Operator: "contains", Value: "VERCEL"}},
		"categoryAccountId": expCat.ID,
		"renamedVendor":     "Vercel Inc.",
		"autoConfirm":       true,
		"notes":             "Cloud hosting",
		"applyImmediately":  true,
	})
	if code != 201 {
		t.Fatalf("expected 201 CreateRule, got %d %v", code, cr1)
	}
	if cr1["appliedCount"].(float64) < 1 {
		t.Fatalf("expected appliedCount >= 1, got %v", cr1["appliedCount"])
	}
	rule1ID := uint(cr1["rule"].(map[string]interface{})["id"].(float64))

	// Create second rule with explicit priority & active=false
	prio := 5
	actFalse := false
	code, cr2 := doJSONMap(t, app, "POST", "/api/rules", map[string]interface{}{
		"name":       "Secondary Rule",
		"priority":   &prio,
		"active":     &actFalse,
		"conditions": []models.RuleCondition{{Field: "description", Operator: "regex", Value: "^ACME.*"}},
	})
	if code != 201 {
		t.Fatalf("expected 201 second rule, got %d", code)
	}
	rule2ID := uint(cr2["rule"].(map[string]interface{})["id"].(float64))

	// GetRules & GetRule (200, 400, 404)
	req := httptest.NewRequest("GET", "/api/rules", nil)
	resp, _ := app.Test(req)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 GET /rules, got %d", resp.StatusCode)
	}
	resp.Body.Close()
	if code, _ = doJSONMap(t, app, "GET", "/api/rules/abc", nil); code != 400 {
		t.Fatalf("expected 400 non-numeric GetRule, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "GET", "/api/rules/999999", nil); code != 404 {
		t.Fatalf("expected 404 missing GetRule, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "GET", "/api/rules/"+itoa(rule1ID), nil); code != 200 {
		t.Fatalf("expected 200 GetRule, got %d", code)
	}

	// UpdateRule errors & full patch + clearCategory + applyImmediately
	if code, _ = doJSONMap(t, app, "PATCH", "/api/rules/abc", map[string]interface{}{}); code != 400 {
		t.Fatalf("expected 400 bad id, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/rules/999999", map[string]interface{}{}); code != 404 {
		t.Fatalf("expected 404 missing rule, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/rules/"+itoa(rule1ID), "{bad"); code != 400 {
		t.Fatalf("expected 400 bad JSON update, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/rules/"+itoa(rule1ID), map[string]interface{}{"conditions": []models.RuleCondition{}}); code != 400 {
		t.Fatalf("expected 400 empty conditions update, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/rules/"+itoa(rule1ID), map[string]interface{}{"conditions": []models.RuleCondition{{Field: "description", Operator: "regex", Value: "("}}}); code != 400 {
		t.Fatalf("expected 400 invalid regex update, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "PATCH", "/api/rules/"+itoa(rule1ID), map[string]interface{}{"categoryAccountId": inactiveCat.ID}); code != 400 {
		t.Fatalf("expected 400 inactive category update, got %d", code)
	}

	actTrue := true
	newPrio := 2
	code, upd := doJSONMap(t, app, "PATCH", "/api/rules/"+itoa(rule1ID), map[string]interface{}{
		"name":             "Vercel Updated",
		"priority":         &newPrio,
		"active":           &actTrue,
		"matchLogic":       "AND",
		"conditions":       []models.RuleCondition{{Field: "description", Operator: "contains", Value: "VERCEL"}},
		"clearCategory":    true,
		"renamedVendor":    "Vercel Cloud",
		"autoConfirm":      false,
		"autoExclude":      false,
		"exclusionReason":  "",
		"notes":            "Updated note",
		"applyImmediately": true,
	})
	if code != 200 || upd["rule"].(map[string]interface{})["name"] != "Vercel Updated" {
		t.Fatalf("expected 200 UpdateRule, got %d %v", code, upd)
	}
	// Restore category via PATCH
	if code, _ = doJSONMap(t, app, "PATCH", "/api/rules/"+itoa(rule1ID), map[string]interface{}{"categoryAccountId": expCat.ID}); code != 200 {
		t.Fatalf("expected 200 UpdateRule categoryAccountId, got %d", code)
	}

	// ReorderRules
	if code, _ = doJSONMap(t, app, "POST", "/api/rules/reorder", "{bad"); code != 400 {
		t.Fatalf("expected 400 ReorderRules bad body, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/rules/reorder", []uint{rule2ID, rule1ID}); code != 200 {
		t.Fatalf("expected 200 ReorderRules, got %d", code)
	}
	var checkRule models.BankRule
	testDB.First(&checkRule, rule2ID)
	if checkRule.Priority != 1 {
		t.Fatalf("expected rule2 priority=1 after reorder, got %d", checkRule.Priority)
	}

	// ApplyAllRules
	testDB.Create(&models.BankTransaction{Date: txDate, Description: "VERCEL TEAM", Amount: models.NewMoney(-40.00), FITID: "R-3", ChartAccountID: &bankAcc.ID, ReviewStatus: "PENDING", AllocationStatus: "UNLINKED"})
	if code, applyResp := doJSONMap(t, app, "POST", "/api/rules/apply-all", nil); code != 200 || applyResp["appliedCount"].(float64) < 1 {
		t.Fatalf("expected ApplyAllRules >= 1 match, got %d %v", code, applyResp)
	}

	// TestRulePreview (bad JSON, empty conditions, invalid regex, valid match)
	if code, _ = doJSONMap(t, app, "POST", "/api/rules/preview", "{bad"); code != 400 {
		t.Fatalf("expected 400 preview bad JSON, got %d", code)
	}
	if code, emptyPrev := doJSONMap(t, app, "POST", "/api/rules/preview", map[string]interface{}{"conditions": []models.RuleCondition{}}); code != 200 || emptyPrev["matchCount"].(float64) != 0 {
		t.Fatalf("expected 0 matchCount on empty conditions, got %d %v", code, emptyPrev)
	}
	if code, _ = doJSONMap(t, app, "POST", "/api/rules/preview", map[string]interface{}{
		"conditions": []models.RuleCondition{{Field: "description", Operator: "regex", Value: "["}},
	}); code != 400 {
		t.Fatalf("expected 400 preview invalid regex, got %d", code)
	}
	if code, validPrev := doJSONMap(t, app, "POST", "/api/rules/preview", map[string]interface{}{
		"matchLogic": "AND",
		"conditions": []models.RuleCondition{{Field: "description", Operator: "contains", Value: "VERCEL"}},
	}); code != 200 || validPrev["matchCount"].(float64) < 2 {
		t.Fatalf("expected >= 2 matches in TestRulePreview, got %d %v", code, validPrev)
	}

	// GetRuleSuggestions (suggests longPayee truncated to 24 runes, skips VERCEL covered by active rule)
	code, suggResp := doJSONMap(t, app, "GET", "/api/rules/suggestions", nil)
	if code != 200 {
		t.Fatalf("expected 200 suggestions, got %d", code)
	}
	suggs := suggResp["suggestions"].([]interface{})
	if len(suggs) == 0 {
		t.Fatalf("expected at least 1 rule suggestion, got %v", suggResp)
	}
	firstSugg := suggs[0].(map[string]interface{})
	if len([]rune(firstSugg["payeeKeyword"].(string))) != 24 {
		t.Fatalf("expected 24-rune truncated keyword, got %q", firstSugg["payeeKeyword"])
	}

	// DeleteRule checks (400, 404, 200)
	if code, _ = doJSONMap(t, app, "DELETE", "/api/rules/abc", nil); code != 400 {
		t.Fatalf("expected 400 DeleteRule bad id, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "DELETE", "/api/rules/999999", nil); code != 404 {
		t.Fatalf("expected 404 DeleteRule missing, got %d", code)
	}
	if code, _ = doJSONMap(t, app, "DELETE", "/api/rules/"+itoa(rule2ID), nil); code != 200 {
		t.Fatalf("expected 200 DeleteRule, got %d", code)
	}
}

func setupRulesV2App() *fiber.App {
	app := fiber.New()
	api := app.Group("/api")
	api.Get("/rules", GetRules)
	api.Get("/rules/suggestions", GetRuleSuggestions)
	api.Post("/rules", CreateRule)
	api.Get("/rules/:id", GetRule)
	api.Patch("/rules/:id", UpdateRule)
	api.Delete("/rules/:id", DeleteRule)
	api.Post("/rules/reorder", ReorderRules)
	api.Post("/rules/apply-all", ApplyAllRules)
	api.Post("/rules/preview", TestRulePreview)
	api.Patch("/transactions/:id", UpdateTransaction)
	return app
}

func TestRulesV2_Tier1BankFeedMappingAndRetroactiveApply(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	byCode := seedPhase1Accounts(t, testDB)
	app := setupRulesV2App()

	checking := byCode["1010"]
	require.NotZero(t, checking.ID)

	stmt := models.BankStatement{
		DocumentURI:    "/tmp/checking_5090.ofx",
		FileExt:        ".ofx",
		AccountID:      "checking xxxx5090",
		Institution:    "SEACOMM FCU",
		AccountSubType: "CHECKING",
		StartDate:      time.Now().AddDate(0, -1, 0),
		EndDate:        time.Now(),
	}
	require.NoError(t, testDB.Create(&stmt).Error)

	tx := models.BankTransaction{
		BankStatementID: &stmt.ID,
		Date:            time.Now(),
		Description:     "SQ *COFFEE SHOP",
		RawDescription:  "SQ *COFFEE SHOP",
		Amount:          models.NewMoney(-12.50),
		TransactionType: "DEBIT",
		FITID:           "FIT-T1-1",
		ReviewStatus:    "PENDING",
		LedgerStatus:    "STAGED",
	}
	require.NoError(t, testDB.Create(&tx).Error)

	// Preview Tier 1 rule first
	code, prevResp := doJSONMap(t, app, http.MethodPost, "/api/rules/preview", map[string]interface{}{
		"ruleScope":  "BANK_FEED",
		"matchLogic": "AND",
		"conditions": []map[string]interface{}{
			{"field": "ofx_account_id", "operator": "contains", "value": "5090"},
		},
	})
	require.Equal(t, http.StatusOK, code, "preview=%v", prevResp)
	require.Equal(t, float64(1), prevResp["matchCount"])

	// Suggestions should surface the unmapped statement
	code, sugResp := doJSONMap(t, app, http.MethodGet, "/api/rules/suggestions", nil)
	require.Equal(t, http.StatusOK, code, "suggestions=%v", sugResp)
	feedSugs, ok := sugResp["bankFeedSuggestions"].([]interface{})
	require.True(t, ok)
	require.NotEmpty(t, feedSugs)

	// Create Tier 1 rule mapping checking xxxx5090 -> Operating Checking & normalizing name to SeaComm FCU
	code, createResp := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":                  "SeaComm FCU Checking xxxx5090",
		"ruleScope":             "BANK_FEED",
		"matchLogic":            "AND",
		"conditions":            []map[string]interface{}{{"field": "ofx_account_id", "operator": "contains", "value": "5090"}},
		"targetChartAccountId":  checking.ID,
		"normalizedAccountName": "SeaComm FCU",
		"invertCsvSign":         true,
		"applyImmediately":      true,
	})
	require.Equal(t, http.StatusCreated, code, "create=%v", createResp)

	var updatedStmt models.BankStatement
	require.NoError(t, testDB.First(&updatedStmt, stmt.ID).Error)
	require.NotNil(t, updatedStmt.ChartAccountID)
	require.Equal(t, checking.ID, *updatedStmt.ChartAccountID)

	var updatedAcc models.ChartAccount
	require.NoError(t, testDB.First(&updatedAcc, checking.ID).Error)
	require.Equal(t, "SeaComm FCU", updatedAcc.Name)

	var updatedTx models.BankTransaction
	require.NoError(t, testDB.First(&updatedTx, tx.ID).Error)
	require.NotNil(t, updatedTx.ChartAccountID)
	require.Equal(t, checking.ID, *updatedTx.ChartAccountID)
}

func TestRulesV2_Tier2ChainingSplitsTransferPersonalDrawAndValidation(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	byCode := seedPhase1Accounts(t, testDB)
	app := setupRulesV2App()

	checking := byCode["1010"]
	officeExp := byCode["5020"]
	if officeExp.ID == 0 {
		officeExp = models.ChartAccount{Code: "5020", Name: "Office Supplies", Type: "EXPENSE", Active: true}
		require.NoError(t, testDB.Create(&officeExp).Error)
	}
	mealsExp := byCode["5090"]
	if mealsExp.ID == 0 {
		mealsExp = models.ChartAccount{Code: "5090", Name: "Meals", Type: "EXPENSE", Active: true}
		require.NoError(t, testDB.Create(&mealsExp).Error)
	}
	creditCard := byCode["2020"]
	if creditCard.ID == 0 {
		creditCard = models.ChartAccount{Code: "2020", Name: "Business Credit Card", Type: "LIABILITY", Active: true}
		require.NoError(t, testDB.Create(&creditCard).Error)
	}
	ownersDraw := byCode["3110"]
	require.NotZero(t, ownersDraw.ID)
	arControl := byCode["1100"]
	require.NotZero(t, arControl.ID)

	// Control account 1100 should be blocked on rule creation
	code, badResp := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":              "Blocked Control Account",
		"ruleScope":         "TRANSACTION_EXPENSE",
		"matchLogic":        "AND",
		"conditions":        []map[string]interface{}{{"field": "description", "operator": "contains", "value": "TEST"}},
		"categoryAccountId": arControl.ID,
	})
	require.Equal(t, http.StatusBadRequest, code, "resp=%v", badResp)

	// Split percentages not summing to 100 must fail
	code, badSplit := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":       "Bad Split Sum",
		"ruleScope":  "TRANSACTION_EXPENSE",
		"matchLogic": "AND",
		"conditions": []map[string]interface{}{{"field": "description", "operator": "contains", "value": "COSTCO"}},
		"splits": []map[string]interface{}{
			{"chartAccountId": officeExp.ID, "percentage": 70},
		},
	})
	require.Equal(t, http.StatusBadRequest, code, "resp=%v", badSplit)

	// Chaining rule 1: WM* -> Walmart (ContinueMatching = true, no category)
	code, r1Resp := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":             "Walmart Normalize",
		"priority":         1,
		"ruleScope":        "TRANSACTION_EXPENSE",
		"continueMatching": true,
		"matchLogic":       "AND",
		"conditions":       []map[string]interface{}{{"field": "description", "operator": "contains", "value": "WM SUPERCENTER"}},
		"renamedVendor":    "Walmart",
		"applyImmediately": false,
	})
	require.Equal(t, http.StatusCreated, code, "r1=%v", r1Resp)

	// Chaining rule 2: Outflow from Walmart -> Office Supplies + AutoConfirm
	code, r2Resp := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":       "Walmart Outflow Categorize",
		"priority":   2,
		"ruleScope":  "TRANSACTION_EXPENSE",
		"matchLogic": "AND",
		"conditions": []map[string]interface{}{
			{"field": "description", "operator": "equals", "value": "Walmart"},
			{"field": "direction", "operator": "equals", "value": "OUTFLOW"},
		},
		"categoryAccountId": officeExp.ID,
		"autoConfirm":       true,
		"applyImmediately":  false,
	})
	require.Equal(t, http.StatusCreated, code, "r2=%v", r2Resp)

	// Split rule (priority 3) with AutoConfirm: splits Costco 60/40 and checks GL JE balance!
	code, r3Resp := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":       "Costco 60/40 Split",
		"priority":   3,
		"ruleScope":  "TRANSACTION_EXPENSE",
		"matchLogic": "AND",
		"conditions": []map[string]interface{}{{"field": "description", "operator": "contains", "value": "COSTCO"}},
		"splits": []map[string]interface{}{
			{"chartAccountId": officeExp.ID, "percentage": 60},
			{"chartAccountId": mealsExp.ID, "percentage": 40},
		},
		"autoConfirm":      true,
		"applyImmediately": false,
	})
	require.Equal(t, http.StatusCreated, code, "r3=%v", r3Resp)

	// Personal Draw rule (priority 4)
	code, r4Resp := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":             "Personal ATM Draw",
		"priority":         4,
		"ruleScope":        "TRANSACTION_EXPENSE",
		"matchLogic":       "AND",
		"conditions":       []map[string]interface{}{{"field": "description", "operator": "contains", "value": "ATM WITHDRAWAL"}},
		"markPersonalDraw": true,
		"applyImmediately": false,
	})
	require.Equal(t, http.StatusCreated, code, "r4=%v", r4Resp)

	// Create 3 pending transactions (outflow WM, Costco split, ATM draw) and apply all rules
	txWM := models.BankTransaction{
		ChartAccountID:  &checking.ID,
		Date:            time.Now(),
		Description:     "WM SUPERCENTER #4102",
		RawDescription:  "WM SUPERCENTER #4102",
		Amount:          models.NewMoney(-100.00),
		TransactionType: "DEBIT",
		FITID:           "FIT-WM-CHAIN",
		ReviewStatus:    "PENDING",
		LedgerStatus:    "STAGED",
	}
	txCostco := models.BankTransaction{
		ChartAccountID:  &checking.ID,
		Date:            time.Now(),
		Description:     "COSTCO WHOLESALE #99",
		RawDescription:  "COSTCO WHOLESALE #99",
		Amount:          models.NewMoney(-200.00),
		TransactionType: "DEBIT",
		FITID:           "FIT-COSTCO-SPLIT",
		ReviewStatus:    "PENDING",
		LedgerStatus:    "STAGED",
	}
	txDraw := models.BankTransaction{
		ChartAccountID:  &checking.ID,
		Date:            time.Now(),
		Description:     "ATM WITHDRAWAL MAIN ST",
		RawDescription:  "ATM WITHDRAWAL MAIN ST",
		Amount:          models.NewMoney(-60.00),
		TransactionType: "DEBIT",
		FITID:           "FIT-ATM-DRAW",
		ReviewStatus:    "PENDING",
		LedgerStatus:    "STAGED",
	}
	require.NoError(t, testDB.Create(&txWM).Error)
	require.NoError(t, testDB.Create(&txCostco).Error)
	require.NoError(t, testDB.Create(&txDraw).Error)

	code, applyResp := doJSONMap(t, app, http.MethodPost, "/api/rules/apply-all", map[string]interface{}{})
	require.Equal(t, http.StatusOK, code, "apply=%v", applyResp)

	// Verify chaining normalized description, preserved raw_description, set category, and auto-confirmed
	var gotWM models.BankTransaction
	require.NoError(t, testDB.First(&gotWM, txWM.ID).Error)
	require.Equal(t, "Walmart", gotWM.Description)
	require.Equal(t, "WM SUPERCENTER #4102", gotWM.RawDescription)
	require.NotNil(t, gotWM.CategoryAccountID)
	require.Equal(t, officeExp.ID, *gotWM.CategoryAccountID)
	require.Equal(t, "APPROVED", gotWM.ReviewStatus)

	// Verify Costco split created BankTransactionSplit rows summing to -$200 & balanced GL JournalEntry
	var gotCostco models.BankTransaction
	require.NoError(t, testDB.First(&gotCostco, txCostco.ID).Error)
	require.Equal(t, "APPROVED", gotCostco.ReviewStatus)
	var splitRows []models.BankTransactionSplit
	require.NoError(t, testDB.Where("bank_transaction_id = ?", txCostco.ID).Find(&splitRows).Error)
	require.Len(t, splitRows, 2)
	require.Equal(t, int64(-20000), splitRows[0].Amount.Cents+splitRows[1].Amount.Cents)

	// Verify JE for txCostco is posted and balanced
	var jes []models.JournalEntry
	require.NoError(t, testDB.Preload("Lines").Where("source_type = ? AND source_id = ? AND status = ?", "BANK_TRANSACTION", txCostco.ID, "POSTED").Find(&jes).Error)
	require.NotEmpty(t, jes)
	var totalDebits, totalCredits int64
	for _, line := range jes[len(jes)-1].Lines {
		totalDebits += line.Debit.Cents
		totalCredits += line.Credit.Cents
	}
	require.Equal(t, totalDebits, totalCredits)
	require.Equal(t, int64(20000), totalDebits)

	// Verify ATM withdrawal routed to Owner's Draw 3110
	var gotDraw models.BankTransaction
	require.NoError(t, testDB.First(&gotDraw, txDraw.ID).Error)
	require.NotNil(t, gotDraw.CategoryAccountID)
	require.Equal(t, ownersDraw.ID, *gotDraw.CategoryAccountID)

	// Verify PATCH update preserves active=false when not sent as true, and clears category via clearCategory
	r2Map := r2Resp["rule"].(map[string]interface{})
	r2ID := uint(r2Map["id"].(float64))
	code, _ = doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/rules/%d", r2ID), map[string]interface{}{"active": false})
	require.Equal(t, http.StatusOK, code)
	code, updResp := doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/rules/%d", r2ID), map[string]interface{}{
		"name":          "Walmart Outflow Renamed",
		"clearCategory": true,
	})
	require.Equal(t, http.StatusOK, code, "upd=%v", updResp)
	var updatedRule models.BankRule
	require.NoError(t, testDB.First(&updatedRule, r2ID).Error)
	require.False(t, updatedRule.Active)
	require.Nil(t, updatedRule.CategoryAccountID)
}

func TestRulesV2_Tier3ExpenseLineItemNormalizationPersonalTaxExemptAndClosedPeriodGuard(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	byCode := seedPhase1Accounts(t, testDB)
	app := setupRulesV2App()

	officeExp := byCode["5020"]
	if officeExp.ID == 0 {
		officeExp = models.ChartAccount{Code: "5020", Name: "Office Supplies", Type: "EXPENSE", Active: true}
		require.NoError(t, testDB.Create(&officeExp).Error)
	}
	checking := byCode["1010"]

	// Header normalization rule (continues matching!)
	code, _ := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":             "Walmart Receipt Header Norm",
		"priority":         1,
		"ruleScope":        "TRANSACTION_EXPENSE",
		"targetRecordType": "EXPENSE",
		"continueMatching": true,
		"matchLogic":       "AND",
		"conditions":       []map[string]interface{}{{"field": "description", "operator": "contains", "value": "WAL-MART"}},
		"renamedVendor":    "Walmart",
		"applyImmediately": false,
	})
	require.Equal(t, http.StatusCreated, code)

	// Tier 3 line item rule for business supplies
	code, _ = doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":               "Walmart Copy Paper",
		"priority":           1,
		"ruleScope":          "EXPENSE_LINE_ITEM",
		"vendorFilter":       "Walmart",
		"matchLogic":         "AND",
		"conditions":         []map[string]interface{}{{"field": "item_description", "operator": "contains", "value": "COPY PAPER"}},
		"normalizedItemName": "Printer Paper",
		"categoryAccountId":  officeExp.ID,
		"applyImmediately":   false,
	})
	require.Equal(t, http.StatusCreated, code)

	// Tier 3 line item rule for personal + tax exempt groceries on same mixed cart
	code, _ = doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":               "Personal Organic Produce",
		"priority":           2,
		"ruleScope":          "EXPENSE_LINE_ITEM",
		"vendorFilter":       "Walmart",
		"matchLogic":         "AND",
		"conditions":         []map[string]interface{}{{"field": "item_description", "operator": "contains", "value": "ORG APPLES"}},
		"normalizedItemName": "Apples",
		"markLinePersonal":   true,
		"markLineTaxExempt":  true,
		"applyImmediately":   false,
	})
	require.Equal(t, http.StatusCreated, code)

	expDate := time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)
	exp := models.Expense{
		IsManual:         true,
		Timestamp:        expDate,
		Vendor:           "WAL-MART #5090",
		RawVendor:        "WAL-MART #5090",
		Description:      "Mixed cart purchase",
		Amount:           models.NewMoney(42.00),
		Subtotal:         models.NewMoney(42.00),
		PaymentAccountID: &checking.ID,
		ReviewStatus:     "PENDING",
		LedgerStatus:     "STAGED",
		LineItems: []models.ExpenseLineItem{
			{
				LineOrder:       1,
				Description:     "HP COPY PAPER 500CT",
				RawDescription:  "HP COPY PAPER 500CT",
				Quantity:        1,
				UnitPrice:       models.NewMoney(30.00),
				Amount:          models.NewMoney(30.00),
				TotalLineAmount: models.NewMoney(30.00),
			},
			{
				LineOrder:       2,
				Description:     "WM ORG APPLES 3LB",
				RawDescription:  "WM ORG APPLES 3LB",
				Quantity:        1,
				UnitPrice:       models.NewMoney(12.00),
				Amount:          models.NewMoney(12.00),
				TotalLineAmount: models.NewMoney(12.00),
			},
		},
	}
	require.NoError(t, testDB.Create(&exp).Error)

	// Preview Tier 3 rule
	code, prev := doJSONMap(t, app, http.MethodPost, "/api/rules/preview", map[string]interface{}{
		"ruleScope":  "EXPENSE_LINE_ITEM",
		"matchLogic": "AND",
		"conditions": []map[string]interface{}{{"field": "item_description", "operator": "contains", "value": "COPY PAPER"}},
	})
	require.Equal(t, http.StatusOK, code, "prev=%v", prev)
	require.Equal(t, float64(1), prev["matchCount"])

	// Apply All Rules
	code, applyResp := doJSONMap(t, app, http.MethodPost, "/api/rules/apply-all", map[string]interface{}{})
	require.Equal(t, http.StatusOK, code, "apply=%v", applyResp)

	var gotExp models.Expense
	require.NoError(t, testDB.Preload("LineItems").First(&gotExp, exp.ID).Error)
	require.Equal(t, "Walmart", gotExp.Vendor)
	require.Equal(t, "WAL-MART #5090", gotExp.RawVendor)
	require.Len(t, gotExp.LineItems, 2)

	// Line 1 normalized & categorized
	require.Equal(t, "Printer Paper", gotExp.LineItems[0].Description)
	require.Equal(t, "HP COPY PAPER 500CT", gotExp.LineItems[0].RawDescription)
	require.NotNil(t, gotExp.LineItems[0].ChartAccountID)
	require.Equal(t, officeExp.ID, *gotExp.LineItems[0].ChartAccountID)

	// Line 2 normalized, marked personal & tax exempt
	require.Equal(t, "Apples", gotExp.LineItems[1].Description)
	require.True(t, gotExp.LineItems[1].IsPersonal)
	require.True(t, gotExp.LineItems[1].IsTaxExempt)
	require.NotNil(t, gotExp.LineItems[1].ChartAccountID)
	require.Equal(t, byCode["3110"].ID, *gotExp.LineItems[1].ChartAccountID)

	// Closed-period guard: lock books through 2026-04-30, try overwrite on closed-period tx -> skipped!
	require.NoError(t, testDB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-04-30"}).Error)
	closedTx := models.BankTransaction{
		ChartAccountID:  &checking.ID,
		Date:            time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC),
		Description:     "WAL-MART #999",
		RawDescription:  "WAL-MART #999",
		Amount:          models.NewMoney(-15.00),
		TransactionType: "DEBIT",
		FITID:           "FIT-CLOSED-1",
		ReviewStatus:    "PENDING",
		LedgerStatus:    "STAGED",
	}
	require.NoError(t, testDB.Create(&closedTx).Error)
	_, _ = doJSONMap(t, app, http.MethodPost, "/api/rules/apply-all", map[string]interface{}{"overwriteExisting": true})
	var afterClosed models.BankTransaction
	require.NoError(t, testDB.First(&afterClosed, closedTx.ID).Error)
	require.Equal(t, "WAL-MART #999", afterClosed.Description)
}

func TestRulesV2_SequentialPrioritiesClampShiftAndDeleteCompact(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	_ = seedPhase1Accounts(t, testDB)
	testDB.Exec("DELETE FROM bank_rules")
	app := setupRulesV2App()

	createSimple := func(name string, prio *int) uint {
		body := map[string]interface{}{
			"name":             name,
			"ruleScope":        "TRANSACTION_EXPENSE",
			"matchLogic":       "AND",
			"conditions":       []map[string]interface{}{{"field": "description", "operator": "contains", "value": name}},
			"renamedVendor":    name,
			"applyImmediately": false,
		}
		if prio != nil {
			body["priority"] = *prio
		}
		code, resp := doJSONMap(t, app, http.MethodPost, "/api/rules", body)
		require.Equal(t, http.StatusCreated, code, "resp=%v", resp)
		return uint(resp["rule"].(map[string]interface{})["id"].(float64))
	}

	id1 := createSimple("Alpha", nil)
	id2 := createSimple("Beta", nil)
	id3 := createSimple("Gamma", nil)

	// Assigning priority 5 when 3 rules exist -> clamps to 4
	p5 := 5
	id4 := createSimple("Delta", &p5)

	checkOrder := func(expectedIDs []uint) {
		t.Helper()
		var got []models.BankRule
		require.NoError(t, testDB.Order("priority ASC, id ASC").Find(&got).Error)
		require.Len(t, got, len(expectedIDs))
		for i, expID := range expectedIDs {
			require.Equal(t, expID, got[i].ID, "position %d mismatch", i+1)
			require.Equal(t, i+1, got[i].Priority, "priority should be strictly 1-based sequential")
		}
	}

	checkOrder([]uint{id1, id2, id3, id4})

	// Move Delta (priority 4) to priority 2 -> Beta shifts to 3, Gamma shifts to 4
	code, updResp := doJSONMap(t, app, http.MethodPatch, fmt.Sprintf("/api/rules/%d", id4), map[string]interface{}{
		"priority": 2,
	})
	require.Equal(t, http.StatusOK, code, "upd=%v", updResp)
	checkOrder([]uint{id1, id4, id2, id3})

	// Delete Delta (priority 2) -> Beta compacts to 2, Gamma compacts to 3
	code, _ = doJSONMap(t, app, http.MethodDelete, fmt.Sprintf("/api/rules/%d", id4), nil)
	require.Equal(t, http.StatusOK, code)
	checkOrder([]uint{id1, id2, id3})
}

func TestRulesV2_CrossAppEdgeCases(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()
	accounts := seedPhase1Accounts(t, testDB)
	testDB.Exec("DELETE FROM bank_rules")
	app := setupRulesV2App()

	// 1. Tier 1 BANK_FEED rule renames ChartAccount via ofx_account_id even without BankStatements
	ofxID := "50106954S:05"
	checking := accounts["1010"]
	require.NoError(t, testDB.Model(&models.ChartAccount{}).Where("id = ?", checking.ID).Update("ofx_account_id", ofxID).Error)

	code, resp := doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":                  "Checking 5127 Label",
		"ruleScope":             "BANK_FEED",
		"matchLogic":            "AND",
		"conditions":            []map[string]interface{}{{"field": "ofx_account_id", "operator": "contains", "value": "S:05"}},
		"targetChartAccountId":  checking.ID,
		"normalizedAccountName": "5127 checking",
		"applyImmediately":      true,
	})
	require.Equal(t, http.StatusCreated, code, "resp=%v", resp)
	var updatedChecking models.ChartAccount
	require.NoError(t, testDB.First(&updatedChecking, checking.ID).Error)
	require.Equal(t, "5127 checking", updatedChecking.Name)

	// 2. Tier 2 TRANSACTION_EXPENSE rule matches PaymentAccountID on Expense and applies SplitsJSON retroactively
	officeAcc := accounts["5020"]
	softwareAcc := accounts["5030"]
	ccAcc := accounts["2020"]
	exp := models.Expense{
		Vendor:           "Split Test Vendor",
		Amount:           models.NewMoney(100),
		Subtotal:         models.NewMoney(100),
		PaymentAccountID: &ccAcc.ID,
		Timestamp:        time.Now().UTC(),
		ReviewStatus:     "PENDING",
		LineItems: []models.ExpenseLineItem{
			{LineOrder: 0, Description: "Bundle", Amount: models.NewMoney(100)},
		},
	}
	require.NoError(t, testDB.Create(&exp).Error)

	code, resp = doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":             "Split CC Vendor",
		"ruleScope":        "TRANSACTION_EXPENSE",
		"targetRecordType": "EXPENSE",
		"matchLogic":       "AND",
		"conditions": []map[string]interface{}{
			{"field": "vendor", "operator": "contains", "value": "Split Test"},
			{"field": "chart_account_id", "operator": "equals", "value": fmt.Sprintf("%d", ccAcc.ID)},
		},
		"splits": []map[string]interface{}{
			{"chartAccountId": officeAcc.ID, "percentage": 60, "description": "Office portion"},
			{"chartAccountId": softwareAcc.ID, "percentage": 40, "description": "Software portion"},
		},
		"applyImmediately": true,
	})
	require.Equal(t, http.StatusCreated, code, "resp=%v", resp)
	var reloadedExp models.Expense
	require.NoError(t, testDB.Preload("LineItems").First(&reloadedExp, exp.ID).Error)
	require.Len(t, reloadedExp.LineItems, 2)
	require.Equal(t, int64(6000), reloadedExp.LineItems[0].Amount.Cents)
	require.Equal(t, int64(4000), reloadedExp.LineItems[1].Amount.Cents)

	// 3. Tier 3 EXPENSE_LINE_ITEM rule categorizes IsUnknownItem line even when overwriteExisting is false
	unknownExp := models.Expense{
		Vendor:       "Hardware Store",
		Amount:       models.NewMoney(25),
		Subtotal:     models.NewMoney(25),
		Timestamp:    time.Now().UTC(),
		ReviewStatus: "PENDING",
		LineItems: []models.ExpenseLineItem{
			{
				LineOrder:      0,
				Description:    "BOLT-PK-99",
				Amount:         models.NewMoney(25),
				IsUnknownItem:  true,
				ChartAccountID: &softwareAcc.ID,
			},
		},
	}
	require.NoError(t, testDB.Create(&unknownExp).Error)

	code, resp = doJSONMap(t, app, http.MethodPost, "/api/rules", map[string]interface{}{
		"name":               "Bolts to Office",
		"ruleScope":          "EXPENSE_LINE_ITEM",
		"matchLogic":         "AND",
		"conditions":         []map[string]interface{}{{"field": "item_description", "operator": "contains", "value": "BOLT-PK-99"}},
		"normalizedItemName": "Assorted Bolts",
		"categoryAccountId":  officeAcc.ID,
		"applyImmediately":   true,
	})
	require.Equal(t, http.StatusCreated, code, "resp=%v", resp)
	var reloadedUnknown models.Expense
	require.NoError(t, testDB.Preload("LineItems").First(&reloadedUnknown, unknownExp.ID).Error)
	require.Len(t, reloadedUnknown.LineItems, 1)
	require.Equal(t, "Assorted Bolts", reloadedUnknown.LineItems[0].Description)
	require.False(t, reloadedUnknown.LineItems[0].IsUnknownItem)
	require.NotNil(t, reloadedUnknown.LineItems[0].ChartAccountID)
	require.Equal(t, officeAcc.ID, *reloadedUnknown.LineItems[0].ChartAccountID)
}
