import { useState, useEffect, useCallback, useMemo } from "react";
import { Modal } from "./ui/Modal";
import { Button } from "./ui/Button";
import { Badge } from "./ui/Badge";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import type { BankTransaction, ChartAccount, StatementReconciliation } from "../types/models";
import {
  getReconciliationWorkspace,
  reopenStatementReconciliation,
  saveStatementReconciliation,
  settleProcessorClearing,
} from "../services/api";
import { formatCurrency } from "../utils/formatCurrency";
import { formatDate, toLocalISODate } from "../utils/dateUtils";

interface StatementReconcileModalProps {
  isOpen: boolean;
  suspended?: boolean;
  inline?: boolean;
  onClose: () => void;
  accounts: ChartAccount[];
  initialAccountId?: number | null;
  onUpdated?: () => void;
}

export default function StatementReconcileModal({
  isOpen,
  suspended = false,
  inline = false,
  onClose,
  accounts,
  initialAccountId,
  onUpdated,
}: StatementReconcileModalProps) {
  const [tab, setTab] = useState<"reconcile" | "clearing">("reconcile");
  const [selectedAccountId, setSelectedAccountId] = useState<string>("");
  const [statementDate, setStatementDate] = useState(toLocalISODate(new Date()));
  const [beginningBalance, setBeginningBalance] = useState<string>("0");
  const [endingBalance, setEndingBalance] = useState<string>("0");
  const [notes, setNotes] = useState("");
  const [accountObj, setAccountObj] = useState<ChartAccount | null>(null);
  const [transactions, setTransactions] = useState<BankTransaction[]>([]);
  const [history, setHistory] = useState<StatementReconciliation[]>([]);
  const [clearedIds, setClearedIds] = useState<Record<number, boolean>>({});
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);

  // Clearing Sweep form
  const [clrSourceId, setClrSourceId] = useState<string>("");
  const [clrDestId, setClrDestId] = useState<string>("");
  const [clrDate, setClrDate] = useState(toLocalISODate(new Date()));
  const [clrNet, setClrNet] = useState("");
  const [clrFee, setClrFee] = useState("0");
  const [clrDesc, setClrDesc] = useState("Processor Payout Settlement");

  const reconcilableAccounts = useMemo(
    () =>
      accounts.filter(
        (a) =>
          a.active &&
          (a.subType === "BANK" ||
            a.subType === "SAVINGS" ||
            a.subType === "CREDIT_CARD" ||
            a.code === "1010" ||
            a.code === "1020" ||
            a.code === "2020")
      ),
    [accounts]
  );

  const clearingAccounts = useMemo(
    () =>
      accounts.filter(
        (a) => a.active && (a.code === "1090" || a.code === "1040" || a.subType === "CLEARING")
      ),
    [accounts]
  );

  const loadWorkspace = useCallback(async (accId: number, dt: string) => {
    setLoading(true);
    setError(null);
    try {
      const ws = await getReconciliationWorkspace(accId, dt);
      setAccountObj(ws.account);
      setBeginningBalance(String(ws.beginningBalance ?? 0));
      setTransactions(ws.transactions || []);
      setHistory(ws.history || []);
      const initialCleared: Record<number, boolean> = {};
      for (const tx of ws.transactions || []) {
        if (tx.clearedStatus === "CLEARED") initialCleared[tx.id] = true;
      }
      setClearedIds(initialCleared);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load workspace");
    } finally {
      setLoading(false);
    }
  }, []);

  const defaultAccountId = useMemo(() => {
    const id =
      (initialAccountId && reconcilableAccounts.some((a) => a.id === initialAccountId)
        ? initialAccountId
        : (reconcilableAccounts.find((a) => a.code === "1010") || reconcilableAccounts[0])?.id) || 0;
    return id > 0 ? String(id) : "";
  }, [initialAccountId, reconcilableAccounts]);

  const effectiveSelectedAccountId = selectedAccountId || defaultAccountId;

  const defaultClrSourceId = useMemo(() => {
    if (clearingAccounts.length === 0) return "";
    const c1090 = clearingAccounts.find((a) => a.code === "1090") || clearingAccounts[0];
    return String(c1090.id);
  }, [clearingAccounts]);

  const defaultClrDestId = useMemo(() => {
    if (reconcilableAccounts.length === 0) return "";
    const d1010 = reconcilableAccounts.find((a) => a.code === "1010") || reconcilableAccounts[0];
    return String(d1010.id);
  }, [reconcilableAccounts]);

  const effectiveClrSourceId = clrSourceId || defaultClrSourceId;
  const effectiveClrDestId = clrDestId || defaultClrDestId;

  useEffect(() => {
    if (!isOpen || !effectiveSelectedAccountId) return;
    let active = true;
    void Promise.resolve().then(() => {
      if (active) void loadWorkspace(Number(effectiveSelectedAccountId), statementDate);
    });
    return () => {
      active = false;
    };
  }, [isOpen, effectiveSelectedAccountId, statementDate, loadWorkspace]);

  const metrics = useMemo(() => {
    const beg = Math.round((parseFloat(beginningBalance) || 0) * 100);
    const end = Math.round((parseFloat(endingBalance) || 0) * 100);
    let depCents = 0;
    let payCents = 0;
    let rawNet = 0;
    let count = 0;
    for (const tx of transactions) {
      if (!clearedIds[tx.id]) continue;
      count++;
      const c = Math.round((tx.amount || 0) * 100);
      rawNet += c;
      if (c >= 0) depCents += c;
      else payCents += -c;
    }
    const isLiab = accountObj?.type === "LIABILITY";
    const computedCents = isLiab ? beg - rawNet : beg + rawNet;
    const diffCents = end - computedCents;
    return {
      deposits: depCents / 100,
      payments: payCents / 100,
      computedEnding: computedCents / 100,
      difference: diffCents / 100,
      isBalanced: diffCents === 0,
      count,
    };
  }, [beginningBalance, endingBalance, transactions, clearedIds, accountObj]);

  const handleSave = async (status: "IN_PROGRESS" | "COMPLETED") => {
    if (!effectiveSelectedAccountId) return;
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      const ids = Object.entries(clearedIds)
        .filter(([, v]) => v)
        .map(([k]) => Number(k));
      await saveStatementReconciliation({
        chartAccountId: Number(effectiveSelectedAccountId),
        statementDate,
        beginningBalance: parseFloat(beginningBalance) || 0,
        endingBalance: parseFloat(endingBalance) || 0,
        clearedTransactionIds: ids,
        status,
        notes: notes.trim() || undefined,
      });
      setBanner(
        status === "COMPLETED"
          ? `Statement reconciliation locked (${ids.length} transactions marked RECONCILED).`
          : "Reconciliation draft saved."
      );
      await loadWorkspace(Number(effectiveSelectedAccountId), statementDate);
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save reconciliation");
    } finally {
      setBusy(false);
    }
  };

  const handleReopen = async (recId: number) => {
    setBusy(true);
    setError(null);
    try {
      await reopenStatementReconciliation(recId);
      setBanner("Reconciliation reopened and transactions unlocked.");
      if (effectiveSelectedAccountId) await loadWorkspace(Number(effectiveSelectedAccountId), statementDate);
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to reopen reconciliation");
    } finally {
      setBusy(false);
    }
  };

  const handleSettleClearing = async (e: React.FormEvent) => {
    e.preventDefault();
    const net = parseFloat(clrNet);
    const fee = parseFloat(clrFee) || 0;
    if (!effectiveClrSourceId || !effectiveClrDestId || isNaN(net) || net <= 0) {
      setError("Enter positive net payout deposit amount.");
      return;
    }
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      await settleProcessorClearing({
        sourceAccountId: Number(effectiveClrSourceId),
        destinationAccountId: Number(effectiveClrDestId),
        settlementDate: clrDate,
        netDepositAmount: net,
        feeAmount: fee,
        description: clrDesc.trim() || "Processor Payout Settlement",
      });
      setClrNet("");
      setClrFee("0");
      setBanner("Clearing payout swept to bank account cleanly.");
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to settle clearing funds");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      isOpen={isOpen}
      inline={inline}
      suspended={suspended}
      onClose={onClose}
      title="Bank & Card Statement Reconciliation"
      maxWidth="5xl"
    >
      <div className="space-y-4">
        <div className="flex flex-wrap items-center gap-2 border-b border-white/10 pb-3">
          <button
            type="button"
            onClick={() => setTab("reconcile")}
            className={`px-3 py-1.5 rounded-lg text-xs font-bold uppercase cursor-pointer ${
              tab === "reconcile" ? "bg-amber-500 text-black" : "bg-white/5 text-zinc-400 hover:text-white"
            }`}
          >
            Statement Reconcile
          </button>
          <button
            type="button"
            onClick={() => setTab("clearing")}
            className={`px-3 py-1.5 rounded-lg text-xs font-bold uppercase cursor-pointer ${
              tab === "clearing" ? "bg-amber-500 text-black" : "bg-white/5 text-zinc-400 hover:text-white"
            }`}
          >
            Clearing Payouts (1090 / 1040)
          </button>
        </div>

        {error && (
          <div className="p-2.5 rounded-lg bg-rose-500/10 border border-rose-500/30 text-xs text-rose-300">
            {error}
          </div>
        )}
        {banner && (
          <div className="p-2.5 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-xs text-emerald-300">
            {banner}
          </div>
        )}

        {tab === "reconcile" ? (
          <>
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3 surface-glass border border-white/10 rounded-xl p-3">
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Account</label>
                <select
                  aria-label="Account to Reconcile"
                  value={effectiveSelectedAccountId}
                  onChange={(e) => setSelectedAccountId(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                >
                  {reconcilableAccounts.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.code} — {a.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Statement Date</label>
                <input
                  type="date"
                  value={statementDate}
                  onChange={(e) => setStatementDate(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                />
              </div>
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Beginning Balance</label>
                <input
                  type="number"
                  step="0.01"
                  value={beginningBalance}
                  onChange={(e) => setBeginningBalance(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                />
              </div>
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Statement Ending Balance</label>
                <input
                  type="number"
                  step="0.01"
                  aria-label="Statement Ending Balance"
                  value={endingBalance}
                  onChange={(e) => setEndingBalance(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                />
              </div>
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Memo / Notes</label>
                <input
                  type="text"
                  placeholder="Optional..."
                  value={notes}
                  onChange={(e) => setNotes(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 min-[340px]:grid-cols-2 sm:grid-cols-5 gap-2 text-xs">
              <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                <div className="text-[10px] text-zinc-400 uppercase">Cleared Deposits (+)</div>
                <div className="font-mono tabular-nums font-bold text-emerald-400">{formatCurrency(metrics.deposits)}</div>
              </div>
              <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                <div className="text-[10px] text-zinc-400 uppercase">Cleared Payments (-)</div>
                <div className="font-mono tabular-nums font-bold text-rose-400">{formatCurrency(metrics.payments)}</div>
              </div>
              <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                <div className="text-[10px] text-zinc-400 uppercase">Computed Ending</div>
                <div className="font-mono tabular-nums font-bold text-white">{formatCurrency(metrics.computedEnding)}</div>
              </div>
              <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                <div className="text-[10px] text-zinc-400 uppercase">Checked Lines</div>
                <div className="font-mono tabular-nums font-bold text-zinc-200">
                  {metrics.count} / {transactions.length}
                </div>
              </div>
              <div
                className={`cq-card min-[340px]:col-span-2 sm:col-span-1 border rounded-lg p-2.5 ${
                  metrics.isBalanced
                    ? "bg-emerald-500/10 border-emerald-500/40 text-emerald-300"
                    : "bg-amber-500/10 border-amber-500/40 text-amber-300"
                }`}
              >
                <div className="text-[10px] uppercase">Difference</div>
                <div className="font-mono tabular-nums font-bold">{formatCurrency(metrics.difference)}</div>
              </div>
            </div>

            {loading ? (
              <div className="py-10 flex justify-center">
                <LoadingSpinner size="lg" />
              </div>
            ) : (
              <div className="overflow-auto max-h-64 border border-white/10 rounded-xl">
                <table className="w-full text-xs text-left min-w-[420px]">
                  <thead className="bg-zinc-900/90 text-zinc-400 uppercase text-[10px]">
                    <tr>
                      <th className="p-2.5 w-8">Clear</th>
                      <th className="p-2.5">Date</th>
                      <th className="p-2.5">Description</th>
                      <th className="p-2.5 text-right">Amount</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-white/5">
                    {transactions.map((tx) => (
                      <tr key={tx.id} className={clearedIds[tx.id] ? "bg-emerald-500/5" : "hover:bg-white/5"}>
                        <td className="p-2.5">
                          <input
                            type="checkbox"
                            aria-label={`Clear transaction ${tx.description}`}
                            checked={Boolean(clearedIds[tx.id])}
                            onChange={() =>
                              setClearedIds((p) => ({ ...p, [tx.id]: !p[tx.id] }))
                            }
                          />
                        </td>
                        <td className="p-2.5 text-zinc-300">{formatDate(tx.date)}</td>
                        <td className="p-2.5 text-white">{tx.description}</td>
                        <td
                          className={`p-2.5 text-right font-mono font-semibold ${
                            tx.amount >= 0 ? "text-emerald-400" : "text-zinc-200"
                          }`}
                        >
                          {formatCurrency(tx.amount, { signed: true })}
                        </td>
                      </tr>
                    ))}
                    {transactions.length === 0 && (
                      <tr>
                        <td colSpan={4} className="p-6 text-center text-zinc-500">
                          All transactions up to {statementDate} are already reconciled.
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            )}

            <div className="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-white/10">
              <div className="flex gap-2">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    const all: Record<number, boolean> = {};
                    transactions.forEach((t) => (all[t.id] = true));
                    setClearedIds(all);
                  }}
                >
                  Select All
                </Button>
                <Button type="button" variant="ghost" size="sm" onClick={() => setClearedIds({})}>
                  Clear All
                </Button>
              </div>
              <div className="flex gap-2">
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => handleSave("IN_PROGRESS")}
                  isLoading={busy}
                >
                  Save Progress
                </Button>
                <Button
                  type="button"
                  variant="primary"
                  glow
                  size="sm"
                  disabled={!metrics.isBalanced}
                  onClick={() => handleSave("COMPLETED")}
                  isLoading={busy}
                >
                  Finish Reconciliation
                </Button>
              </div>
            </div>

            {history.length > 0 && (
              <div className="pt-2 border-t border-white/10">
                <h4 className="text-[11px] font-bold uppercase text-zinc-400 mb-2">
                  Statement Reconciliation History
                </h4>
                <div className="overflow-auto max-h-40 border border-white/10 rounded-xl">
                  <table className="w-full text-xs text-left">
                    <thead className="bg-zinc-900/90 text-zinc-400 uppercase text-[10px]">
                      <tr>
                        <th className="p-2">Statement Date</th>
                        <th className="p-2">Status</th>
                        <th className="p-2 text-right">Ending Balance</th>
                        <th className="p-2 text-right">Lines</th>
                        <th className="p-2 text-right">Action</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-white/5">
                      {history.map((h) => (
                        <tr key={h.id}>
                          <td className="p-2 text-zinc-200">{formatDate(h.statementDate)}</td>
                          <td className="p-2">
                            <Badge variant={h.status === "COMPLETED" ? "success" : "neutral"} size="sm">
                              {h.status}
                            </Badge>
                          </td>
                          <td className="p-2 text-right font-mono text-white">
                            {formatCurrency(h.endingBalance)}
                          </td>
                          <td className="p-2 text-right font-mono text-zinc-400">{h.reconciledCount}</td>
                          <td className="p-2 text-right">
                            {h.status === "COMPLETED" && (
                              <Button type="button" variant="danger" size="sm" onClick={() => handleReopen(h.id)}>
                                Reopen
                              </Button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            )}
          </>
        ) : (
          <form onSubmit={handleSettleClearing} className="surface-glass border border-white/10 rounded-xl p-4 space-y-3 max-w-xl">
            <h3 className="text-xs font-bold uppercase tracking-wider text-zinc-300">
              Sweep Clearing Funds to Bank Account
            </h3>
            <p className="text-xs text-zinc-400">
              Transfers settled processor payouts from 1090 Payment Processor Clearing or 1040 Undeposited Funds into Checking, optionally booking payout fees to 5810.
            </p>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">From Clearing Account</label>
                <select
                  aria-label="Clearing Source"
                  value={effectiveClrSourceId}
                  onChange={(e) => setClrSourceId(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                >
                  {clearingAccounts.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.code} — {a.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Destination Bank</label>
                <select
                  aria-label="Destination Bank"
                  value={effectiveClrDestId}
                  onChange={(e) => setClrDestId(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                >
                  {reconcilableAccounts.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.code} — {a.name}
                    </option>
                  ))}
                </select>
              </div>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Payout Date</label>
                <input
                  type="date"
                  value={clrDate}
                  onChange={(e) => setClrDate(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                />
              </div>
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Net Deposit $</label>
                <input
                  type="number"
                  step="0.01"
                  min="0.01"
                  placeholder="965.00"
                  value={clrNet}
                  onChange={(e) => setClrNet(e.target.value)}
                  required
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                />
              </div>
              <div>
                <label className="block text-[10px] uppercase text-zinc-400 mb-1">Merchant Fee $</label>
                <input
                  type="number"
                  step="0.01"
                  min="0"
                  value={clrFee}
                  onChange={(e) => setClrFee(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                />
              </div>
            </div>
            <input
              type="text"
              placeholder="Payout Description"
              value={clrDesc}
              onChange={(e) => setClrDesc(e.target.value)}
              className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2.5 py-1.5 text-xs text-white"
            />
            <Button type="submit" variant="primary" glow size="sm" isLoading={busy}>
              Settle Clearing Balance
            </Button>
          </form>
        )}
      </div>
    </Modal>
  );
}
