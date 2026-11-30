package controllers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/stretchr/testify/require"
)

func seedExpenseSummaryFixtures(t *testing.T) (checking, card, revAcc, expParent, expChild, eqAcc models.ChartAccount) {
	t.Helper()
	checking = models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	card = models.ChartAccount{Code: "2020", Name: "Corporate Card", Type: "LIABILITY", Active: true}
	revAcc = models.ChartAccount{Code: "4000", Name: "Sales Revenue", Type: "REVENUE", Active: true}
	expParent = models.ChartAccount{Code: "5000", Name: "Operating Expenses", Type: "EXPENSE", Active: true}
	eqAcc = models.ChartAccount{Code: "3110", Name: "Owner Draw", Type: "EQUITY", Active: true}

	require.NoError(t, db.DB.Create(&checking).Error)
	require.NoError(t, db.DB.Create(&card).Error)
	require.NoError(t, db.DB.Create(&revAcc).Error)
	require.NoError(t, db.DB.Create(&expParent).Error)
	require.NoError(t, db.DB.Create(&eqAcc).Error)

	expChild = models.ChartAccount{Code: "5010", Name: "Office Supplies", Type: "EXPENSE", Active: true, ParentID: &expParent.ID}
	require.NoError(t, db.DB.Create(&expChild).Error)
	return
}

func TestGetSummary_NilDBAndInvalidAccount(t *testing.T) {
	db.DB = nil
	app := newTestApp()
	app.Get("/summary", GetSummary)

	req := httptest.NewRequest(http.MethodGet, "/summary", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusInternalServerError, resp.StatusCode)

	setupTestDB(t)
	defer teardownTestDB()

	reqBad := httptest.NewRequest(http.MethodGet, "/summary?accountId=notanint", nil)
	respBad, err := app.Test(reqBad)
	require.NoError(t, err)
	require.Equal(t, http.StatusBadRequest, respBad.StatusCode)
}

func TestGetSummary_ComprehensiveAccounting(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	checking, card, revAcc, expParent, expChild, _ := seedExpenseSummaryFixtures(t)
	d1 := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	dOutOfRange := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

	// 1. Categorized REVENUE deposit ($1000.00)
	txRev := models.BankTransaction{
		FITID: "SUM-REV-1", Date: d1, Description: "Client Invoice Payment",
		Amount: models.NewMoney(1000.00), TransactionType: "CREDIT",
		ChartAccountID: &checking.ID, CategoryAccountID: &revAcc.ID,
		AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	// 2. Uncategorized deposit on ASSET checking ($250.25) -> counts in operating income
	txUncatDep := models.BankTransaction{
		FITID: "SUM-DEP-2", Date: d1, Description: "Wire Deposit",
		Amount: models.NewMoney(250.25), TransactionType: "CREDIT",
		ChartAccountID: &checking.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	// 3. Uncategorized payment on LIABILITY card ($400.00) -> must NOT count as operating revenue
	txCardPayment := models.BankTransaction{
		FITID: "SUM-CCPAY-3", Date: d1, Description: "Card Payment Thank You",
		Amount: models.NewMoney(400.00), TransactionType: "CREDIT",
		ChartAccountID: &card.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	// 4. Unlinked bank debit categorized under child expense (-$120.50)
	txUnlinkedExp := models.BankTransaction{
		FITID: "SUM-EXP-4", Date: d1, Description: "Staples Paper",
		Amount: models.NewMoney(-120.50), TransactionType: "DEBIT",
		ChartAccountID: &checking.ID, CategoryAccountID: &expChild.ID,
		AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED",
	}
	// 5. Unlinked uncategorized debit (-$50.00) -> counts as expense (Suspense)
	txUncatDeb := models.BankTransaction{
		FITID: "SUM-UNC-5", Date: d1, Description: "Unknown ATM",
		Amount: models.NewMoney(-50.00), TransactionType: "DEBIT",
		ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED",
	}
	// 6. Partially allocated debit (-$100.00) with $40 confirmed receipt ($60 remainder)
	txPartial := models.BankTransaction{
		FITID: "SUM-PART-6", Date: d1, Description: "Target Split Debit",
		Amount: models.NewMoney(-100.00), TransactionType: "DEBIT",
		ChartAccountID: &checking.ID, CategoryAccountID: &expChild.ID,
		AllocationStatus: "PARTIALLY_ALLOCATED", ReviewStatus: "APPROVED",
	}
	// 7. Excluded & out-of-range transactions (must not count inside May window)
	txIgnored := models.BankTransaction{
		FITID: "SUM-IGN-7", Date: d1, Description: "Duplicate Ignored",
		Amount: models.NewMoney(999.00), TransactionType: "CREDIT",
		ChartAccountID: &checking.ID, AllocationStatus: "BALANCED", ReviewStatus: "IGNORED",
	}
	txOld := models.BankTransaction{
		FITID: "SUM-OLD-8", Date: dOutOfRange, Description: "Jan Prior Period",
		Amount: models.NewMoney(500.00), TransactionType: "CREDIT",
		ChartAccountID: &checking.ID, CategoryAccountID: &revAcc.ID,
		AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	for _, tx := range []*models.BankTransaction{&txRev, &txUncatDep, &txCardPayment, &txUnlinkedExp, &txUncatDeb, &txPartial, &txIgnored, &txOld} {
		require.NoError(t, db.DB.Create(tx).Error)
	}

	// Cash expense ($29.50) -> counts in expenses without bank link
	expCash := models.Expense{
		Timestamp: d1, Vendor: "Local Diner", Description: "Cash Lunch",
		Amount: models.NewMoney(29.50), Tender: "cash", ChartAccountID: &expChild.ID,
		AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	// Confirmed partial receipt ($40.00) linked to txPartial
	expPartial := models.Expense{
		Timestamp: d1, Vendor: "Target", Description: "Printer Ink",
		Amount: models.NewMoney(40.00), Tender: "debit", ChartAccountID: &expChild.ID,
		AllocationStatus: "BALANCED", ReviewStatus: "APPROVED",
	}
	// Unlinked non-cash expense ($75.00) -> counts in unlinkedExpCount, not P&L totalExpenses yet
	expUnlinked := models.Expense{
		Timestamp: d1, Vendor: "Home Depot", Description: "Pending Receipt",
		Amount: models.NewMoney(75.00), Tender: "credit card", ChartAccountID: &expChild.ID,
		AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED",
	}
	for _, e := range []*models.Expense{&expCash, &expPartial, &expUnlinked} {
		require.NoError(t, db.DB.Create(e).Error)
	}
	require.NoError(t, db.DB.Create(&models.ExpenseBankTransaction{
		ExpenseID: expPartial.ID, BankTransactionID: txPartial.ID, Status: "confirmed",
	}).Error)

	app := newTestApp()
	app.Get("/summary", GetSummary)

	req := httptest.NewRequest(http.MethodGet, "/summary?startDate=2026-05-01&endDate=2026-05-31", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body map[string]interface{}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))

	// Income = 1000.00 + 250.25 = 1250.25 (card payment ignored as revenue)
	require.InDelta(t, 1250.25, body["totalIncome"], 0.001)
	// Deposits = 1000 + 250.25 + 400 = 1650.25
	require.InDelta(t, 1650.25, body["totalDeposits"], 0.001)
	// Debits = -120.50 - 50.00 - 100.00 = -270.50
	require.InDelta(t, -270.50, body["totalDebits"], 0.001)
	// Expenses = (29.50 + 40.00) + 120.50 + 50.00 + 60.00 = 300.00
	require.InDelta(t, 300.00, body["totalExpenses"], 0.001)
	require.InDelta(t, 1379.75, body["netCashflow"], 0.001)
	require.InDelta(t, 950.25, body["netIncome"], 0.001)

	// Hierarchical parent account filter should include child expense 5010
	reqAcc := httptest.NewRequest(http.MethodGet, "/summary?startDate=2026-05-01&endDate=2026-05-31&accountId="+itoa(expParent.ID), nil)
	respAcc, err := app.Test(reqAcc)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, respAcc.StatusCode)
	var bodyAcc map[string]interface{}
	require.NoError(t, json.NewDecoder(respAcc.Body).Decode(&bodyAcc))
	// Expenses under 5000 hierarchy: cash(29.50) + confirmed(40.00) + unlinkedExp(120.50) + partialRem(60.00) = 250.00
	require.InDelta(t, 250.00, bodyAcc["totalExpenses"], 0.001)
}
