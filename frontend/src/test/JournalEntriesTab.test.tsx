import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import { JournalEntriesTab } from "@/components/JournalEntriesTab";
import { ConfirmationProvider } from "@/components/ui/ConfirmDialog";
import type { ChartAccount, JournalEntry } from "@/types/models";
import * as api from "@/services/api";

vi.mock("@/services/api", () => ({
  getJournalEntries: vi.fn(),
  getJournalEntry: vi.fn(),
  createManualJournalEntry: vi.fn(),
  updateManualJournalEntry: vi.fn(),
  voidManualJournalEntry: vi.fn(),
  reverseManualJournalEntry: vi.fn(),
  getRecordAuditHistory: vi.fn(),
}));

const mockedApi = vi.mocked(api);

const sampleAccounts: ChartAccount[] = [
  { id: 1, code: "1010", name: "Operating Checking", type: "ASSET", active: true } as ChartAccount,
  { id: 2, code: "1400", name: "Prepaid Expenses", type: "ASSET", active: true } as ChartAccount,
  { id: 3, code: "5080", name: "Insurance Expense", type: "EXPENSE", active: true } as ChartAccount,
  { id: 4, code: "3010", name: "Owner Equity", type: "EQUITY", active: true } as ChartAccount,
];

const sampleEntries: JournalEntry[] = [
  {
    id: 101,
    entryNumber: "JE-MAN-101",
    entryDate: "2026-06-15",
    sourceType: "MANUAL",
    memo: "Prepaid policy accrual",
    status: "POSTED",
    basisScope: "BOTH",
    isAdjusting: true,
    autoReverseDate: "2026-07-01",
    lines: [
      {
        id: 1,
        lineOrder: 1,
        chartAccountId: 3,
        chartAccount: sampleAccounts[2],
        debit: 250,
        credit: 0,
        description: "Insurance amortization",
        vendorOrClient: "Acme Insurer",
      },
      {
        id: 2,
        lineOrder: 2,
        chartAccountId: 2,
        chartAccount: sampleAccounts[1],
        debit: 0,
        credit: 250,
        description: "Reduce prepaid",
        vendorOrClient: "Acme Insurer",
      },
    ],
  },
  {
    id: 102,
    entryNumber: "JE-OB-102",
    entryDate: "2026-01-01",
    sourceType: "OPENING_BALANCE",
    memo: "Opening checking balance",
    status: "POSTED",
    basisScope: "BOTH",
    lines: [
      { id: 3, lineOrder: 1, chartAccountId: 1, chartAccount: sampleAccounts[0], debit: 5000, credit: 0 },
      { id: 4, lineOrder: 2, chartAccountId: 4, chartAccount: sampleAccounts[3], debit: 0, credit: 5000 },
    ],
  },
];

describe("JournalEntriesTab", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.getJournalEntries.mockResolvedValue(sampleEntries);
    mockedApi.createManualJournalEntry.mockResolvedValue({
      ...sampleEntries[0],
      id: 201,
      entryNumber: "JE-MAN-201",
    });
    mockedApi.updateManualJournalEntry.mockResolvedValue({ journalEntry: sampleEntries[0] });
    mockedApi.voidManualJournalEntry.mockResolvedValue({ status: "success", journalEntry: { ...sampleEntries[0], status: "VOIDED" } });
    mockedApi.reverseManualJournalEntry.mockResolvedValue({ status: "success", journalEntry: { ...sampleEntries[0], id: 202, entryNumber: "JE-REV-202" } });
  });

  it("lists journal entries, expands lines, enforces DR==CR, and supports create/edit/reverse/void", async () => {
    const user = userEvent.setup();
    const onUpdated = vi.fn();

    render(
      <ConfirmationProvider>
        <JournalEntriesTab
          accounts={sampleAccounts}
          booksClosedDate="2026-03-31"
          onUpdated={onUpdated}
        />
      </ConfirmationProvider>
    );

    expect(await screen.findByText("JE-MAN-101")).toBeInTheDocument();
    expect(screen.getByText("Adjusting")).toBeInTheDocument();
    expect(screen.getByText("Auto-Reverse 2026-07-01")).toBeInTheDocument();

    // Closed-period opening balance entry disables Edit/Reverse/Void
    const obRow = screen.getByText("JE-OB-102").closest("tr")!;
    expect(within(obRow).getByRole("button", { name: "Edit" })).toBeDisabled();
    expect(within(obRow).getByRole("button", { name: "Void" })).toBeDisabled();

    // Expand JE-MAN-101 lines
    const row101 = screen.getByText("JE-MAN-101").closest("tr")!;
    await user.click(within(row101).getByRole("button", { name: "Lines" }));
    expect(await screen.findByText("Insurance amortization")).toBeInTheDocument();

    // Open New Manual Journal Entry modal & verify DR != CR keeps Submit disabled
    await user.click(screen.getByRole("button", { name: "+ New Journal Entry" }));
    const createDlg = await screen.findByRole("dialog", { name: "New Manual Journal Entry" });
    await user.type(within(createDlg).getByLabelText("Journal Memo"), "Month-end accrual");
    await user.selectOptions(within(createDlg).getByLabelText("Account line 1"), "3");
    await user.type(within(createDlg).getByLabelText("Debit line 1"), "120.50");
    await user.selectOptions(within(createDlg).getByLabelText("Account line 2"), "2");
    await user.type(within(createDlg).getByLabelText("Credit line 2"), "100.00");

    const postBtn = within(createDlg).getByRole("button", { name: "Post Journal Entry" });
    expect(postBtn).toBeDisabled();
    expect(within(createDlg).getByText(/Out of balance/i)).toBeInTheDocument();

    // Balance it & enable Adjusting + Auto-Reverse Date
    const crInput = within(createDlg).getByLabelText("Credit line 2");
    await user.clear(crInput);
    await user.type(crInput, "120.50");
    expect(within(createDlg).getByText("Balanced ✓")).toBeInTheDocument();
    await user.click(within(createDlg).getByLabelText("Adjusting Entry"));
    await user.type(within(createDlg).getByLabelText("Auto-Reverse Date"), "2026-07-01");
    expect(postBtn).toBeEnabled();

    await user.click(postBtn);
    await waitFor(() =>
      expect(mockedApi.createManualJournalEntry).toHaveBeenCalledWith(
        expect.objectContaining({
          memo: "Month-end accrual",
          isAdjusting: true,
          autoReverseDate: "2026-07-01",
          lines: expect.arrayContaining([
            expect.objectContaining({ chartAccountId: 3, debit: 120.5, credit: 0 }),
            expect.objectContaining({ chartAccountId: 2, debit: 0, credit: 120.5 }),
          ]),
        })
      )
    );

    // Edit existing MANUAL entry
    const refreshedRow = (await screen.findByText("JE-MAN-101")).closest("tr")!;
    await user.click(within(refreshedRow).getByRole("button", { name: "Edit" }));
    const editDlg = await screen.findByRole("dialog", { name: /Edit Journal Entry JE-MAN-101/i });
    const memoEdit = within(editDlg).getByLabelText("Journal Memo");
    await user.clear(memoEdit);
    await user.type(memoEdit, "Updated policy accrual");
    await user.click(within(editDlg).getByRole("button", { name: "Save Changes" }));
    await waitFor(() =>
      expect(mockedApi.updateManualJournalEntry).toHaveBeenCalledWith(
        101,
        expect.objectContaining({ memo: "Updated policy accrual" })
      )
    );

    // Reverse entry
    const rowAfterEdit = (await screen.findByText("JE-MAN-101")).closest("tr")!;
    await user.click(within(rowAfterEdit).getByRole("button", { name: "Reverse" }));
    const revDlg = await screen.findByRole("dialog", { name: /Reverse JE-MAN-101/i });
    const revDateInput = within(revDlg).getByLabelText("Reversal Date");
    await user.clear(revDateInput);
    await user.type(revDateInput, "2026-07-01");
    await user.click(within(revDlg).getByRole("button", { name: "Confirm Reversal" }));
    await waitFor(() => expect(mockedApi.reverseManualJournalEntry).toHaveBeenCalledWith(101, "2026-07-01"));

    // Void entry via ConfirmDialog
    const rowAfterRev = (await screen.findByText("JE-MAN-101")).closest("tr")!;
    await user.click(within(rowAfterRev).getByRole("button", { name: "Void" }));
    const voidDlg = await screen.findByRole("dialog");
    await user.click(within(voidDlg).getByRole("button", { name: "Void Entry" }));
    await waitFor(() => expect(mockedApi.voidManualJournalEntry).toHaveBeenCalledWith(101));
    expect(onUpdated).toHaveBeenCalled();
  });
});
