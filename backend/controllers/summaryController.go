package controllers

import (
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// GetSummary returns aggregate totals for the given date range and optional account filter.
// Used by the frontend summary bar to display period totals.
//
// Optional query parameters:
//   - ?startDate=2026-01-01
//   - ?endDate=2026-12-31
//   - ?accountId=5
func GetSummary(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	accountId := c.Query("accountId")
	basis := resolveAccountingBasis(c)

	var accountIDs []uint
	if accountId != "" {
		parsedID, err := strconv.ParseUint(accountId, 10, 32)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid accountId"})
		}
		accountIDs = GetAccountAndDescendantIDs(uint(parsedID))
	}

	type amtResult struct {
		Total models.Money `gorm:"column:total"`
	}

	applyTxAccountFilter := func(q *gorm.DB) *gorm.DB {
		if len(accountIDs) > 0 {
			return q.Where("chart_account_id IN ? OR category_account_id IN ?", accountIDs, accountIDs)
		}
		return q
	}

	applyExpAccountFilter := func(q *gorm.DB) *gorm.DB {
		if len(accountIDs) > 0 {
			return q.Where(
				"expenses.chart_account_id IN ? OR expenses.id IN (SELECT ebt.expense_id FROM expense_bank_transactions ebt JOIN bank_transactions bt ON bt.id = ebt.bank_transaction_id WHERE ebt.status = 'confirmed' AND bt.chart_account_id IN ?)",
				accountIDs, accountIDs,
			)
		}
		return q
	}

	utils.EnsureMissingJournalEntriesSynced(db.DB)

	// 1. Operating Income & Expenses compiled strictly from General Ledger journal_lines:
	type glTypeAgg struct {
		AccountType string       `gorm:"column:account_type"`
		Debits      models.Money `gorm:"column:debits"`
		Credits     models.Money `gorm:"column:credits"`
	}
	var glAggs []glTypeAgg
	glQ := db.DB.Table("journal_lines jl").
		Select("ca.type as account_type, COALESCE(SUM(jl.debit), 0) as debits, COALESCE(SUM(jl.credit), 0) as credits").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Joins("JOIN chart_accounts ca ON ca.id = jl.chart_account_id").
		Where("COALESCE(je.status, 'POSTED') != 'VOIDED'").
		Where("COALESCE(je.source_type, '') != 'YEAR_END_CLOSE'").
		Where("COALESCE(je.basis_scope, 'BOTH') IN ?", glBasisFilter(basis)).
		Where("ca.type IN ('REVENUE', 'EXPENSE')")
	if len(accountIDs) > 0 {
		glQ = glQ.Where("(jl.chart_account_id IN ? OR je.id IN (SELECT jl2.journal_entry_id FROM journal_lines jl2 WHERE jl2.chart_account_id IN ?))", accountIDs, accountIDs)
	}
	glQ = ApplyDateRange(glQ, "je.entry_date", startDate, endDate)
	_ = glQ.Group("ca.type").Scan(&glAggs).Error

	var totalIncomeCents, totalExpensesCents int64
	for _, row := range glAggs {
		if row.AccountType == "REVENUE" {
			totalIncomeCents += row.Credits.Cents - row.Debits.Cents
		} else if row.AccountType == "EXPENSE" {
			totalExpensesCents += row.Debits.Cents - row.Credits.Cents
		}
	}
	totalIncome := models.Money{Cents: totalIncomeCents}
	totalExpenses := models.Money{Cents: totalExpensesCents}

	// 2. Bank Cash Flow (Deposits & Debits):
	var totalDeposits amtResult
	depQ := db.DB.Model(&models.BankTransaction{}).Select("COALESCE(SUM(amount), 0) as total").Where("amount > 0").Where(inBooksClause)
	depQ = applyTxAccountFilter(depQ)
	depQ = ApplyDateRange(depQ, "date", startDate, endDate)
	_ = depQ.Scan(&totalDeposits)

	var totalDebits amtResult
	debQ := db.DB.Model(&models.BankTransaction{}).Select("COALESCE(SUM(amount), 0) as total").Where("amount < 0").Where(inBooksClause)
	debQ = applyTxAccountFilter(debQ)
	debQ = ApplyDateRange(debQ, "date", startDate, endDate)
	_ = debQ.Scan(&totalDebits)

	depositsMoney := totalDeposits.Total
	debitsMoney := totalDebits.Total

	// Total transaction count
	var txCount int64
	txQ := db.DB.Model(&models.BankTransaction{}).Where(inBooksClause)
	txQ = applyTxAccountFilter(txQ)
	txQ = ApplyDateRange(txQ, "date", startDate, endDate)
	txQ.Count(&txCount)

	// Unlinked transaction count (needs attention)
	var unlinkedTxCount int64
	umQ := db.DB.Model(&models.BankTransaction{}).Where(needsAttentionClause)
	umQ = applyTxAccountFilter(umQ)
	umQ = ApplyDateRange(umQ, "date", startDate, endDate)
	umQ.Count(&unlinkedTxCount)

	// Expense count
	var expCount int64
	ecQ := db.DB.Model(&models.Expense{}).Where(inBooksClause)
	ecQ = applyExpAccountFilter(ecQ)
	ecQ = ApplyDateRange(ecQ, "timestamp", startDate, endDate)
	ecQ.Count(&expCount)

	// Unlinked expense count (needs attention)
	var unlinkedExpCount int64
	ulQ := db.DB.Model(&models.Expense{}).Where(notCashClause).Where(needsAttentionClause)
	ulQ = applyExpAccountFilter(ulQ)
	ulQ = ApplyDateRange(ulQ, "timestamp", startDate, endDate)
	ulQ.Count(&unlinkedExpCount)

	netCashflow := depositsMoney.Add(debitsMoney)
	netIncome := totalIncome.Sub(totalExpenses)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":           "success",
		"basis":            basis,
		"totalIncome":      totalIncome,
		"totalDeposits":    depositsMoney,
		"totalDebits":      debitsMoney,
		"totalExpenses":    totalExpenses,
		"netCashflow":      netCashflow,
		"netIncome":        netIncome,
		"transactionCount": txCount,
		"expenseCount":     expCount,
		"unlinkedTxCount":  unlinkedTxCount,
		"unlinkedExpCount": unlinkedExpCount,
	})
}
