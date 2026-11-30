import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import VendorsCustomersModal from "@/components/VendorsCustomersModal";

import { ConfirmationProvider } from "@/components/ui/ConfirmDialog";
import type { 
 ChartAccount } from "@/types/models";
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

describe("VendorsCustomersModal", () => {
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
  })
})
