import { useState, useEffect, useRef, useCallback } from "react";
import {
  executeYearEndClose,
  getAuditLogs,
  getClosePreflight,
  getSettings,
  postDueAccruals,
  postMonthlyAssetDepreciation,
  updateSettings,
} from "../services/api";
import type { ClosePreflight, PeriodAuditLog } from "../types/models";
import { Input } from "./ui/Input";
import { Button } from "./ui/Button";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { useConfirm } from "./ui/confirmContext";
import { formatDate, toLocalISODate } from "../utils/dateUtils";
import { formatCurrency } from "../utils/formatCurrency";

interface PeriodLockTabProps {
  onClose?: () => void;
  refreshData: () => void;
  onViewItems?: (date: string) => void;
  onOpenReconcile?: () => void;
}

export default function PeriodLockTab({
  onClose,
  refreshData,
  onViewItems,
  onOpenReconcile,
}: PeriodLockTabProps) {
  const { confirm } = useConfirm();
  const [booksClosedDate, setBooksClosedDate] = useState("");
  const [currentClosedDate, setCurrentClosedDate] = useState("");
  const [auditLogs, setAuditLogs] = useState<PeriodAuditLog[]>([]);
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState("");
  const [successMsg, setSuccessMsg] = useState("");
  const [preflight, setPreflight] = useState<ClosePreflight | null>(null);
  const [isLoadingPreflight, setIsLoadingPreflight] = useState(false);
  const [ackUncategorized, setAckUncategorized] = useState(false);
  const [actionBusy, setActionBusy] = useState<"accruals" | "depr" | "yec" | null>(null);
  const [yecYear, setYecYear] = useState<number>(() => new Date().getFullYear() - 1);
  const [yecCloseDate, setYecCloseDate] = useState<string>(
    () => `${new Date().getFullYear() - 1}-12-31`
  );
  const [yecStatusMsg, setYecStatusMsg] = useState("");
  const debounceRef = useRef<number | null>(null);

  const loadData = useCallback(async () => {
    try {
      const [settings, logs] = await Promise.all([
        getSettings(),
        typeof getAuditLogs === "function" ? getAuditLogs() : Promise.resolve([]),
      ]);
      if (settings["BooksClosedDate"]) {
        setBooksClosedDate(settings["BooksClosedDate"]);
        setCurrentClosedDate(settings["BooksClosedDate"]);
      } else {
        setBooksClosedDate("");
        setCurrentClosedDate("");
      }
      setAuditLogs(Array.isArray(logs) ? logs : []);
    } catch (err) {
      console.error("Failed to load period lock settings:", err);
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) {
        setError("");
        setSuccessMsg("");
        setAckUncategorized(false);
        void loadData();
      }
    });
    return () => {
      cancelled = true;
    };
  }, [loadData]);

  const runPreflightNow = useCallback(async (targetDate: string) => {
    if (!targetDate) return;
    setIsLoadingPreflight(true);
    try {
      const res = await getClosePreflight(targetDate);
      setPreflight(res);
      setAckUncategorized(false);
    } catch (err) {
      console.error("Preflight check failed", err);
    } finally {
      setIsLoadingPreflight(false);
    }
  }, []);

  useEffect(() => {
    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    if (!booksClosedDate) {
      return;
    }

    debounceRef.current = window.setTimeout(() => {
      void runPreflightNow(booksClosedDate);
    }, 300);

    return () => {
      if (debounceRef.current) window.clearTimeout(debounceRef.current);
    };
  }, [booksClosedDate, runPreflightNow]);

  const handleSave = async (overrideDate?: string) => {
    const targetDate = overrideDate !== undefined ? overrideDate : booksClosedDate;
    setIsSaving(true);
    setError("");
    setSuccessMsg("");
    try {
      await updateSettings("BooksClosedDate", targetDate);
      setCurrentClosedDate(targetDate);
      setBooksClosedDate(targetDate);
      if (!targetDate) setPreflight(null);
      setSuccessMsg(
        targetDate ? `Books locked through ${formatDate(targetDate)}.` : "Books unlocked."
      );
      refreshData();
      await loadData();
    } catch (err: unknown) {
      const message = err instanceof Error ? err.message : "Failed to update closing date";
      setError(message);
    } finally {
      setIsSaving(false);
    }
  };

  const applyPreset = (preset: "last_month" | "last_quarter" | "last_year") => {
    const now = new Date();
    let target: Date;
    if (preset === "last_month") {
      target = new Date(now.getFullYear(), now.getMonth(), 0);
    } else if (preset === "last_quarter") {
      const currentQuarter = Math.floor(now.getMonth() / 3);
      target = new Date(now.getFullYear(), currentQuarter * 3, 0);
    } else {
      target = new Date(now.getFullYear() - 1, 11, 31);
    }
    setBooksClosedDate(toLocalISODate(target));
  };

  const handleRunDueAccruals = async () => {
    if (!booksClosedDate || typeof postDueAccruals !== "function") return;
    setActionBusy("accruals");
    setError("");
    setSuccessMsg("");
    try {
      const res = await postDueAccruals(booksClosedDate);
      setSuccessMsg(
        `Posted ${res?.postedPeriods ?? 0} accrual(s) and ${res?.reversedEntries ?? 0} auto-reversal(s).`
      );
      refreshData();
      await runPreflightNow(booksClosedDate);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to post due accruals & auto-reversals");
    } finally {
      setActionBusy(null);
    }
  };

  const handleRunMonthlyDepr = async () => {
    if (!booksClosedDate || typeof postMonthlyAssetDepreciation !== "function") return;
    setActionBusy("depr");
    setError("");
    setSuccessMsg("");
    try {
      const res = await postMonthlyAssetDepreciation(booksClosedDate);
      setSuccessMsg(
        `Posted monthly depreciation for ${res?.entriesPosted ?? 0} fixed asset(s) (${formatCurrency(
          res?.totalBookDepr ?? 0
        )}).`
      );
      refreshData();
      await runPreflightNow(booksClosedDate);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to post monthly depreciation");
    } finally {
      setActionBusy(null);
    }
  };

  const handleYearEndClose = async () => {
    if (!yecYear || yecYear < 1970 || yecYear > 2100) {
      setError("Enter a valid fiscal year between 1970 and 2100.");
      return;
    }
    const ok = await confirm({
      title: `Close Fiscal Year ${yecYear}`,
      message: `Create closing entry JE-YEC-${yecYear} on ${yecCloseDate || `${yecYear}-12-31`} to roll Revenue, Expenses, and Draws into Retained Earnings (3020)?`,
      confirmText: `Close ${yecYear}`,
      variant: "primary",
    });
    if (!ok) return;

    setActionBusy("yec");
    setError("");
    setYecStatusMsg("");
    try {
      const res = await executeYearEndClose({
        fiscalYear: yecYear,
        closeDate: yecCloseDate || `${yecYear}-12-31`,
      });
      const jeNum = res?.journalEntry?.entryNumber || `JE-YEC-${yecYear}`;
      setYecStatusMsg(
        `Posted ${jeNum} to Retained Earnings (Net Closed: ${formatCurrency(res?.netClosedTotal ?? 0)}).`
      );
      refreshData();
      await loadData();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to execute year-end close");
    } finally {
      setActionBusy(null);
    }
  };

  const activePreflight = booksClosedDate ? preflight : null;
  const hasUncategorized =
    !!activePreflight &&
    (activePreflight.uncategorizedTxCount > 0 || activePreflight.uncategorizedExpCount > 0);
  const canSave =
    (!activePreflight || activePreflight.canClose || booksClosedDate === "") &&
    (!hasUncategorized || ackUncategorized);

  return (
    <section className="w-full space-y-6 text-xs">
      <div className="pb-4 border-b border-white/10">
        <h2 className="text-base font-semibold text-white tracking-tight">Period Lock &amp; Close</h2>
        <p className="text-xs text-zinc-400 mt-0.5">
          Protect reconciled accounting periods from accidental edits or deletions.
        </p>
      </div>

      {/* STATUS BANNER */}
      <div
        className={`p-4 rounded-xl flex flex-wrap items-center justify-between gap-4 border ${
          currentClosedDate
            ? "bg-emerald-500/10 border-emerald-500/25"
            : "bg-amber-500/10 border-amber-500/25"
        }`}
      >
        <div className="flex items-center gap-3.5 min-w-0">
          <div
            className={`w-9 h-9 rounded-xl flex items-center justify-center shrink-0 ${
              currentClosedDate
                ? "bg-emerald-500/20 text-emerald-400"
                : "bg-amber-500/20 text-amber-400"
            }`}
          >
            {currentClosedDate ? (
              <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z" />
              </svg>
            ) : (
              <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M8 11V7a4 4 0 118 0m-4 8v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2z" />
              </svg>
            )}
          </div>
          <div className="min-w-0">
            <h3 className={`text-sm font-semibold ${currentClosedDate ? "text-emerald-400" : "text-amber-400"}`}>
              {currentClosedDate
                ? `Books Locked through ${formatDate(currentClosedDate)}`
                : "Books are completely OPEN"}
            </h3>
            <p className="text-xs text-zinc-300 mt-0.5">
              {currentClosedDate
                ? "Transactions on or before this date cannot be edited or deleted."
                : "Lock past periods once reconciled to prevent unintended changes."}
            </p>
          </div>
        </div>

        {currentClosedDate && (
          <Button
            variant="danger"
            size="sm"
            onClick={() => void handleSave("")}
            isLoading={isSaving}
            title="Clear date to completely unlock books"
          >
            Unlock All
          </Button>
        )}
      </div>

      {error && (
        <div role="alert" className="p-3 bg-red-500/10 border border-red-500/20 text-red-400 rounded-xl text-xs font-medium">
          {error}
        </div>
      )}

      {successMsg && (
        <div role="status" className="p-3 bg-emerald-500/10 border border-emerald-500/20 text-emerald-300 rounded-xl text-xs font-medium">
          {successMsg}
        </div>
      )}

      {/* 2-COLUMN WORKSPACE */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
        {/* LEFT: CLOSING DATE CONTROLS */}
        <div className="lg:col-span-6 rounded-xl border border-white/10 bg-[#0a0c10] p-5 space-y-4">
          <div>
            <h3 className="text-sm font-semibold text-white">Set Closing Date</h3>
            <p className="text-xs text-zinc-300 mt-1 leading-relaxed">
              <strong className="text-amber-300">Strict Rule:</strong> Expenses and transactions on or before this date must be linked, balanced, or excluded.
            </p>
          </div>

          <div className="flex flex-col sm:flex-row items-end gap-2.5">
            <div className="flex-1 w-full">
              <Input
                id="settings-closing-date"
                type="date"
                label="Closing Date"
                value={booksClosedDate}
                onChange={(e) => setBooksClosedDate(e.target.value)}
              />
            </div>
            <Button
              variant="primary"
              size="sm"
              glow
              onClick={() => void handleSave()}
              disabled={!canSave}
              isLoading={isSaving}
              className="w-full sm:w-auto h-9 px-4"
            >
              Save Date
            </Button>
          </div>

          <div className="pt-3 border-t border-white/10 space-y-2">
            <div className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
              Quick Lock Presets
            </div>
            <div className="flex flex-wrap gap-2">
              <Button variant="secondary" size="sm" onClick={() => applyPreset("last_month")}>
                End of Last Month
              </Button>
              <Button variant="secondary" size="sm" onClick={() => applyPreset("last_quarter")}>
                End of Last Quarter
              </Button>
              <Button variant="secondary" size="sm" onClick={() => applyPreset("last_year")}>
                End of Last Year
              </Button>
            </div>
          </div>
        </div>

        {/* RIGHT: CLOSING READINESS PREFLIGHT & MONTH-END CHECKLIST */}
        <div className="lg:col-span-6 rounded-xl border border-white/10 bg-[#0a0c10] p-5 flex flex-col justify-between space-y-4">
          <div>
            <div className="flex items-center justify-between gap-2 mb-3">
              <h3 className="text-sm font-semibold text-white">Closing Readiness Preflight</h3>
              {isLoadingPreflight && <LoadingSpinner size="xs" />}
            </div>

            {!booksClosedDate ? (
              <div className="py-8 text-center text-zinc-300 text-xs border border-dashed border-white/15 rounded-xl">
                Select a closing date or quick preset to run preflight checks.
              </div>
            ) : !activePreflight ? (
              <div className="py-8 text-center text-zinc-300 text-xs">
                Checking period readiness...
              </div>
            ) : (
              <div
                className={`p-3.5 rounded-xl border space-y-3 ${
                  activePreflight.canClose
                    ? "bg-emerald-500/10 border-emerald-500/20"
                    : "bg-red-500/10 border-red-500/20"
                }`}
              >
                <div
                  className={`text-xs font-bold flex items-center gap-1.5 ${
                    activePreflight.canClose ? "text-emerald-400" : "text-red-400"
                  }`}
                >
                  {activePreflight.canClose ? (
                    <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M5 13l4 4L19 7" />
                    </svg>
                  ) : (
                    <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
                    </svg>
                  )}
                  {activePreflight.canClose ? "Ready to Lock" : "Action Required"}
                </div>

                <ul className="text-xs space-y-1.5 text-zinc-300">
                  {activePreflight.unlinkedTxCount > 0 && (
                    <li className="flex items-start gap-1.5">
                      <span className="text-red-400 mt-0.5">•</span>
                      <span>{activePreflight.unlinkedTxCount} unlinked transactions found.</span>
                    </li>
                  )}
                  {activePreflight.unlinkedExpCount > 0 && (
                    <li className="flex items-start gap-1.5">
                      <span className="text-red-400 mt-0.5">•</span>
                      <span>{activePreflight.unlinkedExpCount} unlinked expenses found.</span>
                    </li>
                  )}
                  {activePreflight.pendingCount > 0 && (
                    <li className="flex items-start gap-1.5">
                      <span className="text-red-400 mt-0.5">•</span>
                      <span>{activePreflight.pendingCount} items in review queue.</span>
                    </li>
                  )}
                  {(activePreflight.tieOutErrorCount ?? 0) > 0 && (
                    <li className="flex items-start gap-1.5 text-red-300">
                      <span className="text-red-400 mt-0.5">•</span>
                      <span>{activePreflight.tieOutErrorCount} GL / sub-ledger tie-out error(s) must be resolved before locking.</span>
                    </li>
                  )}
                  {(activePreflight.uncategorizedTxCount > 0 || activePreflight.uncategorizedExpCount > 0) && (
                    <li className="flex flex-col gap-1.5 pt-2 border-t border-amber-500/20 text-amber-300">
                      <span>
                        {activePreflight.uncategorizedTxCount > 0 && `${activePreflight.uncategorizedTxCount} transaction(s)`}
                        {activePreflight.uncategorizedTxCount > 0 && activePreflight.uncategorizedExpCount > 0 && " and "}
                        {activePreflight.uncategorizedExpCount > 0 && `${activePreflight.uncategorizedExpCount} expense(s)`}
                        {" without an assigned category will be locked."}
                      </span>
                      {activePreflight.canClose && (
                        <label className="flex items-center gap-2 cursor-pointer mt-0.5 bg-amber-500/10 border border-amber-500/30 p-2 rounded-lg select-none text-[11px] text-amber-200 hover:bg-amber-500/20 transition-colors">
                          <input
                            type="checkbox"
                            checked={ackUncategorized}
                            onChange={(e) => setAckUncategorized(e.target.checked)}
                            className="rounded border-zinc-700 bg-zinc-900 text-amber-500 focus:ring-amber-500/20 h-3.5 w-3.5"
                          />
                          <span>I acknowledge locking records with uncategorized suspense items.</span>
                        </label>
                      )}
                    </li>
                  )}
                  {activePreflight.canClose && (
                    <li className="flex items-start gap-1.5">
                      <span className="text-emerald-400 mt-0.5">•</span>
                      <span>All items on or before {formatDate(booksClosedDate)} are resolved.</span>
                    </li>
                  )}
                </ul>

                {/* MONTH-END RECOGNITION CHECKLIST */}
                <div className="pt-2.5 border-t border-white/10 space-y-2">
                  <div className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
                    Month-End Recognition Checklist
                  </div>
                  <ul className="space-y-1 text-[11px] text-zinc-300">
                    <li>
                      Due Accrual Schedule Periods:{" "}
                      <span className="font-mono font-semibold text-white">
                        {activePreflight.dueAccrualPeriodsCount ?? 0}
                      </span>
                    </li>
                    <li>
                      Due Auto-Reverse Entries:{" "}
                      <span className="font-mono font-semibold text-white">
                        {activePreflight.dueAutoReversalsCount ?? 0}
                      </span>
                    </li>
                    <li>
                      Assets Missing Monthly Depreciation:{" "}
                      <span className="font-mono font-semibold text-white">
                        {activePreflight.unpostedDepreciationAssetsCount ?? 0}
                      </span>
                    </li>
                  </ul>
                  <div className="flex flex-wrap gap-2 pt-1">
                    <Button
                      variant="secondary"
                      size="sm"
                      isLoading={actionBusy === "accruals"}
                      onClick={() => void handleRunDueAccruals()}
                    >
                      Post Due Accruals &amp; Auto-Reversals
                    </Button>
                    <Button
                      variant="secondary"
                      size="sm"
                      isLoading={actionBusy === "depr"}
                      onClick={() => void handleRunMonthlyDepr()}
                    >
                      Run Monthly Depreciation
                    </Button>
                    {onOpenReconcile && (
                      <Button variant="ghost" size="sm" onClick={onOpenReconcile}>
                        Open Statement Reconciliation
                      </Button>
                    )}
                  </div>
                </div>

                {!activePreflight.canClose && onViewItems && (
                  <div className="pt-1">
                    <Button
                      variant="secondary"
                      size="sm"
                      onClick={() => {
                        onViewItems(booksClosedDate);
                        onClose?.();
                      }}
                    >
                      View Unresolved Items
                    </Button>
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* FISCAL YEAR-END CLOSE TO RETAINED EARNINGS */}
      <div className="rounded-xl border border-white/10 bg-[#0a0c10] p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-sm font-semibold text-white">
              Fiscal Year-End Close to Retained Earnings
            </h3>
            <p className="text-xs text-zinc-400 mt-0.5">
              Zero out Revenue, Expenses, and Owner&apos;s Draw into Retained Earnings (3020) for the selected fiscal year.
            </p>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 items-end">
          <Input
            label="Fiscal Year"
            type="number"
            min={1970}
            max={2100}
            value={String(yecYear)}
            onChange={(e) => {
              const yr = Number(e.target.value) || new Date().getFullYear() - 1;
              setYecYear(yr);
              setYecCloseDate(`${yr}-12-31`);
            }}
          />
          <Input
            label="Year-End Close Date"
            type="date"
            value={yecCloseDate}
            onChange={(e) => setYecCloseDate(e.target.value)}
          />
          <Button
            variant="primary"
            size="sm"
            isLoading={actionBusy === "yec"}
            onClick={() => void handleYearEndClose()}
            className="h-9"
          >
            Post Year-End Close
          </Button>
        </div>

        {yecStatusMsg && (
          <div role="status" className="p-3 bg-emerald-500/10 border border-emerald-500/20 text-emerald-300 rounded-xl text-xs font-medium">
            {yecStatusMsg}
          </div>
        )}
      </div>

      {/* PERIOD LOCK HISTORY */}
      <div className="rounded-xl border border-white/10 bg-[#0a0c10] p-5 space-y-3">
        <h3 className="text-sm font-semibold text-white">Period Lock History</h3>
        {auditLogs.length === 0 ? (
          <div className="py-6 text-center text-zinc-500 text-xs border border-dashed border-white/10 rounded-lg">
            No history available.
          </div>
        ) : (
          <div className="divide-y divide-white/[0.06] rounded-lg border border-white/10 overflow-hidden">
            {auditLogs.map((log) => (
              <div
                key={log.id}
                className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 bg-white/[0.01] text-xs"
              >
                <div className="flex items-center gap-2.5 flex-wrap">
                  <span className="font-mono font-semibold text-white">{log.action}</span>
                  <span className="font-mono text-zinc-400">
                    {log.previousDate || "Open"} → {log.newDate || "Open"}
                  </span>
                  {log.reason && <span className="text-zinc-300">{log.reason}</span>}
                </div>
                <span className="font-mono text-zinc-500">{formatDate(log.createdAt)}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}
