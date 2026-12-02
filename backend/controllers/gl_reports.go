package controllers

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// glBasisFilter returns the SQL filter for journal_entries.basis_scope.
func glBasisFilter(basis string) []string {
	if strings.EqualFold(basis, "CASH") {
		return []string{"BOTH", "CASH_ONLY"}
	}
	return []string{"BOTH", "ACCRUAL_ONLY"}
}

func isCashAccount(acc models.ChartAccount) bool {
	st := acc.SubType
	if st == "" {
		st = models.InferAccountSubType(acc.Code, acc.Type)
	}
	return acc.Type == "ASSET" && (st == "BANK" || st == "SAVINGS" || st == "CASH")
}

// IndirectCashFlowLine represents one line item in a section of the GAAP Indirect Statement of Cash Flows.
type IndirectCashFlowLine struct {
	AccountCode string       `json:"accountCode,omitempty"`
	Label       string       `json:"label"`
	Amount      models.Money `json:"amount"`
}

// IndirectCashFlowStatement implements a GAAP-compliant Indirect Method Statement of Cash Flows
// derived directly from General Ledger journal_lines.
type IndirectCashFlowStatement struct {
	StartDate             string                 `json:"startDate"`
	EndDate               string                 `json:"endDate"`
	Basis                 string                 `json:"basis"`
	NetIncome             models.Money           `json:"netIncome"`
	NonCashAdjustments    []IndirectCashFlowLine `json:"nonCashAdjustments"`
	WorkingCapitalChanges []IndirectCashFlowLine `json:"workingCapitalChanges"`
	OperatingCashFlow     models.Money           `json:"operatingCashFlow"`
	InvestingActivities   []IndirectCashFlowLine `json:"investingActivities"`
	InvestingCashFlow     models.Money           `json:"investingCashFlow"`
	FinancingActivities   []IndirectCashFlowLine `json:"financingActivities"`
	FinancingCashFlow     models.Money           `json:"financingCashFlow"`
	NetChangeInCash       models.Money           `json:"netChangeInCash"`
	BeginningCash         models.Money           `json:"beginningCash"`
	EndingCash            models.Money           `json:"endingCash"`
	VarianceCents         int64                  `json:"varianceCents"`
	IsReconciled          bool                   `json:"isReconciled"`
}

// buildIndirectCashFlow computes the GAAP Indirect Statement of Cash Flows strictly from posted journal_lines.
func buildIndirectCashFlow(database *gorm.DB, startDate, endDate, basis string) IndirectCashFlowStatement {
	out := IndirectCashFlowStatement{
		StartDate:             startDate,
		EndDate:               endDate,
		Basis:                 basis,
		NonCashAdjustments:    []IndirectCashFlowLine{},
		WorkingCapitalChanges: []IndirectCashFlowLine{},
		InvestingActivities:   []IndirectCashFlowLine{},
		FinancingActivities:   []IndirectCashFlowLine{},
		IsReconciled:          true,
	}
	if database == nil || !database.Migrator().HasTable(&models.JournalLine{}) {
		return out
	}

	var accounts []models.ChartAccount
	if err := database.Order("code ASC").Find(&accounts).Error; err != nil {
		return out
	}
	accByID := make(map[uint]models.ChartAccount, len(accounts))
	for _, a := range accounts {
		accByID[a.ID] = a
	}

	scopes := glBasisFilter(basis)

	type aggRow struct {
		ChartAccountID uint         `gorm:"column:chart_account_id"`
		Debits         models.Money `gorm:"column:debits"`
		Credits        models.Money `gorm:"column:credits"`
	}

	// 1. Beginning Cash (OpeningBalance + all cash activity strictly before startDate)
	var begCashCents int64
	for _, a := range accounts {
		if isCashAccount(a) {
			begCashCents += a.OpeningBalance.Cents
		}
	}
	if startDate != "" {
		if tStart, err := time.Parse("2006-01-02", startDate); err == nil {
			var priorRows []aggRow
			_ = database.Table("journal_lines jl").
				Select("jl.chart_account_id, COALESCE(SUM(jl.debit), 0) as debits, COALESCE(SUM(jl.credit), 0) as credits").
				Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
				Where("COALESCE(je.status, 'POSTED') NOT IN ('VOIDED', 'DRAFT')").
				Where("COALESCE(je.basis_scope, 'BOTH') IN ?", scopes).
				Where("je.entry_date < ?", tStart).
				Group("jl.chart_account_id").
				Scan(&priorRows).Error
			for _, r := range priorRows {
				if a, ok := accByID[r.ChartAccountID]; ok && isCashAccount(a) {
					begCashCents += r.Debits.Cents - r.Credits.Cents
				}
			}
		}
	}

	// 2. Period GL Activity (excluding YEAR_END_CLOSE so nominal Net Income is preserved)
	var periodRows []aggRow
	q := database.Table("journal_lines jl").
		Select("jl.chart_account_id, COALESCE(SUM(jl.debit), 0) as debits, COALESCE(SUM(jl.credit), 0) as credits").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Where("COALESCE(je.status, 'POSTED') NOT IN ('VOIDED', 'DRAFT')").
		Where("COALESCE(je.source_type, '') != 'YEAR_END_CLOSE'").
		Where("COALESCE(je.basis_scope, 'BOTH') IN ?", scopes)
	q = ApplyDateRange(q, "je.entry_date", startDate, endDate)
	_ = q.Group("jl.chart_account_id").Scan(&periodRows).Error

	var netIncomeCents, periodCashDeltaCents int64
	var operatingAdjCents, investingCents, financingCents int64

	for _, r := range periodRows {
		acc, ok := accByID[r.ChartAccountID]
		if !ok {
			continue
		}
		dr := r.Debits.Cents
		cr := r.Credits.Cents
		if dr == 0 && cr == 0 {
			continue
		}
		st := acc.SubType
		if st == "" {
			st = models.InferAccountSubType(acc.Code, acc.Type)
		}

		switch acc.Type {
		case "REVENUE":
			netIncomeCents += cr - dr
		case "EXPENSE":
			netIncomeCents -= dr - cr
		case "ASSET":
			if isCashAccount(acc) {
				periodCashDeltaCents += dr - cr
				continue
			}
			// Cash effect of Asset change = -(DR - CR) = CR - DR
			cashEffect := cr - dr
			switch st {
			case "ACCUMULATED_DEPRECIATION":
				out.NonCashAdjustments = append(out.NonCashAdjustments, IndirectCashFlowLine{
					AccountCode: acc.Code,
					Label:       fmt.Sprintf("%s (%s)", acc.Name, acc.Code),
					Amount:      models.Money{Cents: cashEffect},
				})
				operatingAdjCents += cashEffect
			case "FIXED_ASSET", "OTHER_ASSET":
				out.InvestingActivities = append(out.InvestingActivities, IndirectCashFlowLine{
					AccountCode: acc.Code,
					Label:       fmt.Sprintf("Change in %s (%s)", acc.Name, acc.Code),
					Amount:      models.Money{Cents: cashEffect},
				})
				investingCents += cashEffect
			default:
				// Working capital assets: A/R, Prepaids, Clearing, Inventory, Unbilled Rev
				out.WorkingCapitalChanges = append(out.WorkingCapitalChanges, IndirectCashFlowLine{
					AccountCode: acc.Code,
					Label:       fmt.Sprintf("Change in %s (%s)", acc.Name, acc.Code),
					Amount:      models.Money{Cents: cashEffect},
				})
				operatingAdjCents += cashEffect
			}
		case "LIABILITY":
			// Cash effect of Liability change = CR - DR
			cashEffect := cr - dr
			switch st {
			case "LOAN":
				out.FinancingActivities = append(out.FinancingActivities, IndirectCashFlowLine{
					AccountCode: acc.Code,
					Label:       fmt.Sprintf("Net Borrowing / Repayments — %s (%s)", acc.Name, acc.Code),
					Amount:      models.Money{Cents: cashEffect},
				})
				financingCents += cashEffect
			default:
				// Working capital liabilities: A/P, Credit Card, Line of Credit, Sales Tax, Accrued Exp, Deferred Rev, Payroll
				out.WorkingCapitalChanges = append(out.WorkingCapitalChanges, IndirectCashFlowLine{
					AccountCode: acc.Code,
					Label:       fmt.Sprintf("Change in %s (%s)", acc.Name, acc.Code),
					Amount:      models.Money{Cents: cashEffect},
				})
				operatingAdjCents += cashEffect
			}
		case "EQUITY":
			// Cash effect of Equity change = CR - DR
			cashEffect := cr - dr
			out.FinancingActivities = append(out.FinancingActivities, IndirectCashFlowLine{
				AccountCode: acc.Code,
				Label:       fmt.Sprintf("%s (%s)", acc.Name, acc.Code),
				Amount:      models.Money{Cents: cashEffect},
			})
			financingCents += cashEffect
		}
	}

	operatingCashCents := netIncomeCents + operatingAdjCents
	netChangeCents := operatingCashCents + investingCents + financingCents
	endCashCents := begCashCents + periodCashDeltaCents
	variance := periodCashDeltaCents - netChangeCents

	out.NetIncome = models.Money{Cents: netIncomeCents}
	out.OperatingCashFlow = models.Money{Cents: operatingCashCents}
	out.InvestingCashFlow = models.Money{Cents: investingCents}
	out.FinancingCashFlow = models.Money{Cents: financingCents}
	out.NetChangeInCash = models.Money{Cents: netChangeCents}
	out.BeginningCash = models.Money{Cents: begCashCents}
	out.EndingCash = models.Money{Cents: endCashCents}
	out.VarianceCents = variance
	out.IsReconciled = variance == 0
	return out
}

// BuildTrialBalanceDataGL compiles the General-Ledger-backed Trial Balance with optional accounting basis.
func BuildTrialBalanceDataGL(startDate, endDate, basis string) (*TrialBalanceReportData, error) {
	if db.DB == nil {
		return &TrialBalanceReportData{
			StartDate:  startDate,
			EndDate:    endDate,
			Accounts:   []TrialBalanceAccountLine{},
			IsBalanced: true,
		}, nil
	}

	utils.EnsureMissingJournalEntriesSynced(db.DB)

	var accounts []models.ChartAccount
	if err := db.DB.Order("code ASC").Find(&accounts).Error; err != nil {
		return nil, err
	}
	accByID := make(map[uint]models.ChartAccount, len(accounts))
	for _, a := range accounts {
		accByID[a.ID] = a
	}

	type aggRow struct {
		ChartAccountID uint         `gorm:"column:chart_account_id"`
		IsAdjusting    bool         `gorm:"column:is_adjusting"`
		Debits         models.Money `gorm:"column:debits"`
		Credits        models.Money `gorm:"column:credits"`
	}
	var rows []aggRow
	q := db.DB.Table("journal_lines jl").
		Select("jl.chart_account_id, je.is_adjusting, COALESCE(SUM(jl.debit), 0) as debits, COALESCE(SUM(jl.credit), 0) as credits").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Where("COALESCE(je.status, 'POSTED') NOT IN ('VOIDED', 'DRAFT')").
		Where("COALESCE(je.source_type, '') != 'YEAR_END_CLOSE'").
		Where("COALESCE(je.basis_scope, 'BOTH') IN ?", glBasisFilter(basis))
	q = ApplyDateRange(q, "je.entry_date", startDate, endDate)
	if err := q.Group("jl.chart_account_id, je.is_adjusting").Scan(&rows).Error; err != nil {
		return nil, err
	}

	type accum struct {
		acc        models.ChartAccount
		unadjDR    int64
		unadjCR    int64
		adjDR      int64
		adjCR      int64
		totalDR    int64
		totalCR    int64
	}
	accumMap := make(map[uint]*accum, len(accounts))
	for _, a := range accounts {
		accumMap[a.ID] = &accum{acc: a}
	}

	for _, r := range rows {
		ac, ok := accumMap[r.ChartAccountID]
		if !ok {
			continue
		}
		dr := r.Debits.Cents
		cr := r.Credits.Cents
		ac.totalDR += dr
		ac.totalCR += cr
		if r.IsAdjusting {
			ac.adjDR += dr
			ac.adjCR += cr
		} else {
			ac.unadjDR += dr
			ac.unadjCR += cr
		}
	}

	lines := make([]TrialBalanceAccountLine, 0, len(accounts))
	var totalNetDebitCents, totalNetCreditCents int64

	for _, a := range accounts {
		ac := accumMap[a.ID]
		if ac.totalDR == 0 && ac.totalCR == 0 {
			continue
		}
		var nDR, nCR int64
		if ac.totalDR > ac.totalCR {
			nDR = ac.totalDR - ac.totalCR
		} else if ac.totalCR > ac.totalDR {
			nCR = ac.totalCR - ac.totalDR
		}
		totalNetDebitCents += nDR
		totalNetCreditCents += nCR

		lines = append(lines, TrialBalanceAccountLine{
			AccountID:        a.ID,
			AccountCode:      a.Code,
			AccountName:      a.Name,
			AccountType:      a.Type,
			UnadjustedDebit:  models.Money{Cents: ac.unadjDR},
			UnadjustedCredit: models.Money{Cents: ac.unadjCR},
			AdjustmentDebit:  models.Money{Cents: ac.adjDR},
			AdjustmentCredit: models.Money{Cents: ac.adjCR},
			GrossDebit:       models.Money{Cents: ac.totalDR},
			GrossCredit:      models.Money{Cents: ac.totalCR},
			NetDebit:         models.Money{Cents: nDR},
			NetCredit:        models.Money{Cents: nCR},
		})
	}

	sort.Slice(lines, func(i, j int) bool {
		return lines[i].AccountCode < lines[j].AccountCode
	})

	variance := totalNetDebitCents - totalNetCreditCents
	return &TrialBalanceReportData{
		StartDate:     startDate,
		EndDate:       endDate,
		Basis:         basis,
		Accounts:      lines,
		TotalDebit:    models.Money{Cents: totalNetDebitCents},
		TotalCredit:   models.Money{Cents: totalNetCreditCents},
		IsBalanced:    variance == 0,
		VarianceCents: variance,
	}, nil
}

// buildProfitLossFromGL computes the Profit & Loss statement strictly from journal_lines.
func buildProfitLossFromGL(database *gorm.DB, startDate, endDate, basis string) (ProfitLossReportData, error) {
	utils.EnsureMissingJournalEntriesSynced(database)

	type glAgg struct {
		AccountID   uint         `gorm:"column:account_id"`
		AccountCode string       `gorm:"column:account_code"`
		AccountName string       `gorm:"column:account_name"`
		AccountType string       `gorm:"column:account_type"`
		SubType     string       `gorm:"column:sub_type"`
		Debits      models.Money `gorm:"column:debits"`
		Credits     models.Money `gorm:"column:credits"`
	}

	var rows []glAgg
	q := database.Table("journal_lines jl").
		Select("ca.id as account_id, ca.code as account_code, ca.name as account_name, ca.type as account_type, ca.sub_type, COALESCE(SUM(jl.debit), 0) as debits, COALESCE(SUM(jl.credit), 0) as credits").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Joins("JOIN chart_accounts ca ON ca.id = jl.chart_account_id").
		Where("COALESCE(je.status, 'POSTED') NOT IN ('VOIDED', 'DRAFT')").
		Where("COALESCE(je.source_type, '') != 'YEAR_END_CLOSE'").
		Where("COALESCE(je.basis_scope, 'BOTH') IN ?", glBasisFilter(basis)).
		Where("ca.type IN ('REVENUE', 'EXPENSE')")
	q = ApplyDateRange(q, "je.entry_date", startDate, endDate)
	if err := q.Group("ca.id, ca.code, ca.name, ca.type, ca.sub_type").Order("ca.code ASC").Scan(&rows).Error; err != nil {
		return ProfitLossReportData{}, err
	}

	var revenue, cogsLines, opexLines, allExpenses []PLLine
	var totalRevCents, totalCogsCents, totalOpexCents, totalExpCents int64

	for _, r := range rows {
		if r.AccountType == "REVENUE" {
			netCents := r.Credits.Cents - r.Debits.Cents
			if netCents == 0 {
				continue
			}
			line := PLLine{
				AccountID:   r.AccountID,
				AccountCode: r.AccountCode,
				AccountName: r.AccountName,
				SubType:     r.SubType,
				Total:       models.Money{Cents: netCents},
			}
			revenue = append(revenue, line)
			totalRevCents += netCents
		} else if r.AccountType == "EXPENSE" {
			netCents := r.Debits.Cents - r.Credits.Cents
			if netCents == 0 {
				continue
			}
			line := PLLine{
				AccountID:   r.AccountID,
				AccountCode: r.AccountCode,
				AccountName: r.AccountName,
				SubType:     r.SubType,
				Total:       models.Money{Cents: netCents},
			}
			allExpenses = append(allExpenses, line)
			totalExpCents += netCents
			st := r.SubType
			if st == "" {
				st = models.InferAccountSubType(r.AccountCode, r.AccountType)
			}
			if st == "COGS" || r.AccountCode == "5000" {
				cogsLines = append(cogsLines, line)
				totalCogsCents += netCents
			} else {
				opexLines = append(opexLines, line)
				totalOpexCents += netCents
			}
		}
	}

	if revenue == nil {
		revenue = []PLLine{}
	}
	if allExpenses == nil {
		allExpenses = []PLLine{}
	}
	if cogsLines == nil {
		cogsLines = []PLLine{}
	}
	if opexLines == nil {
		opexLines = []PLLine{}
	}

	grossProfitCents := totalRevCents - totalCogsCents
	netIncomeCents := totalRevCents - totalExpCents

	var grossMarginPct, netMarginPct float64
	if totalRevCents > 0 {
		grossMarginPct = math.Round((float64(grossProfitCents)/float64(totalRevCents))*10000.0) / 100.0
		netMarginPct = math.Round((float64(netIncomeCents)/float64(totalRevCents))*10000.0) / 100.0
	}

	// Count uncategorized/excluded items & sales tax metadata for existing UI warnings
	var uncategorizedTxCount int64
	uncatTxQ := database.Model(&models.BankTransaction{}).
		Where(inBooksClause).
		Where("amount != 0").
		Where("category_account_id IS NULL").
		Where("(id NOT IN (SELECT bank_transaction_id FROM expense_bank_transactions WHERE status = 'confirmed') OR (amount < 0 AND allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL')))").
		Where("NOT (amount > 0 AND chart_account_id IN (SELECT id FROM chart_accounts WHERE type = 'LIABILITY'))")
	uncatTxQ = ApplyDateRange(uncatTxQ, "date", startDate, endDate)
	uncatTxQ.Count(&uncategorizedTxCount)

	var uncategorizedExpCount int64
	uncatExpQ := database.Model(&models.Expense{}).
		Where(inBooksClause).
		Where("chart_account_id IS NULL").
		Where("(" + isCashClause + " OR review_status = 'WARNINGS_IGNORED' OR id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))")
	uncatExpQ = ApplyDateRange(uncatExpQ, "timestamp", startDate, endDate)
	uncatExpQ.Count(&uncategorizedExpCount)

	type rawExclAgg struct {
		Count int64        `gorm:"column:count"`
		Total models.Money `gorm:"column:total"`
	}
	var exclTx, exclExp rawExclAgg
	exTxQ := database.Model(&models.BankTransaction{}).Select("COUNT(*) as count, COALESCE(SUM(ABS(amount)), 0) as total").Where("review_status = ?", "IGNORED")
	exTxQ = ApplyDateRange(exTxQ, "date", startDate, endDate)
	exTxQ.Scan(&exclTx)
	exExpQ := database.Model(&models.Expense{}).Select("COUNT(*) as count, COALESCE(SUM(amount), 0) as total").Where("review_status = ?", "IGNORED")
	exExpQ = ApplyDateRange(exExpQ, "timestamp", startDate, endDate)
	exExpQ.Scan(&exclExp)

	var salesTaxRes struct {
		Total models.Money `gorm:"column:total"`
	}
	stQ := database.Model(&models.Expense{}).
		Select("COALESCE(SUM(tax_amount), 0) as total").
		Where(inBooksClause).
		Where("(" + isCashClause + " OR review_status = 'WARNINGS_IGNORED' OR id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))")
	stQ = ApplyDateRange(stQ, "timestamp", startDate, endDate)
	stQ.Scan(&salesTaxRes)

	return ProfitLossReportData{
		StartDate:              startDate,
		EndDate:                endDate,
		Basis:                  basis,
		Revenue:                revenue,
		TotalRevenue:           models.Money{Cents: totalRevCents},
		COGS:                   cogsLines,
		TotalCOGS:              models.Money{Cents: totalCogsCents},
		GrossProfit:            models.Money{Cents: grossProfitCents},
		GrossMarginPercent:     grossMarginPct,
		OperatingExpenses:      opexLines,
		TotalOperatingExpenses: models.Money{Cents: totalOpexCents},
		Expenses:               allExpenses,
		TotalExpenses:          models.Money{Cents: totalExpCents},
		NetIncome:              models.Money{Cents: netIncomeCents},
		NetMarginPercent:       netMarginPct,
		TotalTax:               salesTaxRes.Total,
		UncategorizedTxCount:   uncategorizedTxCount,
		UncategorizedExpCount:  uncategorizedExpCount,
		ExcludedTxCount:        exclTx.Count,
		ExcludedTxTotal:        exclTx.Total,
		ExcludedExpCount:       exclExp.Count,
		ExcludedExpTotal:       exclExp.Total,
	}, nil
}

// TieOutCheck represents one continuous mathematical invariant check across the ledger and sub-ledgers.
type TieOutCheck struct {
	Key         string       `json:"key"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Expected    models.Money `json:"expected"`
	Actual      models.Money `json:"actual"`
	Variance    models.Money `json:"variance"`
	Passed      bool         `json:"passed"`
	Severity    string       `json:"severity"` // ERROR, WARNING
}

// TieOutDiagnosticsResponse summarizes ledger health and sub-ledger tie-outs.
type TieOutDiagnosticsResponse struct {
	AsOfDate    string        `json:"asOfDate"`
	Basis       string        `json:"basis"`
	AllHealthy  bool          `json:"allHealthy"`
	ErrorCount  int           `json:"errorCount"`
	WarningCount int          `json:"warningCount"`
	Checks      []TieOutCheck `json:"checks"`
}

// computeTieOutDiagnostics runs the 6 core GAAP/sub-ledger tie-out assertions.
func computeTieOutDiagnostics(database *gorm.DB, asOfDate, basis string) TieOutDiagnosticsResponse {
	if asOfDate == "" {
		asOfDate = time.Now().Format("2006-01-02")
	}
	utils.EnsureMissingJournalEntriesSynced(database)

	var checks []TieOutCheck
	errCount := 0
	warnCount := 0

	addCheck := func(c TieOutCheck) {
		if !c.Passed {
			if c.Severity == "WARNING" {
				warnCount++
			} else {
				errCount++
			}
		}
		checks = append(checks, c)
	}

	// 1. Trial Balance DR == CR
	tb, _ := BuildTrialBalanceDataGL("", asOfDate, basis)
	tbVar := int64(0)
	var tbDR, tbCR models.Money
	if tb != nil {
		tbVar = tb.VarianceCents
		tbDR = tb.TotalDebit
		tbCR = tb.TotalCredit
	}
	addCheck(TieOutCheck{
		Key:         "TRIAL_BALANCE_BALANCED",
		Title:       "Trial Balance (Debits = Credits)",
		Description: "Verifies total posted General Ledger debits equal credits with zero rounding drift.",
		Expected:    tbDR,
		Actual:      tbCR,
		Variance:    models.Money{Cents: tbVar},
		Passed:      tbVar == 0,
		Severity:    "ERROR",
	})

	// Load account balances as of asOfDate
	var accounts []models.ChartAccount
	_ = database.Order("code ASC").Find(&accounts).Error
	debitSum := make(map[uint]int64)
	creditSum := make(map[uint]int64)
	if database.Migrator().HasTable(&models.JournalLine{}) {
		type jlAgg struct {
			ChartAccountID uint         `gorm:"column:chart_account_id"`
			Debits         models.Money `gorm:"column:debits"`
			Credits        models.Money `gorm:"column:credits"`
		}
		var rows []jlAgg
		q := database.Table("journal_lines jl").
			Select("jl.chart_account_id, COALESCE(SUM(jl.debit), 0) as debits, COALESCE(SUM(jl.credit), 0) as credits").
			Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
			Where("COALESCE(je.status, 'POSTED') NOT IN ('VOIDED', 'DRAFT')").
			Where("COALESCE(je.basis_scope, 'BOTH') IN ?", glBasisFilter(basis))
		q = ApplyDateRange(q, "je.entry_date", "", asOfDate)
		_ = q.Group("jl.chart_account_id").Scan(&rows).Error
		for _, r := range rows {
			debitSum[r.ChartAccountID] = r.Debits.Cents
			creditSum[r.ChartAccountID] = r.Credits.Cents
		}
	}

	var totalAssetsCents, totalLiabEqNetCents int64
	var glARCents, glAPCents, suspenseCents, clearingCents int64

	for _, acc := range accounts {
		d := debitSum[acc.ID]
		cr := creditSum[acc.ID]
		var balCents int64
		if acc.Type == "ASSET" || acc.Type == "EXPENSE" {
			balCents = acc.OpeningBalance.Cents + (d - cr)
		} else {
			balCents = acc.OpeningBalance.Cents + (cr - d)
		}
		switch acc.Type {
		case "ASSET":
			if acc.IsContra || acc.NormalBalance == "CREDIT" {
				totalAssetsCents -= (cr - d + acc.OpeningBalance.Cents)
			} else {
				totalAssetsCents += balCents
			}
			if acc.Code == "1100" {
				glARCents = balCents
			}
			if acc.Code == "1040" || acc.Code == "1090" {
				clearingCents += balCents
			}
		case "LIABILITY":
			totalLiabEqNetCents += balCents
			if acc.Code == "2010" && acc.SubType == "AP" {
				glAPCents = balCents
			}
		case "EQUITY":
			if acc.NormalBalance == "DEBIT" || acc.Code == "3110" {
				totalLiabEqNetCents -= (acc.OpeningBalance.Cents + (d - cr))
			} else {
				totalLiabEqNetCents += balCents
			}
			if acc.Code == "3090" {
				suspenseCents += balCents
			}
		case "REVENUE":
			totalLiabEqNetCents += (cr - d)
			if acc.Code == "9998" {
				suspenseCents += (cr - d)
			}
		case "EXPENSE":
			totalLiabEqNetCents -= (d - cr)
			if acc.Code == "9999" {
				suspenseCents += (d - cr)
			}
		}
	}

	// 2. Balance Sheet Equation
	bsVar := totalAssetsCents - totalLiabEqNetCents
	addCheck(TieOutCheck{
		Key:         "BALANCE_SHEET_EQUATION",
		Title:       "Balance Sheet Equation (Assets = Liabilities + Equity)",
		Description: "Verifies the accounting equation holds across all permanent and temporary GL accounts.",
		Expected:    models.Money{Cents: totalAssetsCents},
		Actual:      models.Money{Cents: totalLiabEqNetCents},
		Variance:    models.Money{Cents: bsVar},
		Passed:      bsVar == 0,
		Severity:    "ERROR",
	})

	// 3. A/R Sub-Ledger Tie-Out (Accrual)
	var subARRes struct {
		Total models.Money `gorm:"column:total"`
	}
	if strings.EqualFold(basis, "CASH") {
		addCheck(TieOutCheck{
			Key:         "AR_SUBLEDGER_TIEOUT",
			Title:       "Accounts Receivable (Cash Basis)",
			Description: "Cash basis carries $0.00 A/R in the General Ledger.",
			Expected:    models.Money{Cents: 0},
			Actual:      models.Money{Cents: glARCents},
			Variance:    models.Money{Cents: glARCents},
			Passed:      glARCents == 0,
			Severity:    "ERROR",
		})
	} else {
		arQ := database.Table("invoices").
			Select("COALESCE(SUM(balance_due), 0) as total").
			Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('IGNORED', 'DELETED', 'PENDING')").
			Where("status IN ('SENT', 'OVERDUE', 'PARTIALLY_PAID') AND balance_due > 0")
		arQ = ApplyDateRange(arQ, "issue_date", "", asOfDate)
		_ = arQ.Scan(&subARRes).Error
		arVar := glARCents - subARRes.Total.Cents
		addCheck(TieOutCheck{
			Key:         "AR_SUBLEDGER_TIEOUT",
			Title:       "A/R Sub-Ledger vs. GL Control (1100)",
			Description: "Open customer invoices must match GL 1100 Accounts Receivable.",
			Expected:    subARRes.Total,
			Actual:      models.Money{Cents: glARCents},
			Variance:    models.Money{Cents: arVar},
			Passed:      arVar == 0,
			Severity:    "ERROR",
		})
	}

	// 4. A/P Sub-Ledger Tie-Out
	var subAPRes struct {
		Total models.Money `gorm:"column:total"`
	}
	if strings.EqualFold(basis, "CASH") {
		addCheck(TieOutCheck{
			Key:         "AP_SUBLEDGER_TIEOUT",
			Title:       "Accounts Payable (Cash Basis)",
			Description: "Cash basis carries $0.00 A/P in the General Ledger.",
			Expected:    models.Money{Cents: 0},
			Actual:      models.Money{Cents: glAPCents},
			Variance:    models.Money{Cents: glAPCents},
			Passed:      glAPCents == 0,
			Severity:    "ERROR",
		})
	} else {
		apQ := database.Table("expenses").
			Select("COALESCE(SUM(CASE WHEN is_refund = true THEN -balance_due ELSE balance_due END), 0) as total").
			Where(inBooksClause).
			Where("COALESCE(ledger_status, 'POSTED') != 'DRAFT' AND COALESCE(payment_status, 'PAID') IN ('UNPAID', 'PARTIALLY_PAID') AND balance_due > 0")
		apQ = ApplyDateRange(apQ, "timestamp", "", asOfDate)
		_ = apQ.Scan(&subAPRes).Error
		apVar := glAPCents - subAPRes.Total.Cents
		addCheck(TieOutCheck{
			Key:         "AP_SUBLEDGER_TIEOUT",
			Title:       "A/P Sub-Ledger vs. GL Control (2010)",
			Description: "Open unpaid vendor bills must match GL 2010 Accounts Payable.",
			Expected:    subAPRes.Total,
			Actual:      models.Money{Cents: glAPCents},
			Variance:    models.Money{Cents: apVar},
			Passed:      apVar == 0,
			Severity:    "ERROR",
		})
	}

	// 5. Uncategorized Suspense & Opening Balance Equity == $0
	addCheck(TieOutCheck{
		Key:         "SUSPENSE_ZERO",
		Title:       "Suspense & Opening Equity Cleared ($0.00)",
		Description: "Accounts 9998, 9999, and 3090 should be fully categorized before closing a period.",
		Expected:    models.Money{Cents: 0},
		Actual:      models.Money{Cents: suspenseCents},
		Variance:    models.Money{Cents: suspenseCents},
		Passed:      suspenseCents == 0,
		Severity:    "WARNING",
	})

	// 6. Clearing Accounts (1040 Undeposited Funds / 1090 Processor Clearing)
	addCheck(TieOutCheck{
		Key:         "CLEARING_ACCOUNTS",
		Title:       "Clearing & Undeposited Funds (1040/1090)",
		Description: "Non-zero clearing balances represent deposits or payouts currently in transit.",
		Expected:    models.Money{Cents: 0},
		Actual:      models.Money{Cents: clearingCents},
		Variance:    models.Money{Cents: clearingCents},
		Passed:      clearingCents == 0,
		Severity:    "WARNING",
	})

	// 7. Automated GL Imbalance Rejections (last 30 days)
	var imbalanceEvents int64
	if database.Migrator().HasTable(&models.ItemAuditLog{}) {
		cutoff := time.Now().UTC().AddDate(0, 0, -30)
		database.Model(&models.ItemAuditLog{}).
			Where("action = ? AND created_at >= ?", "GL_IMBALANCE_ERROR", cutoff).
			Count(&imbalanceEvents)
	}
	addCheck(TieOutCheck{
		Key:         "gl_imbalance_events",
		Title:       "GL Auto-Posting Integrity (No Imbalance Rejections)",
		Description: "Verifies no automated journal entry postings were rejected for Debit/Credit imbalance in the last 30 days.",
		Expected:    models.Money{Cents: 0},
		Actual:      models.Money{Cents: imbalanceEvents},
		Variance:    models.Money{Cents: imbalanceEvents},
		Passed:      imbalanceEvents == 0,
		Severity:    "ERROR",
	})

	return TieOutDiagnosticsResponse{
		AsOfDate:     asOfDate,
		Basis:        basis,
		AllHealthy:   errCount == 0 && warnCount == 0,
		ErrorCount:   errCount,
		WarningCount: warnCount,
		Checks:       checks,
	}
}

// GetTieOutDiagnostics returns real-time mathematical tie-out checks across GL and sub-ledgers.
func GetTieOutDiagnostics(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	asOfDate := c.Query("asOfDate")
	basis := resolveAccountingBasis(c)
	diag := computeTieOutDiagnostics(db.DB, asOfDate, basis)
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":      "success",
		"diagnostics": diag,
	})
}

// DrilldownLineItem represents one JournalLine contributing to a financial report figure.
type DrilldownLineItem struct {
	JournalLineID  uint         `json:"journalLineId"`
	JournalEntryID uint         `json:"journalEntryId"`
	EntryNumber    string       `json:"entryNumber"`
	EntryDate      string       `json:"entryDate"`
	SourceType     string       `json:"sourceType"`
	SourceID       *uint        `json:"sourceId,omitempty"`
	Memo           string       `json:"memo"`
	Description    string       `json:"description"`
	VendorOrClient string       `json:"vendorOrClient"`
	Debit          models.Money `json:"debit"`
	Credit         models.Money `json:"credit"`
	NetEffect      models.Money `json:"netEffect"`
}

// GetReportDrilldown implements "Explain This Number" by returning exact contributing GL journal lines.
func GetReportDrilldown(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	accountIDStr := strings.TrimSpace(c.Query("accountId"))
	accountCode := strings.TrimSpace(c.Query("accountCode"))
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	basis := resolveAccountingBasis(c)

	var account models.ChartAccount
	if accountIDStr != "" {
		if id, err := strconv.ParseUint(accountIDStr, 10, 64); err == nil {
			if err := db.DB.First(&account, id).Error; err != nil {
				return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Account not found"})
			}
		}
	} else if accountCode != "" {
		if err := db.DB.Where("code = ?", accountCode).First(&account).Error; err != nil {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Account not found"})
		}
	} else {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "accountId or accountCode is required"})
	}

	utils.EnsureMissingJournalEntriesSynced(db.DB)

	type rawDrillRow struct {
		JournalLineID  uint         `gorm:"column:journal_line_id"`
		JournalEntryID uint         `gorm:"column:journal_entry_id"`
		EntryNumber    string       `gorm:"column:entry_number"`
		EntryDate      time.Time    `gorm:"column:entry_date"`
		SourceType     string       `gorm:"column:source_type"`
		SourceID       *uint        `gorm:"column:source_id"`
		Memo           string       `gorm:"column:memo"`
		Description    string       `gorm:"column:description"`
		VendorOrClient string       `gorm:"column:vendor_or_client"`
		Debit          models.Money `gorm:"column:debit"`
		Credit         models.Money `gorm:"column:credit"`
	}
	var rows []rawDrillRow
	q := db.DB.Table("journal_lines jl").
		Select("jl.id as journal_line_id, je.id as journal_entry_id, je.entry_number, je.entry_date, je.source_type, je.source_id, je.memo, jl.description, jl.vendor_or_client, jl.debit, jl.credit").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Where("jl.chart_account_id = ?", account.ID).
		Where("COALESCE(je.status, 'POSTED') NOT IN ('VOIDED', 'DRAFT')").
		Where("COALESCE(je.source_type, '') != 'YEAR_END_CLOSE'").
		Where("COALESCE(je.basis_scope, 'BOTH') IN ?", glBasisFilter(basis))
	q = ApplyDateRange(q, "je.entry_date", startDate, endDate)
	_ = q.Order("je.entry_date DESC, je.id DESC, jl.line_order ASC").Scan(&rows).Error

	normalBal := account.NormalBalance
	if normalBal == "" {
		normalBal = models.InferNormalBalance(account.Type, account.IsContra || models.InferIsContra(account.Code))
	}

	items := make([]DrilldownLineItem, 0, len(rows))
	var totalNetCents int64
	for _, r := range rows {
		net := r.Debit.Cents - r.Credit.Cents
		if normalBal == "CREDIT" {
			net = r.Credit.Cents - r.Debit.Cents
		}
		totalNetCents += net
		items = append(items, DrilldownLineItem{
			JournalLineID:  r.JournalLineID,
			JournalEntryID: r.JournalEntryID,
			EntryNumber:    r.EntryNumber,
			EntryDate:      r.EntryDate.Format("2006-01-02"),
			SourceType:     r.SourceType,
			SourceID:       r.SourceID,
			Memo:           r.Memo,
			Description:    r.Description,
			VendorOrClient: r.VendorOrClient,
			Debit:          r.Debit,
			Credit:         r.Credit,
			NetEffect:      models.Money{Cents: net},
		})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":    "success",
		"account":   account,
		"basis":     basis,
		"startDate": startDate,
		"endDate":   endDate,
		"totalNet":  models.Money{Cents: totalNetCents},
		"lines":     items,
	})
}

// ExecuteYearEndClose closes all nominal accounts (REVENUE, EXPENSE, and 3110 Owner's Draw)
// into 3020 Retained Earnings for a fiscal year-end date.
func ExecuteYearEndClose(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var req struct {
		FiscalYear int    `json:"fiscalYear"`
		CloseDate  string `json:"closeDate"`
	}
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON payload"})
	}

	year := req.FiscalYear
	if year == 0 && req.CloseDate != "" {
		if t, err := time.Parse("2006-01-02", req.CloseDate); err == nil {
			year = t.Year()
		}
	}
	if year < 1970 || year > 2100 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Valid fiscalYear or closeDate (YYYY-MM-DD) is required"})
	}

	closeDateStr := req.CloseDate
	if closeDateStr == "" {
		closeDateStr = fmt.Sprintf("%d-12-31", year)
	}
	closeDate, err := time.Parse("2006-01-02", closeDateStr)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "closeDate must be YYYY-MM-DD"})
	}
	if utils.IsDateInClosedPeriod(closeDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Close date falls inside an already locked period."})
	}

	utils.EnsureMissingJournalEntriesSynced(db.DB)
	sys := utils.LoadSystemAccountIDs(db.DB)
	if sys.RetainedEarningsID == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Retained Earnings (3020) account is required"})
	}

	fyMonth := 1
	var fySetting models.AppSetting
	if err := db.DB.Where("key = ?", "FiscalYearStart").First(&fySetting).Error; err == nil {
		if m, convErr := strconv.Atoi(strings.TrimSpace(fySetting.Value)); convErr == nil && m >= 1 && m <= 12 {
			fyMonth = m
		}
	}
	startOfYear := fmt.Sprintf("%d-01-01", year)
	if fyMonth != 1 {
		startYear := closeDate.Year()
		if int(closeDate.Month()) < fyMonth {
			startYear--
		}
		startOfYear = fmt.Sprintf("%04d-%02d-01", startYear, fyMonth)
	}
	// Prevent duplicate year-end close for same entryNumber
	entryNum := fmt.Sprintf("JE-YEC-%d", year)
	var existingYEC models.JournalEntry
	if err := db.DB.Where("entry_number = ? AND status != 'VOIDED'", entryNum).First(&existingYEC).Error; err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": fmt.Sprintf("Year-end close %s already exists. Void it before re-closing.", entryNum)})
	}

	var accounts []models.ChartAccount
	_ = db.DB.Order("code ASC").Find(&accounts).Error
	accMap := make(map[uint]models.ChartAccount, len(accounts))
	for _, a := range accounts {
		accMap[a.ID] = a
	}

	type aggRow struct {
		ChartAccountID uint         `gorm:"column:chart_account_id"`
		Debits         models.Money `gorm:"column:debits"`
		Credits        models.Money `gorm:"column:credits"`
	}
	var rows []aggRow
	q := db.DB.Table("journal_lines jl").
		Select("jl.chart_account_id, COALESCE(SUM(jl.debit), 0) as debits, COALESCE(SUM(jl.credit), 0) as credits").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Where("COALESCE(je.status, 'POSTED') NOT IN ('VOIDED', 'DRAFT')").
		Where("COALESCE(je.source_type, '') != 'YEAR_END_CLOSE'").
		Where("COALESCE(je.basis_scope, 'BOTH') IN ('BOTH', 'ACCRUAL_ONLY')")
	q = ApplyDateRange(q, "je.entry_date", startOfYear, closeDateStr)
	_ = q.Group("jl.chart_account_id").Scan(&rows).Error

	var lines []models.JournalLine
	var netToRetainedCents int64

	for _, r := range rows {
		acc, ok := accMap[r.ChartAccountID]
		if !ok {
			continue
		}
		dr := r.Debits.Cents
		cr := r.Credits.Cents
		if dr == cr {
			continue
		}
		isTemporary := acc.Type == "REVENUE" || acc.Type == "EXPENSE" || acc.Code == "3110" || acc.SubType == "OWNER_DRAW"
		if !isTemporary {
			continue
		}

		// Close balance to zero:
		// If credit-heavy (cr > dr), DEBIT (cr - dr) and add to Retained Earnings.
		// If debit-heavy (dr > cr), CREDIT (dr - cr) and subtract from Retained Earnings.
		var closeDR, closeCR int64
		if cr > dr {
			closeDR = cr - dr
			netToRetainedCents += closeDR
		} else {
			closeCR = dr - cr
			netToRetainedCents -= closeCR
		}
		lines = append(lines, models.JournalLine{
			LineOrder:      len(lines),
			ChartAccountID: acc.ID,
			Debit:          models.Money{Cents: closeDR},
			Credit:         models.Money{Cents: closeCR},
			Description:    fmt.Sprintf("Year-End Close %d — %s", year, acc.Name),
		})
	}

	if len(lines) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("No nominal account activity found to close for %d", year)})
	}

	var reDR, reCR int64
	if netToRetainedCents >= 0 {
		reCR = netToRetainedCents
	} else {
		reDR = -netToRetainedCents
	}
	if reDR > 0 || reCR > 0 {
		lines = append(lines, models.JournalLine{
			LineOrder:      len(lines),
			ChartAccountID: sys.RetainedEarningsID,
			Debit:          models.Money{Cents: reDR},
			Credit:         models.Money{Cents: reCR},
			Description:    fmt.Sprintf("Net Income / Draws closed to Retained Earnings (%d)", year),
		})
	}

	cashDate := closeDate
	yec := models.JournalEntry{
		EntryNumber: entryNum,
		EntryDate:   closeDate.UTC(),
		CashDate:    &cashDate,
		Memo:        fmt.Sprintf("Automated Fiscal Year-End Close (%d)", year),
		SourceType:  "YEAR_END_CLOSE",
		Status:      "POSTED",
		BasisScope:  "ACCRUAL_ONLY",
		IsAdjusting: true,
		Lines:       lines,
	}
	if err := db.DB.Create(&yec).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to post year-end closing entry: " + err.Error()})
	}

	db.DB.Create(&models.PeriodAuditLog{
		Action:  "YEAR_END_CLOSE",
		NewDate: closeDateStr,
		Reason:  fmt.Sprintf("Closed fiscal year %d (%s) to Retained Earnings: Net $%.2f", year, entryNum, float64(netToRetainedCents)/100.0),
	})

	db.DB.Preload("Lines.ChartAccount").First(&yec, yec.ID)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"status":         "success",
		"journalEntry":   yec,
		"netClosedTotal": models.Money{Cents: netToRetainedCents},
	})
}
