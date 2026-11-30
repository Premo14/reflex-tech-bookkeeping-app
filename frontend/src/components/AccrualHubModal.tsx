import { useState, useEffect, useCallback, useMemo } from "react";
import { Modal } from "./ui/Modal";
import { Button } from "./ui/Button";
import { Badge } from "./ui/Badge";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import type {
  AccrualSchedule,
  AccrualWaterfallSummary,
  ChartAccount,
  FixedAsset,
  FixedAssetSummary,
  LoanAccount,
} from "../types/models";
import {
  cancelAccrualSchedule,
  createAccrualSchedule,
  createFixedAsset,
  createLoan,
  deleteLoan,
  disposeFixedAsset,
  getAccrualSchedules,
  getFixedAssets,
  getLoans,
  postDueAccruals,
  postMonthlyAssetDepreciation,
  recordLoanPayment,
} from "../services/api";
import { formatCurrency } from "../utils/formatCurrency";
import { formatDate, toLocalISODate } from "../utils/dateUtils";

interface AccrualHubModalProps {
  isOpen: boolean;
  suspended?: boolean;
  inline?: boolean;
  onClose: () => void;
  accounts: ChartAccount[];
  onUpdated?: () => void;
}

export default function AccrualHubModal({
  isOpen,
  suspended = false,
  inline = false,
  onClose,
  accounts,
  onUpdated,
}: AccrualHubModalProps) {
  const [tab, setTab] = useState<"accruals" | "assets" | "loans">("accruals");
  const [schedules, setSchedules] = useState<AccrualSchedule[]>([]);
  const [waterfall, setWaterfall] = useState<AccrualWaterfallSummary | null>(null);
  const [assets, setAssets] = useState<FixedAsset[]>([]);
  const [assetSummary, setAssetSummary] = useState<FixedAssetSummary | null>(null);
  const [loans, setLoans] = useState<LoanAccount[]>([]);
  const [throughDate, setThroughDate] = useState(toLocalISODate(new Date()));
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);

  // New Accrual Schedule form
  const [schedType, setSchedType] = useState<"PREPAID_EXPENSE" | "DEFERRED_REVENUE">("PREPAID_EXPENSE");
  const [schedName, setSchedName] = useState("");
  const [schedAmount, setSchedAmount] = useState("");
  const [schedStart, setSchedStart] = useState(toLocalISODate(new Date()));
  const [schedEnd, setSchedEnd] = useState(toLocalISODate(new Date()));
  const [schedMethod, setSchedMethod] = useState<"STRAIGHT_LINE_MONTHLY" | "DAILY_PRO_RATA">("STRAIGHT_LINE_MONTHLY");
  const [schedRecAccId, setSchedRecAccId] = useState("");

  // New Fixed Asset form
  const [faName, setFaName] = useState("");
  const [faClass, setFaClass] = useState("EQUIPMENT");
  const [faPurchaseDate, setFaPurchaseDate] = useState(toLocalISODate(new Date()));
  const [faCost, setFaCost] = useState("");
  const [faSalvage, setFaSalvage] = useState("0");
  const [faBookMethod, setFaBookMethod] = useState<"STRAIGHT_LINE" | "DOUBLE_DECLINING">("STRAIGHT_LINE");
  const [faLifeMonths, setFaLifeMonths] = useState("60");
  const [faTaxMethod, setFaTaxMethod] = useState("MACRS_5YR");
  const [fa179, setFa179] = useState("0");
  const [disposeAssetId, setDisposeAssetId] = useState<number | null>(null);
  const [disposeDate, setDisposeDate] = useState(toLocalISODate(new Date()));
  const [disposeProceeds, setDisposeProceeds] = useState("0");

  // New Loan form
  const [loanName, setLoanName] = useState("");
  const [lenderName, setLenderName] = useState("");
  const [loanPrincipal, setLoanPrincipal] = useState("");
  const [loanRatePct, setLoanRatePct] = useState("6.50");
  const [loanTerm, setLoanTerm] = useState("36");
  const [loanStartDate, setLoanStartDate] = useState(toLocalISODate(new Date()));
  const [expandedLoanId, setExpandedLoanId] = useState<number | null>(null);

  const expenseAccounts = useMemo(
    () => accounts.filter((a) => a.active && a.type === "EXPENSE"),
    [accounts]
  );
  const revenueAccounts = useMemo(
    () => accounts.filter((a) => a.active && a.type === "REVENUE"),
    [accounts]
  );

  const loadAll = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [aRes, fRes, lRes] = await Promise.all([
        getAccrualSchedules(),
        getFixedAssets(),
        getLoans(),
      ]);
      setSchedules(aRes.schedules || []);
      setWaterfall(aRes.waterfall || null);
      setAssets(fRes.assets || []);
      setAssetSummary(fRes.summary || null);
      setLoans(lRes.loans || []);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load accrual hub");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (isOpen) {
      void loadAll();
    }
  }, [isOpen, loadAll]);

  const handleCreateSchedule = async (e: React.FormEvent) => {
    e.preventDefault();
    const amt = parseFloat(schedAmount);
    if (!schedName.trim() || isNaN(amt) || amt <= 0) return;
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      await createAccrualSchedule({
        scheduleType: schedType,
        name: schedName.trim(),
        totalAmount: amt,
        startDate: schedStart,
        endDate: schedEnd,
        method: schedMethod,
        recognitionAccountId: schedRecAccId ? Number(schedRecAccId) : undefined,
      });
      setSchedName("");
      setSchedAmount("");
      setBanner("Amortization schedule created.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create schedule");
    } finally {
      setBusy(false);
    }
  };

  const handlePostDueAccruals = async () => {
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      const res = await postDueAccruals(throughDate);
      setBanner(
        `Posted ${res.postedPeriods} schedule period(s) (${formatCurrency(res.totalPosted)}) and ${res.reversedEntries} auto-reversal(s) through ${res.throughDate}.`
      );
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to post due accruals");
    } finally {
      setBusy(false);
    }
  };

  const handleCreateAsset = async (e: React.FormEvent) => {
    e.preventDefault();
    const cost = parseFloat(faCost);
    if (!faName.trim() || isNaN(cost) || cost <= 0) return;
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      await createFixedAsset({
        name: faName.trim(),
        assetClass: faClass,
        purchaseDate: faPurchaseDate,
        placedInServiceDate: faPurchaseDate,
        costBasis: cost,
        salvageValue: parseFloat(faSalvage) || 0,
        bookMethod: faBookMethod,
        bookUsefulLifeMonths: parseInt(faLifeMonths, 10) || 60,
        taxMethod: faTaxMethod,
        section179Amount: parseFloat(fa179) || 0,
      });
      setFaName("");
      setFaCost("");
      setBanner("Fixed asset added to register (1300).");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to register fixed asset");
    } finally {
      setBusy(false);
    }
  };

  const handlePostDepreciation = async () => {
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      const res = await postMonthlyAssetDepreciation(throughDate);
      setBanner(
        `Posted ${res.entriesPosted} monthly depreciation entry(ies): Book ${formatCurrency(res.totalBookDepr)}, Tax ${formatCurrency(res.totalTaxDepr)}.`
      );
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to post monthly depreciation");
    } finally {
      setBusy(false);
    }
  };

  const handleDisposeAsset = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!disposeAssetId) return;
    setBusy(true);
    setError(null);
    try {
      await disposeFixedAsset(disposeAssetId, {
        disposalDate: disposeDate,
        proceeds: parseFloat(disposeProceeds) || 0,
      });
      setDisposeAssetId(null);
      setBanner("Asset disposed and gain/loss posted.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to dispose fixed asset");
    } finally {
      setBusy(false);
    }
  };

  const handleCreateLoan = async (e: React.FormEvent) => {
    e.preventDefault();
    const prin = parseFloat(loanPrincipal);
    if (!loanName.trim() || isNaN(prin) || prin <= 0) return;
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      await createLoan({
        name: loanName.trim(),
        lenderName: lenderName.trim(),
        originalPrincipal: prin,
        annualInterestRatePct: parseFloat(loanRatePct) || 0,
        termMonths: parseInt(loanTerm, 10) || 12,
        startDate: loanStartDate,
      });
      setLoanName("");
      setLenderName("");
      setLoanPrincipal("");
      setBanner("Loan account and amortization schedule generated.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create loan");
    } finally {
      setBusy(false);
    }
  };

  const handlePayLoanLine = async (lineId: number) => {
    setBusy(true);
    setError(null);
    try {
      await recordLoanPayment(lineId, {});
      setBanner("Loan payment split into Principal (2510) + Interest (5710).");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to post loan payment");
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
      title="Accruals, Fixed Assets & Loans"
      maxWidth="5xl"
    >
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-white/10 pb-3">
          <div className="flex items-center gap-1.5 flex-wrap">
            {(["accruals", "assets", "loans"] as const).map((t) => (
              <button
                key={t}
                type="button"
                onClick={() => setTab(t)}
                className={`px-3 py-1.5 rounded-lg text-xs font-bold uppercase cursor-pointer ${
                  tab === t ? "bg-amber-500 text-black" : "bg-white/5 text-zinc-400 hover:text-white"
                }`}
              >
                {t === "accruals"
                  ? `Prepaids & Deferred (${schedules.length})`
                  : t === "assets"
                  ? `Fixed Assets (${assets.length})`
                  : `Loans (${loans.length})`}
              </button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <label className="text-[11px] text-zinc-400">Run Through:</label>
            <input
              type="date"
              aria-label="Run Through Date"
              value={throughDate}
              onChange={(e) => setThroughDate(e.target.value)}
              className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1 text-xs text-white"
            />
            {tab === "accruals" && (
              <Button type="button" variant="primary" size="sm" glow onClick={handlePostDueAccruals} isLoading={busy}>
                Post Due Accruals & Reversals
              </Button>
            )}
            {tab === "assets" && (
              <Button type="button" variant="primary" size="sm" glow onClick={handlePostDepreciation} isLoading={busy}>
                Post Monthly Depreciation
              </Button>
            )}
          </div>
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

        {loading ? (
          <div className="py-12 flex justify-center">
            <LoadingSpinner size="lg" />
          </div>
        ) : tab === "accruals" ? (
          <div className="space-y-4">
            {waterfall && (
              <div className="grid grid-cols-1 min-[340px]:grid-cols-2 sm:grid-cols-4 gap-2 text-xs">
                <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                  <div className="text-[10px] uppercase text-zinc-400">1400 Unamortized Prepaid</div>
                  <div className="font-mono tabular-nums font-bold text-amber-300">{formatCurrency(waterfall.prepaidRemaining)}</div>
                </div>
                <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                  <div className="text-[10px] uppercase text-zinc-400">Prepaid Expense Recognized</div>
                  <div className="font-mono tabular-nums font-bold text-zinc-200">{formatCurrency(waterfall.prepaidRecognized)}</div>
                </div>
                <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                  <div className="text-[10px] uppercase text-zinc-400">2200 Unearned Deferred</div>
                  <div className="font-mono tabular-nums font-bold text-purple-300">{formatCurrency(waterfall.deferredRemaining)}</div>
                </div>
                <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                  <div className="text-[10px] uppercase text-zinc-400">Deferred Revenue Earned</div>
                  <div className="font-mono tabular-nums font-bold text-emerald-300">{formatCurrency(waterfall.deferredRecognized)}</div>
                </div>
              </div>
            )}

            <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
              <form onSubmit={handleCreateSchedule} className="surface-glass border border-white/10 rounded-xl p-4 space-y-2.5 h-fit">
                <h3 className="text-xs font-bold uppercase text-zinc-300">New Amortization Schedule</h3>
                <select
                  aria-label="Schedule Type"
                  value={schedType}
                  onChange={(e) => {
                    setSchedType(e.target.value as "PREPAID_EXPENSE" | "DEFERRED_REVENUE");
                    setSchedRecAccId("");
                  }}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                >
                  <option value="PREPAID_EXPENSE">Prepaid Expense (1400 → 5xxx)</option>
                  <option value="DEFERRED_REVENUE">Deferred Revenue (2200 → 4xxx)</option>
                </select>
                <input
                  type="text"
                  placeholder="Schedule Name (e.g. Annual Insurance) *"
                  value={schedName}
                  onChange={(e) => setSchedName(e.target.value)}
                  required
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2.5 py-1.5 text-xs text-white"
                />
                <div className="grid grid-cols-2 gap-2">
                  <input
                    type="number"
                    step="0.01"
                    min="0.01"
                    placeholder="Total Amount $"
                    value={schedAmount}
                    onChange={(e) => setSchedAmount(e.target.value)}
                    required
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                  />
                  <select
                    aria-label="Amortization Method"
                    value={schedMethod}
                    onChange={(e) => setSchedMethod(e.target.value as "STRAIGHT_LINE_MONTHLY" | "DAILY_PRO_RATA")}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                  >
                    <option value="STRAIGHT_LINE_MONTHLY">Monthly Straight-Line</option>
                    <option value="DAILY_PRO_RATA">Daily Pro-Rata</option>
                  </select>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <input
                    type="date"
                    aria-label="Start Date"
                    value={schedStart}
                    onChange={(e) => setSchedStart(e.target.value)}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                  />
                  <input
                    type="date"
                    aria-label="End Date"
                    value={schedEnd}
                    onChange={(e) => setSchedEnd(e.target.value)}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                  />
                </div>
                <select
                  aria-label="Recognition Account"
                  value={schedRecAccId}
                  onChange={(e) => setSchedRecAccId(e.target.value)}
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                >
                  <option value="">Default Recognition Account...</option>
                  {(schedType === "DEFERRED_REVENUE" ? revenueAccounts : expenseAccounts).map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.code} — {a.name}
                    </option>
                  ))}
                </select>
                <Button type="submit" variant="primary" size="sm" isLoading={busy} className="w-full">
                  Create Schedule
                </Button>
              </form>

              <div className="lg:col-span-2 overflow-auto max-h-[55vh] border border-white/10 rounded-xl">
                <table className="w-full text-xs text-left">
                  <thead className="bg-zinc-900/90 text-zinc-400 uppercase text-[10px]">
                    <tr>
                      <th className="p-2.5">Schedule</th>
                      <th className="p-2.5">Term</th>
                      <th className="p-2.5 text-right">Recognized / Total</th>
                      <th className="p-2.5 text-right">Action</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-white/5">
                    {schedules.map((s) => (
                      <tr key={s.id} className="hover:bg-white/5">
                        <td className="p-2.5">
                          <div className="font-semibold text-white">
                            {s.name}{" "}
                            <Badge variant={s.status === "COMPLETED" ? "success" : s.status === "CANCELLED" ? "neutral" : "info"} size="sm">
                              {s.status}
                            </Badge>
                          </div>
                          <div className="text-[11px] text-zinc-400">
                            {s.balanceAccount?.code} → {s.recognitionAccount?.code} ({s.periodLines?.length || 0} periods)
                          </div>
                        </td>
                        <td className="p-2.5 text-zinc-300">
                          {formatDate(s.startDate)} – {formatDate(s.endDate)}
                        </td>
                        <td className="p-2.5 text-right font-mono tabular-nums">
                          <div className="text-emerald-300 font-semibold">{formatCurrency(s.recognizedAmount)}</div>
                          <div className="text-[10px] text-zinc-500">
                            of {formatCurrency(s.totalAmount)} ({formatCurrency(s.remainingAmount)} left)
                          </div>
                        </td>
                        <td className="p-2.5 text-right">
                          {s.status === "ACTIVE" && (
                            <Button
                              type="button"
                              variant="danger"
                              size="sm"
                              onClick={() => cancelAccrualSchedule(s.id).then(loadAll)}
                            >
                              Cancel
                            </Button>
                          )}
                        </td>
                      </tr>
                    ))}
                    {schedules.length === 0 && (
                      <tr>
                        <td colSpan={4} className="p-6 text-center text-zinc-500">
                          No prepaid or deferred schedules yet.
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        ) : tab === "assets" ? (
          <div className="space-y-4">
            {assetSummary && (
              <div className="grid grid-cols-1 min-[340px]:grid-cols-2 sm:grid-cols-4 gap-2 text-xs">
                <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                  <div className="text-[10px] uppercase text-zinc-400">1300 Active Cost Basis</div>
                  <div className="font-mono tabular-nums font-bold text-white">{formatCurrency(assetSummary.totalCostBasis)}</div>
                </div>
                <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                  <div className="text-[10px] uppercase text-zinc-400">1350 Book Accum Depr</div>
                  <div className="font-mono tabular-nums font-bold text-amber-300">{formatCurrency(assetSummary.accumulatedBookDepr)}</div>
                </div>
                <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                  <div className="text-[10px] uppercase text-zinc-400">Net Book Value</div>
                  <div className="font-mono tabular-nums font-bold text-emerald-300">{formatCurrency(assetSummary.netBookValue)}</div>
                </div>
                <div className="cq-card surface-glass border border-white/10 rounded-lg p-2.5">
                  <div className="text-[10px] uppercase text-zinc-400">Tax Accum Depr (M-1)</div>
                  <div className="font-mono tabular-nums font-bold text-cyan-300">{formatCurrency(assetSummary.accumulatedTaxDepr)}</div>
                </div>
              </div>
            )}

            <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
              <form onSubmit={handleCreateAsset} className="surface-glass border border-white/10 rounded-xl p-4 space-y-2.5 h-fit">
                <h3 className="text-xs font-bold uppercase text-zinc-300">Register Fixed Asset (1300)</h3>
                <input
                  type="text"
                  placeholder="Asset Name (e.g. CNC Router) *"
                  value={faName}
                  onChange={(e) => setFaName(e.target.value)}
                  required
                  className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2.5 py-1.5 text-xs text-white"
                />
                <div className="grid grid-cols-2 gap-2">
                  <select
                    aria-label="Asset Class"
                    value={faClass}
                    onChange={(e) => setFaClass(e.target.value)}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                  >
                    <option value="EQUIPMENT">Equipment</option>
                    <option value="VEHICLE">Vehicle</option>
                    <option value="FURNITURE">Furniture</option>
                    <option value="LEASEHOLD">Leasehold</option>
                  </select>
                  <input
                    type="date"
                    aria-label="Placed In Service"
                    value={faPurchaseDate}
                    onChange={(e) => setFaPurchaseDate(e.target.value)}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                  />
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <input
                    type="number"
                    step="0.01"
                    min="1"
                    placeholder="Cost Basis $"
                    value={faCost}
                    onChange={(e) => setFaCost(e.target.value)}
                    required
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                  />
                  <input
                    type="number"
                    step="0.01"
                    min="0"
                    placeholder="Salvage $"
                    value={faSalvage}
                    onChange={(e) => setFaSalvage(e.target.value)}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                  />
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <select
                    aria-label="Book Method"
                    value={faBookMethod}
                    onChange={(e) => setFaBookMethod(e.target.value as "STRAIGHT_LINE" | "DOUBLE_DECLINING")}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                  >
                    <option value="STRAIGHT_LINE">Book Straight-Line</option>
                    <option value="DOUBLE_DECLINING">Book Double Declining</option>
                  </select>
                  <input
                    type="number"
                    min="1"
                    placeholder="Life (mos)"
                    value={faLifeMonths}
                    onChange={(e) => setFaLifeMonths(e.target.value)}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                  />
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <select
                    aria-label="Tax Method"
                    value={faTaxMethod}
                    onChange={(e) => setFaTaxMethod(e.target.value)}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
                  >
                    <option value="MACRS_5YR">Tax MACRS 5-Yr</option>
                    <option value="MACRS_7YR">Tax MACRS 7-Yr</option>
                    <option value="SECTION_179">IRS Section 179</option>
                    <option value="BONUS">Bonus Depreciation</option>
                    <option value="STRAIGHT_LINE">Tax Straight-Line</option>
                  </select>
                  <input
                    type="number"
                    step="0.01"
                    min="0"
                    placeholder="§179 Amount $"
                    value={fa179}
                    onChange={(e) => setFa179(e.target.value)}
                    className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                  />
                </div>
                <Button type="submit" variant="primary" size="sm" isLoading={busy} className="w-full">
                  Add Fixed Asset
                </Button>

                {disposeAssetId && (
                  <div className="pt-3 border-t border-white/10 space-y-2">
                    <h4 className="text-[11px] font-bold uppercase text-amber-300">Dispose Asset #{disposeAssetId}</h4>
                    <input
                      type="date"
                      value={disposeDate}
                      onChange={(e) => setDisposeDate(e.target.value)}
                      className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1 text-xs text-white"
                    />
                    <input
                      type="number"
                      step="0.01"
                      min="0"
                      placeholder="Proceeds $"
                      value={disposeProceeds}
                      onChange={(e) => setDisposeProceeds(e.target.value)}
                      className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1 text-xs font-mono text-white"
                    />
                    <div className="flex gap-2">
                      <Button type="button" variant="danger" size="sm" onClick={handleDisposeAsset} isLoading={busy}>
                        Confirm Disposal
                      </Button>
                      <Button type="button" variant="ghost" size="sm" onClick={() => setDisposeAssetId(null)}>
                        Cancel
                      </Button>
                    </div>
                  </div>
                )}
              </form>

              <div className="lg:col-span-2 overflow-auto max-h-[55vh] border border-white/10 rounded-xl">
                <table className="w-full text-xs text-left">
                  <thead className="bg-zinc-900/90 text-zinc-400 uppercase text-[10px]">
                    <tr>
                      <th className="p-2.5">Asset</th>
                      <th className="p-2.5 text-right">Cost / NBV</th>
                      <th className="p-2.5 text-right">Book vs Tax Depr</th>
                      <th className="p-2.5 text-right">Action</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-white/5">
                    {assets.map((a) => (
                      <tr key={a.id} className="hover:bg-white/5">
                        <td className="p-2.5">
                          <div className="font-semibold text-white">
                            {a.assetCode} — {a.name}{" "}
                            <Badge variant={a.status === "DISPOSED" ? "neutral" : "success"} size="sm">
                              {a.status}
                            </Badge>
                          </div>
                          <div className="text-[11px] text-zinc-400">
                            {a.bookMethod} ({a.bookUsefulLifeMonths}m) • Tax: {a.taxMethod}
                          </div>
                        </td>
                        <td className="p-2.5 text-right font-mono">
                          <div className="text-white">{formatCurrency(a.costBasis)}</div>
                          <div className="text-[10px] text-emerald-300">
                            NBV {formatCurrency(a.costBasis - a.accumulatedBookDepr)}
                          </div>
                        </td>
                        <td className="p-2.5 text-right font-mono">
                          <div className="text-amber-300">Book {formatCurrency(a.accumulatedBookDepr)}</div>
                          <div className="text-[10px] text-cyan-300">Tax {formatCurrency(a.accumulatedTaxDepr)}</div>
                        </td>
                        <td className="p-2.5 text-right">
                          {a.status !== "DISPOSED" && (
                            <Button
                              type="button"
                              variant="danger"
                              size="sm"
                              onClick={() => setDisposeAssetId(a.id)}
                            >
                              Dispose
                            </Button>
                          )}
                        </td>
                      </tr>
                    ))}
                    {assets.length === 0 && (
                      <tr>
                        <td colSpan={4} className="p-6 text-center text-zinc-500">
                          No fixed assets registered yet.
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        ) : (
          <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
            <form onSubmit={handleCreateLoan} className="surface-glass border border-white/10 rounded-xl p-4 space-y-2.5 h-fit">
              <h3 className="text-xs font-bold uppercase text-zinc-300">Add Loan / Credit Line (2510)</h3>
              <input
                type="text"
                placeholder="Loan Name (e.g. SBA Note) *"
                value={loanName}
                onChange={(e) => setLoanName(e.target.value)}
                required
                className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2.5 py-1.5 text-xs text-white"
              />
              <input
                type="text"
                placeholder="Lender Name"
                value={lenderName}
                onChange={(e) => setLenderName(e.target.value)}
                className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2.5 py-1.5 text-xs text-white"
              />
              <div className="grid grid-cols-1 min-[420px]:grid-cols-3 gap-2">
                <input
                  type="number"
                  step="0.01"
                  min="1"
                  placeholder="Principal $"
                  value={loanPrincipal}
                  onChange={(e) => setLoanPrincipal(e.target.value)}
                  required
                  className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                />
                <input
                  type="number"
                  step="0.01"
                  min="0"
                  placeholder="APR %"
                  value={loanRatePct}
                  onChange={(e) => setLoanRatePct(e.target.value)}
                  className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                />
                <input
                  type="number"
                  min="1"
                  placeholder="Months"
                  value={loanTerm}
                  onChange={(e) => setLoanTerm(e.target.value)}
                  className="bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs font-mono text-white"
                />
              </div>
              <input
                type="date"
                aria-label="Loan Origination Date"
                value={loanStartDate}
                onChange={(e) => setLoanStartDate(e.target.value)}
                className="w-full bg-zinc-950 border border-zinc-800 rounded-lg px-2 py-1.5 text-xs text-white"
              />
              <Button type="submit" variant="primary" size="sm" isLoading={busy} className="w-full">
                Create Loan Schedule
              </Button>
            </form>

            <div className="lg:col-span-2 space-y-3 max-h-[60vh] overflow-auto">
              {loans.map((ln) => (
                <div key={ln.id} className="surface-glass border border-white/10 rounded-xl p-3 space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <div className="font-bold text-white text-xs">
                        {ln.loanNumber} — {ln.name}{" "}
                        <Badge variant={ln.status === "PAID_OFF" ? "success" : "info"} size="sm">
                          {ln.status}
                        </Badge>
                      </div>
                      <div className="text-[11px] text-zinc-400">
                        {ln.lenderName || "Lender"} • {(ln.annualInterestRateBps / 100).toFixed(2)}% APR • Monthly:{" "}
                        {formatCurrency(ln.monthlyPayment)}
                      </div>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono font-bold text-amber-300 text-xs">
                        Remaining: {formatCurrency(ln.remainingPrincipal)}
                      </span>
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        onClick={() => setExpandedLoanId(expandedLoanId === ln.id ? null : ln.id)}
                      >
                        {expandedLoanId === ln.id ? "Hide Schedule" : "Schedule"}
                      </Button>
                      <Button
                        type="button"
                        variant="danger"
                        size="sm"
                        onClick={() => deleteLoan(ln.id).then(loadAll).catch((e) => setError(e.message))}
                      >
                        Delete
                      </Button>
                    </div>
                  </div>
                  {expandedLoanId === ln.id && ln.scheduleLines && (
                    <div className="overflow-auto max-h-48 border border-white/10 rounded-lg">
                      <table className="w-full text-[11px] text-left">
                        <thead className="bg-zinc-900/90 text-zinc-400 uppercase">
                          <tr>
                            <th className="p-1.5">#</th>
                            <th className="p-1.5">Due Date</th>
                            <th className="p-1.5 text-right">Principal</th>
                            <th className="p-1.5 text-right">Interest</th>
                            <th className="p-1.5 text-right">Ending</th>
                            <th className="p-1.5 text-right">Action</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-white/5">
                          {ln.scheduleLines.map((sl) => (
                            <tr key={sl.id}>
                              <td className="p-1.5 text-zinc-400">{sl.paymentNumber}</td>
                              <td className="p-1.5 text-zinc-300">{formatDate(sl.dueDate)}</td>
                              <td className="p-1.5 text-right font-mono text-white">{formatCurrency(sl.principalAmount)}</td>
                              <td className="p-1.5 text-right font-mono text-amber-300">{formatCurrency(sl.interestAmount)}</td>
                              <td className="p-1.5 text-right font-mono text-zinc-400">{formatCurrency(sl.endingBalance)}</td>
                              <td className="p-1.5 text-right">
                                {sl.status === "PAID" ? (
                                  <Badge variant="success" size="sm">PAID</Badge>
                                ) : (
                                  <Button type="button" variant="primary" size="sm" onClick={() => handlePayLoanLine(sl.id)}>
                                    Post Payment
                                  </Button>
                                )}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </div>
              ))}
              {loans.length === 0 && (
                <div className="p-6 text-center text-zinc-500 border border-white/10 rounded-xl text-xs">
                  No loan amortization schedules created yet.
                </div>
              )}
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}
