import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import VendorsCustomersModal from "@/components/VendorsCustomersModal";
import BillPaymentModal from "@/components/BillPaymentModal";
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

describe("Phase 2 Sub-Ledger Modals (Directory, Bill Pay, Statement Reconciliation)", () => {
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

  it("renders VendorsCustomersModal with 1099 badges, history sync, and vendor creation", async () => {
    const user = userEvent.setup();
    render(
      <ConfirmationProvider>
        <VendorsCustomersModal isOpen={true} onClose={vi.fn()} accounts={sampleAccounts} />
      </ConfirmationProvider>
    );

    expect(await screen.findByText("CloudHost Inc")).toBeInTheDocument();
    expect(screen.getByText("1099")).toBeInTheDocument();
    expect(screen.getByText("ON_FILE")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Sync from History/i }));
    await waitFor(() => expect(mockedApi.syncCounterpartiesFromHistory).toHaveBeenCalledTimes(1));

    await user.click(screen.getByRole("button", { name: "+ Add Vendor" }));
    await user.type(screen.getByPlaceholderText(/Vendor Name/i), "New Contractor");
    await user.click(screen.getByRole("button", { name: /Save Vendor/i }));
    await waitFor(() =>
      expect(mockedApi.createVendor).toHaveBeenCalledWith(expect.objectContaining({ name: "New Contractor" }))
    );

    await user.click(screen.getByRole("button", { name: /Customers/i }));
    expect(await screen.findByText("Acme Corp")).toBeInTheDocument();
  });

  it("renders BillPaymentModal, selects an unpaid bill, and submits payment run", async () => {
    const user = userEvent.setup();
    mockedApi.getUnpaidBills.mockResolvedValue({
      bills: [
        {
          id: 55,
          isManual: true,
          timestamp: "2026-03-01",
          vendor: "ServerPro",
          description: "Cluster Hosting",
          amount: 500,
          taxAmount: 0,
          balanceDue: 500,
          paymentStatus: "UNPAID",
          currencyCode: "USD",
          tender: "transfer",
          createdAt: "2026-03-01",
          updatedAt: "2026-03-01",
        },
      ],
    });
    mockedApi.getBillPayments.mockResolvedValue({ billPayments: [] });
    mockedApi.getVendors.mockResolvedValue({ vendors: [] });
    mockedApi.getTransactions.mockResolvedValue({ transactions: [], total: 0 });
    mockedApi.createBillPayment.mockResolvedValue({
      billPayment: {
        id: 1,
        paymentNumber: "BP-0001",
        vendorName: "ServerPro",
        paymentAccountId: 1,
        paidDate: "2026-03-10",
        totalPaid: 500,
        discountTaken: 0,
        paymentMethod: "ACH",
        notes: "",
        status: "POSTED",
        allocations: [],
        createdAt: "2026-03-10",
        updatedAt: "2026-03-10",
      },
    });

    render(
      <ConfirmationProvider>
        <BillPaymentModal isOpen={true} onClose={vi.fn()} accounts={sampleAccounts} />
      </ConfirmationProvider>
    );

    expect(await screen.findByText("ServerPro")).toBeInTheDocument();
    await user.click(screen.getByLabelText(/Select bill ServerPro/i));
    await user.click(screen.getByRole("button", { name: /Record Bill Payment/i }));

    await waitFor(() =>
      expect(mockedApi.createBillPayment).toHaveBeenCalledWith(
        expect.objectContaining({
          paymentAccountId: 1,
          allocations: [expect.objectContaining({ expenseId: 55, amountApplied: 500 })],
        })
      )
    );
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
  });

  it("supports + New Bill creation, $0.00 vendor credit offset, and void confirmation in BillPaymentModal", async () => {
    const user = userEvent.setup();
    mockedApi.getTransactions.mockResolvedValue({
      transactions: [],
      total: 0,
    });
    mockedApi.createExpense.mockResolvedValue({
      id: 99,
      isManual: true,
      timestamp: "2026-04-01",
      vendor: "Acme Supply",
      description: "Bill #402",
      amount: 100,
      taxAmount: 0,
      balanceDue: 100,
      paymentStatus: "UNPAID",
      currencyCode: "USD",
      tender: "other",
      createdAt: "2026-04-01",
      updatedAt: "2026-04-01",
    });
    mockedApi.getUnpaidBills.mockResolvedValue({
      bills: [
        {
          id: 71,
          isManual: true,
          timestamp: "2026-04-01",
          vendor: "Acme Supply",
          description: "Bill #401",
          amount: 100,
          taxAmount: 0,
          balanceDue: 100,
          paymentStatus: "UNPAID",
          currencyCode: "USD",
          tender: "other",
          createdAt: "2026-04-01",
          updatedAt: "2026-04-01",
        },
        {
          id: 72,
          isManual: true,
          timestamp: "2026-04-02",
          vendor: "Acme Supply Credit",
          description: "Credit memo",
          amount: 100,
          taxAmount: 0,
          balanceDue: 100,
          isRefund: true,
          paymentStatus: "UNPAID",
          currencyCode: "USD",
          tender: "other",
          createdAt: "2026-04-02",
          updatedAt: "2026-04-02",
        },
      ],
    });
    mockedApi.getBillPayments.mockResolvedValue({
      billPayments: [
        {
          id: 10,
          paymentNumber: "BP-0010",
          vendorName: "Acme Supply",
          paymentAccountId: 1,
          paidDate: "2026-04-05",
          totalPaid: 100,
          discountTaken: 0,
          paymentMethod: "ACH",
          notes: "",
          status: "POSTED",
          allocations: [],
          createdAt: "2026-04-05",
          updatedAt: "2026-04-05",
        },
      ],
    });
    mockedApi.createBillPayment.mockResolvedValue({
      billPayment: {
        id: 11,
        paymentNumber: "BP-0011",
        vendorName: "Acme Supply",
        paymentAccountId: 1,
        paidDate: "2026-04-06",
        totalPaid: 0,
        discountTaken: 0,
        paymentMethod: "ACH",
        notes: "",
        status: "POSTED",
        allocations: [],
        createdAt: "2026-04-06",
        updatedAt: "2026-04-06",
      },
    });
    mockedApi.voidBillPayment.mockResolvedValue({
      billPayment: {
        id: 10,
        paymentNumber: "BP-0010",
        vendorName: "Acme Supply",
        paymentAccountId: 1,
        paidDate: "2026-04-05",
        totalPaid: 100,
        discountTaken: 0,
        paymentMethod: "ACH",
        notes: "",
        status: "VOIDED",
        allocations: [],
        createdAt: "2026-04-05",
        updatedAt: "2026-04-05",
      },
    });

    render(
      <ConfirmationProvider>
        <BillPaymentModal isOpen={true} onClose={vi.fn()} accounts={sampleAccounts} />
      </ConfirmationProvider>
    );

    // 1. Create a new unpaid bill directly from Bills tab
    await user.click(await screen.findByRole("button", { name: "+ New Bill" }));
    await user.type(screen.getByLabelText("Vendor name"), "Acme Supply");
    await user.type(screen.getByLabelText("Bill amount"), "100");
    await user.click(screen.getByRole("button", { name: "Save Bill" }));
    await waitFor(() =>
      expect(mockedApi.createExpense).toHaveBeenCalledWith(
        expect.objectContaining({
          vendor: "Acme Supply",
          amount: 100,
          paymentStatus: "UNPAID",
        })
      )
    );

    // 2. Apply $100 credit against $100 bill -> $0.00 net payment enabled
    await user.click(screen.getByLabelText("Select bill Acme Supply"));
    await user.click(screen.getByLabelText("Select bill Acme Supply Credit"));
    const applyBtn = screen.getByRole("button", { name: "Apply Credit ($0.00)" });
    expect(applyBtn).toBeEnabled();
    await user.click(applyBtn);
    await waitFor(() => expect(mockedApi.createBillPayment).toHaveBeenCalled());

    // 3. Voiding requires confirmation dialog
    await user.click(screen.getByRole("tab", { name: /Payment History/i }));
    await user.click(await screen.findByRole("button", { name: "Void" }));
    expect(await screen.findByRole("dialog", { name: /Void BP-0010/i })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Void Payment" }));
    await waitFor(() => expect(mockedApi.voidBillPayment).toHaveBeenCalledWith(10));
  });
});
