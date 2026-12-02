import { useMemo, useState } from "react";
import type {
  ChartAccount,
  CreateExpenseInput,
  CreateInvoiceInput,
  CreateTransactionInput,
  InvoiceLineItem,
} from "../../types/models";
import {
  ApiError,
  createExpense,
  createInvoice,
  createManualJournalEntry,
  createTransaction,
  uploadReceiptToExpense,
} from "../../services/api";
import CreateExpenseForm, { type ManualExpenseFormState } from "../CreateExpenseForm";
import CreateTransactionForm, { type ManualTransactionFormState } from "../CreateTransactionForm";
import { Modal } from "../ui/Modal";
import { Button } from "../ui/Button";
import { Input } from "../ui/Input";
import { MoneyInput } from "../ui/MoneyInput";
import { Select } from "../ui/Select";
import { useConfirm } from "../ui/confirmContext";
import { calculateDueDateFromTerms, toLocalISODate } from "../../utils/dateUtils";
import { formatCurrency, toCents } from "../../utils/formatCurrency";
import { normalizeInvoiceNumber } from "../../utils/invoiceNumber";
import { getGroupedAccounts } from "../../utils/accountHierarchy";

export type CreateRecordType = "expense" | "transaction" | "invoice" | "bill" | "journal";

function getErrorMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    const apiErrMsg = err.data?.error;
    if (typeof apiErrMsg === "string" && apiErrMsg) return apiErrMsg;
    return err.message || fallback;
  }
  if (err instanceof Error && err.message) return err.message;
  return fallback;
}

interface EventCreateModalProps {
  isOpen: boolean;
  initialType: CreateRecordType;
  accounts: ChartAccount[];
  activeAccountId: number | null;
  onClose: () => void;
  onCreated: (message: string) => void;
}

export function EventCreateModal(props: EventCreateModalProps) {
  if (!props.isOpen) return null;
  return <EventCreateModalBody key={props.initialType} {...props} />;
}

function EventCreateModalBody({
  initialType,
  accounts,
  activeAccountId,
  onClose,
  onCreated,
}: EventCreateModalProps) {
  const { alert } = useConfirm();
  const todayIso = useMemo(() => toLocalISODate(new Date()), []);

  const defaultBankId = useMemo(() => {
    if (activeAccountId) {
      const acc = accounts.find((a) => a.id === activeAccountId);
      if (acc && (acc.type === "ASSET" || acc.type === "LIABILITY")) return acc.id;
    }
    return accounts.find((a) => a.code === "1010" && a.active)?.id;
  }, [accounts, activeAccountId]);

  const [recordType, setRecordType] = useState<CreateRecordType>(initialType);
  const [isSaving, setIsSaving] = useState(false);

  // 1. Expense state (real CreateExpenseForm)
  const [expenseForm, setExpenseForm] = useState<ManualExpenseFormState>({
    timestamp: todayIso,
    date: todayIso,
    tender: "CARD",
  });

  // 2. Bank Transaction state (real CreateTransactionForm)
  const [txForm, setTxForm] = useState<ManualTransactionFormState>({
    date: todayIso,
    transactionType: "DEBIT",
    chartAccountId: defaultBankId,
  });

  // 3. Client Invoice state (real createInvoice)
  const [invClientName, setInvClientName] = useState("");
  const [invClientEmail, setInvClientEmail] = useState("");
  const [invNumber, setInvNumber] = useState("");
  const [invIssueDate, setInvIssueDate] = useState(todayIso);
  const [invTerms, setInvTerms] = useState("Net 30");
  const [invDueDate, setInvDueDate] = useState(() => calculateDueDateFromTerms(todayIso, "Net 30"));
  const [invStatus, setInvStatus] = useState<"DRAFT" | "SENT">("SENT");
  const [invTaxRate, setInvTaxRate] = useState("0");
  const [invCategoryId, setInvCategoryId] = useState<string>(() => {
    const rev = accounts.find((a) => a.type === "REVENUE" && a.active);
    return rev ? String(rev.id) : "";
  });
  const [invNotes, setInvNotes] = useState("");
  const [invLines, setInvLines] = useState<InvoiceLineItem[]>([
    { description: "", quantity: 1, unitPrice: 0, amount: 0, isTaxable: true },
  ]);

  // 4. Vendor Bill (Unpaid A/P Expense)
  const [billVendor, setBillVendor] = useState("");
  const [billDescription, setBillDescription] = useState("");
  const [billDate, setBillDate] = useState(todayIso);
  const [billDueDate, setBillDueDate] = useState(() => calculateDueDateFromTerms(todayIso, "Net 30"));
  const [billAmount, setBillAmount] = useState<number | undefined>(undefined);
  const [billAccountId, setBillAccountId] = useState<string>("");
  const [billNotes, setBillNotes] = useState("");

  // 5. Manual Journal Entry (Balanced DR = CR)
  const [jeDate, setJeDate] = useState(todayIso);
  const [jeDescription, setJeDescription] = useState("");
  const [jeBasisScope, setJeBasisScope] = useState<"BOTH" | "ACCRUAL_ONLY" | "CASH_ONLY">("BOTH");
  const [jeIsAdjusting, setJeIsAdjusting] = useState(false);
  const [jeAutoReverseDate, setJeAutoReverseDate] = useState("");
  const [jeLines, setJeLines] = useState<
    Array<{ chartAccountId: string; debit: string; credit: string; description: string; vendorOrClient: string }>
  >([
    { chartAccountId: "", debit: "", credit: "", description: "", vendorOrClient: "" },
    { chartAccountId: "", debit: "", credit: "", description: "", vendorOrClient: "" },
  ]);

  const revenueGroups = useMemo(() => getGroupedAccounts(accounts, ["REVENUE"]), [accounts]);
  const expenseGroups = useMemo(() => getGroupedAccounts(accounts, ["EXPENSE", "ASSET"]), [accounts]);
  const allAccountGroups = useMemo(
    () => getGroupedAccounts(accounts, ["ASSET", "LIABILITY", "EQUITY", "REVENUE", "EXPENSE"]),
    [accounts]
  );

  const jeTotals = useMemo(() => {
    const drCents = jeLines.reduce((sum, l) => sum + toCents(Number(l.debit) || 0), 0);
    const crCents = jeLines.reduce((sum, l) => sum + toCents(Number(l.credit) || 0), 0);
    return { dr: drCents / 100, cr: crCents / 100, balanced: drCents > 0 && drCents === crCents };
  }, [jeLines]);

  const invSubtotal = useMemo(
    () => invLines.reduce((sum, li) => sum + (Number(li.amount) || 0), 0),
    [invLines]
  );

  const handleSave = async () => {
    setIsSaving(true);
    try {
      if (recordType === "expense") {
        const amt = Number(expenseForm.amount);
        if (!amt || Number.isNaN(amt) || amt === 0) {
          await alert({ title: "Invalid Amount", message: "Please enter a valid expense amount." });
          return;
        }
        const dateField = expenseForm.timestamp || expenseForm.date;
        if (!dateField) {
          await alert({ title: "Missing Date", message: "Please select a date." });
          return;
        }
        const payload: CreateExpenseInput = {
          vendor: expenseForm.vendor || "Unknown Vendor",
          description: expenseForm.description || "Expense",
          amount: amt,
          taxAmount: expenseForm.taxAmount ? Number(expenseForm.taxAmount) : undefined,
          currencyCode: expenseForm.currencyCode || undefined,
          paymentStatus: expenseForm.paymentStatus || undefined,
          dueDate: expenseForm.dueDate || undefined,
          recordType: expenseForm.recordType || undefined,
          billNumber: expenseForm.billNumber || undefined,
          referenceNumber: expenseForm.referenceNumber || undefined,
          ledgerStatus: expenseForm.ledgerStatus || undefined,
          timestamp: new Date(dateField).toISOString(),
          tender: expenseForm.tender || "CARD",
          chartAccountId: expenseForm.chartAccountId ? Number(expenseForm.chartAccountId) : undefined,
          lineItems: expenseForm.lineItems && expenseForm.lineItems.length > 0 ? expenseForm.lineItems : undefined,
          notes: expenseForm.notes,
        };
        const created = await createExpense(payload);
        if (expenseForm.receiptFile && created?.id) {
          try {
            await uploadReceiptToExpense(created.id, expenseForm.receiptFile);
          } catch (uploadErr) {
            console.error("Failed to attach receipt to new expense:", uploadErr);
          }
        }
        onCreated(`Expense created: ${payload.vendor} (${formatCurrency(amt)})`);
        onClose();
        return;
      }

      if (recordType === "transaction") {
        let amt = Number(txForm.amount);
        if (!amt || Number.isNaN(amt) || amt === 0) {
          await alert({ title: "Invalid Amount", message: "Please enter a valid amount." });
          return;
        }
        if (!txForm.date) {
          await alert({ title: "Missing Date", message: "Please select a date." });
          return;
        }
        if (!txForm.chartAccountId) {
          await alert({
            title: "Missing Bank Account",
            message: "Please select a Bank or Credit Card account for this transaction.",
          });
          return;
        }
        const out = txForm.transactionType === "DEBIT" || txForm.transactionType === "PAYMENT";
        if (out && amt > 0) amt = -amt;
        else if (!out && amt < 0) amt = Math.abs(amt);

        const payload: CreateTransactionInput = {
          description: txForm.description || "Manual Transaction",
          amount: amt,
          date: new Date(txForm.date).toISOString(),
          transactionType: txForm.transactionType || "DEBIT",
          chartAccountId: Number(txForm.chartAccountId),
          categoryAccountId: txForm.categoryAccountId ? Number(txForm.categoryAccountId) : undefined,
          notes: txForm.notes,
        };
        await createTransaction(payload);
        onCreated(`Bank transaction created: ${payload.description} (${formatCurrency(amt)})`);
        onClose();
        return;
      }

      if (recordType === "invoice") {
        if (!invClientName.trim()) {
          await alert({ title: "Missing Client", message: "Please enter a client name for the invoice." });
          return;
        }
        let normalizedInvNum: string | undefined;
        if (invNumber.trim()) {
          const norm = normalizeInvoiceNumber(invNumber);
          if (norm.error) {
            await alert({ title: "Invalid Invoice Number", message: norm.error });
            return;
          }
          normalizedInvNum = norm.value;
          setInvNumber(norm.value);
        }
        const validLines = invLines
          .filter((li) => li.description.trim() || Number(li.amount) > 0)
          .map((li, idx) => ({
            ...li,
            lineOrder: idx + 1,
            description: li.description.trim() || "Services",
            quantity: Number(li.quantity) || 1,
            unitPrice: Number(li.unitPrice) || Number(li.amount) || 0,
            amount: Number(li.amount) || (Number(li.quantity) || 1) * (Number(li.unitPrice) || 0),
          }));
        if (validLines.length === 0 || validLines.every((l) => l.amount <= 0)) {
          await alert({ title: "Invalid Line Items", message: "Add at least one invoice line with an amount > $0." });
          return;
        }
        const payload: CreateInvoiceInput = {
          invoiceNumber: normalizedInvNum,
          clientName: invClientName.trim(),
          clientEmail: invClientEmail.trim() || undefined,
          issueDate: invIssueDate,
          dueDate: invDueDate,
          paymentTerms: invTerms,
          status: invStatus,
          taxRate: Number(invTaxRate) || 0,
          categoryAccountId: invCategoryId ? Number(invCategoryId) : undefined,
          notes: invNotes.trim() || undefined,
          items: validLines,
        };
        const res = await createInvoice(payload);
        onCreated(`Invoice ${res.invoice?.invoiceNumber || ""} created for ${payload.clientName}`);
        onClose();
        return;
      }

      if (recordType === "bill") {
        const amt = Number(billAmount);
        if (!billVendor.trim()) {
          await alert({ title: "Missing Vendor", message: "Please enter the vendor name." });
          return;
        }
        if (!amt || Number.isNaN(amt) || amt <= 0) {
          await alert({ title: "Invalid Amount", message: "Please enter a positive bill amount." });
          return;
        }
        const payload: CreateExpenseInput = {
          vendor: billVendor.trim(),
          description: billDescription.trim() || `Vendor Bill — ${billVendor.trim()}`,
          amount: amt,
          timestamp: new Date(billDate).toISOString(),
          dueDate: billDueDate,
          paymentStatus: "UNPAID",
          tender: "TRANSFER",
          chartAccountId: billAccountId ? Number(billAccountId) : undefined,
          notes: billNotes.trim() || undefined,
        };
        await createExpense(payload);
        onCreated(`Unpaid vendor bill created for ${payload.vendor} (${formatCurrency(amt)})`);
        onClose();
        return;
      }

      if (recordType === "journal") {
        if (!jeDescription.trim()) {
          await alert({ title: "Missing Memo", message: "Please enter a description for the journal entry." });
          return;
        }
        if (!jeTotals.balanced) {
          await alert({
            title: "Out of Balance",
            message: `Debits (${formatCurrency(jeTotals.dr)}) must equal Credits (${formatCurrency(jeTotals.cr)}) and be greater than $0.`,
          });
          return;
        }
        const mappedLines = jeLines
          .filter((l) => l.chartAccountId && (Number(l.debit) > 0 || Number(l.credit) > 0))
          .map((l) => ({
            chartAccountId: Number(l.chartAccountId),
            debit: Number(l.debit) || 0,
            credit: Number(l.credit) || 0,
            description: l.description.trim() || undefined,
            vendorOrClient: l.vendorOrClient.trim() || undefined,
          }));
        if (mappedLines.length < 2) {
          await alert({ title: "Incomplete Entry", message: "Select accounts for at least 2 balanced journal lines." });
          return;
        }
        await createManualJournalEntry({
          entryDate: jeDate,
          memo: jeDescription.trim(),
          basisScope: jeBasisScope,
          isAdjusting: jeIsAdjusting,
          autoReverseDate: jeAutoReverseDate || undefined,
          lines: mappedLines,
        });
        onCreated(`Manual journal entry posted (${formatCurrency(jeTotals.dr)})`);
        onClose();
      }
    } catch (err) {
      await alert({
        title: "Save Failed",
        message: getErrorMessage(err, "Failed to save record."),
        variant: "danger",
      });
    } finally {
      setIsSaving(false);
    }
  };

  const tabs: { id: CreateRecordType; label: string }[] = [
    { id: "expense", label: "Expense" },
    { id: "transaction", label: "Bank Txn" },
    { id: "invoice", label: "Invoice" },
    { id: "bill", label: "Vendor Bill" },
    { id: "journal", label: "Journal Entry" },
  ];

  const submitLabel =
    recordType === "expense"
      ? "Create Expense"
      : recordType === "transaction"
      ? "Create Transaction"
      : recordType === "invoice"
      ? "Create Invoice"
      : recordType === "bill"
      ? "Record Vendor Bill"
      : "Post Journal Entry";

  return (
    <Modal
      isOpen
      onClose={onClose}
      title="Create New Record"
      maxWidth="2xl"
      footer={
        <div className="flex flex-wrap items-center justify-between gap-2 sm:gap-3 w-full">
          <span className="text-[11px] text-zinc-500">
            {recordType === "journal"
              ? jeTotals.balanced
                ? `Balanced · DR ${formatCurrency(jeTotals.dr)} = CR ${formatCurrency(jeTotals.cr)}`
                : `DR ${formatCurrency(jeTotals.dr)} / CR ${formatCurrency(jeTotals.cr)}`
              : recordType === "bill"
              ? "Posts as Unpaid A/P bill ready for Pay Bills"
              : "Posts directly to your live double-entry ledger"}
          </span>
          <div className="flex items-center gap-2">
            <Button variant="ghost" size="sm" onClick={onClose}>
              Cancel
            </Button>
            <Button variant="primary" size="sm" onClick={handleSave} isLoading={isSaving}>
              {submitLabel}
            </Button>
          </div>
        </div>
      }
    >
      <div className="space-y-4">
        {/* 5-Type Switcher */}
        <div className="grid grid-cols-2 sm:grid-cols-5 gap-1 p-1 rounded-xl bg-black/60 border border-white/10">
          {tabs.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setRecordType(t.id)}
              className={`py-1.5 px-2.5 rounded-lg text-xs font-medium whitespace-nowrap transition-colors cursor-pointer ${
                recordType === t.id
                  ? "bg-emerald-500/20 text-emerald-300 border border-emerald-500/35"
                  : "text-zinc-400 hover:text-white border border-transparent"
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>

        {/* 1. REAL EXPENSE FORM */}
        {recordType === "expense" && (
          <CreateExpenseForm form={expenseForm} setForm={setExpenseForm} accounts={accounts} />
        )}

        {/* 2. REAL TRANSACTION FORM */}
        {recordType === "transaction" && (
          <CreateTransactionForm
            form={txForm}
            setForm={setTxForm}
            accounts={accounts}
            defaultBankAccountId={defaultBankId}
          />
        )}

        {/* 3. REAL CLIENT INVOICE FORM */}
        {recordType === "invoice" && (
          <div className="space-y-4 text-xs">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Input
                label="Client Name (Required)"
                placeholder="e.g. Acme Industrial Corp"
                value={invClientName}
                onChange={(e) => setInvClientName(e.target.value)}
              />
              <Input
                label="Client Email"
                type="email"
                placeholder="billing@client.com"
                value={invClientEmail}
                onChange={(e) => setInvClientEmail(e.target.value)}
              />
            </div>

            <div className="grid grid-cols-1 min-[360px]:grid-cols-2 sm:grid-cols-4 gap-3">
              <Input
                label="Invoice # (Auto if blank)"
                placeholder="INV-2026-001"
                value={invNumber}
                onChange={(e) => setInvNumber(e.target.value)}
                onBlur={() => {
                  if (!invNumber.trim()) return;
                  const norm = normalizeInvoiceNumber(invNumber);
                  if (!norm.error && norm.value) {
                    setInvNumber(norm.value);
                  }
                }}
              />
              <Input
                label="Issue Date"
                type="date"
                value={invIssueDate}
                onChange={(e) => {
                  setInvIssueDate(e.target.value);
                  setInvDueDate(calculateDueDateFromTerms(e.target.value, invTerms));
                }}
              />
              <Select
                label="Payment Terms"
                value={invTerms}
                onChange={(e) => {
                  setInvTerms(e.target.value);
                  setInvDueDate(calculateDueDateFromTerms(invIssueDate, e.target.value));
                }}
              >
                <option value="Due on Receipt">Due on Receipt</option>
                <option value="Net 15">Net 15</option>
                <option value="Net 30">Net 30</option>
                <option value="Net 45">Net 45</option>
                <option value="Net 60">Net 60</option>
              </Select>
              <Input
                label="Due Date"
                type="date"
                value={invDueDate}
                onChange={(e) => setInvDueDate(e.target.value)}
              />
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <Select
                label="Revenue Category"
                value={invCategoryId}
                onChange={(e) => setInvCategoryId(e.target.value)}
              >
                <option value="">Default Revenue Account</option>
                {revenueGroups.map((g) => (
                  <optgroup key={g.subClassId} label={g.label}>
                    {g.options.map((opt) => (
                      <option key={opt.account.id} value={opt.account.id}>
                        {opt.displayName}
                      </option>
                    ))}
                  </optgroup>
                ))}
              </Select>
              <Select
                label="Initial Status"
                value={invStatus}
                onChange={(e) => setInvStatus(e.target.value as "DRAFT" | "SENT")}
              >
                <option value="SENT">Sent (Open A/R)</option>
                <option value="DRAFT">Draft</option>
              </Select>
              <Input
                label="Sales Tax Rate (%)"
                type="number"
                step="0.01"
                min="0"
                value={invTaxRate}
                onChange={(e) => setInvTaxRate(e.target.value)}
              />
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
                  Line Items
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setInvLines((prev) => [
                      ...prev,
                      { description: "", quantity: 1, unitPrice: 0, amount: 0, isTaxable: true },
                    ])
                  }
                  className="text-xs text-emerald-400 hover:text-emerald-300 cursor-pointer"
                >
                  + Add Line
                </button>
              </div>
              <div className="space-y-2">
                {invLines.map((li, idx) => (
                  <div key={idx} className="grid grid-cols-2 sm:grid-cols-12 gap-2 items-center">
                    <input
                      type="text"
                      placeholder="Service or product description"
                      value={li.description}
                      onChange={(e) =>
                        setInvLines((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, description: e.target.value } : row))
                        )
                      }
                      className="col-span-2 sm:col-span-6 bg-black border border-white/12 rounded-lg px-2.5 py-2 text-xs text-white focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <input
                      type="number"
                      min="0"
                      step="any"
                      placeholder="Qty"
                      value={li.quantity}
                      onChange={(e) => {
                        const qty = Number(e.target.value) || 0;
                        setInvLines((prev) =>
                          prev.map((row, i) =>
                            i === idx ? { ...row, quantity: qty, amount: Number((qty * row.unitPrice).toFixed(2)) } : row
                          )
                        );
                      }}
                      className="col-span-1 sm:col-span-2 bg-black border border-white/12 rounded-lg px-2 py-2 font-mono text-xs text-white focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <input
                      type="number"
                      min="0"
                      step="0.01"
                      placeholder="Rate"
                      value={li.unitPrice || ""}
                      onChange={(e) => {
                        const rate = Number(e.target.value) || 0;
                        setInvLines((prev) =>
                          prev.map((row, i) =>
                            i === idx ? { ...row, unitPrice: rate, amount: Number((row.quantity * rate).toFixed(2)) } : row
                          )
                        );
                      }}
                      className="col-span-1 sm:col-span-3 bg-black border border-white/12 rounded-lg px-2 py-2 font-mono text-xs text-white focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <button
                      type="button"
                      disabled={invLines.length === 1}
                      onClick={() => setInvLines((prev) => prev.filter((_, i) => i !== idx))}
                      className="col-span-2 sm:col-span-1 justify-self-end sm:justify-self-auto text-zinc-500 hover:text-rose-400 disabled:opacity-30 cursor-pointer text-center"
                      aria-label="Remove line"
                    >
                      ✕
                    </button>
                  </div>
                ))}
              </div>
              <div className="flex justify-end font-mono text-xs text-zinc-300 pt-1">
                Subtotal: <span className="ml-2 font-semibold text-white">{formatCurrency(invSubtotal)}</span>
              </div>
            </div>

            <Input
              label="Notes"
              placeholder="Payment instructions or scope notes…"
              value={invNotes}
              onChange={(e) => setInvNotes(e.target.value)}
            />
          </div>
        )}

        {/* 4. REAL VENDOR BILL (UNPAID A/P) FORM */}
        {recordType === "bill" && (
          <div className="space-y-4 text-xs">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Input
                label="Vendor Name (Required)"
                placeholder="e.g. Cooley LLP Legal Counsel"
                value={billVendor}
                onChange={(e) => setBillVendor(e.target.value)}
              />
              <MoneyInput label="Bill Amount (Required)" value={billAmount} onChange={setBillAmount} />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Input
                label="Bill Date"
                type="date"
                value={billDate}
                onChange={(e) => setBillDate(e.target.value)}
              />
              <Input
                label="Due Date"
                type="date"
                value={billDueDate}
                onChange={(e) => setBillDueDate(e.target.value)}
              />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Input
                label="Description / Bill Reference"
                placeholder="e.g. BILL-2026-88 Legal Retainer"
                value={billDescription}
                onChange={(e) => setBillDescription(e.target.value)}
              />
              <Select
                searchable
                label="Expense / Asset Category"
                value={billAccountId}
                onChange={(e) => setBillAccountId(e.target.value)}
              >
                <option value="">Select category…</option>
                {expenseGroups.map((g) => (
                  <optgroup key={g.subClassId} label={g.label}>
                    {g.options.map((opt) => (
                      <option key={opt.account.id} value={opt.account.id}>
                        {opt.displayName}
                      </option>
                    ))}
                  </optgroup>
                ))}
              </Select>
            </div>
            <Input
              label="Notes"
              placeholder="Optional payment memo or 1099 reference…"
              value={billNotes}
              onChange={(e) => setBillNotes(e.target.value)}
            />
          </div>
        )}

        {/* 5. REAL MANUAL JOURNAL ENTRY (DR = CR) */}
        {recordType === "journal" && (
          <div className="space-y-4 text-xs">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <Input
                label="Entry Date"
                type="date"
                value={jeDate}
                onChange={(e) => setJeDate(e.target.value)}
              />
              <div className="sm:col-span-2">
                <Input
                  label="Journal Memo / Description (Required)"
                  placeholder="e.g. Month-end prepaid insurance adjustment"
                  value={jeDescription}
                  onChange={(e) => setJeDescription(e.target.value)}
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 items-end">
              <Select
                label="Accounting Basis Scope"
                value={jeBasisScope}
                onChange={(e) => setJeBasisScope(e.target.value as typeof jeBasisScope)}
              >
                <option value="BOTH">Both Accrual &amp; Cash Basis</option>
                <option value="ACCRUAL_ONLY">Accrual Basis Only</option>
                <option value="CASH_ONLY">Cash Basis Only</option>
              </Select>
              <Input
                label="Auto-Reverse Date (Optional)"
                type="date"
                value={jeAutoReverseDate}
                onChange={(e) => setJeAutoReverseDate(e.target.value)}
              />
              <label className="flex items-center gap-2 px-3 py-2.5 rounded-lg bg-white/[0.03] border border-white/10 text-zinc-200 cursor-pointer">
                <input
                  type="checkbox"
                  checked={jeIsAdjusting}
                  onChange={(e) => setJeIsAdjusting(e.target.checked)}
                  className="accent-emerald-500"
                />
                <span>Adjusting Entry</span>
              </label>
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
                  Journal Lines (Debits must equal Credits)
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setJeLines((prev) => [
                      ...prev,
                      { chartAccountId: "", debit: "", credit: "", description: "", vendorOrClient: "" },
                    ])
                  }
                  className="text-xs text-emerald-400 hover:text-emerald-300 cursor-pointer"
                >
                  + Add Line
                </button>
              </div>
              <div className="space-y-2">
                {jeLines.map((line, idx) => (
                  <div key={idx} className="grid grid-cols-2 sm:grid-cols-12 gap-2 items-center p-2 rounded-lg bg-white/[0.02] border border-white/[0.06]">
                    <select
                      aria-label={`Journal account line ${idx + 1}`}
                      value={line.chartAccountId}
                      onChange={(e) =>
                        setJeLines((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, chartAccountId: e.target.value } : row))
                        )
                      }
                      className="col-span-2 sm:col-span-5 bg-black border border-white/12 rounded-lg px-2 py-2 text-xs text-white focus:outline-none focus:border-emerald-500 min-w-0"
                    >
                      <option value="">Select GL account…</option>
                      {allAccountGroups.map((g) => (
                        <optgroup key={g.subClassId} label={g.label}>
                          {g.options.map((opt) => (
                            <option key={opt.account.id} value={opt.account.id}>
                              {opt.displayName}
                            </option>
                          ))}
                        </optgroup>
                      ))}
                    </select>
                    <input
                      type="number"
                      step="0.01"
                      min="0"
                      placeholder="Debit"
                      value={line.debit}
                      onChange={(e) =>
                        setJeLines((prev) =>
                          prev.map((row, i) =>
                            i === idx ? { ...row, debit: e.target.value, credit: e.target.value ? "" : row.credit } : row
                          )
                        )
                      }
                      className="col-span-1 sm:col-span-3 bg-black border border-white/12 rounded-lg px-2 py-2 font-mono text-xs text-emerald-300 focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <input
                      type="number"
                      step="0.01"
                      min="0"
                      placeholder="Credit"
                      value={line.credit}
                      onChange={(e) =>
                        setJeLines((prev) =>
                          prev.map((row, i) =>
                            i === idx ? { ...row, credit: e.target.value, debit: e.target.value ? "" : row.debit } : row
                          )
                        )
                      }
                      className="col-span-1 sm:col-span-3 bg-black border border-white/12 rounded-lg px-2 py-2 font-mono text-xs text-cyan-300 focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <button
                      type="button"
                      disabled={jeLines.length <= 2}
                      onClick={() => setJeLines((prev) => prev.filter((_, i) => i !== idx))}
                      className="col-span-2 sm:col-span-1 justify-self-end sm:justify-self-auto text-zinc-500 hover:text-rose-400 disabled:opacity-30 cursor-pointer text-center"
                      aria-label="Remove journal line"
                    >
                      ✕
                    </button>
                    <input
                      type="text"
                      placeholder="Line memo / description"
                      value={line.description}
                      onChange={(e) =>
                        setJeLines((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, description: e.target.value } : row))
                        )
                      }
                      className="col-span-2 sm:col-span-6 bg-black border border-white/10 rounded-lg px-2 py-1.5 text-[11px] text-zinc-200 focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <input
                      type="text"
                      placeholder="Payee / Vendor / Client"
                      aria-label={`Payee / Vendor / Client line ${idx + 1}`}
                      value={line.vendorOrClient}
                      onChange={(e) =>
                        setJeLines((prev) =>
                          prev.map((row, i) => (i === idx ? { ...row, vendorOrClient: e.target.value } : row))
                        )
                      }
                      className="col-span-2 sm:col-span-6 bg-black border border-white/10 rounded-lg px-2 py-1.5 text-[11px] text-zinc-200 focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}
