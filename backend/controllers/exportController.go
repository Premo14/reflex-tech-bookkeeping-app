package controllers

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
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

// sanitizeCSVCell neutralizes CSV formula injection attacks by prefixing
// any cell starting with '=', '+', '-', '@', '\t', or '\r' with a single quote.
func sanitizeCSVCell(v string) string {
	if len(v) == 0 {
		return v
	}
	trimmed := strings.TrimSpace(v)
	if len(trimmed) > 0 {
		first := trimmed[0]
		if first == '=' || first == '+' || first == '-' || first == '@' || first == '\t' || first == '\r' {
			return "'" + v
		}
	}
	if v[0] == '\t' || v[0] == '\r' {
		return "'" + v
	}
	return v
}

// sendJSONExport writes data as a pretty-printed JSON attachment named <prefix>-YYYY-MM-DD.json.
func sendJSONExport(c fiber.Ctx, data interface{}, prefix string) error {
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to serialize JSON export"})
	}
	filename := fmt.Sprintf("%s-%s.json", prefix, time.Now().Format("2006-01-02"))
	c.Set("Content-Type", "application/json; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(raw)
}

// ExportTransactionsCSV streams all bank transactions for the filtered range as CSV (or JSON with ?format=json).
func ExportTransactionsCSV(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	accountId := c.Query("accountId")
	search := strings.TrimSpace(c.Query("search"))

	query := db.DB.Model(&models.BankTransaction{}).Where(inBooksClause)
	query = ApplyDateRange(query, "date", startDate, endDate)

	if accountId != "" {
		parsedID, err := strconv.ParseUint(accountId, 10, 32)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid accountId"})
		}
		accountIDs := GetAccountAndDescendantIDs(uint(parsedID))
		query = query.Where("chart_account_id IN ? OR category_account_id IN ?", accountIDs, accountIDs)
	}

	if search != "" {
		like := "%" + strings.ToLower(search) + "%"
		if val, err := strconv.ParseFloat(strings.TrimPrefix(search, "$"), 64); err == nil {
			absDollars := models.NewMoney(val).Abs().Dollars()
			query = query.Where("LOWER(description) LIKE ? OR LOWER(notes) LIKE ? OR LOWER(fit_id) LIKE ? OR ABS(ABS(amount) - ?) < 0.005", like, like, like, absDollars)
		} else {
			query = query.Where("LOWER(description) LIKE ? OR LOWER(notes) LIKE ? OR LOWER(fit_id) LIKE ?", like, like, like)
		}
	}

	var txs []models.BankTransaction
	if err := query.Order("date DESC").Preload("ChartAccount").Preload("Category").Find(&txs).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch transactions"})
	}
	if strings.EqualFold(c.Query("format"), "json") {
		return sendJSONExport(c, txs, "bank-transactions")
	}

	buf := new(bytes.Buffer)
	buf.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(buf)

	// CSV Header
	_ = writer.Write([]string{
		"Date",
		"Description",
		"Amount",
		"Type",
		"Bank Account Code",
		"Bank Account Name",
		"Category Code",
		"Category Name",
		"Allocation Status",
		"Review Status",
		"Notes",
	})

	for _, tx := range txs {
		dateStr := tx.Date.Format("2006-01-02")
		bankCode := ""
		bankName := ""
		if tx.ChartAccount != nil {
			bankCode = tx.ChartAccount.Code
			bankName = tx.ChartAccount.Name
		}
		catCode := ""
		catName := ""
		if tx.Category != nil {
			catCode = tx.Category.Code
			catName = tx.Category.Name
		}
		allocStatus := tx.AllocationStatus
		if allocStatus == "" {
			if tx.Amount.Cents >= 0 {
				allocStatus = "BALANCED"
			} else {
				allocStatus = "UNLINKED"
			}
		}

		_ = writer.Write([]string{
			dateStr,
			sanitizeCSVCell(tx.Description),
			fmt.Sprintf("%.2f", tx.Amount.Dollars()),
			sanitizeCSVCell(tx.TransactionType),
			sanitizeCSVCell(bankCode),
			sanitizeCSVCell(bankName),
			sanitizeCSVCell(catCode),
			sanitizeCSVCell(catName),
			sanitizeCSVCell(allocStatus),
			sanitizeCSVCell(tx.ReviewStatus),
			sanitizeCSVCell(tx.Notes),
		})
	}
	writer.Flush()

	filename := fmt.Sprintf("bank-transactions-%s.csv", time.Now().Format("2006-01-02"))
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(buf.Bytes())
}

// ExportExpensesCSV streams all expenses for the filtered range as CSV.
func ExportExpensesCSV(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	accountId := c.Query("accountId")
	search := strings.TrimSpace(c.Query("search"))

	query := db.DB.Model(&models.Expense{}).Where(inBooksClause)
	query = ApplyDateRange(query, "timestamp", startDate, endDate)

	if accountId != "" {
		parsedID, err := strconv.ParseUint(accountId, 10, 32)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid accountId"})
		}
		accountIDs := GetAccountAndDescendantIDs(uint(parsedID))
		query = query.Where(
			"chart_account_id IN ? OR id IN (SELECT ebt.expense_id FROM expense_bank_transactions ebt JOIN bank_transactions bt ON bt.id = ebt.bank_transaction_id WHERE ebt.status = 'confirmed' AND bt.chart_account_id IN ?)",
			accountIDs, accountIDs,
		)
	}

	if search != "" {
		like := "%" + strings.ToLower(search) + "%"
		if val, err := strconv.ParseFloat(strings.TrimPrefix(search, "$"), 64); err == nil {
			absDollars := models.NewMoney(val).Abs().Dollars()
			query = query.Where("LOWER(vendor) LIKE ? OR LOWER(description) LIKE ? OR LOWER(notes) LIKE ? OR ABS(amount - ?) < 0.005", like, like, like, absDollars)
		} else {
			query = query.Where("LOWER(vendor) LIKE ? OR LOWER(description) LIKE ? OR LOWER(notes) LIKE ?", like, like, like)
		}
	}

	var exps []models.Expense
	if err := query.Order("timestamp DESC").Preload("ChartAccount").Find(&exps).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch expenses"})
	}
	if strings.EqualFold(c.Query("format"), "json") {
		return sendJSONExport(c, exps, "expenses")
	}

	buf := new(bytes.Buffer)
	buf.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(buf)

	// CSV Header
	_ = writer.Write([]string{
		"Date",
		"Vendor",
		"Description",
		"Amount",
		"Tax Amount",
		"Tender",
		"Category Code",
		"Category Name",
		"Allocation Status",
		"Review Status",
		"Notes",
	})

	for _, exp := range exps {
		dateStr := exp.Timestamp.Format("2006-01-02")
		catCode := ""
		catName := ""
		if exp.ChartAccount != nil {
			catCode = exp.ChartAccount.Code
			catName = exp.ChartAccount.Name
		}
		allocStatus := exp.AllocationStatus
		if allocStatus == "" {
			if strings.EqualFold(exp.Tender, "cash") {
				allocStatus = "BALANCED"
			} else {
				allocStatus = "UNLINKED"
			}
		}

		_ = writer.Write([]string{
			dateStr,
			sanitizeCSVCell(exp.Vendor),
			sanitizeCSVCell(exp.Description),
			fmt.Sprintf("%.2f", exp.Amount.Dollars()),
			fmt.Sprintf("%.2f", exp.TaxAmount.Dollars()),
			sanitizeCSVCell(exp.Tender),
			sanitizeCSVCell(catCode),
			sanitizeCSVCell(catName),
			sanitizeCSVCell(allocStatus),
			sanitizeCSVCell(exp.ReviewStatus),
			sanitizeCSVCell(exp.Notes),
		})
	}
	writer.Flush()

	filename := fmt.Sprintf("expenses-%s.csv", time.Now().Format("2006-01-02"))
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(buf.Bytes())
}

var safeFileNameRegex = regexp.MustCompile(`[^a-zA-Z0-9_\-\.]`)

func sanitizePathSegment(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	s = safeFileNameRegex.ReplaceAllString(s, "")
	if s == "" {
		return "uncategorized"
	}
	return s
}

// ExportTaxPackZip bundles the Schedule C tax summary, full transaction register,
// and all underlying receipt files organized by tax line into a single ZIP archive.
func ExportTaxPackZip(c fiber.Ctx) error {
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

	report, err := BuildScheduleCData(startDate, endDate, year)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to compile tax pack data: " + err.Error(),
		})
	}

	zipBuf := new(bytes.Buffer)
	zw := zip.NewWriter(zipBuf)

	basis := resolveAccountingBasis(c)

	// --- 1. Schedule_C_Tax_Summary.csv ---
	summaryBuf := new(bytes.Buffer)
	summaryBuf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM
	sw := csv.NewWriter(summaryBuf)

	_ = sw.Write([]string{"IRS FORM 1040 SCHEDULE C - TAX SUMMARY"})
	_ = sw.Write([]string{"Accounting Basis: Cash Basis (IRS Schedule C)"})
	_ = sw.Write([]string{fmt.Sprintf("Tax Year: %d | Period: %s to %s", report.Year, report.StartDate, report.EndDate)})
	_ = sw.Write([]string{fmt.Sprintf("Generated: %s", time.Now().Format("2006-01-02 15:04:05"))})
	_ = sw.Write([]string{})

	// Part I: Income
	_ = sw.Write([]string{"PART I: INCOME", "LINE NUMBER", "AMOUNT"})
	_ = sw.Write([]string{"Gross receipts or sales", "Line 1", fmt.Sprintf("%.2f", report.GrossReceipts.Dollars())})
	_ = sw.Write([]string{"Returns and allowances", "Line 2", fmt.Sprintf("%.2f", report.ReturnsAndAllowances.Dollars())})
	_ = sw.Write([]string{"Net receipts (Line 1 - Line 2)", "Line 3", fmt.Sprintf("%.2f", report.NetReceipts.Dollars())})
	_ = sw.Write([]string{"Cost of goods sold", "Line 4", fmt.Sprintf("%.2f", report.CostOfGoodsSold.Dollars())})
	_ = sw.Write([]string{"Gross profit (Line 3 - Line 4)", "Line 5", fmt.Sprintf("%.2f", report.GrossProfit.Dollars())})
	_ = sw.Write([]string{"Other income (interest, credits, etc.)", "Line 6", fmt.Sprintf("%.2f", report.OtherIncome.Dollars())})
	_ = sw.Write([]string{"Gross income (Line 5 + Line 6)", "Line 7", fmt.Sprintf("%.2f", report.GrossIncome.Dollars())})
	_ = sw.Write([]string{})

	// Part II: Expenses
	_ = sw.Write([]string{"PART II: EXPENSES", "LINE NUMBER", "GROSS AMOUNT", "DEDUCTIBLE %", "ALLOWABLE DEDUCTION"})
	for _, l := range report.ExpenseLines {
		_ = sw.Write([]string{
			sanitizeCSVCell(l.LineName),
			sanitizeCSVCell(l.LineNumber),
			fmt.Sprintf("%.2f", l.GrossAmount.Dollars()),
			fmt.Sprintf("%.0f%%", l.DeductiblePercent),
			fmt.Sprintf("%.2f", l.DeductibleAmount.Dollars()),
		})
	}
	_ = sw.Write([]string{})
	_ = sw.Write([]string{"TOTAL EXPENSES", "Line 28", fmt.Sprintf("%.2f", report.TotalExpensesGross.Dollars()), "", fmt.Sprintf("%.2f", report.TotalExpensesDeductible.Dollars())})
	_ = sw.Write([]string{"Nondeductible 50% Meals (IRS Limit)", "Line 24b Adj", fmt.Sprintf("%.2f", report.NondeductibleMeals.Dollars()), "", "0.00"})
	_ = sw.Write([]string{"NET PROFIT OR (LOSS)", "Line 31", "", "", fmt.Sprintf("%.2f", report.NetProfitOrLoss.Dollars())})

	// Part III: Form 1040-ES Quarterly Estimates & Schedule SE
	if report.NetProfitOrLoss.Dollars() >= 400.0 {
		_ = sw.Write([]string{})
		_ = sw.Write([]string{"ESTIMATED TAXES & SCHEDULE SE (FORM 1040-ES)", "TAX CODE", "AMOUNT", "NOTES"})
		_ = sw.Write([]string{"Schedule SE Self-Employment Tax (15.3% on 92.35% net)", "Schedule SE", fmt.Sprintf("%.2f", report.SelfEmploymentTax.Dollars()), "Social Security + Medicare"})
		_ = sw.Write([]string{"Deductible 50% SE Tax", "1040 Sch 1 Line 15", fmt.Sprintf("%.2f", report.DeductibleSelfEmploymentTax.Dollars()), "Above-the-line AGI deduction"})
		_ = sw.Write([]string{"Estimated Federal Income Tax (~15% effective on net)", "1040 Est", fmt.Sprintf("%.2f", report.EstimatedIncomeTax.Dollars()), "Approximate federal income tax"})
		_ = sw.Write([]string{"Total Estimated Annual Tax Liability", "Total 1040-ES", fmt.Sprintf("%.2f", report.TotalEstimatedTax.Dollars()), "SE Tax + Income Tax"})
		_ = sw.Write([]string{"Quarterly Estimated Tax Payment", "Per Quarter", fmt.Sprintf("%.2f", report.EstimatedQuarterlyTax.Dollars()), "Payable quarterly to IRS"})
		for _, qd := range report.QuarterlyDeadlines {
			status := "Upcoming"
			if qd.IsPast {
				status = "Passed"
			}
			_ = sw.Write([]string{fmt.Sprintf("Quarterly Payment: %s (%s)", qd.Quarter, qd.Period), qd.DueDate, fmt.Sprintf("%.2f", qd.AmountDue.Dollars()), status})
		}
	}

	if report.UncategorizedExpenseAmount.Dollars() > 0 || report.UncategorizedIncomeAmount.Dollars() > 0 {
		_ = sw.Write([]string{})
		_ = sw.Write([]string{"CAUTION / SUSPENSE ITEMS REQUIRING ATTENTION BEFORE TAX FILING"})
		if report.UncategorizedExpenseAmount.Dollars() > 0 {
			_ = sw.Write([]string{"Uncategorized Expenses", "Suspense 9999", fmt.Sprintf("%.2f", report.UncategorizedExpenseAmount.Dollars())})
		}
		if report.UncategorizedIncomeAmount.Dollars() > 0 {
			_ = sw.Write([]string{"Uncategorized Deposits / Income", "Suspense 9998", fmt.Sprintf("%.2f", report.UncategorizedIncomeAmount.Dollars())})
		}
	}
	sw.Flush()

	fSummary, err := zw.Create(fmt.Sprintf("Schedule_C_Tax_Summary_%d.csv", report.Year))
	if err == nil {
		_, _ = fSummary.Write(summaryBuf.Bytes())
	}

	// --- 2. All_Transactions_Detailed.csv ---
	txBuf := new(bytes.Buffer)
	txBuf.WriteString("\xEF\xBB\xBF")
	tw := csv.NewWriter(txBuf)

	_ = tw.Write([]string{
		"Date",
		"Record Type",
		"Description / Vendor",
		"Amount ($)",
		"Tax Amount ($)",
		"Account Code",
		"Account Name",
		"Schedule C Line",
		"Status",
		"Reference / Notes",
	})

	// Bank transactions
	var txs []models.BankTransaction
	txQ := db.DB.Model(&models.BankTransaction{}).Where(inBooksClause).Preload("ChartAccount").Preload("Category")
	txQ = ApplyDateRange(txQ, "date", startDate, endDate)
	_ = txQ.Order("date ASC").Find(&txs).Error

	for _, t := range txs {
		catCode := ""
		catName := ""
		schedLine := ""
		if t.Category != nil {
			catCode = t.Category.Code
			catName = t.Category.Name
			schedLine = t.Category.ScheduleCLine
			if schedLine == "" {
				lNum, lName, _ := resolveScheduleCLine(*t.Category)
				schedLine = lNum + " - " + lName
			}
		}
		_ = tw.Write([]string{
			t.Date.Format("2006-01-02"),
			"BANK_TRANSACTION",
			sanitizeCSVCell(t.Description),
			fmt.Sprintf("%.2f", t.Amount.Dollars()),
			"0.00",
			sanitizeCSVCell(catCode),
			sanitizeCSVCell(catName),
			sanitizeCSVCell(schedLine),
			sanitizeCSVCell(t.AllocationStatus),
			sanitizeCSVCell(t.Notes),
		})
	}

	// Expenses
	var exps []models.Expense
	expQ := db.DB.Model(&models.Expense{}).Where(inBooksClause).Preload("ChartAccount").Preload("Receipts")
	expQ = ApplyDateRange(expQ, "timestamp", startDate, endDate)
	_ = expQ.Order("timestamp ASC").Find(&exps).Error

	receiptCount := 0
	for _, e := range exps {
		catCode := ""
		catName := ""
		schedLine := ""
		if e.ChartAccount != nil {
			catCode = e.ChartAccount.Code
			catName = e.ChartAccount.Name
			schedLine = e.ChartAccount.ScheduleCLine
			if schedLine == "" {
				lNum, lName, _ := resolveScheduleCLine(*e.ChartAccount)
				schedLine = lNum + " - " + lName
			}
		}
		_ = tw.Write([]string{
			e.Timestamp.Format("2006-01-02"),
			"EXPENSE_RECEIPT",
			sanitizeCSVCell(e.Vendor + " - " + e.Description),
			fmt.Sprintf("%.2f", e.Amount.Dollars()),
			fmt.Sprintf("%.2f", e.TaxAmount.Dollars()),
			sanitizeCSVCell(catCode),
			sanitizeCSVCell(catName),
			sanitizeCSVCell(schedLine),
			sanitizeCSVCell(e.AllocationStatus),
			sanitizeCSVCell(e.Notes),
		})
	}
	tw.Flush()

	for _, p := range []string{
		fmt.Sprintf("All_Transactions_%d.csv", report.Year),
		fmt.Sprintf("04_General_Ledger_And_Receipts/All_Transactions_%d.csv", report.Year),
	} {
		if fTxs, err := zw.Create(p); err == nil {
			_, _ = fTxs.Write(txBuf.Bytes())
		}
	}

	// Preserve legacy root Trial_Balance_<year>.csv alongside 01_Executive_Financials
	if tbLegacy, tbLegErr := BuildTrialBalanceDataGL(startDate, endDate, basis); tbLegErr == nil {
		if fTBLeg, cErr := zw.Create(fmt.Sprintf("Trial_Balance_%d.csv", report.Year)); cErr == nil {
			_, _ = fTBLeg.Write(formatTrialBalanceCSV(tbLegacy))
		}
	}

	// --- 2b. 01_Executive_Financials/ & 02_Tax_Workpapers/ & 03_Subledger_Schedules/ CPA Vault Bundle ---
	writeCSVToZip := func(zipPath string, writeRows func(w *csv.Writer)) {
		b := new(bytes.Buffer)
		b.WriteString("\xEF\xBB\xBF")
		cw := csv.NewWriter(b)
		writeRows(cw)
		cw.Flush()
		if f, cErr := zw.Create(zipPath); cErr == nil {
			_, _ = f.Write(b.Bytes())
		}
	}

	if tbReport, tbErr := BuildTrialBalanceDataGL(startDate, endDate, basis); tbErr == nil {
		writeCSVToZip(fmt.Sprintf("01_Executive_Financials/Adjusted_Trial_Balance_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{fmt.Sprintf("Adjusted Trial Balance (%s Basis)", basis)})
			_ = w.Write([]string{"Account Code", "Account Name", "Type", "Net Debit ($)", "Net Credit ($)"})
			for _, a := range tbReport.Accounts {
				_ = w.Write([]string{sanitizeCSVCell(a.AccountCode), sanitizeCSVCell(a.AccountName), sanitizeCSVCell(a.AccountType), fmt.Sprintf("%.2f", a.NetDebit.Dollars()), fmt.Sprintf("%.2f", a.NetCredit.Dollars())})
			}
			_ = w.Write([]string{"TOTAL", "", "", fmt.Sprintf("%.2f", tbReport.TotalDebit.Dollars()), fmt.Sprintf("%.2f", tbReport.TotalCredit.Dollars())})
		})
	}
	if plAcc, errAcc := buildProfitLossFromGL(db.DB, startDate, endDate, "ACCRUAL"); errAcc == nil {
		writeCSVToZip(fmt.Sprintf("01_Executive_Financials/Profit_And_Loss_Accrual_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Section", "Account Code", "Account Name", "Amount ($)"})
			for _, r := range plAcc.Revenue {
				_ = w.Write([]string{"REVENUE", sanitizeCSVCell(r.AccountCode), sanitizeCSVCell(r.AccountName), fmt.Sprintf("%.2f", r.Total.Dollars())})
			}
			for _, r := range plAcc.Expenses {
				_ = w.Write([]string{"EXPENSE", sanitizeCSVCell(r.AccountCode), sanitizeCSVCell(r.AccountName), fmt.Sprintf("%.2f", r.Total.Dollars())})
			}
			_ = w.Write([]string{"NET INCOME (ACCRUAL)", "", "", fmt.Sprintf("%.2f", plAcc.NetIncome.Dollars())})
		})
	}
	if plCash, errCash := buildProfitLossFromGL(db.DB, startDate, endDate, "CASH"); errCash == nil {
		writeCSVToZip(fmt.Sprintf("01_Executive_Financials/Profit_And_Loss_Cash_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Section", "Account Code", "Account Name", "Amount ($)"})
			for _, r := range plCash.Revenue {
				_ = w.Write([]string{"REVENUE", sanitizeCSVCell(r.AccountCode), sanitizeCSVCell(r.AccountName), fmt.Sprintf("%.2f", r.Total.Dollars())})
			}
			for _, r := range plCash.Expenses {
				_ = w.Write([]string{"EXPENSE", sanitizeCSVCell(r.AccountCode), sanitizeCSVCell(r.AccountName), fmt.Sprintf("%.2f", r.Total.Dollars())})
			}
			_ = w.Write([]string{"NET INCOME (CASH)", "", "", fmt.Sprintf("%.2f", plCash.NetIncome.Dollars())})
		})
	}
	if icf := buildIndirectCashFlow(db.DB, startDate, endDate, "ACCRUAL"); icf.EndingCash.Cents != 0 || icf.OperatingCashFlow.Cents != 0 || icf.NetIncome.Cents != 0 {
		writeCSVToZip(fmt.Sprintf("01_Executive_Financials/Cash_Flow_Indirect_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Section", "Line", "Amount ($)"})
			_ = w.Write([]string{"OPERATING", "Net Income", fmt.Sprintf("%.2f", icf.NetIncome.Dollars())})
			_ = w.Write([]string{"OPERATING", "Total Operating Cash Flow", fmt.Sprintf("%.2f", icf.OperatingCashFlow.Dollars())})
			_ = w.Write([]string{"INVESTING", "Total Investing Cash Flow", fmt.Sprintf("%.2f", icf.InvestingCashFlow.Dollars())})
			_ = w.Write([]string{"FINANCING", "Total Financing Cash Flow", fmt.Sprintf("%.2f", icf.FinancingCashFlow.Dollars())})
			_ = w.Write([]string{"SUMMARY", "Beginning Cash", fmt.Sprintf("%.2f", icf.BeginningCash.Dollars())})
			_ = w.Write([]string{"SUMMARY", "Ending Cash", fmt.Sprintf("%.2f", icf.EndingCash.Dollars())})
		})
	}
	if tbBS, bsErr := BuildTrialBalanceDataGL("", endDate, "ACCRUAL"); bsErr == nil {
		writeCSVToZip(fmt.Sprintf("01_Executive_Financials/Balance_Sheet_Accrual_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Account Type", "Account Code", "Account Name", "Debit Balance ($)", "Credit Balance ($)"})
			for _, a := range tbBS.Accounts {
				if a.AccountType == "ASSET" || a.AccountType == "LIABILITY" || a.AccountType == "EQUITY" {
					_ = w.Write([]string{sanitizeCSVCell(a.AccountType), sanitizeCSVCell(a.AccountCode), sanitizeCSVCell(a.AccountName), fmt.Sprintf("%.2f", a.NetDebit.Dollars()), fmt.Sprintf("%.2f", a.NetCredit.Dollars())})
				}
			}
		})
	}

	if taxSummary, taxErr := utils.BuildEntityTaxSummary(db.DB, report.Year, "", ""); taxErr == nil {
		formFileSafe := strings.ReplaceAll(taxSummary.FormCode, " ", "_")
		writeCSVToZip(fmt.Sprintf("02_Tax_Workpapers/Entity_Tax_Summary_%s_%d.csv", formFileSafe, report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{sanitizeCSVCell(taxSummary.FormTitle)})
			_ = w.Write([]string{fmt.Sprintf("Entity: %s | Tax Basis: %s | Year: %d", taxSummary.EntityType, taxSummary.TaxAccountingMethod, taxSummary.Year)})
			_ = w.Write([]string{})
			_ = w.Write([]string{"Section", "Form Line", "Description", "Accounts", "Gross ($)", "Deductible %", "Tax Allowable ($)"})
			for _, il := range taxSummary.IncomeLines {
				_ = w.Write([]string{"INCOME", sanitizeCSVCell(il.FormLine), sanitizeCSVCell(il.LineTitle), strings.Join(il.AccountCodes, ";"), fmt.Sprintf("%.2f", il.GrossAmount.Dollars()), "100%", fmt.Sprintf("%.2f", il.AllowableDeduction.Dollars())})
			}
			for _, dl := range taxSummary.DeductionLines {
				_ = w.Write([]string{dl.Section, sanitizeCSVCell(dl.FormLine), sanitizeCSVCell(dl.LineTitle), strings.Join(dl.AccountCodes, ";"), fmt.Sprintf("%.2f", dl.GrossAmount.Dollars()), fmt.Sprintf("%.0f%%", dl.DeductiblePercent), fmt.Sprintf("%.2f", dl.AllowableDeduction.Dollars())})
			}
			_ = w.Write([]string{})
			_ = w.Write([]string{"ORDINARY BUSINESS INCOME / NET TAXABLE", "", "", "", "", "", fmt.Sprintf("%.2f", taxSummary.ScheduleM1.EstimatedTaxableInc.Dollars())})
			_ = w.Write([]string{"SCHEDULE L ASSETS", "", "", "", "", "", fmt.Sprintf("%.2f", taxSummary.ScheduleL.TotalAssets.Dollars())})
			_ = w.Write([]string{"SCHEDULE L LIABILITIES", "", "", "", "", "", fmt.Sprintf("%.2f", taxSummary.ScheduleL.TotalLiabilities.Dollars())})
			_ = w.Write([]string{"SCHEDULE L EQUITY", "", "", "", "", "", fmt.Sprintf("%.2f", taxSummary.ScheduleL.TotalEquity.Dollars())})
		})

		writeCSVToZip(fmt.Sprintf("02_Tax_Workpapers/Schedule_M1_Book_To_Tax_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"IRS SCHEDULE M-1: BOOK-TO-TAX INCOME RECONCILIATION"})
			_ = w.Write([]string{"Line", "Description", "Category", "Amount ($)"})
			_ = w.Write([]string{"1", "GAAP Book Net Income (Accrual Basis)", "BOOK_NET_INCOME", fmt.Sprintf("%.2f", taxSummary.ScheduleM1.BookNetIncomeGAAP.Dollars())})
			for idx, adj := range taxSummary.ScheduleM1.Adjustments {
				_ = w.Write([]string{strconv.Itoa(idx + 2), sanitizeCSVCell(adj.Label), adj.Category, fmt.Sprintf("%.2f", adj.Amount.Dollars())})
			}
			_ = w.Write([]string{"TOTAL", "Estimated Taxable Income", "TAXABLE_INCOME", fmt.Sprintf("%.2f", taxSummary.ScheduleM1.EstimatedTaxableInc.Dollars())})
		})
	}

	if db.DB.Migrator().HasTable(&models.FixedAsset{}) {
		var fAssets []models.FixedAsset
		_ = db.DB.Order("asset_code ASC").Find(&fAssets).Error
		writeCSVToZip(fmt.Sprintf("02_Tax_Workpapers/Form_4562_Fixed_Assets_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Asset Code", "Name", "Class", "Placed In Service", "Cost Basis ($)", "Book Method", "Book Accum Depr ($)", "Tax Method", "Section 179 ($)", "Tax Accum Depr ($)", "Status"})
			for _, fa := range fAssets {
				_ = w.Write([]string{
					sanitizeCSVCell(fa.AssetCode), sanitizeCSVCell(fa.Name), sanitizeCSVCell(fa.AssetClass),
					fa.PlacedInServiceDate.Format("2006-01-02"), fmt.Sprintf("%.2f", fa.CostBasis.Dollars()),
					fa.BookMethod, fmt.Sprintf("%.2f", fa.AccumulatedBookDepr.Dollars()),
					fa.TaxMethod, fmt.Sprintf("%.2f", fa.Section179Amount.Dollars()),
					fmt.Sprintf("%.2f", fa.AccumulatedTaxDepr.Dollars()), fa.Status,
				})
			}
		})
	}

	if vsReport, vsErr := buildVendorSpendForRange(startDate, endDate); vsErr == nil {
		writeCSVToZip(fmt.Sprintf("02_Tax_Workpapers/Form_1099_NEC_Contractors_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Vendor Name", "Entity Class", "W-9 Status", "TIN Last 4", "Total Spend ($)", "1099-K Excluded (Card/PayPal) ($)", "1099-NEC Eligible (ACH/Check/Cash) ($)", "Corp Exempt", "Reportable 1099-NEC (>= $600)"})
			for _, v := range vsReport.Vendors {
				_ = w.Write([]string{
					sanitizeCSVCell(v.VendorName), sanitizeCSVCell(v.EntityClassification), sanitizeCSVCell(v.W9Status), sanitizeCSVCell(v.TINLast4),
					fmt.Sprintf("%.2f", v.TotalSpend.Dollars()), fmt.Sprintf("%.2f", v.CardSpend.Dollars()),
					fmt.Sprintf("%.2f", v.NonCardSpend.Dollars()), fmt.Sprintf("%t", v.IsCorpExempt), fmt.Sprintf("%t", v.Reportable1099NEC),
				})
			}
		})
	}

	if db.DB.Migrator().HasTable(&models.AccrualSchedule{}) {
		var scheds []models.AccrualSchedule
		_ = db.DB.Order("schedule_number ASC").Find(&scheds).Error
		writeCSVToZip(fmt.Sprintf("03_Subledger_Schedules/Prepaid_And_Deferred_Waterfall_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Schedule #", "Type", "Name", "Start", "End", "Total ($)", "Recognized ($)", "Remaining ($)", "Status"})
			for _, s := range scheds {
				_ = w.Write([]string{
					sanitizeCSVCell(s.ScheduleNumber), s.ScheduleType, sanitizeCSVCell(s.Name),
					s.StartDate.Format("2006-01-02"), s.EndDate.Format("2006-01-02"),
					fmt.Sprintf("%.2f", s.TotalAmount.Dollars()), fmt.Sprintf("%.2f", s.RecognizedAmount.Dollars()),
					fmt.Sprintf("%.2f", s.RemainingAmount.Dollars()), s.Status,
				})
			}
		})
	}

	if db.DB.Migrator().HasTable(&models.StatementReconciliation{}) {
		var recs []models.StatementReconciliation
		_ = db.DB.Preload("ChartAccount").Order("statement_date DESC").Find(&recs).Error
		writeCSVToZip(fmt.Sprintf("03_Subledger_Schedules/Bank_Statement_Reconciliations_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Statement Date", "Account", "Beginning ($)", "Ending ($)", "Cleared Deposits ($)", "Cleared Payments ($)", "Difference ($)", "Reconciled Lines", "Status"})
			for _, r := range recs {
				accLabel := ""
				if r.ChartAccount != nil {
					accLabel = r.ChartAccount.Code + " " + r.ChartAccount.Name
				}
				_ = w.Write([]string{
					r.StatementDate.Format("2006-01-02"), sanitizeCSVCell(accLabel),
					fmt.Sprintf("%.2f", r.BeginningBalance.Dollars()), fmt.Sprintf("%.2f", r.EndingBalance.Dollars()),
					fmt.Sprintf("%.2f", r.ClearedDeposits.Dollars()), fmt.Sprintf("%.2f", r.ClearedPayments.Dollars()),
					fmt.Sprintf("%.2f", r.Difference.Dollars()), strconv.Itoa(r.ReconciledCount), r.Status,
				})
			}
		})
	}

	if db.DB.Migrator().HasTable(&models.JournalLine{}) {
		type glCSVRow struct {
			EntryDate      time.Time
			EntryNumber    string
			SourceType     string
			BasisScope     string
			AccountCode    string
			AccountName    string
			Debit          models.Money
			Credit         models.Money
			Description    string
			VendorOrClient string
		}
		var glRows []glCSVRow
		glQ := db.DB.Table("journal_lines jl").
			Select("je.entry_date, je.entry_number, je.source_type, je.basis_scope, ca.code as account_code, ca.name as account_name, jl.debit, jl.credit, jl.description, jl.vendor_or_client").
			Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
			Joins("LEFT JOIN chart_accounts ca ON ca.id = jl.chart_account_id").
			Where("COALESCE(je.status, 'POSTED') NOT IN ('DRAFT', 'VOIDED')")
		glQ = ApplyDateRange(glQ, "je.entry_date", startDate, endDate)
		_ = glQ.Order("je.entry_date ASC, je.id ASC, jl.line_order ASC").Scan(&glRows).Error
		writeCSVToZip(fmt.Sprintf("04_General_Ledger_And_Receipts/Full_General_Ledger_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Entry Date", "Entry #", "Source", "Basis Scope", "Account Code", "Account Name", "Debit ($)", "Credit ($)", "Description", "Payee"})
			for _, r := range glRows {
				_ = w.Write([]string{
					r.EntryDate.Format("2006-01-02"), sanitizeCSVCell(r.EntryNumber), sanitizeCSVCell(r.SourceType), sanitizeCSVCell(r.BasisScope),
					sanitizeCSVCell(r.AccountCode), sanitizeCSVCell(r.AccountName),
					fmt.Sprintf("%.2f", r.Debit.Dollars()), fmt.Sprintf("%.2f", r.Credit.Dollars()),
					sanitizeCSVCell(r.Description), sanitizeCSVCell(r.VendorOrClient),
				})
			}
		})
	}

	// 1) 01_Executive_Financials/Chart_Of_Accounts_<year>.csv
	var coaList []models.ChartAccount
	_ = db.DB.Order("code ASC").Find(&coaList).Error
	writeCSVToZip(fmt.Sprintf("01_Executive_Financials/Chart_Of_Accounts_%d.csv", report.Year), func(w *csv.Writer) {
		_ = w.Write([]string{"Code", "Name", "Type", "SubType", "Normal Balance", "Schedule C Line", "Active", "Description"})
		for _, a := range coaList {
			_ = w.Write([]string{
				sanitizeCSVCell(a.Code), sanitizeCSVCell(a.Name), sanitizeCSVCell(a.Type), sanitizeCSVCell(a.SubType),
				sanitizeCSVCell(a.NormalBalance), sanitizeCSVCell(a.ScheduleCLine), fmt.Sprintf("%t", a.Active), sanitizeCSVCell(a.Description),
			})
		}
	})

	// 2) 01_Executive_Financials/Income_By_Customer_<year>.csv
	if ciRep, ciErr := buildCustomerIncomeForRange(startDate, endDate, basis); ciErr == nil {
		writeCSVToZip(fmt.Sprintf("01_Executive_Financials/Income_By_Customer_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Customer", "Invoices", "Gross Invoiced ($)", "Credit Memos ($)", "Net Income ($)", "% of Total", "Open A/R ($)"})
			for _, item := range ciRep.Customers {
				_ = w.Write([]string{
					sanitizeCSVCell(item.CustomerName), strconv.Itoa(item.InvoiceCount),
					fmt.Sprintf("%.2f", item.GrossInvoiced.Dollars()), fmt.Sprintf("%.2f", item.CreditMemos.Dollars()),
					fmt.Sprintf("%.2f", item.NetIncome.Dollars()), fmt.Sprintf("%.2f%%", item.PercentOfTotal),
					fmt.Sprintf("%.2f", item.OpenBalance.Dollars()),
				})
			}
		})
	}

	// 3) 02_Tax_Workpapers/Sales_Tax_Liability_<year>.csv
	if stRep, stErr := buildSalesTaxLiabilityForRange(startDate, endDate, basis); stErr == nil {
		writeCSVToZip(fmt.Sprintf("02_Tax_Workpapers/Sales_Tax_Liability_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"Jurisdiction", "Agency", "Rate Code", "Rate Name", "Rate (%)", "Invoices", "Taxable Sales ($)", "Exempt Sales ($)", "Tax Collected ($)"})
			for _, j := range stRep.Jurisdictions {
				_ = w.Write([]string{
					sanitizeCSVCell(j.Jurisdiction), sanitizeCSVCell(j.Agency), sanitizeCSVCell(j.Code), sanitizeCSVCell(j.Name),
					fmt.Sprintf("%.3f", j.RatePercent), strconv.Itoa(j.InvoiceCount),
					fmt.Sprintf("%.2f", j.TaxableSales.Dollars()), fmt.Sprintf("%.2f", j.ExemptSales.Dollars()),
					fmt.Sprintf("%.2f", j.TaxCollected.Dollars()),
				})
			}
		})
	}

	// 4) 03_Subledger_Schedules/Loan_Schedules_And_Rollforward_<year>.csv
	if db.DB.Migrator().HasTable(&models.LoanAccount{}) {
		var loansList []models.LoanAccount
		_ = db.DB.Preload("ScheduleLines", func(tx *gorm.DB) *gorm.DB {
			return tx.Order("payment_number ASC")
		}).Order("start_date ASC, id ASC").Find(&loansList).Error
		rollHeaders, rollRows, schedHeaders, schedRows := buildLoanExportTables(loansList)
		writeCSVToZip(fmt.Sprintf("03_Subledger_Schedules/Loan_Schedules_And_Rollforward_%d.csv", report.Year), func(w *csv.Writer) {
			_ = w.Write([]string{"LOAN BALANCE ROLL-FORWARD"})
			_ = w.Write(rollHeaders)
			for _, r := range rollRows {
				_ = w.Write([]string{
					sanitizeCSVCell(fmt.Sprint(r[0])), sanitizeCSVCell(fmt.Sprint(r[1])), sanitizeCSVCell(fmt.Sprint(r[2])),
					fmt.Sprintf("%.2f", r[3].(float64)), fmt.Sprintf("%.2f", r[4].(float64)), fmt.Sprintf("%.2f", r[5].(float64)),
					fmt.Sprintf("%.2f", r[6].(float64)), fmt.Sprintf("%.2f", r[7].(float64)), fmt.Sprint(r[8]),
					fmt.Sprintf("%.2f", r[9].(float64)), sanitizeCSVCell(fmt.Sprint(r[10])),
				})
			}
			_ = w.Write([]string{})
			_ = w.Write([]string{"AMORTIZATION SCHEDULE"})
			_ = w.Write(schedHeaders)
			for _, r := range schedRows {
				_ = w.Write([]string{
					sanitizeCSVCell(fmt.Sprint(r[0])), fmt.Sprint(r[1]), fmt.Sprint(r[2]),
					fmt.Sprintf("%.2f", r[3].(float64)), fmt.Sprintf("%.2f", r[4].(float64)), fmt.Sprintf("%.2f", r[5].(float64)),
					fmt.Sprintf("%.2f", r[6].(float64)), fmt.Sprintf("%.2f", r[7].(float64)), sanitizeCSVCell(fmt.Sprint(r[8])), fmt.Sprint(r[9]),
				})
			}
		})
	}

	// 5) 00_Accountant_Master_Workbook_<year>.xlsx
	if masterXLSX, mxErr := buildAccountantMasterWorkbook(report.Year, startDate, endDate, endDate); mxErr == nil {
		if fMaster, mErr := zw.Create(fmt.Sprintf("00_Accountant_Master_Workbook_%d.xlsx", report.Year)); mErr == nil {
			_, _ = fMaster.Write(masterXLSX)
		}
	}

	// --- 3. Organized Receipts Directory ---
	manifestBuf := new(bytes.Buffer)
	manifestBuf.WriteString(fmt.Sprintf("REFLEX TECH BOOKKEEPING — TAX PACK RECEIPTS MANIFEST (%d)\n", report.Year))
	manifestBuf.WriteString(fmt.Sprintf("Period: %s to %s\n\n", report.StartDate, report.EndDate))
	manifestBuf.WriteString("This folder contains all audit-ready receipt images and PDF documents organized by IRS Schedule C tax category.\n\n")

	for _, e := range exps {
		if len(e.Receipts) == 0 {
			continue
		}
		folderName := "Uncategorized"
		if e.ChartAccount != nil {
			lNum, lName, _ := resolveScheduleCLine(*e.ChartAccount)
			folderName = sanitizePathSegment(fmt.Sprintf("%s_%s", lNum, lName))
		}

		cleanVendor := sanitizePathSegment(e.Vendor)
		if cleanVendor == "" {
			cleanVendor = "Expense"
		}

		for idx, r := range e.Receipts {
			filePath := r.DocumentURI
			if filePath == "" {
				continue
			}

			safePath, ok := resolveSafeProcessedReceiptPath(filePath)
			if !ok {
				manifestBuf.WriteString(fmt.Sprintf("[SKIPPED - INVALID PATH] Expense ID %d (%s) - path outside processed directory: %s\n", e.ID, sanitizeCSVCell(e.Vendor), filePath))
				continue
			}

			// Read receipt file safely inside processed directory
			fileData, readErr := os.ReadFile(safePath)
			if readErr != nil {
				// Note missing physical file in manifest
				manifestBuf.WriteString(fmt.Sprintf("[MISSING] Expense ID %d (%s $%.2f) - %s (not found on disk)\n", e.ID, e.Vendor, e.Amount.Dollars(), safePath))
				continue
			}

			ext := sanitizePathSegment(filepath.Ext(safePath))
			if ext == "" || ext == "uncategorized" {
				ext = sanitizePathSegment(r.FileExt)
			}
			if ext == "" || ext == "uncategorized" {
				ext = ".png"
			}
			if !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}

			var zipEntryName string
			if len(e.Receipts) == 1 {
				zipEntryName = fmt.Sprintf("Receipts/%s/REC_%d_%s_$%.2f%s", folderName, e.ID, cleanVendor, e.Amount.Dollars(), ext)
			} else {
				zipEntryName = fmt.Sprintf("Receipts/%s/REC_%d_pt%d_%s_$%.2f%s", folderName, e.ID, idx+1, cleanVendor, e.Amount.Dollars(), ext)
			}

			sum := sha256.Sum256(fileData)
			hashHex := hex.EncodeToString(sum[:])

			fReceipt, createErr := zw.Create(zipEntryName)
			if createErr == nil {
				_, _ = io.Copy(fReceipt, bytes.NewReader(fileData))
				receiptCount++
				manifestBuf.WriteString(fmt.Sprintf("[INCLUDED] %s (sha256: %s)\n", zipEntryName, hashHex))
			}
		}
	}

	manifestBuf.WriteString(fmt.Sprintf("\nTotal Receipts Archived: %d\n", receiptCount))
	fManifest, err := zw.Create("Receipts/README_MANIFEST.txt")
	if err == nil {
		_, _ = fManifest.Write(manifestBuf.Bytes())
	}

	if err := zw.Close(); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to finalize tax pack archive"})
	}

	zipFilename := fmt.Sprintf("Tax_Pack_%d.zip", report.Year)
	c.Set("Content-Type", "application/zip")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, zipFilename))
	return c.Send(zipBuf.Bytes())
}

func formatTrialBalanceCSV(report *TrialBalanceReportData) []byte {
	buf := new(bytes.Buffer)
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM
	writer := csv.NewWriter(buf)

	companyName := "Unnamed Company"
	if db.DB != nil {
		var setting models.AppSetting
		if err := db.DB.Where("key = ?", "CompanyName").First(&setting).Error; err == nil && setting.Value != "" {
			companyName = sanitizeCSVCell(setting.Value)
		}
	}

	basisLabel := "Accrual Basis"
	if strings.EqualFold(report.Basis, "CASH") {
		basisLabel = "Cash Basis"
	}
	_ = writer.Write([]string{
		sanitizeCSVCell(fmt.Sprintf("Trial Balance — %s (%s to %s)", companyName, report.StartDate, report.EndDate)),
	})
	_ = writer.Write([]string{
		sanitizeCSVCell(fmt.Sprintf("Accounting Basis: %s", basisLabel)),
	})
	_ = writer.Write([]string{})
	_ = writer.Write([]string{
		"Account Code",
		"Account Name",
		"Account Type",
		"Debit ($)",
		"Credit ($)",
	})

	for _, acc := range report.Accounts {
		debitStr := ""
		if acc.NetDebit.Cents > 0 {
			debitStr = fmt.Sprintf("%.2f", acc.NetDebit.Dollars())
		}
		creditStr := ""
		if acc.NetCredit.Cents > 0 {
			creditStr = fmt.Sprintf("%.2f", acc.NetCredit.Dollars())
		}

		_ = writer.Write([]string{
			sanitizeCSVCell(acc.AccountCode),
			sanitizeCSVCell(acc.AccountName),
			sanitizeCSVCell(acc.AccountType),
			debitStr,
			creditStr,
		})
	}

	// Total Row
	_ = writer.Write([]string{
		"TOTAL",
		"",
		"",
		fmt.Sprintf("%.2f", report.TotalDebit.Dollars()),
		fmt.Sprintf("%.2f", report.TotalCredit.Dollars()),
	})

	balanceStatus := "BALANCED: Debits = Credits"
	if !report.IsBalanced {
		balanceStatus = fmt.Sprintf("OUT OF BALANCE: Variance $%.2f", float64(report.VarianceCents)/100.0)
	}
	_ = writer.Write([]string{"Status", balanceStatus, "", "", ""})

	writer.Flush()
	return buf.Bytes()
}

// ExportTrialBalanceCSV exports the Trial Balance report as a formatted CSV for accountants and tax preparers.
func ExportTrialBalanceCSV(c fiber.Ctx) error {
	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	basis := resolveAccountingBasis(c)

	if strings.EqualFold(strings.TrimSpace(c.Query("format")), "xlsx") {
		sheet, err := buildTrialBalanceXLSXSheet(startDate, endDate, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to compile trial balance: " + err.Error(),
			})
		}
		raw, err := utils.BuildWorkbookBytes([]utils.XLSXSheetSpec{sheet})
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		filename := fmt.Sprintf("Trial_Balance_%s_%s.xlsx", basis, time.Now().Format("2006-01-02"))
		c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		return c.Send(raw)
	}

	report, err := BuildTrialBalanceDataGL(startDate, endDate, basis)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to compile trial balance: " + err.Error(),
		})
	}

	filename := fmt.Sprintf("Trial_Balance_%s_%s.csv", basis, time.Now().Format("2006-01-02"))
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(formatTrialBalanceCSV(report))
}

// BuildSystemBackupJSON serializes the entire bookkeeping database into the standard
// reflex_tech_bookkeeping_full_backup JSON payload and returns its bytes, per-table counts, and total records.
func BuildSystemBackupJSON(database *gorm.DB) ([]byte, map[string]int, int, error) {
	var settings []models.AppSetting
	var accounts []models.ChartAccount
	var taxRates []models.TaxRate
	var transactions []models.BankTransaction
	var transactionSplits []models.BankTransactionSplit
	var statements []models.BankStatement
	var expenses []models.Expense
	var expenseLineItems []models.ExpenseLineItem
	var receipts []models.Receipt
	var links []models.ExpenseBankTransaction
	var invoices []models.Invoice
	var invoiceLineItems []models.InvoiceLineItem
	var invoicePayments []models.InvoicePayment
	var rules []models.BankRule
	var auditLogs []models.ItemAuditLog
	var periodAuditLogs []models.PeriodAuditLog
	var activityAuditLogs []models.ActivityAuditLog
	var journalEntries []models.JournalEntry
	var journalLines []models.JournalLine
	var vendors []models.Vendor
	var customers []models.Customer
	var customerRetainers []models.CustomerRetainer
	var retainerApps []models.CustomerRetainerApplication
	var billPayments []models.BillPayment
	var billPayAllocs []models.BillPaymentAllocation
	var stmtRecs []models.StatementReconciliation
	var accrualSchedules []models.AccrualSchedule
	var accrualPeriods []models.AccrualPeriodLine
	var fixedAssets []models.FixedAsset
	var deprEntries []models.FixedAssetDepreciationEntry
	var loans []models.LoanAccount
	var loanLines []models.LoanScheduleLine
	var recurringTemplates []models.RecurringTemplate
	var csvMappingProfiles []models.CsvMappingProfile

	if database != nil {
		database.Find(&settings)
		database.Order("code ASC").Find(&accounts)
		if database.Migrator().HasTable(&models.TaxRate{}) {
			database.Order("id ASC").Find(&taxRates)
		}
		database.Order("date ASC, id ASC").Find(&transactions)
		if database.Migrator().HasTable(&models.BankTransactionSplit{}) {
			database.Order("id ASC").Find(&transactionSplits)
		}
		database.Order("id ASC").Find(&statements)
		database.Order("timestamp ASC, id ASC").Find(&expenses)
		if database.Migrator().HasTable(&models.ExpenseLineItem{}) {
			database.Order("id ASC").Find(&expenseLineItems)
		}
		database.Order("id ASC").Find(&receipts)
		database.Order("id ASC").Find(&links)
		database.Order("id ASC").Find(&invoices)
		if database.Migrator().HasTable(&models.InvoiceLineItem{}) {
			database.Order("id ASC").Find(&invoiceLineItems)
		}
		if database.Migrator().HasTable(&models.InvoicePayment{}) {
			database.Order("id ASC").Find(&invoicePayments)
		}
		database.Order("priority ASC").Find(&rules)
		database.Order("id ASC").Find(&auditLogs)
		if database.Migrator().HasTable(&models.PeriodAuditLog{}) {
			database.Order("id ASC").Find(&periodAuditLogs)
		}
		if database.Migrator().HasTable(&models.ActivityAuditLog{}) {
			database.Order("id ASC").Find(&activityAuditLogs)
		}
		if database.Migrator().HasTable(&models.JournalEntry{}) {
			database.Order("id ASC").Find(&journalEntries)
		}
		if database.Migrator().HasTable(&models.JournalLine{}) {
			database.Order("id ASC").Find(&journalLines)
		}
		if database.Migrator().HasTable(&models.Vendor{}) {
			database.Order("id ASC").Find(&vendors)
		}
		if database.Migrator().HasTable(&models.Customer{}) {
			database.Order("id ASC").Find(&customers)
		}
		if database.Migrator().HasTable(&models.CustomerRetainer{}) {
			database.Order("id ASC").Find(&customerRetainers)
		}
		if database.Migrator().HasTable(&models.CustomerRetainerApplication{}) {
			database.Order("id ASC").Find(&retainerApps)
		}
		if database.Migrator().HasTable(&models.BillPayment{}) {
			database.Order("id ASC").Find(&billPayments)
		}
		if database.Migrator().HasTable(&models.BillPaymentAllocation{}) {
			database.Order("id ASC").Find(&billPayAllocs)
		}
		if database.Migrator().HasTable(&models.StatementReconciliation{}) {
			database.Order("id ASC").Find(&stmtRecs)
		}
		if database.Migrator().HasTable(&models.AccrualSchedule{}) {
			database.Order("id ASC").Find(&accrualSchedules)
		}
		if database.Migrator().HasTable(&models.AccrualPeriodLine{}) {
			database.Order("id ASC").Find(&accrualPeriods)
		}
		if database.Migrator().HasTable(&models.FixedAsset{}) {
			database.Order("id ASC").Find(&fixedAssets)
		}
		if database.Migrator().HasTable(&models.FixedAssetDepreciationEntry{}) {
			database.Order("id ASC").Find(&deprEntries)
		}
		if database.Migrator().HasTable(&models.LoanAccount{}) {
			database.Order("id ASC").Find(&loans)
		}
		if database.Migrator().HasTable(&models.LoanScheduleLine{}) {
			database.Order("id ASC").Find(&loanLines)
		}
		if database.Migrator().HasTable(&models.RecurringTemplate{}) {
			database.Order("id ASC").Find(&recurringTemplates)
		}
		if database.Migrator().HasTable(&models.CsvMappingProfile{}) {
			database.Order("id ASC").Find(&csvMappingProfiles)
		}
	}

	counts := map[string]int{
		"settings":                     len(settings),
		"chartAccounts":                len(accounts),
		"taxRates":                     len(taxRates),
		"transactions":                 len(transactions),
		"bankTransactionSplits":        len(transactionSplits),
		"statements":                   len(statements),
		"expenses":                     len(expenses),
		"expenseLineItems":             len(expenseLineItems),
		"receipts":                     len(receipts),
		"reconciliationLinks":          len(links),
		"invoices":                     len(invoices),
		"invoiceLineItems":             len(invoiceLineItems),
		"invoicePayments":              len(invoicePayments),
		"bankRules":                    len(rules),
		"auditLogs":                    len(auditLogs),
		"periodAuditLogs":              len(periodAuditLogs),
		"activityAuditLogs":            len(activityAuditLogs),
		"journalEntries":               len(journalEntries),
		"journalLines":                 len(journalLines),
		"vendors":                      len(vendors),
		"customers":                    len(customers),
		"customerRetainers":            len(customerRetainers),
		"customerRetainerApplications": len(retainerApps),
		"billPayments":                 len(billPayments),
		"billPaymentAllocations":       len(billPayAllocs),
		"statementReconciliations":     len(stmtRecs),
		"accrualSchedules":             len(accrualSchedules),
		"accrualPeriodLines":           len(accrualPeriods),
		"fixedAssets":                  len(fixedAssets),
		"fixedAssetDepreciation":       len(deprEntries),
		"loans":                        len(loans),
		"loanScheduleLines":            len(loanLines),
		"recurringTemplates":           len(recurringTemplates),
		"csvMappingProfiles":           len(csvMappingProfiles),
	}
	totalRecords := 0
	for _, n := range counts {
		totalRecords += n
	}

	companyName := "Unnamed Company"
	if database == nil {
		companyName = "Reflex Technologies LLC (Utica, NY)"
	}
	for _, s := range settings {
		if s.Key == "CompanyName" && strings.TrimSpace(s.Value) != "" {
			companyName = strings.TrimSpace(s.Value)
			break
		}
	}

	backupData := fiber.Map{
		"version":    "2.2.0",
		"format":     "reflex_tech_bookkeeping_full_backup",
		"company":    companyName,
		"exportedAt": time.Now().UTC().Format(time.RFC3339),
		"counts":     counts,
		"data": fiber.Map{
			"settings":                     settings,
			"chartAccounts":                accounts,
			"taxRates":                     taxRates,
			"transactions":                 transactions,
			"bankTransactionSplits":        transactionSplits,
			"statements":                   statements,
			"expenses":                     expenses,
			"expenseLineItems":             expenseLineItems,
			"receipts":                     receipts,
			"reconciliationLinks":          links,
			"invoices":                     invoices,
			"invoiceLineItems":             invoiceLineItems,
			"invoicePayments":              invoicePayments,
			"bankRules":                    rules,
			"auditLogs":                    auditLogs,
			"periodAuditLogs":              periodAuditLogs,
			"activityAuditLogs":            activityAuditLogs,
			"journalEntries":               journalEntries,
			"journalLines":                 journalLines,
			"vendors":                      vendors,
			"customers":                    customers,
			"customerRetainers":            customerRetainers,
			"customerRetainerApplications": retainerApps,
			"billPayments":                 billPayments,
			"billPaymentAllocations":       billPayAllocs,
			"statementReconciliations":     stmtRecs,
			"accrualSchedules":             accrualSchedules,
			"accrualPeriodLines":           accrualPeriods,
			"fixedAssets":                  fixedAssets,
			"fixedAssetDepreciation":       deprEntries,
			"loans":                        loans,
			"loanScheduleLines":            loanLines,
			"recurringTemplates":           recurringTemplates,
			"csvMappingProfiles":           csvMappingProfiles,
		},
	}

	raw, err := json.MarshalIndent(backupData, "", "  ")
	if err != nil {
		return nil, nil, 0, err
	}
	return raw, counts, totalRecords, nil
}

// ExportSystemBackupJSON exports a complete, self-contained JSON backup of the entire company bookkeeping system.
func ExportSystemBackupJSON(c fiber.Ctx) error {
	raw, _, _, err := BuildSystemBackupJSON(db.DB)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to serialize backup: " + err.Error(),
		})
	}

	filename := fmt.Sprintf("reflex_backup_%s.json", time.Now().Format("2006-01-02_150405"))
	c.Set("Content-Type", "application/json; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(raw)
}

// SystemBackupRestorePayload matches the schema created by ExportSystemBackupJSON
type SystemBackupRestorePayload struct {
	Version string `json:"version"`
	Format  string `json:"format"`
	Company string `json:"company"`
	Data    struct {
		Settings              []models.AppSetting             `json:"settings"`
		ChartAccounts         []models.ChartAccount           `json:"chartAccounts"`
		TaxRates              []models.TaxRate                `json:"taxRates"`
		Transactions          []models.BankTransaction        `json:"transactions"`
		BankTransactionSplits []models.BankTransactionSplit   `json:"bankTransactionSplits"`
		Statements            []models.BankStatement          `json:"statements"`
		Expenses              []models.Expense                `json:"expenses"`
		ExpenseLineItems      []models.ExpenseLineItem        `json:"expenseLineItems"`
		Receipts              []models.Receipt                `json:"receipts"`
		ReconciliationLinks   []models.ExpenseBankTransaction `json:"reconciliationLinks"`
		Invoices              []models.Invoice                `json:"invoices"`
		InvoiceLineItems      []models.InvoiceLineItem        `json:"invoiceLineItems"`
		InvoicePayments       []models.InvoicePayment         `json:"invoicePayments"`
		BankRules             []models.BankRule               `json:"bankRules"`
		AuditLogs             []models.ItemAuditLog           `json:"auditLogs"`
		PeriodAuditLogs       []models.PeriodAuditLog         `json:"periodAuditLogs"`
		ActivityAuditLogs     []models.ActivityAuditLog       `json:"activityAuditLogs"`
		JournalEntries               []models.JournalEntry              `json:"journalEntries"`
		JournalLines                 []models.JournalLine               `json:"journalLines"`
		Vendors                      []models.Vendor                    `json:"vendors"`
		Customers                    []models.Customer                  `json:"customers"`
		CustomerRetainers            []models.CustomerRetainer          `json:"customerRetainers"`
		CustomerRetainerApplications []models.CustomerRetainerApplication `json:"customerRetainerApplications"`
		BillPayments                 []models.BillPayment               `json:"billPayments"`
		BillPaymentAllocations       []models.BillPaymentAllocation       `json:"billPaymentAllocations"`
		StatementReconciliations     []models.StatementReconciliation     `json:"statementReconciliations"`
		AccrualSchedules             []models.AccrualSchedule             `json:"accrualSchedules"`
		AccrualPeriodLines           []models.AccrualPeriodLine           `json:"accrualPeriodLines"`
		FixedAssets                  []models.FixedAsset                  `json:"fixedAssets"`
		FixedAssetDepreciation       []models.FixedAssetDepreciationEntry `json:"fixedAssetDepreciation"`
		Loans                        []models.LoanAccount                 `json:"loans"`
		LoanScheduleLines            []models.LoanScheduleLine            `json:"loanScheduleLines"`
		RecurringTemplates           []models.RecurringTemplate           `json:"recurringTemplates"`
		CsvMappingProfiles           []models.CsvMappingProfile           `json:"csvMappingProfiles"`
	} `json:"data"`
}

// RestoreSystemBackupJSON restores the bookkeeping system state from a verified backup JSON file.
func RestoreSystemBackupJSON(c fiber.Ctx) error {
	const maxBackupBytes = 50 * 1024 * 1024
	var rawBytes []byte

	// Check if uploaded as multipart file
	fileHeader, err := c.FormFile("backup")
	if err == nil && fileHeader != nil {
		file, openErr := fileHeader.Open()
		if openErr != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Failed to open uploaded backup file"})
		}
		defer file.Close()
		rawBytes, err = io.ReadAll(io.LimitReader(file, maxBackupBytes+1))
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Failed to read uploaded backup file"})
		}
		if len(rawBytes) > maxBackupBytes {
			return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{"error": "Backup file exceeds 50MB limit"})
		}
	} else {
		rawBytes = c.Body()
		if len(rawBytes) > maxBackupBytes {
			return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{"error": "Backup payload exceeds 50MB limit"})
		}
	}

	if len(rawBytes) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Empty backup payload provided"})
	}

	var payload SystemBackupRestorePayload
	if err := json.Unmarshal(rawBytes, &payload); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid backup JSON: " + err.Error(),
		})
	}

	if payload.Format != "reflex_tech_bookkeeping_full_backup" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Unrecognized backup format. Expected 'reflex_tech_bookkeeping_full_backup'",
		})
	}

	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	if err := ApplySystemBackupPayload(db.DB, &payload); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to restore backup: " + err.Error(),
		})
	}

	return c.JSON(fiber.Map{
		"status":  "success",
		"message": "System backup successfully restored",
		"restored": fiber.Map{
			"settings":            len(payload.Data.Settings),
			"chartAccounts":       len(payload.Data.ChartAccounts),
			"transactions":        len(payload.Data.Transactions),
			"statements":          len(payload.Data.Statements),
			"expenses":            len(payload.Data.Expenses),
			"receipts":            len(payload.Data.Receipts),
			"reconciliationLinks": len(payload.Data.ReconciliationLinks),
			"invoices":            len(payload.Data.Invoices),
			"bankRules":           len(payload.Data.BankRules),
			"auditLogs":           len(payload.Data.AuditLogs),
			"activityAuditLogs":   len(payload.Data.ActivityAuditLogs),
		},
	})
}

var preservedJournalSourceTypes = map[string]bool{
	"MANUAL":           true,
	"OPENING_BALANCE":  true,
	"YEAR_END_CLOSE":   true,
	"ACCRUAL_SCHEDULE": true,
	"AUTO_REVERSE":     true,
	"DEPRECIATION":     true,
	"ASSET_DISPOSAL":   true,
	"LOAN_PAYMENT":     true,
	"CAPEX_RECLASS":    true,
	"ACCRUAL_RECLASS":  true,
}

// ApplySystemBackupPayload atomically restores a verified SystemBackupRestorePayload into database,
// resyncs journal entries and reconciliation state, and broadcasts live UI refresh events.
func ApplySystemBackupPayload(database *gorm.DB, payload *SystemBackupRestorePayload) error {
	return ApplySystemBackupPayloadWithMode(database, payload, false)
}

// ApplySystemBackupPayloadWithMode restores a SystemBackupRestorePayload. When replaceExisting is true
// (used by point-in-time snapshot restore), domain tables are cleared in FK-safe order first while
// preserving database_snapshots.
func ApplySystemBackupPayloadWithMode(database *gorm.DB, payload *SystemBackupRestorePayload, replaceExisting bool) error {
	if database == nil {
		return fmt.Errorf("database not initialized")
	}

	err := database.Transaction(func(tx *gorm.DB) error {
		if replaceExisting {
			purgeModels := []interface{}{
				&models.JournalLine{},
				&models.JournalEntry{},
				&models.LoanScheduleLine{},
				&models.LoanAccount{},
				&models.CsvMappingProfile{},
				&models.RecurringTemplate{},
				&models.FixedAssetDepreciationEntry{},
				&models.FixedAsset{},
				&models.AccrualPeriodLine{},
				&models.AccrualSchedule{},
				&models.BillPaymentAllocation{},
				&models.BillPayment{},
				&models.CustomerRetainerApplication{},
				&models.CustomerRetainer{},
				&models.StatementReconciliation{},
				&models.ExpenseBankTransaction{},
				&models.Receipt{},
				&models.ExpenseLineItem{},
				&models.Expense{},
				&models.InvoicePayment{},
				&models.InvoiceLineItem{},
				&models.Invoice{},
				&models.BankTransactionSplit{},
				&models.BankTransaction{},
				&models.BankStatement{},
				&models.BankRule{},
				&models.TaxRate{},
				&models.Vendor{},
				&models.Customer{},
				&models.ItemAuditLog{},
				&models.PeriodAuditLog{},
				&models.ActivityAuditLog{},
				&models.AppSetting{},
			}
			for _, m := range purgeModels {
				if tx.Migrator().HasTable(m) {
					if dErr := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(m).Error; dErr != nil {
						return dErr
					}
				}
			}
		}

		// 1. Restore AppSettings
		for _, s := range payload.Data.Settings {
			if s.Key != "" {
				if err := tx.Where("key = ?", s.Key).Assign(models.AppSetting{Value: s.Value}).FirstOrCreate(&models.AppSetting{Key: s.Key}).Error; err != nil {
					return err
				}
			}
		}

		// 2. Restore ChartAccounts & build oldID -> newID remapping table by Account Code (#26)
		acctIDRemap := make(map[uint]uint)
		remapAccountID := func(idPtr *uint) *uint {
			if idPtr == nil || *idPtr == 0 {
				return idPtr
			}
			if newID, ok := acctIDRemap[*idPtr]; ok {
				return &newID
			}
			return idPtr
		}

		for _, a := range payload.Data.ChartAccounts {
			oldID := a.ID
			if a.Code != "" {
				var existing models.ChartAccount
				if res := tx.Where("code = ?", a.Code).First(&existing); res.Error == nil {
					if err := tx.Model(&existing).Updates(map[string]interface{}{
						"name":            a.Name,
						"type":            a.Type,
						"description":     a.Description,
						"schedule_c_line": a.ScheduleCLine,
						"active":          a.Active,
						"is_default":      a.IsDefault,
						"normal_balance":  a.NormalBalance,
						"is_contra":       a.IsContra,
						"sub_type":        a.SubType,
						"opening_balance": a.OpeningBalance,
					}).Error; err != nil {
						return err
					}
					if oldID != 0 {
						acctIDRemap[oldID] = existing.ID
					}
				} else {
					a.ParentID = remapAccountID(a.ParentID)
					if err := tx.Create(&a).Error; err != nil {
						return err
					}
					if oldID != 0 {
						acctIDRemap[oldID] = a.ID
					}
				}
			}
		}

		// 2b. Restore TaxRates & build oldID -> newID remap by Code
		taxRateIDRemap := make(map[uint]uint)
		remapTaxRateID := func(idPtr *uint) *uint {
			if idPtr == nil || *idPtr == 0 {
				return idPtr
			}
			if newID, ok := taxRateIDRemap[*idPtr]; ok {
				return &newID
			}
			return idPtr
		}
		if tx.Migrator().HasTable(&models.TaxRate{}) {
			for _, tr := range payload.Data.TaxRates {
				oldID := tr.ID
				tr.TaxPayableAccountID = remapAccountID(tr.TaxPayableAccountID)
				var existing models.TaxRate
				if tr.Code != "" && tx.Where("code = ?", tr.Code).First(&existing).Error == nil {
					if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&tr).Error; err != nil {
						return err
					}
					if oldID != 0 {
						taxRateIDRemap[oldID] = existing.ID
					}
				} else {
					if err := tx.Create(&tr).Error; err != nil {
						return err
					}
					if oldID != 0 {
						taxRateIDRemap[oldID] = tr.ID
					}
				}
			}
		}

		// 3. Restore BankRules
		for _, r := range payload.Data.BankRules {
			r.CategoryAccountID = remapAccountID(r.CategoryAccountID)
			r.TargetChartAccountID = remapAccountID(r.TargetChartAccountID)
			r.TransferAccountID = remapAccountID(r.TransferAccountID)
			if strings.TrimSpace(r.SplitsJSON) != "" {
				var specs []models.RuleSplitSpec
				if err := json.Unmarshal([]byte(r.SplitsJSON), &specs); err == nil && len(specs) > 0 {
					for idx := range specs {
						remapped := remapAccountID(&specs[idx].ChartAccountID)
						if remapped != nil {
							specs[idx].ChartAccountID = *remapped
						}
					}
					if b, mErr := json.Marshal(specs); mErr == nil {
						r.SplitsJSON = string(b)
					}
				}
			}
			var existing models.BankRule
			if r.ID != 0 && tx.Where("id = ?", r.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&r).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&r).Error; err != nil {
					return err
				}
			}
		}

		// 4. Restore Invoices
		for _, inv := range payload.Data.Invoices {
			inv.CategoryAccountID = remapAccountID(inv.CategoryAccountID)
			var existing models.Invoice
			if inv.InvoiceNumber != "" && tx.Where("invoice_number = ?", inv.InvoiceNumber).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&inv).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&inv).Error; err != nil {
					return err
				}
			}
		}

		// 5. Restore Bank Statements
		for _, stmt := range payload.Data.Statements {
			stmt.ChartAccountID = remapAccountID(stmt.ChartAccountID)
			var existing models.BankStatement
			if stmt.ID != 0 && tx.Where("id = ?", stmt.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&stmt).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&stmt).Error; err != nil {
					return err
				}
			}
		}

		// 6. Restore Bank Transactions
		for _, bt := range payload.Data.Transactions {
			bt.ChartAccountID = remapAccountID(bt.ChartAccountID)
			bt.CategoryAccountID = remapAccountID(bt.CategoryAccountID)
			var existing models.BankTransaction
			if bt.FITID != "" && bt.ChartAccountID != nil && tx.Where("chart_account_id = ? AND fit_id = ?", *bt.ChartAccountID, bt.FITID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&bt).Error; err != nil {
					return err
				}
			} else if bt.ID != 0 && tx.Where("id = ?", bt.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&bt).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&bt).Error; err != nil {
					return err
				}
			}
		}

		// 6b. Restore Bank Transaction Splits
		if tx.Migrator().HasTable(&models.BankTransactionSplit{}) {
			for _, sp := range payload.Data.BankTransactionSplits {
				sp.ChartAccountID = remapAccountID(sp.ChartAccountID)
				var existing models.BankTransactionSplit
				if sp.ID != 0 && tx.Where("id = ?", sp.ID).First(&existing).Error == nil {
					_ = tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&sp).Error
				} else {
					_ = tx.Create(&sp).Error
				}
			}
		}

		// 7. Restore Expenses
		for _, exp := range payload.Data.Expenses {
			exp.ChartAccountID = remapAccountID(exp.ChartAccountID)
			exp.PaymentAccountID = remapAccountID(exp.PaymentAccountID)
			var existing models.Expense
			if exp.ID != 0 && tx.Where("id = ?", exp.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&exp).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&exp).Error; err != nil {
					return err
				}
			}
		}

		// 7b. Restore Expense Line Items
		if tx.Migrator().HasTable(&models.ExpenseLineItem{}) {
			for _, eli := range payload.Data.ExpenseLineItems {
				eli.ChartAccountID = remapAccountID(eli.ChartAccountID)
				eli.TaxRateID = remapTaxRateID(eli.TaxRateID)
				var existing models.ExpenseLineItem
				if eli.ID != 0 && tx.Where("id = ?", eli.ID).First(&existing).Error == nil {
					_ = tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&eli).Error
				} else {
					_ = tx.Create(&eli).Error
				}
			}
		}

		// 7c. Restore Invoice Line Items & Payments
		if tx.Migrator().HasTable(&models.InvoiceLineItem{}) {
			for _, ili := range payload.Data.InvoiceLineItems {
				ili.ChartAccountID = remapAccountID(ili.ChartAccountID)
				ili.TaxRateID = remapTaxRateID(ili.TaxRateID)
				var existing models.InvoiceLineItem
				if ili.ID != 0 && tx.Where("id = ?", ili.ID).First(&existing).Error == nil {
					_ = tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&ili).Error
				} else {
					_ = tx.Create(&ili).Error
				}
			}
		}
		if tx.Migrator().HasTable(&models.InvoicePayment{}) {
			for _, ip := range payload.Data.InvoicePayments {
				ip.DepositAccountID = remapAccountID(ip.DepositAccountID)
				var existing models.InvoicePayment
				if ip.ID != 0 && tx.Where("id = ?", ip.ID).First(&existing).Error == nil {
					_ = tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&ip).Error
				} else {
					_ = tx.Create(&ip).Error
				}
			}
		}

		// 8. Restore Receipts
		for _, rec := range payload.Data.Receipts {
			var existing models.Receipt
			if rec.ID != 0 && tx.Where("id = ?", rec.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&rec).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&rec).Error; err != nil {
					return err
				}
			}
		}

		// 9. Restore Reconciliation Links
		for _, l := range payload.Data.ReconciliationLinks {
			var existing models.ExpenseBankTransaction
			if tx.Where("expense_id = ? AND bank_transaction_id = ?", l.ExpenseID, l.BankTransactionID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Updates(map[string]interface{}{"status": l.Status}).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&l).Error; err != nil {
					return err
				}
			}
		}

		// 10. Restore Audit Logs
		for _, al := range payload.Data.AuditLogs {
			var existing models.ItemAuditLog
			if al.ID != 0 && tx.Where("id = ?", al.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&al).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&al).Error; err != nil {
					return err
				}
			}
		}
		if tx.Migrator().HasTable(&models.ActivityAuditLog{}) {
			for _, aal := range payload.Data.ActivityAuditLogs {
				var existing models.ActivityAuditLog
				if aal.ID != 0 && tx.Where("id = ?", aal.ID).First(&existing).Error == nil {
					if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&aal).Error; err != nil {
						return err
					}
				} else {
					if err := tx.Create(&aal).Error; err != nil {
						return err
					}
				}
			}
		}

		// 11. Restore Phase 2 Counterparties, Retainers, Bill Payments & Statement Reconciliations
		for _, v := range payload.Data.Vendors {
			v.DefaultAccountID = remapAccountID(v.DefaultAccountID)
			var existing models.Vendor
			if v.ID != 0 && tx.Where("id = ?", v.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&v).Error; err != nil {
					return err
				}
			} else if tx.Where("LOWER(name) = ?", strings.ToLower(v.Name)).First(&existing).Error != nil {
				if err := tx.Create(&v).Error; err != nil {
					return err
				}
			}
		}
		for _, cu := range payload.Data.Customers {
			cu.DefaultAccountID = remapAccountID(cu.DefaultAccountID)
			var existing models.Customer
			if cu.ID != 0 && tx.Where("id = ?", cu.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&cu).Error; err != nil {
					return err
				}
			} else if tx.Where("LOWER(name) = ?", strings.ToLower(cu.Name)).First(&existing).Error != nil {
				if err := tx.Create(&cu).Error; err != nil {
					return err
				}
			}
		}
		for _, ret := range payload.Data.CustomerRetainers {
			depPtr := remapAccountID(&ret.DepositAccountID)
			if depPtr != nil {
				ret.DepositAccountID = *depPtr
			}
			var existing models.CustomerRetainer
			if ret.ID != 0 && tx.Where("id = ?", ret.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&ret).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&ret).Error; err != nil {
					return err
				}
			}
		}
		for _, app := range payload.Data.CustomerRetainerApplications {
			var existing models.CustomerRetainerApplication
			if app.ID != 0 && tx.Where("id = ?", app.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&app).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&app).Error; err != nil {
					return err
				}
			}
		}
		for _, bp := range payload.Data.BillPayments {
			payPtr := remapAccountID(&bp.PaymentAccountID)
			if payPtr != nil {
				bp.PaymentAccountID = *payPtr
			}
			var existing models.BillPayment
			if bp.ID != 0 && tx.Where("id = ?", bp.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&bp).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&bp).Error; err != nil {
					return err
				}
			}
		}
		for _, alloc := range payload.Data.BillPaymentAllocations {
			var existing models.BillPaymentAllocation
			if alloc.ID != 0 && tx.Where("id = ?", alloc.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&alloc).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&alloc).Error; err != nil {
					return err
				}
			}
		}
		for _, rec := range payload.Data.StatementReconciliations {
			accPtr := remapAccountID(&rec.ChartAccountID)
			if accPtr != nil {
				rec.ChartAccountID = *accPtr
			}
			var existing models.StatementReconciliation
			if rec.ID != 0 && tx.Where("id = ?", rec.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&rec).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&rec).Error; err != nil {
					return err
				}
			}
		}

		// 12. Restore Phase 3 Accruals, Fixed Assets & Loans
		for _, s := range payload.Data.AccrualSchedules {
			if p := remapAccountID(&s.BalanceAccountID); p != nil {
				s.BalanceAccountID = *p
			}
			if p := remapAccountID(&s.RecognitionAccountID); p != nil {
				s.RecognitionAccountID = *p
			}
			var existing models.AccrualSchedule
			if s.ID != 0 && tx.Where("id = ?", s.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&s).Error; err != nil {
					return err
				}
			} else if err := tx.Create(&s).Error; err != nil {
				return err
			}
		}
		for _, pl := range payload.Data.AccrualPeriodLines {
			var existing models.AccrualPeriodLine
			if pl.ID != 0 && tx.Where("id = ?", pl.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&pl).Error; err != nil {
					return err
				}
			} else if err := tx.Create(&pl).Error; err != nil {
				return err
			}
		}
		for _, fa := range payload.Data.FixedAssets {
			if p := remapAccountID(&fa.AssetAccountID); p != nil {
				fa.AssetAccountID = *p
			}
			if p := remapAccountID(&fa.AccumDeprAccountID); p != nil {
				fa.AccumDeprAccountID = *p
			}
			if p := remapAccountID(&fa.DeprExpenseAccountID); p != nil {
				fa.DeprExpenseAccountID = *p
			}
			var existing models.FixedAsset
			if fa.ID != 0 && tx.Where("id = ?", fa.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&fa).Error; err != nil {
					return err
				}
			} else if err := tx.Create(&fa).Error; err != nil {
				return err
			}
		}
		for _, de := range payload.Data.FixedAssetDepreciation {
			var existing models.FixedAssetDepreciationEntry
			if de.ID != 0 && tx.Where("id = ?", de.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&de).Error; err != nil {
					return err
				}
			} else if err := tx.Create(&de).Error; err != nil {
				return err
			}
		}
		for _, ln := range payload.Data.Loans {
			if p := remapAccountID(&ln.ChartAccountID); p != nil {
				ln.ChartAccountID = *p
			}
			if p := remapAccountID(&ln.InterestAccountID); p != nil {
				ln.InterestAccountID = *p
			}
			ln.PaymentBankAccountID = remapAccountID(ln.PaymentBankAccountID)
			var existing models.LoanAccount
			if ln.ID != 0 && tx.Where("id = ?", ln.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&ln).Error; err != nil {
					return err
				}
			} else if err := tx.Create(&ln).Error; err != nil {
				return err
			}
		}
		for _, ll := range payload.Data.LoanScheduleLines {
			var existing models.LoanScheduleLine
			if ll.ID != 0 && tx.Where("id = ?", ll.ID).First(&existing).Error == nil {
				if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&ll).Error; err != nil {
					return err
				}
			} else if err := tx.Create(&ll).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable(&models.RecurringTemplate{}) {
			for _, rt := range payload.Data.RecurringTemplates {
				var existing models.RecurringTemplate
				if rt.ID != 0 && tx.Where("id = ?", rt.ID).First(&existing).Error == nil {
					if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&rt).Error; err != nil {
						return err
					}
				} else if err := tx.Create(&rt).Error; err != nil {
					return err
				}
			}
		}
		if tx.Migrator().HasTable(&models.CsvMappingProfile{}) {
			for _, mp := range payload.Data.CsvMappingProfiles {
				var existing models.CsvMappingProfile
				if mp.ID != 0 && tx.Where("id = ?", mp.ID).First(&existing).Error == nil {
					if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&mp).Error; err != nil {
						return err
					}
				} else if err := tx.Create(&mp).Error; err != nil {
					return err
				}
			}
		}

		// 13. Restore PeriodAuditLogs & Preserved JournalEntries/Lines
		if tx.Migrator().HasTable(&models.PeriodAuditLog{}) {
			for _, pal := range payload.Data.PeriodAuditLogs {
				var existing models.PeriodAuditLog
				if pal.ID != 0 && tx.Where("id = ?", pal.ID).First(&existing).Error == nil {
					if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&pal).Error; err != nil {
						return err
					}
				} else if err := tx.Create(&pal).Error; err != nil {
					return err
				}
			}
		}

		if tx.Migrator().HasTable(&models.JournalEntry{}) && tx.Migrator().HasTable(&models.JournalLine{}) {
			linesByJE := make(map[uint][]models.JournalLine)
			for _, jl := range payload.Data.JournalLines {
				linesByJE[jl.JournalEntryID] = append(linesByJE[jl.JournalEntryID], jl)
			}
			jeIDRemap := make(map[uint]uint)

			for _, je := range payload.Data.JournalEntries {
				if !preservedJournalSourceTypes[je.SourceType] {
					continue
				}
				oldID := je.ID
				je.Lines = nil
				var existing models.JournalEntry
				var persistedID uint
				if je.EntryNumber != "" && tx.Where("entry_number = ?", je.EntryNumber).First(&existing).Error == nil {
					if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&je).Error; err != nil {
						return err
					}
					if err := tx.Where("journal_entry_id = ?", existing.ID).Delete(&models.JournalLine{}).Error; err != nil {
						return err
					}
					persistedID = existing.ID
				} else {
					if err := tx.Create(&je).Error; err != nil {
						return err
					}
					persistedID = je.ID
				}
				if oldID != 0 {
					jeIDRemap[oldID] = persistedID
				}
				for _, jl := range linesByJE[oldID] {
					jl.ID = 0
					jl.JournalEntryID = persistedID
					if remapped := remapAccountID(&jl.ChartAccountID); remapped != nil {
						jl.ChartAccountID = *remapped
					}
					if err := tx.Create(&jl).Error; err != nil {
						return err
					}
				}
			}

			for oldJEID, newJEID := range jeIDRemap {
				if oldJEID == newJEID {
					continue
				}
				if tx.Migrator().HasTable(&models.FixedAssetDepreciationEntry{}) {
					_ = tx.Model(&models.FixedAssetDepreciationEntry{}).Where("journal_entry_id = ?", oldJEID).Update("journal_entry_id", newJEID).Error
				}
				if tx.Migrator().HasTable(&models.LoanScheduleLine{}) {
					_ = tx.Model(&models.LoanScheduleLine{}).Where("journal_entry_id = ?", oldJEID).Update("journal_entry_id", newJEID).Error
				}
				if tx.Migrator().HasTable(&models.AccrualPeriodLine{}) {
					_ = tx.Model(&models.AccrualPeriodLine{}).Where("journal_entry_id = ?", oldJEID).Update("journal_entry_id", newJEID).Error
				}
			}
		}

		return nil
	})

	if err != nil {
		return err
	}

	_ = utils.SyncAllJournalEntries(database)
	utils.RunReconciliation()

	events.Broadcast("SETTINGS_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("RECONCILIATION_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)

	return nil
}

func buildChartOfAccountsXLSXSheet() utils.XLSXSheetSpec {
	var coa []models.ChartAccount
	_ = db.DB.Order("code ASC").Find(&coa).Error
	rows := make([][]interface{}, 0, len(coa))
	for _, a := range coa {
		rows = append(rows, []interface{}{a.Code, a.Name, a.Type, a.SubType, a.NormalBalance, a.ScheduleCLine, a.Active, a.Description})
	}
	return utils.XLSXSheetSpec{
		Name:    "Chart of Accounts",
		Headers: []string{"Code", "Name", "Type", "SubType", "Normal Balance", "Schedule C Line", "Active", "Description"},
		Rows:    rows,
	}
}

func buildPLXLSXSheet(sheetName, startDate, endDate, basis string) (utils.XLSXSheetSpec, error) {
	pl, err := buildProfitLossFromGL(db.DB, startDate, endDate, basis)
	if err != nil {
		return utils.XLSXSheetSpec{}, err
	}
	var rows [][]interface{}
	for _, r := range pl.Revenue {
		rows = append(rows, []interface{}{"REVENUE", r.AccountCode, r.AccountName, r.Total.Dollars()})
	}
	rows = append(rows, []interface{}{"SUBTOTAL", "", "Total Revenue", pl.TotalRevenue.Dollars()})
	for _, e := range pl.Expenses {
		rows = append(rows, []interface{}{"EXPENSE", e.AccountCode, e.AccountName, e.Total.Dollars()})
	}
	rows = append(rows, []interface{}{"SUBTOTAL", "", "Total Expenses", pl.TotalExpenses.Dollars()})
	rows = append(rows, []interface{}{"SUMMARY", "", "Net Income", pl.NetIncome.Dollars()})
	return utils.XLSXSheetSpec{
		Name:         sheetName,
		Headers:      []string{"Section", "Account Code", "Account Name", "Amount"},
		Rows:         rows,
		CurrencyCols: []int{3},
	}, nil
}

func buildBalanceSheetXLSXSheet(asOf, basis string) (utils.XLSXSheetSpec, error) {
	bs, err := computeBalanceSheetData(asOf, basis)
	if err != nil {
		return utils.XLSXSheetSpec{}, err
	}
	var rows [][]interface{}
	for _, a := range bs.Assets {
		rows = append(rows, []interface{}{"ASSET", a.AccountCode, a.AccountName, a.SubType, a.Balance.Dollars()})
	}
	rows = append(rows, []interface{}{"TOTAL", "", "Total Assets", "", bs.TotalAssets.Dollars()})
	for _, l := range bs.Liabilities {
		rows = append(rows, []interface{}{"LIABILITY", l.AccountCode, l.AccountName, l.SubType, l.Balance.Dollars()})
	}
	rows = append(rows, []interface{}{"TOTAL", "", "Total Liabilities", "", bs.TotalLiabilities.Dollars()})
	for _, eq := range bs.Equity {
		rows = append(rows, []interface{}{"EQUITY", eq.AccountCode, eq.AccountName, eq.SubType, eq.Balance.Dollars()})
	}
	rows = append(rows, []interface{}{"EQUITY", "", "Current Net Income", "", bs.NetIncome.Dollars()})
	rows = append(rows, []interface{}{"TOTAL", "", "Total Equity", "", bs.TotalEquity.Dollars()})
	return utils.XLSXSheetSpec{
		Name:         "Balance Sheet",
		Headers:      []string{"Section", "Account Code", "Account Name", "SubType", "Balance"},
		Rows:         rows,
		CurrencyCols: []int{4},
	}, nil
}

func buildTrialBalanceXLSXSheet(startDate, endDate, basis string) (utils.XLSXSheetSpec, error) {
	tb, err := BuildTrialBalanceDataGL(startDate, endDate, basis)
	if err != nil {
		return utils.XLSXSheetSpec{}, err
	}
	rows := make([][]interface{}, 0, len(tb.Accounts)+1)
	for _, a := range tb.Accounts {
		rows = append(rows, []interface{}{a.AccountCode, a.AccountName, a.AccountType, a.NetDebit.Dollars(), a.NetCredit.Dollars()})
	}
	rows = append(rows, []interface{}{"TOTAL", "", "", tb.TotalDebit.Dollars(), tb.TotalCredit.Dollars()})
	return utils.XLSXSheetSpec{
		Name:         "Trial Balance",
		Headers:      []string{"Account Code", "Account Name", "Account Type", "Net Debit", "Net Credit"},
		Rows:         rows,
		CurrencyCols: []int{3, 4},
	}, nil
}

func buildCashFlowXLSXSheets(startDate, endDate, basis string) ([]utils.XLSXSheetSpec, error) {
	cf, err := computeCashFlowData(startDate, endDate, basis)
	if err != nil {
		return nil, err
	}
	summaryRows := [][]interface{}{
		{"Operating Cash Flow", cf.OperatingCashFlow.Dollars()},
		{"Investing Cash Flow", cf.InvestingCashFlow.Dollars()},
		{"Financing Cash Flow", cf.FinancingCashFlow.Dollars()},
		{"Beginning Cash", cf.BeginningCash.Dollars()},
		{"Net Cash Flow", cf.NetCashFlow.Dollars()},
		{"Ending Cash", cf.EndingCash.Dollars()},
	}
	periodRows := make([][]interface{}, 0, len(cf.Periods))
	for _, p := range cf.Periods {
		periodRows = append(periodRows, []interface{}{p.Period, p.CashIn.Dollars(), p.CashOut.Dollars(), p.NetCashFlow.Dollars(), p.RunningCashTotal.Dollars()})
	}
	return []utils.XLSXSheetSpec{
		{Name: "Cash Flow", Headers: []string{"Metric", "Amount"}, Rows: summaryRows, CurrencyCols: []int{1}},
		{Name: "Monthly Cash Flow", Headers: []string{"Period", "Cash In", "Cash Out", "Net Cash Flow", "Running Cash"}, Rows: periodRows, CurrencyCols: []int{1, 2, 3, 4}},
	}, nil
}

func buildGeneralLedgerXLSXSheet(startDate, endDate string) utils.XLSXSheetSpec {
	type glXRow struct {
		EntryDate      time.Time
		EntryNumber    string
		SourceType     string
		BasisScope     string
		AccountCode    string
		AccountName    string
		Debit          models.Money
		Credit         models.Money
		Description    string
		VendorOrClient string
	}
	var glRows []glXRow
	if db.DB.Migrator().HasTable(&models.JournalLine{}) {
		glQ := db.DB.Table("journal_lines jl").
			Select("je.entry_date, je.entry_number, je.source_type, je.basis_scope, ca.code as account_code, ca.name as account_name, jl.debit, jl.credit, jl.description, jl.vendor_or_client").
			Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
			Joins("LEFT JOIN chart_accounts ca ON ca.id = jl.chart_account_id").
			Where("COALESCE(je.status, 'POSTED') NOT IN ('DRAFT', 'VOIDED')")
		glQ = ApplyDateRange(glQ, "je.entry_date", startDate, endDate)
		_ = glQ.Order("je.entry_date ASC, je.id ASC, jl.line_order ASC").Scan(&glRows).Error
	}
	rows := make([][]interface{}, 0, len(glRows))
	for _, r := range glRows {
		rows = append(rows, []interface{}{
			r.EntryDate.Format("2006-01-02"), r.EntryNumber, r.SourceType, r.BasisScope,
			r.AccountCode, r.AccountName, r.Debit.Dollars(), r.Credit.Dollars(), r.Description, r.VendorOrClient,
		})
	}
	return utils.XLSXSheetSpec{
		Name:         "General Ledger",
		Headers:      []string{"Entry Date", "Entry #", "Source", "Basis Scope", "Account Code", "Account Name", "Debit", "Credit", "Description", "Payee"},
		Rows:         rows,
		CurrencyCols: []int{6, 7},
	}
}

func buildAccountantMasterWorkbook(year int, startDate, endDate, asOfDate string) ([]byte, error) {
	var sheets []utils.XLSXSheetSpec
	sheets = append(sheets, buildChartOfAccountsXLSXSheet())

	if tbSheet, err := buildTrialBalanceXLSXSheet(startDate, endDate, "ACCRUAL"); err == nil {
		sheets = append(sheets, tbSheet)
	}
	if plAcc, err := buildPLXLSXSheet("P&L (Accrual)", startDate, endDate, "ACCRUAL"); err == nil {
		sheets = append(sheets, plAcc)
	}
	if plCash, err := buildPLXLSXSheet("P&L (Cash)", startDate, endDate, "CASH"); err == nil {
		sheets = append(sheets, plCash)
	}
	if bsSheet, err := buildBalanceSheetXLSXSheet(asOfDate, "ACCRUAL"); err == nil {
		sheets = append(sheets, bsSheet)
	}
	if cfSheets, err := buildCashFlowXLSXSheets(startDate, endDate, "ACCRUAL"); err == nil && len(cfSheets) > 0 {
		sheets = append(sheets, cfSheets[0])
	}
	sheets = append(sheets, buildGeneralLedgerXLSXSheet(startDate, endDate))

	var assets []models.FixedAsset
	if db.DB.Migrator().HasTable(&models.FixedAsset{}) {
		_ = db.DB.Order("asset_code ASC").Find(&assets).Error
	}
	faRows := make([][]interface{}, 0, len(assets))
	for _, fa := range assets {
		nbv := fa.CostBasis.Sub(fa.AccumulatedBookDepr)
		faRows = append(faRows, []interface{}{fa.AssetCode, fa.Name, fa.AssetClass, fa.PlacedInServiceDate.Format("2006-01-02"), fa.CostBasis.Dollars(), fa.AccumulatedBookDepr.Dollars(), nbv.Dollars(), fa.AccumulatedTaxDepr.Dollars(), fa.Status})
	}
	sheets = append(sheets, utils.XLSXSheetSpec{
		Name:         "Fixed Assets",
		Headers:      []string{"Asset Code", "Name", "Class", "Placed In Service", "Cost Basis", "Accum Book Depr", "Net Book Value", "Accum Tax Depr", "Status"},
		Rows:         faRows,
		CurrencyCols: []int{4, 5, 6, 7},
	})

	var loans []models.LoanAccount
	if db.DB.Migrator().HasTable(&models.LoanAccount{}) {
		_ = db.DB.Preload("ScheduleLines").Order("start_date ASC").Find(&loans).Error
	}
	rollHeaders, rollRows, _, _ := buildLoanExportTables(loans)
	sheets = append(sheets, utils.XLSXSheetSpec{
		Name:         "Loans",
		Headers:      rollHeaders,
		Rows:         rollRows,
		CurrencyCols: []int{3, 4, 5, 6, 9},
	})
	_ = year
	return utils.BuildWorkbookBytes(sheets)
}

// ExportReportXLSX streams a formatted multi-sheet or tabular .xlsx export for any standardized financial report.
func ExportReportXLSX(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	reportKey := strings.ToLower(strings.TrimSpace(c.Params("reportKey")))
	basis := resolveAccountingBasis(c)
	startDate := strings.TrimSpace(c.Query("startDate"))
	endDate := strings.TrimSpace(c.Query("endDate"))
	asOf := strings.TrimSpace(c.Query("asOf"))
	if asOf == "" {
		asOf = strings.TrimSpace(c.Query("asOfDate"))
	}
	if asOf == "" {
		asOf = endDate
	}
	if asOf == "" {
		asOf = time.Now().UTC().Format("2006-01-02")
	}
	year := time.Now().UTC().Year()
	if yrStr := strings.TrimSpace(c.Query("year")); yrStr != "" {
		if parsed, err := strconv.Atoi(yrStr); err == nil && parsed >= 1990 && parsed <= 2100 {
			year = parsed
		}
	}

	var sheets []utils.XLSXSheetSpec
	switch reportKey {
	case "pl":
		s, err := buildPLXLSXSheet("Profit & Loss", startDate, endDate, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		sheets = append(sheets, s)
	case "balance-sheet":
		s, err := buildBalanceSheetXLSXSheet(asOf, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		sheets = append(sheets, s)
	case "cash-flow":
		cfSheets, err := buildCashFlowXLSXSheets(startDate, endDate, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		sheets = append(sheets, cfSheets...)
	case "trial-balance":
		s, err := buildTrialBalanceXLSXSheet(startDate, endDate, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		sheets = append(sheets, s)
	case "general-ledger":
		sheets = append(sheets, buildGeneralLedgerXLSXSheet(startDate, endDate))
	case "vendor-spend":
		vs, err := buildVendorSpendForRange(startDate, endDate)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		rows := make([][]interface{}, 0, len(vs.Vendors))
		for _, v := range vs.Vendors {
			rows = append(rows, []interface{}{v.VendorName, v.TotalSpend.Dollars(), v.NonCardSpend.Dollars(), v.CardSpend.Dollars(), v.TransactionCount, v.PercentOfTotal, v.W9Status, v.Reportable1099NEC})
		}
		sheets = append(sheets, utils.XLSXSheetSpec{
			Name:         "Vendor Spend",
			Headers:      []string{"Vendor", "Total Spend", "1099-NEC Eligible", "Card Spend", "Tx Count", "% of Total", "W-9 Status", "1099-NEC >= $600"},
			Rows:         rows,
			CurrencyCols: []int{1, 2, 3},
		})
	case "customer-income":
		ci, err := buildCustomerIncomeForRange(startDate, endDate, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		rows := make([][]interface{}, 0, len(ci.Customers))
		for _, item := range ci.Customers {
			rows = append(rows, []interface{}{item.CustomerName, item.InvoiceCount, item.GrossInvoiced.Dollars(), item.CreditMemos.Dollars(), item.NetIncome.Dollars(), item.PercentOfTotal, item.OpenBalance.Dollars()})
		}
		sheets = append(sheets, utils.XLSXSheetSpec{
			Name:         "Income by Customer",
			Headers:      []string{"Customer", "Invoices", "Gross Invoiced", "Credit Memos", "Net Income", "% of Total", "Open A/R"},
			Rows:         rows,
			CurrencyCols: []int{2, 3, 4, 6},
		})
	case "ar-aging":
		ar, err := buildARAgingDataForDate(asOf, 90, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		summaryRows := make([][]interface{}, 0, len(ar.Buckets))
		var detailRows [][]interface{}
		for _, b := range ar.Buckets {
			summaryRows = append(summaryRows, []interface{}{b.BucketName, b.Count, b.TotalAmount.Dollars()})
			for _, inv := range b.Invoices {
				detailRows = append(detailRows, []interface{}{b.BucketName, inv.InvoiceNumber, inv.ClientName, inv.IssueDate, inv.DueDate, inv.TotalAmount.Dollars(), inv.AmountPaid.Dollars(), inv.BalanceDue.Dollars(), inv.DaysOverdue, inv.Status})
			}
		}
		sheets = append(sheets,
			utils.XLSXSheetSpec{Name: "AR Aging Summary", Headers: []string{"Bucket", "Invoice Count", "Total Amount"}, Rows: summaryRows, CurrencyCols: []int{2}},
			utils.XLSXSheetSpec{Name: "Open Invoices", Headers: []string{"Bucket", "Invoice #", "Client", "Issue Date", "Due Date", "Total", "Paid", "Balance Due", "Days Past Due", "Status"}, Rows: detailRows, CurrencyCols: []int{5, 6, 7}},
		)
	case "ap-aging":
		ap, err := buildAPAgingDataForDate(asOf, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		summaryRows := make([][]interface{}, 0, len(ap.Buckets))
		var detailRows [][]interface{}
		for _, b := range ap.Buckets {
			summaryRows = append(summaryRows, []interface{}{b.BucketName, b.Count, b.TotalAmount.Dollars()})
			for _, bill := range b.Expenses {
				detailRows = append(detailRows, []interface{}{b.BucketName, bill.Vendor, bill.Description, bill.BillDate, bill.DueDate, bill.TotalAmount.Dollars(), bill.AmountPaid.Dollars(), bill.BalanceDue.Dollars(), bill.DaysOverdue, bill.PaymentStatus})
			}
		}
		sheets = append(sheets,
			utils.XLSXSheetSpec{Name: "AP Aging Summary", Headers: []string{"Bucket", "Bill Count", "Total Amount"}, Rows: summaryRows, CurrencyCols: []int{2}},
			utils.XLSXSheetSpec{Name: "Open Bills", Headers: []string{"Bucket", "Vendor", "Description", "Bill Date", "Due Date", "Total", "Paid", "Balance Due", "Days Past Due", "Status"}, Rows: detailRows, CurrencyCols: []int{5, 6, 7}},
		)
	case "schedule-c":
		scStart := startDate
		scEnd := endDate
		if scStart == "" {
			scStart = fmt.Sprintf("%d-01-01", year)
		}
		if scEnd == "" {
			scEnd = fmt.Sprintf("%d-12-31", year)
		}
		sc, err := BuildScheduleCData(scStart, scEnd, year)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		var rows [][]interface{}
		for _, il := range sc.IncomeLines {
			rows = append(rows, []interface{}{"INCOME", il.LineNumber, il.LineName, il.Amount.Dollars(), 100.0, il.Amount.Dollars()})
		}
		for _, el := range sc.ExpenseLines {
			rows = append(rows, []interface{}{"EXPENSE", el.LineNumber, el.LineName, el.GrossAmount.Dollars(), el.DeductiblePercent, el.DeductibleAmount.Dollars()})
		}
		rows = append(rows, []interface{}{"SUMMARY", "", "Net Profit or Loss", sc.NetProfitOrLoss.Dollars(), 100.0, sc.NetProfitOrLoss.Dollars()})
		sheets = append(sheets, utils.XLSXSheetSpec{
			Name:         "Schedule C",
			Headers:      []string{"Part", "Line #", "Description", "Gross Amount", "Deductible %", "Allowable Amount"},
			Rows:         rows,
			CurrencyCols: []int{3, 5},
		})
	case "tax-summary":
		ts, err := utils.BuildEntityTaxSummary(db.DB, year, "", "")
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		var linesRows [][]interface{}
		for _, il := range ts.IncomeLines {
			linesRows = append(linesRows, []interface{}{"INCOME", il.FormLine, il.LineTitle, il.GrossAmount.Dollars(), 100.0, il.AllowableDeduction.Dollars()})
		}
		for _, dl := range ts.DeductionLines {
			linesRows = append(linesRows, []interface{}{dl.Section, dl.FormLine, dl.LineTitle, dl.GrossAmount.Dollars(), dl.DeductiblePercent, dl.AllowableDeduction.Dollars()})
		}
		m1Rows := [][]interface{}{
			{"Book Net Income (GAAP)", ts.ScheduleM1.BookNetIncomeGAAP.Dollars()},
			{"Estimated Taxable Income", ts.ScheduleM1.EstimatedTaxableInc.Dollars()},
			{"Schedule L Assets", ts.ScheduleL.TotalAssets.Dollars()},
			{"Schedule L Liabilities", ts.ScheduleL.TotalLiabilities.Dollars()},
			{"Schedule L Equity", ts.ScheduleL.TotalEquity.Dollars()},
		}
		sheets = append(sheets,
			utils.XLSXSheetSpec{Name: "Entity Tax Lines", Headers: []string{"Section", "Form Line", "Description", "Gross", "Deductible %", "Allowable"}, Rows: linesRows, CurrencyCols: []int{3, 5}},
			utils.XLSXSheetSpec{Name: "Schedule M1 & L", Headers: []string{"Metric", "Amount"}, Rows: m1Rows, CurrencyCols: []int{1}},
		)
	case "sales-tax":
		st, err := buildSalesTaxLiabilityForRange(startDate, endDate, basis)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		rows := make([][]interface{}, 0, len(st.Jurisdictions))
		for _, j := range st.Jurisdictions {
			rows = append(rows, []interface{}{j.Jurisdiction, j.Agency, j.Code, j.Name, j.RatePercent, j.InvoiceCount, j.TaxableSales.Dollars(), j.ExemptSales.Dollars(), j.TaxCollected.Dollars()})
		}
		sheets = append(sheets, utils.XLSXSheetSpec{
			Name:         "Sales Tax Liability",
			Headers:      []string{"Jurisdiction", "Agency", "Code", "Rate Name", "Rate %", "Invoices", "Taxable Sales", "Exempt Sales", "Tax Collected"},
			Rows:         rows,
			CurrencyCols: []int{6, 7, 8},
		})
	default:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": fmt.Sprintf("unsupported reportKey %q", reportKey)})
	}

	raw, err := utils.BuildWorkbookBytes(sheets)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	filename := fmt.Sprintf("%s_%s.xlsx", strings.ReplaceAll(reportKey, "-", "_"), time.Now().UTC().Format("2006-01-02"))
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(raw)
}
