import { useState, useEffect, useRef, useCallback } from "react";
import { getSettings, updateSettings, getClosePreflight } from "../services/api";
import type { ClosePreflight } from "../types/models";
import { Input } from "./ui/Input";
import { Button } from "./ui/Button";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { formatDate, toLocalISODate } from "../utils/dateUtils";

interface PeriodLockTabProps {
  onClose?: () => void;
  refreshData: () => void;
  onViewItems?: (date: string) => void;
}

export default function PeriodLockTab({ onClose, refreshData, onViewItems }: PeriodLockTabProps) {
  const [booksClosedDate, setBooksClosedDate] = useState("");
  const [currentClosedDate, setCurrentClosedDate] = useState("");
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState("");
  const [successMsg, setSuccessMsg] = useState("");
  const [preflight, setPreflight] = useState<ClosePreflight | null>(null);
  const [isLoadingPreflight, setIsLoadingPreflight] = useState(false);
  const [ackUncategorized, setAckUncategorized] = useState(false);
  const debounceRef = useRef<number | null>(null);

  const loadData = useCallback(async () => {
    try {
      const settings = await getSettings();
      if (settings["BooksClosedDate"]) {
        setBooksClosedDate(settings["BooksClosedDate"]);
        setCurrentClosedDate(settings["BooksClosedDate"]);
      } else {
        setBooksClosedDate("");
        setCurrentClosedDate("");
      }
    } catch (err) {
      console.error("Failed to load period lock settings:", err);
    }
  }, []);

  useEffect(() => {
    void loadData();
    setError("");
    setSuccessMsg("");
    setAckUncategorized(false);
  }, [loadData]);

  useEffect(() => {
    if (!booksClosedDate) {
      setPreflight(null);
      setAckUncategorized(false);
      return;
    }

    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    debounceRef.current = window.setTimeout(async () => {
      setIsLoadingPreflight(true);
      try {
        const res = await getClosePreflight(booksClosedDate);
        setPreflight(res);
        setAckUncategorized(false);
      } catch (err) {
        console.error("Preflight check failed", err);
      } finally {
        setIsLoadingPreflight(false);
      }
    }, 300);

    return () => {
      if (debounceRef.current) window.clearTimeout(debounceRef.current);
    };
  }, [booksClosedDate]);

  const handleSave = async (overrideDate?: string) => {
    const targetDate = overrideDate !== undefined ? overrideDate : booksClosedDate;
    setIsSaving(true);
    setError("");
    setSuccessMsg("");
    try {
      await updateSettings("BooksClosedDate", targetDate);
      setCurrentClosedDate(targetDate);
      setBooksClosedDate(targetDate);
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

  const hasUncategorized =
    !!preflight && (preflight.uncategorizedTxCount > 0 || preflight.uncategorizedExpCount > 0);
  const canSave =
    (!preflight || preflight.canClose || booksClosedDate === "") &&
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

        {/* RIGHT: CLOSING READINESS PREFLIGHT */}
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
            ) : !preflight ? (
              <div className="py-8 text-center text-zinc-300 text-xs">
                Checking period readiness...
              </div>
            ) : (
              <div
                className={`p-3.5 rounded-xl border space-y-3 ${
                  preflight.canClose
                    ? "bg-emerald-500/10 border-emerald-500/20"
                    : "bg-red-500/10 border-red-500/20"
                }`}
              >
                <div
                  className={`text-xs font-bold flex items-center gap-1.5 ${
                    preflight.canClose ? "text-emerald-400" : "text-red-400"
                  }`}
                >
                  {preflight.canClose ? (
                    <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M5 13l4 4L19 7" />
                    </svg>
                  ) : (
                    <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
                    </svg>
                  )}
                  {preflight.canClose ? "Ready to Lock" : "Action Required"}
                </div>

                <ul className="text-xs space-y-1.5 text-zinc-300">
                  {preflight.unlinkedTxCount > 0 && (
                    <li className="flex items-start gap-1.5">
                      <span className="text-red-400 mt-0.5">•</span>
                      <span>{preflight.unlinkedTxCount} unlinked transactions found.</span>
                    </li>
                  )}
                  {preflight.unlinkedExpCount > 0 && (
                    <li className="flex items-start gap-1.5">
                      <span className="text-red-400 mt-0.5">•</span>
                      <span>{preflight.unlinkedExpCount} unlinked expenses found.</span>
                    </li>
                  )}
                  {preflight.pendingCount > 0 && (
                    <li className="flex items-start gap-1.5">
                      <span className="text-red-400 mt-0.5">•</span>
                      <span>{preflight.pendingCount} items in review queue.</span>
                    </li>
                  )}
                  {(preflight.tieOutErrorCount ?? 0) > 0 && (
                    <li className="flex items-start gap-1.5 text-red-300">
                      <span className="text-red-400 mt-0.5">•</span>
                      <span>{preflight.tieOutErrorCount} GL / sub-ledger tie-out error(s) must be resolved before locking.</span>
                    </li>
                  )}
                  {(preflight.uncategorizedTxCount > 0 || preflight.uncategorizedExpCount > 0) && (
                    <li className="flex flex-col gap-1.5 pt-2 border-t border-amber-500/20 text-amber-300">
                      <span>
                        {preflight.uncategorizedTxCount > 0 && `${preflight.uncategorizedTxCount} transaction(s)`}
                        {preflight.uncategorizedTxCount > 0 && preflight.uncategorizedExpCount > 0 && " and "}
                        {preflight.uncategorizedExpCount > 0 && `${preflight.uncategorizedExpCount} expense(s)`}
                        {" without an assigned category will be locked."}
                      </span>
                      {preflight.canClose && (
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
                  {preflight.canClose && (
                    <li className="flex items-start gap-1.5">
                      <span className="text-emerald-400 mt-0.5">•</span>
                      <span>All items on or before {formatDate(booksClosedDate)} are resolved.</span>
                    </li>
                  )}
                </ul>

                {!preflight.canClose && onViewItems && (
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
    </section>
  );
}
