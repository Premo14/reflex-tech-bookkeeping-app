import { StrictMode } from "react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import ReportsModal from "@/components/ReportsModal";
import {
  exportAPAgingCSV,
  exportARAgingCSV,
  exportBalanceSheetCSV,
  exportCashFlowCSV,
  exportEntityTaxCSV,
  exportGeneralLedgerCSV,
  exportProfitLossCSV,
  exportScheduleCCSV,
  exportVendorSpendCSV,
  formatMonthLabel,
  getReportBasisMeta,
  sanitizeCSV,
} from "@/components/reports/reportHelpers";
import type {
  APAgingReport,
  ARAgingReport,
  BalanceSheetReport,
  CashFlowReport,
  EntityTaxSummaryReport,
  JournalEntry,
  ProfitLossReport,
  ScheduleCReport,
  VendorSpendReport,
} from "@/types/models";
import * as api from "@/services/api";

vi.mock("@/services/api", () => ({
  getProfitLoss: vi.fn(),
  getBalanceSheet: vi.fn(),
  getAPAgingReport: vi.fn(),
  getGeneralLedgerReport: vi.fn(),
  getScheduleCReport: vi.fn(),
  getEntityTaxSummary: vi.fn(),
  getTaxPackDownloadUrl: vi.fn(() => "/api/reports/tax-pack?year=2025"),
  getCashFlowReport: vi.fn(),
  getVendorSpendReport: vi.fn(),
  getARAgingReport: vi.fn(),
  getTrialBalance: vi.fn(),
  getTrialBalanceExportUrl: vi.fn(() => "/api/reports/trial-balance/export"),
  getTieOutDiagnostics: vi.fn().mockResolvedValue({
    asOfDate: "2025-12-31",
    basis: "ACCRUAL",
    allHealthy: true,
    errorCount: 0,
    warningCount: 0,
    checks: [],
  }),
  getReportDrilldown: vi.fn(),
  getSettings: vi.fn().mockResolvedValue({}),
  updateSettings: vi.fn().mockResolvedValue({}),
  updateVendor: vi.fn().mockResolvedValue({ id: 9, name: "Acme Contractor" }),
  createVendor: vi.fn().mockResolvedValue({ id: 10, name: "Uncat Supply" }),
}));

const mockedApi = vi.mocked(api);

const SAMPLE_PL: ProfitLossReport = {
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  basis: "ACCRUAL",
  revenue: [{ accountId: 1, accountCode: "4010", accountName: "Consulting Revenue", total: 12500.5 }],
  totalRevenue: 12500.5,
  expenses: [{ accountId: 2, accountCode: "5010", accountName: "Cloud Hosting", total: 2400.25 }],
  totalExpenses: 2400.25,
  netIncome: 10100.25,
  netMarginPercent: 80.8,
  totalTax: 185.5,
  uncategorizedTxCount: 2,
  uncategorizedExpCount: 1,
  excludedTxCount: 1,
  excludedTxTotal: 50,
  excludedExpCount: 1,
  excludedExpTotal: 25,
};

const SAMPLE_BALANCE_SHEET: BalanceSheetReport = {
  asOfDate: "2025-12-31",
  basis: "ACCRUAL",
  assets: [{ accountId: 1, accountCode: "1010", accountName: "Operating Checking", subType: "BANK", isContra: false, balance: 25000 }],
  totalAssets: 25000,
  liabilities: [{ accountId: 2, accountCode: "2000", accountName: "Accounts Payable", subType: "AP", isContra: false, balance: 2500 }],
  totalLiabilities: 2500,
  equity: [{ accountId: 3, accountCode: "3000", accountName: "Owner Capital", subType: "EQUITY", isContra: false, balance: 12500 }],
  netIncome: 10000,
  totalEquity: 22500,
  liabilitiesPlusEquity: 25000,
  isBalanced: true,
  varianceCents: 0,
};

const SAMPLE_CASH_FLOW: CashFlowReport = {
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  basis: "ACCRUAL",
  totalCashIn: 15000,
  totalCashOut: 6000,
  netCashFlow: 9000,
  avgMonthlyInflow: 7500,
  avgMonthlyOutflow: 3000,
  savingsRatePercent: 60,
  periods: [
    { period: "2025-01", periodLabel: "Jan 2025", cashIn: 10000, cashOut: 2000, netCashFlow: 8000, runningCashTotal: 8000, inflowCount: 1, outflowCount: 1 },
    { period: "2025-02", periodLabel: "Feb 2025", cashIn: 5000, cashOut: 4000, netCashFlow: 1000, runningCashTotal: 9000, inflowCount: 1, outflowCount: 1 },
    { period: "2025-03", periodLabel: "Mar 2025", cashIn: 0, cashOut: 500, netCashFlow: -500, runningCashTotal: 8500, inflowCount: 0, outflowCount: 1 },
  ],
};

const SAMPLE_VENDOR_SPEND: VendorSpendReport = {
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  basis: "CASH",
  totalSpend: 3000,
  totalVendors: 4,
  top5Percent: 88.5,
  contractorsOver600: 1,
  contractorsOver600Nec: 1,
  total1099Spend: 1800,
  total1099NecSpend: 1800,
  total1099KSpend: 0,
  vendors: [
    {
      vendorId: 9,
      vendorName: "Acme Contractor",
      totalSpend: 1800,
      nonCardSpend: 1800,
      cardSpend: 0,
      transactionCount: 3,
      averageSpend: 600,
      percentOfTotal: 60,
      primaryCategoryCode: "5100",
      primaryCategoryName: "Contract Labor",
      lastDate: "2025-03-01",
      requires1099: true,
      requires1099Nec: true,
      reportable1099Nec: true,
      w9Status: "MISSING",
      isCorpExempt: false,
    },
    {
      vendorName: "=EVIL(\"Formula\")",
      totalSpend: 500,
      nonCardSpend: 500,
      cardSpend: 0,
      transactionCount: 1,
      averageSpend: 500,
      percentOfTotal: 16.7,
      primaryCategoryCode: "5200",
      primaryCategoryName: "Software",
      lastDate: "2025-03-02",
    },
    {
      vendorName: "Office Depot",
      totalSpend: 400,
      nonCardSpend: 0,
      cardSpend: 400,
      transactionCount: 2,
      averageSpend: 200,
      percentOfTotal: 13.3,
      primaryCategoryCode: "5300",
      primaryCategoryName: "Supplies",
      lastDate: "2025-03-03",
    },
    {
      vendorName: "Uncat Supply",
      totalSpend: 300,
      nonCardSpend: 300,
      cardSpend: 0,
      transactionCount: 1,
      averageSpend: 300,
      percentOfTotal: 10,
      primaryCategoryCode: "9999",
      primaryCategoryName: "",
      lastDate: "2025-03-04",
      w9Status: "ON_FILE",
    },
  ],
};

const SAMPLE_AR_AGING: ARAgingReport = {
  asOfDate: "2025-03-15",
  basis: "ACCRUAL",
  totalReceivables: 2500,
  totalCurrent: 1500,
  totalOverdue: 1000,
  invoiceCount: 2,
  dsoDays: 32.5,
  delinquencyRate: 40,
  creditSales: 10000,
  salesDays: 90,
  clients: [
    {
      clientName: "Wayne Enterprises",
      totalOutstanding: 2500,
      currentAmount: 1500,
      overdueAmount: 1000,
      invoiceCount: 2,
      oldestDueDate: "2025-02-14",
    },
  ],
  buckets: [
    {
      bucketName: "Current",
      totalAmount: 1500,
      count: 1,
      invoices: [
        {
          id: 1,
          invoiceNumber: "INV-1001",
          clientName: "Wayne Enterprises",
          clientEmail: "ap@wayne.test",
          issueDate: "2025-03-01",
          dueDate: "2025-03-31",
          totalAmount: 1500,
          amountPaid: 0,
          balanceDue: 1500,
          daysOverdue: 0,
          status: "SENT",
        },
      ],
    },
  ],
};

const SAMPLE_AP_AGING: APAgingReport = {
  asOfDate: "2025-03-15",
  basis: "ACCRUAL",
  totalPayables: 600,
  totalCurrent: 600,
  totalOverdue: 0,
  billCount: 1,
  buckets: [
    {
      bucketName: "Current (Not Due)",
      totalAmount: 600,
      count: 1,
      expenses: [
        {
          id: 77,
          vendor: "Cloud Fiber Co",
          vendorId: 5,
          description: "March internet bill",
          billDate: "2025-03-01",
          dueDate: "2025-03-31",
          totalAmount: 600,
          amountPaid: 0,
          balanceDue: 600,
          daysOverdue: 0,
          paymentStatus: "UNPAID",
        },
      ],
    },
  ],
};

const SAMPLE_SCHEDULE_C: ScheduleCReport = {
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  year: 2025,
  basis: "CASH",
  grossReceipts: 50000,
  returnsAndAllowances: 500,
  netReceipts: 49500,
  costOfGoodsSold: 2000,
  grossProfit: 47500,
  otherIncome: 0,
  grossIncome: 47500,
  incomeLines: [],
  expenseLines: [
    {
      lineNumber: "Line 18",
      lineName: "Office expense",
      grossAmount: 1200,
      deductibleAmount: 1200,
      deductiblePercent: 100,
      accounts: [{ accountId: 52, accountCode: "5200", accountName: "Office Supplies", total: 1200 }],
    },
  ],
  totalExpensesGross: 1200,
  totalExpensesDeductible: 1200,
  nondeductibleMeals: 300,
  netProfitOrLoss: 46300,
  uncategorizedExpenseAmount: 0,
  uncategorizedIncomeAmount: 0,
  uncategorizedTxCount: 0,
  uncategorizedExpCount: 0,
};

const SAMPLE_ENTITY_TAX: EntityTaxSummaryReport = {
  year: 2025,
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  companyName: "Reflex Tech LLC",
  entityType: "S_CORP",
  taxAccountingMethod: "CASH",
  formCode: "Form 1120-S",
  formTitle: "IRS Form 1120-S",
  grossReceipts: 50000,
  returnsAndAllowances: 0,
  netReceipts: 50000,
  costOfGoodsSold: 0,
  grossProfit: 50000,
  otherIncome: 0,
  totalIncome: 50000,
  totalDeductionsGross: 1200,
  totalDeductionsTax: 1200,
  taxBasisOrdinaryNet: 48800,
  estimatedQbiDeduction: 9760,
  estimatedTaxLiability: 0,
  incomeLines: [],
  deductionLines: [],
  scheduleM1: {
    bookNetIncomeGaap: 48800,
    taxBasisGlNetIncome: 48800,
    bookDepreciation: 0,
    taxDepreciation: 0,
    nondeductibleMeals: 0,
    depreciationTiming: 0,
    cashVsAccrualDelta: 0,
    totalM1Adjustments: 0,
    estimatedTaxableIncome: 48800,
    reconciliationVariance: 0,
    adjustments: [],
  },
  scheduleL: {
    basis: "CASH",
    asOfDate: "2025-12-31",
    totalAssets: 50000,
    totalLiabilities: 0,
    totalEquity: 50000,
    isBalanced: true,
  },
};

const SAMPLE_GL_ENTRIES: JournalEntry[] = [
  {
    id: 1,
    entryNumber: "JE-101",
    entryDate: "2025-03-01",
    sourceType: "MANUAL",
    status: "POSTED",
    basisScope: "BOTH",
    memo: "Retainer deposit",
    lines: [
      { lineOrder: 1, debit: 500, credit: 0, chartAccount: { id: 1, code: "1010", name: "Checking", type: "ASSET", description: "", active: true, createdAt: "", updatedAt: "" } },
      { lineOrder: 2, debit: 0, credit: 500, chartAccount: { id: 2, code: "4010", name: "Consulting Revenue", type: "REVENUE", description: "", active: true, createdAt: "", updatedAt: "" } },
    ],
  },
];

describe("reportHelpers", () => {
  it("neutralizes CSV formula prefixes, quotes safely, formats months, and resolves basis metadata", () => {
    expect(sanitizeCSV("=SUM(A1)")).toBe("\"'=SUM(A1)\"");
    expect(sanitizeCSV("+1+1")).toBe("\"'+1+1\"");
    expect(sanitizeCSV("-100")).toBe("\"'-100\"");
    expect(sanitizeCSV("@cmd")).toBe("\"'@cmd\"");
    expect(sanitizeCSV("A \"quoted\" cell")).toBe("\"A \"\"quoted\"\" cell\"");

    expect(formatMonthLabel("2025-03")).toBe("Mar 2025");
    expect(formatMonthLabel("invalid")).toBe("invalid");
    expect(formatMonthLabel("")).toBe("");

    const schedCMeta = getReportBasisMeta("schedule_c", "ACCRUAL");
    expect(schedCMeta.effectiveBasis).toBe("CASH");
    expect(schedCMeta.divergenceWarning).toMatch(/Schedule C compiles IRS cash-basis/i);
  });

  it("exports all 9 report CSVs with explicit Accounting Basis metadata rows and sanitized cells", async () => {
    const blobs: Blob[] = [];
    const origCreateObjectURL = URL.createObjectURL;
    const origRevokeObjectURL = URL.revokeObjectURL;
    URL.createObjectURL = vi.fn((blob: Blob | MediaSource) => {
      blobs.push(blob as Blob);
      return "blob:test-csv";
    });
    URL.revokeObjectURL = vi.fn();
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

    try {
      exportProfitLossCSV(SAMPLE_PL, "CASH");
      exportBalanceSheetCSV(SAMPLE_BALANCE_SHEET, "ACCRUAL");
      exportCashFlowCSV(SAMPLE_CASH_FLOW, "CASH");
      exportVendorSpendCSV(SAMPLE_VENDOR_SPEND, "ACCRUAL");
      exportARAgingCSV(SAMPLE_AR_AGING, "CASH");
      exportAPAgingCSV(SAMPLE_AP_AGING, "CASH");
      exportScheduleCCSV(SAMPLE_SCHEDULE_C, "ACCRUAL");
      exportEntityTaxCSV(SAMPLE_ENTITY_TAX);
      exportGeneralLedgerCSV(SAMPLE_GL_ENTRIES, "2025-01-01", "2025-12-31", "CASH");

      expect(blobs).toHaveLength(9);
      expect(clickSpy).toHaveBeenCalledTimes(9);

      const plCsv = await blobs[0].text();
      expect(plCsv).toContain("PROFIT & LOSS STATEMENT");
      expect(plCsv).toContain("Accounting Basis");
      expect(plCsv).toContain("\"12500.50\"");

      const bsCsv = await blobs[1].text();
      expect(bsCsv).toContain("BALANCE SHEET");
      expect(bsCsv).toContain("Accrual Basis");

      const vendorCsv = await blobs[3].text();
      expect(vendorCsv).toContain("\"'=EVIL(\"\"Formula\"\")\"");
      expect(vendorCsv).toContain("Cash Disbursements (IRS 1099-NEC)");

      const apCsv = await blobs[5].text();
      expect(apCsv).toContain("ACCOUNTS PAYABLE (A/P) AGING SUMMARY");
      expect(apCsv).toContain("Cloud Fiber Co");

      const taxCsv = await blobs[7].text();
      expect(taxCsv).toContain("Form 1120-S");

      const glCsv = await blobs[8].text();
      expect(glCsv).toContain("GENERAL LEDGER JOURNAL");
      expect(glCsv).toContain("JE-101");
    } finally {
      clickSpy.mockRestore();
      URL.createObjectURL = origCreateObjectURL;
      URL.revokeObjectURL = origRevokeObjectURL;
    }
  });
});

describe("ReportsModal - Overhaul Part 1 (Basis Strip, P&L, Cash Flow, Interactive Vendor W-9)", () => {
  const onClose = vi.fn();
  const onViewUncategorized = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.getProfitLoss.mockResolvedValue(SAMPLE_PL);
    mockedApi.getBalanceSheet.mockResolvedValue(SAMPLE_BALANCE_SHEET);
    mockedApi.getCashFlowReport.mockResolvedValue(SAMPLE_CASH_FLOW);
    mockedApi.getVendorSpendReport.mockResolvedValue(SAMPLE_VENDOR_SPEND);
    mockedApi.getAPAgingReport.mockResolvedValue(SAMPLE_AP_AGING);
    mockedApi.getGeneralLedgerReport.mockResolvedValue(SAMPLE_GL_ENTRIES);
  });

  it("renders Profit & Loss statement, dedicated Accrual/Cash basis switch, presets, print, CSV export, and uncategorized CTA", async () => {
    const user = userEvent.setup();
    const printSpy = vi.spyOn(window, "print").mockImplementation(() => {});
    const createUrlSpy = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:pl");
    const revokeUrlSpy = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

    render(
      <StrictMode>
        <ReportsModal
          isOpen
          onClose={onClose}
          onViewUncategorized={onViewUncategorized}
        />
      </StrictMode>
    );

    expect(await screen.findByText("Consulting Revenue")).toBeInTheDocument();
    expect(screen.getAllByText("$12,500.50").length).toBeGreaterThanOrEqual(2);
    expect(screen.getAllByText("$10,100.25").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText("80.8%")).toBeInTheDocument();
    expect(screen.getByText("$185.50")).toBeInTheDocument();

    // Dedicated Accounting Basis switch & explicit active mode readout
    expect(screen.getByText(/Mode: Accrual Basis/i)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Cash" }));
    await waitFor(() => {
      expect(screen.getByText(/Mode: Cash Basis/i)).toBeInTheDocument();
      expect(mockedApi.getProfitLoss).toHaveBeenLastCalledWith("", "", "CASH", undefined, undefined);
    });

    // Disclosed Excluded section
    await user.click(screen.getByRole("button", { name: /Excluded Non-Operating Items Omitted \(2\)/i }));
    expect(screen.getByText(/1 Excluded Expenses \(\$25\.00\)/i)).toBeInTheDocument();

    // Quick Presets
    await user.click(screen.getByRole("button", { name: "All Time" }));
    await user.click(screen.getByRole("button", { name: "This Month" }));
    await user.click(screen.getByRole("button", { name: "Last Month" }));
    await user.click(screen.getByRole("button", { name: "Year to Date (YTD)" }));

    // Custom dates + Update Report
    await user.clear(screen.getByLabelText("Start Date"));
    await user.type(screen.getByLabelText("Start Date"), "2025-02-01");
    await user.clear(screen.getByLabelText("End Date"));
    await user.type(screen.getByLabelText("End Date"), "2025-03-01");
    await user.click(screen.getByRole("button", { name: "Update Report" }));
    await waitFor(() => {
      expect(mockedApi.getProfitLoss).toHaveBeenLastCalledWith("2025-02-01", "2025-03-01", "CASH", undefined, undefined);
    });

    // Export CSV & Print
    await user.click(screen.getByRole("button", { name: "Export CSV" }));
    expect(anchorClickSpy).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("button", { name: "Print / PDF" }));
    expect(printSpy).toHaveBeenCalledTimes(1);

    // Filter Uncategorized CTA calls callback & closes
    await user.click(screen.getByRole("button", { name: /Filter Uncategorized in Ledger/i }));
    expect(onViewUncategorized).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);

    printSpy.mockRestore();
    createUrlSpy.mockRestore();
    revokeUrlSpy.mockRestore();
    anchorClickSpy.mockRestore();
  });

  it("renders initial custom range empty P&L state when no revenue/expenses exist or fetch errors", async () => {
    const errSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    mockedApi.getProfitLoss
      .mockRejectedValueOnce(new Error("DB error"))
      .mockResolvedValueOnce({
        startDate: "2025-01-01",
        endDate: "2025-01-31",
        revenue: [],
        totalRevenue: 0,
        expenses: [],
        totalExpenses: 0,
        netIncome: -100,
        netMarginPercent: -10,
        uncategorizedTxCount: 0,
        uncategorizedExpCount: 0,
        excludedTxCount: 0,
        excludedTxTotal: 0,
        excludedExpCount: 0,
        excludedExpTotal: 0,
      });

    const user = userEvent.setup();
    render(
      <ReportsModal
        isOpen
        onClose={onClose}
        initialStartDate="2025-01-01"
        initialEndDate="2025-01-31"
      />
    );

    expect(await screen.findByText(/Select dates and generate to view P&L/i)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Update Report" }));
    expect(await screen.findByText("No revenue recorded")).toBeInTheDocument();
    expect(screen.getByText("No expenses recorded")).toBeInTheDocument();
    errSpy.mockRestore();
  });

  it("switches to Cash Flow and Vendor Spend tabs and resolves missing W-9 interactively via modal", async () => {
    const user = userEvent.setup();
    const createUrlSpy = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:cf");
    const revokeUrlSpy = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

    render(<ReportsModal isOpen onClose={onClose} />);
    await screen.findByText("Consulting Revenue");

    // Tab 2: Cash Flow
    await user.click(screen.getByRole("tab", { name: /Cash Flow/i }));
    expect(await screen.findByText(/Monthly Cash Flow Trajectory/i)).toBeInTheDocument();
    expect(screen.getAllByText("$15,000.00").length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText("+$9,000.00").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("60.0%")).toBeInTheDocument();
    expect(screen.getAllByText(/Surplus/i).length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("Cash Burn")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Export CSV" }));
    expect(anchorClickSpy).toHaveBeenCalledTimes(1);

    mockedApi.getCashFlowReport.mockResolvedValueOnce({
      ...SAMPLE_CASH_FLOW,
      netCashFlow: -500,
      periods: [],
    });
    await user.click(screen.getByRole("button", { name: "This Month" }));
    expect(await screen.findByText("No cash transactions recorded within this date range.")).toBeInTheDocument();

    // Tab 3: Vendor Spend — interactive W-9 Missing quick fix
    await user.click(screen.getByRole("tab", { name: /Vendor Spend/i }));
    expect(await screen.findByText("1099-NEC Contractors Missing W-9")).toBeInTheDocument();
    expect(screen.getByText("1099-NEC")).toBeInTheDocument();
    expect(screen.getByText("High Risk")).toBeInTheDocument();
    expect(screen.getAllByText(/W-9: MISSING/i).length).toBeGreaterThanOrEqual(1);

    // Click W-9: MISSING badge to open VendorTaxQuickFixModal and save ON_FILE
    await user.click(screen.getAllByRole("button", { name: /W-9: MISSING/i })[0]);
    expect(await screen.findByText(/W-9 & 1099 Compliance — Acme Contractor/i)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Save Vendor Tax Status/i }));
    await waitFor(() => {
      expect(mockedApi.updateVendor).toHaveBeenCalledWith(
        9,
        expect.objectContaining({
          entityClassification: "INDIVIDUAL",
          is1099Eligible: true,
          w9Status: "MISSING",
        })
      );
    });

    await user.click(screen.getByRole("button", { name: "Export CSV" }));
    expect(anchorClickSpy).toHaveBeenCalledTimes(2);

    mockedApi.getVendorSpendReport.mockResolvedValueOnce({
      ...SAMPLE_VENDOR_SPEND,
      totalVendors: 0,
      top5Percent: 20,
      contractorsOver600: 0,
      vendors: [],
    });
    await user.click(screen.getByRole("button", { name: "Update Report" }));
    expect(await screen.findByText("No vendor expenses found in this date range.")).toBeInTheDocument();
    expect(screen.getByText("Balanced")).toBeInTheDocument();

    createUrlSpy.mockRestore();
    revokeUrlSpy.mockRestore();
    anchorClickSpy.mockRestore();
  });
});
