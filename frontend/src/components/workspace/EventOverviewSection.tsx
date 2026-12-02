import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  APAgingReport,
  ARAgingReport,
  CashFlowReport,
  ChartAccount,
  LedgerSummary,
  ProfitLossReport,
  TieOutDiagnostics,
  VendorSpendReport,
} from "../../types/models";
import {
  getAPAgingReport,
  getARAgingReport,
  getCashFlowReport,
  getProfitLoss,
  getSummary,
  getTieOutDiagnostics,
  getVendorSpendReport,
} from "../../services/api";
import { formatCurrency } from "../../utils/formatCurrency";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatMonthLabel } from "../reports/reportHelpers";
import type { ReportTab } from "../ReportsModal";
import { Badge } from "../ui/Badge";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import { useLiveEvent } from "../../utils/useLiveSync";
import { RealAccountPickerPopover, RealDatePresetPopover } from "./EventDateAndAccountFilters";
import { OnboardingChecklistCard } from "./OnboardingChecklistCard";

export type OverviewChartMode = "cashflow" | "net" | "net_profit" | "categories" | "aging";

interface ProfitTrendPoint {
  period: string;
  periodLabel: string;
  revenue: number;
  expenses: number;
  netProfit: number;
}

const CATEGORY_PALETTE = [
  "#10b981",
  "#06b6d4",
  "#3b82f6",
  "#a855f7",
  "#f59e0b",
  "#f43f5e",
  "#71717a",
];

function formatCompactMoney(val: number): string {
  if (Math.abs(val) < 0.005) return "$0";
  const abs = Math.abs(val);
  if (abs >= 1_000_000) return `${val < 0 ? "-" : ""}$${(abs / 1_000_000).toFixed(1)}M`;
  if (abs >= 1_000) return `${val < 0 ? "-" : ""}$${(abs / 1_000).toFixed(abs >= 10_000 ? 0 : 1)}k`;
  return `${val < 0 ? "-" : ""}$${abs.toFixed(0)}`;
}

interface EventOverviewSectionProps {
  accounts: ChartAccount[];
  isAccountsLoading: boolean;
  startDate: string;
  endDate: string;
  setStartDate: (date: string) => void;
  setEndDate: (date: string) => void;
  activeAccountId: number | null;
  setActiveAccountId: (id: number | null) => void;
  basis: "ACCRUAL" | "CASH";
  setBasis: (basis: "ACCRUAL" | "CASH") => void;
  booksClosedDate: string;
  refreshTrigger: number;
  onManageAccounts: () => void;
  onSelectCategoryAccount: (accountId: number) => void;
  onSelectAccountForLedger?: (accountId: number) => void;
  docsNeedReviewCount?: number;
  onOpenDocumentsReview?: () => void;
  onOpenLedgerNeedsAttention: () => void;
  onOpenInvoices?: () => void;
  onOpenBills?: () => void;
  onOpenReportTab?: (tab: ReportTab) => void;
  onOpenLedgerUncategorized?: () => void;
  settings?: Record<string, string>;
  onOpenSettings?: () => void;
  onOpenUpload?: () => void;
  onSeedDemo?: () => Promise<void> | void;
  onSettingsUpdated?: () => void;
}

export function EventOverviewSection({
  accounts,
  isAccountsLoading,
  startDate,
  endDate,
  setStartDate,
  setEndDate,
  activeAccountId,
  setActiveAccountId,
  basis,
  setBasis,
  booksClosedDate,
  refreshTrigger,
  onManageAccounts,
  onSelectCategoryAccount,
  onSelectAccountForLedger,
  docsNeedReviewCount = 0,
  onOpenDocumentsReview,
  onOpenLedgerNeedsAttention,
  onOpenInvoices,
  onOpenBills,
  onOpenReportTab,
  onOpenLedgerUncategorized,
  settings,
  onOpenSettings,
  onOpenUpload,
  onSeedDemo,
  onSettingsUpdated,
}: EventOverviewSectionProps) {
  const [summary, setSummary] = useState<LedgerSummary | null>(null);
  const [cashFlow, setCashFlow] = useState<CashFlowReport | null>(null);
  const [plReport, setPlReport] = useState<ProfitLossReport | null>(null);
  const [arAging, setArAging] = useState<ARAgingReport | null>(null);
  const [apAging, setApAging] = useState<APAgingReport | null>(null);
  const [vendorSpend, setVendorSpend] = useState<VendorSpendReport | null>(null);
  const [tieOut, setTieOut] = useState<TieOutDiagnostics | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [chartMode, setChartMode] = useState<OverviewChartMode>("cashflow");
  const [chartExpanded, setChartExpanded] = useState(true);
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null);
  const [profitTrendPoints, setProfitTrendPoints] = useState<ProfitTrendPoint[]>([]);
  const [isLoadingProfitTrend, setIsLoadingProfitTrend] = useState(false);

  const reqIdRef = useRef(0);

  const loadOverviewData = useCallback(
    async (silent = false) => {
      const reqId = ++reqIdRef.current;
      if (!silent) setIsLoading(true);
      try {
        const asOfDate = endDate || undefined;
        const [sumRes, cfRes, plRes, arRes, apRes, vendorRes, tieRes] = await Promise.allSettled([
          getSummary({
            startDate: startDate || undefined,
            endDate: endDate || undefined,
            accountId: activeAccountId === null ? undefined : activeAccountId,
            basis,
          }),
          getCashFlowReport({
            startDate: startDate || undefined,
            endDate: endDate || undefined,
            basis,
          }),
          getProfitLoss(startDate, endDate, basis),
          getARAgingReport({ asOfDate, basis }),
          getAPAgingReport({ asOfDate, basis }),
          getVendorSpendReport({
            startDate: startDate || undefined,
            endDate: endDate || undefined,
          }),
          getTieOutDiagnostics({ asOfDate, basis }),
        ]);
        if (reqId !== reqIdRef.current) return;
        if (sumRes.status === "fulfilled" && sumRes.value) setSummary(sumRes.value);
        if (cfRes.status === "fulfilled" && cfRes.value) setCashFlow(cfRes.value);
        if (plRes.status === "fulfilled" && plRes.value) setPlReport(plRes.value);
        if (arRes.status === "fulfilled" && arRes.value) setArAging(arRes.value);
        if (apRes.status === "fulfilled" && apRes.value) setApAging(apRes.value);
        if (vendorRes.status === "fulfilled" && vendorRes.value) setVendorSpend(vendorRes.value);
        if (tieRes.status === "fulfilled" && tieRes.value) setTieOut(tieRes.value);
      } finally {
        if (reqId === reqIdRef.current) setIsLoading(false);
      }
    },
    [startDate, endDate, activeAccountId, basis]
  );

  useEffect(() => {
    let active = true;
    void Promise.resolve().then(() => {
      if (active) void loadOverviewData(false);
    });
    return () => {
      active = false;
    };
  }, [loadOverviewData, refreshTrigger]);

  useLiveEvent(
    [
      "TRANSACTIONS_UPDATED",
      "EXPENSES_UPDATED",
      "INVOICES_UPDATED",
      "RECONCILIATION_UPDATED",
      "ACCOUNTS_UPDATED",
      "QUEUE_UPDATED",
    ],
    () => {
      void loadOverviewData(true);
    }
  );

  const netIncomeValue = summary
    ? summary.netIncome ?? summary.totalIncome - summary.totalExpenses
    : 0;

  const netMarginPercent = useMemo(() => {
    if (!summary || summary.totalIncome <= 0) return null;
    return (netIncomeValue / summary.totalIncome) * 100;
  }, [summary, netIncomeValue]);

  const unlinkedTotal = summary ? summary.unlinkedTxCount + summary.unlinkedExpCount : 0;
  const uncategorizedTotal = plReport
    ? (plReport.uncategorizedTxCount ?? 0) + (plReport.uncategorizedExpCount ?? 0)
    : 0;

  const missingW9Count = useMemo(() => {
    const vendors = vendorSpend?.vendors ?? [];
    return vendors.filter(
      (v) => (v.reportable1099Nec || v.requires1099Nec || v.requires1099) && v.w9Status !== "ON_FILE"
    ).length;
  }, [vendorSpend]);

  const tieOutIssuesCount = useMemo(() => {
    if (!tieOut) return 0;
    const failed = tieOut.checks?.filter((c) => !c.passed).length ?? 0;
    return failed || (tieOut.errorCount ?? 0) + (tieOut.warningCount ?? 0);
  }, [tieOut]);

  const periods = useMemo(() => cashFlow?.periods ?? [], [cashFlow]);

  const cashAndCardAccounts = useMemo(
    () =>
      accounts.filter(
        (a) =>
          a.active &&
          ["BANK", "SAVINGS", "CASH", "CREDIT_CARD", "LINE_OF_CREDIT", "CLEARING"].includes(
            (a.subType || "").toUpperCase()
          )
      ),
    [accounts]
  );

  // Lazy-fetch monthly Profit & Loss buckets only when "net_profit" trend mode is active
  useEffect(() => {
    if (chartMode !== "net_profit") return;
    let active = true;
    void Promise.resolve().then(async () => {
      if (!active) return;
      setIsLoadingProfitTrend(true);
      try {
        const monthKeys: string[] = [];
        for (const p of periods) {
          const ym = p.period.slice(0, 7);
          if (/^\d{4}-\d{2}$/.test(ym) && !monthKeys.includes(ym)) {
            monthKeys.push(ym);
          }
        }
        if (monthKeys.length === 0 && startDate && endDate) {
          const sY = Number(startDate.slice(0, 4));
          const sM = Number(startDate.slice(5, 7));
          const eY = Number(endDate.slice(0, 4));
          const eM = Number(endDate.slice(5, 7));
          if (sY && sM && eY && eM) {
            let y = sY;
            let m = sM;
            while ((y < eY || (y === eY && m <= eM)) && monthKeys.length < 12) {
              monthKeys.push(`${y}-${String(m).padStart(2, "0")}`);
              m += 1;
              if (m > 12) {
                m = 1;
                y += 1;
              }
            }
          }
        }
        const slice = monthKeys.slice(-12);
        const results = await Promise.allSettled(
          slice.map(async (ym) => {
            const [yStr, mStr] = ym.split("-");
            const y = Number(yStr);
            const m = Number(mStr);
            const lastDay = new Date(Date.UTC(y, m, 0)).getUTCDate();
            const mStart = `${ym}-01`;
            const mEnd = `${ym}-${String(lastDay).padStart(2, "0")}`;
            const rep = await getProfitLoss(mStart, mEnd, basis);
            return {
              period: ym,
              periodLabel: formatMonthLabel(ym),
              revenue: rep?.totalRevenue ?? 0,
              expenses: rep?.totalExpenses ?? 0,
              netProfit: rep?.netIncome ?? (rep?.totalRevenue ?? 0) - (rep?.totalExpenses ?? 0),
            };
          })
        );
        if (!active) return;
        const pts: ProfitTrendPoint[] = [];
        for (const r of results) {
          if (r.status === "fulfilled") pts.push(r.value);
        }
        setProfitTrendPoints(pts);
      } finally {
        if (active) setIsLoadingProfitTrend(false);
      }
    });
    return () => {
      active = false;
    };
  }, [chartMode, periods, startDate, endDate, basis]);

  const periodVelocity = useMemo(() => {
    let surplus = 0;
    let burn = 0;
    for (const p of periods) {
      if (p.netCashFlow >= 0) surplus++;
      else burn++;
    }
    return { surplus, burn };
  }, [periods]);

  const categoryRows = useMemo(() => {
    const lines = plReport?.expenses ?? [];
    const sorted = [...lines]
      .filter((l) => Math.abs(l.total) > 0)
      .sort((a, b) => Math.abs(b.total) - Math.abs(a.total))
      .slice(0, 8);
    const total = sorted.reduce((acc, l) => acc + Math.abs(l.total), 0) || 1;
    return sorted.map((l, idx) => ({
      accountId: l.accountId,
      code: l.accountCode,
      name: l.accountName,
      amount: Math.abs(l.total),
      sharePct: Math.round((Math.abs(l.total) / total) * 100),
      barHex: CATEGORY_PALETTE[idx % CATEGORY_PALETTE.length],
    }));
  }, [plReport]);

  const agingComparisonRows = useMemo(() => {
    const bucketNames =
      arAging?.buckets?.map((b) => b.bucketName) ??
      apAging?.buckets?.map((b) => b.bucketName) ??
      [];
    return bucketNames.map((name) => {
      const ar = arAging?.buckets?.find((b) => b.bucketName === name);
      const ap = apAging?.buckets?.find((b) => b.bucketName === name);
      return {
        bucketName: name,
        arAmount: ar?.totalAmount ?? 0,
        arCount: ar?.count ?? 0,
        apAmount: ap?.totalAmount ?? 0,
        apCount: ap?.count ?? 0,
      };
    });
  }, [arAging, apAging]);

  const activeAccountObj = activeAccountId ? accounts.find((a) => a.id === activeAccountId) : null;

  const rangeSubtitle = useMemo(() => {
    const datePart =
      startDate && endDate
        ? `${formatDateMMDDYYYY(startDate)} – ${formatDateMMDDYYYY(endDate)}`
        : startDate
        ? `${formatDateMMDDYYYY(startDate)} – Present`
        : endDate
        ? `Past – ${formatDateMMDDYYYY(endDate)}`
        : "All Time";
    const acctPart = activeAccountObj
      ? `${activeAccountObj.code} ${activeAccountObj.name} (KPIs) · Company-wide chart`
      : "All Accounts";
    return `${datePart} · ${basis === "CASH" ? "Cash Basis" : "Accrual Basis"} · ${acctPart}`;
  }, [startDate, endDate, activeAccountObj, basis]);

  /* ── Signed SVG Chart Geometry ──────────────────────────────────────── */
  const width = 920;
  const height = 210;
  const padLeft = 58;
  const padRight = 16;
  const padTop = 16;
  const padBottom = 28;
  const plotW = width - padLeft - padRight;
  const plotH = height - padTop - padBottom;

  const activeChartLength = chartMode === "net_profit" ? profitTrendPoints.length : periods.length;

  const { minChartVal, maxChartVal, yTicks } = useMemo(() => {
    const emptyRes = {
      minChartVal: 0,
      maxChartVal: 1000,
      yTicks: [0, 250, 500, 750, 1000],
    };
    if (chartMode === "net_profit") {
      if (profitTrendPoints.length === 0) return emptyRes;
      const values = profitTrendPoints.flatMap((p) => [
        Math.max(0, p.revenue),
        Math.max(0, p.expenses),
        p.netProfit,
      ]);
      const rawMin = Math.min(0, ...values);
      const rawMax = Math.max(0, ...values);
      const span = Math.max(100, rawMax - rawMin);
      const step = span >= 50000 ? 10000 : span >= 10000 ? 2000 : span >= 1000 ? 500 : 100;
      const niceMax = rawMax === 0 && rawMin < 0 ? 0 : Math.max(step, Math.ceil(rawMax / step) * step);
      const niceMin = rawMin < 0 ? -Math.ceil(Math.abs(rawMin) / step) * step : 0;
      let ticks: number[] = [];
      for (let i = 0; i <= 4; i++) {
        ticks.push(niceMin + ((niceMax - niceMin) * i) / 4);
      }
      if (niceMin < 0 && niceMax > 0 && !ticks.some((t) => Math.abs(t) < 0.005)) {
        const totalRange = Math.max(1, niceMax - niceMin);
        ticks = ticks.filter((t) => Math.abs(t) >= totalRange * 0.14);
        ticks.push(0);
        ticks.sort((a, b) => a - b);
      }
      return { minChartVal: niceMin, maxChartVal: niceMax, yTicks: ticks };
    }

    if (periods.length === 0) {
      return emptyRes;
    }

    const values =
      chartMode === "cashflow"
        ? periods.flatMap((p) => [Math.max(0, p.cashIn), Math.max(0, p.cashOut), p.netCashFlow])
        : periods.map((p) => p.netCashFlow);

    const rawMin = Math.min(0, ...values);
    const rawMax = Math.max(0, ...values);
    const span = Math.max(100, rawMax - rawMin);
    const step = span >= 50000 ? 10000 : span >= 10000 ? 2000 : span >= 1000 ? 500 : 100;

    const niceMax = rawMax === 0 && rawMin < 0 ? 0 : Math.max(step, Math.ceil(rawMax / step) * step);
    const niceMin = rawMin < 0 ? -Math.ceil(Math.abs(rawMin) / step) * step : 0;

    let ticks: number[] = [];
    for (let i = 0; i <= 4; i++) {
      ticks.push(niceMin + ((niceMax - niceMin) * i) / 4);
    }
    if (niceMin < 0 && niceMax > 0 && !ticks.some((t) => Math.abs(t) < 0.005)) {
      const totalRange = Math.max(1, niceMax - niceMin);
      ticks = ticks.filter((t) => Math.abs(t) >= totalRange * 0.14);
      ticks.push(0);
      ticks.sort((a, b) => a - b);
    }

    return {
      minChartVal: niceMin,
      maxChartVal: niceMax,
      yTicks: ticks,
    };
  }, [periods, profitTrendPoints, chartMode]);

  const labelStride = activeChartLength > 12 ? Math.ceil(activeChartLength / 8) : 1;

  const valueRange = Math.max(1, maxChartVal - minChartVal);
  const slotW = plotW / Math.max(activeChartLength, 1);
  const getY = useCallback(
    (val: number) => padTop + ((maxChartVal - val) / valueRange) * plotH,
    [maxChartVal, valueRange, plotH]
  );
  const zeroY = getY(0);
  const getXCenter = useCallback((idx: number) => padLeft + slotW * idx + slotW / 2, [slotW]);

  const netLinePoints = useMemo(
    () => periods.map((p, i) => `${getXCenter(i)},${getY(p.netCashFlow)}`).join(" "),
    [periods, getXCenter, getY]
  );
  const netAreaPoints = useMemo(
    () =>
      periods.length > 0
        ? `${getXCenter(0)},${zeroY} ${netLinePoints} ${getXCenter(periods.length - 1)},${zeroY}`
        : "",
    [periods.length, getXCenter, zeroY, netLinePoints]
  );
  const profitLinePoints = useMemo(
    () => profitTrendPoints.map((p, i) => `${getXCenter(i)},${getY(p.netProfit)}`).join(" "),
    [profitTrendPoints, getXCenter, getY]
  );
  const activeProfitPoint =
    hoveredIdx !== null && profitTrendPoints[hoveredIdx]
      ? profitTrendPoints[hoveredIdx]
      : profitTrendPoints.length > 0
      ? profitTrendPoints[profitTrendPoints.length - 1]
      : null;

  const activePeriodPoint =
    hoveredIdx !== null && periods[hoveredIdx]
      ? periods[hoveredIdx]
      : periods.length > 0
      ? periods[periods.length - 1]
      : null;

  const totalHealthAttention =
    (tieOut && !tieOut.allHealthy ? 1 : 0) +
    (unlinkedTotal > 0 ? 1 : 0) +
    (uncategorizedTotal > 0 ? 1 : 0) +
    ((arAging?.totalOverdue ?? 0) > 0 || (apAging?.totalOverdue ?? 0) > 0 ? 1 : 0) +
    (missingW9Count > 0 ? 1 : 0);

  const hasLedgerActivity = Boolean(
    summary &&
      (summary.expenseCount > 0 ||
        Math.abs(summary.totalIncome) > 0 ||
        Math.abs(summary.totalExpenses) > 0 ||
        (cashFlow?.periods?.length ?? 0) > 0)
  );
  const showOnboarding =
    Boolean(settings && Object.keys(settings).length > 0) &&
    settings?.["OnboardingDismissed"] !== "true";

  return (
    <section aria-label="Financial Overview" className="space-y-4">
      {showOnboarding && settings && (
        <OnboardingChecklistCard
          settings={settings}
          hasLedgerActivity={hasLedgerActivity}
          onOpenSettings={onOpenSettings}
          onOpenUpload={onOpenUpload}
          onSeedDemo={onSeedDemo}
          onDismissed={onSettingsUpdated}
        />
      )}
      {/* Header + Filters */}
      <div className="flex flex-wrap items-center justify-between gap-3 pb-4 border-b border-white/10">
        <div className="flex items-center gap-3 flex-wrap">
          <div>
            <div className="flex items-center gap-2.5">
              <h2 className="text-base font-semibold text-white tracking-tight">Overview</h2>
              <Badge variant={basis === "CASH" ? "info" : "purple"} size="sm">
                {basis === "CASH" ? "Cash Basis" : "Accrual Basis"}
              </Badge>
              {isLoading && <LoadingSpinner size="xs" color="text-emerald-400" />}
            </div>
          </div>

          <button
            type="button"
            onClick={() => setChartExpanded((v) => !v)}
            className="text-xs text-zinc-400 hover:text-white transition-colors cursor-pointer"
          >
            {chartExpanded ? "Hide analytics" : "Show analytics"}
          </button>

          {unlinkedTotal > 0 && (
            <button
              type="button"
              onClick={onOpenLedgerNeedsAttention}
              className="hidden xl:inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full bg-amber-500/15 hover:bg-amber-500/25 border border-amber-500/30 text-xs font-mono text-amber-300 transition-colors cursor-pointer"
              title="Open Ledger filtered to unlinked/flagged items"
            >
              <span>{unlinkedTotal} unlinked in period</span>
            </button>
          )}
          {docsNeedReviewCount > 0 && (
            <button
              type="button"
              onClick={onOpenDocumentsReview}
              className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full bg-sky-500/15 hover:bg-sky-500/25 border border-sky-500/30 text-xs font-mono text-sky-300 transition-colors cursor-pointer"
              title="Inspect extracted receipts & documents needing review"
            >
              <span>{docsNeedReviewCount} Docs Need Review</span>
            </button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <RealDatePresetPopover
            startDate={startDate}
            endDate={endDate}
            setStartDate={setStartDate}
            setEndDate={setEndDate}
            booksClosedDate={booksClosedDate}
          />
          <RealAccountPickerPopover
            accounts={accounts}
            activeAccountId={activeAccountId}
            setActiveAccountId={setActiveAccountId}
            isLoading={isAccountsLoading}
            onManageAccounts={onManageAccounts}
          />
          <div className="inline-flex p-0.5 rounded-xl bg-[#0a0c10] border border-white/10 h-9 items-center">
            {(["ACCRUAL", "CASH"] as const).map((b) => (
              <button
                key={b}
                type="button"
                onClick={() => setBasis(b)}
                className={`px-2.5 h-7 rounded-lg text-xs font-medium transition-colors cursor-pointer ${
                  basis === b ? "bg-white/10 text-white" : "text-zinc-400 hover:text-zinc-200"
                }`}
              >
                {b === "ACCRUAL" ? "Accrual" : "Cash"}
              </button>
            ))}
          </div>
        </div>
      </div>

      {/* Account Balances Strip */}
      {cashAndCardAccounts.length > 0 && (
        <div
          aria-label="Account balances"
          className="flex items-stretch gap-2.5 overflow-x-auto pb-1 custom-scrollbar"
        >
          {cashAndCardAccounts.map((acc) => (
            <button
              key={acc.id}
              type="button"
              onClick={() => (onSelectAccountForLedger || onSelectCategoryAccount)(acc.id)}
              className="shrink-0 min-w-[175px] rounded-xl border border-white/10 bg-[#0a0c10] hover:border-emerald-500/35 hover:bg-white/[0.03] px-3 py-2.5 text-left transition-colors cursor-pointer"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-[10px] font-mono text-zinc-400">{acc.code}</span>
                <Badge variant="neutral" size="sm">
                  {acc.subType || acc.type}
                </Badge>
              </div>
              <div className="text-xs font-medium text-zinc-200 truncate mt-1">{acc.name}</div>
              <div
                className={`text-sm font-bold font-mono tabular-nums mt-0.5 ${
                  (acc.balance ?? 0) < 0 ? "text-amber-300" : "text-white"
                }`}
              >
                {formatCurrency(acc.balance ?? 0)}
              </div>
            </button>
          ))}
        </div>
      )}

      {/* Zone 1: 6-Card Executive KPI Strip */}
      <div
        className={`grid grid-cols-1 min-[360px]:grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-2.5 sm:gap-3 transition-opacity ${
          isLoading && summary ? "opacity-75" : ""
        }`}
      >
        {/* 1. Revenue */}
        <div
          className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-3 sm:p-4 flex flex-col justify-between gap-2 min-w-0"
          title="GL-posted revenue in the selected date range and accounting basis"
        >
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
              Revenue
            </span>
            <Badge variant={basis === "CASH" ? "info" : "purple"} size="sm">
              {basis === "CASH" ? "Cash" : "Accrual"}
            </Badge>
          </div>
          <div className="fluid-kpi-xl font-bold font-mono tabular-nums text-white whitespace-nowrap">
            {summary ? formatCurrency(summary.totalIncome) : "—"}
          </div>
          <div className="text-[11px] text-zinc-500">
            {plReport ? `${plReport.revenue.length} revenue ${plReport.revenue.length === 1 ? "stream" : "streams"}` : "GL posted income"}
          </div>
        </div>

        {/* 2. Operating Expenses */}
        <div
          className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-3 sm:p-4 flex flex-col justify-between gap-2 min-w-0"
          title="GL-posted expenses in the selected date range and accounting basis"
        >
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
              Expenses
            </span>
            {summary && (
              <Badge variant="neutral" size="sm">
                {summary.expenseCount} items
              </Badge>
            )}
          </div>
          <div className="fluid-kpi-xl font-bold font-mono tabular-nums text-white whitespace-nowrap">
            {summary ? formatCurrency(summary.totalExpenses) : "—"}
          </div>
          <div className="text-[11px] text-zinc-500 truncate">
            {categoryRows[0] ? `Top: ${categoryRows[0].name}` : "GL posted expenses"}
          </div>
        </div>

        {/* 3. Net Profit / Loss */}
        <div
          className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-3 sm:p-4 flex flex-col justify-between gap-2 min-w-0"
          title="Net Profit / Loss (Revenue minus Expenses) under the active basis"
        >
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
              Net Profit
            </span>
            {netMarginPercent !== null && (
              <Badge variant={netIncomeValue >= 0 ? "success" : "danger"} size="sm">
                {netMarginPercent.toFixed(1)}%
              </Badge>
            )}
          </div>
          <div
            className={`fluid-kpi-xl font-bold font-mono tabular-nums whitespace-nowrap ${
              !summary ? "text-zinc-400" : netIncomeValue >= 0 ? "text-emerald-400" : "text-rose-400"
            }`}
          >
            {summary ? formatCurrency(netIncomeValue) : "—"}
          </div>
          <div className="text-[11px] text-zinc-500">
            {netIncomeValue >= 0 ? "Profitable period" : "Net operating loss"}
          </div>
        </div>

        {/* 4. Bank Cash Flow */}
        <div
          className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-3 sm:p-4 flex flex-col justify-between gap-2 min-w-0"
          title="Physical bank feed cash movement (deposits minus debits)"
        >
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
              Bank Cash Flow
            </span>
            {summary && (
              <Badge variant="neutral" size="sm">
                {summary.transactionCount} txns
              </Badge>
            )}
          </div>
          <div
            className={`fluid-kpi-xl font-bold font-mono tabular-nums whitespace-nowrap ${
              !summary ? "text-zinc-400" : summary.netCashflow >= 0 ? "text-white" : "text-rose-400"
            }`}
          >
            {summary ? formatCurrency(summary.netCashflow) : "—"}
          </div>
          <div className="text-[11px] text-zinc-500 font-mono tabular-nums">
            {summary
              ? `+${formatCompactMoney(summary.totalDeposits ?? summary.totalIncome)} · ${formatCompactMoney(summary.totalDebits)}`
              : "Deposits vs debits"}
          </div>
        </div>

        {/* 5. Open Receivables (A/R) */}
        <button
          type="button"
          onClick={onOpenInvoices}
          disabled={!onOpenInvoices}
          className={`cq-card text-left rounded-xl border border-white/10 bg-[#0a0c10] p-3 sm:p-4 flex flex-col justify-between gap-2 min-w-0 transition-colors ${
            onOpenInvoices ? "hover:border-emerald-500/40 hover:bg-white/[0.02] cursor-pointer" : ""
          }`}
          title="Open customer invoices (A/R) awaiting collection"
        >
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
              Open A/R
            </span>
            {arAging ? (
              <Badge variant={arAging.totalOverdue > 0 ? "warning" : "success"} size="sm">
                {arAging.totalOverdue > 0 ? "Overdue" : "Current"}
              </Badge>
            ) : (
              <Badge variant="neutral" size="sm">
                A/R
              </Badge>
            )}
          </div>
          <div className="fluid-kpi-xl font-bold font-mono tabular-nums text-white whitespace-nowrap">
            {arAging ? formatCurrency(arAging.totalReceivables) : "—"}
          </div>
          <div className="text-[11px] text-zinc-500 font-mono tabular-nums">
            {arAging
              ? arAging.totalOverdue > 0
                ? `${formatCurrency(arAging.totalOverdue)} overdue · ${arAging.invoiceCount} open`
                : `${arAging.invoiceCount} open · DSO ${Math.round(arAging.dsoDays)}d`
              : "Customer receivables"}
          </div>
        </button>

        {/* 6. Open Payables (A/P) */}
        <button
          type="button"
          onClick={onOpenBills}
          disabled={!onOpenBills}
          className={`cq-card text-left rounded-xl border border-white/10 bg-[#0a0c10] p-3 sm:p-4 flex flex-col justify-between gap-2 min-w-0 transition-colors ${
            onOpenBills ? "hover:border-amber-500/40 hover:bg-white/[0.02] cursor-pointer" : ""
          }`}
          title="Open unpaid vendor bills (A/P)"
        >
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
              Open A/P
            </span>
            {apAging ? (
              <Badge variant={apAging.totalOverdue > 0 ? "danger" : "neutral"} size="sm">
                {apAging.totalOverdue > 0 ? "Past Due" : `${apAging.billCount} bills`}
              </Badge>
            ) : (
              <Badge variant="neutral" size="sm">
                A/P
              </Badge>
            )}
          </div>
          <div className="fluid-kpi-xl font-bold font-mono tabular-nums text-white whitespace-nowrap">
            {apAging ? formatCurrency(apAging.totalPayables) : "—"}
          </div>
          <div className="text-[11px] text-zinc-500 font-mono tabular-nums">
            {apAging
              ? apAging.totalOverdue > 0
                ? `${formatCurrency(apAging.totalOverdue)} overdue · ${apAging.billCount} open`
                : `${apAging.billCount} unpaid bills`
              : "Vendor payables"}
          </div>
        </button>
      </div>

      {/* Zone 2: Financial Pulse Studio (8 cols) + Bookkeeping Health Pulse (4 cols) */}
      {chartExpanded && (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-stretch">
          {/* Left: Switchable 4-Mode Analytics Card */}
          <div className="lg:col-span-8 rounded-xl border border-white/10 bg-[#0a0c10] p-4 sm:p-5 flex flex-col justify-between gap-3">
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="text-xs text-zinc-300 font-mono">{rangeSubtitle}</div>
                <div className="inline-flex p-0.5 rounded-lg bg-black/70 border border-white/10 flex-wrap">
                  {(
                    [
                      { id: "cashflow", label: "Cash Flow" },
                      { id: "net", label: "Net Cash" },
                      { id: "net_profit", label: "Net Profit Trend" },
                      { id: "categories", label: "By Category" },
                      { id: "aging", label: "A/R vs A/P" },
                    ] as const
                  ).map((tab) => (
                    <button
                      key={tab.id}
                      type="button"
                      onClick={() => {
                        setChartMode(tab.id);
                        setHoveredIdx(null);
                      }}
                      className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors cursor-pointer ${
                        chartMode === tab.id ? "bg-white/10 text-white" : "text-zinc-400 hover:text-zinc-200"
                      }`}
                    >
                      {tab.label}
                    </button>
                  ))}
                </div>
              </div>

              {chartMode === "categories" ? (
                categoryRows.length === 0 ? (
                  <div className="py-12 text-center text-xs text-zinc-500">
                    No categorized operating expenses found for this period.
                  </div>
                ) : (
                  <div className="space-y-2 py-1">
                    {categoryRows.map((cat) => {
                      const maxAmt = Math.max(...categoryRows.map((c) => c.amount), 1);
                      const widthPct = Math.max(4, Math.round((cat.amount / maxAmt) * 100));
                      return (
                        <button
                          key={`${cat.code}-${cat.name}`}
                          type="button"
                          onClick={() => {
                            if (cat.accountId) onSelectCategoryAccount(cat.accountId);
                          }}
                          className="w-full text-left group cursor-pointer rounded-lg px-2 py-1.5 -mx-2 hover:bg-white/[0.03] transition-colors"
                        >
                          <div className="flex items-center justify-between text-xs mb-1.5">
                            <div className="flex items-center gap-2 min-w-0">
                              <span className="font-mono text-[11px] text-zinc-500">{cat.code}</span>
                              <span className="font-medium text-zinc-200 group-hover:text-white truncate">
                                {cat.name}
                              </span>
                            </div>
                            <div className="flex items-center gap-3 shrink-0 font-mono tabular-nums">
                              <span className="text-[11px] text-zinc-500">{cat.sharePct}%</span>
                              <span className="text-xs font-semibold text-zinc-100">
                                {formatCurrency(cat.amount)}
                              </span>
                            </div>
                          </div>
                          <div className="h-2 w-full rounded-full bg-white/[0.05] overflow-hidden">
                            <div
                              className="h-full rounded-full transition-all duration-300"
                              style={{ width: `${widthPct}%`, backgroundColor: cat.barHex }}
                            />
                          </div>
                        </button>
                      );
                    })}
                  </div>
                )
              ) : chartMode === "aging" ? (
                agingComparisonRows.length === 0 ? (
                  <div className="py-12 text-center text-xs text-zinc-500">
                    No open receivables or payables buckets available yet.
                  </div>
                ) : (
                  <div className="space-y-3 py-1">
                    <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-zinc-400">
                      <div className="flex items-center gap-4">
                        <span className="inline-flex items-center gap-1.5">
                          <span className="w-2 h-2 rounded-xs bg-emerald-400" />
                          Receivables (A/R)
                        </span>
                        <span className="inline-flex items-center gap-1.5">
                          <span className="w-2 h-2 rounded-xs bg-amber-400" />
                          Payables (A/P)
                        </span>
                      </div>
                      <div className="flex items-center gap-3">
                        {onOpenInvoices && (
                          <button
                            type="button"
                            onClick={onOpenInvoices}
                            className="text-emerald-400 hover:text-emerald-300 hover:underline cursor-pointer"
                          >
                            Manage Invoices →
                          </button>
                        )}
                        {onOpenBills && (
                          <button
                            type="button"
                            onClick={onOpenBills}
                            className="text-amber-400 hover:text-amber-300 hover:underline cursor-pointer"
                          >
                            Manage Bills →
                          </button>
                        )}
                      </div>
                    </div>

                    {(() => {
                      const maxBucket = Math.max(
                        ...agingComparisonRows.flatMap((r) => [r.arAmount, r.apAmount]),
                        1
                      );
                      return (
                        <div className="space-y-2.5">
                          {agingComparisonRows.map((row) => {
                            const arW = row.arAmount > 0 ? Math.max(3, Math.round((row.arAmount / maxBucket) * 100)) : 0;
                            const apW = row.apAmount > 0 ? Math.max(3, Math.round((row.apAmount / maxBucket) * 100)) : 0;
                            return (
                              <div key={row.bucketName} className="space-y-1">
                                <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-0.5 text-xs">
                                  <span className="font-medium text-zinc-200">{row.bucketName}</span>
                                  <div className="flex flex-wrap items-center gap-x-4 gap-y-0.5 font-mono tabular-nums text-[11px]">
                                    <span className="text-emerald-400">
                                      A/R {formatCurrency(row.arAmount)} ({row.arCount})
                                    </span>
                                    <span className="text-amber-300">
                                      A/P {formatCurrency(row.apAmount)} ({row.apCount})
                                    </span>
                                  </div>
                                </div>
                                <div className="space-y-1">
                                  <div className="h-1.5 w-full rounded-full bg-white/[0.04] overflow-hidden">
                                    <div
                                      className="h-full rounded-full bg-emerald-400/85 transition-all duration-300"
                                      style={{ width: `${arW}%` }}
                                    />
                                  </div>
                                  <div className="h-1.5 w-full rounded-full bg-white/[0.04] overflow-hidden">
                                    <div
                                      className="h-full rounded-full bg-amber-400/85 transition-all duration-300"
                                      style={{ width: `${apW}%` }}
                                    />
                                  </div>
                                </div>
                              </div>
                            );
                          })}
                        </div>
                      );
                    })()}
                  </div>
                )
              ) : chartMode === "net_profit" ? (
                isLoadingProfitTrend && profitTrendPoints.length === 0 ? (
                  <div className="py-12 text-center text-xs text-zinc-500">
                    Loading monthly net profit trend…
                  </div>
                ) : profitTrendPoints.length === 0 ? (
                  <div className="py-12 text-center text-xs text-zinc-500">
                    No Profit &amp; Loss periods recorded for this date range yet.
                  </div>
                ) : (
                  <div className="space-y-2">
                    <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-zinc-400">
                      <div className="flex items-center gap-4">
                        <span className="inline-flex items-center gap-1.5">
                          <span className="w-2 h-2 rounded-xs bg-emerald-400" />
                          Revenue
                        </span>
                        <span className="inline-flex items-center gap-1.5">
                          <span className="w-2 h-2 rounded-xs bg-zinc-500" />
                          Expenses
                        </span>
                        <span className="inline-flex items-center gap-1.5">
                          <span className="w-3 h-0.5 rounded-full bg-cyan-400" />
                          Net Profit
                        </span>
                      </div>
                      {activeProfitPoint && (
                        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono tabular-nums text-[11px]">
                          <span className="text-zinc-500">{activeProfitPoint.periodLabel}</span>
                          <span className="text-emerald-400">Rev {formatCurrency(activeProfitPoint.revenue)}</span>
                          <span className="text-zinc-300">Exp {formatCurrency(activeProfitPoint.expenses)}</span>
                          <span
                            className={`font-semibold ${
                              activeProfitPoint.netProfit >= 0 ? "text-cyan-300" : "text-rose-400"
                            }`}
                          >
                            Net {formatCurrency(activeProfitPoint.netProfit)}
                          </span>
                        </div>
                      )}
                    </div>
                    <div className="w-full overflow-x-auto custom-scrollbar">
                      <svg
                        viewBox={`0 0 ${width} ${height}`}
                        preserveAspectRatio="xMidYMid meet"
                        className="w-full h-auto aspect-[920/210] min-h-[135px] max-h-[196px] min-w-[340px] select-none"
                        role="img"
                        aria-label="Net profit trend chart"
                        onMouseLeave={() => setHoveredIdx(null)}
                      >
                        {yTicks.map((val, idx) => {
                          const y = getY(val);
                          const isZero = Math.abs(val) < 0.005;
                          return (
                            <g key={`np-${val}-${idx}`}>
                              <line
                                x1={padLeft}
                                y1={y}
                                x2={width - padRight}
                                y2={y}
                                stroke={
                                  isZero
                                    ? "rgba(255,255,255,0.18)"
                                    : "var(--chart-grid, rgba(255,255,255,0.07))"
                                }
                                strokeDasharray={isZero ? undefined : "2 4"}
                              />
                              <text
                                x={padLeft - 8}
                                y={y + 3.5}
                                textAnchor="end"
                                className={`text-[10px] font-mono ${isZero ? "fill-zinc-300" : "fill-zinc-500"}`}
                              >
                                {formatCompactMoney(val)}
                              </text>
                            </g>
                          );
                        })}
                        {profitTrendPoints.map((pt, idx) => {
                          const center = getXCenter(idx);
                          const barW = Math.min(24, Math.max(8, slotW * 0.24));
                          const revY = getY(Math.max(0, pt.revenue));
                          const expY = getY(Math.max(0, pt.expenses));
                          const isHovered = hoveredIdx === idx;
                          const shortLabel = pt.periodLabel.split(" ")[0];
                          const showLabel =
                            isHovered || idx % labelStride === 0 || idx === profitTrendPoints.length - 1;
                          return (
                            <g key={pt.period} onMouseEnter={() => setHoveredIdx(idx)} className="cursor-pointer">
                              {isHovered && (
                                <rect
                                  x={padLeft + slotW * idx + 2}
                                  y={padTop}
                                  width={Math.max(4, slotW - 4)}
                                  height={plotH}
                                  rx={6}
                                  fill="var(--chart-hover-band, rgba(255,255,255,0.04))"
                                />
                              )}
                              <rect
                                x={center - barW - 1.5}
                                y={revY}
                                width={barW}
                                height={Math.max(2, zeroY - revY)}
                                rx={3}
                                fill={isHovered ? "#34d399" : "#10b981"}
                                fillOpacity={isHovered ? 0.95 : 0.72}
                              />
                              <rect
                                x={center + 1.5}
                                y={expY}
                                width={barW}
                                height={Math.max(2, zeroY - expY)}
                                rx={3}
                                fill={isHovered ? "#a1a1aa" : "#52525b"}
                                fillOpacity={isHovered ? 0.95 : 0.8}
                              />
                              {showLabel && (
                                <text
                                  x={center}
                                  y={height - 6}
                                  textAnchor="middle"
                                  className={`text-[10px] font-mono ${
                                    isHovered ? "fill-white font-semibold" : "fill-zinc-500"
                                  }`}
                                >
                                  {shortLabel}
                                </text>
                              )}
                            </g>
                          );
                        })}
                        {profitTrendPoints.length > 1 && (
                          <polyline
                            fill="none"
                            stroke="#22d3ee"
                            strokeWidth={2}
                            strokeLinecap="round"
                            strokeLinejoin="round"
                            points={profitLinePoints}
                            className="pointer-events-none"
                          />
                        )}
                      </svg>
                    </div>
                  </div>
                )
              ) : periods.length === 0 ? (
                <div className="py-12 text-center text-xs text-zinc-500">
                  {isLoading
                    ? "Loading cash flow timeline…"
                    : "No cash flow periods recorded for this date range yet. Upload a bank statement or seed demo data to visualize trends."}
                </div>
              ) : (
                <div className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-zinc-400">
                    <div className="flex items-center gap-4">
                      {chartMode === "cashflow" ? (
                        <>
                          <span className="inline-flex items-center gap-1.5">
                            <span className="w-2 h-2 rounded-xs bg-emerald-400" />
                            Cash In
                          </span>
                          <span className="inline-flex items-center gap-1.5">
                            <span className="w-2 h-2 rounded-xs bg-zinc-500" />
                            Cash Out
                          </span>
                          <span className="inline-flex items-center gap-1.5">
                            <span className="w-3 h-0.5 rounded-full bg-cyan-400" />
                            Net
                          </span>
                        </>
                      ) : (
                        <>
                          <span className="inline-flex items-center gap-1.5">
                            <span className="w-2.5 h-2.5 rounded-full bg-emerald-400/85" />
                            Surplus Month
                          </span>
                          <span className="inline-flex items-center gap-1.5">
                            <span className="w-2.5 h-2.5 rounded-full bg-rose-400/85" />
                            Burn Month (&lt;$0)
                          </span>
                        </>
                      )}
                    </div>

                    {activePeriodPoint && (
                      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono tabular-nums text-[11px]">
                        <span className="text-zinc-500">
                          {activePeriodPoint.periodLabel || formatMonthLabel(activePeriodPoint.period)}
                        </span>
                        {chartMode === "cashflow" && (
                          <>
                            <span className="text-emerald-400">In {formatCurrency(activePeriodPoint.cashIn)}</span>
                            <span className="text-zinc-300">Out {formatCurrency(activePeriodPoint.cashOut)}</span>
                          </>
                        )}
                        <span
                          className={`font-semibold ${
                            activePeriodPoint.netCashFlow >= 0 ? "text-cyan-300" : "text-rose-400"
                          }`}
                        >
                          Net {formatCurrency(activePeriodPoint.netCashFlow)}
                        </span>
                      </div>
                    )}
                  </div>

                  <div className="w-full overflow-x-auto custom-scrollbar">
                    <svg
                      viewBox={`0 0 ${width} ${height}`}
                      preserveAspectRatio="xMidYMid meet"
                      className="w-full h-auto aspect-[920/210] min-h-[135px] max-h-[196px] min-w-[340px] select-none"
                      role="img"
                      aria-label={chartMode === "cashflow" ? "Cash flow over time chart" : "Net cash trend chart"}
                      onMouseLeave={() => setHoveredIdx(null)}
                    >
                      <defs>
                        <linearGradient id="live-net-area" x1="0" y1="0" x2="0" y2="1">
                          <stop offset="0%" stopColor="#10b981" stopOpacity="0.26" />
                          <stop offset="100%" stopColor="#10b981" stopOpacity="0.02" />
                        </linearGradient>
                      </defs>

                      {yTicks.map((val, idx) => {
                        const y = getY(val);
                        const isZero = Math.abs(val) < 0.005;
                        return (
                          <g key={`${val}-${idx}`}>
                            <line
                              x1={padLeft}
                              y1={y}
                              x2={width - padRight}
                              y2={y}
                              stroke={
                                isZero
                                  ? "rgba(255,255,255,0.18)"
                                  : "var(--chart-grid, rgba(255,255,255,0.07))"
                              }
                              strokeDasharray={isZero ? undefined : "2 4"}
                            />
                            <text
                              x={padLeft - 8}
                              y={y + 3.5}
                              textAnchor="end"
                              className={`text-[10px] font-mono ${isZero ? "fill-zinc-300" : "fill-zinc-500"}`}
                            >
                              {formatCompactMoney(val)}
                            </text>
                          </g>
                        );
                      })}

                      {chartMode === "cashflow" ? (
                        <>
                          {periods.map((p, idx) => {
                            const center = getXCenter(idx);
                            const barW = Math.min(24, Math.max(8, slotW * 0.24));
                            const inY = getY(Math.max(0, p.cashIn));
                            const outY = getY(Math.max(0, p.cashOut));
                            const isHovered = hoveredIdx === idx;
                            const shortLabel = (p.periodLabel || formatMonthLabel(p.period)).split(" ")[0];
                            const showLabel = isHovered || idx % labelStride === 0 || idx === periods.length - 1;

                            return (
                              <g key={p.period} onMouseEnter={() => setHoveredIdx(idx)} className="cursor-pointer">
                                {isHovered && (
                                  <rect
                                    x={padLeft + slotW * idx + 2}
                                    y={padTop}
                                    width={Math.max(4, slotW - 4)}
                                    height={plotH}
                                    rx={6}
                                    fill="var(--chart-hover-band, rgba(255,255,255,0.04))"
                                  />
                                )}
                                <rect
                                  x={center - barW - 1.5}
                                  y={inY}
                                  width={barW}
                                  height={Math.max(2, zeroY - inY)}
                                  rx={3}
                                  fill={isHovered ? "#34d399" : "#10b981"}
                                  fillOpacity={isHovered ? 0.95 : 0.72}
                                />
                                <rect
                                  x={center + 1.5}
                                  y={outY}
                                  width={barW}
                                  height={Math.max(2, zeroY - outY)}
                                  rx={3}
                                  fill={isHovered ? "#a1a1aa" : "#52525b"}
                                  fillOpacity={isHovered ? 0.95 : 0.8}
                                />
                                {showLabel && (
                                  <text
                                    x={center}
                                    y={height - 6}
                                    textAnchor="middle"
                                    className={`text-[10px] font-mono ${isHovered ? "fill-white font-semibold" : "fill-zinc-500"}`}
                                  >
                                    {shortLabel}
                                  </text>
                                )}
                              </g>
                            );
                          })}
                          {periods.length > 1 && (
                            <polyline
                              fill="none"
                              stroke="#22d3ee"
                              strokeWidth={1.75}
                              strokeLinecap="round"
                              strokeLinejoin="round"
                              strokeOpacity={0.85}
                              points={netLinePoints}
                              className="pointer-events-none"
                            />
                          )}
                        </>
                      ) : (
                        <>
                          {netAreaPoints && <polygon points={netAreaPoints} fill="url(#live-net-area)" />}
                          {periods.length > 1 && (
                            <polyline
                              fill="none"
                              stroke="#10b981"
                              strokeWidth={2.25}
                              strokeLinecap="round"
                              strokeLinejoin="round"
                              points={netLinePoints}
                            />
                          )}
                          {periods.map((p, idx) => {
                            const cx = getXCenter(idx);
                            const cy = getY(p.netCashFlow);
                            const isBurn = p.netCashFlow < 0;
                            const strokeHex = isBurn ? "#f43f5e" : "#10b981";
                            const fillHex = isHoveredOrDefault(hoveredIdx === idx, isBurn);
                            const isHovered = hoveredIdx === idx;
                            const shortLabel = (p.periodLabel || formatMonthLabel(p.period)).split(" ")[0];
                            const showLabel = isHovered || idx % labelStride === 0 || idx === periods.length - 1;
                            return (
                              <g key={p.period} onMouseEnter={() => setHoveredIdx(idx)} className="cursor-pointer">
                                <rect x={padLeft + slotW * idx} y={padTop} width={slotW} height={plotH} fill="transparent" />
                                {isHovered && (
                                  <line
                                    x1={cx}
                                    y1={padTop}
                                    x2={cx}
                                    y2={padTop + plotH}
                                    stroke={isBurn ? "rgba(244,63,94,0.35)" : "rgba(16,185,129,0.35)"}
                                    strokeDasharray="2 3"
                                  />
                                )}
                                <circle
                                  cx={cx}
                                  cy={cy}
                                  r={isHovered ? 4.5 : 3.25}
                                  data-negative={isBurn ? "true" : "false"}
                                  fill={fillHex}
                                  stroke={strokeHex}
                                  strokeWidth={2}
                                />
                                {showLabel && (
                                  <text
                                    x={cx}
                                    y={height - 6}
                                    textAnchor="middle"
                                    className={`text-[10px] font-mono ${isHovered ? "fill-white font-semibold" : "fill-zinc-500"}`}
                                  >
                                    {shortLabel}
                                  </text>
                                )}
                              </g>
                            );
                          })}
                        </>
                      )}
                    </svg>
                  </div>
                </div>
              )}
            </div>

            {/* Period Liquidity & Velocity Footer */}
            <div className="pt-3 border-t border-white/[0.08] grid grid-cols-1 min-[360px]:grid-cols-2 sm:grid-cols-4 gap-3 text-xs">
              <div className="cq-card min-w-0">
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Beginning Cash</div>
                <div className="font-mono font-semibold text-zinc-200 tabular-nums mt-0.5 whitespace-nowrap">
                  {cashFlow && cashFlow.beginningCash !== undefined
                    ? formatCurrency(cashFlow.beginningCash)
                    : "—"}
                </div>
              </div>
              <div className="cq-card min-w-0">
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Ending Cash</div>
                <div className="font-mono font-semibold text-white tabular-nums mt-0.5 whitespace-nowrap">
                  {cashFlow && cashFlow.endingCash !== undefined
                    ? formatCurrency(cashFlow.endingCash)
                    : "—"}
                </div>
              </div>
              <div className="cq-card min-w-0">
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Savings Rate</div>
                <div
                  className={`font-mono font-semibold tabular-nums mt-0.5 ${
                    !cashFlow
                      ? "text-zinc-400"
                      : cashFlow.savingsRatePercent >= 0
                      ? "text-emerald-400"
                      : "text-rose-400"
                  }`}
                >
                  {cashFlow ? `${cashFlow.savingsRatePercent.toFixed(1)}%` : "—"}
                </div>
              </div>
              <div className="cq-card min-w-0">
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Period Velocity</div>
                <div className="font-mono text-zinc-300 tabular-nums mt-0.5">
                  {periods.length > 0
                    ? `${periodVelocity.surplus} surplus · ${periodVelocity.burn} burn`
                    : "—"}
                </div>
              </div>
            </div>
          </div>

          {/* Right: Bookkeeping Health & Compliance Pulse */}
          <div className="lg:col-span-4 rounded-xl border border-white/10 bg-[#0a0c10] p-4 sm:p-5 flex flex-col justify-between gap-3">
            <div className="space-y-3">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-200">
                    Bookkeeping Health
                  </h3>
                  <p className="text-[11px] text-zinc-500 mt-0.5">
                    Live subledger tie-outs &amp; compliance readiness
                  </p>
                </div>
                <Badge variant={totalHealthAttention === 0 ? "success" : "warning"} size="sm">
                  {totalHealthAttention === 0 ? "Healthy" : `${totalHealthAttention} to check`}
                </Badge>
              </div>

              <div className="divide-y divide-white/[0.06] border-t border-white/[0.08]">
                {/* 1. GL & Trial Balance Tie-Out */}
                <button
                  type="button"
                  onClick={() => onOpenReportTab?.("trial_balance")}
                  disabled={!onOpenReportTab}
                  className={`w-full py-2.5 flex items-center justify-between gap-2 text-left transition-colors ${
                    onOpenReportTab ? "hover:bg-white/[0.03] -mx-2 px-2 rounded-lg cursor-pointer" : ""
                  }`}
                >
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-zinc-200">GL &amp; Trial Balance Tie-Out</div>
                    <div className="text-[11px] text-zinc-500 truncate">
                      {tieOut
                        ? tieOut.allHealthy
                          ? "Subledgers match GL control accounts"
                          : "Review variance diagnostics"
                        : "Checks A/R, A/P, Cash & Undeposited Funds"}
                    </div>
                  </div>
                  <Badge
                    variant={!tieOut ? "neutral" : tieOut.allHealthy ? "success" : "danger"}
                    size="sm"
                  >
                    {!tieOut ? "Pending" : tieOut.allHealthy ? "Balanced" : `${tieOutIssuesCount} Issues`}
                  </Badge>
                </button>

                {/* 2. Unlinked Bank & Receipt Items */}
                <button
                  type="button"
                  onClick={onOpenLedgerNeedsAttention}
                  className="w-full py-2.5 flex items-center justify-between gap-2 text-left hover:bg-white/[0.03] -mx-2 px-2 rounded-lg transition-colors cursor-pointer"
                >
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-zinc-200">Unlinked Bank &amp; Receipts</div>
                    <div className="text-[11px] text-zinc-500 font-mono">
                      {summary
                        ? `${summary.unlinkedTxCount} bank · ${summary.unlinkedExpCount} receipts`
                        : "Waiting for ledger summary"}
                    </div>
                  </div>
                  <Badge variant={unlinkedTotal === 0 ? "success" : "warning"} size="sm">
                    {unlinkedTotal === 0 ? "All Linked" : `${unlinkedTotal} Unlinked`}
                  </Badge>
                </button>

                {/* 3. Uncategorized Suspense */}
                <button
                  type="button"
                  onClick={() => (onOpenLedgerUncategorized ? onOpenLedgerUncategorized() : onOpenLedgerNeedsAttention())}
                  className="w-full py-2.5 flex items-center justify-between gap-2 text-left hover:bg-white/[0.03] -mx-2 px-2 rounded-lg transition-colors cursor-pointer"
                >
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-zinc-200">Uncategorized Suspense</div>
                    <div className="text-[11px] text-zinc-500 truncate">
                      Items sitting in default 9998/9999 accounts
                    </div>
                  </div>
                  <Badge variant={uncategorizedTotal === 0 ? "success" : "warning"} size="sm">
                    {uncategorizedTotal === 0 ? "Clean" : `${uncategorizedTotal} Items`}
                  </Badge>
                </button>

                {/* 4. Overdue Collections & Bills */}
                <button
                  type="button"
                  onClick={() => {
                    if ((arAging?.totalOverdue ?? 0) >= (apAging?.totalOverdue ?? 0) && onOpenInvoices) {
                      onOpenInvoices();
                    } else if (onOpenBills) {
                      onOpenBills();
                    }
                  }}
                  disabled={!onOpenInvoices && !onOpenBills}
                  className={`w-full py-2.5 flex items-center justify-between gap-2 text-left transition-colors ${
                    onOpenInvoices || onOpenBills
                      ? "hover:bg-white/[0.03] -mx-2 px-2 rounded-lg cursor-pointer"
                      : ""
                  }`}
                >
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-zinc-200">Overdue A/R &amp; Bills</div>
                    <div className="text-[11px] text-zinc-500 font-mono">
                      {arAging || apAging
                        ? `A/R ${formatCompactMoney(arAging?.totalOverdue ?? 0)} · A/P ${formatCompactMoney(apAging?.totalOverdue ?? 0)}`
                        : "Open aging check"}
                    </div>
                  </div>
                  <Badge
                    variant={
                      (arAging?.totalOverdue ?? 0) + (apAging?.totalOverdue ?? 0) === 0 ? "success" : "danger"
                    }
                    size="sm"
                  >
                    {(arAging?.totalOverdue ?? 0) + (apAging?.totalOverdue ?? 0) === 0
                      ? "None"
                      : formatCompactMoney((arAging?.totalOverdue ?? 0) + (apAging?.totalOverdue ?? 0))}
                  </Badge>
                </button>

                {/* 5. 1099-NEC & W-9 Readiness */}
                <button
                  type="button"
                  onClick={() => onOpenReportTab?.("vendor_spend")}
                  disabled={!onOpenReportTab}
                  className={`w-full py-2.5 flex items-center justify-between gap-2 text-left transition-colors ${
                    onOpenReportTab ? "hover:bg-white/[0.03] -mx-2 px-2 rounded-lg cursor-pointer" : ""
                  }`}
                >
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-zinc-200">1099-NEC &amp; W-9 Readiness</div>
                    <div className="text-[11px] text-zinc-500 truncate">
                      {vendorSpend
                        ? `${vendorSpend.contractorsOver600Nec ?? vendorSpend.contractorsOver600 ?? 0} contractor(s) ≥$600`
                        : "Vendor tax compliance check"}
                    </div>
                  </div>
                  <Badge
                    variant={!vendorSpend ? "neutral" : missingW9Count === 0 ? "success" : "warning"}
                    size="sm"
                  >
                    {!vendorSpend ? "Pending" : missingW9Count === 0 ? "Complete" : `${missingW9Count} W-9`}
                  </Badge>
                </button>
              </div>
            </div>

            {onOpenReportTab && (
              <div className="pt-2 border-t border-white/[0.08] flex flex-wrap items-center justify-between gap-2 text-[11px]">
                <button
                  type="button"
                  onClick={() => onOpenReportTab("pl")}
                  className="text-zinc-400 hover:text-white transition-colors cursor-pointer"
                >
                  Profit &amp; Loss →
                </button>
                <button
                  type="button"
                  onClick={() => onOpenReportTab("balance_sheet")}
                  className="text-zinc-400 hover:text-white transition-colors cursor-pointer"
                >
                  Balance Sheet →
                </button>
                <button
                  type="button"
                  onClick={() => onOpenReportTab("tax_summary")}
                  className="text-emerald-400 hover:text-emerald-300 transition-colors cursor-pointer"
                >
                  Tax Vault →
                </button>
              </div>
            )}
          </div>
        </div>
      )}
    </section>
  );
}

function isHoveredOrDefault(isHovered: boolean, isBurn: boolean): string {
  if (!isHovered) return "var(--app-bg, #050505)";
  return isBurn ? "#fb7185" : "#34d399";
}
