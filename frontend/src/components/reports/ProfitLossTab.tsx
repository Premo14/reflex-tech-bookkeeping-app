import { useState } from "react";
import { Badge } from "../ui/Badge";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import type { ProfitLossReport } from "../../types/models";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatCurrency } from "../../utils/formatCurrency";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface ProfitLossTabProps {
  report: ProfitLossReport | null;
  isLoading: boolean;
  basis?: "ACCRUAL" | "CASH";
  onViewUncategorized?: () => void;
  onInspectAccount?: (accountCode: string, accountId?: number) => void;
  onClose: () => void;
}

export function ProfitLossTab({
  report,
  isLoading,
  basis = "ACCRUAL",
  onViewUncategorized,
  onInspectAccount,
  onClose,
}: ProfitLossTabProps) {
  const [showExcludedDetails, setShowExcludedDetails] = useState(false);

  if (!report && isLoading) {
    return (
      <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
        <LoadingSpinner size="lg" color="text-emerald-500" className="mb-3" />
        <p className="text-sm">Generating Profit &amp; Loss statement...</p>
      </div>
    );
  }

  if (!report) {
    return (
      <div className="py-10 flex items-center justify-center text-zinc-400 flex-col rounded-xl border border-white/10 bg-[#0a0c10]">
        <svg className="w-10 h-10 mb-3 opacity-30" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M9 17v-2m3 2v-4m3 4v-6m2 10H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
        </svg>
        <p className="text-sm">Select dates and generate to view P&amp;L</p>
      </div>
    );
  }

  const effectiveBasis = (report.basis || basis).toUpperCase() === "CASH" ? "CASH" : "ACCRUAL";
  const hasCogs = Boolean(report.totalCogs && report.totalCogs !== 0);
  const opExLines =
    hasCogs && report.operatingExpenses?.length ? report.operatingExpenses : report.expenses ?? [];
  const opExTotal =
    hasCogs && report.totalOperatingExpenses !== undefined ? report.totalOperatingExpenses : report.totalExpenses;

  const totalUncatCount = (report.uncategorizedTxCount || 0) + (report.uncategorizedExpCount || 0);
  const suspenseRev = (report.revenue ?? []).find((r) => r.accountCode === "9998");
  const suspenseExp = (report.expenses ?? []).find((e) => e.accountCode === "9999");
  const topExpense = [...(report.expenses ?? [])].sort((a, b) => b.total - a.total)[0];
  const excludedCount = (report.excludedTxCount || 0) + (report.excludedExpCount || 0);

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* KPI Summary Strip */}
      <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">Total Revenue</span>
          <p className="fluid-kpi-xl font-black text-emerald-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalRevenue)}
          </p>
          <span className="text-[10px] text-zinc-500">
            {(report.revenue ?? []).length} revenue accounts
          </span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            {hasCogs ? "Gross Profit" : "Operating Expenses"}
          </span>
          <p className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${hasCogs ? "text-emerald-300" : "text-rose-400"}`}>
            {formatCurrency(hasCogs ? report.grossProfit ?? 0 : report.totalExpenses)}
          </p>
          <span className="text-[10px] text-zinc-500 font-mono">
            {hasCogs && report.grossMarginPercent !== undefined
              ? `${report.grossMarginPercent.toFixed(1)}% gross margin`
              : `${opExLines.length} expense accounts`}
          </span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">Total Expenses</span>
          <p className="fluid-kpi-xl font-black text-rose-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalExpenses)}
          </p>
          <span className="text-[10px] text-zinc-500">
            {hasCogs ? `Includes ${formatCurrency(report.totalCogs ?? 0)} COGS` : "Deductible operating spend"}
          </span>
        </div>

        <div
          className={`cq-card rounded-xl border p-2.5 sm:p-3.5 min-w-0 ${
            report.netIncome >= 0
              ? "bg-emerald-500/10 border-emerald-500/30"
              : "bg-rose-500/10 border-rose-500/30"
          }`}
        >
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-300">Net Income</span>
            <Badge variant={report.netIncome >= 0 ? "success" : "danger"} size="sm">
              {effectiveBasis === "CASH" ? "Cash" : "Accrual"}
            </Badge>
          </div>
          <p
            className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${
              report.netIncome >= 0 ? "text-emerald-300" : "text-rose-300"
            }`}
          >
            {formatCurrency(report.netIncome)}
          </p>
          <span className="text-[10px] text-zinc-400 font-mono">
            {report.netMarginPercent !== undefined ? `${report.netMarginPercent.toFixed(1)}% net margin` : "Operating bottom line"}
          </span>
        </div>
      </div>

      {/* Actionable Warnings */}
      {totalUncatCount > 0 && (
        <ReportWarningBanner
          severity="warning"
          title="Uncategorized Items in Suspense"
          badgeText={`${totalUncatCount} Uncategorized`}
          message={
            <>
              There are {report.uncategorizedTxCount} transactions and {report.uncategorizedExpCount} expenses
              without an assigned category in this period (booked to Suspense 9998 / 9999).
            </>
          }
          actions={[
            ...(onInspectAccount && suspenseExp
              ? [
                  {
                    label: "Inspect Suspense 9999",
                    onClick: () => onInspectAccount("9999", suspenseExp.accountId),
                    variant: "warning" as const,
                  },
                ]
              : []),
            ...(onInspectAccount && suspenseRev
              ? [
                  {
                    label: "Inspect Suspense 9998",
                    onClick: () => onInspectAccount("9998", suspenseRev.accountId),
                    variant: "warning" as const,
                  },
                ]
              : []),
            ...(onViewUncategorized
              ? [
                  {
                    label: "Filter Uncategorized in Ledger →",
                    onClick: () => {
                      onViewUncategorized();
                      onClose();
                    },
                    variant: "warning" as const,
                  },
                ]
              : []),
          ]}
        />
      )}

      {report.netIncome < 0 && (
        <ReportWarningBanner
          severity="error"
          title="Operating Loss in Period"
          badgeText={formatCurrency(report.netIncome)}
          message={
            <>
              Expenses exceeded revenue on {effectiveBasis.toLowerCase()} basis.
              {topExpense && (
                <>
                  {" "}
                  Largest cost driver: <strong>{topExpense.accountName}</strong> ({formatCurrency(topExpense.total)}).
                </>
              )}
            </>
          }
          actions={
            onInspectAccount && topExpense
              ? [
                  {
                    label: `Inspect ${topExpense.accountCode} ${topExpense.accountName} →`,
                    onClick: () => onInspectAccount(topExpense.accountCode, topExpense.accountId),
                    variant: "danger",
                  },
                ]
              : []
          }
        />
      )}

      {/* Statement Table */}
      <div className="rounded-xl border border-white/10 bg-[#0a0c10] p-4 sm:p-6 space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-white/10 pb-3.5">
          <div>
            <h3 className="text-base font-bold uppercase tracking-wider text-white">
              Profit and Loss Statement
            </h3>
            <p className="text-xs text-zinc-400 mt-0.5 font-mono tabular-nums">
              {report.startDate || report.endDate
                ? `${formatDateMMDDYYYY(report.startDate) || "Beginning"} – ${formatDateMMDDYYYY(report.endDate) || "Present"}`
                : "All Time (Open Books)"}
            </p>
          </div>
          <div className="flex items-center gap-2">
            <Badge variant={effectiveBasis === "CASH" ? "info" : "success"} size="sm">
              {effectiveBasis === "CASH" ? "Cash Basis" : "Accrual Basis"}
            </Badge>
            <span className="text-[11px] text-zinc-500">Click any line to inspect GL entries</span>
          </div>
        </div>

        {/* Revenue Section */}
        <div>
          <h4 className="text-[11px] font-bold text-zinc-400 uppercase tracking-wider mb-2">
            I. Operating Revenue
          </h4>
          <div className="divide-y divide-white/[0.06] border-y border-white/10">
            {(report.revenue ?? []).map((line) => {
              const pct = report.totalRevenue > 0 ? (line.total / report.totalRevenue) * 100 : 0;
              return (
                <button
                  type="button"
                  key={line.accountCode}
                  onClick={() => onInspectAccount?.(line.accountCode, line.accountId)}
                  className={`w-full text-left flex justify-between items-center gap-3 py-2 px-2 rounded transition-colors min-w-0 text-xs ${
                    onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer" : ""
                  }`}
                >
                  <span className="text-zinc-200 truncate min-w-0 flex-1 flex items-center gap-2">
                    <span className="text-zinc-400 text-[11px] font-mono shrink-0">{line.accountCode}</span>
                    <span className="truncate">{line.accountName}</span>
                    {line.accountCode === "9998" && (
                      <Badge variant="warning" size="sm">Suspense</Badge>
                    )}
                  </span>
                  <span className="hidden min-[380px]:inline-block font-mono text-[11px] text-zinc-500 shrink-0 w-12 sm:w-14 text-right">
                    {pct.toFixed(1)}%
                  </span>
                  <span className="font-semibold font-mono tabular-nums text-right shrink-0 whitespace-nowrap text-white min-w-[5.5rem] sm:w-28">
                    {formatCurrency(line.total)}
                  </span>
                </button>
              );
            })}
            {(report.revenue ?? []).length === 0 && (
              <div className="text-xs text-zinc-400 py-3 px-2 italic">No revenue recorded</div>
            )}
          </div>
          <div className="flex justify-between items-center gap-3 py-2.5 px-2 text-xs font-bold">
            <span className="text-white uppercase tracking-wider">Total Revenue</span>
            <span className="font-mono tabular-nums text-emerald-400">{formatCurrency(report.totalRevenue)}</span>
          </div>
        </div>

        {hasCogs && (
          <div className="bg-zinc-900/50 border border-white/10 rounded-xl px-3.5 py-2.5 space-y-1.5 text-xs">
            <div className="flex justify-between items-center text-zinc-300">
              <span>Less: Cost of Goods Sold (COGS)</span>
              <span className="font-mono tabular-nums text-amber-300">({formatCurrency(report.totalCogs ?? 0)})</span>
            </div>
            <div className="flex justify-between items-center font-bold pt-1.5 border-t border-white/10">
              <span className="text-white">
                Gross Profit{" "}
                {report.grossMarginPercent !== undefined && (
                  <span className="text-[11px] font-normal text-zinc-400 ml-1">
                    ({report.grossMarginPercent.toFixed(1)}% margin)
                  </span>
                )}
              </span>
              <span className="font-mono tabular-nums text-emerald-300">{formatCurrency(report.grossProfit ?? 0)}</span>
            </div>
          </div>
        )}

        {/* Expenses Section */}
        <div>
          <h4 className="text-[11px] font-bold text-zinc-400 uppercase tracking-wider mb-2">
            {hasCogs ? "III." : "II."} Operating Expenses
          </h4>
          <div className="divide-y divide-white/[0.06] border-y border-white/10">
            {opExLines.map((line) => {
              const pct = opExTotal > 0 ? (line.total / opExTotal) * 100 : 0;
              return (
                <button
                  type="button"
                  key={line.accountCode}
                  onClick={() => onInspectAccount?.(line.accountCode, line.accountId)}
                  className={`w-full text-left flex justify-between items-center gap-3 py-2 px-2 rounded transition-colors min-w-0 text-xs ${
                    onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer" : ""
                  }`}
                >
                  <span className="text-zinc-200 truncate min-w-0 flex-1 flex items-center gap-2">
                    <span className="text-zinc-400 text-[11px] font-mono shrink-0">{line.accountCode}</span>
                    <span className="truncate">{line.accountName}</span>
                    {line.accountCode === "9999" && (
                      <Badge variant="warning" size="sm">Suspense</Badge>
                    )}
                  </span>
                  <span className="hidden min-[380px]:inline-block font-mono text-[11px] text-zinc-500 shrink-0 w-12 sm:w-14 text-right">
                    {pct.toFixed(1)}%
                  </span>
                  <span className="font-semibold font-mono tabular-nums text-right shrink-0 whitespace-nowrap text-white min-w-[5.5rem] sm:w-28">
                    {formatCurrency(line.total)}
                  </span>
                </button>
              );
            })}
            {opExLines.length === 0 && (
              <div className="text-xs text-zinc-400 py-3 px-2 italic">No expenses recorded</div>
            )}
          </div>
          <div className="flex justify-between items-center gap-3 py-2.5 px-2 text-xs font-bold">
            <span className="text-white uppercase tracking-wider">Total Operating Expenses</span>
            <span className="font-mono tabular-nums text-rose-400">{formatCurrency(opExTotal)}</span>
          </div>
        </div>

        {/* Bottom Line */}
        <div className="pt-4 border-t-2 border-white/15 flex justify-between items-center">
          <div>
            <span className="text-base font-bold uppercase tracking-wider text-white">Net Income</span>
            {report.netMarginPercent !== undefined && (
              <span className="block text-[11px] text-zinc-400 mt-0.5">
                Net Profit Margin:{" "}
                <strong
                  className={`font-mono tabular-nums font-bold ${
                    report.netIncome >= 0 ? "text-emerald-400" : "text-rose-400"
                  }`}
                >
                  {report.netMarginPercent.toFixed(1)}%
                </strong>
              </span>
            )}
          </div>
          <span
            className={`text-xl font-black font-mono tabular-nums ${
              report.netIncome >= 0 ? "text-emerald-400" : "text-rose-400"
            }`}
          >
            {formatCurrency(report.netIncome)}
          </span>
        </div>

        {Boolean(report.totalTax && report.totalTax > 0) && (
          <div className="pt-3 border-t border-white/10 flex justify-between items-center text-xs text-zinc-400">
            <span>Cumulative Sales Tax Paid (Extracted from Receipts):</span>
            <span className="font-semibold font-mono tabular-nums text-zinc-200">
              {formatCurrency(report.totalTax ?? 0)}
            </span>
          </div>
        )}

        {excludedCount > 0 && (
          <div className="pt-2 border-t border-white/10 text-xs">
            <button
              type="button"
              onClick={() => setShowExcludedDetails((v) => !v)}
              className="flex items-center justify-between w-full text-left text-zinc-400 hover:text-zinc-200 cursor-pointer py-1"
            >
              <span className="font-semibold">
                Excluded Non-Operating Items Omitted ({excludedCount})
              </span>
              <span className="font-mono text-[11px]">{showExcludedDetails ? "Hide ▲" : "Details ▼"}</span>
            </button>
            {showExcludedDetails && (
              <ul className="text-xs text-zinc-400 mt-1.5 list-disc list-inside space-y-0.5 pl-1">
                {report.excludedTxCount > 0 && (
                  <li>
                    {report.excludedTxCount} Excluded Transactions ({formatCurrency(report.excludedTxTotal)})
                  </li>
                )}
                {report.excludedExpCount > 0 && (
                  <li>
                    {report.excludedExpCount} Excluded Expenses ({formatCurrency(report.excludedExpTotal)})
                  </li>
                )}
              </ul>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
