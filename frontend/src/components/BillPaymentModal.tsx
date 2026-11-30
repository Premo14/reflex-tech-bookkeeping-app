import { useState, useEffect, useCallback, useMemo } from "react";
import { Modal } from "./ui/Modal";
import { Button } from "./ui/Button";
import { Badge } from "./ui/Badge";
import { DataTable, type DataTableColumn, type DataTableSortDirection } from "./ui/DataTable";
import { Input } from "./ui/Input";
import { Select } from "./ui/Select";
import Pagination from "./ui/Pagination";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { useConfirm } from "./ui/confirmContext";
import type {
  BankTransaction,
  BillPayment,
  ChartAccount,
  Expense,
  Vendor,
} from "../types/models";
import {
  createBillPayment,
  createExpense,
  getBillPayments,
  getTransactions,
  getUnpaidBills,
  getVendors,
  voidBillPayment,
} from "../services/api";
import { formatCurrency } from "../utils/formatCurrency";
import { formatDate, toLocalISODate } from "../utils/dateUtils";

interface BillPaymentModalProps {
  isOpen: boolean;
  suspended?: boolean;
  inline?: boolean;
  onClose: () => void;
  accounts: ChartAccount[];
  onUpdated?: () => void;
}

const ITEMS_PER_PAGE = 15;

const inputCls =
  "w-full bg-zinc-950 border border-white/10 rounded-lg px-2.5 py-1.5 text-xs text-white placeholder-zinc-500 focus:outline-none focus:border-emerald-500 transition-colors";
const labelCls =
  "block text-[11px] font-semibold text-zinc-300 mb-1 uppercase tracking-wider";

export default function BillPaymentModal({
  isOpen,
  suspended = false,
  inline = false,
  onClose,
  accounts,
  onUpdated,
}: BillPaymentModalProps) {
  const { confirm } = useConfirm();

  const [tab, setTab] = useState<"pay" | "history">("pay");
  const [bills, setBills] = useState<Expense[]>([]);
  const [history, setHistory] = useState<BillPayment[]>([]);
  const [vendors, setVendors] = useState<Vendor[]>([]);
  const [outflowTxs, setOutflowTxs] = useState<BankTransaction[]>([]);

  const [selected, setSelected] = useState<Record<number, { pay: string; discount: string }>>({});
  const [paymentAccountId, setPaymentAccountId] = useState<string>("");
  const [paidDate, setPaidDate] = useState(toLocalISODate(new Date()));
  const [paymentMethod, setPaymentMethod] = useState("ACH");
  const [checkNumber, setCheckNumber] = useState("");
  const [notes, setNotes] = useState("");
  const [bankTransactionId, setBankTransactionId] = useState("");

  const [searchQuery, setSearchQuery] = useState("");
  const [payPage, setPayPage] = useState(1);
  const [historyPage, setHistoryPage] = useState(1);
  const [billSortField, setBillSortField] = useState<string>("dueDate");
  const [billSortDir, setBillSortDir] = useState<DataTableSortDirection>("asc");
  const [histSortField, setHistSortField] = useState<string>("paidDate");
  const [histSortDir, setHistSortDir] = useState<DataTableSortDirection>("desc");

  // + New Bill form
  const [showNewBill, setShowNewBill] = useState(false);
  const [billVendorId, setBillVendorId] = useState("");
  const [billVendorName, setBillVendorName] = useState("");
  const [billDate, setBillDate] = useState(toLocalISODate(new Date()));
  const [billDueDate, setBillDueDate] = useState("");
  const [billCategoryId, setBillCategoryId] = useState("");
  const [billAmount, setBillAmount] = useState("");
  const [billDescription, setBillDescription] = useState("");
  const [billIsRefund, setBillIsRefund] = useState(false);

  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);

  const paymentAccounts = useMemo(
    () =>
      accounts.filter(
        (a) =>
          a.active &&
          !a.isControlAccount &&
          (a.subType === "BANK" ||
            a.subType === "SAVINGS" ||
            a.subType === "CASH" ||
            a.subType === "CREDIT_CARD" ||
            a.code === "1010" ||
            a.code === "1030" ||
            a.code === "2020")
      ),
    [accounts]
  );

  const expenseCategories = useMemo(
    () =>
      accounts.filter(
        (a) =>
          a.active &&
          !a.isControlAccount &&
          (a.type === "EXPENSE" || a.code === "1200" || a.code === "1300" || a.code === "1400")
      ),
    [accounts]
  );

  const loadData = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [bRes, hRes, vRes, txRes] = await Promise.all([
        getUnpaidBills(),
        getBillPayments(),
        typeof getVendors === "function"
          ? Promise.resolve(getVendors({ activeOnly: true })).catch(() => ({ vendors: [] }))
          : Promise.resolve({ vendors: [] }),
        typeof getTransactions === "function"
          ? Promise.resolve(getTransactions({ limit: 50 })).catch(() => ({ transactions: [] }))
          : Promise.resolve({ transactions: [] }),
      ]);
      setBills(bRes.bills || []);
      setHistory(hRes.billPayments || []);
      setVendors(vRes.vendors || []);
      const candidateOutflows = (txRes.transactions || []).filter(
        (tx) =>
          tx.amount < 0 &&
          tx.reviewStatus !== "IGNORED" &&
          tx.reviewStatus !== "DELETED" &&
          tx.reviewStatus !== "MATCHED"
      );
      setOutflowTxs(candidateOutflows);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load bills");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!isOpen) return;
    const t = setTimeout(() => {
      void loadData();
    }, 0);
    return () => clearTimeout(t);
  }, [isOpen, loadData]);

  useEffect(() => {
    if (!paymentAccountId && paymentAccounts.length > 0) {
      const chk = paymentAccounts.find((a) => a.code === "1010") || paymentAccounts[0];
      const t = setTimeout(() => setPaymentAccountId(String(chk.id)), 0);
      return () => clearTimeout(t);
    }
  }, [paymentAccounts, paymentAccountId]);

  useEffect(() => {
    if (!billCategoryId && expenseCategories.length > 0) {
      const def = expenseCategories.find((a) => a.code === "5060") || expenseCategories[0];
      const t = setTimeout(() => setBillCategoryId(String(def.id)), 0);
      return () => clearTimeout(t);
    }
  }, [expenseCategories, billCategoryId]);

  const filteredBills = useMemo(() => {
    const base = !searchQuery.trim()
      ? bills
      : bills.filter((b) => {
          const q = searchQuery.toLowerCase();
          return (
            b.vendor.toLowerCase().includes(q) ||
            (b.description && b.description.toLowerCase().includes(q)) ||
            String(b.balanceDue ?? b.amount).includes(q.replace(/[$,]/g, ""))
          );
        });
    return [...base].sort((a, b) => {
      let cmp: number;
      if (billSortField === "vendor") cmp = a.vendor.localeCompare(b.vendor);
      else if (billSortField === "balanceDue") cmp = (a.balanceDue ?? a.amount) - (b.balanceDue ?? b.amount);
      else cmp = (new Date(a.dueDate || a.timestamp).getTime() || 0) - (new Date(b.dueDate || b.timestamp).getTime() || 0);
      if (cmp === 0) cmp = a.id - b.id;
      return billSortDir === "asc" ? cmp : -cmp;
    });
  }, [bills, searchQuery, billSortField, billSortDir]);

  const filteredHistory = useMemo(() => {
    const base = !searchQuery.trim()
      ? history
      : history.filter((bp) => {
          const q = searchQuery.toLowerCase();
          return (
            bp.paymentNumber.toLowerCase().includes(q) ||
            (bp.vendorName && bp.vendorName.toLowerCase().includes(q)) ||
            String(bp.totalPaid).includes(q.replace(/[$,]/g, ""))
          );
        });
    return [...base].sort((a, b) => {
      let cmp: number;
      if (histSortField === "paymentNumber") cmp = a.paymentNumber.localeCompare(b.paymentNumber);
      else if (histSortField === "vendorName") cmp = (a.vendorName || "").localeCompare(b.vendorName || "");
      else if (histSortField === "totalPaid") cmp = a.totalPaid - b.totalPaid;
      else cmp = (new Date(a.paidDate).getTime() || 0) - (new Date(b.paidDate).getTime() || 0);
      if (cmp === 0) cmp = a.id - b.id;
      return histSortDir === "asc" ? cmp : -cmp;
    });
  }, [history, searchQuery, histSortField, histSortDir]);

  const payTotalPages = Math.max(1, Math.ceil(filteredBills.length / ITEMS_PER_PAGE));
  const safePayPage = Math.min(payPage, payTotalPages);
  const paginatedBills = useMemo(() => {
    const start = (safePayPage - 1) * ITEMS_PER_PAGE;
    return filteredBills.slice(start, start + ITEMS_PER_PAGE);
  }, [filteredBills, safePayPage]);

  const historyTotalPages = Math.max(1, Math.ceil(filteredHistory.length / ITEMS_PER_PAGE));
  const safeHistoryPage = Math.min(historyPage, historyTotalPages);
  const paginatedHistory = useMemo(() => {
    const start = (safeHistoryPage - 1) * ITEMS_PER_PAGE;
    return filteredHistory.slice(start, start + ITEMS_PER_PAGE);
  }, [filteredHistory, safeHistoryPage]);

  const toggleBill = (bill: Expense) => {
    setSelected((prev) => {
      if (prev[bill.id]) {
        const next = { ...prev };
        delete next[bill.id];
        return next;
      }
      const due = bill.balanceDue ?? bill.amount;
      return { ...prev, [bill.id]: { pay: String(due), discount: "0" } };
    });
  };

  const totals = useMemo(() => {
    let cashOut = 0;
    let discount = 0;
    let count = 0;
    let hasCredit = false;
    for (const bill of bills) {
      const s = selected[bill.id];
      if (!s) continue;
      count++;
      const p = parseFloat(s.pay) || 0;
      const d = parseFloat(s.discount) || 0;
      if (bill.isRefund) {
        hasCredit = true;
        cashOut -= Math.abs(p);
      } else {
        cashOut += p;
        discount += d;
      }
    }
    return { cashOut, discount, count, hasCredit };
  }, [bills, selected]);

  const handleCreateBill = async (e: React.FormEvent) => {
    e.preventDefault();
    const vendorName = billVendorName.trim();
    const amt = parseFloat(billAmount);
    if (!vendorName || !Number.isFinite(amt) || amt <= 0) {
      setError("Enter a vendor name and a positive bill amount.");
      return;
    }

    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      const catId = billCategoryId ? Number(billCategoryId) : undefined;
      await createExpense({
        timestamp: billDate,
        dueDate: billDueDate || undefined,
        vendor: vendorName,
        vendorId: billVendorId ? Number(billVendorId) : undefined,
        description: billDescription.trim() || `${billIsRefund ? "Vendor credit" : "Vendor bill"} — ${vendorName}`,
        amount: amt,
        paymentStatus: "UNPAID",
        isRefund: billIsRefund,
        tender: "other",
        chartAccountId: catId,
      });
      setShowNewBill(false);
      setBillVendorId("");
      setBillVendorName("");
      setBillDueDate("");
      setBillAmount("");
      setBillDescription("");
      setBillIsRefund(false);
      setBanner(
        billIsRefund
          ? `Added vendor credit for ${vendorName}.`
          : `Added unpaid bill for ${vendorName}.`
      );
      await loadData();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save bill");
    } finally {
      setBusy(false);
    }
  };

  const handlePaySubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!paymentAccountId || totals.count === 0) return;
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      const allocations = Object.entries(selected).map(([idStr, val]) => ({
        expenseId: Number(idStr),
        amountApplied: parseFloat(val.pay) || 0,
        discountApplied: parseFloat(val.discount) || 0,
      }));
      const res = await createBillPayment({
        paymentAccountId: Number(paymentAccountId),
        bankTransactionId: bankTransactionId ? Number(bankTransactionId) : undefined,
        paidDate,
        paymentMethod,
        checkNumber: paymentMethod === "CHECK" ? checkNumber.trim() || undefined : undefined,
        notes: notes.trim() || undefined,
        allocations,
      });
      setSelected({});
      setCheckNumber("");
      setNotes("");
      setBankTransactionId("");
      setBanner(
        `Recorded ${res.billPayment.paymentNumber} (${formatCurrency(res.billPayment.totalPaid)}).`
      );
      await loadData();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to record bill payment");
    } finally {
      setBusy(false);
    }
  };

  const handleVoid = async (bp: BillPayment) => {
    const ok = await confirm({
      title: `Void ${bp.paymentNumber}?`,
      message: `This reverses the payment of ${formatCurrency(bp.totalPaid)} and reopens the bills so they show as unpaid again.`,
      confirmText: "Void Payment",
      cancelText: "Keep",
      variant: "danger",
    });
    if (!ok) return;

    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      await voidBillPayment(bp.id);
      setBanner(`Voided ${bp.paymentNumber}. Affected bills are open again.`);
      await loadData();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to void payment");
    } finally {
      setBusy(false);
    }
  };

  const totalOpenUnpaid = useMemo(
    () =>
      bills.reduce((sum, b) => {
        const amt = b.balanceDue ?? b.amount;
        return sum + (b.isRefund ? -Math.abs(amt) : amt);
      }, 0),
    [bills]
  );

  const allFilteredSelected =
    filteredBills.length > 0 && filteredBills.every((b) => Boolean(selected[b.id]));

  const toggleAllFilteredBills = () => {
    if (allFilteredSelected) {
      setSelected((prev) => {
        const next = { ...prev };
        for (const b of filteredBills) {
          delete next[b.id];
        }
        return next;
      });
      return;
    }
    setSelected((prev) => {
      const next = { ...prev };
      for (const b of filteredBills) {
        if (!next[b.id]) {
          const due = b.balanceDue ?? b.amount;
          next[b.id] = { pay: String(due), discount: "0" };
        }
      }
      return next;
    });
  };

  const canSubmitPayment =
    totals.count > 0 &&
    (totals.cashOut > 0 || (totals.cashOut === 0 && (totals.hasCredit || totals.discount > 0)));

  return (
    <Modal
      isOpen={isOpen}
      inline={inline}
      hideHeader={inline}
      suspended={suspended}
      onClose={onClose}
      title="Bills"
      maxWidth="5xl"
    >
      <div className="space-y-4 text-xs">
        {/* Top Tabs + Toolbar */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3 flex-wrap">
            <div className="flex items-center gap-1.5" role="tablist" aria-label="Bills views">
              <button
                type="button"
                role="tab"
                aria-selected={tab === "pay"}
                onClick={() => {
                  setTab("pay");
                  setSearchQuery("");
                  setPayPage(1);
                }}
                className={`px-3.5 py-1.5 rounded-lg text-xs border transition-colors cursor-pointer ${
                  tab === "pay"
                    ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                    : "text-zinc-300 border-white/[0.08] bg-zinc-950/40 hover:text-white hover:bg-white/[0.04] font-medium"
                }`}
              >
                Open Bills ({bills.length})
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === "history"}
                onClick={() => {
                  setTab("history");
                  setSearchQuery("");
                  setHistoryPage(1);
                }}
                className={`px-3.5 py-1.5 rounded-lg text-xs border transition-colors cursor-pointer ${
                  tab === "history"
                    ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                    : "text-zinc-300 border-white/[0.08] bg-zinc-950/40 hover:text-white hover:bg-white/[0.04] font-medium"
                }`}
              >
                Payment History ({history.length})
              </button>
            </div>

            {tab === "pay" && bills.length > 0 && (
              <span className="text-xs text-zinc-400">
                Total unpaid:{" "}
                <strong className="font-mono text-white font-semibold">
                  {formatCurrency(totalOpenUnpaid)}
                </strong>
              </span>
            )}
          </div>

          <div className="flex items-center gap-2 flex-wrap w-full sm:w-auto">
            <div className="relative flex-1 min-w-[160px] sm:flex-initial sm:w-52">
              <Input
                type="text"
                aria-label="Search bills"
                placeholder="Search vendor or amount..."
                value={searchQuery}
                onChange={(e) => {
                  setSearchQuery(e.target.value);
                  setPayPage(1);
                  setHistoryPage(1);
                }}
                className="h-8 text-xs pr-7"
                icon={
                  <svg className="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
                  </svg>
                }
              />
              {searchQuery && (
                <button
                  type="button"
                  aria-label="Clear bill search"
                  onClick={() => setSearchQuery("")}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-zinc-400 hover:text-white text-xs cursor-pointer z-10"
                >
                  ✕
                </button>
              )}
            </div>
            <Button
              type="button"
              variant={showNewBill ? "secondary" : "primary"}
              size="sm"
              glow={!showNewBill}
              onClick={() => setShowNewBill((v) => !v)}
            >
              {showNewBill ? "Close Form" : "+ New Bill"}
            </Button>
          </div>
        </div>

        {error && (
          <div role="alert" className="p-2.5 rounded-lg bg-red-500/10 border border-red-500/30 text-xs text-red-300">
            {error}
          </div>
        )}
        {banner && (
          <div role="status" className="p-2.5 rounded-lg bg-white/[0.03] border border-white/10 text-xs text-zinc-200 flex items-center gap-2">
            <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 shrink-0" />
            <span>{banner}</span>
          </div>
        )}

        {/* Collapsible + New Bill Form */}
        {showNewBill && (
          <form
            onSubmit={handleCreateBill}
            className="rounded-xl border border-white/10 bg-[#0a0c10] p-4 space-y-3"
          >
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold text-white">Add unpaid vendor bill</h3>
              <label className="flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={billIsRefund}
                  onChange={(e) => setBillIsRefund(e.target.checked)}
                  className="rounded border-white/20 bg-zinc-950 text-emerald-500"
                />
                <span>Vendor credit (reduces what you owe)</span>
              </label>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
              <div>
                <label className={labelCls}>Vendor</label>
                {vendors.length > 0 && (
                  <Select
                    aria-label="Pick existing vendor"
                    value={billVendorId}
                    onChange={(e) => {
                      const val = e.target.value;
                      setBillVendorId(val);
                      const found = vendors.find((v) => String(v.id) === val);
                      if (found) {
                        setBillVendorName(found.name);
                        if (found.defaultAccountId) {
                          setBillCategoryId(String(found.defaultAccountId));
                        }
                      }
                    }}
                    className="mb-1.5"
                  >
                    <option value="">Type below or pick vendor...</option>
                    {vendors.map((v) => (
                      <option key={v.id} value={v.id}>
                        {v.name}
                      </option>
                    ))}
                  </Select>
                )}
                <input
                  type="text"
                  aria-label="Vendor name"
                  placeholder="Vendor name *"
                  value={billVendorName}
                  onChange={(e) => {
                    setBillVendorName(e.target.value);
                    if (billVendorId) setBillVendorId("");
                  }}
                  required
                  className={inputCls}
                />
              </div>

              <div>
                <label className={labelCls}>Category</label>
                <Select
                  aria-label="Bill category"
                  value={billCategoryId}
                  onChange={(e) => setBillCategoryId(e.target.value)}
                >
                  {expenseCategories.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.code} — {a.name}
                    </option>
                  ))}
                </Select>
              </div>

              <div>
                <label className={labelCls}>Amount ($)</label>
                <input
                  type="number"
                  step="0.01"
                  min="0.01"
                  aria-label="Bill amount"
                  placeholder="0.00"
                  value={billAmount}
                  onChange={(e) => setBillAmount(e.target.value)}
                  required
                  className={`${inputCls} font-mono`}
                />
              </div>

              <div className="grid grid-cols-1 min-[360px]:grid-cols-2 gap-2">
                <div>
                  <label className={labelCls}>Bill date</label>
                  <input
                    type="date"
                    aria-label="Bill date"
                    value={billDate}
                    onChange={(e) => setBillDate(e.target.value)}
                    required
                    className={inputCls}
                  />
                </div>
                <div>
                  <label className={labelCls}>Due date</label>
                  <input
                    type="date"
                    aria-label="Bill due date"
                    value={billDueDate}
                    onChange={(e) => setBillDueDate(e.target.value)}
                    className={inputCls}
                  />
                </div>
              </div>
            </div>

            <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-3">
              <input
                type="text"
                aria-label="Bill description"
                placeholder="Bill # or description (e.g. Inv #4021 — Monthly supplies)"
                value={billDescription}
                onChange={(e) => setBillDescription(e.target.value)}
                className={`${inputCls} flex-1`}
              />
              <div className="flex items-center gap-2 shrink-0">
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => setShowNewBill(false)}
                >
                  Cancel
                </Button>
                <Button type="submit" variant="primary" size="sm" glow isLoading={busy}>
                  {billIsRefund ? "Save Credit" : "Save Bill"}
                </Button>
              </div>
            </div>
          </form>
        )}

        {loading ? (
          <div className="py-12 flex justify-center">
            <LoadingSpinner size="lg" />
          </div>
        ) : tab === "pay" ? (
          <form onSubmit={handlePaySubmit} className="space-y-4">
            {/* 1. Open Bills Table First */}
            <DataTable
              columns={
                [
                  {
                    key: "select",
                    label: (
                      <input
                        type="checkbox"
                        aria-label="Select all open bills"
                        checked={allFilteredSelected}
                        onChange={toggleAllFilteredBills}
                        disabled={filteredBills.length === 0}
                        className="rounded border-white/20 bg-zinc-950 text-emerald-500 cursor-pointer"
                      />
                    ),
                    headerClassName: "w-10",
                    render: (bill) => (
                      <input
                        type="checkbox"
                        aria-label={`Select bill ${bill.vendor}`}
                        checked={Boolean(selected[bill.id])}
                        onChange={() => toggleBill(bill)}
                        className="rounded border-white/20 bg-zinc-950 text-emerald-500 cursor-pointer"
                      />
                    ),
                  },
                  {
                    key: "vendor",
                    label: "Vendor & Reference",
                    sortable: true,
                    render: (bill) => (
                      <>
                        <div className="font-medium text-white flex items-center gap-2">
                          <span>{bill.vendor}</span>
                          {bill.isRefund && (
                            <Badge variant="neutral" size="sm">
                              Credit
                            </Badge>
                          )}
                        </div>
                        {bill.description && (
                          <div className="text-[11px] text-zinc-400">{bill.description}</div>
                        )}
                      </>
                    ),
                  },
                  {
                    key: "dueDate",
                    label: "Due",
                    sortable: true,
                    cellClassName: "text-zinc-300 whitespace-nowrap",
                    render: (bill) =>
                      bill.dueDate ? formatDate(bill.dueDate) : formatDate(bill.timestamp),
                  },
                  {
                    key: "balanceDue",
                    label: "Balance Due",
                    sortable: true,
                    align: "right",
                    cellClassName: "font-mono tabular-nums text-zinc-100 font-semibold whitespace-nowrap",
                    render: (bill) => (
                      <>
                        {bill.isRefund ? "-" : ""}
                        {formatCurrency(bill.balanceDue ?? bill.amount)}
                      </>
                    ),
                  },
                  {
                    key: "payAmount",
                    label: "Pay Amount",
                    align: "right",
                    render: (bill) => {
                      const checked = Boolean(selected[bill.id]);
                      const sel = selected[bill.id];
                      return checked ? (
                        <input
                          type="number"
                          step="0.01"
                          min="0.01"
                          aria-label={`Amount to pay ${bill.vendor}`}
                          value={sel.pay}
                          onChange={(e) =>
                            setSelected((p) => ({
                              ...p,
                              [bill.id]: { ...p[bill.id], pay: e.target.value },
                            }))
                          }
                          className="w-24 bg-zinc-950 border border-zinc-700 rounded-lg px-2 py-1 text-right font-mono text-xs text-white focus:outline-none focus:border-emerald-500"
                        />
                      ) : (
                        <span className="text-zinc-600">—</span>
                      );
                    },
                  },
                  {
                    key: "discount",
                    label: "Discount",
                    align: "right",
                    render: (bill) => {
                      const checked = Boolean(selected[bill.id]);
                      const sel = selected[bill.id];
                      return checked && !bill.isRefund ? (
                        <input
                          type="number"
                          step="0.01"
                          min="0"
                          aria-label={`Discount for ${bill.vendor}`}
                          value={sel.discount}
                          onChange={(e) =>
                            setSelected((p) => ({
                              ...p,
                              [bill.id]: { ...p[bill.id], discount: e.target.value },
                            }))
                          }
                          className="w-20 bg-zinc-950 border border-zinc-700 rounded-lg px-2 py-1 text-right font-mono text-xs text-white focus:outline-none focus:border-emerald-500"
                        />
                      ) : (
                        <span className="text-zinc-600">—</span>
                      );
                    },
                  },
                ] satisfies DataTableColumn<Expense>[]
              }
              data={paginatedBills}
              rowKey={(bill) => bill.id}
              rowClassName={(bill) => (selected[bill.id] ? "bg-emerald-500/[0.06]" : "")}
              mobileCardRender={(bill) => {
                const checked = Boolean(selected[bill.id]);
                const sel = selected[bill.id];
                return (
                  <div className="p-3.5 space-y-2.5 text-xs">
                    <div className="flex items-start justify-between gap-2.5">
                      <label className="flex items-start gap-2.5 min-w-0 flex-1 cursor-pointer">
                        <input
                          type="checkbox"
                          aria-label={`Select bill ${bill.vendor}`}
                          checked={checked}
                          onChange={() => toggleBill(bill)}
                          className="mt-0.5 rounded border-white/20 bg-zinc-950 text-emerald-500 cursor-pointer shrink-0"
                        />
                        <div className="min-w-0 flex-1">
                          <div className="font-medium text-white flex items-center gap-2 flex-wrap">
                            <span className="truncate">{bill.vendor}</span>
                            {bill.isRefund && (
                              <Badge variant="neutral" size="sm">
                                Credit
                              </Badge>
                            )}
                          </div>
                          {bill.description && (
                            <div className="text-[11px] text-zinc-400 break-words mt-0.5">
                              {bill.description}
                            </div>
                          )}
                          <div className="text-[11px] text-zinc-500 mt-1">
                            Due: {bill.dueDate ? formatDate(bill.dueDate) : formatDate(bill.timestamp)}
                          </div>
                        </div>
                      </label>
                      <div className="text-right font-mono tabular-nums font-semibold text-zinc-100 shrink-0 whitespace-nowrap">
                        {bill.isRefund ? "-" : ""}
                        {formatCurrency(bill.balanceDue ?? bill.amount)}
                      </div>
                    </div>
                    {checked && (
                      <div className="grid grid-cols-1 min-[360px]:grid-cols-2 gap-2 pt-2 border-t border-white/[0.06]">
                        <div>
                          <label className="block text-[10px] uppercase tracking-wider text-zinc-400 mb-1">
                            Pay Amount
                          </label>
                          <input
                            type="number"
                            step="0.01"
                            min="0.01"
                            aria-label={`Amount to pay ${bill.vendor}`}
                            value={sel.pay}
                            onChange={(e) =>
                              setSelected((p) => ({
                                ...p,
                                [bill.id]: { ...p[bill.id], pay: e.target.value },
                              }))
                            }
                            className="w-full bg-zinc-950 border border-zinc-700 rounded-lg px-2 py-1 text-right font-mono text-xs text-white focus:outline-none focus:border-emerald-500"
                          />
                        </div>
                        {!bill.isRefund && (
                          <div>
                            <label className="block text-[10px] uppercase tracking-wider text-zinc-400 mb-1">
                              Discount
                            </label>
                            <input
                              type="number"
                              step="0.01"
                              min="0"
                              aria-label={`Discount for ${bill.vendor}`}
                              value={sel.discount}
                              onChange={(e) =>
                                setSelected((p) => ({
                                  ...p,
                                  [bill.id]: { ...p[bill.id], discount: e.target.value },
                                }))
                              }
                              className="w-full bg-zinc-950 border border-zinc-700 rounded-lg px-2 py-1 text-right font-mono text-xs text-white focus:outline-none focus:border-emerald-500"
                            />
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                );
              }}
              sortField={billSortField}
              sortDirection={billSortDir}
              onSort={(field) => {
                if (billSortField === field) {
                  setBillSortDir((d) => (d === "asc" ? "desc" : "asc"));
                } else {
                  setBillSortField(field);
                  setBillSortDir(field === "balanceDue" ? "desc" : "asc");
                }
              }}
              emptyState={
                <div className="p-10 text-center text-zinc-400 space-y-1 rounded-xl border border-white/10 bg-[#0a0c10]">
                  <p className="font-medium text-zinc-200 text-sm">
                    {searchQuery
                      ? `No open bills match “${searchQuery}”.`
                      : "No open vendor bills right now."}
                  </p>
                  {!searchQuery && (
                    <p className="text-xs text-zinc-500">
                      Click + New Bill above to add an unpaid bill or vendor credit.
                    </p>
                  )}
                </div>
              }
            />

            <Pagination
              currentPage={safePayPage}
              totalPages={payTotalPages}
              onPageChange={setPayPage}
            />

            {/* 2. Contextual Payment Bar (shows full fields once bills are selected) */}
            {totals.count === 0 ? (
              <div className="px-4 py-3 rounded-xl border border-white/[0.08] bg-zinc-950/60 text-xs text-zinc-400 flex items-center justify-between">
                <span>Select one or more bills above to choose a payment account and record a payment.</span>
              </div>
            ) : (
              <div className="bg-[#0a0c10] border border-emerald-500/25 rounded-xl p-4 space-y-4">
                <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
                  <div>
                    <label className={labelCls}>Pay from</label>
                    <Select
                      aria-label="Pay From Account"
                      value={paymentAccountId}
                      onChange={(e) => setPaymentAccountId(e.target.value)}
                    >
                      {paymentAccounts.map((a) => (
                        <option key={a.id} value={a.id}>
                          {a.code} — {a.name}
                        </option>
                      ))}
                    </Select>
                  </div>

                  <div>
                    <label className={labelCls}>Payment date</label>
                    <input
                      type="date"
                      aria-label="Payment Date"
                      value={paidDate}
                      onChange={(e) => setPaidDate(e.target.value)}
                      className={inputCls}
                    />
                  </div>

                  <div>
                    <label className={labelCls}>Method</label>
                    <Select
                      aria-label="Payment Method"
                      value={paymentMethod}
                      onChange={(e) => setPaymentMethod(e.target.value)}
                    >
                      <option value="ACH">ACH Transfer</option>
                      <option value="CHECK">Check</option>
                      <option value="WIRE">Wire</option>
                      <option value="CARD">Card</option>
                      <option value="CASH">Cash</option>
                    </Select>
                  </div>

                  {paymentMethod === "CHECK" ? (
                    <div>
                      <label className={labelCls}>Check #</label>
                      <input
                        type="text"
                        aria-label="Check number"
                        placeholder="e.g. 1042"
                        value={checkNumber}
                        onChange={(e) => setCheckNumber(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                  ) : (
                    <div>
                      <label className={labelCls}>Memo (optional)</label>
                      <input
                        type="text"
                        aria-label="Payment memo"
                        placeholder="Optional note..."
                        value={notes}
                        onChange={(e) => setNotes(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                  )}

                  <div>
                    <label className={labelCls}>Match bank charge</label>
                    <Select
                      aria-label="Match bank transaction"
                      value={bankTransactionId}
                      onChange={(e) => setBankTransactionId(e.target.value)}
                    >
                      <option value="">Create new entry</option>
                      {outflowTxs.map((tx) => (
                        <option key={tx.id} value={tx.id}>
                          {formatDate(tx.date)} · {tx.description.slice(0, 22)} ({formatCurrency(tx.amount)})
                        </option>
                      ))}
                    </Select>
                  </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-3 pt-3 border-t border-white/[0.08]">
                  <div className="text-xs text-zinc-300 flex flex-wrap items-center gap-4">
                    <span>
                      Selected: <strong className="text-white">{totals.count}</strong>
                    </span>
                    {totals.discount > 0 && (
                      <span>
                        Discounts:{" "}
                        <strong className="text-emerald-400 font-mono">
                          {formatCurrency(totals.discount)}
                        </strong>
                      </span>
                    )}
                    <span>
                      Net payment:{" "}
                      <strong className="text-white font-mono">
                        {formatCurrency(totals.cashOut)}
                      </strong>
                    </span>
                  </div>
                  <Button
                    type="submit"
                    variant="primary"
                    glow
                    disabled={!canSubmitPayment}
                    isLoading={busy}
                  >
                    {totals.cashOut === 0 && totals.count > 0
                      ? "Apply Credit ($0.00)"
                      : "Record Bill Payment"}
                  </Button>
                </div>
              </div>
            )}
          </form>
        ) : (
          <div className="space-y-3">
            <DataTable
              columns={
                [
                  {
                    key: "paymentNumber",
                    label: "Payment #",
                    sortable: true,
                    cellClassName: "font-mono text-white whitespace-nowrap",
                    render: (bp) => (
                      <>
                        <span className="mr-2">{bp.paymentNumber}</span>
                        <Badge variant={bp.status === "VOIDED" ? "danger" : "success"} size="sm">
                          {bp.status}
                        </Badge>
                      </>
                    ),
                  },
                  {
                    key: "vendorName",
                    label: "Vendor & Account",
                    sortable: true,
                    render: (bp) => (
                      <>
                        <div className="text-white font-medium">
                          {bp.vendorName || "Multiple Vendors"}
                        </div>
                        <div className="text-[11px] text-zinc-400">
                          {bp.paymentAccount?.name} · {bp.paymentMethod}
                          {bp.checkNumber ? ` #${bp.checkNumber}` : ""}
                        </div>
                      </>
                    ),
                  },
                  {
                    key: "paidDate",
                    label: "Date",
                    sortable: true,
                    cellClassName: "text-zinc-300 whitespace-nowrap",
                    render: (bp) => formatDate(bp.paidDate),
                  },
                  {
                    key: "totalPaid",
                    label: "Total Paid",
                    sortable: true,
                    align: "right",
                    cellClassName: "font-mono text-zinc-100 font-semibold whitespace-nowrap",
                    render: (bp) => formatCurrency(bp.totalPaid),
                  },
                  {
                    key: "actions",
                    label: "Actions",
                    align: "right",
                    cellClassName: "whitespace-nowrap",
                    render: (bp) =>
                      bp.status !== "VOIDED" ? (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          onClick={() => void handleVoid(bp)}
                          className="hover:text-red-400 hover:bg-red-500/10"
                        >
                          Void
                        </Button>
                      ) : null,
                  },
                ] satisfies DataTableColumn<BillPayment>[]
              }
              data={paginatedHistory}
              rowKey={(bp) => bp.id}
              mobileCardRender={(bp) => (
                <div className="p-3.5 space-y-2 text-xs">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="font-mono font-semibold text-white">{bp.paymentNumber}</span>
                        <Badge variant={bp.status === "VOIDED" ? "danger" : "success"} size="sm">
                          {bp.status}
                        </Badge>
                      </div>
                      <div className="text-white font-medium mt-1 break-words">
                        {bp.vendorName || "Multiple Vendors"}
                      </div>
                      <div className="text-[11px] text-zinc-400 break-words">
                        {bp.paymentAccount?.name} · {bp.paymentMethod}
                        {bp.checkNumber ? ` #${bp.checkNumber}` : ""} · {formatDate(bp.paidDate)}
                      </div>
                    </div>
                    <div className="text-right shrink-0">
                      <div className="font-mono tabular-nums text-zinc-100 font-semibold whitespace-nowrap">
                        {formatCurrency(bp.totalPaid)}
                      </div>
                    </div>
                  </div>
                  {bp.status !== "VOIDED" && (
                    <div className="flex justify-end pt-1 border-t border-white/[0.06]">
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => void handleVoid(bp)}
                        className="hover:text-red-400 hover:bg-red-500/10"
                      >
                        Void
                      </Button>
                    </div>
                  )}
                </div>
              )}
              sortField={histSortField}
              sortDirection={histSortDir}
              onSort={(field) => {
                if (histSortField === field) {
                  setHistSortDir((d) => (d === "asc" ? "desc" : "asc"));
                } else {
                  setHistSortField(field);
                  setHistSortDir(field === "paidDate" || field === "totalPaid" ? "desc" : "asc");
                }
              }}
              emptyState={
                <div className="p-8 text-center text-zinc-500 rounded-xl border border-white/10 bg-[#0a0c10]">
                  No bill payments recorded yet.
                </div>
              }
            />

            <Pagination
              currentPage={safeHistoryPage}
              totalPages={historyTotalPages}
              onPageChange={setHistoryPage}
            />
          </div>
        )}
      </div>
    </Modal>
  );
}
