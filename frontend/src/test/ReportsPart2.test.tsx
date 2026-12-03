import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import ReportsModal from "@/components/ReportsModal";
import { ConfirmationProvider } from "@/components/ui/ConfirmDialog";
import type {
  APAgingReport,
  ARAgingReport,
  BalanceSheetReport,
  CashFlowReport,
  EntityTaxSummaryReport,
  JournalEntry,
  ProfitLossReport,
  ScheduleCReport,
  TrialBalanceReport,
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
  getTaxPackDownloadUrl: vi.fn(({ year, startDate, endDate }: { year: number; startDate: string; endDate: string }) =>
    `/api/reports/tax-pack?year=${year}&start=${startDate}&end=${endDate}`
  ),
  getCashFlowReport: vi.fn(),
  getVendorSpendReport: vi.fn(),
  getARAgingReport: vi.fn(),
  getTrialBalance: vi.fn(),
  getTrialBalanceExportUrl: vi.fn(({ startDate, endDate }: { startDate: string; endDate: string }) =>
    `/api/reports/trial-balance/export?start=${startDate}&end=${endDate}`
  ),
  getTieOutDiagnostics: vi.fn().mockResolvedValue({
    asOfDate: "2025-12-31",
    basis: "ACCRUAL",
    allHealthy: true,
    errorCount: 0,
    warningCount: 0,
    checks: [],
  }),
  getReportDrilldown: vi.fn(),
  getChartAccounts: vi.fn().mockResolvedValue([]),
  getSettings: vi.fn().mockResolvedValue({ EntityType: "S_CORP", TaxAccountingMethod: "CASH" }),
  updateSettings: vi.fn().mockResolvedValue({}),
  getInvoice: vi.fn().mockResolvedValue({
    id: 101,
    invoiceNumber: "INV-101",
    clientName: "Client",
    totalAmount: 4750,
    balanceDue: 4750,
    status: "SENT",
    issueDate: "2026-01-01",
    dueDate: "2026-02-01",
  }),
  getInvoiceCandidates: vi.fn().mockResolvedValue([]),
  getInvoices: vi.fn().mockResolvedValue({
    invoices: [],
    summary: { totalOutstanding: 0, currentAmount: 0, overdueAmount: 0, openCount: 0, overdueCount: 0 },
  }),
}));

const mockedApi = vi.mocked(api);

const SAMPLE_PL: ProfitLossReport = {
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  basis: "ACCRUAL",
  revenue: [{ accountId: 1, accountCode: "4010", accountName: "Consulting Revenue", total: 12000 }],
  totalRevenue: 12000,
  expenses: [{ accountId: 2, accountCode: "5010", accountName: "Software Hosting", total: 2000 }],
  totalExpenses: 2000,
  netIncome: 10000,
  netMarginPercent: 83.3,
  uncategorizedTxCount: 0,
  uncategorizedExpCount: 0,
  excludedTxCount: 0,
  excludedTxTotal: 0,
  excludedExpCount: 0,
  excludedExpTotal: 0,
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
  totalCashIn: 12000,
  totalCashOut: 2000,
  netCashFlow: 10000,
  avgMonthlyInflow: 12000,
  avgMonthlyOutflow: 2000,
  savingsRatePercent: 83.3,
  periods: [{ period: "2025-03", periodLabel: "Mar 2025", cashIn: 12000, cashOut: 2000, netCashFlow: 10000, runningCashTotal: 10000, inflowCount: 1, outflowCount: 1 }],
};

const SAMPLE_VENDOR_SPEND: VendorSpendReport = {
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  basis: "CASH",
  totalSpend: 2000,
  totalVendors: 1,
  top5Percent: 100,
  vendors: [
    {
      vendorName: "AWS Cloud",
      totalSpend: 2000,
      nonCardSpend: 2000,
      cardSpend: 0,
      transactionCount: 2,
      averageSpend: 1000,
      percentOfTotal: 100,
      primaryCategoryCode: "5010",
      primaryCategoryName: "Software Hosting",
      lastDate: "2025-03-10",
    },
  ],
};

const SAMPLE_AR_AGING: ARAgingReport = {
  asOfDate: "2025-07-01",
  basis: "ACCRUAL",
  totalReceivables: 4750,
  totalCurrent: 1250,
  totalOverdue: 3500,
  invoiceCount: 3,
  dsoDays: 68.4,
  delinquencyRate: 73.7,
  creditSales: 25000,
  salesDays: 90,
  clients: [
    {
      clientName: "Stark Industries",
      totalOutstanding: 3500,
      currentAmount: 0,
      overdueAmount: 3500,
      invoiceCount: 2,
      oldestDueDate: "2025-05-01",
    },
    {
      clientName: "Oscorp",
      totalOutstanding: 1250,
      currentAmount: 1250,
      overdueAmount: 0,
      invoiceCount: 1,
      oldestDueDate: "2025-07-20",
    },
  ],
  buckets: [
    {
      bucketName: "Current",
      totalAmount: 1250,
      count: 1,
      invoices: [
        {
          id: 201,
          invoiceNumber: "INV-201",
          clientName: "Oscorp",
          clientEmail: "ap@oscorp.test",
          issueDate: "2025-06-20",
          dueDate: "2025-07-20",
          totalAmount: 1250,
          amountPaid: 0,
          balanceDue: 1250,
          daysOverdue: 0,
          status: "SENT",
        },
      ],
    },
    {
      bucketName: "61-90 Days Past Due",
      totalAmount: 3500,
      count: 1,
      invoices: [
        {
          id: 202,
          invoiceNumber: "INV-202",
          clientName: "Stark Industries",
          clientEmail: "ap@stark.test",
          issueDate: "2025-04-01",
          dueDate: "2025-05-01",
          totalAmount: 5000,
          amountPaid: 1500,
          balanceDue: 3500,
          daysOverdue: 61,
          status: "PARTIALLY_PAID",
        },
      ],
    },
  ],
};

const SAMPLE_AP_AGING: APAgingReport = {
  asOfDate: "2025-07-01",
  basis: "ACCRUAL",
  totalPayables: 950,
  totalCurrent: 0,
  totalOverdue: 950,
  billCount: 1,
  buckets: [
    {
      bucketName: "31 - 60 Days Overdue",
      totalAmount: 950,
      count: 1,
      expenses: [
        {
          id: 88,
          vendor: "Acme Electric",
          vendorId: 12,
          description: "Shop panel service",
          billDate: "2025-04-15",
          dueDate: "2025-05-15",
          totalAmount: 950,
          amountPaid: 0,
          balanceDue: 950,
          daysOverdue: 47,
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
  grossReceipts: 95000,
  returnsAndAllowances: 1500,
  netReceipts: 93500,
  costOfGoodsSold: 3250,
  grossProfit: 90250,
  otherIncome: 0,
  grossIncome: 90250,
  incomeLines: [
    {
      lineNumber: "Line 1",
      lineName: "Gross receipts or sales",
      amount: 95000,
      accounts: [{ accountId: 40, accountCode: "4010", accountName: "Consulting", total: 95000 }],
    },
  ],
  expenseLines: [
    {
      lineNumber: "Line 9",
      lineName: "Car and truck expenses",
      grossAmount: 1800,
      deductiblePercent: 100,
      deductibleAmount: 1800,
      accounts: [{ accountId: 51, accountCode: "5050", accountName: "Vehicle Fuel", total: 1800 }],
    },
    {
      lineNumber: "Line 24b",
      lineName: "Deductible meals",
      grossAmount: 600,
      deductiblePercent: 50,
      deductibleAmount: 300,
      accounts: [{ accountId: 52, accountCode: "5060", accountName: "Client Meals", total: 600 }],
    },
  ],
  totalExpensesGross: 2400,
  totalExpensesDeductible: 2100,
  nondeductibleMeals: 300,
  netProfitOrLoss: 88150,
  uncategorizedExpenseAmount: 420,
  uncategorizedIncomeAmount: 0,
  uncategorizedTxCount: 3,
  uncategorizedExpCount: 0,
  selfEmploymentTax: 12456.03,
  deductibleSelfEmploymentTax: 6228.02,
  estimatedIncomeTax: 12288.3,
  totalEstimatedTax: 24744.33,
  estimatedQuarterlyTax: 6186.08,
  quarterlyDeadlines: [
    { quarter: "Q1", period: "Jan 1 - Mar 31", dueDate: "Apr 15, 2025", amountDue: 6186.08, isPast: true },
    { quarter: "Q2", period: "Apr 1 - May 31", dueDate: "Jun 16, 2025", amountDue: 6186.08, isPast: false },
  ],
};

const SAMPLE_ENTITY_TAX: EntityTaxSummaryReport = {
  year: 2025,
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  companyName: "Stark Holdings LLC",
  entityType: "S_CORP",
  taxAccountingMethod: "CASH",
  formCode: "Form 1120-S",
  formTitle: "IRS Form 1120-S — U.S. Income Tax Return for an S Corporation",
  grossReceipts: 95000,
  returnsAndAllowances: 0,
  netReceipts: 95000,
  costOfGoodsSold: 0,
  grossProfit: 95000,
  otherIncome: 0,
  totalIncome: 95000,
  totalDeductionsGross: 2400,
  totalDeductionsTax: 2100,
  taxBasisOrdinaryNet: 92900,
  estimatedQbiDeduction: 18580,
  estimatedTaxLiability: 0,
  incomeLines: [],
  deductionLines: [],
  scheduleM1: {
    bookNetIncomeGaap: 92600,
    taxBasisGlNetIncome: 92900,
    bookDepreciation: 0,
    taxDepreciation: 0,
    nondeductibleMeals: 300,
    depreciationTiming: 0,
    cashVsAccrualDelta: 0,
    totalM1Adjustments: 300,
    estimatedTaxableIncome: 92900,
    reconciliationVariance: 0,
    adjustments: [],
  },
  scheduleL: {
    basis: "CASH",
    asOfDate: "2025-12-31",
    totalAssets: 110000,
    totalLiabilities: 10000,
    totalEquity: 100000,
    isBalanced: true,
  },
};

const SAMPLE_TRIAL_BALANCE: TrialBalanceReport = {
  startDate: "2025-01-01",
  endDate: "2025-12-31",
  basis: "ACCRUAL",
  accounts: [
    {
      accountId: 1,
      accountCode: "1010",
      accountName: "Operating Checking",
      accountType: "ASSET",
      grossDebit: 12000,
      grossCredit: 2000,
      netDebit: 10000,
      netCredit: 0,
    },
    {
      accountId: 2,
      accountCode: "3000",
      accountName: "Owner Capital",
      accountType: "EQUITY",
      grossDebit: 0,
      grossCredit: 0,
      netDebit: 0,
      netCredit: 0,
    },
    {
      accountId: 3,
      accountCode: "4010",
      accountName: "Consulting Revenue",
      accountType: "REVENUE",
      grossDebit: 0,
      grossCredit: 12000,
      netDebit: 0,
      netCredit: 12000,
    },
    {
      accountId: 4,
      accountCode: "5010",
      accountName: "Software Hosting",
      accountType: "EXPENSE",
      grossDebit: 2000,
      grossCredit: 0,
      netDebit: 2000,
      netCredit: 0,
    },
  ],
  totalDebit: 12000,
  totalCredit: 12000,
  isBalanced: true,
  varianceCents: 0,
};

const SAMPLE_GL_ENTRIES: JournalEntry[] = [
  {
    id: 1,
    entryNumber: "JE-500",
    entryDate: "2025-06-15",
    sourceType: "MANUAL",
    status: "POSTED",
    basisScope: "BOTH",
    memo: "Retainer recorded",
    lines: [
      { lineOrder: 1, debit: 2500, credit: 0, chartAccount: { id: 1, code: "1010", name: "Operating Checking", type: "ASSET", description: "", active: true, createdAt: "", updatedAt: "" } },
      { lineOrder: 2, debit: 0, credit: 2500, chartAccount: { id: 3, code: "4010", name: "Consulting Revenue", type: "REVENUE", description: "", active: true, createdAt: "", updatedAt: "" } },
    ],
  },
];

describe("ReportsModal Part 2 (A/R Aging, Schedule C, Trial Balance, Print/PDF All 10 Reports)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.getProfitLoss.mockResolvedValue(SAMPLE_PL);
    mockedApi.getBalanceSheet.mockResolvedValue(SAMPLE_BALANCE_SHEET);
    mockedApi.getCashFlowReport.mockResolvedValue(SAMPLE_CASH_FLOW);
    mockedApi.getVendorSpendReport.mockResolvedValue(SAMPLE_VENDOR_SPEND);
    mockedApi.getARAgingReport.mockResolvedValue(SAMPLE_AR_AGING);
    mockedApi.getAPAgingReport.mockResolvedValue(SAMPLE_AP_AGING);
    mockedApi.getScheduleCReport.mockResolvedValue(SAMPLE_SCHEDULE_C);
    mockedApi.getEntityTaxSummary.mockResolvedValue(SAMPLE_ENTITY_TAX);
    mockedApi.getTrialBalance.mockResolvedValue(SAMPLE_TRIAL_BALANCE);
    mockedApi.getGeneralLedgerReport.mockResolvedValue(SAMPLE_GL_ENTRIES);
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("renders A/R Aging metrics, buckets, invoice detail callback, recalculation, and empty state", async () => {
    const user = userEvent.setup();
    const onOpenInvoiceDetail = vi.fn();
    const printSpy = vi.spyOn(window, "print").mockImplementation(() => {});
    const createUrlSpy = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:mock-ar");
    const revokeUrlSpy = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

    let resolveAR: (val: ARAgingReport) => void = () => {};
    mockedApi.getARAgingReport.mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolveAR = res;
        })
    );

    const onClose = vi.fn();
    render(
      <ConfirmationProvider>
        <ReportsModal onClose={onClose} initialTab="ar_aging" onOpenInvoiceDetail={onOpenInvoiceDetail} />
      </ConfirmationProvider>
    );

    expect(await screen.findByText(/Calculating A\/R aging buckets/i)).toBeInTheDocument();
    resolveAR(SAMPLE_AR_AGING);

    expect(await screen.findByText(/Outstanding Invoices Ledger/i)).toBeInTheDocument();
    expect(screen.getByText("$4,750.00")).toBeInTheDocument();
    expect(screen.getByText("Action Needed")).toBeInTheDocument();
    expect(screen.getByText("68.4 days")).toBeInTheDocument();
    expect(screen.getAllByText("73.7%").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("PARTIAL")).toBeInTheDocument();
    expect(screen.getByText("61d overdue")).toBeInTheDocument();
    expect(screen.getByText(/Client Receivables Concentration/i)).toBeInTheDocument();

    // Open invoice detail from View button
    const viewButtons = screen.getAllByRole("button", { name: "View" });
    await user.click(viewButtons[0]);
    expect(onOpenInvoiceDetail).toHaveBeenCalledTimes(1);

    // Export CSV & Print
    await user.click(screen.getByRole("button", { name: "Export CSV" }));
    expect(anchorClickSpy).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("button", { name: "Print / PDF" }));
    expect(printSpy).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("report-print-document")).toHaveTextContent("Accounts Receivable (A/R) Aging Schedule");

    // Change As-Of Date & DSO window then Refresh Snapshot
    const asOfInput = screen.getByLabelText("As Of Date");
    fireEvent.change(asOfInput, { target: { value: "2025-07-15" } });
    await user.click(screen.getByLabelText("DSO Window"));
    await user.click(within(screen.getByRole("listbox")).getByRole("option", { name: "Last 365 Days" }));

    mockedApi.getARAgingReport.mockResolvedValueOnce({
      ...SAMPLE_AR_AGING,
      asOfDate: "2025-07-15",
      totalReceivables: 0,
      totalOverdue: 0,
      dsoDays: 12.5,
      delinquencyRate: 0,
      buckets: [{ bucketName: "Current (Not Due)", totalAmount: 0, count: 0, invoices: [] }],
      clients: [],
    });

    await user.click(screen.getByRole("button", { name: "Refresh Snapshot" }));
    expect(mockedApi.getARAgingReport).toHaveBeenLastCalledWith({
      asOfDate: "2025-07-15",
      salesDays: 365,
      basis: "ACCRUAL",
    });

    expect(
      await screen.findByText("No unpaid invoices found! All invoices are fully collected.")
    ).toBeInTheDocument();

    printSpy.mockRestore();
    createUrlSpy.mockRestore();
    revokeUrlSpy.mockRestore();
    anchorClickSpy.mockRestore();
  });

  it("renders Schedule C lines, accordion drilldown, suspense action, Tax Pack year sync, and tax deduction calculators", async () => {
    const user = userEvent.setup();
    const onViewUncategorized = vi.fn();
    const onClose = vi.fn();
    const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
    const createUrlSpy = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:mock-sc");
    const revokeUrlSpy = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

    let resolveTax: (val: ScheduleCReport) => void = () => {};
    mockedApi.getScheduleCReport.mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolveTax = res;
        })
    );

    render(
      <ReportsModal
        onClose={onClose}
        initialStartDate="2026-01-01"
        initialEndDate="2026-12-31"
        initialTab="schedule_c"
        onViewUncategorized={onViewUncategorized}
      />
    );

    expect(await screen.findByText("Compiling IRS Schedule C Tax Summary...")).toBeInTheDocument();
    resolveTax(SAMPLE_SCHEDULE_C);

    expect(await screen.findByText("Line 31 — Net Profit or (Loss)")).toBeInTheDocument();
    expect(screen.getAllByText("$90,250.00").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText("50% Deductible")).toBeInTheDocument();
    expect(screen.getByText("Uncategorized Items Missing From Schedule C")).toBeInTheDocument();
    expect(screen.getByText("IRS Form 1040-ES Quarterly Estimated Taxes & Schedule SE")).toBeInTheDocument();

    // Expand Line 9 & Line 24b accordions
    const line9Btn = screen.getByRole("button", { name: /Line 9.*Car and truck expenses/i });
    expect(line9Btn).toHaveAttribute("aria-expanded", "false");
    await user.click(line9Btn);
    expect(line9Btn).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("5050 — Vehicle Fuel")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Line 24b.*Deductible meals/i }));
    expect(screen.getByText("5060 — Client Meals")).toBeInTheDocument();

    // Expand Solopreneur Calculators disclosure
    await user.click(screen.getByText(/Solopreneur Tax Deduction Calculators/i));

    const milesInput = screen.getByLabelText("Annual Business Miles");
    await user.type(milesInput, "1000");
    await user.click(screen.getByLabelText("Tax Rate Year"));
    await user.click(within(screen.getByRole("listbox")).getByRole("option", { name: /2024/ }));
    expect(screen.getByText("$0.67 / mile (2024)")).toBeInTheDocument();
    expect(screen.getByText(/\$1,130\.00 \(Actual better\)/i)).toBeInTheDocument();

    await user.click(screen.getByLabelText("Tax Rate Year"));
    await user.click(within(screen.getByRole("listbox")).getByRole("option", { name: /2026/ }));
    await user.clear(milesInput);
    await user.type(milesInput, "5000");
    expect(screen.getByText(/\+\$1,700\.00 \(Mileage better\)/i)).toBeInTheDocument();

    const sqFtInput = screen.getByLabelText(/Dedicated Office Area/i);
    await user.type(sqFtInput, "450");
    expect(screen.getByText("$1,500.00")).toBeInTheDocument();
    expect(screen.getByText(/Potential Additional Tax Write-Offs: \$3,200\.00/i)).toBeInTheDocument();

    // Change Schedule C Tax Year -> Tax Pack uses 2024-01-01..2024-12-31
    await user.click(screen.getByLabelText("Tax Year"));
    await user.click(within(screen.getByRole("listbox")).getByRole("option", { name: /^2024$/ }));
    await waitFor(() => {
      expect(mockedApi.getScheduleCReport).toHaveBeenLastCalledWith({
        year: 2024,
        startDate: "2024-01-01",
        endDate: "2024-12-31",
      });
    });

    await user.click(screen.getByRole("button", { name: /1-Click CPA Tax Pack/i }));
    expect(mockedApi.getTaxPackDownloadUrl).toHaveBeenCalledWith({
      year: 2024,
      startDate: "2024-01-01",
      endDate: "2024-12-31",
      basis: "CASH",
    });
    expect(openSpy).toHaveBeenCalledWith("/api/reports/tax-pack?year=2024&start=2024-01-01&end=2024-12-31", "_blank");

    await user.click(screen.getByRole("button", { name: "Export CSV" }));
    expect(anchorClickSpy).toHaveBeenCalledTimes(1);

    await user.click(screen.getByRole("button", { name: /Resolve Uncategorized in Ledger/i }));
    expect(onViewUncategorized).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);

    openSpy.mockRestore();
    createUrlSpy.mockRestore();
    revokeUrlSpy.mockRestore();
    anchorClickSpy.mockRestore();
  });

  it("renders Trial Balance and verifies accurate Print/PDF document across all 10 report types", async () => {
    const user = userEvent.setup();
    const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);

    let resolveTB: (val: TrialBalanceReport) => void = () => {};
    mockedApi.getTrialBalance.mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolveTB = res;
        })
    );

    render(
      <ConfirmationProvider>
        <ReportsModal onClose={vi.fn()} initialTab="trial_balance" />
      </ConfirmationProvider>
    );

    expect(await screen.findByText("Calculating General Ledger Trial Balance...")).toBeInTheDocument();
    resolveTB(SAMPLE_TRIAL_BALANCE);

    expect(await screen.findByText(/Debits == Credits \(\$0\.00 variance\)/i)).toBeInTheDocument();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("Operating Checking")).toBeInTheDocument();

    // Filter pills
    await user.click(screen.getByRole("button", { name: /^Expenses$/i }));
    expect(within(dialog).getByText("Software Hosting")).toBeInTheDocument();
    expect(within(dialog).queryByText("Operating Checking")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /^Liabilities$/i }));
    expect(
      screen.getByText("No Trial Balance accounts match the active filter.")
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /^All Types$/i }));

    // Export Trial Balance CSV via single canonical toolbar button
    const csvButtons = screen.getAllByRole("button", { name: "Export CSV" });
    expect(csvButtons).toHaveLength(1);
    await user.click(csvButtons[0]);
    expect(openSpy).toHaveBeenCalledWith(expect.stringContaining("/api/reports/trial-balance/export"), "_blank");

    // Out-of-balance state via Update Report
    mockedApi.getTrialBalance.mockResolvedValueOnce({
      ...SAMPLE_TRIAL_BALANCE,
      totalCredit: 11987.5,
      isBalanced: false,
      varianceCents: 1250,
    });
    await user.click(screen.getByRole("button", { name: "Update Report" }));
    expect(await screen.findByText("Trial Balance Out of Balance")).toBeInTheDocument();
    expect(screen.getAllByText(/\$12\.50/).length).toBeGreaterThanOrEqual(2);

    // Verify Print / PDF mounts ReportPrintDocument cleanly across ALL 10 reports with Accounting Basis label
    const printSpy = vi.spyOn(window, "print").mockImplementation(() => {});
    await user.click(screen.getByRole("button", { name: "Print / PDF" }));
    expect(screen.getByTestId("report-print-document")).toHaveTextContent("General Ledger Trial Balance");
    expect(screen.getByTestId("report-print-document")).toHaveTextContent("Accounting Basis: Accrual Basis");

    const tabPrintChecks: Array<[RegExp, string]> = [
      [/Profit & Loss/i, "Profit & Loss Statement (Income Statement)"],
      [/Balance Sheet/i, "Balance Sheet (Statement of Financial Position)"],
      [/Cash Flow/i, "Statement of Cash Flows & Liquidity Summary"],
      [/Vendor Spend/i, "Vendor Spend & 1099-NEC Compliance Report"],
      [/A\/R Aging/i, "Accounts Receivable (A/R) Aging Schedule"],
      [/A\/P Aging/i, "Accounts Payable (A/P) Aging Schedule"],
      [/Tax Summary/i, "IRS Form 1120-S"],
      [/General Ledger/i, "General Ledger Journal Tape"],
      [/Schedule C/i, "IRS Form 1040 Schedule C"],
    ];

    for (const [tabRegex, expectedHeading] of tabPrintChecks) {
      await user.click(screen.getByRole("tab", { name: tabRegex }));
      await waitFor(() => {
        expect(screen.getByTestId("report-print-document")).toHaveTextContent(expectedHeading);
      });
    }

    act(() => {
      window.dispatchEvent(new Event("afterprint"));
    });
    expect(screen.queryByTestId("report-print-document")).not.toBeInTheDocument();

    act(() => {
      window.dispatchEvent(new Event("beforeprint"));
    });
    expect(screen.getByTestId("report-print-document")).toHaveTextContent("IRS Form 1040 Schedule C");

    printSpy.mockRestore();
    openSpy.mockRestore();
  });

  it("handles API errors gracefully across tabs and respects new initialStartDate on reopen", async () => {
    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const onClose = vi.fn();
    mockedApi.getProfitLoss.mockRejectedValueOnce(new Error("PL boom"));
    mockedApi.getBalanceSheet.mockRejectedValueOnce(new Error("BS boom"));
    mockedApi.getCashFlowReport.mockRejectedValueOnce(new Error("CF boom"));
    mockedApi.getVendorSpendReport.mockRejectedValueOnce(new Error("Vendor boom"));
    mockedApi.getARAgingReport.mockRejectedValueOnce(new Error("AR boom"));
    mockedApi.getAPAgingReport.mockRejectedValueOnce(new Error("AP boom"));
    mockedApi.getScheduleCReport.mockRejectedValueOnce(new Error("Tax boom"));
    mockedApi.getTrialBalance.mockRejectedValueOnce(new Error("TB boom"));

    const user = userEvent.setup();
    const { rerender } = render(
      <ConfirmationProvider>
        <ReportsModal isOpen={true} onClose={onClose} />
      </ConfirmationProvider>
    );

    await waitFor(() => {
      expect(screen.getByText(/Select dates and generate to view P&L/i)).toBeInTheDocument();
    });

    await user.click(screen.getByRole("tab", { name: /Balance Sheet/i }));
    await user.click(screen.getByRole("tab", { name: /Cash Flow/i }));
    await user.click(screen.getByRole("tab", { name: /Vendor Spend/i }));
    await user.click(screen.getByRole("tab", { name: /A\/R Aging/i }));
    await user.click(screen.getByRole("tab", { name: /A\/P Aging/i }));
    await user.click(screen.getByRole("tab", { name: /Schedule C/i }));
    await user.click(screen.getByRole("tab", { name: /Trial Balance/i }));

    await waitFor(() => {
      expect(errorSpy).toHaveBeenCalledTimes(8);
    });
    expect(screen.getByText("No trial balance data loaded.")).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText("Close modal"));
    expect(onClose).toHaveBeenCalledTimes(1);

    rerender(
      <ConfirmationProvider>
        <ReportsModal isOpen={false} onClose={onClose} />
      </ConfirmationProvider>
    );
    rerender(
      <ConfirmationProvider>
        <ReportsModal isOpen={true} onClose={onClose} initialStartDate="2025-01-01" />
      </ConfirmationProvider>
    );

    await waitFor(() => {
      expect(mockedApi.getTrialBalance).toHaveBeenLastCalledWith({
        startDate: "2025-01-01",
        endDate: "",
        basis: "ACCRUAL",
      });
    });

    errorSpy.mockRestore();
  });
});
