import { useState, useEffect, useCallback, useMemo } from "react";
import { Modal } from "./ui/Modal";
import { Button } from "./ui/Button";
import { Badge } from "./ui/Badge";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import type {
  AccrualSchedule,
  AccrualWaterfallSummary,
  BankTransaction,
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
  downloadFixedAssetsExport,
  downloadLoansExport,
  getAccrualSchedules,
  getFixedAssets,
  getLoans,
  getTransactions,
  payoffLoan,
  postDueAccruals,
  postMonthlyAssetDepreciation,
  recordLoanPayment,
  reverseAccrualLine,
  reverseAssetDepreciation,
  reverseLoanPayment,
} from "../services/api";
import { formatCurrency } from "../utils/formatCurrency";
import { formatDate, toLocalISODate } from "../utils/dateUtils";

export interface AccrualPrefillExpense {
  id: number;
  vendor: string;
  description: string;
  amount: number;
  date: string;
}

interface AccrualHubModalProps {
  isOpen: boolean;
  suspended?: boolean;
  inline?: boolean;
  onClose: () => void;
  accounts: ChartAccount[];
  initialTab?: "accruals" | "assets" | "loans";
  prefillExpense?: AccrualPrefillExpense | null;
  onPrefillConsumed?: () => void;
  onUpdated?: () => void;
}

export default function AccrualHubModal({
  isOpen,
  suspended = false,
  inline = false,
  onClose,
  accounts,
  initialTab,
  prefillExpense = null,
  onPrefillConsumed,
  onUpdated,
}: AccrualHubModalProps) {
  const [tab, setTab] = useState<"accruals" | "assets" | "loans">(initialTab || "accruals");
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

  const prefillDateClean =
    prefillExpense?.date && prefillExpense.date.length >= 10
      ? prefillExpense.date.slice(0, 10)
      : toLocalISODate(new Date());
  const prefillLabel = prefillExpense
    ? [prefillExpense.vendor, prefillExpense.description].filter(Boolean).join(" — ")
    : "";

  // New Accrual Schedule form
  const [schedType, setSchedType] = useState<"PREPAID_EXPENSE" | "DEFERRED_REVENUE">("PREPAID_EXPENSE");
  const [schedName, setSchedName] = useState(prefillLabel);
  const [schedAmount, setSchedAmount] = useState(
    prefillExpense && prefillExpense.amount > 0 ? String(prefillExpense.amount.toFixed(2)) : ""
  );
  const [schedStart, setSchedStart] = useState(prefillDateClean);
  const [schedEnd, setSchedEnd] = useState(() => {
    const base = new Date(prefillDateClean + "T00:00:00");
    if (Number.isNaN(base.getTime())) return toLocalISODate(new Date());
    base.setFullYear(base.getFullYear() + 1);
    return toLocalISODate(base);
  });
  const [schedMethod, setSchedMethod] = useState<"STRAIGHT_LINE_MONTHLY" | "DAILY_PRO_RATA">("STRAIGHT_LINE_MONTHLY");
  const [schedRecAccId, setSchedRecAccId] = useState("");
  const [schedSourceId, setSchedSourceId] = useState<number | undefined>(prefillExpense?.id);
  const [reclassifySource, setReclassifySource] = useState(Boolean(prefillExpense));
  const [expandedScheduleId, setExpandedScheduleId] = useState<number | null>(null);

  // New Fixed Asset form
  const [faName, setFaName] = useState(prefillLabel);
  const [faClass, setFaClass] = useState("EQUIPMENT");
  const [faPurchaseDate, setFaPurchaseDate] = useState(prefillDateClean);
  const [faCost, setFaCost] = useState(
    prefillExpense && prefillExpense.amount > 0 ? String(prefillExpense.amount.toFixed(2)) : ""
  );
  const [faSalvage, setFaSalvage] = useState("0");
  const [faBookMethod, setFaBookMethod] = useState<"STRAIGHT_LINE" | "DOUBLE_DECLINING">("STRAIGHT_LINE");
  const [faLifeMonths, setFaLifeMonths] = useState("60");
  const [faTaxMethod, setFaTaxMethod] = useState("MACRS_5YR");
  const [fa179, setFa179] = useState("0");
  const [faSourceExpenseId, setFaSourceExpenseId] = useState<number | undefined>(prefillExpense?.id);
  const [capitalizeFromExpense, setCapitalizeFromExpense] = useState(Boolean(prefillExpense));
  const [expandedAssetId, setExpandedAssetId] = useState<number | null>(null);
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

  // Loan Payment Confirmation Panel
  const [payingLine, setPayingLine] = useState<{ loanId: number; lineId: number; dueDate: string } | null>(null);
  const [payDate, setPayDate] = useState(toLocalISODate(new Date()));
  const [payBankAccId, setPayBankAccId] = useState<string>("");
  const [payBankTxId, setPayBankTxId] = useState<string>("");
  const [unlinkedBankTxs, setUnlinkedBankTxs] = useState<BankTransaction[]>([]);

  // Early Loan Payoff Panel
  const [payoffLoanId, setPayoffLoanId] = useState<number | null>(null);
  const [payoffDate, setPayoffDate] = useState(toLocalISODate(new Date()));
  const [payoffInterest, setPayoffInterest] = useState("0");
  const [payoffPenalty, setPayoffPenalty] = useState("0");
  const [payoffBankAccId, setPayoffBankAccId] = useState<string>("");

  const expenseAccounts = useMemo(
    () => accounts.filter((a) => a.active && a.type === "EXPENSE"),
    [accounts]
  );
  const revenueAccounts = useMemo(
    () => accounts.filter((a) => a.active && a.type === "REVENUE"),
    [accounts]
  );
  const bankAccounts = useMemo(
    () =>
      accounts.filter(
        (a) =>
          a.active &&
          (a.subType === "BANK" ||
            a.subType === "SAVINGS" ||
            a.subType === "CASH" ||
            a.code.startsWith("10"))
      ),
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
    if (!isOpen) return;
    let active = true;
    void Promise.resolve().then(() => {
      if (active) void loadAll();
    });
    return () => {
      active = false;
    };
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
        sourceType: schedSourceId ? "EXPENSE" : undefined,
        sourceId: schedSourceId,
        reclassifySource: schedSourceId ? reclassifySource : undefined,
        totalAmount: amt,
        startDate: schedStart,
        endDate: schedEnd,
        method: schedMethod,
        recognitionAccountId: schedRecAccId ? Number(schedRecAccId) : undefined,
      });
      setSchedName("");
      setSchedAmount("");
      setSchedSourceId(undefined);
      setReclassifySource(false);
      onPrefillConsumed?.();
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

  const handleReverseAccrualPeriod = async (lineId: number) => {
    if (typeof reverseAccrualLine !== "function") return;
    setBusy(true);
    setError(null);
    try {
      await reverseAccrualLine(lineId);
      setBanner("Accrual period entry reversed.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to reverse accrual line");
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
        sourceExpenseId: faSourceExpenseId,
        capitalizeFromExpense: faSourceExpenseId ? capitalizeFromExpense : undefined,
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
      setFaSourceExpenseId(undefined);
      setCapitalizeFromExpense(false);
      onPrefillConsumed?.();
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

  const handleReverseDepreciation = async (entryId: number) => {
    if (typeof reverseAssetDepreciation !== "function") return;
    setBusy(true);
    setError(null);
    try {
      await reverseAssetDepreciation(entryId);
      setBanner("Depreciation entry reversed.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to reverse depreciation entry");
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

  const openPayLoanPanel = async (loan: LoanAccount, lineId: number, dueDate: string) => {
    const cleanDue = dueDate && dueDate.length >= 10 ? dueDate.slice(0, 10) : toLocalISODate(new Date());
    setPayingLine({ loanId: loan.id, lineId, dueDate: cleanDue });
    setPayDate(cleanDue);
    const defaultBank =
      loan.paymentBankAccountId ? String(loan.paymentBankAccountId) : bankAccounts[0] ? String(bankAccounts[0].id) : "";
    setPayBankAccId(defaultBank);
    setPayBankTxId("");
    if (typeof getTransactions === "function") {
      try {
        const res = await getTransactions({ status: "UNLINKED", limit: 50 });
        setUnlinkedBankTxs((res.transactions || []).filter((t) => t.amount < 0));
      } catch {
        setUnlinkedBankTxs([]);
      }
    }
  };

  const handleConfirmLoanPayment = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!payingLine) return;
    setBusy(true);
    setError(null);
    try {
      await recordLoanPayment(payingLine.lineId, {
        paidDate: payDate || undefined,
        paymentBankAccountId: payBankAccId ? Number(payBankAccId) : undefined,
        bankTransactionId: payBankTxId ? Number(payBankTxId) : undefined,
      });
      setPayingLine(null);
      setBanner("Loan payment split into Principal (2510) + Interest (5710).");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to post loan payment");
    } finally {
      setBusy(false);
    }
  };

  const handleReverseLoanLine = async (lineId: number) => {
    if (typeof reverseLoanPayment !== "function") return;
    setBusy(true);
    setError(null);
    try {
      await reverseLoanPayment(lineId);
      setBanner("Loan schedule payment reversed.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to reverse loan payment");
    } finally {
      setBusy(false);
    }
  };

  const handleConfirmPayoff = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!payoffLoanId || typeof payoffLoan !== "function") return;
    setBusy(true);
    setError(null);
    try {
      await payoffLoan(payoffLoanId, {
        payoffDate,
        prepayInterest: parseFloat(payoffInterest) || 0,
        prepayPenalty: parseFloat(payoffPenalty) || 0,
        paymentBankAccountId: payoffBankAccId ? Number(payoffBankAccId) : undefined,
      });
      setPayoffLoanId(null);
      setBanner("Loan paid off and remaining schedule closed.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to complete loan payoff");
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
              <>
                <Button type="button" variant="primary" size="sm" glow onClick={handlePostDepreciation} isLoading={busy}>
                  Post Monthly Depreciation
                </Button>
                {typeof downloadFixedAssetsExport === "function" && (
                  <>
                    <Button type="button" variant="secondary" size="sm" onClick={() => downloadFixedAssetsExport("csv")}>
                      CSV
                    </Button>
                    <Button type="button" variant="secondary" size="sm" onClick={() => downloadFixedAssetsExport("xlsx")}>
                      XLSX
                    </Button>
                  </>
                )}
              </>
            )}
            {tab === "loans" && typeof downloadLoansExport === "function" && (
              <>
                <Button type="button" variant="secondary" size="sm" onClick={() => downloadLoansExport("csv")}>
                  CSV
                </Button>
                <Button type="button" variant="secondary" size="sm" onClick={() => downloadLoansExport("xlsx")}>
                  XLSX
                </Button>
              </>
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
                {schedSourceId && (
                  <div className="p-2 rounded-lg bg-cyan-500/10 border border-cyan-500/30 text-[11px] text-cyan-200 space-y-1">
                    <div>Prefilled from Expense #{schedSourceId}</div>
                    <label className="flex items-center gap-1.5 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={reclassifySource}
                        onChange={(e) => setReclassifySource(e.target.checked)}
                      />
                      <span>Reclassify source expense to Prepaid (1400)</span>
                    </label>
                  </div>
                )}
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

              <div className="lg:col-span-2 overflow-auto max-h-[55vh] border border-white/10 rounded-xl space-y-1">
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
                      <tr key={s.id} className="hover:bg-white/5 align-top">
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
                          {expandedScheduleId === s.id && s.periodLines && s.periodLines.length > 0 && (
                            <div className="mt-2 border border-white/10 rounded-lg divide-y divide-white/5 bg-black/40">
                              {s.periodLines.map((pl) => (
                                <div key={pl.id} className="px-2 py-1 flex items-center justify-between gap-2 text-[11px]">
                                  <span className="font-mono text-zinc-300">
                                    #{pl.periodIndex} • {formatDate(pl.periodEndDate)}
                                  </span>
                                  <div className="flex items-center gap-2">
                                    <span className="font-mono text-white">{formatCurrency(pl.amount)}</span>
                                    <Badge variant={pl.status === "POSTED" ? "success" : "neutral"} size="sm">
                                      {pl.status}
                                    </Badge>
                                    {pl.status === "POSTED" && (
                                      <Button
                                        type="button"
                                        variant="secondary"
                                        size="sm"
                                        onClick={() => void handleReverseAccrualPeriod(pl.id)}
                                      >
                                        Reverse
                                      </Button>
                                    )}
                                  </div>
                                </div>
                              ))}
                            </div>
                          )}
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
                        <td className="p-2.5 text-right space-x-1">
                          {s.periodLines && s.periodLines.length > 0 && (
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              onClick={() => setExpandedScheduleId(expandedScheduleId === s.id ? null : s.id)}
                            >
                              {expandedScheduleId === s.id ? "Hide" : "Periods"}
                            </Button>
                          )}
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
                {faSourceExpenseId && (
                  <div className="p-2 rounded-lg bg-cyan-500/10 border border-cyan-500/30 text-[11px] text-cyan-200 space-y-1">
                    <div>Prefilled from Expense #{faSourceExpenseId}</div>
                    <label className="flex items-center gap-1.5 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={capitalizeFromExpense}
                        onChange={(e) => setCapitalizeFromExpense(e.target.checked)}
                      />
                      <span>Capitalize from Expense (CR 5xxx → DR 1300)</span>
                    </label>
                  </div>
                )}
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
                      <tr key={a.id} className="hover:bg-white/5 align-top">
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
                          {expandedAssetId === a.id && a.depreciationEntries && a.depreciationEntries.length > 0 && (
                            <div className="mt-2 border border-white/10 rounded-lg divide-y divide-white/5 bg-black/40">
                              {a.depreciationEntries.map((de) => (
                                <div key={de.id} className="px-2 py-1 flex items-center justify-between gap-2 text-[11px]">
                                  <span className="font-mono text-zinc-300">{formatDate(de.periodEndDate)}</span>
                                  <div className="flex items-center gap-2">
                                    <span className="font-mono text-amber-300">Book {formatCurrency(de.bookAmount)}</span>
                                    <Badge variant={de.status === "POSTED" ? "success" : "neutral"} size="sm">
                                      {de.status}
                                    </Badge>
                                    {de.status === "POSTED" && (
                                      <Button
                                        type="button"
                                        variant="secondary"
                                        size="sm"
                                        onClick={() => void handleReverseDepreciation(de.id)}
                                      >
                                        Reverse
                                      </Button>
                                    )}
                                  </div>
                                </div>
                              ))}
                            </div>
                          )}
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
                        <td className="p-2.5 text-right space-x-1">
                          {a.depreciationEntries && a.depreciationEntries.length > 0 && (
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              onClick={() => setExpandedAssetId(expandedAssetId === a.id ? null : a.id)}
                            >
                              {expandedAssetId === a.id ? "Hide" : "Entries"}
                            </Button>
                          )}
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
                      {ln.status === "ACTIVE" && (
                        <Button
                          type="button"
                          variant="secondary"
                          size="sm"
                          onClick={() => {
                            setPayoffLoanId(payoffLoanId === ln.id ? null : ln.id);
                            setPayoffBankAccId(
                              ln.paymentBankAccountId
                                ? String(ln.paymentBankAccountId)
                                : bankAccounts[0]
                                  ? String(bankAccounts[0].id)
                                  : ""
                            );
                          }}
                        >
                          Early Payoff
                        </Button>
                      )}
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

                  {payoffLoanId === ln.id && (
                    <form onSubmit={handleConfirmPayoff} className="p-2.5 rounded-lg bg-amber-500/10 border border-amber-500/30 grid grid-cols-1 sm:grid-cols-4 gap-2 text-xs items-end">
                      <div>
                        <label className="block text-[10px] text-zinc-300 mb-0.5">Payoff Date</label>
                        <input
                          type="date"
                          value={payoffDate}
                          onChange={(e) => setPayoffDate(e.target.value)}
                          className="w-full bg-zinc-950 border border-zinc-800 rounded px-2 py-1 text-xs text-white"
                        />
                      </div>
                      <div>
                        <label className="block text-[10px] text-zinc-300 mb-0.5">Accrued Interest $</label>
                        <input
                          type="number"
                          step="0.01"
                          min="0"
                          value={payoffInterest}
                          onChange={(e) => setPayoffInterest(e.target.value)}
                          className="w-full bg-zinc-950 border border-zinc-800 rounded px-2 py-1 text-xs font-mono text-white"
                        />
                      </div>
                      <div>
                        <label className="block text-[10px] text-zinc-300 mb-0.5">Penalty $</label>
                        <input
                          type="number"
                          step="0.01"
                          min="0"
                          value={payoffPenalty}
                          onChange={(e) => setPayoffPenalty(e.target.value)}
                          className="w-full bg-zinc-950 border border-zinc-800 rounded px-2 py-1 text-xs font-mono text-white"
                        />
                      </div>
                      <div className="flex gap-1.5">
                        <Button type="submit" variant="primary" size="sm" isLoading={busy}>
                          Confirm Payoff
                        </Button>
                        <Button type="button" variant="ghost" size="sm" onClick={() => setPayoffLoanId(null)}>
                          Cancel
                        </Button>
                      </div>
                    </form>
                  )}

                  {expandedLoanId === ln.id && ln.scheduleLines && (
                    <div className="space-y-2">
                      {payingLine && payingLine.loanId === ln.id && (
                        <form onSubmit={handleConfirmLoanPayment} className="p-2.5 rounded-lg bg-emerald-500/10 border border-emerald-500/30 grid grid-cols-1 sm:grid-cols-4 gap-2 text-xs items-end">
                          <div>
                            <label className="block text-[10px] text-zinc-300 mb-0.5">Paid Date</label>
                            <input
                              type="date"
                              aria-label="Payment Paid Date"
                              value={payDate}
                              onChange={(e) => setPayDate(e.target.value)}
                              className="w-full bg-zinc-950 border border-zinc-800 rounded px-2 py-1 text-xs text-white"
                            />
                          </div>
                          <div>
                            <label className="block text-[10px] text-zinc-300 mb-0.5">Bank Account</label>
                            <select
                              aria-label="Payment Bank Account"
                              value={payBankAccId}
                              onChange={(e) => setPayBankAccId(e.target.value)}
                              className="w-full bg-zinc-950 border border-zinc-800 rounded px-2 py-1 text-xs text-white"
                            >
                              <option value="">Default (1010 Checking)</option>
                              {bankAccounts.map((ba) => (
                                <option key={ba.id} value={String(ba.id)}>
                                  {ba.code} — {ba.name}
                                </option>
                              ))}
                            </select>
                          </div>
                          <div>
                            <label className="block text-[10px] text-zinc-300 mb-0.5">Match Bank Tx (opt)</label>
                            <select
                              aria-label="Match Bank Transaction"
                              value={payBankTxId}
                              onChange={(e) => setPayBankTxId(e.target.value)}
                              className="w-full bg-zinc-950 border border-zinc-800 rounded px-2 py-1 text-xs text-white"
                            >
                              <option value="">None</option>
                              {unlinkedBankTxs.map((bt) => (
                                <option key={bt.id} value={String(bt.id)}>
                                  {formatDate(bt.date)} • {bt.description} ({formatCurrency(bt.amount)})
                                </option>
                              ))}
                            </select>
                          </div>
                          <div className="flex gap-1.5">
                            <Button type="submit" variant="primary" size="sm" isLoading={busy}>
                              Confirm Payment
                            </Button>
                            <Button type="button" variant="ghost" size="sm" onClick={() => setPayingLine(null)}>
                              Cancel
                            </Button>
                          </div>
                        </form>
                      )}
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
                                <td className="p-1.5 text-right space-x-1">
                                  {sl.status === "PAID" ? (
                                    <>
                                      <Badge variant="success" size="sm">PAID</Badge>
                                      <Button
                                        type="button"
                                        variant="secondary"
                                        size="sm"
                                        onClick={() => void handleReverseLoanLine(sl.id)}
                                      >
                                        Reverse
                                      </Button>
                                    </>
                                  ) : (
                                    <Button
                                      type="button"
                                      variant="primary"
                                      size="sm"
                                      onClick={() => void openPayLoanPanel(ln, sl.id, sl.dueDate)}
                                    >
                                      Post Payment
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
