import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import AccrualHubModal from "@/components/AccrualHubModal";
import { ConfirmationProvider } from "@/components/ui/ConfirmDialog";
import type { ChartAccount } from "@/types/models";
import * as api from "@/services/api";

vi.mock("@/services/api", () => ({
  getAccrualSchedules: vi.fn(),
  createAccrualSchedule: vi.fn(),
  postDueAccruals: vi.fn(),
  cancelAccrualSchedule: vi.fn(),
  getFixedAssets: vi.fn(),
  createFixedAsset: vi.fn(),
  postMonthlyAssetDepreciation: vi.fn(),
  disposeFixedAsset: vi.fn(),
  getLoans: vi.fn(),
  createLoan: vi.fn(),
  recordLoanPayment: vi.fn(),
  deleteLoan: vi.fn(),
  payoffLoan: vi.fn(),
  reverseLoanPayment: vi.fn(),
  reverseAssetDepreciation: vi.fn(),
  reverseAccrualLine: vi.fn(),
  downloadFixedAssetsExport: vi.fn(),
  downloadLoansExport: vi.fn(),
  getTransactions: vi.fn(),
}));

const mockedApi = vi.mocked(api);

const sampleAccounts: ChartAccount[] = [
  { id: 1, code: "1400", name: "Prepaid Expenses", type: "ASSET", active: true } as ChartAccount,
  { id: 2, code: "5080", name: "Insurance", type: "EXPENSE", active: true } as ChartAccount,
  { id: 3, code: "4010", name: "Sales Revenue", type: "REVENUE", active: true } as ChartAccount,
];

describe("AccrualHubModal", () => {
beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.getAccrualSchedules.mockResolvedValue({
      schedules: [
        {
          id: 1,
          scheduleNumber: "ACC-0001",
          scheduleType: "PREPAID_EXPENSE",
          name: "2026 Cyber Liability Insurance",
          sourceType: "MANUAL",
          totalAmount: 1200,
          recognizedAmount: 300,
          remainingAmount: 900,
          startDate: "2026-01-01",
          endDate: "2026-12-31",
          method: "STRAIGHT_LINE_MONTHLY",
          balanceAccountId: 1,
          recognitionAccountId: 2,
          status: "ACTIVE",
          notes: "",
          createdAt: "2026-01-01",
        },
      ],
      waterfall: {
        prepaidRemaining: 900,
        prepaidRecognized: 300,
        deferredRemaining: 0,
        deferredRecognized: 0,
      },
    });
    mockedApi.getFixedAssets.mockResolvedValue({
      assets: [
        {
          id: 1,
          assetCode: "FA-0001",
          name: "CNC Router",
          assetClass: "EQUIPMENT",
          purchaseDate: "2026-01-15",
          placedInServiceDate: "2026-01-15",
          costBasis: 6000,
          salvageValue: 0,
          bookMethod: "STRAIGHT_LINE",
          bookUsefulLifeMonths: 60,
          taxMethod: "SECTION_179",
          section179Amount: 6000,
          bonusDeprPct: 0,
          accumulatedBookDepr: 300,
          accumulatedTaxDepr: 6000,
          assetAccountId: 10,
          accumDeprAccountId: 11,
          deprExpenseAccountId: 12,
          status: "ACTIVE",
          disposalProceeds: 0,
          notes: "",
          createdAt: "2026-01-15",
        },
      ],
      summary: {
        totalCostBasis: 6000,
        accumulatedBookDepr: 300,
        accumulatedTaxDepr: 6000,
        netBookValue: 5700,
      },
    });
    mockedApi.getLoans.mockResolvedValue({
      loans: [
        {
          id: 1,
          loanNumber: "LOAN-0001",
          name: "Equipment Term Note",
          lenderName: "First Regional Bank",
          chartAccountId: 20,
          interestAccountId: 21,
          originalPrincipal: 12000,
          remainingPrincipal: 12000,
          annualInterestRateBps: 600,
          termMonths: 12,
          startDate: "2026-01-01",
          firstPaymentDate: "2026-02-01",
          monthlyPayment: 1032.8,
          status: "ACTIVE",
          notes: "",
          scheduleLines: [
            {
              id: 101,
              loanId: 1,
              paymentNumber: 1,
              dueDate: "2026-02-01",
              beginningBalance: 12000,
              paymentAmount: 1032.8,
              principalAmount: 972.8,
              interestAmount: 60,
              endingBalance: 11027.2,
              status: "SCHEDULED",
            },
          ],
          createdAt: "2026-01-01",
        },
      ],
    });
    mockedApi.postDueAccruals.mockResolvedValue({
      status: "success",
      throughDate: "2026-03-31",
      postedPeriods: 3,
      reversedEntries: 1,
      totalPosted: 300,
    });
    mockedApi.postMonthlyAssetDepreciation.mockResolvedValue({
      status: "success",
      throughDate: "2026-03-31",
      entriesPosted: 3,
      totalBookDepr: 300,
      totalTaxDepr: 6000,
    });
    mockedApi.recordLoanPayment.mockResolvedValue({
      status: "success",
      line: {
        id: 101,
        loanId: 1,
        paymentNumber: 1,
        dueDate: "2026-02-01",
        beginningBalance: 12000,
        paymentAmount: 1032.8,
        principalAmount: 972.8,
        interestAmount: 60,
        endingBalance: 11027.2,
        status: "PAID",
      },
    });
  });
it("renders Accruals waterfall, posts due accruals, runs monthly depreciation, and posts loan payments", async () => {
    const user = userEvent.setup();
    render(
      <ConfirmationProvider>
        <AccrualHubModal isOpen={true} onClose={vi.fn()} accounts={sampleAccounts} />
      </ConfirmationProvider>
    );

    expect(await screen.findByText("2026 Cyber Liability Insurance")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Post Due Accruals & Reversals/i }));
    await waitFor(() => expect(mockedApi.postDueAccruals).toHaveBeenCalledTimes(1));

    await user.click(screen.getByRole("button", { name: /Fixed Assets/i }));
    expect(await screen.findByText(/CNC Router/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Post Monthly Depreciation/i }));
    await waitFor(() => expect(mockedApi.postMonthlyAssetDepreciation).toHaveBeenCalledTimes(1));

    await user.click(screen.getByRole("button", { name: /Loans/i }));
    expect(await screen.findByText(/Equipment Term Note/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Schedule" }));
    await user.click(await screen.findByRole("button", { name: /Post Payment/i }));
    await user.click(await screen.findByRole("button", { name: /Confirm Payment/i }));
    await waitFor(() => expect(mockedApi.recordLoanPayment).toHaveBeenCalledWith(101, expect.any(Object)));
  })
})
