import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";

import StatementReconcileModal from "@/components/StatementReconcileModal";
import { ConfirmationProvider } from "@/components/ui/ConfirmDialog";
import type { BankTransaction, ChartAccount } from "@/types/models";
import * as api from "@/services/api";

vi.mock("@/services/api", () => ({
  getVendors: vi.fn(),
  createVendor: vi.fn(),
  updateVendor: vi.fn(),
  deleteVendor: vi.fn(),
  getCustomers: vi.fn(),
  createCustomer: vi.fn(),
  updateCustomer: vi.fn(),
  deleteCustomer: vi.fn(),
  syncCounterpartiesFromHistory: vi.fn(),
  getCustomerRetainers: vi.fn(),
  createCustomerRetainer: vi.fn(),
  applyCustomerRetainerToInvoice: vi.fn(),
  voidCustomerRetainer: vi.fn(),
  getInvoices: vi.fn(),
  getUnpaidBills: vi.fn(),
  getBillPayments: vi.fn(),
  createBillPayment: vi.fn(),
  voidBillPayment: vi.fn(),
  createExpense: vi.fn(),
  getTransactions: vi.fn(),
  getReconciliationWorkspace: vi.fn(),
  saveStatementReconciliation: vi.fn(),
  reopenStatementReconciliation: vi.fn(),
  settleProcessorClearing: vi.fn(),
}));

const mockedApi = vi.mocked(api);

const sampleAccounts: ChartAccount[] = [
  { id: 1, code: "1010", name: "Operating Checking", type: "ASSET", subType: "BANK", active: true } as ChartAccount,
  { id: 2, code: "1090", name: "Payment Processor Clearing", type: "ASSET", subType: "CLEARING", active: true } as ChartAccount,
  { id: 3, code: "2020", name: "Corporate Visa", type: "LIABILITY", subType: "CREDIT_CARD", active: true } as ChartAccount,
];

describe("StatementReconcileModal", () => {
beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.getVendors.mockResolvedValue({
      vendors: [
        {
          id: 10,
          name: "CloudHost Inc",
          legalName: "CloudHost LLC",
          email: "billing@cloudhost.test",
          phone: "",
          address: "",
          defaultTerms: "Net 30",
          is1099Eligible: true,
          entityClassification: "LLC",
          w9Status: "ON_FILE",
          tinLast4: "4821",
          notes: "",
          active: true,
          openBalance: 250,
          createdAt: "2026-01-01",
          updatedAt: "2026-01-01",
        },
      ],
    });
    mockedApi.getCustomers.mockResolvedValue({
      customers: [
        {
          id: 20,
          name: "Acme Corp",
          email: "ap@acme.test",
          phone: "",
          billingAddress: "",
          defaultTerms: "Net 30",
          isTaxExempt: false,
          notes: "",
          active: true,
          openBalance: 800,
          retainerBalance: 500,
          createdAt: "2026-01-01",
          updatedAt: "2026-01-01",
        },
      ],
    });
    mockedApi.getCustomerRetainers.mockResolvedValue({ retainers: [] });
    mockedApi.getInvoices.mockResolvedValue({
      status: "success",
      invoices: [],
      summary: { totalInvoiced: 0, totalPaid: 0, totalUnpaid: 0, overdueCount: 0, invoiceCount: 0, statusCounts: {} },
    });
    mockedApi.syncCounterpartiesFromHistory.mockResolvedValue({
      createdVendors: 1,
      linkedExpenses: 2,
      createdCustomers: 1,
      linkedInvoices: 3,
    });
    mockedApi.createVendor.mockResolvedValue({
      vendor: {
        id: 11,
        name: "New Contractor",
        legalName: "",
        email: "",
        phone: "",
        address: "",
        defaultTerms: "Net 30",
        is1099Eligible: true,
        entityClassification: "INDIVIDUAL",
        w9Status: "MISSING",
        tinLast4: "",
        notes: "",
        active: true,
        openBalance: 0,
        createdAt: "2026-01-01",
        updatedAt: "2026-01-01",
      },
    });
  });
it("renders StatementReconcileModal, clears transactions to $0.00 difference, and settles clearing", async () => {
    const user = userEvent.setup();
    mockedApi.getReconciliationWorkspace.mockResolvedValue({
      account: sampleAccounts[0],
      beginningBalance: 0,
      transactions: [
        {
          id: 101,
          date: "2026-05-05",
          description: "Client Wire In",
          amount: 1200,
          clearedStatus: "UNRECONCILED",
        } as unknown as BankTransaction,
      ],
      history: [],
    });
    mockedApi.saveStatementReconciliation.mockResolvedValue({
      reconciliation: {
        id: 1,
        chartAccountId: 1,
        statementDate: "2026-05-31",
        beginningBalance: 0,
        endingBalance: 1200,
        clearedDeposits: 1200,
        clearedPayments: 0,
        computedEnding: 1200,
        difference: 0,
        reconciledCount: 1,
        unclearedCount: 0,
        status: "COMPLETED",
        notes: "",
        createdAt: "2026-05-31",
      },
    });
    mockedApi.settleProcessorClearing.mockResolvedValue({
      status: "success",
      bankTransaction: {} as unknown as BankTransaction,
    });

    render(
      <ConfirmationProvider>
        <StatementReconcileModal isOpen={true} onClose={vi.fn()} accounts={sampleAccounts} initialAccountId={1} />
      </ConfirmationProvider>
    );

    expect(await screen.findByText("Client Wire In")).toBeInTheDocument();
    const endInput = screen.getByLabelText(/Statement Ending Balance/i);
    await user.clear(endInput);
    await user.type(endInput, "1200");
    await user.click(screen.getByLabelText(/Clear transaction Client Wire In/i));

    const finishBtn = screen.getByRole("button", { name: /Finish Reconciliation/i });
    expect(finishBtn).toBeEnabled();
    await user.click(finishBtn);

    await waitFor(() =>
      expect(mockedApi.saveStatementReconciliation).toHaveBeenCalledWith(
        expect.objectContaining({
          chartAccountId: 1,
          endingBalance: 1200,
          clearedTransactionIds: [101],
          status: "COMPLETED",
        })
      )
    );

    await user.click(screen.getByRole("button", { name: /Clearing Payouts/i }));
    await user.type(screen.getByPlaceholderText("965.00"), "965");
    await user.click(screen.getByRole("button", { name: /Settle Clearing Balance/i }));

    await waitFor(() =>
      expect(mockedApi.settleProcessorClearing).toHaveBeenCalledWith(
        expect.objectContaining({
          sourceAccountId: 2,
          destinationAccountId: 1,
          netDepositAmount: 965,
        })
      )
    );
  })
})
