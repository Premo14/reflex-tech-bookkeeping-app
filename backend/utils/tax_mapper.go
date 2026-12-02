package utils

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"gorm.io/gorm"
)

// EntityTaxLine represents one mapped tax return line across Income, COGS, or Deductions.
type EntityTaxLine struct {
	FormLine           string       `json:"formLine"`
	LineTitle          string       `json:"lineTitle"`
	AccountCodes       []string     `json:"accountCodes"`
	GrossAmount        models.Money `json:"grossAmount"`
	DeductiblePercent  float64      `json:"deductiblePercent"`
	AllowableDeduction models.Money `json:"allowableDeduction"`
	Section            string       `json:"section"` // INCOME | COGS | DEDUCTION
}

// ScheduleM1Adjustment represents a single permanent or timing Book-to-Tax reconciliation item.
type ScheduleM1Adjustment struct {
	Key         string       `json:"key"`
	Label       string       `json:"label"`
	Category    string       `json:"category"` // PERMANENT_ADDITION | TIMING_DEPRECIATION | TIMING_CASH_ACCRUAL
	Amount      models.Money `json:"amount"`   // Positive adds to taxable income, negative subtracts
	Description string       `json:"description"`
}

// ScheduleM1Bridge reconciles GAAP Accrual Book Net Income to Tax-Return Taxable Income.
type ScheduleM1Bridge struct {
	BookNetIncomeGAAP     models.Money           `json:"bookNetIncomeGaap"`
	TaxBasisGLNetIncome   models.Money           `json:"taxBasisGlNetIncome"`
	BookDepreciation      models.Money           `json:"bookDepreciation"`
	TaxDepreciation       models.Money           `json:"taxDepreciation"`
	NondeductibleMeals    models.Money           `json:"nondeductibleMeals"`
	DepreciationTiming    models.Money           `json:"depreciationTiming"`
	CashVsAccrualDelta    models.Money           `json:"cashVsAccrualDelta"`
	TotalM1Adjustments    models.Money           `json:"totalM1Adjustments"`
	EstimatedTaxableInc   models.Money           `json:"estimatedTaxableIncome"`
	ReconciliationVariance models.Money          `json:"reconciliationVariance"`
	Adjustments           []ScheduleM1Adjustment `json:"adjustments"`
}

// ScheduleLSummary holds classified Balance Sheet totals per tax books.
type ScheduleLSummary struct {
	Basis            string       `json:"basis"`
	AsOfDate         string       `json:"asOfDate"`
	TotalAssets      models.Money `json:"totalAssets"`
	TotalLiabilities models.Money `json:"totalLiabilities"`
	TotalEquity      models.Money `json:"totalEquity"`
	IsBalanced       bool         `json:"isBalanced"`
}

// EntityTaxSummaryReport is the complete non-filing multi-entity Tax Helper workpaper.
type EntityTaxSummaryReport struct {
	Year                  int               `json:"year"`
	StartDate             string            `json:"startDate"`
	EndDate               string            `json:"endDate"`
	CompanyName           string            `json:"companyName"`
	EntityType            string            `json:"entityType"` // SOLE_PROP | PARTNERSHIP | S_CORP | C_CORP
	TaxAccountingMethod   string            `json:"taxAccountingMethod"`
	FormCode              string            `json:"formCode"`
	FormTitle             string            `json:"formTitle"`
	GrossReceipts         models.Money      `json:"grossReceipts"`
	ReturnsAndAllowances  models.Money      `json:"returnsAndAllowances"`
	NetReceipts           models.Money      `json:"netReceipts"`
	CostOfGoodsSold       models.Money      `json:"costOfGoodsSold"`
	GrossProfit           models.Money      `json:"grossProfit"`
	OtherIncome           models.Money      `json:"otherIncome"`
	TotalIncome           models.Money      `json:"totalIncome"`
	TotalDeductionsGross  models.Money      `json:"totalDeductionsGross"`
	TotalDeductionsTax    models.Money      `json:"totalDeductionsTax"`
	TaxBasisOrdinaryNet   models.Money      `json:"taxBasisOrdinaryNet"`
	EstimatedQBIDeduction models.Money      `json:"estimatedQbiDeduction"`
	EstimatedTaxLiability models.Money      `json:"estimatedTaxLiability"`
	IncomeLines           []EntityTaxLine   `json:"incomeLines"`
	DeductionLines        []EntityTaxLine   `json:"deductionLines"`
	ScheduleM1            ScheduleM1Bridge  `json:"scheduleM1"`
	ScheduleL             ScheduleLSummary  `json:"scheduleL"`
}

func resolveFormMeta(entityType string) (string, string) {
	switch strings.ToUpper(strings.TrimSpace(entityType)) {
	case "LLC":
		return "Schedule C", "IRS Form 1040 Schedule C — Limited Liability Company"
	case "PARTNERSHIP":
		return "Form 1065", "IRS Form 1065 — U.S. Return of Partnership Income"
	case "S_CORP":
		return "Form 1120-S", "IRS Form 1120-S — U.S. Income Tax Return for an S Corporation"
	case "C_CORP":
		return "Form 1120", "IRS Form 1120 — U.S. Corporation Income Tax Return"
	default:
		return "Schedule C", "IRS Form 1040 Schedule C — Sole Proprietorship / Single-Member LLC"
	}
}

func mapAccountToEntityFormLine(entityType string, acc models.ChartAccount) (formLine, lineTitle string, pct float64) {
	pct = 100.0
	if acc.Code == "5090" {
		pct = 50.0
	}

	switch strings.ToUpper(strings.TrimSpace(entityType)) {
	case "PARTNERSHIP":
		switch acc.Code {
		case "4010", "4110":
			return "Line 1a", "Gross receipts or sales", pct
		case "4090":
			return "Line 1b", "Returns and allowances", pct
		case "4210", "4290":
			return "Line 7", "Other income (interest & asset gains)", pct
		case "5000":
			return "Line 2", "Cost of goods sold (Form 1125-A)", pct
		case "5020":
			return "Line 9", "Salaries and wages (other than to partners)", pct
		case "5120":
			return "Line 20", "Other deductions (1099-NEC contract labor)", pct
		case "5040":
			return "Line 11", "Repairs and maintenance", pct
		case "5010", "5015":
			return "Line 13", "Rent", pct
		case "5610":
			return "Line 14", "Taxes and licenses", pct
		case "5710":
			return "Line 15", "Interest", pct
		case "5720":
			return "Line 16c", "Depreciation (Form 4562)", pct
		case "5025":
			return "Line 19", "Employee benefit programs", pct
		default:
			return "Line 20", fmt.Sprintf("Other deductions (%s)", acc.Name), pct
		}
	case "S_CORP":
		switch acc.Code {
		case "4010", "4110":
			return "Line 1a", "Gross receipts or sales", pct
		case "4090":
			return "Line 1b", "Returns and allowances", pct
		case "4210", "4290":
			return "Line 5", "Other income (interest & asset gains)", pct
		case "5000":
			return "Line 2", "Cost of goods sold (Form 1125-A)", pct
		case "5020":
			return "Line 8", "Salaries and wages", pct
		case "5040":
			return "Line 9", "Repairs and maintenance", pct
		case "5010", "5015":
			return "Line 11", "Rents", pct
		case "5610":
			return "Line 12", "Taxes and licenses", pct
		case "5710":
			return "Line 13", "Interest", pct
		case "5720":
			return "Line 14", "Depreciation (Form 4562)", pct
		case "5310":
			return "Line 16", "Advertising", pct
		case "5025":
			return "Line 18", "Employee benefit programs", pct
		default:
			return "Line 19", fmt.Sprintf("Other deductions (%s)", acc.Name), pct
		}
	case "C_CORP":
		switch acc.Code {
		case "4010", "4110":
			return "Line 1a", "Gross receipts or sales", pct
		case "4090":
			return "Line 1b", "Returns and allowances", pct
		case "4210":
			return "Line 5", "Interest income", pct
		case "4290":
			return "Line 9", "Net gain from Form 4797", pct
		case "5000":
			return "Line 2", "Cost of goods sold (Form 1125-A)", pct
		case "5020":
			return "Line 13", "Salaries and wages", pct
		case "5040":
			return "Line 14", "Repairs and maintenance", pct
		case "5010", "5015":
			return "Line 16", "Rents", pct
		case "5610":
			return "Line 17", "Taxes and licenses", pct
		case "5710":
			return "Line 18", "Interest", pct
		case "5720":
			return "Line 20", "Depreciation (Form 4562)", pct
		case "5310":
			return "Line 22", "Advertising", pct
		case "5025":
			return "Line 24", "Employee benefit programs", pct
		default:
			return "Line 26", fmt.Sprintf("Other deductions (%s)", acc.Name), pct
		}
	default:
		// Schedule C
		switch acc.Code {
		case "4010", "4110":
			return "Line 1", "Gross receipts or sales", pct
		case "4090":
			return "Line 2", "Returns and allowances", pct
		case "4210", "4290":
			return "Line 6", "Other income", pct
		case "5000":
			return "Line 4", "Cost of goods sold", pct
		case "5310":
			return "Line 8", "Advertising", pct
		case "5510":
			return "Line 9", "Car and truck expenses", pct
		case "5810":
			return "Line 10", "Commissions and fees", pct
		case "5120":
			return "Line 11", "Contract labor", pct
		case "5720":
			return "Line 13", "Depreciation & Section 179", pct
		case "5025":
			return "Line 14", "Employee benefit programs", pct
		case "5080":
			return "Line 15", "Insurance (other than health)", pct
		case "5710":
			return "Line 16b", "Interest (other)", pct
		case "5110":
			return "Line 17", "Legal and professional services", pct
		case "5050":
			return "Line 18", "Office expense", pct
		case "5015":
			return "Line 20a", "Rent or lease (vehicles, machinery, equipment)", pct
		case "5010":
			return "Line 20b", "Rent or lease (other business property)", pct
		case "5040":
			return "Line 21", "Repairs and maintenance", pct
		case "5060":
			return "Line 22", "Supplies", pct
		case "5610":
			return "Line 23", "Taxes and licenses", pct
		case "5410":
			return "Line 24a", "Travel", pct
		case "5090":
			return "Line 24b", "Deductible meals (50%)", 50.0
		case "5030":
			return "Line 25", "Utilities", pct
		case "5020":
			return "Line 26", "Wages", pct
		case "5070":
			return "Line 30", "Business use of home", pct
		default:
			return "Line 27a", fmt.Sprintf("Other expenses (%s)", acc.Name), pct
		}
	}
}

// BuildEntityTaxSummary compiles multi-entity IRS Form 1040 Schedule C / 1065 / 1120-S / 1120
// workpapers, Schedule M-1 Book-to-Tax bridge, and Schedule L Balance Sheet directly from GL + Fixed Assets.
func BuildEntityTaxSummary(database *gorm.DB, year int, entityOverride string, taxMethodOverride string) (*EntityTaxSummaryReport, error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if year == 0 {
		year = time.Now().Year()
	}
	startDate := fmt.Sprintf("%d-01-01", year)
	endDate := fmt.Sprintf("%d-12-31", year)
	startT, _ := time.Parse("2006-01-02", startDate)
	endT := time.Date(year, 12, 31, 23, 59, 59, 0, time.UTC)

	EnsureMissingJournalEntriesSynced(database)

	settingsMap := make(map[string]string)
	var settings []models.AppSetting
	_ = database.Find(&settings).Error
	for _, s := range settings {
		settingsMap[s.Key] = s.Value
	}
	companyName := strings.TrimSpace(settingsMap["CompanyName"])
	if companyName == "" {
		companyName = "Reflex Bookkeeping Entity"
	}

	entityType := strings.ToUpper(strings.TrimSpace(entityOverride))
	if entityType == "" {
		entityType = strings.ToUpper(strings.TrimSpace(settingsMap["EntityType"]))
	}
	if entityType != "PARTNERSHIP" && entityType != "S_CORP" && entityType != "C_CORP" {
		entityType = "SOLE_PROP"
	}

	taxMethod := strings.ToUpper(strings.TrimSpace(taxMethodOverride))
	if taxMethod == "" {
		taxMethod = strings.ToUpper(strings.TrimSpace(settingsMap["TaxAccountingMethod"]))
	}
	if taxMethod != "ACCRUAL" {
		taxMethod = "CASH"
	}

	formCode, formTitle := resolveFormMeta(entityType)

	// Load COA
	var accounts []models.ChartAccount
	if err := database.Order("code ASC").Find(&accounts).Error; err != nil {
		return nil, err
	}
	accMap := make(map[uint]models.ChartAccount, len(accounts))
	for _, a := range accounts {
		accMap[a.ID] = a
	}

	queryBasisNetByAccount := func(basis string) (map[uint]int64, error) {
		scopes := []string{"BOTH", "ACCRUAL_ONLY"}
		if basis == "CASH" {
			scopes = []string{"BOTH", "CASH_ONLY"}
		}
		type row struct {
			ChartAccountID uint         `gorm:"column:chart_account_id"`
			DR             models.Money `gorm:"column:dr"`
			CR             models.Money `gorm:"column:cr"`
		}
		var rows []row
		err := database.Table("journal_lines jl").
			Select("jl.chart_account_id, COALESCE(SUM(jl.debit), 0) as dr, COALESCE(SUM(jl.credit), 0) as cr").
			Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
			Where("COALESCE(je.status, 'POSTED') NOT IN ('DRAFT', 'VOIDED') AND COALESCE(je.source_type, '') != 'YEAR_END_CLOSE'").
			Where("COALESCE(je.basis_scope, 'BOTH') IN ?", scopes).
			Where("je.entry_date >= ? AND je.entry_date <= ?", startT, endT).
			Group("jl.chart_account_id").
			Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		res := make(map[uint]int64, len(rows))
		for _, r := range rows {
			acc := accMap[r.ChartAccountID]
			if acc.Type == "REVENUE" {
				res[r.ChartAccountID] = r.CR.Cents - r.DR.Cents
			} else if acc.Type == "EXPENSE" || acc.Type == "COGS" {
				res[r.ChartAccountID] = r.DR.Cents - r.CR.Cents
			}
		}
		return res, nil
	}

	accrualNets, err := queryBasisNetByAccount("ACCRUAL")
	if err != nil {
		return nil, err
	}
	taxNets, err := queryBasisNetByAccount(taxMethod)
	if err != nil {
		return nil, err
	}

	// Compute GAAP Accrual Book Net Income + Book Depreciation + Tax Meals/Net
	var bookRevCents, bookExpCents, bookDeprCents int64
	for accID, net := range accrualNets {
		acc := accMap[accID]
		if acc.Type == "REVENUE" {
			bookRevCents += net
		} else if acc.Type == "EXPENSE" || acc.Type == "COGS" {
			bookExpCents += net
			if acc.Code == "5720" {
				bookDeprCents += net
			}
		}
	}
	bookNetIncomeCents := bookRevCents - bookExpCents

	// Compute Tax-basis Net Income prior to M-1 adjustments + grouped tax lines
	type lineAgg struct {
		FormLine string
		Title    string
		Codes    map[string]bool
		Gross    int64
		Ded      int64
		Pct      float64
		Section  string
	}
	taxAggMap := make(map[string]*lineAgg)
	var grossRecCents, retAllowCents, cogsCents, otherIncCents int64
	var taxRevTotalCents, taxExpGrossTotalCents, taxExpDedTotalCents, taxGLDeprCents, nondeductibleMealsCents int64

	for _, acc := range accounts {
		net := taxNets[acc.ID]
		if net == 0 {
			continue
		}
		if acc.Type == "REVENUE" {
			taxRevTotalCents += net
			if acc.Code == "4090" {
				retAllowCents += -net
			} else if acc.Code == "4210" || acc.Code == "4290" || acc.SubType == "OTHER_INCOME" {
				otherIncCents += net
			} else {
				grossRecCents += net
			}
			fLine, title, _ := mapAccountToEntityFormLine(entityType, acc)
			key := "INC|" + fLine + "|" + title
			agg := taxAggMap[key]
			if agg == nil {
				agg = &lineAgg{FormLine: fLine, Title: title, Codes: map[string]bool{}, Pct: 100.0, Section: "INCOME"}
				taxAggMap[key] = agg
			}
			agg.Codes[acc.Code] = true
			agg.Gross += net
			agg.Ded += net
		} else if acc.Type == "EXPENSE" || acc.Type == "COGS" {
			if acc.Code == "5000" || acc.SubType == "COGS" {
				cogsCents += net
			}
			fLine, title, pct := mapAccountToEntityFormLine(entityType, acc)
			dedCents := int64(math.Round(float64(net) * (pct / 100.0)))
			if acc.Code == "5090" {
				nondeductibleMealsCents += net - dedCents
			}
			if acc.Code == "5720" {
				taxGLDeprCents += net
			}
			taxExpGrossTotalCents += net
			taxExpDedTotalCents += dedCents

			sec := "DEDUCTION"
			if acc.Code == "5000" || acc.SubType == "COGS" {
				sec = "COGS"
			}
			key := sec + "|" + fLine + "|" + title
			agg := taxAggMap[key]
			if agg == nil {
				agg = &lineAgg{FormLine: fLine, Title: title, Codes: map[string]bool{}, Pct: pct, Section: sec}
				taxAggMap[key] = agg
			}
			agg.Codes[acc.Code] = true
			agg.Gross += net
			agg.Ded += dedCents
		}
	}

	// Query Tax vs Book Depreciation from FixedAssetDepreciationEntry for year
	var depSums struct {
		Book models.Money `gorm:"column:book_sum"`
		Tax  models.Money `gorm:"column:tax_sum"`
	}
	if database.Migrator().HasTable(&models.FixedAssetDepreciationEntry{}) {
		_ = database.Table("fixed_asset_depreciation_entries").
			Select("COALESCE(SUM(book_amount), 0) as book_sum, COALESCE(SUM(tax_amount), 0) as tax_sum").
			Where("status = 'POSTED' AND period_end_date >= ? AND period_end_date <= ?", startT, endT).
			Scan(&depSums).Error
	}
	taxDeprCents := bookDeprCents
	if depSums.Tax.Cents > 0 || depSums.Book.Cents > 0 {
		taxDeprCents = depSums.Tax.Cents
		if depSums.Book.Cents > 0 && bookDeprCents == 0 {
			bookDeprCents = depSums.Book.Cents
		}
	}
	deprTimingDelta := bookDeprCents - taxDeprCents // negative when Tax (§179/MACRS) exceeds Book SL

	taxBasisGLNetCents := taxRevTotalCents - taxExpGrossTotalCents
	bookPreDeprNet := bookNetIncomeCents + bookDeprCents
	taxPreDeprNet := taxBasisGLNetCents + taxGLDeprCents
	cashVsAccrualDelta := taxPreDeprNet - bookPreDeprNet
	totalM1Delta := nondeductibleMealsCents + deprTimingDelta + cashVsAccrualDelta
	estimatedTaxableCents := bookNetIncomeCents + totalM1Delta

	var incomeLines, deductionLines []EntityTaxLine
	for _, agg := range taxAggMap {
		codes := make([]string, 0, len(agg.Codes))
		for c := range agg.Codes {
			codes = append(codes, c)
		}
		sort.Strings(codes)
		line := EntityTaxLine{
			FormLine:           agg.FormLine,
			LineTitle:          agg.Title,
			AccountCodes:       codes,
			GrossAmount:        models.Money{Cents: agg.Gross},
			DeductiblePercent:  agg.Pct,
			AllowableDeduction: models.Money{Cents: agg.Ded},
			Section:            agg.Section,
		}
		if agg.Section == "INCOME" {
			incomeLines = append(incomeLines, line)
		} else {
			deductionLines = append(deductionLines, line)
		}
	}
	sort.Slice(incomeLines, func(i, j int) bool { return incomeLines[i].FormLine < incomeLines[j].FormLine })
	sort.Slice(deductionLines, func(i, j int) bool { return deductionLines[i].FormLine < deductionLines[j].FormLine })

	// Schedule L (Balance Sheet per Tax Basis at YYYY-12-31)
	var schedLA, schedLL, schedLE int64
	bsScopes := []string{"BOTH", "ACCRUAL_ONLY"}
	if taxMethod == "CASH" {
		bsScopes = []string{"BOTH", "CASH_ONLY"}
	}
	type bsRow struct {
		ChartAccountID uint         `gorm:"column:chart_account_id"`
		DR             models.Money `gorm:"column:dr"`
		CR             models.Money `gorm:"column:cr"`
	}
	var bsRows []bsRow
	_ = database.Table("journal_lines jl").
		Select("jl.chart_account_id, COALESCE(SUM(jl.debit), 0) as dr, COALESCE(SUM(jl.credit), 0) as cr").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Where("COALESCE(je.status, 'POSTED') NOT IN ('DRAFT', 'VOIDED') AND COALESCE(je.basis_scope, 'BOTH') IN ? AND je.entry_date <= ?", bsScopes, endT).
		Group("jl.chart_account_id").
		Scan(&bsRows).Error
	bsByAcc := make(map[uint]bsRow, len(bsRows))
	for _, r := range bsRows {
		bsByAcc[r.ChartAccountID] = r
	}
	var cumRevCents, cumExpCents int64
	for _, acc := range accounts {
		r := bsByAcc[acc.ID]
		open := acc.OpeningBalance.Cents
		switch acc.Type {
		case "ASSET":
			if acc.IsContra || acc.NormalBalance == "CREDIT" {
				schedLA -= open + (r.CR.Cents - r.DR.Cents)
			} else {
				schedLA += open + (r.DR.Cents - r.CR.Cents)
			}
		case "LIABILITY":
			schedLL += open + (r.CR.Cents - r.DR.Cents)
		case "EQUITY":
			if acc.NormalBalance == "DEBIT" || acc.Code == "3110" {
				schedLE -= open + (r.DR.Cents - r.CR.Cents)
			} else {
				schedLE += open + (r.CR.Cents - r.DR.Cents)
			}
		case "REVENUE":
			cumRevCents += r.CR.Cents - r.DR.Cents
		case "EXPENSE", "COGS":
			cumExpCents += r.DR.Cents - r.CR.Cents
		}
	}
	schedLE += cumRevCents - cumExpCents

	// Tax Helper Estimates (pass-through QBI §199A vs C-Corp 21% flat)
	var qbiCents, estTaxCents int64
	if estimatedTaxableCents > 0 {
		if entityType == "C_CORP" {
			estTaxCents = int64(math.Round(float64(estimatedTaxableCents) * 0.21))
		} else {
			qbiCents = int64(math.Round(float64(estimatedTaxableCents) * 0.20))
			if entityType == "SOLE_PROP" && estimatedTaxableCents >= 40000 {
				netSE := float64(estimatedTaxableCents) * 0.9235
				se := int64(math.Round(netSE * 0.153))
				incTax := int64(math.Round(float64(estimatedTaxableCents-se/2-qbiCents) * 0.15))
				if incTax < 0 {
					incTax = 0
				}
				estTaxCents = se + incTax
			}
		}
	}

	netRecCents := grossRecCents - retAllowCents
	grossProfitCents := netRecCents - cogsCents
	totalIncCents := grossProfitCents + otherIncCents
	taxDedTotalAdjusted := (taxExpDedTotalCents - taxGLDeprCents) + taxDeprCents
	ordinaryNet := totalIncCents - taxDedTotalAdjusted

	m1Adjustments := []ScheduleM1Adjustment{
		{
			Key:         "NONDEDUCTIBLE_MEALS",
			Label:       "50% Nondeductible Meals (IRC §274)",
			Category:    "PERMANENT_ADDITION",
			Amount:      models.Money{Cents: nondeductibleMealsCents},
			Description: "Half of business meals expensed on book P&L added back for tax.",
		},
		{
			Key:         "DEPRECIATION_BOOK_VS_TAX",
			Label:       "Book vs. Tax Depreciation (MACRS / §179)",
			Category:    "TIMING_DEPRECIATION",
			Amount:      models.Money{Cents: deprTimingDelta},
			Description: fmt.Sprintf("Book Depr ($%.2f) minus Tax Depr ($%.2f).", float64(bookDeprCents)/100.0, float64(taxDeprCents)/100.0),
		},
		{
			Key:         "CASH_ACCRUAL_TIMING",
			Label:       fmt.Sprintf("Accrual-to-%s Timing Delta", taxMethod),
			Category:    "TIMING_CASH_ACCRUAL",
			Amount:      models.Money{Cents: cashVsAccrualDelta},
			Description: "Timing difference between GAAP Accrual A/R, A/P, Prepaids & Deferred Revenue vs Tax Method.",
		},
	}

	return &EntityTaxSummaryReport{
		Year:                  year,
		StartDate:             startDate,
		EndDate:               endDate,
		CompanyName:           companyName,
		EntityType:            entityType,
		TaxAccountingMethod:   taxMethod,
		FormCode:              formCode,
		FormTitle:             formTitle,
		GrossReceipts:         models.Money{Cents: grossRecCents},
		ReturnsAndAllowances:  models.Money{Cents: retAllowCents},
		NetReceipts:           models.Money{Cents: netRecCents},
		CostOfGoodsSold:       models.Money{Cents: cogsCents},
		GrossProfit:           models.Money{Cents: grossProfitCents},
		OtherIncome:           models.Money{Cents: otherIncCents},
		TotalIncome:           models.Money{Cents: totalIncCents},
		TotalDeductionsGross:  models.Money{Cents: taxExpGrossTotalCents},
		TotalDeductionsTax:    models.Money{Cents: taxDedTotalAdjusted},
		TaxBasisOrdinaryNet:   models.Money{Cents: ordinaryNet},
		EstimatedQBIDeduction: models.Money{Cents: qbiCents},
		EstimatedTaxLiability: models.Money{Cents: estTaxCents},
		IncomeLines:           incomeLines,
		DeductionLines:        deductionLines,
		ScheduleM1: ScheduleM1Bridge{
			BookNetIncomeGAAP:      models.Money{Cents: bookNetIncomeCents},
			TaxBasisGLNetIncome:    models.Money{Cents: taxBasisGLNetCents},
			BookDepreciation:       models.Money{Cents: bookDeprCents},
			TaxDepreciation:        models.Money{Cents: taxDeprCents},
			NondeductibleMeals:     models.Money{Cents: nondeductibleMealsCents},
			DepreciationTiming:     models.Money{Cents: deprTimingDelta},
			CashVsAccrualDelta:     models.Money{Cents: cashVsAccrualDelta},
			TotalM1Adjustments:     models.Money{Cents: totalM1Delta},
			EstimatedTaxableInc:    models.Money{Cents: estimatedTaxableCents},
			ReconciliationVariance: models.Money{Cents: estimatedTaxableCents - (bookNetIncomeCents + totalM1Delta)},
			Adjustments:            m1Adjustments,
		},
		ScheduleL: ScheduleLSummary{
			Basis:            taxMethod,
			AsOfDate:         endDate,
			TotalAssets:      models.Money{Cents: schedLA},
			TotalLiabilities: models.Money{Cents: schedLL},
			TotalEquity:      models.Money{Cents: schedLE},
			IsBalanced:       schedLA == (schedLL + schedLE),
		},
	}, nil
}
