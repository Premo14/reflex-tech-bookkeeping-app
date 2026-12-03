import { useMemo, useState } from "react";
import { Badge } from "../ui/Badge";
import { DataTable, type DataTableColumn, type DataTableSortDirection } from "../ui/DataTable";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import type { CashFlowPeriod, CashFlowReport } from "../../types/models";
import { formatCurrency } from "../../utils/formatCurrency";
import { formatMonthLabel } from "./reportHelpers";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface CashFlowTabProps {
  report: CashFlowReport | null;
  isLoading: boolean;
  basis?: "ACCRUAL" | "CASH";
  onInspectAccount?: (accountCode: string, accountId?: number) => void;
  onOpenTrialBalance?: () => void;
}

export function CashFlowTab({
  report,
  isLoading,
  basis = "ACCRUAL",
  onInspectAccount,
  onOpenTrialBalance,
}: CashFlowTabProps) {
  const [viewMode, setViewMode] = useState<"indirect" | "monthly">("indirect");
  const [burnOnly, setBurnOnly] = useState(false);
  const [sortField, setSortField] = useState<string>("period");
  const [sortDir, setSortDir] = useState<DataTableSortDirection>("asc");

  const indirect = report?.indirectCashFlow;
  const effectiveBasis = ((report?.basis || indirect?.basis || basis).toUpperCase() === "CASH"
    ? "CASH"
    : "ACCRUAL") as "ACCRUAL" | "CASH";

  const periods = useMemo(() => report?.periods ?? [], [report?.periods]);
  const burnMonths = useMemo(() => periods.filter((p) => p.netCashFlow < 0), [periods]);

  const sortedPeriods = useMemo(() => {
    const filtered = burnOnly ? burnMonths : periods;
    return [...filtered].sort((a, b) => {
      let cmp: number;
      switch (sortField) {
        case "cashIn":
          cmp = a.cashIn - b.cashIn;
          break;
        case "cashOut":
          cmp = a.cashOut - b.cashOut;
          break;
        case "netCashFlow":
          cmp = a.netCashFlow - b.netCashFlow;
          break;
        case "runningCashTotal":
          cmp = a.runningCashTotal - b.runningCashTotal;
          break;
        default:
          cmp = a.period.localeCompare(b.period);
          break;
      }
      return sortDir === "asc" ? cmp : -cmp;
    });
  }, [burnMonths, burnOnly, periods, sortDir, sortField]);

  const handleSort = (field: string) => {
    if (sortField === field) {
      setSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortField(field);
      setSortDir(field === "period" ? "asc" : "desc");
    }
  };

  if (isLoading && !report) {
    return (
      <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
        <LoadingSpinner size="lg" color="text-cyan-400" className="mb-3" />
        <p className="text-sm">Calculating liquid cash flow trajectory...</p>
      </div>
    );
  }

  if (!report) {
    return (
      <div className="py-10 text-center text-zinc-400 text-sm rounded-xl border border-white/10 bg-[#0a0c10]">
        No cash flow data available for this date range.
      </div>
    );
  }

  const columns: DataTableColumn<CashFlowPeriod>[] = [
    {
      key: "period",
      label: "Month",
      sortable: true,
      render: (p) => (
        <span className="font-medium text-white">
          {formatMonthLabel(p.period)}
          <span className="text-zinc-500 text-[10px] ml-1.5 font-mono">({p.period})</span>
        </span>
      ),
    },
    {
      key: "cashIn",
      label: "Cash In (+)",
      sortable: true,
      align: "right",
      render: (p) => (
        <span className="font-mono tabular-nums text-emerald-400">{formatCurrency(p.cashIn)}</span>
      ),
    },
    {
      key: "cashOut",
      label: "Cash Out (-)",
      sortable: true,
      align: "right",
      render: (p) => (
        <span className="font-mono tabular-nums text-rose-400">{formatCurrency(p.cashOut)}</span>
      ),
    },
    {
      key: "netCashFlow",
      label: "Net Flow",
      sortable: true,
      align: "right",
      render: (p) => (
        <span
          className={`font-mono tabular-nums font-bold ${
            p.netCashFlow >= 0 ? "text-emerald-400" : "text-rose-400"
          }`}
        >
          {p.netCashFlow >= 0 ? "+" : ""}
          {formatCurrency(p.netCashFlow)}
        </span>
      ),
    },
    {
      key: "direction",
      label: "Status",
      render: (p) => (
        <Badge variant={p.netCashFlow >= 0 ? "success" : "danger"} size="sm">
          {p.netCashFlow >= 0 ? "Surplus" : "Cash Burn"}
        </Badge>
      ),
    },
    {
      key: "runningCashTotal",
      label: "Cumulative Position",
      sortable: true,
      align: "right",
      render: (p) => (
        <span className="font-mono tabular-nums font-semibold text-zinc-200">
          {p.runningCashTotal >= 0 ? "+" : ""}
          {formatCurrency(p.runningCashTotal)}
        </span>
      ),
    },
  ];

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* Header View Mode Switch */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-white/10 bg-[#0a0c10] px-3.5 py-2.5">
        <div className="flex items-center gap-2 text-xs text-zinc-300">
          <Badge variant={effectiveBasis === "CASH" ? "info" : "success"} size="sm">
            {effectiveBasis === "CASH" ? "Cash Basis" : "Accrual Basis"}
          </Badge>
          <span>
            {viewMode === "indirect" && indirect
              ? "GAAP Indirect reconciliation from Net Income to Ending Cash"
              : `${periods.length} month(s) of liquid inflow vs outflow`}
          </span>
        </div>

        {indirect && (
          <div className="flex items-center gap-1 bg-zinc-950 border border-white/10 rounded-lg p-0.5 shrink-0">
            <button
              type="button"
              onClick={() => setViewMode("indirect")}
              className={`px-2.5 py-1 rounded text-[11px] font-semibold cursor-pointer transition-colors ${
                viewMode === "indirect" ? "bg-cyan-500/25 text-cyan-200" : "text-zinc-400 hover:text-white"
              }`}
            >
              GAAP Indirect
            </button>
            <button
              type="button"
              onClick={() => setViewMode("monthly")}
              className={`px-2.5 py-1 rounded text-[11px] font-semibold cursor-pointer transition-colors ${
                viewMode === "monthly" ? "bg-cyan-500/25 text-cyan-200" : "text-zinc-400 hover:text-white"
              }`}
            >
              Monthly Trajectory
            </button>
          </div>
        )}
      </div>

      {report.comparison && (
        <div className="rounded-xl border border-cyan-500/25 bg-cyan-500/10 p-3.5 overflow-x-auto">
          <div className="flex items-center justify-between mb-2 text-xs text-cyan-200 font-semibold">
            <span>Prior-Period Cash Flow Comparison</span>
            <span className="font-mono text-[11px] text-zinc-300">
              {report.comparison.startDate || "Start"} → {report.comparison.endDate || "End"}
            </span>
          </div>
          <table className="w-full text-xs">
            <thead>
              <tr className="text-[10px] uppercase tracking-wider text-zinc-400 border-b border-white/10">
                <th className="py-1.5 text-left">Metric</th>
                <th className="py-1.5 text-right">Current</th>
                <th className="py-1.5 text-right">Prior Period</th>
                <th className="py-1.5 text-right">$ Change</th>
                <th className="py-1.5 text-right">% Change</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-white/[0.06] font-mono tabular-nums">
              {[
                {
                  label: "Operating Cash Flow",
                  curr: indirect?.operatingCashFlow ?? report.operatingCashFlow ?? 0,
                  prior: report.comparison.operatingCashFlow,
                },
                {
                  label: "Investing Cash Flow",
                  curr: indirect?.investingCashFlow ?? report.investingCashFlow ?? 0,
                  prior: report.comparison.investingCashFlow,
                },
                {
                  label: "Financing Cash Flow",
                  curr: indirect?.financingCashFlow ?? report.financingCashFlow ?? 0,
                  prior: report.comparison.financingCashFlow,
                },
                {
                  label: "Net Cash Change",
                  curr: indirect?.netChangeInCash ?? report.netCashFlow,
                  prior: report.comparison.netCashChange,
                },
                {
                  label: "Ending Cash",
                  curr: indirect?.endingCash ?? report.endingCash ?? 0,
                  prior: report.comparison.endingCash,
                },
              ].map((row) => {
                const diff = row.curr - row.prior;
                const pctStr =
                  Math.abs(row.prior) < 0.005
                    ? Math.abs(row.curr) < 0.005
                      ? "0.0%"
                      : "N/A"
                    : `${diff >= 0 ? "+" : ""}${((diff / Math.abs(row.prior)) * 100).toFixed(1)}%`;
                return (
                  <tr key={row.label}>
                    <td className="py-1.5 font-sans text-zinc-200">{row.label}</td>
                    <td className="py-1.5 text-right text-white">{formatCurrency(row.curr)}</td>
                    <td className="py-1.5 text-right text-zinc-400">{formatCurrency(row.prior)}</td>
                    <td className={`py-1.5 text-right ${diff >= 0 ? "text-emerald-300" : "text-rose-300"}`}>
                      {diff >= 0 ? "+" : ""}
                      {formatCurrency(diff)}
                    </td>
                    <td className="py-1.5 text-right text-zinc-400">{pctStr}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {/* Actionable Cash Warnings */}
      {indirect && !indirect.isReconciled && (
        <ReportWarningBanner
          severity="error"
          title="Cash Flow Reconciliation Variance"
          badgeText={formatCurrency(indirect.varianceCents / 100)}
          message="Indirect operating + investing + financing flows differ from the GL cash balance change. Inspect Trial Balance to locate unposted or mis-scoped entries."
          actions={
            onOpenTrialBalance
              ? [{ label: "Inspect Trial Balance →", onClick: onOpenTrialBalance, variant: "danger" }]
              : []
          }
        />
      )}

      {burnMonths.length > 0 && (
        <ReportWarningBanner
          severity="warning"
          title="Negative Cash Flow (Burn) Months Detected"
          badgeText={`${burnMonths.length} Burn Month(s)`}
          message={
            <>
              Net cash decreased in {burnMonths.map((m) => formatMonthLabel(m.period)).join(", ")}.
              {report.netCashFlow < 0 && (
                <> Cumulative net cash flow for the period is {formatCurrency(report.netCashFlow)}.</>
              )}
            </>
          }
          actions={[
            {
              label:
                viewMode === "monthly" && burnOnly
                  ? "Show All Months"
                  : `View ${burnMonths.length} Burn Month(s) →`,
              onClick: () => {
                if (viewMode !== "monthly") {
                  setViewMode("monthly");
                  setBurnOnly(true);
                } else {
                  setBurnOnly((b) => !b);
                }
              },
              variant: "warning",
            },
          ]}
        />
      )}

      {indirect && viewMode === "indirect" ? (
        <div className="space-y-4">
          <div
            className={`p-3 rounded-xl border text-xs flex flex-wrap items-center justify-between gap-2 ${
              indirect.isReconciled
                ? "bg-emerald-500/10 border-emerald-500/30 text-emerald-300"
                : "bg-rose-500/10 border-rose-500/30 text-rose-300"
            }`}
          >
            <span className="font-semibold">
              {indirect.isReconciled
                ? "Statement of Cash Flows Reconciles Exactly to Cash Balances"
                : `Cash Flow Variance Detected (${formatCurrency(indirect.varianceCents / 100)})`}
            </span>
            <span className="font-mono text-[11px]">
              Beg: {formatCurrency(indirect.beginningCash)} → End: {formatCurrency(indirect.endingCash)} ({indirect.basis} Basis)
            </span>
          </div>

          <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
            <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">Operating Cash Flow</span>
              <p className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${indirect.operatingCashFlow >= 0 ? "text-emerald-400" : "text-rose-400"}`}>
                {formatCurrency(indirect.operatingCashFlow)}
              </p>
            </div>
            <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">Investing Cash Flow</span>
              <p className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${indirect.investingCashFlow >= 0 ? "text-emerald-400" : "text-amber-300"}`}>
                {formatCurrency(indirect.investingCashFlow)}
              </p>
            </div>
            <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">Financing Cash Flow</span>
              <p className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${indirect.financingCashFlow >= 0 ? "text-sky-300" : "text-amber-300"}`}>
                {formatCurrency(indirect.financingCashFlow)}
              </p>
            </div>
            <div className="cq-card bg-cyan-500/10 border border-cyan-500/30 rounded-xl p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-cyan-300">Ending Cash</span>
              <p className="fluid-kpi-xl font-black mt-1 font-mono tabular-nums text-cyan-200 whitespace-nowrap">
                {formatCurrency(indirect.endingCash)}
              </p>
            </div>
          </div>

          <div className="bg-[#0a0c10] border border-white/10 rounded-xl p-4 sm:p-5 space-y-4 text-xs">
            <div>
              <h4 className="font-bold uppercase tracking-wider text-emerald-300 mb-2">
                Cash Flows from Operating Activities
              </h4>
              <div className="divide-y divide-white/[0.06]">
                <div className="py-2 flex justify-between font-semibold text-white">
                  <span>Net Income</span>
                  <span className="font-mono tabular-nums">{formatCurrency(indirect.netIncome)}</span>
                </div>
                {(indirect.nonCashAdjustments || []).map((l, idx) => (
                  <button
                    type="button"
                    key={`nc-${idx}`}
                    disabled={!l.accountCode || !onInspectAccount}
                    onClick={() => l.accountCode && onInspectAccount?.(l.accountCode)}
                    className={`w-full text-left py-2 flex justify-between text-zinc-300 pl-3 rounded ${
                      l.accountCode && onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer" : ""
                    }`}
                  >
                    <span>{l.label}</span>
                    <span className="font-mono tabular-nums">{formatCurrency(l.amount)}</span>
                  </button>
                ))}
                {(indirect.workingCapitalChanges || []).map((l, idx) => (
                  <button
                    type="button"
                    key={`wc-${idx}`}
                    disabled={!l.accountCode || !onInspectAccount}
                    onClick={() => l.accountCode && onInspectAccount?.(l.accountCode)}
                    className={`w-full text-left py-2 flex justify-between text-zinc-300 pl-3 rounded ${
                      l.accountCode && onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer" : ""
                    }`}
                  >
                    <span>{l.label}</span>
                    <span className="font-mono tabular-nums">{formatCurrency(l.amount)}</span>
                  </button>
                ))}
                <div className="py-2 flex justify-between font-bold text-emerald-300 border-t border-white/10">
                  <span>Net Cash Provided by Operating Activities</span>
                  <span className="font-mono tabular-nums">{formatCurrency(indirect.operatingCashFlow)}</span>
                </div>
              </div>
            </div>

            <div>
              <h4 className="font-bold uppercase tracking-wider text-amber-300 mb-2">
                Cash Flows from Investing Activities
              </h4>
              <div className="divide-y divide-white/[0.06]">
                {(indirect.investingActivities || []).length === 0 ? (
                  <div className="py-2 text-zinc-500 italic">No investing activities in this period</div>
                ) : (
                  (indirect.investingActivities || []).map((l, idx) => (
                    <button
                      type="button"
                      key={`inv-${idx}`}
                      disabled={!l.accountCode || !onInspectAccount}
                      onClick={() => l.accountCode && onInspectAccount?.(l.accountCode)}
                      className={`w-full text-left py-2 flex justify-between text-zinc-300 pl-3 rounded ${
                        l.accountCode && onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer" : ""
                      }`}
                    >
                      <span>{l.label}</span>
                      <span className="font-mono tabular-nums">{formatCurrency(l.amount)}</span>
                    </button>
                  ))
                )}
                <div className="py-2 flex justify-between font-bold text-amber-300 border-t border-white/10">
                  <span>Net Cash Used in Investing Activities</span>
                  <span className="font-mono tabular-nums">{formatCurrency(indirect.investingCashFlow)}</span>
                </div>
              </div>
            </div>

            <div>
              <h4 className="font-bold uppercase tracking-wider text-sky-300 mb-2">
                Cash Flows from Financing Activities
              </h4>
              <div className="divide-y divide-white/[0.06]">
                {(indirect.financingActivities || []).length === 0 ? (
                  <div className="py-2 text-zinc-500 italic">No financing activities in this period</div>
                ) : (
                  (indirect.financingActivities || []).map((l, idx) => (
                    <button
                      type="button"
                      key={`fin-${idx}`}
                      disabled={!l.accountCode || !onInspectAccount}
                      onClick={() => l.accountCode && onInspectAccount?.(l.accountCode)}
                      className={`w-full text-left py-2 flex justify-between text-zinc-300 pl-3 rounded ${
                        l.accountCode && onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer" : ""
                      }`}
                    >
                      <span>{l.label}</span>
                      <span className="font-mono tabular-nums">{formatCurrency(l.amount)}</span>
                    </button>
                  ))
                )}
                <div className="py-2 flex justify-between font-bold text-sky-300 border-t border-white/10">
                  <span>Net Cash Provided by Financing Activities</span>
                  <span className="font-mono tabular-nums">{formatCurrency(indirect.financingCashFlow)}</span>
                </div>
              </div>
            </div>

            <div className="pt-3 border-t-2 border-white/15 space-y-1.5 font-mono">
              <div className="flex justify-between text-zinc-300">
                <span className="font-sans font-semibold">Net Change in Cash</span>
                <span>{formatCurrency(indirect.netChangeInCash)}</span>
              </div>
              <div className="flex justify-between text-zinc-400">
                <span className="font-sans">Cash at Beginning of Period</span>
                <span>{formatCurrency(indirect.beginningCash)}</span>
              </div>
              <div className="flex justify-between text-white font-bold text-sm pt-1 border-t border-white/10">
                <span className="font-sans">Cash at End of Period</span>
                <span className="text-cyan-300">{formatCurrency(indirect.endingCash)}</span>
              </div>
            </div>
          </div>
        </div>
      ) : (
        <>
          <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
            <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
                Total Cash In (Deposits)
              </span>
              <p className="fluid-kpi-xl font-black text-emerald-400 mt-1 font-mono tabular-nums whitespace-nowrap">
                {formatCurrency(report.totalCashIn)}
              </p>
              <span className="text-[10px] text-zinc-400 font-mono tabular-nums">
                Avg: {formatCurrency(report.avgMonthlyInflow)} / mo
              </span>
            </div>

            <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
                Total Cash Out (Disbursements)
              </span>
              <p className="fluid-kpi-xl font-black text-rose-400 mt-1 font-mono tabular-nums whitespace-nowrap">
                {formatCurrency(report.totalCashOut)}
              </p>
              <span className="text-[10px] text-zinc-400 font-mono tabular-nums">
                Avg: {formatCurrency(report.avgMonthlyOutflow)} / mo
              </span>
            </div>

            <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
                Net Cash Flow
              </span>
              <p
                className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${
                  report.netCashFlow >= 0 ? "text-emerald-400" : "text-rose-400"
                }`}
              >
                {report.netCashFlow >= 0 ? "+" : ""}
                {formatCurrency(report.netCashFlow)}
              </p>
              <span className="text-[10px] text-zinc-400">
                {report.netCashFlow >= 0 ? "Cash surplus accrued" : "Net cash burn rate"}
              </span>
            </div>

            <div className="cq-card bg-cyan-500/10 border border-cyan-500/30 rounded-xl p-2.5 sm:p-3.5 min-w-0">
              <div className="flex items-center justify-between gap-1 flex-wrap">
                <span className="text-[10px] font-bold uppercase tracking-wider text-cyan-300">
                  Cash Savings Rate
                </span>
                <Badge variant="cyan" size="sm">Retention</Badge>
              </div>
              <p className="fluid-kpi-xl font-black text-cyan-300 mt-1 font-mono tabular-nums whitespace-nowrap">
                {report.savingsRatePercent.toFixed(1)}%
              </p>
              <span className="text-[10px] text-cyan-400/80">Retained of gross cash inflow</span>
            </div>
          </div>

          <div className="flex items-center justify-between text-xs px-1">
            <span className="font-semibold text-zinc-300">
              Monthly Cash Flow Trajectory ({sortedPeriods.length} shown)
            </span>
            {burnMonths.length > 0 && (
              <button
                type="button"
                onClick={() => setBurnOnly((b) => !b)}
                className={`px-2.5 py-1 rounded-lg border text-[11px] font-semibold cursor-pointer transition-colors ${
                  burnOnly
                    ? "bg-amber-500/20 border-amber-500/40 text-amber-200"
                    : "bg-white/5 border-white/10 text-zinc-300 hover:bg-white/10"
                }`}
              >
                {burnOnly ? "Showing Burn Months Only (Reset)" : `Filter Burn Months (${burnMonths.length})`}
              </button>
            )}
          </div>

          <DataTable
            columns={columns}
            data={sortedPeriods}
            rowKey={(p) => p.period}
            sortField={sortField}
            sortDirection={sortDir}
            onSort={handleSort}
            emptyState={
              <div className="py-8 text-center text-zinc-400 text-xs rounded-xl border border-white/10 bg-[#0a0c10]">
                No cash transactions recorded within this date range.
              </div>
            }
          />
        </>
      )}
    </div>
  );
}
