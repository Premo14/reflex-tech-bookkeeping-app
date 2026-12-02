import { useId } from "react";
import { Input } from "./ui/Input";
import { Select } from "./ui/Select";
import { MoneyInput } from "./ui/MoneyInput";
import { ExpenseLineItemsEditor } from "./ExpenseLineItemsEditor";
import type { ChartAccount, Expense, ExpenseLineItem } from "../types/models";

export type ManualExpenseFormState = Partial<Expense> & {
  date?: string;
  receiptFile?: File | null;
};

interface CreateExpenseFormProps {
  form: ManualExpenseFormState;
  setForm: (form: ManualExpenseFormState) => void;
  accounts: ChartAccount[];
}

const CURRENCIES = [
  "USD", "EUR", "GBP", "CAD", "AUD", "JPY", "INR", "CNY", "CHF", "SGD",
  "HKD", "NZD", "KRW", "MXN", "BRL", "ZAR", "SEK", "NOK", "DKK", "RUB",
];

const TENDERS = [
  "CARD", "CASH", "CHECK", "TRANSFER", "PAYPAL", "VENMO", "ZELLE", "OTHER",
];

export default function CreateExpenseForm({
  form,
  setForm,
  accounts,
}: CreateExpenseFormProps) {
  const fileInputId = useId();

  const computeTotalFromLines = (items: ExpenseLineItem[], taxVal: number) => {
    const subtotalCents = items.reduce(
      (sum, li) => sum + Math.round((Number(li.amount) || 0) * 100),
      0
    );
    const taxCents = Math.round((Number(taxVal) || 0) * 100);
    return (subtotalCents + taxCents) / 100;
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-col sm:flex-row gap-3 sm:gap-4">
        <div className="flex-1">
          <Input
            type="date"
            label="Date"
            value={form.timestamp || form.date || ""}
            onChange={(e) => {
              const val = e.target.value;
              setForm({ ...form, timestamp: val, date: val });
            }}
          />
        </div>
        <div className="w-full sm:w-1/2">
          <Select
            searchable
            label="Tender"
            value={form.tender?.toUpperCase() || "CARD"}
            onChange={(e) => setForm({ ...form, tender: e.target.value })}
          >
            <option value="">Unknown</option>
            {TENDERS.map((t) => (
              <option key={t} value={t}>
                {t}
              </option>
            ))}
          </Select>
        </div>
      </div>

      <div className="flex flex-col sm:flex-row gap-3 sm:gap-4">
        <div className="flex-1">
          <MoneyInput
            label="Total (Incl. Tax)"
            value={form.amount}
            onChange={(val) => setForm({ ...form, amount: val })}
          />
        </div>
        <div className="grid grid-cols-1 min-[360px]:grid-cols-2 sm:flex gap-3 sm:gap-4">
          <div className="sm:w-32 min-w-0">
            <MoneyInput
              label="Tax (In Total)"
              value={form.taxAmount || 0}
              onChange={(val) => {
                const items = form.lineItems || [];
                setForm({
                  ...form,
                  taxAmount: val,
                  ...(items.length > 0 ? { amount: computeTotalFromLines(items, val) } : {}),
                });
              }}
            />
          </div>
          <div className="sm:w-24 min-w-0">
            <Select
              searchable
              label="Currency"
              value={form.currencyCode || "USD"}
              onChange={(ev) =>
                setForm({ ...form, currencyCode: ev.target.value })
              }
            >
              {CURRENCIES.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </Select>
          </div>
        </div>
      </div>

      <Input
        type="text"
        label="Vendor"
        placeholder="e.g. Staples"
        value={form.vendor || ""}
        onChange={(e) => setForm({ ...form, vendor: e.target.value })}
      />
      <Input
        type="text"
        label="Description"
        placeholder="e.g. Office supplies"
        value={form.description || ""}
        onChange={(e) => setForm({ ...form, description: e.target.value })}
      />
      <Input
        type="text"
        label="Notes (Optional)"
        placeholder="Additional details..."
        value={form.notes || ""}
        onChange={(e) => setForm({ ...form, notes: e.target.value })}
      />

      <div className="grid grid-cols-1 min-[420px]:grid-cols-2 gap-3">
        <Select
          label="Record Type"
          value={form.recordType || (form.paymentStatus === "UNPAID" || form.paymentStatus === "PARTIALLY_PAID" ? "BILL" : "EXPENSE")}
          onChange={(e) => {
            const nextType = e.target.value;
            setForm({
              ...form,
              recordType: nextType,
              paymentStatus: nextType === "BILL" ? (form.paymentStatus && form.paymentStatus !== "PAID" ? form.paymentStatus : "UNPAID") : "PAID",
            });
          }}
        >
          <option value="EXPENSE">Direct Expense</option>
          <option value="BILL">Accounts Payable Bill</option>
        </Select>
        <Select
          label="Payment Status"
          value={form.paymentStatus || "PAID"}
          onChange={(e) =>
            setForm({
              ...form,
              paymentStatus: e.target.value,
              recordType: e.target.value === "UNPAID" || e.target.value === "PARTIALLY_PAID" ? "BILL" : form.recordType || "EXPENSE",
            })
          }
        >
          <option value="PAID">Paid</option>
          <option value="UNPAID">Unpaid (Accounts Payable)</option>
          <option value="PARTIALLY_PAID">Partially Paid</option>
        </Select>
        {(form.recordType === "BILL" || form.paymentStatus === "UNPAID" || form.paymentStatus === "PARTIALLY_PAID") && (
          <>
            <Input
              type="date"
              label="Due Date"
              value={form.dueDate || ""}
              onChange={(e) => setForm({ ...form, dueDate: e.target.value })}
            />
            <Input
              type="text"
              label="Bill Number (Optional)"
              placeholder="Auto (BILL-YYYY-0001)"
              value={form.billNumber || ""}
              onChange={(e) => setForm({ ...form, billNumber: e.target.value })}
            />
          </>
        )}
        <Input
          type="text"
          label="Reference / Check # (Optional)"
          placeholder="e.g. PO-1042 or Chk #501"
          value={form.referenceNumber || ""}
          onChange={(e) => setForm({ ...form, referenceNumber: e.target.value })}
        />
      </div>

      <ExpenseLineItemsEditor
        lineItems={form.lineItems || []}
        onChange={(items) =>
          setForm({
            ...form,
            lineItems: items,
            amount: computeTotalFromLines(items, Number(form.taxAmount) || 0),
          })
        }
        accounts={accounts}
      />

      <div>
        <label
          htmlFor={fileInputId}
          className="block text-[11px] font-bold text-zinc-400 uppercase tracking-widest mb-1.5"
        >
          Receipt Attachment (Optional)
        </label>
        <input
          id={fileInputId}
          type="file"
          accept=".png,.jpg,.jpeg,.heic,.pdf"
          onChange={(e) => {
            const file = e.target.files?.[0];
            setForm({ ...form, receiptFile: file || null });
          }}
          className="w-full text-xs text-zinc-400 rounded-lg border border-white/10 bg-zinc-900/60 p-1.5 touch-glow-emerald file:mr-3 file:py-1.5 file:px-3 file:rounded-md file:border file:border-emerald-500/25 file:text-xs file:font-semibold file:bg-emerald-500/10 file:text-emerald-300 hover:file:bg-emerald-500/20 cursor-pointer focus:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400/70"
        />
        {form.receiptFile && (
          <div className="flex items-center justify-between gap-2 mt-1.5">
            <p className="text-[11px] text-emerald-400 truncate">
              ✓ {form.receiptFile.name} attached
            </p>
            <button
              type="button"
              onClick={() => setForm({ ...form, receiptFile: null })}
              className="text-[11px] text-zinc-400 hover:text-rose-400 touch-glow-rose px-1.5 py-0.5 rounded cursor-pointer"
            >
              Remove
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
