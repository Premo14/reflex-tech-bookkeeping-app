package controllers

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// PLLine represents an aggregated revenue or expense line in the Profit & Loss statement.
type PLLine struct {
	AccountID   uint         `json:"accountId,omitempty"`
	AccountCode string       `json:"accountCode"`
	AccountName string       `json:"accountName"`
	SubType     string       `json:"subType,omitempty"`
	Total       models.Money `json:"total"`
}

// ProfitLossReportData contains all compiled figures for a P&L period.
type ProfitLossReportData struct {
	StartDate              string       `json:"startDate"`
	EndDate                string       `json:"endDate"`
	Basis                  string       `json:"basis,omitempty"`
	Revenue                []PLLine     `json:"revenue"`
	TotalRevenue           models.Money `json:"totalRevenue"`
	COGS                   []PLLine     `json:"cogs,omitempty"`
	TotalCOGS              models.Money `json:"totalCogs"`
	GrossProfit            models.Money `json:"grossProfit"`
	GrossMarginPercent     float64      `json:"grossMarginPercent"`
	OperatingExpenses      []PLLine     `json:"operatingExpenses,omitempty"`
	TotalOperatingExpenses models.Money `json:"totalOperatingExpenses"`
	Expenses               []PLLine     `json:"expenses"`
	TotalExpenses          models.Money `json:"totalExpenses"`
	NetIncome              models.Money `json:"netIncome"`
	NetMarginPercent       float64      `json:"netMarginPercent"`
	CompareStartDate       string       `json:"compareStartDate,omitempty"`
	CompareEndDate         string       `json:"compareEndDate,omitempty"`
	PriorNetIncome         *models.Money `json:"priorNetIncome,omitempty"`
	NetIncomeChange        *models.Money `json:"netIncomeChange,omitempty"`
	NetIncomeChangePercent *float64      `json:"netIncomeChangePercent,omitempty"`
	TotalTax               models.Money `json:"totalTax"`
	UncategorizedTxCount   int64        `json:"uncategorizedTxCount"`
	UncategorizedExpCount  int64        `json:"uncategorizedExpCount"`
	ExcludedTxCount        int64        `json:"excludedTxCount"`
	ExcludedTxTotal        models.Money `json:"excludedTxTotal"`
	ExcludedExpCount       int64        `json:"excludedExpCount"`
	ExcludedExpTotal       models.Money `json:"excludedExpTotal"`
}

// PLRawAccountLine represents an unaggregated line scanned from GORM queries.
type PLRawAccountLine struct {
	AccountCode string       `gorm:"column:account_code"`
	AccountName string       `gorm:"column:account_name"`
	Total       models.Money `gorm:"column:total"`
}

// PLPartialDebitRemainder represents a partial allocation balance.
type PLPartialDebitRemainder struct {
	AccountCode *string      `gorm:"column:account_code"`
	AccountName *string      `gorm:"column:account_name"`
	AccountType *string      `gorm:"column:account_type"`
	Total       models.Money `gorm:"column:total"`
}

// PLBuilderInput contains all raw database inputs to be compiled by BuildProfitLossData.
type PLBuilderInput struct {
	StartDate              string
	EndDate                string
	RevenueLines           []PLRawAccountLine
	UncategorizedDeposits  models.Money
	ReceiptExpenses        []PLRawAccountLine
	DebitExpenses          []PLRawAccountLine
	UncategorizedExpenses  models.Money
	UncategorizedDebits    models.Money
	PartialDebitRemainders []PLPartialDebitRemainder
	SalesTax               models.Money
	UncategorizedTxCount   int64
	UncategorizedExpCount  int64
	ExcludedTxCount        int64
	ExcludedTxTotal        models.Money
	ExcludedExpCount       int64
	ExcludedExpTotal       models.Money
}

// BuildProfitLossData compiles raw ledger inputs into a certified GAAP Profit & Loss statement.
// It is pure and nil-DB safe, enforcing exact integer-cent arithmetic and calculating net profit margins.
func BuildProfitLossData(input PLBuilderInput) ProfitLossReportData {
	// 1. Revenue lines
	revMap := make(map[string]*PLLine)
	for _, l := range input.RevenueLines {
		if existing, ok := revMap[l.AccountCode]; ok {
			existing.Total = existing.Total.Add(l.Total)
		} else {
			revMap[l.AccountCode] = &PLLine{
				AccountCode: l.AccountCode,
				AccountName: l.AccountName,
				Total:       l.Total,
			}
		}
	}
	if input.UncategorizedDeposits.IsPositive() {
		if existing, ok := revMap["9998"]; ok {
			existing.Total = existing.Total.Add(input.UncategorizedDeposits)
		} else {
			revMap["9998"] = &PLLine{
				AccountCode: "9998",
				AccountName: "Uncategorized Income / Suspense",
				Total:       input.UncategorizedDeposits,
			}
		}
	}

	revenue := make([]PLLine, 0, len(revMap))
	for _, l := range revMap {
		revenue = append(revenue, *l)
	}
	sort.Slice(revenue, func(i, j int) bool {
		return revenue[i].AccountCode < revenue[j].AccountCode
	})

	var totalRevenue models.Money
	for _, l := range revenue {
		totalRevenue = totalRevenue.Add(l.Total)
	}

	// 2. Expense lines
	expMap := make(map[string]*PLLine)
	for _, l := range input.ReceiptExpenses {
		if existing, ok := expMap[l.AccountCode]; ok {
			existing.Total = existing.Total.Add(l.Total)
		} else {
			expMap[l.AccountCode] = &PLLine{
				AccountCode: l.AccountCode,
				AccountName: l.AccountName,
				Total:       l.Total,
			}
		}
	}
	for _, l := range input.DebitExpenses {
		if existing, ok := expMap[l.AccountCode]; ok {
			existing.Total = existing.Total.Add(l.Total)
		} else {
			expMap[l.AccountCode] = &PLLine{
				AccountCode: l.AccountCode,
				AccountName: l.AccountName,
				Total:       l.Total,
			}
		}
	}

	// Partial debit remainder handling
	var partialUncatRemainder models.Money
	for _, pl := range input.PartialDebitRemainders {
		if pl.AccountCode != nil && pl.AccountType != nil && *pl.AccountType == "EXPENSE" {
			code := *pl.AccountCode
			name := ""
			if pl.AccountName != nil {
				name = *pl.AccountName
			}
			if existing, ok := expMap[code]; ok {
				existing.Total = existing.Total.Add(pl.Total)
			} else {
				expMap[code] = &PLLine{
					AccountCode: code,
					AccountName: name,
					Total:       pl.Total,
				}
			}
		} else {
			// Any unallocated remainder without an EXPENSE category is routed to uncategorized suspense
			partialUncatRemainder = partialUncatRemainder.Add(pl.Total)
		}
	}

	totalUncatExpenses := input.UncategorizedExpenses.Add(input.UncategorizedDebits).Add(partialUncatRemainder)
	if totalUncatExpenses.IsPositive() {
		if existing, ok := expMap["9999"]; ok {
			existing.Total = existing.Total.Add(totalUncatExpenses)
		} else {
			expMap["9999"] = &PLLine{
				AccountCode: "9999",
				AccountName: "Uncategorized Expenses / Suspense",
				Total:       totalUncatExpenses,
			}
		}
	}

	expenses := make([]PLLine, 0, len(expMap))
	for _, l := range expMap {
		expenses = append(expenses, *l)
	}
	sort.Slice(expenses, func(i, j int) bool {
		return expenses[i].AccountCode < expenses[j].AccountCode
	})

	var totalExpenses models.Money
	for _, l := range expenses {
		totalExpenses = totalExpenses.Add(l.Total)
	}

	// 3. Net Income & Net Margin
	netIncome := totalRevenue.Sub(totalExpenses)
	var netMarginPercent float64
	if totalRevenue.Cents > 0 {
		margin := (float64(netIncome.Cents) / float64(totalRevenue.Cents)) * 100.0
		netMarginPercent = math.Round(margin*100) / 100
	}

	return ProfitLossReportData{
		StartDate:             input.StartDate,
		EndDate:               input.EndDate,
		Revenue:               revenue,
		TotalRevenue:          totalRevenue,
		Expenses:              expenses,
		TotalExpenses:         totalExpenses,
		NetIncome:             netIncome,
		NetMarginPercent:      netMarginPercent,
		TotalTax:              input.SalesTax,
		UncategorizedTxCount:  input.UncategorizedTxCount,
		UncategorizedExpCount: input.UncategorizedExpCount,
		ExcludedTxCount:       input.ExcludedTxCount,
		ExcludedTxTotal:       input.ExcludedTxTotal,
		ExcludedExpCount:      input.ExcludedExpCount,
		ExcludedExpTotal:      input.ExcludedExpTotal,
	}
}

// resolveAccountingBasis returns "ACCRUAL" or "CASH" based on query param `?basis=`,
// falling back to AppSetting DefaultAccountingBasis, and defaulting to "ACCRUAL".
func resolveAccountingBasis(c fiber.Ctx) string {
	b := strings.ToUpper(strings.TrimSpace(c.Query("basis")))
	if b == "CASH" || b == "ACCRUAL" {
		return b
	}
	if db.DB != nil {
		var s models.AppSetting
		if err := db.DB.Where("key = ?", "DefaultAccountingBasis").First(&s).Error; err == nil {
			sb := strings.ToUpper(strings.TrimSpace(s.Value))
			if sb == "CASH" || sb == "ACCRUAL" {
				return sb
			}
		}
	}
	return "ACCRUAL"
}

// GetProfitLoss returns a structured Profit & Loss report for a given date range.
//
// Logic:
//   - REVENUE lines: sum of BankTransaction amounts grouped by ChartAccountID
//     where ChartAccount type = REVENUE (plus any uncategorized deposits under Suspense 9998).
//   - EXPENSE lines:
//     1. sum of Expense amounts where ChartAccount type = EXPENSE.
//     2. sum of unlinked BankTransaction debits categorized under EXPENSE accounts.
//     3. uncategorized expenses, unlinked debits, and unallocated remainders grouped under Suspense (9999).
// GetProfitLoss returns a structured Profit & Loss report compiled strictly from General Ledger journal_lines.
func GetProfitLoss(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	compareStart := c.Query("compareStartDate")
	compareEnd := c.Query("compareEndDate")
	basis := resolveAccountingBasis(c)

	report, err := buildProfitLossFromGL(db.DB, startDate, endDate, basis)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to compile Profit & Loss: " + err.Error()})
	}

	if compareStart != "" || compareEnd != "" {
		if prior, pErr := buildProfitLossFromGL(db.DB, compareStart, compareEnd, basis); pErr == nil {
			report.CompareStartDate = compareStart
			report.CompareEndDate = compareEnd
			pNet := prior.NetIncome
			diff := report.NetIncome.Sub(pNet)
			report.PriorNetIncome = &pNet
			report.NetIncomeChange = &diff
			if pNet.Cents != 0 {
				pct := math.Round((float64(diff.Cents)/math.Abs(float64(pNet.Cents)))*10000.0) / 100.0
				report.NetIncomeChangePercent = &pct
			}
		}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":                 "success",
		"basis":                  basis,
		"startDate":              report.StartDate,
		"endDate":                report.EndDate,
		"revenue":                report.Revenue,
		"totalRevenue":           report.TotalRevenue,
		"cogs":                   report.COGS,
		"totalCogs":              report.TotalCOGS,
		"grossProfit":            report.GrossProfit,
		"grossMarginPercent":     report.GrossMarginPercent,
		"operatingExpenses":      report.OperatingExpenses,
		"totalOperatingExpenses": report.TotalOperatingExpenses,
		"expenses":               report.Expenses,
		"totalExpenses":          report.TotalExpenses,
		"netIncome":              report.NetIncome,
		"netMarginPercent":       report.NetMarginPercent,
		"compareStartDate":       report.CompareStartDate,
		"compareEndDate":         report.CompareEndDate,
		"priorNetIncome":         report.PriorNetIncome,
		"netIncomeChange":        report.NetIncomeChange,
		"netIncomeChangePercent": report.NetIncomeChangePercent,
		"totalTax":               report.TotalTax,
		"uncategorizedTxCount":   report.UncategorizedTxCount,
		"uncategorizedExpCount":  report.UncategorizedExpCount,
		"excludedTxCount":        report.ExcludedTxCount,
		"excludedTxTotal":        report.ExcludedTxTotal,
		"excludedExpCount":       report.ExcludedExpCount,
		"excludedExpTotal":       report.ExcludedExpTotal,
	})
}

type ScheduleCAccountDetail struct {
	AccountID   uint  `json:"accountId"`
	AccountCode string `json:"accountCode"`
	AccountName string `json:"accountName"`
	Total       models.Money  `json:"total"`
}

type ScheduleCExpenseLine struct {
	LineNumber        string                   `json:"lineNumber"`
	LineName          string                   `json:"lineName"`
	GrossAmount       models.Money                    `json:"grossAmount"`
	DeductiblePercent float64                  `json:"deductiblePercent"`
	DeductibleAmount  models.Money                    `json:"deductibleAmount"`
	Accounts          []ScheduleCAccountDetail `json:"accounts"`
}

type ScheduleCIncomeLine struct {
	LineNumber string                   `json:"lineNumber"`
	LineName   string                   `json:"lineName"`
	Amount     models.Money                    `json:"amount"`
	Accounts   []ScheduleCAccountDetail `json:"accounts"`
}

type QuarterlyTaxDeadline struct {
	Quarter   string       `json:"quarter"`   // "Q1", "Q2", "Q3", "Q4"
	Period    string       `json:"period"`    // e.g. "Jan 1 – Mar 31"
	DueDate   string       `json:"dueDate"`   // e.g. "April 15, 2026"
	AmountDue models.Money `json:"amountDue"` // Estimated quarterly payment
	IsPast    bool         `json:"isPast"`
}

type ScheduleCReportData struct {
	StartDate                  string                 `json:"startDate"`
	EndDate                    string                 `json:"endDate"`
	Year                       int                    `json:"year"`
	Basis                      string                 `json:"basis,omitempty"`
	GrossReceipts              models.Money                  `json:"grossReceipts"`
	ReturnsAndAllowances       models.Money                  `json:"returnsAndAllowances"`
	NetReceipts                models.Money                  `json:"netReceipts"`
	CostOfGoodsSold            models.Money                  `json:"costOfGoodsSold"`
	GrossProfit                models.Money                  `json:"grossProfit"`
	OtherIncome                models.Money                  `json:"otherIncome"`
	GrossIncome                models.Money                  `json:"grossIncome"`
	IncomeLines                []ScheduleCIncomeLine  `json:"incomeLines"`
	ExpenseLines               []ScheduleCExpenseLine `json:"expenseLines"`
	TotalExpensesGross         models.Money                  `json:"totalExpensesGross"`
	TotalExpensesDeductible    models.Money                  `json:"totalExpensesDeductible"`
	NondeductibleMeals         models.Money                  `json:"nondeductibleMeals"`
	NetProfitOrLoss            models.Money                  `json:"netProfitOrLoss"`
	UncategorizedExpenseAmount models.Money                  `json:"uncategorizedExpenseAmount"`
	UncategorizedIncomeAmount  models.Money                  `json:"uncategorizedIncomeAmount"`
	UncategorizedTxCount       int64                  `json:"uncategorizedTxCount"`
	UncategorizedExpCount      int64                  `json:"uncategorizedExpCount"`
	SelfEmploymentTax           models.Money           `json:"selfEmploymentTax"`
	DeductibleSelfEmploymentTax models.Money           `json:"deductibleSelfEmploymentTax"`
	EstimatedIncomeTax          models.Money           `json:"estimatedIncomeTax"`
	TotalEstimatedTax           models.Money           `json:"totalEstimatedTax"`
	EstimatedQuarterlyTax       models.Money           `json:"estimatedQuarterlyTax"`
	QuarterlyDeadlines          []QuarterlyTaxDeadline `json:"quarterlyDeadlines"`
}

var scheduleCLineOrder = map[string]int{
	"Line 1": 10, "Line 2": 20, "Line 4": 40, "Line 6": 60,
	"Line 8": 80, "Line 9": 90, "Line 10": 100, "Line 11": 110, "Line 12": 120,
	"Line 13": 130, "Line 14": 140, "Line 15": 150, "Line 16a": 160, "Line 16b": 165,
	"Line 17": 170, "Line 18": 180, "Line 19": 190, "Line 20a": 200, "Line 20b": 205,
	"Line 21": 210, "Line 22": 220, "Line 23": 230, "Line 24a": 240, "Line 24b": 245,
	"Line 25": 250, "Line 26": 260, "Line 27a": 270, "Line 30": 300, "Suspense": 999,
}

func resolveScheduleCLine(acc models.ChartAccount) (lineNum string, lineName string, dedPct float64) {
	raw := strings.TrimSpace(acc.ScheduleCLine)
	if raw == "" {
		code := acc.Code
		lower := strings.ToLower(acc.Name)

		if acc.Type == "REVENUE" {
			if code == "4090" || strings.Contains(lower, "return") || strings.Contains(lower, "refund") || strings.Contains(lower, "allowance") {
				return "Line 2", "Returns and allowances", 100.0
			}
			if code == "4210" || strings.Contains(lower, "interest") {
				return "Line 6", "Other income", 100.0
			}
			return "Line 1", "Gross receipts or sales", 100.0
		}

		// 1. Direct standard account code mapping
		switch code {
		case "5000":
			return "Line 4", "Cost of goods sold", 100.0
		case "5010":
			return "Line 20b", "Rent or lease (other business property)", 100.0
		case "5015":
			return "Line 20a", "Rent or lease (vehicles, machinery, and equipment)", 100.0
		case "5020":
			return "Line 26", "Wages", 100.0
		case "5025":
			return "Line 14", "Employee benefit programs", 100.0
		case "5030":
			return "Line 25", "Utilities", 100.0
		case "5040":
			return "Line 21", "Repairs and maintenance", 100.0
		case "5050":
			return "Line 18", "Office expense", 100.0
		case "5060":
			return "Line 22", "Supplies", 100.0
		case "5070":
			return "Line 30", "Expenses for business use of your home", 100.0
		case "5080":
			return "Line 15", "Insurance (other than health)", 100.0
		case "5090":
			return "Line 24b", "Deductible meals (50%)", 50.0
		case "5110":
			return "Line 17", "Legal and professional services", 100.0
		case "5120":
			return "Line 11", "Contract labor", 100.0
		case "5210":
			return "Line 27a", "Other expenses (Software & online services)", 100.0
		case "5310":
			return "Line 8", "Advertising", 100.0
		case "5410":
			return "Line 24a", "Travel", 100.0
		case "5510":
			return "Line 9", "Car and truck expenses", 100.0
		case "5610":
			return "Line 23", "Taxes and licenses", 100.0
		case "5710":
			return "Line 16b", "Other interest", 100.0
		case "5720":
			return "Line 13", "Depreciation and section 179 expense deduction", 100.0
		case "5810":
			return "Line 10", "Commissions and fees", 100.0
		case "5910":
			return "Line 27a", "Other expenses (Bank & merchant fees)", 100.0
		}

		// 2. Intelligent name-based fallback for custom accounts
		switch {
		case strings.Contains(lower, "home office"):
			return "Line 30", "Expenses for business use of your home", 100.0
		case strings.Contains(lower, "meal") || strings.Contains(lower, "dining") || strings.Contains(lower, "restaurant"):
			return "Line 24b", "Deductible meals (50%)", 50.0
		case strings.Contains(lower, "payroll") || strings.Contains(lower, "wage") || strings.Contains(lower, "salary"):
			return "Line 26", "Wages", 100.0
		case strings.Contains(lower, "equipment rent") || strings.Contains(lower, "equipment lease") || strings.Contains(lower, "machinery rent") || strings.Contains(lower, "vehicle lease"):
			return "Line 20a", "Rent or lease (vehicles, machinery, and equipment)", 100.0
		case strings.Contains(lower, "rent") || strings.Contains(lower, "lease"):
			return "Line 20b", "Rent or lease (other business property)", 100.0
		case strings.Contains(lower, "benefit") || strings.Contains(lower, "pension") || strings.Contains(lower, "health insurance"):
			return "Line 14", "Employee benefit programs", 100.0
		case strings.Contains(lower, "insur"):
			return "Line 15", "Insurance (other than health)", 100.0
		case strings.Contains(lower, "cost of goods") || strings.Contains(lower, "cogs"):
			return "Line 4", "Cost of goods sold", 100.0
		case strings.Contains(lower, "contractor") || strings.Contains(lower, "subcontract") || strings.Contains(lower, "freelance") || strings.Contains(lower, "contract labor"):
			return "Line 11", "Contract labor", 100.0
		case strings.Contains(lower, "profession") || strings.Contains(lower, "legal") || strings.Contains(lower, "accounting") || strings.Contains(lower, "lawyer") || strings.Contains(lower, "attorney"):
			return "Line 17", "Legal and professional services", 100.0
		case strings.HasPrefix(code, "57") || strings.Contains(lower, "depreciation") || strings.Contains(lower, "amortization") || strings.Contains(lower, "sec 179") || strings.Contains(lower, "section 179"):
			return "Line 13", "Depreciation and section 179 expense deduction", 100.0
		case strings.Contains(lower, "interest") || strings.Contains(lower, "finance charge"):
			return "Line 16b", "Other interest", 100.0
		case strings.Contains(lower, "commission") || strings.Contains(lower, "processing fee") || strings.Contains(lower, "merchant fee"):
			return "Line 10", "Commissions and fees", 100.0
		case strings.Contains(lower, "bank fee") || strings.Contains(lower, "wire fee") || strings.Contains(lower, "atm fee"):
			return "Line 27a", "Other expenses (Bank & merchant fees)", 100.0
		case strings.Contains(lower, "software") || strings.Contains(lower, "subscription") || strings.Contains(lower, "saas") || strings.Contains(lower, "cloud"):
			return "Line 27a", "Other expenses (Software & online services)", 100.0
		case strings.Contains(lower, "office"):
			return "Line 18", "Office expense", 100.0
		case strings.Contains(lower, "suppl") || strings.Contains(lower, "material"):
			return "Line 22", "Supplies", 100.0
		case strings.Contains(lower, "repair") || strings.Contains(lower, "maintenance"):
			return "Line 21", "Repairs and maintenance", 100.0
		case strings.Contains(lower, "advertis") || strings.Contains(lower, "market") || strings.Contains(lower, "promotion"):
			return "Line 8", "Advertising", 100.0
		case strings.Contains(lower, "travel") || strings.Contains(lower, "flight") || strings.Contains(lower, "hotel") || strings.Contains(lower, "lodging"):
			return "Line 24a", "Travel", 100.0
		case strings.HasPrefix(code, "55") || strings.Contains(lower, "vehicle") || strings.Contains(lower, "truck") || strings.Contains(lower, "mileage") || strings.Contains(lower, "parking") || strings.Contains(lower, "toll") || strings.Contains(lower, "gasoline") || strings.Contains(lower, "fuel") || strings.Contains(lower, "auto repair") || strings.Contains(lower, "auto service") || strings.Contains(lower, "car rental"):
			return "Line 9", "Car and truck expenses", 100.0
		case strings.HasPrefix(code, "56") || strings.Contains(lower, "tax") || strings.Contains(lower, "license") || strings.Contains(lower, "permit") || strings.Contains(lower, "registration"):
			return "Line 23", "Taxes and licenses", 100.0
		case strings.Contains(lower, "utilit") || strings.Contains(lower, "electric") || strings.Contains(lower, "water") || strings.Contains(lower, "internet"):
			return "Line 25", "Utilities", 100.0
		default:
			return "Line 27a", "Other expenses", 100.0
		}
	}

	parts := strings.SplitN(raw, "-", 2)
	lineNum = strings.TrimSpace(parts[0])
	if len(parts) > 1 {
		lineName = strings.TrimSpace(parts[1])
	} else {
		lineName = lineNum
	}

	dedPct = 100.0
	if strings.Contains(strings.ToLower(lineNum), "24b") || strings.Contains(strings.ToLower(lineName), "50%") {
		dedPct = 50.0
	}
	return lineNum, lineName, dedPct
}

// scheduleCIncomeTreatmentForLine maps only valid Schedule C income lines.
// Exact matching prevents labels such as "Line 21" from being interpreted as
// returns and allowances merely because they contain the digit 2.
func scheduleCIncomeTreatmentForLine(lineNum string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(lineNum))
	normalized = strings.TrimPrefix(normalized, "line ")
	switch normalized {
	case "1":
		return "gross_receipts", true
	case "2":
		return "returns_and_allowances", true
	case "4":
		return "cost_of_goods_sold", true
	case "6":
		return "other_income", true
	default:
		return "", false
	}
}

// addScheduleCIncomeAccountLine appends an account's exact Money total into a Schedule C Part I income line bucket.
func addScheduleCIncomeAccountLine(lineMap map[string]*ScheduleCIncomeLine, lineNum, lineName string, acc models.ChartAccount, amt models.Money) {
	key := lineNum + " - " + lineName
	if _, exists := lineMap[key]; !exists {
		lineMap[key] = &ScheduleCIncomeLine{
			LineNumber: lineNum,
			LineName:   lineName,
			Amount:     models.NewMoney(0),
			Accounts:   []ScheduleCAccountDetail{},
		}
	}
	lineMap[key].Amount = lineMap[key].Amount.Add(amt)
	lineMap[key].Accounts = append(lineMap[key].Accounts, ScheduleCAccountDetail{
		AccountID:   acc.ID,
		AccountCode: acc.Code,
		AccountName: acc.Name,
		Total:       amt,
	})
}

// BuildScheduleCData compiles the IRS Schedule C tax numbers for a given period using exact integer-cent Money arithmetic.
func BuildScheduleCData(startDate, endDate string, year int) (*ScheduleCReportData, error) {
	if db.DB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if year == 0 && startDate != "" {
		if t, err := parseDateFlexible(startDate); err == nil {
			year = t.Year()
		}
	}
	if year == 0 {
		year = time.Now().Year()
	}
	if startDate == "" && endDate == "" {
		startDate = fmt.Sprintf("%d-01-01", year)
		endDate = fmt.Sprintf("%d-12-31", year)
	}

	// Fetch all chart accounts into memory map
	var allAccounts []models.ChartAccount
	if err := db.DB.Find(&allAccounts).Error; err != nil {
		return nil, err
	}
	accMap := make(map[uint]models.ChartAccount)
	for _, a := range allAccounts {
		accMap[a.ID] = a
	}

	type rawAccSum struct {
		AccountID uint         `gorm:"column:account_id"`
		Total     models.Money `gorm:"column:total"`
	}

	// --- 1. REVENUE ---
	var revSums []rawAccSum
	revQ := db.DB.Table("bank_transactions bt").
		Select("ca.id as account_id, COALESCE(SUM(bt.amount), 0) as total").
		Joins("JOIN chart_accounts ca ON ca.id = bt.category_account_id").
		Where("ca.type = ?", "REVENUE").
		Where(inBooksClauseBT).
		Group("ca.id")
	revQ = ApplyDateRange(revQ, "bt.date", startDate, endDate)
	if err := revQ.Scan(&revSums).Error; err != nil {
		return nil, err
	}

	// Uncategorized deposits
	type amtResult struct {
		Total models.Money `gorm:"column:total"`
	}
	var uncatDeposits amtResult
	uncatDepQ := db.DB.Table("bank_transactions bt").
		Select("COALESCE(SUM(bt.amount), 0) as total").
		Joins("LEFT JOIN chart_accounts bank_ca ON bank_ca.id = bt.chart_account_id").
		Where("bt.amount > 0").
		Where("bt.category_account_id IS NULL").
		Where("COALESCE(bank_ca.type, '') != ?", "LIABILITY").
		Where(inBooksClauseBT)
	uncatDepQ = ApplyDateRange(uncatDepQ, "bt.date", startDate, endDate)
	if err := uncatDepQ.Scan(&uncatDeposits).Error; err != nil {
		return nil, err
	}

	// --- 2. EXPENSES ---
	expByAccount := make(map[uint]models.Money)

	// 2a. Confirmed Expenses (line-item aware when expense_line_items exist)
	var expReceiptSums []rawAccSum
	var uncatExpTotal amtResult
	hasLineItems := db.DB.Migrator().HasTable(&models.ExpenseLineItem{})
	if hasLineItems {
		var lineSums []rawAccSum
		lineQ := db.DB.Table("expense_line_items eli").
			Select("ca.id as account_id, COALESCE(SUM(CASE WHEN e.is_refund THEN -eli.total_line_amount ELSE eli.total_line_amount END), 0) as total").
			Joins("JOIN expenses e ON e.id = eli.expense_id").
			Joins("JOIN chart_accounts ca ON ca.id = eli.chart_account_id").
			Where("ca.type = ?", "EXPENSE").
			Where("eli.is_personal = ?", false).
			Where(inBooksClauseExpAS).
			Where("(" + isCashClauseExpAS + " OR e.review_status = 'WARNINGS_IGNORED' OR e.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))").
			Group("ca.id")
		lineQ = ApplyDateRange(lineQ, "e.timestamp", startDate, endDate)
		if err := lineQ.Scan(&lineSums).Error; err != nil {
			return nil, err
		}
		for _, s := range lineSums {
			expByAccount[s.AccountID] = expByAccount[s.AccountID].Add(s.Total)
		}

		hdrQ := db.DB.Table("expenses e").
			Select("ca.id as account_id, COALESCE(SUM(CASE WHEN e.is_refund THEN -e.amount ELSE e.amount END), 0) as total").
			Joins("JOIN chart_accounts ca ON ca.id = e.chart_account_id").
			Where("ca.type = ?", "EXPENSE").
			Where("e.id NOT IN (SELECT DISTINCT expense_id FROM expense_line_items)").
			Where(inBooksClauseExpAS).
			Where("(" + isCashClauseExpAS + " OR e.review_status = 'WARNINGS_IGNORED' OR e.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))").
			Group("ca.id")
		hdrQ = ApplyDateRange(hdrQ, "e.timestamp", startDate, endDate)
		if err := hdrQ.Scan(&expReceiptSums).Error; err != nil {
			return nil, err
		}
		for _, s := range expReceiptSums {
			expByAccount[s.AccountID] = expByAccount[s.AccountID].Add(s.Total)
		}

		var uncatLine, uncatHdr amtResult
		ulQ := db.DB.Table("expense_line_items eli").
			Select("COALESCE(SUM(CASE WHEN e.is_refund THEN -eli.total_line_amount ELSE eli.total_line_amount END), 0) as total").
			Joins("JOIN expenses e ON e.id = eli.expense_id").
			Where("eli.chart_account_id IS NULL AND eli.is_personal = ?", false).
			Where(inBooksClauseExpAS).
			Where("(" + isCashClauseExpAS + " OR e.review_status = 'WARNINGS_IGNORED' OR e.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))")
		ulQ = ApplyDateRange(ulQ, "e.timestamp", startDate, endDate)
		_ = ulQ.Scan(&uncatLine)

		uhQ := db.DB.Table("expenses e").
			Select("COALESCE(SUM(CASE WHEN e.is_refund THEN -e.amount ELSE e.amount END), 0) as total").
			Where("e.chart_account_id IS NULL AND e.id NOT IN (SELECT DISTINCT expense_id FROM expense_line_items)").
			Where(inBooksClauseExpAS).
			Where("(" + isCashClauseExpAS + " OR e.review_status = 'WARNINGS_IGNORED' OR e.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))")
		uhQ = ApplyDateRange(uhQ, "e.timestamp", startDate, endDate)
		_ = uhQ.Scan(&uncatHdr)
		uncatExpTotal.Total = uncatLine.Total.Add(uncatHdr.Total)
	} else {
		expQ := db.DB.Table("expenses e").
			Select("ca.id as account_id, COALESCE(SUM(e.amount), 0) as total").
			Joins("JOIN chart_accounts ca ON ca.id = e.chart_account_id").
			Where("ca.type = ?", "EXPENSE").
			Where(inBooksClauseExpAS).
			Where("(" + isCashClauseExpAS + " OR e.review_status = 'WARNINGS_IGNORED' OR e.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))").
			Group("ca.id")
		expQ = ApplyDateRange(expQ, "e.timestamp", startDate, endDate)
		if err := expQ.Scan(&expReceiptSums).Error; err != nil {
			return nil, err
		}
		for _, s := range expReceiptSums {
			expByAccount[s.AccountID] = expByAccount[s.AccountID].Add(s.Total)
		}

		ueQ := db.DB.Model(&models.Expense{}).
			Select("COALESCE(SUM(amount), 0) as total").
			Where("chart_account_id IS NULL").
			Where(inBooksClause).
			Where("(" + isCashClause + " OR review_status = 'WARNINGS_IGNORED' OR id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))")
		ueQ = ApplyDateRange(ueQ, "timestamp", startDate, endDate)
		_ = ueQ.Scan(&uncatExpTotal)
	}

	// 2b. Unlinked bank debits categorized under EXPENSE
	var debitSums []rawAccSum
	debitQ := db.DB.Table("bank_transactions bt").
		Select("ca.id as account_id, COALESCE(SUM(-bt.amount), 0) as total").
		Joins("JOIN chart_accounts ca ON ca.id = bt.category_account_id").
		Where("ca.type = ?", "EXPENSE").
		Where("bt.id NOT IN (SELECT bank_transaction_id FROM expense_bank_transactions WHERE status = 'confirmed')").
		Where(inBooksClauseBT).
		Group("ca.id")
	debitQ = ApplyDateRange(debitQ, "bt.date", startDate, endDate)
	if err := debitQ.Scan(&debitSums).Error; err != nil {
		return nil, err
	}
	for _, s := range debitSums {
		expByAccount[s.AccountID] = expByAccount[s.AccountID].Add(s.Total)
	}

	// 2c. Uncategorized unlinked debits & partial debit remainders

	var uncatDebitTotal amtResult
	udQ := db.DB.Model(&models.BankTransaction{}).
		Select("COALESCE(SUM(ABS(amount)), 0) as total").
		Where("amount < 0").
		Where("category_account_id IS NULL").
		Where("id NOT IN (SELECT bank_transaction_id FROM expense_bank_transactions WHERE status = 'confirmed')").
		Where(inBooksClause)
	udQ = ApplyDateRange(udQ, "date", startDate, endDate)
	_ = udQ.Scan(&uncatDebitTotal)

	type schedCPartialRow struct {
		AccountID   *uint        `gorm:"column:account_id"`
		AccountType *string      `gorm:"column:account_type"`
		Total       models.Money `gorm:"column:total"`
	}
	var partialRows []schedCPartialRow
	partQ := db.DB.Table("bank_transactions bt").
		Select("ca.id as account_id, ca.type as account_type, COALESCE(SUM(ABS(bt.amount) - sub.allocated), 0) as total").
		Joins("JOIN (SELECT bank_transaction_id, SUM(e.amount) as allocated FROM expense_bank_transactions ebt JOIN expenses e ON e.id = ebt.expense_id WHERE ebt.status = 'confirmed' AND e.deleted_at IS NULL GROUP BY bank_transaction_id) sub ON sub.bank_transaction_id = bt.id").
		Joins("LEFT JOIN chart_accounts ca ON ca.id = bt.category_account_id").
		Where("bt.amount < 0").
		Where("bt.allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL')").
		Where("ABS(bt.amount) > sub.allocated").
		Where(inBooksClauseBT).
		Group("ca.id, ca.type")
	partQ = ApplyDateRange(partQ, "bt.date", startDate, endDate)
	_ = partQ.Scan(&partialRows)

	var partialUncatRemainder models.Money
	for _, pr := range partialRows {
		if pr.AccountID != nil && pr.AccountType != nil && *pr.AccountType == "EXPENSE" {
			expByAccount[*pr.AccountID] = expByAccount[*pr.AccountID].Add(pr.Total)
		} else {
			partialUncatRemainder = partialUncatRemainder.Add(pr.Total)
		}
	}

	totalUncatExp := uncatExpTotal.Total.Add(uncatDebitTotal.Total).Add(partialUncatRemainder)

	// Aggregate into Income Lines
	var grossReceipts models.Money
	var returnsAndAllowances models.Money
	var cogs models.Money
	var otherIncome models.Money
	incomeLineMap := make(map[string]*ScheduleCIncomeLine)

	for _, s := range revSums {
		acc, ok := accMap[s.AccountID]
		if !ok {
			continue
		}
		lineNum, lineName, _ := resolveScheduleCLine(acc)
		treatment, ok := scheduleCIncomeTreatmentForLine(lineNum)
		if !ok {
			return nil, fmt.Errorf("revenue account %q is mapped to unsupported Schedule C income line %q; choose Line 1, 2, 4, or 6", acc.Name, lineNum)
		}
		amt := s.Total
		// Returns & Allowances (Line 2) and COGS (Line 4) are contra-revenue debits (negative in bank_transactions)
		// that are subtracted in Part I (Line 3 = Line 1 - Line 2; Line 5 = Line 3 - Line 4), so store their magnitude as positive.
		if treatment == "returns_and_allowances" || treatment == "cost_of_goods_sold" {
			amt = s.Total.Abs()
		}
		addScheduleCIncomeAccountLine(incomeLineMap, lineNum, lineName, acc, amt)

		switch treatment {
		case "gross_receipts":
			grossReceipts = grossReceipts.Add(amt)
		case "returns_and_allowances":
			returnsAndAllowances = returnsAndAllowances.Add(amt)
		case "cost_of_goods_sold":
			cogs = cogs.Add(amt)
		case "other_income":
			otherIncome = otherIncome.Add(amt)
		}
	}

	if uncatDeposits.Total.IsPositive() {
		key := "Suspense - Uncategorized Income"
		incomeLineMap[key] = &ScheduleCIncomeLine{
			LineNumber: "Suspense",
			LineName:   "Uncategorized Income",
			Amount:     uncatDeposits.Total,
			Accounts: []ScheduleCAccountDetail{
				{AccountID: 0, AccountCode: "9998", AccountName: "Uncategorized Income / Suspense", Total: uncatDeposits.Total},
			},
		}
		otherIncome = otherIncome.Add(uncatDeposits.Total)
	}

	// Aggregate Expenses into Schedule C Expense Lines
	expenseLineMap := make(map[string]*ScheduleCExpenseLine)

	for accID, total := range expByAccount {
		acc, ok := accMap[accID]
		if !ok || total.Cents == 0 {
			continue
		}
		lineNum, lineName, dedPct := resolveScheduleCLine(acc)

		// Line 4 (Cost of Goods Sold) and Line 2 (Returns & Allowances) belong in Part I (Gross Income)
		if lineNum == "Line 4" {
			cogs = cogs.Add(total)
			addScheduleCIncomeAccountLine(incomeLineMap, lineNum, lineName, acc, total)
			continue
		}
		if lineNum == "Line 2" {
			returnsAndAllowances = returnsAndAllowances.Add(total)
			addScheduleCIncomeAccountLine(incomeLineMap, lineNum, lineName, acc, total)
			continue
		}

		key := lineNum + " - " + lineName
		if _, exists := expenseLineMap[key]; !exists {
			expenseLineMap[key] = &ScheduleCExpenseLine{
				LineNumber:        lineNum,
				LineName:          lineName,
				GrossAmount:       models.NewMoney(0),
				DeductiblePercent: dedPct,
				DeductibleAmount:  models.NewMoney(0),
				Accounts:          []ScheduleCAccountDetail{},
			}
		}
		line := expenseLineMap[key]
		line.GrossAmount = line.GrossAmount.Add(total)
		line.Accounts = append(line.Accounts, ScheduleCAccountDetail{
			AccountID:   acc.ID,
			AccountCode: acc.Code,
			AccountName: acc.Name,
			Total:       total,
		})
	}

	incomeLines := make([]ScheduleCIncomeLine, 0, len(incomeLineMap))
	for _, l := range incomeLineMap {
		sort.Slice(l.Accounts, func(i, j int) bool {
			return l.Accounts[i].AccountCode < l.Accounts[j].AccountCode
		})
		incomeLines = append(incomeLines, *l)
	}
	sort.Slice(incomeLines, func(i, j int) bool {
		orderI := scheduleCLineOrder[incomeLines[i].LineNumber]
		if orderI == 0 {
			orderI = 500
		}
		orderJ := scheduleCLineOrder[incomeLines[j].LineNumber]
		if orderJ == 0 {
			orderJ = 500
		}
		if orderI != orderJ {
			return orderI < orderJ
		}
		return incomeLines[i].LineName < incomeLines[j].LineName
	})

	netReceipts := grossReceipts.Sub(returnsAndAllowances)
	grossProfit := netReceipts.Sub(cogs)
	grossIncome := grossProfit.Add(otherIncome)

	if totalUncatExp.IsPositive() {
		key := "Suspense - Uncategorized Expenses"
		expenseLineMap[key] = &ScheduleCExpenseLine{
			LineNumber:        "Suspense",
			LineName:          "Uncategorized Expenses (Suspense 9999)",
			GrossAmount:       totalUncatExp,
			DeductiblePercent: 100.0,
			DeductibleAmount:  totalUncatExp,
			Accounts: []ScheduleCAccountDetail{
				{AccountID: 0, AccountCode: "9999", AccountName: "Uncategorized Expenses / Suspense", Total: totalUncatExp},
			},
		}
	}

	expenseLines := make([]ScheduleCExpenseLine, 0, len(expenseLineMap))
	var totalGrossExp models.Money
	var totalDedExp models.Money
	var nondeductibleMeals models.Money

	for _, l := range expenseLineMap {
		l.DeductibleAmount = l.GrossAmount.PercentOf(l.DeductiblePercent)
		totalGrossExp = totalGrossExp.Add(l.GrossAmount)
		totalDedExp = totalDedExp.Add(l.DeductibleAmount)

		if l.DeductiblePercent < 100.0 {
			nondeductibleMeals = nondeductibleMeals.Add(l.GrossAmount.Sub(l.DeductibleAmount))
		}

		sort.Slice(l.Accounts, func(i, j int) bool {
			return l.Accounts[i].AccountCode < l.Accounts[j].AccountCode
		})
		expenseLines = append(expenseLines, *l)
	}

	sort.Slice(expenseLines, func(i, j int) bool {
		orderI := scheduleCLineOrder[expenseLines[i].LineNumber]
		if orderI == 0 {
			orderI = 500
		}
		orderJ := scheduleCLineOrder[expenseLines[j].LineNumber]
		if orderJ == 0 {
			orderJ = 500
		}
		if orderI != orderJ {
			return orderI < orderJ
		}
		return expenseLines[i].LineName < expenseLines[j].LineName
	})

	netProfitOrLoss := grossIncome.Sub(totalDedExp)

	// Count uncategorized items
	var uncategorizedTxCount int64
	uncatTxQ := db.DB.Model(&models.BankTransaction{}).
		Where(inBooksClause).
		Where("amount != 0").
		Where("category_account_id IS NULL").
		Where("(id NOT IN (SELECT bank_transaction_id FROM expense_bank_transactions WHERE status = 'confirmed') OR (amount < 0 AND allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL')))").
		Where("NOT (amount > 0 AND chart_account_id IN (SELECT id FROM chart_accounts WHERE type = 'LIABILITY'))")
	uncatTxQ = ApplyDateRange(uncatTxQ, "date", startDate, endDate)
	uncatTxQ.Count(&uncategorizedTxCount)

	var uncategorizedExpCount int64
	uncatExpQ := db.DB.Model(&models.Expense{}).
		Where(inBooksClause).
		Where("chart_account_id IS NULL").
		Where("(" + isCashClause + " OR review_status = 'WARNINGS_IGNORED' OR id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))")
	uncatExpQ = ApplyDateRange(uncatExpQ, "timestamp", startDate, endDate)
	uncatExpQ.Count(&uncategorizedExpCount)

	// IRS Self-Employment Tax (Schedule SE) & Form 1040-ES Quarterly Estimates in exact integer cents.
	// Net profit is subject to SE tax if >= $400 (40000 cents).
	// Net SE earnings = 92.35% of Net Profit (Line 31).
	// SE tax rate = 15.3% (12.4% Social Security up to $176,100 cap + 2.9% Medicare with no cap).
	// 50% of SE tax is deductible above-the-line on Form 1040 Schedule 1 (Line 15).
	var seTax, dedSETax, estIncomeTax, totalEstTax, qtrTax models.Money

	if netProfitOrLoss.Cents >= 40000 {
		netSEEarnings := netProfitOrLoss.PercentOf(92.35)
		ssCap := models.Money{Cents: 17610000}
		ssEarnings := netSEEarnings
		if ssEarnings.GreaterThan(ssCap) {
			ssEarnings = ssCap
		}
		seTax = ssEarnings.PercentOf(12.4).Add(netSEEarnings.PercentOf(2.9))
		dedSETax = seTax.PercentOf(50.0)

		taxableIncomeEstimate := netProfitOrLoss.Sub(dedSETax)
		if taxableIncomeEstimate.IsPositive() {
			estIncomeTax = taxableIncomeEstimate.PercentOf(15.0)
		}

		totalEstTax = seTax.Add(estIncomeTax)
		qtrTax = models.Money{Cents: int64(math.Round(float64(totalEstTax.Cents) / 4.0))}
	}

	deadlines := []QuarterlyTaxDeadline{
		{
			Quarter:   "Q1",
			Period:    "Jan 1 – Mar 31",
			DueDate:   fmt.Sprintf("April 15, %d", year),
			AmountDue: qtrTax,
			IsPast:    time.Now().After(time.Date(year, time.April, 15, 23, 59, 59, 0, time.Local)),
		},
		{
			Quarter:   "Q2",
			Period:    "Apr 1 – May 31",
			DueDate:   fmt.Sprintf("June 15, %d", year),
			AmountDue: qtrTax,
			IsPast:    time.Now().After(time.Date(year, time.June, 15, 23, 59, 59, 0, time.Local)),
		},
		{
			Quarter:   "Q3",
			Period:    "Jun 1 – Aug 31",
			DueDate:   fmt.Sprintf("September 15, %d", year),
			AmountDue: qtrTax,
			IsPast:    time.Now().After(time.Date(year, time.September, 15, 23, 59, 59, 0, time.Local)),
		},
		{
			Quarter:   "Q4",
			Period:    "Sep 1 – Dec 31",
			DueDate:   fmt.Sprintf("January 15, %d", year+1),
			AmountDue: qtrTax,
			IsPast:    time.Now().After(time.Date(year+1, time.January, 15, 23, 59, 59, 0, time.Local)),
		},
	}

	return &ScheduleCReportData{
		StartDate:                   startDate,
		EndDate:                     endDate,
		Year:                        year,
		Basis:                       "CASH",
		GrossReceipts:               grossReceipts,
		ReturnsAndAllowances:        returnsAndAllowances,
		NetReceipts:                 netReceipts,
		CostOfGoodsSold:             cogs,
		GrossProfit:                 grossProfit,
		OtherIncome:                 otherIncome,
		GrossIncome:                 grossIncome,
		IncomeLines:                 incomeLines,
		ExpenseLines:                expenseLines,
		TotalExpensesGross:          totalGrossExp,
		TotalExpensesDeductible:     totalDedExp,
		NondeductibleMeals:          nondeductibleMeals,
		NetProfitOrLoss:             netProfitOrLoss,
		UncategorizedExpenseAmount:  totalUncatExp,
		UncategorizedIncomeAmount:   uncatDeposits.Total,
		UncategorizedTxCount:        uncategorizedTxCount,
		UncategorizedExpCount:       uncategorizedExpCount,
		SelfEmploymentTax:           seTax,
		DeductibleSelfEmploymentTax: dedSETax,
		EstimatedIncomeTax:          estIncomeTax,
		TotalEstimatedTax:           totalEstTax,
		EstimatedQuarterlyTax:       qtrTax,
		QuarterlyDeadlines:          deadlines,
	}, nil
}

// GetScheduleCReport returns structured IRS Form 1040 Schedule C calculations.
func GetScheduleCReport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	yearStr := c.Query("year")

	var year int
	if yearStr != "" {
		if y, err := strconv.Atoi(yearStr); err == nil {
			year = y
		}
	}

	data, err := BuildScheduleCData(startDate, endDate, year)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to compile Schedule C tax report: " + err.Error(),
		})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": data,
	})
}

// GetEntityTaxSummary returns multi-entity IRS tax workpapers (Schedule C / 1065 / 1120-S / 1120),
// Schedule M-1 Book-to-Tax reconciliation, and Schedule L Balance Sheet.
func GetEntityTaxSummary(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var year int
	if ys := strings.TrimSpace(c.Query("year")); ys != "" {
		if y, err := strconv.Atoi(ys); err == nil {
			year = y
		}
	}
	if year == 0 {
		year = time.Now().Year()
	}
	entityType := strings.TrimSpace(c.Query("entityType"))
	taxMethod := strings.TrimSpace(c.Query("taxMethod"))

	report, err := utils.BuildEntityTaxSummary(db.DB, year, entityType, taxMethod)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to compile multi-entity tax summary: " + err.Error(),
		})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}

// -------------------------------------------------------------
// Additional Standard Reports for Single-Entry & Solopreneurs
// -------------------------------------------------------------

var (
	prefixRegex   = regexp.MustCompile(`(?i)^(withdrawal\s+(instant\s+issue|debit|ach|pos)?\s*#?\d*|deposit\s+(mobile|atm|ach|branch)?\s*#?\d*|debit\s+card\s+(purchase|recurring)?\s*|pos\s+(purchase|debit)?\s*|checkcard\s*|recurring\s+payment\s*|ach\s+(debit|credit|payment|transfer)\s*|online\s+(banking\s+)?transfer\s*(to|from)?\s*)`)
	terminalRegex = regexp.MustCompile(`\b\d{10,}\s*\d*\b`)
	dateRegex     = regexp.MustCompile(`(?i)\bdate\s+\d{1,2}/\d{1,2}(/\d{2,4})?\b`)
	storeRegex    = regexp.MustCompile(`(?i)(#\s*\d+|\bstore\s*#?\s*\d+)`)
	spaceRegex    = regexp.MustCompile(`\s{2,}`)
)

func cleanVendorDescription(s string) string {
	cleaned := strings.TrimSpace(s)
	if cleaned == "" {
		return "Unknown Vendor"
	}
	cleaned = prefixRegex.ReplaceAllString(cleaned, "")
	cleaned = terminalRegex.ReplaceAllString(cleaned, "")
	cleaned = dateRegex.ReplaceAllString(cleaned, "")
	cleaned = storeRegex.ReplaceAllString(cleaned, "")
	cleaned = spaceRegex.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return strings.TrimSpace(s)
	}
	return cleaned
}

// CashFlowPeriod holds monthly cash metrics
type CashFlowPeriod struct {
	Period           string `json:"period"`           // e.g. "2026-08"
	PeriodLabel      string `json:"periodLabel"`      // e.g. "Aug 2026"
	CashIn           models.Money  `json:"cashIn"`           // Total deposits (amount > 0)
	CashOut          models.Money  `json:"cashOut"`          // Total debits (amount < 0)
	NetCashFlow      models.Money  `json:"netCashFlow"`      // CashIn - CashOut
	RunningCashTotal models.Money  `json:"runningCashTotal"` // Cumulative net cash flow
	InflowCount      int64  `json:"inflowCount"`
	OutflowCount     int64  `json:"outflowCount"`
}

type CashFlowComparison struct {
	StartDate         string       `json:"startDate"`
	EndDate           string       `json:"endDate"`
	OperatingCashFlow models.Money `json:"operatingCashFlow"`
	InvestingCashFlow models.Money `json:"investingCashFlow"`
	FinancingCashFlow models.Money `json:"financingCashFlow"`
	NetCashChange     models.Money `json:"netCashChange"`
	EndingCash        models.Money `json:"endingCash"`
}

type CashFlowReportData struct {
	StartDate          string                     `json:"startDate"`
	EndDate            string                     `json:"endDate"`
	Basis              string                     `json:"basis,omitempty"`
	BeginningCash      models.Money               `json:"beginningCash"`
	EndingCash         models.Money               `json:"endingCash"`
	OperatingCashFlow  models.Money               `json:"operatingCashFlow"`
	InvestingCashFlow  models.Money               `json:"investingCashFlow"`
	FinancingCashFlow  models.Money               `json:"financingCashFlow"`
	TotalCashIn        models.Money               `json:"totalCashIn"`
	TotalCashOut       models.Money               `json:"totalCashOut"`
	NetCashFlow        models.Money               `json:"netCashFlow"`
	AvgMonthlyInflow   models.Money               `json:"avgMonthlyInflow"`
	AvgMonthlyOutflow  models.Money               `json:"avgMonthlyOutflow"`
	SavingsRatePercent float64                    `json:"savingsRatePercent"`
	Periods            []CashFlowPeriod           `json:"periods"`
	IndirectCashFlow   *IndirectCashFlowStatement `json:"indirectCashFlow,omitempty"`
	Comparison         *CashFlowComparison        `json:"comparison,omitempty"`
}

type CashFlowRawTx struct {
	Date   time.Time
	Amount models.Money
}

type CashFlowBuilderInput struct {
	StartDate    string
	EndDate      string
	Transactions []CashFlowRawTx
}

// BuildCashFlowData compiles monthly cash inflows vs outflows and liquidity trends using exact integer cents.
func BuildCashFlowData(input CashFlowBuilderInput) CashFlowReportData {
	monthMap := make(map[string]*CashFlowPeriod)
	var monthKeys []string

	for _, tx := range input.Transactions {
		if tx.Amount.Cents == 0 {
			continue
		}
		mKey := tx.Date.Format("2006-01")
		period, exists := monthMap[mKey]
		if !exists {
			period = &CashFlowPeriod{
				Period:      mKey,
				PeriodLabel: tx.Date.Format("Jan 2006"),
			}
			monthMap[mKey] = period
			monthKeys = append(monthKeys, mKey)
		}

		if tx.Amount.Cents > 0 {
			period.CashIn = period.CashIn.Add(tx.Amount)
			period.InflowCount++
		} else if tx.Amount.Cents < 0 {
			period.CashOut = period.CashOut.Add(tx.Amount.Abs())
			period.OutflowCount++
		}
	}

	sort.Strings(monthKeys)

	periods := make([]CashFlowPeriod, 0, len(monthKeys))
	var totalInCents, totalOutCents int64
	var runningTotalCents int64

	for _, k := range monthKeys {
		p := monthMap[k]
		p.NetCashFlow = models.Money{Cents: p.CashIn.Cents - p.CashOut.Cents}
		runningTotalCents += p.NetCashFlow.Cents
		p.RunningCashTotal = models.Money{Cents: runningTotalCents}

		totalInCents += p.CashIn.Cents
		totalOutCents += p.CashOut.Cents
		periods = append(periods, *p)
	}

	netCashCents := totalInCents - totalOutCents

	avgInCents := int64(0)
	avgOutCents := int64(0)
	if len(periods) > 0 {
		avgInCents = int64(math.Round(float64(totalInCents) / float64(len(periods))))
		avgOutCents = int64(math.Round(float64(totalOutCents) / float64(len(periods))))
	}

	savingsRate := 0.0
	if totalInCents > 0 {
		savingsRate = math.Round((float64(netCashCents)/float64(totalInCents))*10000.0) / 100.0
	}

	return CashFlowReportData{
		StartDate:          input.StartDate,
		EndDate:            input.EndDate,
		TotalCashIn:        models.Money{Cents: totalInCents},
		TotalCashOut:       models.Money{Cents: totalOutCents},
		NetCashFlow:        models.Money{Cents: netCashCents},
		AvgMonthlyInflow:   models.Money{Cents: avgInCents},
		AvgMonthlyOutflow:  models.Money{Cents: avgOutCents},
		SavingsRatePercent: savingsRate,
		Periods:            periods,
	}
}

// GetCashFlowSummary calculates monthly cash inflows vs outflows and liquidity trends.
// Tracks liquid Cash & Cash Equivalent accounts (10xx: Checking 1010, Savings 1020, Cash on Hand 1030),
// includes physical cash-tender expense outflows (1030), excludes LIABILITY source accounts (e.g. credit cards),
// and excludes internal cash-to-cash transfers between 10xx accounts while preserving CapEx (1300) / Inventory (1200) cash purchases.
func computeCashFlowData(startDate, endDate, basis string) (CashFlowReportData, error) {
	query := db.DB.Table("bank_transactions bt").
		Select("bt.date, bt.amount").
		Joins("LEFT JOIN chart_accounts bank_ca ON bank_ca.id = bt.chart_account_id").
		Joins("LEFT JOIN chart_accounts cat_ca ON cat_ca.id = bt.category_account_id").
		Where(inBooksClauseBT).
		Where("bt.amount != 0").
		Where("COALESCE(bank_ca.type, 'ASSET') != 'LIABILITY'").
		Where("COALESCE(bank_ca.code, '1010') LIKE '10%'").
		Where("NOT (COALESCE(cat_ca.type, '') = 'ASSET' AND COALESCE(cat_ca.code, '') LIKE '10%')")
	query = ApplyDateRange(query, "bt.date", startDate, endDate)

	var txs []CashFlowRawTx
	if err := query.Order("bt.date ASC").Scan(&txs).Error; err != nil {
		return CashFlowReportData{}, fmt.Errorf("failed to fetch cash flow data: %w", err)
	}

	// Include standalone physical cash-tender expenses (which reduce 1030 Cash on Hand without a bank debit row)
	type rawCashExp struct {
		Timestamp time.Time
		Amount    models.Money
	}
	cashExpQuery := db.DB.Table("expenses").
		Select("timestamp, amount").
		Where(inBooksClause).
		Where(isCashClause).
		Where("amount > 0").
		Where("id NOT IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed')")
	cashExpQuery = ApplyDateRange(cashExpQuery, "timestamp", startDate, endDate)

	var cashExps []rawCashExp
	if err := cashExpQuery.Order("timestamp ASC").Scan(&cashExps).Error; err == nil {
		for _, ce := range cashExps {
			txs = append(txs, CashFlowRawTx{
				Date:   ce.Timestamp,
				Amount: models.Money{Cents: -ce.Amount.Cents},
			})
		}
	}

	report := BuildCashFlowData(CashFlowBuilderInput{
		StartDate:    startDate,
		EndDate:      endDate,
		Transactions: txs,
	})

	// Compute Beginning Cash (OpeningBalance of 10xx accounts + prior cash movements before startDate)
	var cashAccounts []models.ChartAccount
	db.DB.Where("type = 'ASSET' AND code LIKE '10%'").Find(&cashAccounts)
	var begCashCents int64
	for _, ca := range cashAccounts {
		begCashCents += ca.OpeningBalance.Cents
	}
	if startDate != "" {
		type priorSum struct {
			Total models.Money `gorm:"column:total"`
		}
		var prior priorSum
		db.DB.Table("bank_transactions bt").
			Select("COALESCE(SUM(bt.amount), 0) as total").
			Joins("LEFT JOIN chart_accounts bank_ca ON bank_ca.id = bt.chart_account_id").
			Joins("LEFT JOIN chart_accounts cat_ca ON cat_ca.id = bt.category_account_id").
			Where(inBooksClauseBT).
			Where("bt.date < ?", startDate).
			Where("COALESCE(bank_ca.type, 'ASSET') != 'LIABILITY'").
			Where("COALESCE(bank_ca.code, '1010') LIKE '10%'").
			Where("NOT (COALESCE(cat_ca.type, '') = 'ASSET' AND COALESCE(cat_ca.code, '') LIKE '10%')").
			Scan(&prior)
		begCashCents += prior.Total.Cents

		var priorCashExp priorSum
		db.DB.Table("expenses").
			Select("COALESCE(SUM(amount), 0) as total").
			Where(inBooksClause).
			Where(isCashClause).
			Where("amount > 0").
			Where("timestamp < ?", startDate).
			Where("id NOT IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed')").
			Scan(&priorCashExp)
		begCashCents -= priorCashExp.Total.Cents
	}
	report.BeginningCash = models.Money{Cents: begCashCents}
	report.EndingCash = models.Money{Cents: begCashCents + report.NetCashFlow.Cents}

	// Operating / Investing / Financing breakdown
	type cashClassRow struct {
		CatCode string       `gorm:"column:cat_code"`
		CatType string       `gorm:"column:cat_type"`
		Amount  models.Money `gorm:"column:amount"`
	}
	var classRows []cashClassRow
	classQ := db.DB.Table("bank_transactions bt").
		Select("COALESCE(cat_ca.code, '') as cat_code, COALESCE(cat_ca.type, '') as cat_type, bt.amount").
		Joins("LEFT JOIN chart_accounts bank_ca ON bank_ca.id = bt.chart_account_id").
		Joins("LEFT JOIN chart_accounts cat_ca ON cat_ca.id = bt.category_account_id").
		Where(inBooksClauseBT).
		Where("bt.amount != 0").
		Where("COALESCE(bank_ca.type, 'ASSET') != 'LIABILITY'").
		Where("COALESCE(bank_ca.code, '1010') LIKE '10%'").
		Where("NOT (COALESCE(cat_ca.type, '') = 'ASSET' AND COALESCE(cat_ca.code, '') LIKE '10%')")
	classQ = ApplyDateRange(classQ, "bt.date", startDate, endDate)
	_ = classQ.Scan(&classRows)

	var opCents, invCents, finCents int64
	for _, r := range classRows {
		switch {
		case r.CatType == "ASSET" && (strings.HasPrefix(r.CatCode, "13") || strings.HasPrefix(r.CatCode, "14") || strings.HasPrefix(r.CatCode, "15")):
			invCents += r.Amount.Cents
		case r.CatType == "EQUITY" || (r.CatType == "LIABILITY" && strings.HasPrefix(r.CatCode, "25")):
			finCents += r.Amount.Cents
		default:
			opCents += r.Amount.Cents
		}
	}
	for _, ce := range cashExps {
		opCents -= ce.Amount.Cents
	}
	report.OperatingCashFlow = models.Money{Cents: opCents}
	report.InvestingCashFlow = models.Money{Cents: invCents}
	report.FinancingCashFlow = models.Money{Cents: finCents}

	utils.EnsureMissingJournalEntriesSynced(db.DB)
	report.Basis = basis
	indirect := buildIndirectCashFlow(db.DB, startDate, endDate, basis)
	report.IndirectCashFlow = &indirect

	return report, nil
}

func GetCashFlowSummary(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	basis := resolveAccountingBasis(c)

	report, err := computeCashFlowData(startDate, endDate, basis)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch cash flow data"})
	}

	compareStart := strings.TrimSpace(c.Query("compareStartDate"))
	compareEnd := strings.TrimSpace(c.Query("compareEndDate"))
	if compareStart != "" || compareEnd != "" {
		if comp, cErr := computeCashFlowData(compareStart, compareEnd, basis); cErr == nil {
			opFlow := comp.OperatingCashFlow
			invFlow := comp.InvestingCashFlow
			finFlow := comp.FinancingCashFlow
			netChange := comp.NetCashFlow
			endingCash := comp.EndingCash
			if comp.IndirectCashFlow != nil {
				opFlow = comp.IndirectCashFlow.OperatingCashFlow
				invFlow = comp.IndirectCashFlow.InvestingCashFlow
				finFlow = comp.IndirectCashFlow.FinancingCashFlow
				netChange = comp.IndirectCashFlow.NetChangeInCash
				endingCash = comp.IndirectCashFlow.EndingCash
			}
			report.Comparison = &CashFlowComparison{
				StartDate:         compareStart,
				EndDate:           compareEnd,
				OperatingCashFlow: opFlow,
				InvestingCashFlow: invFlow,
				FinancingCashFlow: finFlow,
				NetCashChange:     netChange,
				EndingCash:        endingCash,
			}
		}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}


// VendorSpendItem represents aggregated spending per vendor
type VendorSpendItem struct {
	VendorName          string       `json:"vendorName"`
	TotalSpend          models.Money `json:"totalSpend"`
	NonCardSpend        models.Money `json:"nonCardSpend"` // Cash/Check/ACH/Wire (IRC 1099-NEC eligible)
	CardSpend           models.Money `json:"cardSpend"`    // Credit/Debit Card (IRC §6050W 1099-K)
	TransactionCount    int64        `json:"transactionCount"`
	AverageSpend        models.Money `json:"averageSpend"`
	PercentOfTotal      float64      `json:"percentOfTotal"`
	PrimaryCategoryCode string       `json:"primaryCategoryCode"`
	PrimaryCategoryName string       `json:"primaryCategoryName"`
	LastDate             string `json:"lastDate"`
	Requires1099         bool   `json:"requires1099"`         // True if total annual spend >= $600
	Requires1099NEC      bool   `json:"requires1099Nec"`      // True if non-card annual spend >= $600 (IRS Form 1099-NEC)
	VendorID             *uint  `json:"vendorId,omitempty"`
	W9Status             string `json:"w9Status,omitempty"`
	TINLast4             string `json:"tinLast4,omitempty"`
	EntityClassification string `json:"entityClassification,omitempty"`
	IsCorpExempt         bool   `json:"isCorpExempt"`
	Reportable1099NEC    bool   `json:"reportable1099Nec"`
}

type VendorSpendReportData struct {
	StartDate             string            `json:"startDate"`
	EndDate               string            `json:"endDate"`
	Basis                 string            `json:"basis,omitempty"`
	TotalSpend            models.Money      `json:"totalSpend"`
	TotalVendors          int               `json:"totalVendors"`
	Top5Percent           float64           `json:"top5Percent"`
	Vendors               []VendorSpendItem `json:"vendors"`
	ContractorsOver600    int               `json:"contractorsOver600"`    // Number of vendors crossing $600 threshold
	ContractorsOver600NEC int               `json:"contractorsOver600Nec"` // Number of vendors crossing $600 non-card 1099-NEC threshold
	Total1099Spend        models.Money      `json:"total1099Spend"`        // Total spend across all >=$600 vendors
	Total1099NECSpend     models.Money      `json:"total1099NecSpend"`     // Total non-card spend across 1099-NEC vendors
	Total1099KSpend       models.Money      `json:"total1099KSpend"`       // Total card spend (covered by 1099-K)
}

type VendorSpendRawItem struct {
	Vendor        string
	Description   string
	Amount        models.Money
	Timestamp     time.Time
	CategoryCode  string
	CategoryName  string
	IsCardPayment bool
	IsRefund      bool
}

type VendorSpendBuilderInput struct {
	StartDate string
	EndDate   string
	Items     []VendorSpendRawItem
}

// BuildVendorSpendData compiles vendor spend analytics and IRS 1099-NEC contractor compliance using exact integer cents.
func BuildVendorSpendData(input VendorSpendBuilderInput) VendorSpendReportData {
	type vendorAgg struct {
		VendorName    string
		TotalCents    int64
		NonCardCents  int64
		CardCents     int64
		Count         int64
		Categories    map[string]int   // "Code|Name" -> count
		CategoryCents map[string]int64 // "Code|Name" -> total cents
		MostRecent    time.Time
	}

	aggMap := make(map[string]*vendorAgg)
	var grandTotalCents int64

	for _, item := range input.Items {
		if item.Amount.Cents == 0 {
			continue
		}
		name := strings.TrimSpace(item.Vendor)
		if name == "" {
			name = strings.TrimSpace(item.Description)
		}
		cleanName := cleanVendorDescription(name)
		if cleanName == "" {
			cleanName = "Other Expenses"
		}

		key := strings.ToUpper(cleanName)
		agg, exists := aggMap[key]
		if !exists {
			agg = &vendorAgg{
				VendorName:    cleanName,
				Categories:    make(map[string]int),
				CategoryCents: make(map[string]int64),
			}
			aggMap[key] = agg
		}

		cents := item.Amount.Abs().Cents
		if item.IsRefund {
			cents = -cents
		}
		agg.TotalCents += cents
		if item.IsCardPayment {
			agg.CardCents += cents
		} else {
			agg.NonCardCents += cents
		}
		agg.Count++
		grandTotalCents += cents
		if item.Timestamp.After(agg.MostRecent) {
			agg.MostRecent = item.Timestamp
		}

		catKey := fmt.Sprintf("%s|%s", item.CategoryCode, item.CategoryName)
		agg.Categories[catKey]++
		agg.CategoryCents[catKey] += cents
	}

	vendorList := make([]VendorSpendItem, 0, len(aggMap))
	for _, agg := range aggMap {
		bestCatCode := ""
		bestCatName := ""
		bestKey := ""
		bestCount := -1
		var bestCents int64 = -1
		for ck, count := range agg.Categories {
			cents := agg.CategoryCents[ck]
			if count > bestCount || (count == bestCount && cents > bestCents) || (count == bestCount && cents == bestCents && (bestKey == "" || ck < bestKey)) {
				bestCount = count
				bestCents = cents
				bestKey = ck
				parts := strings.SplitN(ck, "|", 2)
				bestCatCode = parts[0]
				if len(parts) > 1 {
					bestCatName = parts[1]
				}
			}
		}

		avgCents := int64(0)
		if agg.Count > 0 {
			avgCents = int64(math.Round(float64(agg.TotalCents) / float64(agg.Count)))
		}
		pct := 0.0
		if grandTotalCents > 0 {
			pct = math.Round((float64(agg.TotalCents)/float64(grandTotalCents))*10000.0) / 100.0
		}

		vendorList = append(vendorList, VendorSpendItem{
			VendorName:          agg.VendorName,
			TotalSpend:          models.Money{Cents: agg.TotalCents},
			NonCardSpend:        models.Money{Cents: agg.NonCardCents},
			CardSpend:           models.Money{Cents: agg.CardCents},
			TransactionCount:    agg.Count,
			AverageSpend:        models.Money{Cents: avgCents},
			PercentOfTotal:      pct,
			PrimaryCategoryCode: bestCatCode,
			PrimaryCategoryName: bestCatName,
			LastDate:            agg.MostRecent.Format("2006-01-02"),
			Requires1099:        agg.TotalCents >= 60000,    // $600.00 threshold
			Requires1099NEC:     agg.NonCardCents >= 60000,  // $600.00 IRS Form 1099-NEC threshold (non-card)
		})
	}

	sort.Slice(vendorList, func(i, j int) bool {
		if vendorList[i].TotalSpend.Cents != vendorList[j].TotalSpend.Cents {
			return vendorList[i].TotalSpend.Cents > vendorList[j].TotalSpend.Cents
		}
		return strings.ToUpper(vendorList[i].VendorName) < strings.ToUpper(vendorList[j].VendorName)
	})

	var top5Cents int64
	contractorsOver600 := 0
	contractorsOver600NEC := 0
	var total1099Cents, total1099NECCents, total1099KCents int64
	for i, v := range vendorList {
		if i < 5 {
			top5Cents += v.TotalSpend.Cents
		}
		total1099KCents += v.CardSpend.Cents
		if v.Requires1099 {
			contractorsOver600++
			total1099Cents += v.TotalSpend.Cents
		}
		if v.Requires1099NEC {
			contractorsOver600NEC++
			total1099NECCents += v.NonCardSpend.Cents
		}
	}
	top5Pct := 0.0
	if grandTotalCents > 0 {
		top5Pct = math.Round((float64(top5Cents)/float64(grandTotalCents))*10000.0) / 100.0
	}

	return VendorSpendReportData{
		StartDate:             input.StartDate,
		EndDate:               input.EndDate,
		TotalSpend:            models.Money{Cents: grandTotalCents},
		TotalVendors:          len(vendorList),
		Top5Percent:           top5Pct,
		Vendors:               vendorList,
		ContractorsOver600:    contractorsOver600,
		ContractorsOver600NEC: contractorsOver600NEC,
		Total1099Spend:        models.Money{Cents: total1099Cents},
		Total1099NECSpend:     models.Money{Cents: total1099NECCents},
		Total1099KSpend:       models.Money{Cents: total1099KCents},
	}
}

// GetVendorSpendReport analyzes expense and debit spending grouped and ranked by payee/vendor.
// buildVendorSpendForRange compiles 1099-K-filtered vendor spend analytics enriched with W-9/Entity metadata.
func buildVendorSpendForRange(startDate, endDate string) (*VendorSpendReportData, error) {
	type dbExpenseRow struct {
		Vendor        string
		Description   string
		Amount        models.Money
		Timestamp     time.Time
		CategoryCode  string
		CategoryName  string
		IsCardPayment bool
		IsRefund      bool
	}

	var exps []dbExpenseRow
	expQ := db.DB.Table("expenses e").
		Select("e.vendor, e.description, e.amount, e.timestamp, COALESCE(ca.code, '9999') as category_code, COALESCE(ca.name, 'Uncategorized') as category_name, (LOWER(COALESCE(e.tender, '')) IN ('card', 'credit card', 'credit', 'debit', 'debit card', 'paypal', 'stripe', 'venmo', 'square') OR COALESCE(pay_ca.type, '') = 'LIABILITY') as is_card_payment, COALESCE(e.is_refund, false) as is_refund").
		Joins("LEFT JOIN chart_accounts ca ON ca.id = e.chart_account_id").
		Joins("LEFT JOIN chart_accounts pay_ca ON pay_ca.id = e.payment_account_id").
		Where("(ca.type = ? OR e.chart_account_id IS NULL)", "EXPENSE").
		Where("e.amount != 0").
		Where(inBooksClauseExpAS).
		Where("COALESCE(e.payment_status, 'PAID') = 'PAID'").
		Where("(" + isCashClauseExpAS + " OR e.review_status = 'WARNINGS_IGNORED' OR e.payment_account_id IS NOT NULL OR e.id IN (SELECT expense_id FROM expense_bank_transactions WHERE status = 'confirmed'))")
	if db.DB.Migrator().HasTable(&models.BillPaymentAllocation{}) {
		expQ = expQ.Where("e.id NOT IN (SELECT bpa.expense_id FROM bill_payment_allocations bpa JOIN bill_payments bp ON bp.id = bpa.bill_payment_id WHERE COALESCE(bp.status, 'POSTED') != 'VOIDED')")
	}
	expQ = ApplyDateRange(expQ, "e.timestamp", startDate, endDate)
	if err := expQ.Scan(&exps).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch vendor expense data: %w", err)
	}

	var bpRows []dbExpenseRow
	if db.DB.Migrator().HasTable(&models.BillPaymentAllocation{}) {
		bpQ := db.DB.Table("bill_payment_allocations bpa").
			Select("COALESCE(NULLIF(TRIM(bp.vendor_name), ''), e.vendor) as vendor, e.description, bpa.amount_applied as amount, bp.paid_date as timestamp, COALESCE(ca.code, '9999') as category_code, COALESCE(ca.name, 'Uncategorized') as category_name, (COALESCE(pay_ca.type, '') = 'LIABILITY' OR UPPER(COALESCE(bp.payment_method, '')) IN ('CARD', 'PAYPAL', 'STRIPE', 'VENMO', 'SQUARE')) as is_card_payment, COALESCE(e.is_refund, false) as is_refund").
			Joins("JOIN bill_payments bp ON bp.id = bpa.bill_payment_id").
			Joins("JOIN expenses e ON e.id = bpa.expense_id").
			Joins("LEFT JOIN chart_accounts ca ON ca.id = e.chart_account_id").
			Joins("LEFT JOIN chart_accounts pay_ca ON pay_ca.id = bp.payment_account_id").
			Where("COALESCE(bp.status, 'POSTED') != 'VOIDED' AND e.deleted_at IS NULL AND bpa.amount_applied != 0")
		bpQ = ApplyDateRange(bpQ, "bp.paid_date", startDate, endDate)
		_ = bpQ.Scan(&bpRows).Error
	}

	var debits []dbExpenseRow
	debQ := db.DB.Table("bank_transactions bt").
		Select("bt.description as vendor, bt.description, ABS(bt.amount) as amount, bt.date as timestamp, COALESCE(ca.code, '9999') as category_code, COALESCE(ca.name, 'Uncategorized') as category_name, (COALESCE(bank_ca.type, '') = 'LIABILITY' OR UPPER(COALESCE(bt.transaction_type, '')) IN ('POS', 'CHECKCARD', 'DEBIT_CARD', 'CARD')) as is_card_payment, (bt.amount > 0) as is_refund").
		Joins("LEFT JOIN chart_accounts ca ON ca.id = bt.category_account_id").
		Joins("LEFT JOIN chart_accounts bank_ca ON bank_ca.id = bt.chart_account_id").
		Where("((bt.amount < 0 AND (ca.type = 'EXPENSE' OR bt.category_account_id IS NULL)) OR (bt.amount > 0 AND ca.type = 'EXPENSE'))").
		Where("bt.amount != 0").
		Where(inBooksClauseBT).
		Where("bt.id NOT IN (SELECT bank_transaction_id FROM expense_bank_transactions WHERE status = 'confirmed')")
	if db.DB.Migrator().HasTable(&models.BillPayment{}) {
		debQ = debQ.Where("bt.id NOT IN (SELECT bank_transaction_id FROM bill_payments WHERE bank_transaction_id IS NOT NULL AND COALESCE(status, 'POSTED') != 'VOIDED')")
	}
	debQ = ApplyDateRange(debQ, "bt.date", startDate, endDate)
	if err := debQ.Scan(&debits).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch vendor debit data: %w", err)
	}

	var partialDebits []dbExpenseRow
	partQ := db.DB.Table("bank_transactions bt").
		Select("bt.description as vendor, bt.description, (ABS(bt.amount) - sub.allocated) as amount, bt.date as timestamp, COALESCE(ca.code, '9999') as category_code, COALESCE(ca.name, 'Uncategorized') as category_name, (COALESCE(bank_ca.type, '') = 'LIABILITY') as is_card_payment, false as is_refund").
		Joins("JOIN (SELECT bank_transaction_id, SUM(e.amount) as allocated FROM expense_bank_transactions ebt JOIN expenses e ON e.id = ebt.expense_id WHERE ebt.status = 'confirmed' AND e.deleted_at IS NULL GROUP BY bank_transaction_id) sub ON sub.bank_transaction_id = bt.id").
		Joins("LEFT JOIN chart_accounts ca ON ca.id = bt.category_account_id").
		Joins("LEFT JOIN chart_accounts bank_ca ON bank_ca.id = bt.chart_account_id").
		Where("(ca.type = ? OR bt.category_account_id IS NULL)", "EXPENSE").
		Where("bt.amount < 0").
		Where("bt.allocation_status IN ('PARTIALLY_ALLOCATED', 'PARTIAL')").
		Where("ABS(bt.amount) > sub.allocated").
		Where(inBooksClauseBT)
	partQ = ApplyDateRange(partQ, "bt.date", startDate, endDate)
	if err := partQ.Scan(&partialDebits).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch vendor partial debit data: %w", err)
	}

	var rawItems []VendorSpendRawItem
	appendRows := func(rows []dbExpenseRow) {
		for _, r := range rows {
			rawItems = append(rawItems, VendorSpendRawItem{
				Vendor:        r.Vendor,
				Description:   r.Description,
				Amount:        r.Amount,
				Timestamp:     r.Timestamp,
				CategoryCode:  r.CategoryCode,
				CategoryName:  r.CategoryName,
				IsCardPayment: r.IsCardPayment,
				IsRefund:      r.IsRefund,
			})
		}
	}
	appendRows(exps)
	appendRows(bpRows)
	appendRows(debits)
	appendRows(partialDebits)

	report := BuildVendorSpendData(VendorSpendBuilderInput{
		StartDate: startDate,
		EndDate:   endDate,
		Items:     rawItems,
	})

	// Enrich with Vendor master W-9 / EntityClassification / Corporate exemption rules
	if db.DB.Migrator().HasTable(&models.Vendor{}) {
		var masterVendors []models.Vendor
		_ = db.DB.Find(&masterVendors).Error
		byName := make(map[string]models.Vendor, len(masterVendors))
		for _, mv := range masterVendors {
			byName[strings.ToUpper(strings.TrimSpace(mv.Name))] = mv
		}
		reportableNECCount := 0
		var reportableNECCents int64
		for i := range report.Vendors {
			v := &report.Vendors[i]
			mv, ok := byName[strings.ToUpper(strings.TrimSpace(v.VendorName))]
			if ok {
				vid := mv.ID
				v.VendorID = &vid
				v.W9Status = mv.W9Status
				v.TINLast4 = mv.TINLast4
				v.EntityClassification = mv.EntityClassification
				v.IsCorpExempt = (mv.EntityClassification == "S_CORP" || mv.EntityClassification == "C_CORP" || mv.W9Status == "EXEMPT")
				v.Reportable1099NEC = v.Requires1099NEC && !v.IsCorpExempt
			} else {
				v.W9Status = "MISSING"
				v.Reportable1099NEC = v.Requires1099NEC
			}
			if v.Reportable1099NEC {
				reportableNECCount++
				reportableNECCents += v.NonCardSpend.Cents
			}
		}
		report.ContractorsOver600NEC = reportableNECCount
		report.Total1099NECSpend = models.Money{Cents: reportableNECCents}
	}
	report.Basis = "CASH"
	return &report, nil
}

func GetVendorSpendReport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")

	report, err := buildVendorSpendForRange(startDate, endDate)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}


// ARAgingInvoiceItem represents a single invoice in aging buckets
type ARAgingInvoiceItem struct {
	ID            uint         `json:"id"`
	InvoiceNumber string       `json:"invoiceNumber"`
	ClientName    string       `json:"clientName"`
	ClientEmail   string       `json:"clientEmail"`
	IssueDate     string       `json:"issueDate"`
	DueDate       string       `json:"dueDate"`
	TotalAmount   models.Money `json:"totalAmount"`
	AmountPaid    models.Money `json:"amountPaid"`
	BalanceDue    models.Money `json:"balanceDue"`
	DaysOverdue   int          `json:"daysOverdue"`
	Status        string       `json:"status"`
}

type ARAgingBucket struct {
	BucketName  string               `json:"bucketName"`
	TotalAmount models.Money         `json:"totalAmount"`
	Count       int64                `json:"count"`
	Invoices    []ARAgingInvoiceItem `json:"invoices"`
}

type ARClientSummary struct {
	ClientName       string       `json:"clientName"`
	TotalOutstanding models.Money `json:"totalOutstanding"`
	CurrentAmount    models.Money `json:"currentAmount"`
	OverdueAmount    models.Money `json:"overdueAmount"`
	OldestDueDate    string       `json:"oldestDueDate"`
	InvoiceCount     int          `json:"invoiceCount"`
}

type ARAgingReportData struct {
	AsOfDate         string            `json:"asOfDate"`
	Basis            string            `json:"basis,omitempty"`
	TotalReceivables models.Money      `json:"totalReceivables"`
	TotalCurrent     models.Money      `json:"totalCurrent"`
	TotalOverdue     models.Money      `json:"totalOverdue"`
	InvoiceCount     int               `json:"invoiceCount"`
	DSODays          float64           `json:"dsoDays"`
	DelinquencyRate  float64           `json:"delinquencyRate"`
	CreditSales      models.Money      `json:"creditSales"`
	SalesDays        int               `json:"salesDays"`
	Buckets          []ARAgingBucket   `json:"buckets"`
	Clients          []ARClientSummary `json:"clients"`
}

// truncateToDay strips the time-of-day component so aging math operates on
// whole calendar days regardless of how the timestamp was stored.
func truncateToDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// arDaysPastDue returns the whole calendar days between the invoice due date
// and the as-of date. Returns 0 while the invoice is still within terms
// (today <= due date), per the A/R aging standard: an invoice is not
// delinquent until its payment terms have expired.
func arDaysPastDue(dueDate, asOf time.Time) int {
	d := int(truncateToDay(asOf).Sub(truncateToDay(dueDate)).Hours() / 24)
	if d < 0 {
		return 0
	}
	return d
}

// arReceivableFor computes the uncollected balance of an open invoice in exact
// integer cents. It prefers the stored BalanceDue and falls back to
// Total - Paid when the stored balance is stale or zero.
func arReceivableFor(inv models.Invoice) models.Money {
	if inv.BalanceDue.IsPositive() {
		return inv.BalanceDue
	}
	if inv.TotalAmount.GreaterThan(inv.AmountPaid) {
		return inv.TotalAmount.Sub(inv.AmountPaid)
	}
	return inv.TotalAmount
}

// BuildARAgingData compiles A/R aging metrics from open invoices using exact
// integer-cent arithmetic. Aging is computed strictly from the invoice DUE
// date (never the issue date) and the result is independent of input order.
func BuildARAgingData(invoices []models.Invoice, asOf time.Time, creditSales models.Money, salesDays int) ARAgingReportData {
	currentBucket := &ARAgingBucket{BucketName: "Current (Not Due)", Invoices: []ARAgingInvoiceItem{}}
	b1_30 := &ARAgingBucket{BucketName: "1 - 30 Days Overdue", Invoices: []ARAgingInvoiceItem{}}
	b31_60 := &ARAgingBucket{BucketName: "31 - 60 Days Overdue", Invoices: []ARAgingInvoiceItem{}}
	b61_90 := &ARAgingBucket{BucketName: "61 - 90 Days Overdue", Invoices: []ARAgingInvoiceItem{}}
	b90plus := &ARAgingBucket{BucketName: "90+ Days Overdue", Invoices: []ARAgingInvoiceItem{}}

	clientMap := make(map[string]*ARClientSummary)

	var totalReceivables, totalCurrent, totalOverdue models.Money

	for _, inv := range invoices {
		receivable := arReceivableFor(inv)
		totalReceivables = totalReceivables.Add(receivable)

		daysOverdue := arDaysPastDue(inv.DueDate, asOf)

		effectiveStatus := inv.Status
		if effectiveStatus != "PARTIALLY_PAID" {
			if daysOverdue > 0 {
				effectiveStatus = "OVERDUE"
			} else {
				effectiveStatus = "SENT"
			}
		}

		item := ARAgingInvoiceItem{
			ID:            inv.ID,
			InvoiceNumber: inv.InvoiceNumber,
			ClientName:    inv.ClientName,
			ClientEmail:   inv.ClientEmail,
			IssueDate:     inv.IssueDate.Format("2006-01-02"),
			DueDate:       inv.DueDate.Format("2006-01-02"),
			TotalAmount:   inv.TotalAmount,
			AmountPaid:    inv.AmountPaid,
			BalanceDue:    receivable,
			DaysOverdue:   daysOverdue,
			Status:        effectiveStatus,
		}

		var bucket *ARAgingBucket
		switch {
		case daysOverdue <= 0:
			bucket = currentBucket
		case daysOverdue <= 30:
			bucket = b1_30
		case daysOverdue <= 60:
			bucket = b31_60
		case daysOverdue <= 90:
			bucket = b61_90
		default:
			bucket = b90plus
		}
		bucket.TotalAmount = bucket.TotalAmount.Add(receivable)
		bucket.Count++
		bucket.Invoices = append(bucket.Invoices, item)

		if daysOverdue <= 0 {
			totalCurrent = totalCurrent.Add(receivable)
		} else {
			totalOverdue = totalOverdue.Add(receivable)
		}

		cKey := strings.ToUpper(strings.TrimSpace(inv.ClientName))
		cs, exists := clientMap[cKey]
		if !exists {
			cs = &ARClientSummary{
				ClientName:    inv.ClientName,
				OldestDueDate: inv.DueDate.Format("2006-01-02"),
			}
			clientMap[cKey] = cs
		}
		cs.TotalOutstanding = cs.TotalOutstanding.Add(receivable)
		cs.InvoiceCount++
		if daysOverdue <= 0 {
			cs.CurrentAmount = cs.CurrentAmount.Add(receivable)
		} else {
			cs.OverdueAmount = cs.OverdueAmount.Add(receivable)
		}
		// Oldest due date is the minimum across ALL of the client's open
		// invoices (current or overdue), independent of slice order.
		if dueStr := inv.DueDate.Format("2006-01-02"); dueStr < cs.OldestDueDate {
			cs.OldestDueDate = dueStr
		}
	}

	buckets := []ARAgingBucket{*currentBucket, *b1_30, *b31_60, *b61_90, *b90plus}

	clients := make([]ARClientSummary, 0, len(clientMap))
	for _, cs := range clientMap {
		clients = append(clients, *cs)
	}
	sort.Slice(clients, func(i, j int) bool {
		if clients[i].TotalOutstanding.Cents != clients[j].TotalOutstanding.Cents {
			return clients[i].TotalOutstanding.GreaterThan(clients[j].TotalOutstanding)
		}
		return strings.ToUpper(clients[i].ClientName) < strings.ToUpper(clients[j].ClientName)
	})

	// DSO = (Total Receivables / Credit Sales in trailing window) x window days.
	dsoDays := 0.0
	if creditSales.IsPositive() && totalReceivables.IsPositive() {
		dsoDays = math.Round(float64(totalReceivables.Cents)/float64(creditSales.Cents)*float64(salesDays)*10) / 10
	}

	// Delinquency rate = Total Overdue / Total Receivables x 100.
	delinquencyRate := 0.0
	if totalReceivables.IsPositive() {
		delinquencyRate = math.Round(float64(totalOverdue.Cents)/float64(totalReceivables.Cents)*1000) / 10
	}

	return ARAgingReportData{
		AsOfDate:         asOf.Format("2006-01-02"),
		TotalReceivables: totalReceivables,
		TotalCurrent:     totalCurrent,
		TotalOverdue:     totalOverdue,
		InvoiceCount:     len(invoices),
		DSODays:          dsoDays,
		DelinquencyRate:  delinquencyRate,
		CreditSales:      creditSales,
		SalesDays:        salesDays,
		Buckets:          buckets,
		Clients:          clients,
	}
}

// GetARAgingReport compiles Accounts Receivable aging metrics across
// Current/30/60/90+ day buckets, computed strictly from invoice DUE dates.
// Optional query parameters:
//   - asOfDate:  reference date (YYYY-MM-DD), defaults to today
//   - salesDays: trailing credit-sales window in days for DSO (1-3650, default 90)
func buildARAgingDataForDate(asOfStr string, salesDays int, basis string) (ARAgingReportData, error) {
	asOf := time.Now()
	if asOfStr != "" {
		if t, err := parseDateFlexible(asOfStr); err == nil {
			asOf = t
		}
	}
	if salesDays < 1 || salesDays > 3650 {
		salesDays = 90
	}

	asOfDayStr := truncateToDay(asOf).Format("2006-01-02")

	var invoices []models.Invoice
	openQ := db.DB.Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('IGNORED', 'DELETED', 'PENDING') AND status IN ('SENT', 'OVERDUE', 'PARTIALLY_PAID')")
	openQ = ApplyDateRange(openQ, "issue_date", "", asOfDayStr)
	if err := openQ.Order("due_date ASC, id ASC").Find(&invoices).Error; err != nil {
		return ARAgingReportData{}, fmt.Errorf("failed to fetch invoices for aging report: %w", err)
	}

	windowStart := truncateToDay(asOf).AddDate(0, 0, -(salesDays - 1))
	creditQ := db.DB.Model(&models.Invoice{}).
		Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('IGNORED', 'DELETED', 'PENDING') AND status NOT IN ('VOID', 'DRAFT')")
	creditQ = ApplyDateRange(creditQ, "issue_date", windowStart.Format("2006-01-02"), asOfDayStr)
	var creditInvoices []models.Invoice
	if err := creditQ.Find(&creditInvoices).Error; err != nil {
		return ARAgingReportData{}, fmt.Errorf("failed to fetch credit sales for aging report: %w", err)
	}
	creditCents := int64(0)
	for i := range creditInvoices {
		creditCents += creditInvoices[i].TotalAmount.Cents
	}
	creditSales := models.Money{Cents: creditCents}

	report := BuildARAgingData(invoices, asOf, creditSales, salesDays)
	report.Basis = basis
	return report, nil
}

func GetARAgingReport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not available"})
	}
	salesDays := 90
	if sd := c.Query("salesDays"); sd != "" {
		if n, err := strconv.Atoi(sd); err == nil && n >= 1 && n <= 3650 {
			salesDays = n
		}
	}
	report, err := buildARAgingDataForDate(c.Query("asOfDate"), salesDays, resolveAccountingBasis(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}


// TrialBalanceAccountLine represents an account row in the Trial Balance report
type TrialBalanceAccountLine struct {
	AccountID        uint         `json:"accountId"`
	AccountCode      string       `json:"accountCode"`
	AccountName      string       `json:"accountName"`
	AccountType      string       `json:"accountType"` // ASSET, LIABILITY, EQUITY, REVENUE, EXPENSE
	UnadjustedDebit  models.Money `json:"unadjustedDebit"`
	UnadjustedCredit models.Money `json:"unadjustedCredit"`
	AdjustmentDebit  models.Money `json:"adjustmentDebit"`
	AdjustmentCredit models.Money `json:"adjustmentCredit"`
	GrossDebit       models.Money `json:"grossDebit"`
	GrossCredit      models.Money `json:"grossCredit"`
	NetDebit         models.Money `json:"netDebit"`
	NetCredit        models.Money `json:"netCredit"`
}

// TrialBalanceReportData encapsulates the full Trial Balance report with double-entry balance verification
type TrialBalanceReportData struct {
	StartDate     string                    `json:"startDate"`
	EndDate       string                    `json:"endDate"`
	Basis         string                    `json:"basis,omitempty"`
	Accounts      []TrialBalanceAccountLine `json:"accounts"`
	TotalDebit    models.Money              `json:"totalDebit"`
	TotalCredit   models.Money              `json:"totalCredit"`
	IsBalanced    bool                      `json:"isBalanced"`
	VarianceCents int64                     `json:"varianceCents"`
}

// BuildTrialBalanceData compiles the complete Trial Balance across all ledger accounts from General Ledger journal_lines.
func BuildTrialBalanceData(startDate, endDate string) (*TrialBalanceReportData, error) {
	return BuildTrialBalanceDataGL(startDate, endDate, "ACCRUAL")
}

// GetTrialBalance delivers the Trial Balance report API endpoint
func GetTrialBalance(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	basis := resolveAccountingBasis(c)

	report, err := BuildTrialBalanceDataGL(startDate, endDate, basis)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to compile trial balance: " + err.Error(),
		})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}

// BalanceSheetLine represents one account row on the Balance Sheet.
type BalanceSheetLine struct {
	AccountID   uint         `json:"accountId"`
	AccountCode string       `json:"accountCode"`
	AccountName string       `json:"accountName"`
	SubType     string       `json:"subType"`
	IsContra    bool         `json:"isContra"`
	Balance     models.Money `json:"balance"`
}

// BalanceSheetComparison holds prior-period Balance Sheet totals and account balances.
type BalanceSheetComparison struct {
	AsOfDate         string                  `json:"asOfDate"`
	TotalAssets      models.Money            `json:"totalAssets"`
	TotalLiabilities models.Money            `json:"totalLiabilities"`
	TotalEquity      models.Money            `json:"totalEquity"`
	NetIncome        models.Money            `json:"netIncome"`
	AccountsByCode   map[string]models.Money `json:"accountsByCode"`
}

// BalanceSheetReportData holds the full Balance Sheet as of a given date.
type BalanceSheetReportData struct {
	AsOfDate              string                  `json:"asOfDate"`
	Basis                 string                  `json:"basis"`
	Assets                []BalanceSheetLine      `json:"assets"`
	TotalAssets           models.Money            `json:"totalAssets"`
	Liabilities           []BalanceSheetLine      `json:"liabilities"`
	TotalLiabilities      models.Money            `json:"totalLiabilities"`
	Equity                []BalanceSheetLine      `json:"equity"`
	NetIncome             models.Money            `json:"netIncome"`
	TotalEquity           models.Money            `json:"totalEquity"`
	LiabilitiesPlusEquity models.Money            `json:"liabilitiesPlusEquity"`
	IsBalanced            bool                    `json:"isBalanced"`
	VarianceCents         int64                   `json:"varianceCents"`
	Comparison            *BalanceSheetComparison `json:"comparison,omitempty"`
}

func computeBalanceSheetData(asOfStr, basis string) (BalanceSheetReportData, error) {
	utils.EnsureMissingJournalEntriesSynced(db.DB)

	var accounts []models.ChartAccount
	if err := db.DB.Order("code ASC").Find(&accounts).Error; err != nil {
		return BalanceSheetReportData{}, fmt.Errorf("failed to fetch accounts: %w", err)
	}

	debitSum := make(map[uint]int64)
	creditSum := make(map[uint]int64)

	if db.DB.Migrator().HasTable(&models.JournalLine{}) && db.DB.Migrator().HasTable(&models.JournalEntry{}) {
		type jlAgg struct {
			ChartAccountID uint         `gorm:"column:chart_account_id"`
			Debits         models.Money `gorm:"column:debits"`
			Credits        models.Money `gorm:"column:credits"`
		}
		var rows []jlAgg
		q := db.DB.Table("journal_lines jl").
			Select("jl.chart_account_id, COALESCE(SUM(jl.debit), 0) as debits, COALESCE(SUM(jl.credit), 0) as credits").
			Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
			Where("COALESCE(je.status, 'POSTED') != 'VOIDED'").
			Where("COALESCE(je.basis_scope, 'BOTH') IN ?", glBasisFilter(basis))
		q = ApplyDateRange(q, "je.entry_date", "", asOfStr)
		_ = q.Group("jl.chart_account_id").Scan(&rows).Error
		for _, r := range rows {
			debitSum[r.ChartAccountID] = r.Debits.Cents
			creditSum[r.ChartAccountID] = r.Credits.Cents
		}
	}

	var assets, liabilities, equity []BalanceSheetLine
	var totalAssetsCents, totalLiabilitiesCents, totalEquityCents, netIncomeCents int64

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
			if balCents == 0 && !acc.Active {
				continue
			}
			if acc.IsContra || acc.NormalBalance == "CREDIT" {
				// Contra-asset (e.g. 1350 Accumulated Depreciation) reduces total assets
				signed := cr - d + acc.OpeningBalance.Cents
				totalAssetsCents -= signed
				assets = append(assets, BalanceSheetLine{
					AccountID: acc.ID, AccountCode: acc.Code, AccountName: acc.Name,
					SubType: acc.SubType, IsContra: true, Balance: models.Money{Cents: -signed},
				})
			} else {
				totalAssetsCents += balCents
				assets = append(assets, BalanceSheetLine{
					AccountID: acc.ID, AccountCode: acc.Code, AccountName: acc.Name,
					SubType: acc.SubType, IsContra: false, Balance: models.Money{Cents: balCents},
				})
			}
		case "LIABILITY":
			if balCents == 0 && !acc.Active {
				continue
			}
			totalLiabilitiesCents += balCents
			liabilities = append(liabilities, BalanceSheetLine{
				AccountID: acc.ID, AccountCode: acc.Code, AccountName: acc.Name,
				SubType: acc.SubType, IsContra: acc.IsContra, Balance: models.Money{Cents: balCents},
			})
		case "EQUITY":
			if balCents == 0 && !acc.Active {
				continue
			}
			// Owner's Draw (3110) has DEBIT normal balance -> reduces Equity
			if acc.NormalBalance == "DEBIT" || acc.Code == "3110" {
				drawCents := acc.OpeningBalance.Cents + (d - cr)
				totalEquityCents -= drawCents
				equity = append(equity, BalanceSheetLine{
					AccountID: acc.ID, AccountCode: acc.Code, AccountName: acc.Name,
					SubType: acc.SubType, IsContra: true, Balance: models.Money{Cents: -drawCents},
				})
			} else {
				totalEquityCents += balCents
				equity = append(equity, BalanceSheetLine{
					AccountID: acc.ID, AccountCode: acc.Code, AccountName: acc.Name,
					SubType: acc.SubType, IsContra: acc.IsContra, Balance: models.Money{Cents: balCents},
				})
			}
		case "REVENUE":
			netIncomeCents += (cr - d)
		case "EXPENSE":
			netIncomeCents -= (d - cr)
		}
	}

	totalEquityWithNetCents := totalEquityCents + netIncomeCents
	liabPlusEqCents := totalLiabilitiesCents + totalEquityWithNetCents
	variance := totalAssetsCents - liabPlusEqCents

	return BalanceSheetReportData{
		AsOfDate:              asOfStr,
		Basis:                 basis,
		Assets:                assets,
		TotalAssets:           models.Money{Cents: totalAssetsCents},
		Liabilities:           liabilities,
		TotalLiabilities:      models.Money{Cents: totalLiabilitiesCents},
		Equity:                equity,
		NetIncome:             models.Money{Cents: netIncomeCents},
		TotalEquity:           models.Money{Cents: totalEquityWithNetCents},
		LiabilitiesPlusEquity: models.Money{Cents: liabPlusEqCents},
		IsBalanced:            variance == 0,
		VarianceCents:         variance,
	}, nil
}

// GetBalanceSheet computes Assets, Liabilities, Equity, and Current Net Income as of ?asOfDate=YYYY-MM-DD.
func GetBalanceSheet(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	asOfStr := c.Query("asOfDate")
	if asOfStr == "" {
		asOfStr = time.Now().Format("2006-01-02")
	}
	basis := resolveAccountingBasis(c)

	report, err := computeBalanceSheetData(asOfStr, basis)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch accounts"})
	}

	if compareAsOf := strings.TrimSpace(c.Query("compareAsOf")); compareAsOf != "" {
		if comp, cErr := computeBalanceSheetData(compareAsOf, basis); cErr == nil {
			byCode := make(map[string]models.Money, len(comp.Assets)+len(comp.Liabilities)+len(comp.Equity))
			for _, a := range comp.Assets {
				byCode[a.AccountCode] = a.Balance
			}
			for _, l := range comp.Liabilities {
				byCode[l.AccountCode] = l.Balance
			}
			for _, eq := range comp.Equity {
				byCode[eq.AccountCode] = eq.Balance
			}
			report.Comparison = &BalanceSheetComparison{
				AsOfDate:         compareAsOf,
				TotalAssets:      comp.TotalAssets,
				TotalLiabilities: comp.TotalLiabilities,
				TotalEquity:      comp.TotalEquity,
				NetIncome:        comp.NetIncome,
				AccountsByCode:   byCode,
			}
		}
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}

// CustomerIncomeItem represents revenue attributed to a customer (or unassigned direct revenue deposits).
type CustomerIncomeItem struct {
	CustomerID     *uint        `json:"customerId,omitempty"`
	CustomerName   string       `json:"customerName"`
	InvoiceCount   int          `json:"invoiceCount"`
	GrossInvoiced  models.Money `json:"grossInvoiced"`
	CreditMemos    models.Money `json:"creditMemos"`
	NetIncome      models.Money `json:"netIncome"`
	PercentOfTotal float64      `json:"percentOfTotal"`
	OpenBalance    models.Money `json:"openBalance"`
}

// CustomerIncomeReportData holds aggregated customer income metrics for a date range and accounting basis.
type CustomerIncomeReportData struct {
	StartDate     string               `json:"startDate"`
	EndDate       string               `json:"endDate"`
	Basis         string               `json:"basis"`
	TotalRevenue  models.Money         `json:"totalRevenue"`
	CustomerCount int                  `json:"customerCount"`
	Customers     []CustomerIncomeItem `json:"customers"`
}

func buildCustomerIncomeForRange(startDate, endDate, basis string) (*CustomerIncomeReportData, error) {
	if db.DB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	normBasis := "ACCRUAL"
	if strings.EqualFold(strings.TrimSpace(basis), "CASH") {
		normBasis = "CASH"
	}

	type custBucket struct {
		customerID   *uint
		customerName string
		invIDs       map[uint]bool
		grossCents   int64
		cmCents      int64
		netCents     int64
		openCents    int64
	}
	buckets := make(map[string]*custBucket)

	custByID := make(map[uint]models.Customer)
	custByName := make(map[string]models.Customer)
	if db.DB.Migrator().HasTable(&models.Customer{}) {
		var customers []models.Customer
		_ = db.DB.Find(&customers).Error
		for _, cu := range customers {
			custByID[cu.ID] = cu
			custByName[strings.ToLower(strings.TrimSpace(cu.Name))] = cu
		}
	}

	getBucket := func(custID *uint, rawName string) *custBucket {
		resolvedName := strings.TrimSpace(rawName)
		var resolvedID *uint
		if custID != nil {
			if cu, ok := custByID[*custID]; ok {
				idCopy := cu.ID
				resolvedID = &idCopy
				resolvedName = cu.Name
			} else {
				idCopy := *custID
				resolvedID = &idCopy
			}
		} else if resolvedName != "" {
			if cu, ok := custByName[strings.ToLower(resolvedName)]; ok {
				idCopy := cu.ID
				resolvedID = &idCopy
				resolvedName = cu.Name
			}
		}
		if resolvedName == "" {
			resolvedName = "Unassigned / Direct Deposits"
		}

		var key string
		if resolvedID != nil {
			key = fmt.Sprintf("id:%d", *resolvedID)
		} else {
			key = "name:" + strings.ToLower(resolvedName)
		}
		if b, exists := buckets[key]; exists {
			return b
		}
		b := &custBucket{
			customerID:   resolvedID,
			customerName: resolvedName,
			invIDs:       make(map[uint]bool),
		}
		buckets[key] = b
		return b
	}

	if normBasis == "ACCRUAL" {
		var invoices []models.Invoice
		iq := db.DB.Where("deleted_at IS NULL AND COALESCE(status, '') NOT IN ('DRAFT', 'VOID', 'VOIDED')")
		iq = ApplyDateRange(iq, "issue_date", startDate, endDate)
		if err := iq.Find(&invoices).Error; err != nil {
			return nil, fmt.Errorf("failed to load invoices for customer income: %w", err)
		}
		for _, inv := range invoices {
			subCents := inv.Subtotal.Cents
			if subCents == 0 && inv.TotalAmount.Cents > 0 {
				subCents = inv.TotalAmount.Cents - inv.TaxAmount.Cents
			}
			cmCents := inv.CreditMemoAmount.Cents
			netCents := subCents - cmCents
			b := getBucket(inv.CustomerID, inv.ClientName)
			b.invIDs[inv.ID] = true
			b.grossCents += subCents
			b.cmCents += cmCents
			b.netCents += netCents
		}
	} else {
		// CASH basis: InvoicePayment records within paid_date range (excluding sales tax proportion)
		invsWithPayments := make(map[uint]bool)
		if db.DB.Migrator().HasTable(&models.InvoicePayment{}) {
			var allPmtInvIDs []uint
			_ = db.DB.Model(&models.InvoicePayment{}).Distinct("invoice_id").Pluck("invoice_id", &allPmtInvIDs).Error
			for _, id := range allPmtInvIDs {
				invsWithPayments[id] = true
			}

			type payJoinRow struct {
				InvoiceID        uint         `gorm:"column:invoice_id"`
				CustomerID       *uint        `gorm:"column:customer_id"`
				ClientName       string       `gorm:"column:client_name"`
				GrossAmount      models.Money `gorm:"column:gross_amount"`
				InvTotal         models.Money `gorm:"column:inv_total"`
				InvTax           models.Money `gorm:"column:inv_tax"`
				CreditMemoAmount models.Money `gorm:"column:credit_memo_amount"`
			}
			var pRows []payJoinRow
			pq := db.DB.Table("invoice_payments ip").
				Select("ip.invoice_id, i.customer_id, i.client_name, ip.gross_amount, i.total_amount as inv_total, i.tax_amount as inv_tax, i.credit_memo_amount").
				Joins("JOIN invoices i ON i.id = ip.invoice_id").
				Where("i.deleted_at IS NULL AND COALESCE(i.status, '') NOT IN ('DRAFT', 'VOID', 'VOIDED')")
			pq = ApplyDateRange(pq, "ip.paid_date", startDate, endDate)
			if err := pq.Scan(&pRows).Error; err != nil {
				return nil, fmt.Errorf("failed to load invoice payments for customer income: %w", err)
			}
			for _, p := range pRows {
				gross := p.GrossAmount.Abs().Cents
				revCents := gross
				invTot := p.InvTotal.Abs().Cents
				invTax := p.InvTax.Abs().Cents
				if invTax > 0 && invTot > 0 {
					taxPart := (gross*invTax + invTot/2) / invTot
					revCents = gross - taxPart
				}
				b := getBucket(p.CustomerID, p.ClientName)
				b.invIDs[p.InvoiceID] = true
				b.grossCents += revCents
				b.netCents += revCents
			}
		}

		// Legacy PAID invoices without InvoicePayment rows
		var legacyPaid []models.Invoice
		lq := db.DB.Where("deleted_at IS NULL AND status = 'PAID' AND paid_date IS NOT NULL AND amount_paid > 0")
		lq = ApplyDateRange(lq, "paid_date", startDate, endDate)
		_ = lq.Find(&legacyPaid).Error
		for _, inv := range legacyPaid {
			if invsWithPayments[inv.ID] {
				continue
			}
			paid := inv.AmountPaid.Abs().Cents
			revCents := paid
			invTot := inv.TotalAmount.Abs().Cents
			invTax := inv.TaxAmount.Abs().Cents
			if invTax > 0 && invTot > 0 {
				taxPart := (paid*invTax + invTot/2) / invTot
				revCents = paid - taxPart
			}
			b := getBucket(inv.CustomerID, inv.ClientName)
			b.invIDs[inv.ID] = true
			b.grossCents += revCents
			b.netCents += revCents
		}
	}

	// Categorized REVENUE bank deposits not matched to an invoice
	type directDepositRow struct {
		Amount models.Money `gorm:"column:amount"`
	}
	var deposits []directDepositRow
	dq := db.DB.Table("bank_transactions bt").
		Select("bt.amount").
		Joins("JOIN chart_accounts ca ON ca.id = bt.category_account_id").
		Where(inBooksClauseBT).
		Where("ca.type = 'REVENUE'").
		Where("bt.amount > 0").
		Where("COALESCE(bt.allocation_status, '') != 'INVOICE_MATCHED'")
	if db.DB.Migrator().HasTable(&models.InvoicePayment{}) {
		dq = dq.Where("bt.id NOT IN (SELECT bank_transaction_id FROM invoice_payments WHERE bank_transaction_id IS NOT NULL)")
	}
	if db.DB.Migrator().HasTable(&models.Invoice{}) {
		dq = dq.Where("bt.id NOT IN (SELECT bank_transaction_id FROM invoices WHERE bank_transaction_id IS NOT NULL AND deleted_at IS NULL)")
	}
	dq = ApplyDateRange(dq, "bt.date", startDate, endDate)
	if err := dq.Scan(&deposits).Error; err != nil {
		return nil, fmt.Errorf("failed to load direct deposits for customer income: %w", err)
	}
	if len(deposits) > 0 {
		unassigned := getBucket(nil, "Unassigned / Direct Deposits")
		for _, d := range deposits {
			unassigned.grossCents += d.Amount.Cents
			unassigned.netCents += d.Amount.Cents
		}
	}

	// Open A/R balances per customer across all active open invoices
	var openInvs []models.Invoice
	_ = db.DB.Where("deleted_at IS NULL AND balance_due > 0 AND COALESCE(status, '') NOT IN ('DRAFT', 'PAID', 'VOID', 'VOIDED')").Find(&openInvs).Error
	for _, inv := range openInvs {
		b := getBucket(inv.CustomerID, inv.ClientName)
		b.openCents += inv.BalanceDue.Cents
	}

	var totalRevenueCents int64
	items := make([]CustomerIncomeItem, 0, len(buckets))
	for _, b := range buckets {
		if b.grossCents == 0 && b.cmCents == 0 && b.netCents == 0 && b.openCents == 0 && len(b.invIDs) == 0 {
			continue
		}
		totalRevenueCents += b.netCents
		items = append(items, CustomerIncomeItem{
			CustomerID:    b.customerID,
			CustomerName:  b.customerName,
			InvoiceCount:  len(b.invIDs),
			GrossInvoiced: models.Money{Cents: b.grossCents},
			CreditMemos:   models.Money{Cents: b.cmCents},
			NetIncome:     models.Money{Cents: b.netCents},
			OpenBalance:   models.Money{Cents: b.openCents},
		})
	}

	// Sort descending by NetIncome, then CustomerName ascending for determinism
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].NetIncome.Cents > items[i].NetIncome.Cents ||
				(items[j].NetIncome.Cents == items[i].NetIncome.Cents && items[j].CustomerName < items[i].CustomerName) {
				items[i], items[j] = items[j], items[i]
			}
		}
	}

	if totalRevenueCents != 0 {
		for i := range items {
			items[i].PercentOfTotal = float64(items[i].NetIncome.Cents*10000/totalRevenueCents) / 100.0
		}
	}

	return &CustomerIncomeReportData{
		StartDate:     startDate,
		EndDate:       endDate,
		Basis:         normBasis,
		TotalRevenue:  models.Money{Cents: totalRevenueCents},
		CustomerCount: len(items),
		Customers:     items,
	}, nil
}

// GetCustomerIncomeReport serves GET /api/reports/customer-income.
func GetCustomerIncomeReport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	basis := resolveAccountingBasis(c)

	report, err := buildCustomerIncomeForRange(startDate, endDate, basis)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}

// APAgingExpenseItem represents one unpaid/partially paid vendor bill in A/P Aging.
type APAgingExpenseItem struct {
	ID            uint         `json:"id"`
	Vendor        string       `json:"vendor"`
	VendorID      *uint        `json:"vendorId,omitempty"`
	Description   string       `json:"description"`
	BillDate      string       `json:"billDate"`
	DueDate       string       `json:"dueDate"`
	TotalAmount   models.Money `json:"totalAmount"`
	AmountPaid    models.Money `json:"amountPaid"`
	BalanceDue    models.Money `json:"balanceDue"`
	DaysOverdue   int          `json:"daysOverdue"`
	PaymentStatus string       `json:"paymentStatus"`
}

// APAgingBucket groups unpaid vendor bills by days past due.
type APAgingBucket struct {
	BucketName  string               `json:"bucketName"`
	TotalAmount models.Money         `json:"totalAmount"`
	Count       int64                `json:"count"`
	Expenses    []APAgingExpenseItem `json:"expenses"`
}

// APAgingReportData holds the full A/P Aging snapshot as of a given date.
type APAgingReportData struct {
	AsOfDate      string          `json:"asOfDate"`
	Basis         string          `json:"basis"`
	TotalPayables models.Money    `json:"totalPayables"`
	TotalCurrent  models.Money    `json:"totalCurrent"`
	TotalOverdue  models.Money    `json:"totalOverdue"`
	BillCount     int             `json:"billCount"`
	Buckets       []APAgingBucket `json:"buckets"`
}

func buildAPAgingDataForDate(asOfStr, basis string) (APAgingReportData, error) {
	asOf := time.Now()
	if asOfStr != "" {
		if t, err := parseDateFlexible(asOfStr); err == nil {
			asOf = t
		}
	}

	asOfDayStr := truncateToDay(asOf).Format("2006-01-02")

	var bills []models.Expense
	apQ := db.DB.Where("deleted_at IS NULL AND COALESCE(ledger_status, 'POSTED') != 'DRAFT' AND COALESCE(payment_status, 'PAID') IN ('UNPAID', 'PARTIALLY_PAID') AND balance_due > 0").
		Where(inBooksClause)
	apQ = ApplyDateRange(apQ, "timestamp", "", asOfDayStr)
	if err := apQ.Order("due_date ASC, timestamp ASC").Find(&bills).Error; err != nil {
		return APAgingReportData{}, fmt.Errorf("failed to fetch A/P bills: %w", err)
	}

	currentB := APAgingBucket{BucketName: "Current (Not Due)", Expenses: []APAgingExpenseItem{}}
	b1_30 := APAgingBucket{BucketName: "1 - 30 Days Overdue", Expenses: []APAgingExpenseItem{}}
	b31_60 := APAgingBucket{BucketName: "31 - 60 Days Overdue", Expenses: []APAgingExpenseItem{}}
	b61_90 := APAgingBucket{BucketName: "61 - 90 Days Overdue", Expenses: []APAgingExpenseItem{}}
	b90plus := APAgingBucket{BucketName: "90+ Days Overdue", Expenses: []APAgingExpenseItem{}}

	var totalPayables, totalCurrent, totalOverdue models.Money
	for _, b := range bills {
		due := b.Timestamp
		if b.DueDate != nil && !b.DueDate.IsZero() {
			due = *b.DueDate
		}
		daysOverdue := arDaysPastDue(due, asOf)
		bal := b.BalanceDue
		if bal.Cents <= 0 {
			bal = b.Amount.Sub(b.AmountPaid)
		}
		totalPayables = totalPayables.Add(bal)

		item := APAgingExpenseItem{
			ID:            b.ID,
			Vendor:        b.Vendor,
			VendorID:      b.VendorID,
			Description:   b.Description,
			BillDate:      b.Timestamp.Format("2006-01-02"),
			DueDate:       due.Format("2006-01-02"),
			TotalAmount:   b.Amount,
			AmountPaid:    b.AmountPaid,
			BalanceDue:    bal,
			DaysOverdue:   daysOverdue,
			PaymentStatus: b.PaymentStatus,
		}

		switch {
		case daysOverdue <= 0:
			currentB.TotalAmount = currentB.TotalAmount.Add(bal)
			currentB.Count++
			currentB.Expenses = append(currentB.Expenses, item)
			totalCurrent = totalCurrent.Add(bal)
		case daysOverdue <= 30:
			b1_30.TotalAmount = b1_30.TotalAmount.Add(bal)
			b1_30.Count++
			b1_30.Expenses = append(b1_30.Expenses, item)
			totalOverdue = totalOverdue.Add(bal)
		case daysOverdue <= 60:
			b31_60.TotalAmount = b31_60.TotalAmount.Add(bal)
			b31_60.Count++
			b31_60.Expenses = append(b31_60.Expenses, item)
			totalOverdue = totalOverdue.Add(bal)
		case daysOverdue <= 90:
			b61_90.TotalAmount = b61_90.TotalAmount.Add(bal)
			b61_90.Count++
			b61_90.Expenses = append(b61_90.Expenses, item)
			totalOverdue = totalOverdue.Add(bal)
		default:
			b90plus.TotalAmount = b90plus.TotalAmount.Add(bal)
			b90plus.Count++
			b90plus.Expenses = append(b90plus.Expenses, item)
			totalOverdue = totalOverdue.Add(bal)
		}
	}

	return APAgingReportData{
		AsOfDate:      asOfDayStr,
		Basis:         basis,
		TotalPayables: totalPayables,
		TotalCurrent:  totalCurrent,
		TotalOverdue:  totalOverdue,
		BillCount:     len(bills),
		Buckets:       []APAgingBucket{currentB, b1_30, b31_60, b61_90, b90plus},
	}, nil
}

// GetAPAgingReport compiles Accounts Payable aging across Current / 1-30 / 31-60 / 61-90 / 90+ buckets.
func GetAPAgingReport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not available"})
	}
	report, err := buildAPAgingDataForDate(c.Query("asOfDate"), resolveAccountingBasis(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch A/P bills"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}

// GetGeneralLedgerReport returns chronological JournalEntry postings with lines for audit & accountant export.
func GetGeneralLedgerReport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	accountId := c.Query("accountId")
	rawBasis := strings.ToUpper(strings.TrimSpace(c.Query("basis")))
	basis := rawBasis
	if basis != "ALL" {
		basis = resolveAccountingBasis(c)
	}

	if !db.DB.Migrator().HasTable(&models.JournalEntry{}) {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"status":  "success",
			"basis":   basis,
			"entries": []models.JournalEntry{},
		})
	}

	utils.EnsureMissingJournalEntriesSynced(db.DB)
	q := db.DB.Model(&models.JournalEntry{}).
		Where("COALESCE(status, 'POSTED') != 'VOIDED'").
		Preload("Lines", func(tx *gorm.DB) *gorm.DB {
			return tx.Order("line_order ASC, id ASC")
		}).
		Preload("Lines.ChartAccount")
	if basis != "ALL" {
		q = q.Where("COALESCE(basis_scope, 'BOTH') IN ?", glBasisFilter(basis))
	}
	q = ApplyDateRange(q, "entry_date", startDate, endDate)

	if accountId != "" {
		if parsedID, err := strconv.ParseUint(accountId, 10, 32); err == nil {
			q = q.Where("id IN (SELECT journal_entry_id FROM journal_lines WHERE chart_account_id = ?)", uint(parsedID))
		}
	}

	var entries []models.JournalEntry
	if err := q.Order("entry_date ASC, id ASC").Find(&entries).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch general ledger"})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"basis":   basis,
		"entries": entries,
	})
}

// GetAvailableTaxYears returns the current year plus all prior years that have
// active transactions, expenses, or invoices, sorted descending. Future years are excluded.
func GetAvailableTaxYears(c fiber.Ctx) error {
	currentYear := time.Now().Year()
	yearSet := map[int]bool{currentYear: true}

	if db.DB != nil {
		isPostgres := db.DB.Dialector != nil && db.DB.Dialector.Name() == "postgres"
		extractYear := func(table, col, where string) {
			if !db.DB.Migrator().HasTable(table) {
				return
			}
			expr := fmt.Sprintf("CAST(strftime('%%Y', %s) AS INTEGER)", col)
			if isPostgres {
				expr = fmt.Sprintf("EXTRACT(YEAR FROM %s)::int", col)
			}
			var years []int
			q := db.DB.Table(table).Select("DISTINCT " + expr)
			if where != "" {
				q = q.Where(where)
			}
			if err := q.Pluck(expr, &years).Error; err == nil {
				for _, y := range years {
					if y > 1900 && y <= currentYear {
						yearSet[y] = true
					}
				}
			}
		}

		extractYear("bank_transactions", "date", inBooksClause)
		extractYear("expenses", "timestamp", inBooksClause)
		extractYear("invoices", "issue_date", inBooksClause)
	}

	years := make([]int, 0, len(yearSet))
	for y := range yearSet {
		years = append(years, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(years)))

	return c.JSON(fiber.Map{
		"years": years,
	})
}

type salesTaxJurisdictionRow struct {
	TaxRateID    *uint        `json:"taxRateId,omitempty"`
	Code         string       `json:"code"`
	Name         string       `json:"name"`
	Jurisdiction string       `json:"jurisdiction"`
	Agency       string       `json:"agency"`
	RatePercent  float64      `json:"ratePercent"`
	IsTaxExempt  bool         `json:"isTaxExempt"`
	InvoiceCount int          `json:"invoiceCount"`
	TaxableSales models.Money `json:"taxableSales"`
	ExemptSales  models.Money `json:"exemptSales"`
	TaxCollected models.Money `json:"taxCollected"`
}

// SalesTaxLiabilityReportData holds jurisdiction-level sales tax liability totals.
type SalesTaxLiabilityReportData struct {
	StartDate         string                    `json:"startDate"`
	EndDate           string                    `json:"endDate"`
	Basis             string                    `json:"basis"`
	TotalTaxableSales models.Money              `json:"totalTaxableSales"`
	TotalExemptSales  models.Money              `json:"totalExemptSales"`
	TotalTaxCollected models.Money              `json:"totalTaxCollected"`
	Jurisdictions     []salesTaxJurisdictionRow `json:"jurisdictions"`
}

func buildSalesTaxLiabilityForRange(startStr, endStr, basis string) (SalesTaxLiabilityReportData, error) {
	if db.DB == nil {
		return SalesTaxLiabilityReportData{}, fmt.Errorf("database not initialized")
	}
	normBasis := "ACCRUAL"
	if strings.EqualFold(strings.TrimSpace(basis), "CASH") {
		normBasis = "CASH"
	}

	var startTime, endTime *time.Time
	if startStr != "" {
		if t, err := parseDateFlexible(startStr); err == nil {
			s := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			startTime = &s
		}
	}
	if endStr != "" {
		if t, err := parseDateFlexible(endStr); err == nil {
			e := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, time.UTC)
			endTime = &e
		}
	}

	inDateRange := func(dt time.Time) bool {
		if startTime != nil && dt.Before(*startTime) {
			return false
		}
		if endTime != nil && dt.After(*endTime) {
			return false
		}
		return true
	}

	var invoices []models.Invoice
	if err := db.DB.
		Preload("CustomerRef").
		Preload("LineItems.TaxRate").
		Preload("Payments").
		Where("deleted_at IS NULL AND status NOT IN ('DRAFT', 'VOID') AND COALESCE(review_status, 'APPROVED') NOT IN ('IGNORED', 'DELETED', 'PENDING')").
		Order("issue_date ASC, id ASC").
		Find(&invoices).Error; err != nil {
		return SalesTaxLiabilityReportData{}, fmt.Errorf("failed to query invoices for sales tax report: %w", err)
	}

	type accKey struct {
		Jurisdiction string
		Agency       string
		RateName     string
		RatePercent  float64
		IsTaxExempt  bool
	}
	buckets := make(map[accKey]*salesTaxJurisdictionRow)
	seenInvoices := make(map[accKey]map[uint]bool)

	addToBucket := func(k accKey, taxRateID *uint, code string, invID uint, taxableCents, exemptCents, taxCents int64) {
		row, ok := buckets[k]
		if !ok {
			row = &salesTaxJurisdictionRow{
				TaxRateID:    taxRateID,
				Code:         code,
				Name:         k.RateName,
				Jurisdiction: k.Jurisdiction,
				Agency:       k.Agency,
				RatePercent:  k.RatePercent,
				IsTaxExempt:  k.IsTaxExempt,
			}
			buckets[k] = row
			seenInvoices[k] = make(map[uint]bool)
		}
		row.TaxableSales.Cents += taxableCents
		row.ExemptSales.Cents += exemptCents
		row.TaxCollected.Cents += taxCents
		if !seenInvoices[k][invID] {
			seenInvoices[k][invID] = true
			row.InvoiceCount++
		}
	}

	var totalTaxableCents, totalExemptCents, totalTaxCollectedCents int64

	for _, inv := range invoices {
		totalCents := inv.TotalAmount.Abs().Cents
		if totalCents <= 0 {
			continue
		}

		weightNum := totalCents
		weightDen := totalCents
		if normBasis == "CASH" {
			var paidInRange int64
			for _, p := range inv.Payments {
				if inDateRange(p.PaidDate) {
					paidInRange += p.GrossAmount.Abs().Cents
				}
			}
			if paidInRange <= 0 && inv.PaidDate != nil && len(inv.Payments) == 0 && inDateRange(*inv.PaidDate) {
				paidInRange = inv.AmountPaid.Abs().Cents
				if paidInRange <= 0 && inv.Status == "PAID" {
					paidInRange = totalCents
				}
			}
			if paidInRange <= 0 {
				continue
			}
			if paidInRange > totalCents {
				paidInRange = totalCents
			}
			weightNum = paidInRange
		} else {
			if !inDateRange(inv.IssueDate) {
				continue
			}
		}

		scaleCents := func(cents int64) int64 {
			if weightNum == weightDen {
				return cents
			}
			return int64(math.Round(float64(cents) * float64(weightNum) / float64(weightDen)))
		}

		customerExempt := inv.CustomerRef != nil && inv.CustomerRef.IsTaxExempt

		hasLineRates := false
		for _, ili := range inv.LineItems {
			if ili.TaxRateID != nil || ili.TaxAmount.Cents > 0 {
				hasLineRates = true
				break
			}
		}

		if hasLineRates && len(inv.LineItems) > 0 {
			for _, ili := range inv.LineItems {
				lineSales := scaleCents(ili.Amount.Abs().Cents)
				lineTax := scaleCents(ili.TaxAmount.Abs().Cents)
				if ili.TaxRate != nil {
					isEx := customerExempt || !ili.IsTaxable || ili.TaxRate.IsTaxExempt || ili.TaxRate.RatePercent <= 0
					trID := ili.TaxRate.ID
					k := accKey{
						Jurisdiction: ili.TaxRate.Jurisdiction,
						Agency:       ili.TaxRate.Agency,
						RateName:     ili.TaxRate.Name,
						RatePercent:  ili.TaxRate.RatePercent,
						IsTaxExempt:  isEx,
					}
					if isEx {
						totalExemptCents += lineSales
						addToBucket(k, &trID, ili.TaxRate.Code, inv.ID, 0, lineSales, 0)
					} else {
						totalTaxableCents += lineSales
						totalTaxCollectedCents += lineTax
						addToBucket(k, &trID, ili.TaxRate.Code, inv.ID, lineSales, 0, lineTax)
					}
				} else {
					totalExemptCents += lineSales
					k := accKey{
						Jurisdiction: "Exempt / Untaxed Lines",
						Agency:       "—",
						RateName:     "Tax Exempt / Non-Taxable",
						RatePercent:  0,
						IsTaxExempt:  true,
					}
					addToBucket(k, nil, "EXEMPT", inv.ID, 0, lineSales, 0)
				}
			}
			continue
		}

		subCents := inv.Subtotal.Abs().Cents
		if subCents == 0 && totalCents >= inv.TaxAmount.Abs().Cents {
			subCents = totalCents - inv.TaxAmount.Abs().Cents
		}
		scaledSub := scaleCents(subCents)
		scaledTax := scaleCents(inv.TaxAmount.Abs().Cents)
		if customerExempt || (inv.TaxRate <= 0 && scaledTax == 0) {
			totalExemptCents += scaledSub
			k := accKey{
				Jurisdiction: "General / Untaxed",
				Agency:       "—",
				RateName:     "Untaxed / Zero Rate",
				RatePercent:  0,
				IsTaxExempt:  true,
			}
			addToBucket(k, nil, "EXEMPT", inv.ID, 0, scaledSub, 0)
		} else {
			totalTaxableCents += scaledSub
			totalTaxCollectedCents += scaledTax
			k := accKey{
				Jurisdiction: "General / Flat Invoice Tax",
				Agency:       "Invoice Header Rate",
				RateName:     fmt.Sprintf("Flat %.2f%%", inv.TaxRate),
				RatePercent:  inv.TaxRate,
				IsTaxExempt:  false,
			}
			addToBucket(k, nil, "FLAT", inv.ID, scaledSub, 0, scaledTax)
		}
	}

	rows := make([]salesTaxJurisdictionRow, 0, len(buckets))
	for _, r := range buckets {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Jurisdiction != rows[j].Jurisdiction {
			return rows[i].Jurisdiction < rows[j].Jurisdiction
		}
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].RatePercent < rows[j].RatePercent
	})

	return SalesTaxLiabilityReportData{
		StartDate:         startStr,
		EndDate:           endStr,
		Basis:             normBasis,
		TotalTaxableSales: models.NewMoneyFromCents(totalTaxableCents),
		TotalExemptSales:  models.NewMoneyFromCents(totalExemptCents),
		TotalTaxCollected: models.NewMoneyFromCents(totalTaxCollectedCents),
		Jurisdictions:     rows,
	}, nil
}

// GetSalesTaxLiabilityReport compiles jurisdiction-level sales tax liability for ACCRUAL or CASH basis.
func GetSalesTaxLiabilityReport(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	basis := resolveAccountingBasis(c)
	startStr := strings.TrimSpace(c.Query("startDate"))
	endStr := strings.TrimSpace(c.Query("endDate"))

	report, err := buildSalesTaxLiabilityForRange(startStr, endStr, basis)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to query invoices for sales tax report"})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
		"report": report,
	})
}
