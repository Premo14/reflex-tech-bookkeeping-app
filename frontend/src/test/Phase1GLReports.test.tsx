import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import ReportsModal from "@/components/ReportsModal";
import PeriodLockTab from "@/components/PeriodLockTab";
import { ConfirmationProvider } from "@/components/ui/ConfirmDialog";
import * as api from "@/services/api";

vi.mock("@/services/api", () => ({
  getProfitLoss: vi.fn(),
  getBalanceSheet: vi.fn(),
  getAPAgingReport: vi.fn(),
  getGeneralLedgerReport: vi.fn(),
  getScheduleCReport: vi.fn(),
  getTaxPackDownloadUrl: vi.fn(() => "/api/reports/tax-pack"),
  getCashFlowReport: vi.fn(),
  getVendorSpendReport: vi.fn(),
  getARAgingReport: vi.fn(),
  getTrialBalance: vi.fn(),
  getTrialBalanceExportUrl: vi.fn(() => "/api/reports/trial-balance/export"),
  getTieOutDiagnostics: vi.fn(),
  getReportDrilldown: vi.fn(),
  getEntityTaxSummary: vi.fn(),
  getSettings: vi.fn(),
  updateSettings: vi.fn(),
  getAuditLogs: vi.fn(),
  getClosePreflight: vi.fn(),
  executeYearEndClose: vi.fn(),
}));

const mockedApi = vi.mocked(api);

describe("Phase 1 GL Reports & Year-End Close UI", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.getTieOutDiagnostics.mockResolvedValue({
      asOfDate: "2026-12-31",
      basis: "ACCRUAL",
      allHealthy: true,
      errorCount: 0,
      warningCount: 0,
      checks: [
        {
          key: "TRIAL_BALANCE_BALANCED",
          title: "Trial Balance (Debits = Credits)",
          description: "Zero rounding drift",
          expected: 1000,
          actual: 1000,
          variance: 0,
          passed: true,
          severity: "ERROR",
        },
      ],
    });
    mockedApi.getProfitLoss.mockResolvedValue({
      startDate: "2026-01-01",
      endDate: "2026-12-31",
      basis: "ACCRUAL",
      revenue: [{ accountId: 10, accountCode: "4110", accountName: "Service Fees", total: 1000 }],
      totalRevenue: 1000,
      cogs: [{ accountId: 11, accountCode: "5000", accountName: "COGS", total: 200 }],
      totalCogs: 200,
      grossProfit: 800,
      grossMarginPercent: 80,
      expenses: [
        { accountId: 11, accountCode: "5000", accountName: "COGS", total: 200 },
        { accountId: 12, accountCode: "5210", accountName: "Software", total: 300 },
      ],
      totalExpenses: 500,
      netIncome: 500,
      netMarginPercent: 50,
      uncategorizedTxCount: 0,
      uncategorizedExpCount: 0,
      excludedTxCount: 0,
      excludedTxTotal: 0,
      excludedExpCount: 0,
      excludedExpTotal: 0,
    });
    mockedApi.getReportDrilldown.mockResolvedValue({
      status: "success",
      account: {
        id: 12,
        code: "5210",
        name: "Software",
        type: "EXPENSE",
        description: "",
        active: true,
        createdAt: "",
        updatedAt: "",
      },
      basis: "ACCRUAL",
      startDate: "2026-01-01",
      endDate: "2026-12-31",
      totalNet: 300,
      lines: [
        {
          journalLineId: 99,
          journalEntryId: 50,
          entryNumber: "JE-EXP-50",
          entryDate: "2026-02-10",
          sourceType: "EXPENSE",
          memo: "Datadog",
          description: "Monitoring",
          vendorOrClient: "Datadog",
          debit: 300,
          credit: 0,
          netEffect: 300,
        },
      ],
    });
    mockedApi.getCashFlowReport.mockResolvedValue({
      startDate: "2026-01-01",
      endDate: "2026-12-31",
      totalCashIn: 5000,
      totalCashOut: 2000,
      netCashFlow: 3000,
      avgMonthlyInflow: 5000,
      avgMonthlyOutflow: 2000,
      savingsRatePercent: 60,
      periods: [],
      indirectCashFlow: {
        startDate: "2026-01-01",
        endDate: "2026-12-31",
        basis: "ACCRUAL",
        netIncome: 500,
        nonCashAdjustments: [{ accountCode: "1350", label: "Accumulated Depreciation (1350)", amount: 100 }],
        workingCapitalChanges: [{ accountCode: "2010", label: "Change in Accounts Payable (2010)", amount: 300 }],
        operatingCashFlow: 900,
        investingActivities: [{ accountCode: "1300", label: "Change in Equipment (1300)", amount: -2000 }],
        investingCashFlow: -2000,
        financingActivities: [{ accountCode: "2510", label: "Net Borrowing / Repayments — Bank Loan (2510)", amount: 5000 }],
        financingCashFlow: 5000,
        netChangeInCash: 3900,
        beginningCash: 0,
        endingCash: 3900,
        varianceCents: 0,
        isReconciled: true,
      },
    });
  });

  it("displays Tie-Out Diagnostics, Gross Profit, Explain This Number drilldown, and GAAP Indirect Cash Flow", async () => {
    const user = userEvent.setup();
    render(
      <ConfirmationProvider>
        <ReportsModal isOpen={true} onClose={vi.fn()} initialTab="pl" />
      </ConfirmationProvider>
    );

    await waitFor(() => {
      expect(screen.getByRole("button", { name: /Tie-Out: Healthy/i })).toBeInTheDocument();
    });
    expect(screen.getAllByText(/Gross Profit/i).length).toBeGreaterThanOrEqual(1);

    // Expand Tie-Out details
    await user.click(screen.getByRole("button", { name: /Tie-Out: Healthy/i }));
    expect(screen.getByText(/Trial Balance \(Debits = Credits\)/i)).toBeInTheDocument();

    // Click Software expense row -> opens GL drilldown modal
    await user.click(screen.getByRole("button", { name: /Software/i }));
    await waitFor(() => {
      expect(screen.getByText(/5210 · Software \(ACCRUAL\)/i)).toBeInTheDocument();
    });
    expect(screen.getByText("JE-EXP-50")).toBeInTheDocument();

    // Switch to Cash Flow tab -> shows GAAP Indirect Statement
    const closeBtns = screen.getAllByRole("button", { name: /Close modal/i });
    await user.click(closeBtns[closeBtns.length - 1]);
    await user.click(screen.getByRole("tab", { name: /Cash Flow/i }));

    await waitFor(() => {
      expect(screen.getByText(/Statement of Cash Flows Reconciles Exactly to Cash Balances/i)).toBeInTheDocument();
    });
    expect(screen.getByText(/Cash Flows from Operating Activities/i)).toBeInTheDocument();
    expect(screen.getByText(/Accumulated Depreciation \(1350\)/i)).toBeInTheDocument();
  });

  it("allows closing a fiscal year in SettingsModal", async () => {
    const user = userEvent.setup();
    mockedApi.getSettings.mockResolvedValue({});
    mockedApi.getAuditLogs.mockResolvedValue([]);
    mockedApi.executeYearEndClose.mockResolvedValue({
      status: "success",
      netClosedTotal: 585,
      journalEntry: {
        id: 1,
        entryNumber: "JE-YEC-2025",
        entryDate: "2025-12-31",
        sourceType: "YEAR_END_CLOSE",
        status: "POSTED",
        lines: [],
      },
    });

    render(
      <ConfirmationProvider>
        <PeriodLockTab onClose={vi.fn()} refreshData={vi.fn()} />
      </ConfirmationProvider>
    );

    await waitFor(() => {
      expect(screen.getByText(/Fiscal Year-End Close to Retained Earnings/i)).toBeInTheDocument();
    });

    await user.click(screen.getByRole("button", { name: /Post Year-End Close/i }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: /Close 2025/i })).toBeInTheDocument();
    });
    await user.click(screen.getByRole("button", { name: /Close 2025/i }));

    await waitFor(() => {
      expect(screen.getByText(/Posted JE-YEC-2025/i)).toBeInTheDocument();
    });
  });
});
