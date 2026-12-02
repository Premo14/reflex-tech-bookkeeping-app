package controllers

import (
	"archive/zip"
	"bytes"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"
	"strings"
	"testing"
	"time"
)

var arTestAsOf = time.Date(2026, 11, 12, 14, 30, 0, 0, time.UTC)

// arInv builds a test invoice whose due date is offsetDays days relative to
// arTestAsOf (negative = past due).
func arInv(id uint, num, client string, offsetDays int, total, paid float64, status string) models.Invoice {
	return models.Invoice{
		ID:            id,
		InvoiceNumber: num,
		ClientName:    client,
		IssueDate:     arTestAsOf.AddDate(0, 0, -60),
		DueDate:       arTestAsOf.AddDate(0, 0, offsetDays),
		TotalAmount:   models.NewMoney(total),
		AmountPaid:    models.NewMoney(paid),
		BalanceDue:    models.NewMoney(total - paid),
		Status:        status,
	}
}

func bucketIndex(t *testing.T, r ARAgingReportData, name string) int {
	t.Helper()
	for i, b := range r.Buckets {
		if b.BucketName == name {
			return i
		}
	}
	t.Fatalf("bucket %q not found in report", name)
	return -1
}

// TestBuildARAgingBucketWindowing verifies the exact bucket boundary days:
// 0/Current, 1, 30, 31, 60, 61, 90, 91.
func TestBuildARAgingBucketWindowing(t *testing.T) {
	cases := []struct {
		offset int
		bucket string
	}{
		{0, "Current (Not Due)"},
		{1, "1 - 30 Days Overdue"},
		{30, "1 - 30 Days Overdue"},
		{31, "31 - 60 Days Overdue"},
		{60, "31 - 60 Days Overdue"},
		{61, "61 - 90 Days Overdue"},
		{90, "61 - 90 Days Overdue"},
		{91, "90+ Days Overdue"},
	}

	for _, c := range cases {
		report := BuildARAgingData(
			[]models.Invoice{arInv(1, "INV-1", "Client A", -c.offset, 100, 0, "OVERDUE")},
			arTestAsOf,
			models.NewMoney(100),
			90,
		)
		idx := bucketIndex(t, report, c.bucket)
		if report.Buckets[idx].Count != 1 {
			t.Errorf("offset %d: expected invoice in bucket %q, got counts: %+v", c.offset, c.bucket, report.Buckets)
		}
	}
}

// TestBuildARAgingTimeOfDayIgnored pins the calendar-day rule: a due date of
// 23:59 with an as-of time of 00:30 the next morning is exactly 1 day past due
// (the old elapsed-hours Floor math reported 0).
func TestBuildARAgingTimeOfDayIgnored(t *testing.T) {
	inv := models.Invoice{
		ID:            2,
		InvoiceNumber: "INV-2",
		ClientName:    "Client B",
		IssueDate:     time.Date(2026, 10, 10, 23, 59, 0, 0, time.UTC),
		DueDate:       time.Date(2026, 11, 11, 23, 59, 0, 0, time.UTC),
		TotalAmount:   models.NewMoney(250),
		AmountPaid:    models.NewMoney(0),
		BalanceDue:    models.NewMoney(250),
		Status:        "OVERDUE",
	}
	asOf := time.Date(2026, 11, 12, 0, 30, 0, 0, time.UTC)

	report := BuildARAgingData([]models.Invoice{inv}, asOf, models.NewMoney(250), 90)

	if report.Buckets[bucketIndex(t, report, "1 - 30 Days Overdue")].Count != 1 {
		t.Fatalf("expected invoice 1 day past due, got buckets: %+v", report.Buckets)
	}
	if report.Buckets[bucketIndex(t, report, "Current (Not Due)")].Count != 0 {
		t.Fatalf("expected zero current invoices, got %+v", report.Buckets)
	}
}

// TestBuildARAgingDueDateOnAsOfIsCurrent: an invoice due exactly on the as-of
// date (any time of day) is still within terms -> Current.
func TestBuildARAgingDueDateOnAsOfIsCurrent(t *testing.T) {
	inv := models.Invoice{
		ID:            3,
		InvoiceNumber: "INV-3",
		ClientName:    "Client C",
		IssueDate:     time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC),
		DueDate:       time.Date(2026, 11, 12, 9, 15, 0, 0, time.UTC),
		TotalAmount:   models.NewMoney(100),
		AmountPaid:    models.NewMoney(0),
		BalanceDue:    models.NewMoney(100),
		Status:        "SENT",
	}

	report := BuildARAgingData([]models.Invoice{inv}, arTestAsOf, models.NewMoney(100), 90)

	if report.Buckets[bucketIndex(t, report, "Current (Not Due)")].Count != 1 {
		t.Fatalf("invoice due on as-of date must be Current, got %+v", report.Buckets)
	}
	if report.TotalOverdue.Cents != 0 {
		t.Fatalf("expected $0 overdue, got %v", report.TotalOverdue)
	}
}

// TestBuildARAgingDSOAndDelinquency verifies DSO = Receivables/CreditSales x
// window and DelinquencyRate = Overdue/Receivables x 100, including the
// zero-credit-sales guard.
func TestBuildARAgingDSOAndDelinquency(t *testing.T) {
	invoices := []models.Invoice{
		arInv(1, "INV-1", "Client A", -40, 2500, 0, "OVERDUE"),         // $2,500 overdue
		arInv(2, "INV-2", "Client A", 10, 2000, 0, "SENT"),             // $2,000 current
		arInv(3, "INV-3", "Client B", -5, 1500, 500, "PARTIALLY_PAID"), // $1,000 overdue
	}

	report := BuildARAgingData(invoices, arTestAsOf, models.NewMoney(4500), 90)

	if report.TotalReceivables.Cents != 550000 {
		t.Errorf("expected total receivables $5,500, got %v", report.TotalReceivables)
	}
	if report.TotalOverdue.Cents != 350000 {
		t.Errorf("expected total overdue $3,500, got %v", report.TotalOverdue)
	}
	if report.TotalCurrent.Cents != 200000 {
		t.Errorf("expected total current $2,000, got %v", report.TotalCurrent)
	}
	// DSO = 5500 / 4500 * 90 = 110.0 days
	if report.DSODays != 110.0 {
		t.Errorf("expected DSO 110.0 days, got %v", report.DSODays)
	}
	// Delinquency = 3500 / 5500 * 100 = 63.6%
	if report.DelinquencyRate != 63.6 {
		t.Errorf("expected delinquency 63.6%%, got %v", report.DelinquencyRate)
	}

	// Zero credit sales -> DSO must be 0 (no divide-by-zero).
	zero := BuildARAgingData(invoices, arTestAsOf, models.NewMoney(0), 90)
	if zero.DSODays != 0 {
		t.Errorf("expected DSO 0 with no credit sales, got %v", zero.DSODays)
	}

	// No receivables -> delinquency 0, non-nil empty Clients slice.
	empty := BuildARAgingData(nil, arTestAsOf, models.NewMoney(1000), 90)
	if empty.DelinquencyRate != 0 || empty.TotalReceivables.Cents != 0 {
		t.Errorf("expected empty report with zero metrics, got %+v", empty)
	}
	if empty.Clients == nil {
		t.Errorf("expected non-nil empty Clients slice, got nil")
	}
}

// TestBuildARAgingOldestDueDateIsMinAcrossAllInvoices pins that the client's
// oldest due date is the minimum across ALL open invoices (current included)
// and is independent of input slice order.
func TestBuildARAgingOldestDueDateIsMinAcrossAllInvoices(t *testing.T) {
	// Deliberately unsorted: future-due invoice first.
	invoices := []models.Invoice{
		arInv(2, "INV-2", "Client X", 12, 100, 0, "SENT"),    // due +12 days (current)
		arInv(1, "INV-1", "Client X", -3, 200, 0, "OVERDUE"), // due -3 days
	}

	report := BuildARAgingData(invoices, arTestAsOf, models.NewMoney(300), 90)

	if len(report.Clients) != 1 {
		t.Fatalf("expected 1 client, got %+v", report.Clients)
	}
	want := arTestAsOf.AddDate(0, 0, -3).Format("2006-01-02")
	if report.Clients[0].OldestDueDate != want {
		t.Errorf("expected oldest due date %s, got %s", want, report.Clients[0].OldestDueDate)
	}
	if report.Clients[0].InvoiceCount != 2 {
		t.Errorf("expected 2 invoices for client, got %d", report.Clients[0].InvoiceCount)
	}
	if report.Clients[0].OverdueAmount.Cents != 20000 {
		t.Errorf("expected $200 overdue, got %v", report.Clients[0].OverdueAmount)
	}
	if report.Clients[0].CurrentAmount.Cents != 10000 {
		t.Errorf("expected $100 current, got %v", report.Clients[0].CurrentAmount)
	}
}

// TestBuildARAgingIntegerCentPrecision verifies receivable totals are exact in
// integer cents (no float drift): $0.10 + $0.20 == $0.30 exactly.
func TestBuildARAgingIntegerCentPrecision(t *testing.T) {
	invoices := []models.Invoice{
		arInv(1, "INV-1", "Tiny Co", -1, 0.10, 0, "OVERDUE"),
		arInv(2, "INV-2", "Tiny Co", -2, 0.20, 0, "OVERDUE"),
	}
	report := BuildARAgingData(invoices, arTestAsOf, models.NewMoney(0.30), 90)
	if report.TotalReceivables.Cents != 30 {
		t.Fatalf("expected exactly 30 cents, got %d", report.TotalReceivables.Cents)
	}
	if report.Buckets[bucketIndex(t, report, "1 - 30 Days Overdue")].TotalAmount.Cents != 30 {
		t.Fatalf("expected bucket total of 30 cents, got %v", report.Buckets)
	}
}

// TestARReceivableFallback pins the uncollected-balance derivation:
// prefer stored BalanceDue, fall back to Total-Paid, then Total.
func TestARReceivableFallback(t *testing.T) {
	// Stored balance present -> used as-is.
	if got := arReceivableFor(models.Invoice{
		TotalAmount: models.NewMoney(1000), AmountPaid: models.NewMoney(400), BalanceDue: models.NewMoney(500),
	}); got.Cents != 50000 {
		t.Errorf("expected stored balance 50000c, got %v", got)
	}
	// Stale zero balance with partial payment -> Total - Paid.
	if got := arReceivableFor(models.Invoice{
		TotalAmount: models.NewMoney(1000), AmountPaid: models.NewMoney(300), BalanceDue: models.NewMoney(0),
	}); got.Cents != 70000 {
		t.Errorf("expected fallback 70000c, got %v", got)
	}
	// Stale zero balance, nothing paid -> full Total.
	if got := arReceivableFor(models.Invoice{
		TotalAmount: models.NewMoney(1000), AmountPaid: models.NewMoney(0), BalanceDue: models.NewMoney(0),
	}); got.Cents != 100000 {
		t.Errorf("expected fallback 100000c, got %v", got)
	}
}

func TestBuildCashFlowData_MultiMonthFlows(t *testing.T) {
	tJan := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)
	tFeb := time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC)
	tMar := time.Date(2026, 3, 5, 10, 0, 0, 0, time.UTC)

	txs := []CashFlowRawTx{
		// Jan: Inflow $5,000.00, Outflow $2,000.00 -> Net $3,000.00
		{Date: tJan, Amount: models.Money{Cents: 500000}},
		{Date: tJan.Add(24 * time.Hour), Amount: models.Money{Cents: -200000}},

		// Feb: Inflow $3,000.00, Outflow $3,500.00 -> Net -$500.00
		{Date: tFeb, Amount: models.Money{Cents: 300000}},
		{Date: tFeb.Add(24 * time.Hour), Amount: models.Money{Cents: -350000}},

		// Mar: Inflow $2,000.00, Outflow $500.00 -> Net $1,500.00
		{Date: tMar, Amount: models.Money{Cents: 200000}},
		{Date: tMar.Add(24 * time.Hour), Amount: models.Money{Cents: -50000}},
	}

	report := BuildCashFlowData(CashFlowBuilderInput{
		StartDate:    "2026-01-01",
		EndDate:      "2026-03-31",
		Transactions: txs,
	})

	// Total cash in: 5000 + 3000 + 2000 = 10,000.00 (1000000 cents)
	if report.TotalCashIn.Cents != 1000000 {
		t.Errorf("Expected TotalCashIn 1000000, got %d", report.TotalCashIn.Cents)
	}
	// Total cash out: 2000 + 3500 + 500 = 6,000.00 (600000 cents)
	if report.TotalCashOut.Cents != 600000 {
		t.Errorf("Expected TotalCashOut 600000, got %d", report.TotalCashOut.Cents)
	}
	// Net cash flow: 10,000 - 6,000 = 4,000.00 (400000 cents)
	if report.NetCashFlow.Cents != 400000 {
		t.Errorf("Expected NetCashFlow 400000, got %d", report.NetCashFlow.Cents)
	}

	// 3 months
	if len(report.Periods) != 3 {
		t.Fatalf("Expected 3 periods, got %d", len(report.Periods))
	}

	// Jan period:
	jan := report.Periods[0]
	if jan.Period != "2026-01" || jan.CashIn.Cents != 500000 || jan.CashOut.Cents != 200000 || jan.NetCashFlow.Cents != 300000 {
		t.Errorf("Jan period mismatch: %+v", jan)
	}
	if jan.RunningCashTotal.Cents != 300000 {
		t.Errorf("Jan running cash total expected 300000, got %d", jan.RunningCashTotal.Cents)
	}

	// Feb period:
	feb := report.Periods[1]
	if feb.Period != "2026-02" || feb.CashIn.Cents != 300000 || feb.CashOut.Cents != 350000 || feb.NetCashFlow.Cents != -50000 {
		t.Errorf("Feb period mismatch: %+v", feb)
	}
	// Running cash total: 300000 + (-50000) = 250000
	if feb.RunningCashTotal.Cents != 250000 {
		t.Errorf("Feb running cash total expected 250000, got %d", feb.RunningCashTotal.Cents)
	}

	// Mar period:
	mar := report.Periods[2]
	if mar.Period != "2026-03" || mar.CashIn.Cents != 200000 || mar.CashOut.Cents != 50000 || mar.NetCashFlow.Cents != 150000 {
		t.Errorf("Mar period mismatch: %+v", mar)
	}
	// Running cash total: 250000 + 150000 = 400000
	if mar.RunningCashTotal.Cents != 400000 {
		t.Errorf("Mar running cash total expected 400000, got %d", mar.RunningCashTotal.Cents)
	}

	// Averages across 3 months:
	// Avg monthly in: 1000000 / 3 = 333333 cents
	if report.AvgMonthlyInflow.Cents != 333333 {
		t.Errorf("Expected AvgMonthlyInflow 333333, got %d", report.AvgMonthlyInflow.Cents)
	}
	// Avg monthly out: 600000 / 3 = 200000 cents
	if report.AvgMonthlyOutflow.Cents != 200000 {
		t.Errorf("Expected AvgMonthlyOutflow 200000, got %d", report.AvgMonthlyOutflow.Cents)
	}

	// Savings rate: 4,000 / 10,000 * 100 = 40.0%
	if report.SavingsRatePercent != 40.0 {
		t.Errorf("Expected SavingsRatePercent 40.0, got %f", report.SavingsRatePercent)
	}
}

func TestBuildCashFlowData_Empty(t *testing.T) {
	report := BuildCashFlowData(CashFlowBuilderInput{
		StartDate:    "2026-01-01",
		EndDate:      "2026-12-31",
		Transactions: nil,
	})

	if report.TotalCashIn.Cents != 0 {
		t.Errorf("Expected TotalCashIn 0, got %d", report.TotalCashIn.Cents)
	}
	if report.TotalCashOut.Cents != 0 {
		t.Errorf("Expected TotalCashOut 0, got %d", report.TotalCashOut.Cents)
	}
	if report.NetCashFlow.Cents != 0 {
		t.Errorf("Expected NetCashFlow 0, got %d", report.NetCashFlow.Cents)
	}
	if report.SavingsRatePercent != 0.0 {
		t.Errorf("Expected SavingsRatePercent 0.0, got %f", report.SavingsRatePercent)
	}
	if report.Periods == nil {
		t.Errorf("Expected non-nil empty Periods slice, got nil")
	}
	if len(report.Periods) != 0 {
		t.Errorf("Expected 0 periods, got %d", len(report.Periods))
	}
}

func TestBuildCashFlowData_SkipsZeroAmountMemos(t *testing.T) {
	tJan := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)
	tFeb := time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC)

	txs := []CashFlowRawTx{
		{Date: tJan, Amount: models.Money{Cents: 100000}},
		{Date: tJan, Amount: models.Money{Cents: -40000}},
		// Feb only has a $0.00 bank memo — must NOT create a ghost month or dilute monthly averages
		{Date: tFeb, Amount: models.Money{Cents: 0}},
	}

	report := BuildCashFlowData(CashFlowBuilderInput{
		StartDate:    "2026-01-01",
		EndDate:      "2026-02-28",
		Transactions: txs,
	})

	if len(report.Periods) != 1 {
		t.Fatalf("Expected 1 active period (Feb $0 memo skipped), got %d", len(report.Periods))
	}
	if report.AvgMonthlyInflow.Cents != 100000 || report.AvgMonthlyOutflow.Cents != 40000 {
		t.Errorf("Expected averages not diluted by $0 memo month, got avgIn=%d avgOut=%d",
			report.AvgMonthlyInflow.Cents, report.AvgMonthlyOutflow.Cents)
	}
}

func TestBuildTrialBalanceDataEmptyPeriod(t *testing.T) {
	// Querying a date range with zero transactions must still produce a balanced report
	report, err := BuildTrialBalanceData("1970-01-01", "1970-01-02")
	if err != nil {
		t.Fatalf("BuildTrialBalanceData failed: %v", err)
	}

	if !report.IsBalanced {
		t.Fatalf("Expected empty period to be balanced, got variance: %d cents", report.VarianceCents)
	}

	if report.TotalDebit.Cents != 0 || report.TotalCredit.Cents != 0 {
		t.Fatalf("Expected 0 total debits and credits for empty range, got Dr: %v, Cr: %v", report.TotalDebit, report.TotalCredit)
	}
}

func TestBuildVendorSpendData_ThresholdsAndGrouping(t *testing.T) {
	now := time.Now()

	items := []VendorSpendRawItem{
		// Vendor 1: $599.99 (just under 1099-NEC threshold)
		{
			Vendor:       "Acme Contractor",
			Description:  "Dev services",
			Amount:       models.Money{Cents: 59999},
			Timestamp:    now,
			CategoryCode: "5040",
			CategoryName: "Contract Labor",
		},
		// Vendor 2: $600.00 (exactly at 1099-NEC threshold)
		{
			Vendor:       "Beta Freelance",
			Description:  "Graphic design",
			Amount:       models.Money{Cents: 60000},
			Timestamp:    now,
			CategoryCode: "5040",
			CategoryName: "Contract Labor",
		},
		// Vendor 3: Multiple entries with varying case and description fallback
		{
			Vendor:       "Gamma Consulting",
			Description:  "Advisory pass 1",
			Amount:       models.Money{Cents: 40000},
			Timestamp:    now.Add(-24 * time.Hour),
			CategoryCode: "5050",
			CategoryName: "Professional Fees",
		},
		{
			Vendor:       "gamma consulting ", // case insensitive + whitespace
			Description:  "Advisory pass 2",
			Amount:       models.Money{Cents: 30000},
			Timestamp:    now,
			CategoryCode: "5050",
			CategoryName: "Professional Fees",
		},
		// Vendor 4: Empty vendor, fallback to description
		{
			Vendor:       "",
			Description:  "AWS Cloud Hosting",
			Amount:       models.Money{Cents: 15000},
			Timestamp:    now,
			CategoryCode: "5010",
			CategoryName: "Software & SaaS",
		},
		// Vendor 5: Debit with negative amount (must use absolute value)
		{
			Vendor:       "Office Depot",
			Description:  "Supplies purchase",
			Amount:       models.Money{Cents: -12550}, // -$125.50
			Timestamp:    now,
			CategoryCode: "5020",
			CategoryName: "Office Supplies",
		},
	}

	report := BuildVendorSpendData(VendorSpendBuilderInput{
		StartDate: "2026-01-01",
		EndDate:   "2026-12-31",
		Items:     items,
	})

	// Total spend: 599.99 + 600.00 + 400.00 + 300.00 + 150.00 + 125.50 = 2175.49
	if report.TotalSpend.Cents != 217549 {
		t.Errorf("Expected TotalSpend 217549 cents, got %d", report.TotalSpend.Cents)
	}
	if report.TotalVendors != 5 {
		t.Errorf("Expected 5 total vendors, got %d", report.TotalVendors)
	}

	// Vendor spend ranking:
	// 1. Gamma Consulting: 400 + 300 = 700.00 (70000 cents) -> Requires1099 = true
	// 2. Beta Freelance: 600.00 (60000 cents) -> Requires1099 = true
	// 3. Acme Contractor: 599.99 (59999 cents) -> Requires1099 = false
	// 4. AWS Cloud Hosting: 150.00 (15000 cents) -> Requires1099 = false
	// 5. Office Depot: 125.50 (12550 cents) -> Requires1099 = false
	if len(report.Vendors) != 5 {
		t.Fatalf("Expected 5 vendors in list, got %d", len(report.Vendors))
	}

	if report.Vendors[0].VendorName != "Gamma Consulting" || report.Vendors[0].TotalSpend.Cents != 70000 || !report.Vendors[0].Requires1099 {
		t.Errorf("Vendor 0 mismatch: %+v", report.Vendors[0])
	}
	if report.Vendors[0].TransactionCount != 2 || report.Vendors[0].AverageSpend.Cents != 35000 {
		t.Errorf("Vendor 0 count/avg mismatch: count=%d avg=%d", report.Vendors[0].TransactionCount, report.Vendors[0].AverageSpend.Cents)
	}

	if report.Vendors[1].VendorName != "Beta Freelance" || report.Vendors[1].TotalSpend.Cents != 60000 || !report.Vendors[1].Requires1099 {
		t.Errorf("Vendor 1 mismatch: %+v", report.Vendors[1])
	}

	if report.Vendors[2].VendorName != "Acme Contractor" || report.Vendors[2].TotalSpend.Cents != 59999 || report.Vendors[2].Requires1099 {
		t.Errorf("Vendor 2 mismatch: %+v", report.Vendors[2])
	}

	if report.Vendors[3].VendorName != "AWS Cloud Hosting" || report.Vendors[3].TotalSpend.Cents != 15000 || report.Vendors[3].Requires1099 {
		t.Errorf("Vendor 3 mismatch: %+v", report.Vendors[3])
	}

	if report.Vendors[4].VendorName != "Office Depot" || report.Vendors[4].TotalSpend.Cents != 12550 || report.Vendors[4].Requires1099 {
		t.Errorf("Vendor 4 mismatch: %+v", report.Vendors[4])
	}

	// 1099 metrics:
	// Contractors >= 600: Gamma Consulting ($700) + Beta Freelance ($600) = 2
	if report.ContractorsOver600 != 2 {
		t.Errorf("Expected ContractorsOver600=2, got %d", report.ContractorsOver600)
	}
	// Total 1099 spend: 70000 + 60000 = 130000 cents ($1300.00)
	if report.Total1099Spend.Cents != 130000 {
		t.Errorf("Expected Total1099Spend=130000 cents, got %d", report.Total1099Spend.Cents)
	}

	// All 5 vendors constitute 100% of top 5 spend
	if report.Top5Percent != 100.0 {
		t.Errorf("Expected Top5Percent=100.0, got %f", report.Top5Percent)
	}
}

func TestBuildVendorSpendData_EmptyAndZero(t *testing.T) {
	report := BuildVendorSpendData(VendorSpendBuilderInput{
		StartDate: "2026-01-01",
		EndDate:   "2026-12-31",
		Items:     nil,
	})

	if report.TotalSpend.Cents != 0 {
		t.Errorf("Expected TotalSpend=0, got %d", report.TotalSpend.Cents)
	}
	if report.TotalVendors != 0 {
		t.Errorf("Expected TotalVendors=0, got %d", report.TotalVendors)
	}
	if report.Top5Percent != 0.0 {
		t.Errorf("Expected Top5Percent=0.0, got %f", report.Top5Percent)
	}
	if report.Vendors == nil {
		t.Errorf("Expected non-nil empty Vendors slice, got nil")
	}
	if len(report.Vendors) != 0 {
		t.Errorf("Expected empty Vendors list, got %d", len(report.Vendors))
	}
	if report.ContractorsOver600 != 0 {
		t.Errorf("Expected ContractorsOver600=0, got %d", report.ContractorsOver600)
	}
	if report.Total1099Spend.Cents != 0 {
		t.Errorf("Expected Total1099Spend=0, got %d", report.Total1099Spend.Cents)
	}
}

func TestBuildVendorSpendData_DeterministicTieBreakingAndZeroSkip(t *testing.T) {
	now := time.Now()

	items := []VendorSpendRawItem{
		// Vendor Z and Vendor A tied at $450.00 each -> must sort A before Z deterministically
		{
			Vendor:       "Zeta Supplies",
			Amount:       models.Money{Cents: 45000},
			Timestamp:    now,
			CategoryCode: "5050",
			CategoryName: "Office Supplies",
		},
		// Vendor A has 2 categories tied at 1 txn each ($300 in 5050 Office Supplies vs $150 in 5090 Meals)
		// -> must deterministically pick 5050 Office Supplies (higher spend)
		{
			Vendor:       "Alpha Services",
			Amount:       models.Money{Cents: 15000},
			Timestamp:    now,
			CategoryCode: "5090",
			CategoryName: "Meals & Entertainment",
		},
		{
			Vendor:       "Alpha Services",
			Amount:       models.Money{Cents: 30000},
			Timestamp:    now,
			CategoryCode: "5050",
			CategoryName: "Office Supplies",
		},
		// $0.00 memo must be ignored
		{
			Vendor:       "Alpha Services",
			Amount:       models.Money{Cents: 0},
			Timestamp:    now,
			CategoryCode: "5090",
			CategoryName: "Meals & Entertainment",
		},
	}

	for run := 0; run < 20; run++ {
		report := BuildVendorSpendData(VendorSpendBuilderInput{
			StartDate: "2026-01-01",
			EndDate:   "2026-12-31",
			Items:     items,
		})
		if len(report.Vendors) != 2 {
			t.Fatalf("expected 2 vendors, got %d", len(report.Vendors))
		}
		if report.Vendors[0].VendorName != "Alpha Services" || report.Vendors[1].VendorName != "Zeta Supplies" {
			t.Fatalf("expected deterministic alphabetical tie-break [Alpha Services, Zeta Supplies], got [%s, %s]",
				report.Vendors[0].VendorName, report.Vendors[1].VendorName)
		}
		if report.Vendors[0].TransactionCount != 2 {
			t.Fatalf("expected $0 item skipped (TransactionCount=2), got %d", report.Vendors[0].TransactionCount)
		}
		if report.Vendors[0].PrimaryCategoryCode != "5050" || report.Vendors[0].PrimaryCategoryName != "Office Supplies" {
			t.Fatalf("expected deterministic primary category 5050 Office Supplies on count tie, got %s %s",
				report.Vendors[0].PrimaryCategoryCode, report.Vendors[0].PrimaryCategoryName)
		}
	}
}

func TestScheduleCIncomeTreatmentRequiresExactLineNumber(t *testing.T) {
	tests := []struct {
		line string
		want string
	}{
		{line: "Line 1", want: "gross_receipts"},
		{line: "Line 2", want: "returns_and_allowances"},
		{line: "Line 4", want: "cost_of_goods_sold"},
		{line: "Line 6", want: "other_income"},
	}

	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			got, ok := scheduleCIncomeTreatmentForLine(tt.line)
			if !ok || got != tt.want {
				t.Fatalf("scheduleCIncomeTreatmentForLine(%q) = (%q, %t), want (%q, true)", tt.line, got, ok, tt.want)
			}
		})
	}
}

func TestScheduleCIncomeTreatmentDoesNotMatchLineNumberSubstrings(t *testing.T) {
	for _, line := range []string{"Line 21", "Line 26", "Line 27a"} {
		t.Run(line, func(t *testing.T) {
			if got, ok := scheduleCIncomeTreatmentForLine(line); ok {
				t.Fatalf("scheduleCIncomeTreatmentForLine(%q) = (%q, true), want unsupported line", line, got)
			}
		})
	}
}

func TestResolveScheduleCLineFallback(t *testing.T) {
	tests := []struct {
		name     string
		account  models.ChartAccount
		wantLine string
		wantPct  float64
	}{
		{
			name:     "Explicit Schedule C Line takes precedence",
			account:  models.ChartAccount{Name: "General Stuff", ScheduleCLine: "Line 18 - Office expense"},
			wantLine: "Line 18",
			wantPct:  100.0,
		},
		{
			name:     "Vehicle / mileage fallback to Line 9",
			account:  models.ChartAccount{Code: "5510", Name: "Business Auto Mileage & Gas", Type: "EXPENSE"},
			wantLine: "Line 9",
			wantPct:  100.0,
		},
		{
			name:     "Repairs fallback to Line 21",
			account:  models.ChartAccount{Code: "5040", Name: "Equipment Maintenance & Repair", Type: "EXPENSE"},
			wantLine: "Line 21",
			wantPct:  100.0,
		},
		{
			name:     "Supplies fallback to Line 22",
			account:  models.ChartAccount{Code: "5060", Name: "Packaging Supplies", Type: "EXPENSE"},
			wantLine: "Line 22",
			wantPct:  100.0,
		},
		{
			name:     "Contract labor fallback to Line 11",
			account:  models.ChartAccount{Code: "5120", Name: "Freelance Developers & Contractors", Type: "EXPENSE"},
			wantLine: "Line 11",
			wantPct:  100.0,
		},
		{
			name:     "Meals 50% limit",
			account:  models.ChartAccount{Code: "5090", Name: "Client Lunch Meals", Type: "EXPENSE"},
			wantLine: "Line 24b",
			wantPct:  50.0,
		},
		{
			name:     "Home office fallback to Line 30",
			account:  models.ChartAccount{Code: "5070", Name: "Home Office Workspace", Type: "EXPENSE"},
			wantLine: "Line 30",
			wantPct:  100.0,
		},
		{
			name:     "Revenue interest fallback to Line 6",
			account:  models.ChartAccount{Code: "4210", Name: "Interest Income", Type: "REVENUE"},
			wantLine: "Line 6",
			wantPct:  100.0,
		},
		{
			name:     "Revenue returns and allowances fallback to Line 2",
			account:  models.ChartAccount{Code: "4090", Name: "Customer Refunds & Returns", Type: "REVENUE"},
			wantLine: "Line 2",
			wantPct:  100.0,
		},
		{
			name:     "Cost of goods sold fallback to Line 4",
			account:  models.ChartAccount{Code: "5000", Name: "Direct Materials & COGS", Type: "EXPENSE"},
			wantLine: "Line 4",
			wantPct:  100.0,
		},
		{
			name:     "Equipment rental & lease fallback to Line 20a",
			account:  models.ChartAccount{Code: "5015", Name: "Machinery Rental", Type: "EXPENSE"},
			wantLine: "Line 20a",
			wantPct:  100.0,
		},
		{
			name:     "Employee benefits fallback to Line 14",
			account:  models.ChartAccount{Code: "5025", Name: "Staff Health Insurance & Benefits", Type: "EXPENSE"},
			wantLine: "Line 14",
			wantPct:  100.0,
		},
		{
			name:     "Taxes & licenses fallback to Line 23",
			account:  models.ChartAccount{Code: "5610", Name: "State Business Registration & Permits", Type: "EXPENSE"},
			wantLine: "Line 23",
			wantPct:  100.0,
		},
		{
			name:     "Interest expense fallback to Line 16b",
			account:  models.ChartAccount{Code: "5710", Name: "Credit Card & Loan Interest", Type: "EXPENSE"},
			wantLine: "Line 16b",
			wantPct:  100.0,
		},
		{
			name:     "Depreciation & section 179 fallback to Line 13",
			account:  models.ChartAccount{Code: "5720", Name: "Equipment Depreciation Writeoff", Type: "EXPENSE"},
			wantLine: "Line 13",
			wantPct:  100.0,
		},
		{
			name:     "Merchant and processing fees fallback to Line 10",
			account:  models.ChartAccount{Code: "5810", Name: "Credit Card Processing Fees", Type: "EXPENSE"},
			wantLine: "Line 10",
			wantPct:  100.0,
		},
		{
			name:     "Software & subscriptions fallback to Line 27a",
			account:  models.ChartAccount{Code: "5210", Name: "Cloud SaaS Subscriptions", Type: "EXPENSE"},
			wantLine: "Line 27a",
			wantPct:  100.0,
		},
		{
			name:     "Bank fees fallback to Line 27a",
			account:  models.ChartAccount{Code: "5910", Name: "Wire & Monthly Maintenance Fees", Type: "EXPENSE"},
			wantLine: "Line 27a",
			wantPct:  100.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotLine, _, gotPct := resolveScheduleCLine(tt.account)
			if gotLine != tt.wantLine || gotPct != tt.wantPct {
				t.Fatalf("resolveScheduleCLine(%+v) = (%q, %v), want (%q, %v)", tt.account, gotLine, gotPct, tt.wantLine, tt.wantPct)
			}
		})
	}
}

func strPtr(s string) *string {
	return &s
}

// TestBuildProfitLossData_Balanced verifies standard revenue and expense aggregation with net margin.
func TestBuildProfitLossData_Balanced(t *testing.T) {
	input := PLBuilderInput{
		StartDate: "2026-01-01",
		EndDate:   "2026-12-31",
		RevenueLines: []PLRawAccountLine{
			{AccountCode: "4000", AccountName: "Consulting Income", Total: models.NewMoney(8000.00)},
			{AccountCode: "4100", AccountName: "Product Sales", Total: models.NewMoney(2000.00)},
		},
		ReceiptExpenses: []PLRawAccountLine{
			{AccountCode: "5000", AccountName: "Advertising", Total: models.NewMoney(1500.00)},
			{AccountCode: "5100", AccountName: "Software", Total: models.NewMoney(1500.00)},
		},
		DebitExpenses: []PLRawAccountLine{
			{AccountCode: "5200", AccountName: "Rent", Total: models.NewMoney(3000.00)},
		},
	}

	report := BuildProfitLossData(input)

	if report.TotalRevenue.Cents != 1000000 { // $10,000.00
		t.Fatalf("expected TotalRevenue 1000000 cents, got %d", report.TotalRevenue.Cents)
	}
	if report.TotalExpenses.Cents != 600000 { // $6,000.00
		t.Fatalf("expected TotalExpenses 600000 cents, got %d", report.TotalExpenses.Cents)
	}
	if report.NetIncome.Cents != 400000 { // $4,000.00
		t.Fatalf("expected NetIncome 400000 cents, got %d", report.NetIncome.Cents)
	}
	if report.NetMarginPercent != 40.0 {
		t.Fatalf("expected NetMarginPercent 40.0, got %f", report.NetMarginPercent)
	}
	if len(report.Revenue) != 2 {
		t.Fatalf("expected 2 revenue lines, got %d", len(report.Revenue))
	}
	if len(report.Expenses) != 3 {
		t.Fatalf("expected 3 expense lines, got %d", len(report.Expenses))
	}
}

// TestBuildProfitLossData_NetLoss verifies expense excess and negative net margin.
func TestBuildProfitLossData_NetLoss(t *testing.T) {
	input := PLBuilderInput{
		StartDate: "2026-01-01",
		EndDate:   "2026-01-31",
		RevenueLines: []PLRawAccountLine{
			{AccountCode: "4000", AccountName: "Consulting", Total: models.NewMoney(2000.00)},
		},
		DebitExpenses: []PLRawAccountLine{
			{AccountCode: "5200", AccountName: "Rent", Total: models.NewMoney(3000.00)},
		},
	}

	report := BuildProfitLossData(input)

	if report.TotalRevenue.Cents != 200000 {
		t.Fatalf("expected TotalRevenue 200000 cents, got %d", report.TotalRevenue.Cents)
	}
	if report.TotalExpenses.Cents != 300000 {
		t.Fatalf("expected TotalExpenses 300000 cents, got %d", report.TotalExpenses.Cents)
	}
	if report.NetIncome.Cents != -100000 {
		t.Fatalf("expected NetIncome -100000 cents, got %d", report.NetIncome.Cents)
	}
	if report.NetMarginPercent != -50.0 {
		t.Fatalf("expected NetMarginPercent -50.0, got %f", report.NetMarginPercent)
	}
}

// TestBuildProfitLossData_ZeroRevenue verifies division-by-zero safety when revenue is zero.
func TestBuildProfitLossData_ZeroRevenue(t *testing.T) {
	input := PLBuilderInput{
		StartDate: "2026-01-01",
		EndDate:   "2026-01-31",
		DebitExpenses: []PLRawAccountLine{
			{AccountCode: "5100", AccountName: "Software", Total: models.NewMoney(500.00)},
		},
	}

	report := BuildProfitLossData(input)

	if report.TotalRevenue.Cents != 0 {
		t.Fatalf("expected TotalRevenue 0, got %d", report.TotalRevenue.Cents)
	}
	if report.TotalExpenses.Cents != 50000 {
		t.Fatalf("expected TotalExpenses 50000, got %d", report.TotalExpenses.Cents)
	}
	if report.NetIncome.Cents != -50000 {
		t.Fatalf("expected NetIncome -50000, got %d", report.NetIncome.Cents)
	}
	if report.NetMarginPercent != 0.0 {
		t.Fatalf("expected NetMarginPercent 0.0 on zero revenue, got %f", report.NetMarginPercent)
	}
}

// TestBuildProfitLossData_IntegerCentPrecision verifies that fractional/odd cents do not drift.
func TestBuildProfitLossData_IntegerCentPrecision(t *testing.T) {
	input := PLBuilderInput{
		RevenueLines: []PLRawAccountLine{
			{AccountCode: "4000", AccountName: "Line A", Total: models.Money{Cents: 10001}}, // $100.01
			{AccountCode: "4000", AccountName: "Line A", Total: models.Money{Cents: 20002}}, // $200.02
		},
		DebitExpenses: []PLRawAccountLine{
			{AccountCode: "5000", AccountName: "Expense A", Total: models.Money{Cents: 5001}}, // $50.01
		},
	}

	report := BuildProfitLossData(input)

	if report.TotalRevenue.Cents != 30003 { // $300.03 exactly
		t.Fatalf("expected TotalRevenue 30003, got %d", report.TotalRevenue.Cents)
	}
	if report.TotalExpenses.Cents != 5001 {
		t.Fatalf("expected TotalExpenses 5001, got %d", report.TotalExpenses.Cents)
	}
	if report.NetIncome.Cents != 25002 { // $250.02 exactly
		t.Fatalf("expected NetIncome 25002, got %d", report.NetIncome.Cents)
	}
}

// TestBuildProfitLossData_SuspenseRouting verifies that uncategorized items land in 9998/9999.
func TestBuildProfitLossData_SuspenseRouting(t *testing.T) {
	input := PLBuilderInput{
		UncategorizedDeposits: models.NewMoney(500.00),
		UncategorizedExpenses: models.NewMoney(120.00),
		UncategorizedDebits:   models.NewMoney(80.00),
		PartialDebitRemainders: []PLPartialDebitRemainder{
			{
				AccountCode: nil,
				AccountType: nil,
				Total:       models.NewMoney(50.00),
			},
			{
				AccountCode: strPtr("5410"),
				AccountName: strPtr("Travel"),
				AccountType: strPtr("EXPENSE"),
				Total:       models.NewMoney(75.00),
			},
		},
	}

	report := BuildProfitLossData(input)

	// Revenue: 9998 = $500
	if len(report.Revenue) != 1 || report.Revenue[0].AccountCode != "9998" {
		t.Fatalf("expected 9998 in revenue, got %+v", report.Revenue)
	}
	if report.Revenue[0].Total.Cents != 50000 {
		t.Fatalf("expected 9998 total 50000, got %d", report.Revenue[0].Total.Cents)
	}

	// Expenses: 5410 Travel = $75.00, 9999 Suspense = $120 + $80 + $50 = $250.00
	if len(report.Expenses) != 2 {
		t.Fatalf("expected 2 expense lines, got %d", len(report.Expenses))
	}

	var foundTravel, foundSuspense bool
	for _, exp := range report.Expenses {
		if exp.AccountCode == "5410" {
			foundTravel = true
			if exp.Total.Cents != 7500 {
				t.Fatalf("expected Travel total 7500, got %d", exp.Total.Cents)
			}
		}
		if exp.AccountCode == "9999" {
			foundSuspense = true
			if exp.Total.Cents != 25000 {
				t.Fatalf("expected Suspense total 25000, got %d", exp.Total.Cents)
			}
		}
	}
	if !foundTravel || !foundSuspense {
		t.Fatalf("expected Travel and Suspense in expenses, got %+v", report.Expenses)
	}
}

// TestBuildProfitLossData_OffsettingDebits verifies contra-expense handling (vendor rebates).
func TestBuildProfitLossData_OffsettingDebits(t *testing.T) {
	input := PLBuilderInput{
		ReceiptExpenses: []PLRawAccountLine{
			{AccountCode: "5100", AccountName: "Supplies", Total: models.NewMoney(300.00)},
		},
		DebitExpenses: []PLRawAccountLine{
			{AccountCode: "5100", AccountName: "Supplies", Total: models.NewMoney(-50.00)}, // $50 rebate
		},
	}

	report := BuildProfitLossData(input)

	if len(report.Expenses) != 1 {
		t.Fatalf("expected 1 netted expense line, got %d", len(report.Expenses))
	}
	if report.Expenses[0].Total.Cents != 25000 { // $250.00 netted
		t.Fatalf("expected netted total 25000, got %d", report.Expenses[0].Total.Cents)
	}
}

// TestBuildProfitLossData_EmptySlicesNonNil verifies that empty revenue/expenses slices are non-nil for JSON [] serialization.
func TestBuildProfitLossData_EmptySlicesNonNil(t *testing.T) {
	report := BuildProfitLossData(PLBuilderInput{
		StartDate: "2026-01-01",
		EndDate:   "2026-01-31",
	})
	if report.Revenue == nil {
		t.Fatal("expected non-nil Revenue slice when empty")
	}
	if report.Expenses == nil {
		t.Fatal("expected non-nil Expenses slice when empty")
	}
}

func setupReportRoutes(app *fiber.App) {
	api := app.Group("/api/reports")
	api.Get("/pl", GetProfitLoss)
	api.Get("/schedule-c", GetScheduleCReport)
	api.Get("/cash-flow", GetCashFlowSummary)
	api.Get("/vendor-spend", GetVendorSpendReport)
	api.Get("/ar-aging", GetARAgingReport)
	api.Get("/ap-aging", GetAPAgingReport)
	api.Get("/trial-balance", GetTrialBalance)
	api.Get("/general-ledger", GetGeneralLedgerReport)
}

func TestReportsNilDBGuards(t *testing.T) {
	origDB := db.DB
	db.DB = nil
	defer func() { db.DB = origDB }()

	app := fiber.New()
	setupReportRoutes(app)

	for _, path := range []string{
		"/api/reports/pl",
		"/api/reports/schedule-c",
		"/api/reports/cash-flow",
		"/api/reports/vendor-spend",
		"/api/reports/ar-aging",
		"/api/reports/trial-balance",
	} {
		code, _ := doJSONMap(t, app, "GET", path, nil)
		if code != http.StatusInternalServerError {
			t.Errorf("GET %s with nil DB: expected 500, got %d", path, code)
		}
	}

	if _, err := BuildScheduleCData("2025-01-01", "2025-12-31", 0); err == nil {
		t.Fatal("expected BuildScheduleCData to error when DB is nil")
	}
}

func TestResolveScheduleCLineComprehensive(t *testing.T) {
	cases := []struct {
		acc      models.ChartAccount
		wantLine string
		wantPct  float64
	}{
		// Revenue fallbacks
		{models.ChartAccount{Code: "4090", Name: "Customer Refunds", Type: "REVENUE"}, "Line 2", 100},
		{models.ChartAccount{Code: "4210", Name: "Bank Interest Earned", Type: "REVENUE"}, "Line 6", 100},
		{models.ChartAccount{Code: "4010", Name: "Advisory Fees", Type: "REVENUE"}, "Line 1", 100},
		// Explicit standard codes 5000-5910
		{models.ChartAccount{Code: "5000", Name: "COGS", Type: "EXPENSE"}, "Line 4", 100},
		{models.ChartAccount{Code: "5010", Name: "Office Rent", Type: "EXPENSE"}, "Line 20b", 100},
		{models.ChartAccount{Code: "5015", Name: "Equipment Lease", Type: "EXPENSE"}, "Line 20a", 100},
		{models.ChartAccount{Code: "5020", Name: "Payroll", Type: "EXPENSE"}, "Line 26", 100},
		{models.ChartAccount{Code: "5025", Name: "Benefits", Type: "EXPENSE"}, "Line 14", 100},
		{models.ChartAccount{Code: "5030", Name: "Utilities", Type: "EXPENSE"}, "Line 25", 100},
		{models.ChartAccount{Code: "5040", Name: "Repairs", Type: "EXPENSE"}, "Line 21", 100},
		{models.ChartAccount{Code: "5050", Name: "Office Exp", Type: "EXPENSE"}, "Line 18", 100},
		{models.ChartAccount{Code: "5060", Name: "Supplies", Type: "EXPENSE"}, "Line 22", 100},
		{models.ChartAccount{Code: "5070", Name: "Home Office", Type: "EXPENSE"}, "Line 30", 100},
		{models.ChartAccount{Code: "5080", Name: "Insurance", Type: "EXPENSE"}, "Line 15", 100},
		{models.ChartAccount{Code: "5090", Name: "Meals", Type: "EXPENSE"}, "Line 24b", 50},
		{models.ChartAccount{Code: "5110", Name: "Legal", Type: "EXPENSE"}, "Line 17", 100},
		{models.ChartAccount{Code: "5120", Name: "Contractors", Type: "EXPENSE"}, "Line 11", 100},
		{models.ChartAccount{Code: "5210", Name: "SaaS", Type: "EXPENSE"}, "Line 27a", 100},
		{models.ChartAccount{Code: "5310", Name: "Ads", Type: "EXPENSE"}, "Line 8", 100},
		{models.ChartAccount{Code: "5410", Name: "Travel", Type: "EXPENSE"}, "Line 24a", 100},
		{models.ChartAccount{Code: "5510", Name: "Vehicle", Type: "EXPENSE"}, "Line 9", 100},
		{models.ChartAccount{Code: "5610", Name: "Licenses", Type: "EXPENSE"}, "Line 23", 100},
		{models.ChartAccount{Code: "5710", Name: "Interest", Type: "EXPENSE"}, "Line 16b", 100},
		{models.ChartAccount{Code: "5720", Name: "Depreciation", Type: "EXPENSE"}, "Line 13", 100},
		{models.ChartAccount{Code: "5810", Name: "Commissions", Type: "EXPENSE"}, "Line 10", 100},
		{models.ChartAccount{Code: "5910", Name: "Bank Fees", Type: "EXPENSE"}, "Line 27a", 100},
		// Custom account keyword fallbacks
		{models.ChartAccount{Code: "5991", Name: "Equipment Rent", Type: "EXPENSE"}, "Line 20a", 100},
		{models.ChartAccount{Code: "5991", Name: "Warehouse Lease", Type: "EXPENSE"}, "Line 20b", 100},
		{models.ChartAccount{Code: "5991", Name: "Employee Pension Plan", Type: "EXPENSE"}, "Line 14", 100},
		{models.ChartAccount{Code: "5991", Name: "General Liability Insurance", Type: "EXPENSE"}, "Line 15", 100},
		{models.ChartAccount{Code: "5991", Name: "Direct COGS Materials", Type: "EXPENSE"}, "Line 4", 100},
		{models.ChartAccount{Code: "5991", Name: "Freelance Design", Type: "EXPENSE"}, "Line 11", 100},
		{models.ChartAccount{Code: "5991", Name: "Accounting CPA", Type: "EXPENSE"}, "Line 17", 100},
		{models.ChartAccount{Code: "5991", Name: "Section 179 Writeoff", Type: "EXPENSE"}, "Line 13", 100},
		{models.ChartAccount{Code: "5991", Name: "Loan Interest", Type: "EXPENSE"}, "Line 16b", 100},
		{models.ChartAccount{Code: "5991", Name: "Stripe Processing Fee", Type: "EXPENSE"}, "Line 10", 100},
		{models.ChartAccount{Code: "5991", Name: "Wire Fee", Type: "EXPENSE"}, "Line 27a", 100},
		{models.ChartAccount{Code: "5991", Name: "Cloud Infrastructure", Type: "EXPENSE"}, "Line 27a", 100},
		{models.ChartAccount{Code: "5991", Name: "Office Supplies", Type: "EXPENSE"}, "Line 18", 100},
		{models.ChartAccount{Code: "5991", Name: "Art Materials", Type: "EXPENSE"}, "Line 22", 100},
		{models.ChartAccount{Code: "5991", Name: "HVAC Maintenance", Type: "EXPENSE"}, "Line 21", 100},
		{models.ChartAccount{Code: "5991", Name: "Social Marketing", Type: "EXPENSE"}, "Line 8", 100},
		{models.ChartAccount{Code: "5991", Name: "Hotel Lodging", Type: "EXPENSE"}, "Line 24a", 100},
		{models.ChartAccount{Code: "5991", Name: "Parking & Tolls", Type: "EXPENSE"}, "Line 9", 100},
		{models.ChartAccount{Code: "5991", Name: "City Business Permit", Type: "EXPENSE"}, "Line 23", 100},
		{models.ChartAccount{Code: "5991", Name: "Fiber Internet", Type: "EXPENSE"}, "Line 25", 100},
		{models.ChartAccount{Code: "5991", Name: "Miscellaneous", Type: "EXPENSE"}, "Line 27a", 100},
		{models.ChartAccount{Code: "5992", Name: "Custom No Hyphen", Type: "EXPENSE", ScheduleCLine: "Line 24b"}, "Line 24b", 50},
	}

	for _, tc := range cases {
		gotLine, _, gotPct := resolveScheduleCLine(tc.acc)
		if gotLine != tc.wantLine || gotPct != tc.wantPct {
			t.Errorf("resolveScheduleCLine(%s %q) = (%q, %.0f), want (%q, %.0f)", tc.acc.Code, tc.acc.Name, gotLine, gotPct, tc.wantLine, tc.wantPct)
		}
	}
}

func TestReportsHTTPEndpointsFullIntegration(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := fiber.New()
	setupReportRoutes(app)

	checking := models.ChartAccount{Code: "1010", Name: "Operating Checking", Type: "ASSET", Active: true}
	cashAcc := models.ChartAccount{Code: "1030", Name: "Cash on Hand", Type: "ASSET", Active: true}
	cardAcc := models.ChartAccount{Code: "2010", Name: "Business Card", Type: "LIABILITY", Active: true}
	revSales := models.ChartAccount{Code: "4010", Name: "Consulting Revenue", Type: "REVENUE", Active: true}
	revRefund := models.ChartAccount{Code: "4090", Name: "Returns", Type: "REVENUE", Active: true}
	revInterest := models.ChartAccount{Code: "4210", Name: "Interest", Type: "REVENUE", Active: true}
	expCOGS := models.ChartAccount{Code: "5000", Name: "COGS", Type: "EXPENSE", Active: true}
	expMeals := models.ChartAccount{Code: "5090", Name: "Client Meals", Type: "EXPENSE", Active: true}
	expSoft := models.ChartAccount{Code: "5210", Name: "Cloud SaaS", Type: "EXPENSE", Active: true}
	expArchived := models.ChartAccount{Code: "5988", Name: "Legacy Archival", Type: "EXPENSE", Active: false}
	for _, a := range []*models.ChartAccount{&checking, &cashAcc, &cardAcc, &revSales, &revRefund, &revInterest, &expCOGS, &expMeals, &expSoft, &expArchived} {
		testDB.Create(a)
	}

	d1 := time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	d3 := time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC)

	// 1. Bank deposits (Revenue 4010, Returns 4090, Interest 4210, Uncategorized deposit, Card payment excluded from uncat revenue, Asset transfer excluded from cash flow)
	revTx := models.BankTransaction{Date: d1, Description: "CLIENT WIRE ACME", Amount: models.NewMoney(200000.00), FITID: "REP-1", ChartAccountID: &checking.ID, CategoryAccountID: &revSales.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	retTx := models.BankTransaction{Date: d1, Description: "CLIENT REFUND", Amount: models.NewMoney(-100.00), FITID: "REP-2", ChartAccountID: &checking.ID, CategoryAccountID: &revRefund.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	intTx := models.BankTransaction{Date: d2, Description: "SAVINGS INTEREST", Amount: models.NewMoney(50.00), FITID: "REP-3", ChartAccountID: &checking.ID, CategoryAccountID: &revInterest.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	uncatDep := models.BankTransaction{Date: d2, Description: "MYSTERY DEPOSIT", Amount: models.NewMoney(25.00), FITID: "REP-4", ChartAccountID: &checking.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	cardPay := models.BankTransaction{Date: d2, Description: "CC PAYMENT", Amount: models.NewMoney(300.00), FITID: "REP-5", ChartAccountID: &cardAcc.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	assetXfer := models.BankTransaction{Date: d2, Description: "INTERNAL XFER", Amount: models.NewMoney(-500.00), FITID: "REP-6", ChartAccountID: &checking.ID, CategoryAccountID: &cashAcc.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	ignoredTx := models.BankTransaction{Date: d2, Description: "PERSONAL COFFEE", Amount: models.NewMoney(-12.00), FITID: "REP-7", ChartAccountID: &checking.ID, ReviewStatus: "IGNORED"}

	// 2. Debits & expenses (confirmed linked expense + cash meals expense + archived unlinked debit + partial debit + uncat debit)
	linkedDebit := models.BankTransaction{Date: d1, Description: "AWS HOSTING", Amount: models.NewMoney(-1200.00), FITID: "REP-8", ChartAccountID: &checking.ID, CategoryAccountID: &expSoft.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	unlinkedCOGS := models.BankTransaction{Date: d2, Description: "HARDWARE PARTS", Amount: models.NewMoney(-300.00), FITID: "REP-9", ChartAccountID: &checking.ID, CategoryAccountID: &expCOGS.ID, AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED"}
	archivedDebit := models.BankTransaction{Date: d2, Description: "LEGACY FEE", Amount: models.NewMoney(-40.00), FITID: "REP-10", ChartAccountID: &checking.ID, CategoryAccountID: &expArchived.ID, AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED"}
	partialDebit := models.BankTransaction{Date: d3, Description: "PARTIAL ORDER", Amount: models.NewMoney(-100.00), FITID: "REP-11", ChartAccountID: &checking.ID, CategoryAccountID: &expSoft.ID, AllocationStatus: "PARTIALLY_ALLOCATED", ReviewStatus: "APPROVED"}
	uncatDebit := models.BankTransaction{Date: d3, Description: "UNKNOWN CHARGE", Amount: models.NewMoney(-35.00), FITID: "REP-12", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED"}

	for _, bt := range []*models.BankTransaction{&revTx, &retTx, &intTx, &uncatDep, &cardPay, &assetXfer, &ignoredTx, &linkedDebit, &unlinkedCOGS, &archivedDebit, &partialDebit, &uncatDebit} {
		testDB.Create(bt)
	}

	confirmedExp := models.Expense{Timestamp: d1, Vendor: "Amazon Web Services", Description: "AWS", Amount: models.NewMoney(1200.00), TaxAmount: models.NewMoney(96.00), Tender: "card", ChartAccountID: &expSoft.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	partialExp := models.Expense{Timestamp: d3, Vendor: "Vendor Part", Description: "Part 1", Amount: models.NewMoney(60.00), Tender: "card", ChartAccountID: &expSoft.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	cashMeal := models.Expense{Timestamp: d2, Vendor: "Bistro Dinner", Description: "Client meal", Amount: models.NewMoney(80.00), Tender: "cash", ChartAccountID: &expMeals.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	uncatCashExp := models.Expense{Timestamp: d3, Vendor: "NoCat", Description: "Misc cash", Amount: models.NewMoney(15.00), Tender: "cash", AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	ignoredExp := models.Expense{Timestamp: d3, Vendor: "IgnoredExp", Description: "Dup", Amount: models.NewMoney(20.00), Tender: "cash", ReviewStatus: "IGNORED"}
	for _, e := range []*models.Expense{&confirmedExp, &partialExp, &cashMeal, &uncatCashExp, &ignoredExp} {
		testDB.Create(e)
	}
	testDB.Create(&models.ExpenseBankTransaction{ExpenseID: confirmedExp.ID, BankTransactionID: linkedDebit.ID, Status: "confirmed"})
	testDB.Create(&models.ExpenseBankTransaction{ExpenseID: partialExp.ID, BankTransactionID: partialDebit.ID, Status: "confirmed"})

	// Open invoices for A/R aging
	invOpen := models.Invoice{
		InvoiceNumber: "INV-AR-1", ClientName: "Utica Bank", IssueDate: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		DueDate: time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC), TotalAmount: models.NewMoney(1500.00),
		BalanceDue: models.NewMoney(1500.00), Status: "OVERDUE",
	}
	testDB.Create(&invOpen)

	// 1. GetProfitLoss
	code, plResp := doJSONMap(t, app, "GET", "/api/reports/pl?startDate=2026-01-01&endDate=2026-12-31", nil)
	if code != 200 || plResp["excludedTxCount"].(float64) != 1 || plResp["excludedExpCount"].(float64) != 1 {
		t.Fatalf("unexpected GetProfitLoss response: code=%d resp=%v", code, plResp)
	}
	if plResp["totalTax"].(float64) != 96.0 {
		t.Fatalf("expected sales tax 96.0, got %v", plResp["totalTax"])
	}

	// 2. GetScheduleCReport (without explicit year param -> extracts year 2026 from startDate; net profit exceeds SS wage cap!)
	code, scResp := doJSONMap(t, app, "GET", "/api/reports/schedule-c?startDate=2026-01-01&endDate=2026-12-31", nil)
	if code != 200 {
		t.Fatalf("expected 200 GetScheduleCReport, got %d %v", code, scResp)
	}
	scReport := scResp["report"].(map[string]interface{})
	if int(scReport["year"].(float64)) != 2026 {
		t.Fatalf("expected year 2026 extracted from startDate, got %v", scReport["year"])
	}
	if scReport["returnsAndAllowances"].(float64) != 100.0 || scReport["netReceipts"].(float64) != 199900.0 {
		t.Fatalf("expected returnsAndAllowances=100.0 and netReceipts=199900.0 (200000 - 100), got returns=%v netReceipts=%v",
			scReport["returnsAndAllowances"], scReport["netReceipts"])
	}
	if scReport["nondeductibleMeals"].(float64) != 40.0 {
		t.Fatalf("expected 50%% nondeductible meals = 40.0, got %v", scReport["nondeductibleMeals"])
	}
	if scReport["selfEmploymentTax"].(float64) <= 0 || scReport["estimatedQuarterlyTax"].(float64) <= 0 {
		t.Fatalf("expected positive SE & quarterly tax for profitable business: %v", scReport)
	}
	// Unsupported revenue line error check in BuildScheduleCData
	badRev := models.ChartAccount{Code: "4888", Name: "BadSchedC", Type: "REVENUE", ScheduleCLine: "Line 99 - Invalid", Active: true}
	testDB.Create(&badRev)
	testDB.Create(&models.BankTransaction{Date: d1, Description: "BAD LINE", Amount: models.NewMoney(10.0), FITID: "BAD-1", ChartAccountID: &checking.ID, CategoryAccountID: &badRev.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"})
	if code, _ = doJSONMap(t, app, "GET", "/api/reports/schedule-c?year=2026", nil); code != 500 {
		t.Fatalf("expected 500 for unsupported Schedule C revenue line, got %d", code)
	}
	testDB.Unscoped().Where("fit_id = ?", "BAD-1").Delete(&models.BankTransaction{})

	// 3. GetCashFlowSummary
	code, cfResp := doJSONMap(t, app, "GET", "/api/reports/cash-flow?startDate=2026-01-01&endDate=2026-12-31", nil)
	if code != 200 {
		t.Fatalf("expected 200 GetCashFlowSummary, got %d", code)
	}
	cfReport := cfResp["report"].(map[string]interface{})
	// Card payment & internal asset transfer excluded; total inflows = 200000 + 50 + 25 = 200075
	if cfReport["totalCashIn"].(float64) != 200075.0 {
		t.Fatalf("expected cashIn=200075.0, got %v", cfReport["totalCashIn"])
	}
	// Bank outflows ($1,775.00) + standalone cash-tender expenses ($80.00 + $15.00 = $95.00) = $1,870.00
	if cfReport["totalCashOut"].(float64) != 1870.0 {
		t.Fatalf("expected cashOut=1870.0 (including $95.00 physical cash-tender outflows), got %v", cfReport["totalCashOut"])
	}

	// 4. GetVendorSpendReport
	code, vsResp := doJSONMap(t, app, "GET", "/api/reports/vendor-spend?startDate=2026-01-01&endDate=2026-12-31", nil)
	if code != 200 {
		t.Fatalf("expected 200 GetVendorSpendReport, got %d", code)
	}
	vsReport := vsResp["report"].(map[string]interface{})
	if int(vsReport["contractorsOver600"].(float64)) != 1 {
		t.Fatalf("expected 1 contractor >= $600 (AWS $1200), got %v", vsReport["contractorsOver600"])
	}
	// TotalSpend matches P&L operating expenses ($1200 AWS + $60 partialExp + $40 partialDebit remainder + $80 cashMeal + $15 uncatCashExp + $300 unlinkedCOGS + $40 archivedDebit + $35 uncatDebit = $1770.00)
	if vsReport["totalSpend"].(float64) != 1770.0 {
		t.Fatalf("expected totalSpend=1770.0 matching P&L expenses, got %v", vsReport["totalSpend"])
	}

	// 5. GetARAgingReport
	code, arResp := doJSONMap(t, app, "GET", "/api/reports/ar-aging?asOfDate=2026-04-15&salesDays=60", nil)
	if code != 200 {
		t.Fatalf("expected 200 GetARAgingReport, got %d", code)
	}
	arReport := arResp["report"].(map[string]interface{})
	if arReport["totalOverdue"].(float64) != 1500.0 || int(arReport["salesDays"].(float64)) != 60 {
		t.Fatalf("unexpected GetARAgingReport result: %v", arReport)
	}

	// 6. GetTrialBalance -> double-entry invariant check including archived account & cash expenses!
	code, tbResp := doJSONMap(t, app, "GET", "/api/reports/trial-balance?startDate=2026-01-01&endDate=2026-12-31", nil)
	if code != 200 {
		t.Fatalf("expected 200 GetTrialBalance, got %d", code)
	}
	tbReport := tbResp["report"].(map[string]interface{})
	if tbReport["isBalanced"] != true || int64(tbReport["varianceCents"].(float64)) != 0 {
		t.Fatalf("Trial Balance MUST balance across archived accounts & cash expenses! got balanced=%v variance=%v totalDebit=%v totalCredit=%v",
			tbReport["isBalanced"], tbReport["varianceCents"], tbReport["totalDebit"], tbReport["totalCredit"])
	}
	tbAccounts := tbReport["accounts"].([]interface{})
	var found9998 float64
	for _, raw := range tbAccounts {
		acc := raw.(map[string]interface{})
		if acc["accountCode"] == "9998" {
			found9998 = acc["netCredit"].(float64)
		}
	}
	if found9998 != 25.0 {
		t.Fatalf("expected Trial Balance 9998 Uncategorized Income = 25.0 (excluding $300 LIABILITY card payment), got %v", found9998)
	}
}

func TestReportsBasisFilteringAndSubledgerGuards(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := fiber.New()
	setupReportRoutes(app)

	checking := models.ChartAccount{Code: "1010", Name: "Operating Checking", Type: "ASSET", Active: true}
	ar := models.ChartAccount{Code: "1100", Name: "Accounts Receivable", Type: "ASSET", Active: true}
	rev := models.ChartAccount{Code: "4010", Name: "Consulting Revenue", Type: "REVENUE", Active: true}
	expCat := models.ChartAccount{Code: "5010", Name: "Office Supplies", Type: "EXPENSE", Active: true}
	testDB.Create(&checking)
	testDB.Create(&ar)
	testDB.Create(&rev)
	testDB.Create(&expCat)

	// Seed a vendor for AP aging vendorId check
	vendor := models.Vendor{Name: "Prior Vendor LLC", Active: true}
	testDB.Create(&vendor)

	// 1. Journal entries for GL basis filtering (BOTH vs ACCRUAL_ONLY vs VOIDED)
	dIn := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	jeBoth := models.JournalEntry{
		EntryNumber: "JE-GL-BOTH",
		EntryDate:   dIn,
		SourceType:  "MANUAL",
		Status:      "POSTED",
		BasisScope:  "BOTH",
		Memo:        "Cash Retainer",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: checking.ID, Debit: models.NewMoney(500), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: rev.ID, Debit: models.NewMoney(0), Credit: models.NewMoney(500)},
		},
	}
	jeAccrualOnly := models.JournalEntry{
		EntryNumber: "JE-GL-ACCRUAL",
		EntryDate:   dIn,
		SourceType:  "INVOICE",
		Status:      "POSTED",
		BasisScope:  "ACCRUAL_ONLY",
		Memo:        "Open Unpaid Invoice",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: ar.ID, Debit: models.NewMoney(1200), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: rev.ID, Debit: models.NewMoney(0), Credit: models.NewMoney(1200)},
		},
	}
	jeVoided := models.JournalEntry{
		EntryNumber: "JE-GL-VOIDED",
		EntryDate:   dIn,
		SourceType:  "MANUAL",
		Status:      "VOIDED",
		BasisScope:  "BOTH",
		Memo:        "Voided Entry",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: checking.ID, Debit: models.NewMoney(999), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: rev.ID, Debit: models.NewMoney(0), Credit: models.NewMoney(999)},
		},
	}
	testDB.Create(&jeBoth)
	testDB.Create(&jeAccrualOnly)
	testDB.Create(&jeVoided)

	code, glCash := doJSONMap(t, app, "GET", "/api/reports/general-ledger?startDate=2026-06-01&endDate=2026-06-30&basis=CASH", nil)
	if code != 200 || glCash["basis"] != "CASH" {
		t.Fatalf("expected 200 CASH general ledger, got code=%d body=%v", code, glCash)
	}
	cashEntries := glCash["entries"].([]interface{})
	if len(cashEntries) != 1 || cashEntries[0].(map[string]interface{})["entryNumber"] != "JE-GL-BOTH" {
		t.Fatalf("CASH GL should only include BOTH entries (not ACCRUAL_ONLY or VOIDED), got %v", cashEntries)
	}

	code, glAccrual := doJSONMap(t, app, "GET", "/api/reports/general-ledger?startDate=2026-06-01&endDate=2026-06-30&basis=ACCRUAL", nil)
	if code != 200 || glAccrual["basis"] != "ACCRUAL" {
		t.Fatalf("expected 200 ACCRUAL general ledger, got code=%d body=%v", code, glAccrual)
	}
	if len(glAccrual["entries"].([]interface{})) != 2 {
		t.Fatalf("ACCRUAL GL should include BOTH + ACCRUAL_ONLY (2 entries), got %v", glAccrual["entries"])
	}

	// 2. AP Aging asOfDate cutoff, vendorId, and basis
	testDB.Create(&models.Expense{
		Timestamp:      time.Date(2026, 6, 5, 12, 0, 0, 0, time.UTC),
		Vendor:         "Prior Vendor LLC",
		VendorID:       &vendor.ID,
		Description:    "Before cutoff unpaid bill",
		Amount:         models.NewMoney(350),
		BalanceDue:     models.NewMoney(350),
		PaymentStatus:  "UNPAID",
		ChartAccountID: &expCat.ID,
		ReviewStatus:   "APPROVED",
	})
	testDB.Create(&models.Expense{
		Timestamp:      time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC),
		Vendor:         "Future Vendor LLC",
		Description:    "After cutoff unpaid bill",
		Amount:         models.NewMoney(900),
		BalanceDue:     models.NewMoney(900),
		PaymentStatus:  "UNPAID",
		ChartAccountID: &expCat.ID,
		ReviewStatus:   "APPROVED",
	})
	code, apResp := doJSONMap(t, app, "GET", "/api/reports/ap-aging?asOfDate=2026-06-15&basis=CASH", nil)
	if code != 200 {
		t.Fatalf("expected 200 ap-aging, got %d", code)
	}
	apRep := apResp["report"].(map[string]interface{})
	if apRep["basis"] != "CASH" || apRep["totalPayables"] != 350.0 {
		t.Fatalf("expected ap-aging basis=CASH and totalPayables=350 (excluding post-cutoff bill), got %v", apRep)
	}
	foundVendorID := false
	for _, b := range apRep["buckets"].([]interface{}) {
		for _, item := range b.(map[string]interface{})["expenses"].([]interface{}) {
			if item.(map[string]interface{})["vendorId"] != nil {
				foundVendorID = true
			}
		}
	}
	if !foundVendorID {
		t.Fatalf("expected ap-aging bill item to include vendorId")
	}

	// 3. AR Aging excludes PENDING, IGNORED, and DELETED invoices
	testDB.Create(&models.Invoice{InvoiceNumber: "INV-ACTIVE", ClientName: "Good Client", IssueDate: dIn, DueDate: dIn.AddDate(0, 0, 10), TotalAmount: models.NewMoney(200), BalanceDue: models.NewMoney(200), Status: "SENT"})
	testDB.Create(&models.Invoice{InvoiceNumber: "INV-PEND", ClientName: "Pending Client", IssueDate: dIn, DueDate: dIn.AddDate(0, 0, 10), TotalAmount: models.NewMoney(111), BalanceDue: models.NewMoney(111), Status: "PENDING"})
	testDB.Create(&models.Invoice{InvoiceNumber: "INV-IGN", ClientName: "Ignored Client", IssueDate: dIn, DueDate: dIn.AddDate(0, 0, 10), TotalAmount: models.NewMoney(222), BalanceDue: models.NewMoney(222), Status: "IGNORED"})
	testDB.Create(&models.Invoice{InvoiceNumber: "INV-DEL", ClientName: "Deleted Client", IssueDate: dIn, DueDate: dIn.AddDate(0, 0, 10), TotalAmount: models.NewMoney(333), BalanceDue: models.NewMoney(333), Status: "DELETED"})
	code, arResp := doJSONMap(t, app, "GET", "/api/reports/ar-aging?asOfDate=2026-06-30", nil)
	if code != 200 {
		t.Fatalf("expected 200 ar-aging, got %d", code)
	}
	arRep := arResp["report"].(map[string]interface{})
	if arRep["totalReceivables"] != 200.0 {
		t.Fatalf("expected ar-aging totalReceivables=200 (excluding PENDING/IGNORED/DELETED), got %v", arRep["totalReceivables"])
	}

	// 4. Cash Flow subtracts prior unlinked physical cash-tender expense from beginningCash and returns basis
	testDB.Create(&models.BankTransaction{
		Date:              time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC),
		Description:       "OPENING DEPOSIT",
		Amount:            models.NewMoney(1000),
		FITID:             "CF-BEG-1",
		ChartAccountID:    &checking.ID,
		CategoryAccountID: &rev.ID,
		ReviewStatus:      "APPROVED",
	})
	testDB.Create(&models.Expense{
		Timestamp:      time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC),
		Vendor:         "Cash Hardware",
		Description:    "Prior physical cash spend",
		Amount:         models.NewMoney(125),
		Tender:         "cash",
		PaymentStatus:  "PAID",
		ChartAccountID: &expCat.ID,
		ReviewStatus:   "APPROVED",
	})
	code, cfResp := doJSONMap(t, app, "GET", "/api/reports/cash-flow?startDate=2026-06-01&endDate=2026-06-30&basis=CASH", nil)
	if code != 200 {
		t.Fatalf("expected 200 cash-flow, got %d", code)
	}
	cfRep := cfResp["report"].(map[string]interface{})
	if cfRep["basis"] != "CASH" || cfRep["beginningCash"] != 875.0 {
		t.Fatalf("expected cash-flow basis=CASH and beginningCash=875 (1000 bank - 125 prior cash expense), got %v", cfRep)
	}
}

func TestMultiEntityTaxSummaryM1ScheduleLAnd1099KFilter(t *testing.T) {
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
	status, _ := doSubledgerJSONReq(t, app, http.MethodPost, "/api/settings", map[string]interface{}{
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
	status, _ = doSubledgerJSONReq(t, app, http.MethodPost, "/api/settings", map[string]interface{}{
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
	status, taxResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/tax-summary?year=2026&entityType=S_CORP&taxMethod=CASH", nil)
	require.Equal(t, http.StatusOK, status)
	rep := taxResp["report"].(map[string]interface{})
	require.Equal(t, "Form 1120-S", rep["formCode"])
	m1 := rep["scheduleM1"].(map[string]interface{})
	require.Equal(t, float64(4300), m1["bookNetIncomeGaap"])       // 5000 - 400 - 300
	require.Equal(t, float64(200), m1["nondeductibleMeals"])       // 50% of 400
	require.Equal(t, float64(-5700), m1["depreciationTiming"])     // 300 book - 6000 §179
	require.Equal(t, float64(-5000), m1["cashVsAccrualDelta"])     // -$5,000 unpaid A/R invoice
	require.Equal(t, float64(-6200), m1["estimatedTaxableIncome"]) // 4300 + 200 - 5700 - 5000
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

	status, vsResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/vendor-spend?startDate=2026-01-01&endDate=2026-12-31", nil)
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

func TestTaxSummaryVoidExclusionAndScheduleLContraSigns(t *testing.T) {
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

	status, taxResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/tax-summary?year=2026&entityType=SOLE_PROP&taxMethod=CASH", nil)
	require.Equal(t, http.StatusOK, status)
	taxRep := taxResp["report"].(map[string]interface{})
	require.Equal(t, float64(10000), taxRep["grossReceipts"])
	schedL := taxRep["scheduleL"].(map[string]interface{})

	status, bsResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/balance-sheet?asOfDate=2026-12-31&basis=CASH", nil)
	require.Equal(t, http.StatusOK, status)
	bsRep := bsResp["report"].(map[string]interface{})

	require.Equal(t, bsRep["totalAssets"], schedL["totalAssets"])
	require.Equal(t, bsRep["totalLiabilities"], schedL["totalLiabilities"])
	require.Equal(t, bsRep["totalEquity"], schedL["totalEquity"])
	require.Equal(t, true, schedL["isBalanced"])
}

func TestCustomerIncomeReport_CashVsAccrual(t *testing.T) {
	database := setupTestDB(t)
	t.Cleanup(teardownTestDB)
	db.InitSchemaAndSeed(database)

	var revAcc models.ChartAccount
	require.NoError(t, database.Where("code = ?", "4010").First(&revAcc).Error)
	var chkAcc models.ChartAccount
	require.NoError(t, database.Where("code = ?", "1010").First(&chkAcc).Error)

	cust := models.Customer{Name: "Acme Holdings LLC", Active: true}
	require.NoError(t, database.Create(&cust).Error)

	invDate := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	dueDate := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	payDate := time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC)

	// Invoice: $1,000 subtotal + $80 tax = $1,080 total, $100 credit memo, $540 partial cash payment in July
	inv := models.Invoice{
		InvoiceNumber:    "INV-CI-1",
		CustomerID:       &cust.ID,
		ClientName:       cust.Name,
		IssueDate:        invDate,
		DueDate:          dueDate,
		Subtotal:         models.NewMoney(1000.00),
		TaxAmount:        models.NewMoney(80.00),
		CreditMemoAmount: models.NewMoney(100.00),
		TotalAmount:      models.NewMoney(1080.00),
		AmountPaid:       models.NewMoney(540.00),
		BalanceDue:       models.NewMoney(440.00),
		Status:           "PARTIALLY_PAID",
		CategoryAccountID: &revAcc.ID,
	}
	require.NoError(t, database.Create(&inv).Error)
	require.NoError(t, database.Create(&models.InvoicePayment{
		InvoiceID:        inv.ID,
		GrossAmount:      models.NewMoney(540.00),
		NetDepositAmount: models.NewMoney(540.00),
		PaidDate:         payDate,
	}).Error)

	// Direct unlinked revenue deposit in May ($250)
	require.NoError(t, database.Create(&models.BankTransaction{
		Date:              invDate,
		Description:       "Direct Royalty Deposit",
		RawDescription:    "Direct Royalty Deposit",
		Amount:            models.NewMoney(250.00),
		TransactionType:   "DEP",
		FITID:             "FIT-CI-DIRECT-1",
		ChartAccountID:    &chkAcc.ID,
		CategoryAccountID: &revAcc.ID,
		AllocationStatus:  "BALANCED",
		ReviewStatus:      "APPROVED",
	}).Error)

	app := fiber.New()
	app.Get("/api/reports/customer-income", GetCustomerIncomeReport)

	// Accrual basis in May: Acme = $1,000 gross - $100 CM = $900; Direct Deposit = $250; Total = $1,150
	status, accResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/customer-income?startDate=2026-05-01&endDate=2026-05-31&basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, status)
	accRep := accResp["report"].(map[string]interface{})
	require.Equal(t, "ACCRUAL", accRep["basis"])
	require.InDelta(t, 1150.0, accRep["totalRevenue"], 0.01)
	custs := accRep["customers"].([]interface{})
	require.Len(t, custs, 2)
	top := custs[0].(map[string]interface{})
	require.Equal(t, "Acme Holdings LLC", top["customerName"])
	require.InDelta(t, 900.0, top["netIncome"], 0.01)
	require.InDelta(t, 440.0, top["openBalance"], 0.01)

	// Cash basis in July: half of invoice collected ($540 gross * (1000/1080) = $500 revenue excl tax)
	status, cashResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/customer-income?startDate=2026-07-01&endDate=2026-07-31&basis=CASH", nil)
	require.Equal(t, http.StatusOK, status)
	cashRep := cashResp["report"].(map[string]interface{})
	require.Equal(t, "CASH", cashRep["basis"])
	require.InDelta(t, 500.0, cashRep["totalRevenue"], 0.01)
}

func TestBalanceSheetAndCashFlow_ComparisonPeriod(t *testing.T) {
	database := setupTestDB(t)
	t.Cleanup(teardownTestDB)
	db.InitSchemaAndSeed(database)

	var chkAcc, eqAcc, revAcc models.ChartAccount
	require.NoError(t, database.Where("code = ?", "1010").First(&chkAcc).Error)
	require.NoError(t, database.Where("code = ?", "3010").First(&eqAcc).Error)
	require.NoError(t, database.Where("code = ?", "4010").First(&revAcc).Error)

	priorDate := time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC)
	currDate := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	_ = eqAcc

	require.NoError(t, database.Create(&models.BankTransaction{
		Date:              priorDate,
		Description:       "Prior Deposit",
		RawDescription:    "Prior Deposit",
		Amount:            models.NewMoney(1000),
		TransactionType:   "DEP",
		FITID:             "FIT-COMP-2025",
		ChartAccountID:    &chkAcc.ID,
		CategoryAccountID: &revAcc.ID,
		AllocationStatus:  "BALANCED",
		ReviewStatus:      "APPROVED",
	}).Error)
	require.NoError(t, database.Create(&models.BankTransaction{
		Date:              currDate,
		Description:       "Current Deposit",
		RawDescription:    "Current Deposit",
		Amount:            models.NewMoney(1500),
		TransactionType:   "DEP",
		FITID:             "FIT-COMP-2026",
		ChartAccountID:    &chkAcc.ID,
		CategoryAccountID: &revAcc.ID,
		AllocationStatus:  "BALANCED",
		ReviewStatus:      "APPROVED",
	}).Error)

	app := fiber.New()
	app.Get("/api/reports/balance-sheet", GetBalanceSheet)
	app.Get("/api/reports/cash-flow", GetCashFlowSummary)

	// Without compareAsOf: comparison key is omitted
	status, bsNoComp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/balance-sheet?asOfDate=2026-12-31&basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, status)
	bsNoCompRep := bsNoComp["report"].(map[string]interface{})
	_, hasComp := bsNoCompRep["comparison"]
	require.False(t, hasComp)

	// With compareAsOf=2025-12-31
	status, bsCompResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/balance-sheet?asOfDate=2026-12-31&compareAsOf=2025-12-31&basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, status)
	bsCompRep := bsCompResp["report"].(map[string]interface{})
	require.InDelta(t, 2500.0, bsCompRep["totalAssets"], 0.01)
	compObj := bsCompRep["comparison"].(map[string]interface{})
	require.Equal(t, "2025-12-31", compObj["asOfDate"])
	require.InDelta(t, 1000.0, compObj["totalAssets"], 0.01)
	byCode := compObj["accountsByCode"].(map[string]interface{})
	require.InDelta(t, 1000.0, byCode["1010"], 0.01)

	// Cash Flow comparison
	status, cfResp := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/cash-flow?startDate=2026-01-01&endDate=2026-12-31&compareStartDate=2025-01-01&compareEndDate=2025-12-31&basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, status)
	cfRep := cfResp["report"].(map[string]interface{})
	cfComp := cfRep["comparison"].(map[string]interface{})
	require.Equal(t, "2025-01-01", cfComp["startDate"])
	require.Equal(t, "2025-12-31", cfComp["endDate"])
	require.InDelta(t, 1000.0, cfComp["endingCash"], 0.01)
}
