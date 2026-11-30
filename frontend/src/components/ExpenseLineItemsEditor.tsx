import type { ChartAccount, ExpenseLineItem } from "../types/models";
import { getGroupedAccounts } from "../utils/accountHierarchy";
import { formatCurrency } from "../utils/formatCurrency";
import { Button } from "./ui/Button";
import { Input } from "./ui/Input";
import { MoneyInput } from "./ui/MoneyInput";
import { Select } from "./ui/Select";

interface ExpenseLineItemsEditorProps {
  lineItems: ExpenseLineItem[];
  onChange?: (items: ExpenseLineItem[]) => void;
  accounts: ChartAccount[];
  readOnly?: boolean;
  taxAmount?: number;
  totalAmount?: number;
  onCreateRule?: (data: {
    name: string;
    descriptionKeyword: string;
    categoryAccountId?: number | null;
    ruleScope?: "BANK_FEED" | "TRANSACTION_EXPENSE" | "EXPENSE_LINE_ITEM";
    normalizedItemName?: string;
    vendorFilter?: string;
    ofxAccountId?: string;
  }) => void;
}

export function ExpenseLineItemsEditor({
  lineItems,
  onChange,
  accounts,
  readOnly = false,
  taxAmount,
  totalAmount,
  onCreateRule,
}: ExpenseLineItemsEditorProps) {
  const categoryGroups = getGroupedAccounts(accounts, ["EXPENSE", "ASSET", "EQUITY"]);

  const handleAddLine = () => {
    if (!onChange) return;
    onChange([
      ...lineItems,
      {
        lineOrder: lineItems.length,
        description: "",
        quantity: 1,
        unitPrice: 0,
        amount: 0,
        isPersonal: false,
        isUnknownItem: false,
        chartAccountId: null,
      },
    ]);
  };

  const handleUpdateLine = (index: number, patch: Partial<ExpenseLineItem>) => {
    if (!onChange) return;
    const next = lineItems.map((item, idx) => {
      if (idx !== index) return item;
      const updated = { ...item, ...patch };
      if (patch.description !== undefined && patch.description.trim() !== "" && !patch.description.toLowerCase().startsWith("unknown item")) {
        updated.isUnknownItem = false;
      }
      return updated;
    });
    onChange(next);
  };

  const handleRemoveLine = (index: number) => {
    if (!onChange) return;
    onChange(lineItems.filter((_, idx) => idx !== index).map((li, idx) => ({ ...li, lineOrder: idx })));
  };

  if (readOnly) {
    if (!lineItems || lineItems.length === 0) return null;
    const subtotal = lineItems.reduce((s, li) => s + (Number(li.amount) || 0), 0);
    const tax = Number(taxAmount) || 0;
    const total = totalAmount !== undefined ? Number(totalAmount) || 0 : subtotal + tax;
    return (
      <div className="space-y-2">
        <div className="text-[11px] font-medium text-zinc-400 uppercase tracking-wider">
          Line Items ({lineItems.length})
        </div>
        <div className="space-y-1.5">
          {lineItems.map((li, idx) => (
            <div
              key={li.id ?? idx}
              className={`p-2 rounded-lg border text-xs flex items-start justify-between gap-2 ${
                li.isUnknownItem
                  ? "bg-amber-500/10 border-amber-500/35 text-amber-200"
                  : li.isPersonal
                  ? "bg-purple-500/10 border-purple-500/25 text-purple-200"
                  : "bg-zinc-950/70 border-white/10 text-zinc-200"
              }`}
            >
              <div className="min-w-0 flex-1">
                <div className="font-medium flex items-center gap-1.5 flex-wrap">
                  <span className="truncate">{li.description || "Item"}</span>
                  {li.isUnknownItem && (
                    <span className="px-1.5 py-0.5 rounded text-[10px] font-bold bg-amber-500/20 text-amber-300 border border-amber-500/40">
                      Unknown Item
                    </span>
                  )}
                  {li.isPersonal && (
                    <span className="px-1.5 py-0.5 rounded text-[10px] font-bold bg-purple-500/20 text-purple-300 border border-purple-500/40">
                      Personal (3110)
                    </span>
                  )}
                </div>
                <div className="text-[11px] text-zinc-400 mt-0.5">
                  {li.chartAccount
                    ? `${li.chartAccount.code} — ${li.chartAccount.name}`
                    : "Uncategorized"}
                  {li.quantity > 1 ? ` • Qty ${li.quantity}` : ""}
                </div>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                {onCreateRule && li.description?.trim() && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() =>
                      onCreateRule({
                        name: li.description.trim(),
                        descriptionKeyword: li.description.trim(),
                        categoryAccountId: li.chartAccountId || null,
                        ruleScope: "EXPENSE_LINE_ITEM",
                        normalizedItemName: li.description.trim(),
                      })
                    }
                    className="text-[11px]! py-0.5! px-2! text-emerald-400 hover:text-emerald-300 font-medium"
                    title="Create a line-item rule for this item"
                  >
                    Create Rule
                  </Button>
                )}
                <div className="text-right font-mono tabular-nums">
                  <div className="font-semibold text-white">
                    {formatCurrency(li.amount)}
                  </div>
                </div>
              </div>
            </div>
          ))}
        </div>
        {(tax > 0 || totalAmount !== undefined) && (
          <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-zinc-400 px-2 pt-1 border-t border-white/10 font-mono tabular-nums">
            <span>
              Subtotal {formatCurrency(subtotal)}
              {tax > 0 ? ` + Tax ${formatCurrency(tax)}` : ""}
            </span>
            <span className="text-zinc-200 font-semibold">
              Total {formatCurrency(total)}
            </span>
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="space-y-2.5 border border-white/10 rounded-xl p-3 bg-zinc-950/40">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[11px] font-bold text-zinc-300 uppercase tracking-wider">
          Line Items ({lineItems.length})
        </span>
        <button
          type="button"
          onClick={handleAddLine}
          className="text-xs font-medium text-emerald-400 hover:text-emerald-300 px-2 py-1 rounded bg-emerald-500/10 border border-emerald-500/25"
        >
          + Add Line Item
        </button>
      </div>

      {lineItems.length === 0 ? (
        <p className="text-xs text-zinc-400 italic">
          No itemized lines yet. Click &ldquo;+ Add Line Item&rdquo; to categorize individual items.
        </p>
      ) : (
        <>
          <div className="space-y-2">
            {lineItems.map((li, idx) => (
              <div
                key={li.id ?? idx}
                className={`p-2.5 rounded-lg border space-y-2 ${
                  li.isUnknownItem
                    ? "bg-amber-500/10 border-amber-500/40"
                    : "bg-zinc-900/60 border-white/10"
                }`}
              >
                <div className="flex flex-wrap min-[380px]:flex-nowrap items-center gap-2">
                  <div className="flex-1 min-w-[140px]">
                    <Input
                      type="text"
                      placeholder="Item description (or Unknown Item)"
                      value={li.description}
                      onChange={(e) => handleUpdateLine(idx, { description: e.target.value })}
                    />
                  </div>
                  <div className="w-28 shrink-0">
                    <MoneyInput
                      value={li.amount}
                      onChange={(val) => handleUpdateLine(idx, { amount: val, unitPrice: val })}
                    />
                  </div>
                  <button
                    type="button"
                    onClick={() => handleRemoveLine(idx)}
                    className="text-xs text-zinc-400 hover:text-rose-400 px-1.5 py-1 shrink-0"
                    title="Remove line item"
                  >
                    ✕
                  </button>
                </div>
                <div className="flex items-center gap-2">
                  <div className="flex-1 min-w-0">
                    <Select
                      searchable
                      value={li.chartAccountId ?? ""}
                      onChange={(e) =>
                        handleUpdateLine(idx, {
                          chartAccountId: e.target.value ? Number(e.target.value) : null,
                        })
                      }
                    >
                      <option value="">Uncategorized</option>
                      {categoryGroups.map((g) => (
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
                  <label className="flex items-center gap-1.5 text-[11px] text-zinc-300 cursor-pointer shrink-0">
                    <input
                      type="checkbox"
                      checked={Boolean(li.isPersonal)}
                      onChange={(e) => handleUpdateLine(idx, { isPersonal: e.target.checked })}
                      className="rounded border-zinc-700 bg-zinc-900 text-purple-500"
                    />
                    Personal
                  </label>
                </div>
              </div>
            ))}
          </div>
          <div className="flex items-center justify-between pt-1.5 border-t border-white/10 text-[11px] text-zinc-400">
            <span>Pre-Tax Line Items Subtotal</span>
            <span className="font-mono tabular-nums font-semibold text-zinc-200">
              {formatCurrency(
                lineItems.reduce((sumCents, li) => sumCents + Math.round((Number(li.amount) || 0) * 100), 0) / 100
              )}
            </span>
          </div>
        </>
      )}
    </div>
  );
}
