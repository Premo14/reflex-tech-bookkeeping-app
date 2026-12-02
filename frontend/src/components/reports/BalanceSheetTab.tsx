import type { BalanceSheetReport } from "../../types/models";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatCurrency } from "../../utils/formatCurrency";
import { Badge } from "../ui/Badge";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface BalanceSheetTabProps {
  report: BalanceSheetReport | null;
  isLoading: boolean;
  basis?: "ACCRUAL" | "CASH";
  onInspectAccount?: (accountCode: string, accountId?: number) => void;
  onOpenTrialBalance?: () => void;
  onViewUncategorized?: () => void;
}

export function BalanceSheetTab({
  report,
  isLoading,
  basis = "ACCRUAL",
  onInspectAccount,
  onOpenTrialBalance,
  onViewUncategorized,
}: BalanceSheetTabProps) {
  if (isLoading && !report) {
    return (
      <div className="py-12 flex justify-center">
        <LoadingSpinner size="lg" color="text-sky-400" />
      </div>
    );
  }
  if (!report) {
    return (
      <div className="py-12 text-center text-zinc-400 text-sm rounded-xl border border-white/10 bg-[#0a0c10]">
        No Balance Sheet data available.
      </div>
    );
  }

  const effectiveBasis = (report.basis || basis).toUpperCase() === "CASH" ? "CASH" : "ACCRUAL";
  const negativeCashAccounts = (report.assets || []).filter(
    (a) => (a.subType === "BANK" || a.subType === "SAVINGS" || a.subType === "CASH" || a.accountCode.startsWith("10")) && !a.isContra && a.balance < 0
  );
  const clearingAccounts = (report.assets || []).filter(
    (a) => (a.accountCode === "1040" || a.accountCode === "1090") && Math.abs(a.balance) > 0.009
  );
  const openingBalEquity = (report.equity || []).find(
    (e) => e.accountCode === "3090" && Math.abs(e.balance) > 0.009
  );
  const comp = report.comparison;
  const formatDeltaPct = (curr: number, prior: number): string => {
    if (Math.abs(prior) < 0.005) {
      return Math.abs(curr) < 0.005 ? "0.0%" : "N/A";
    }
    const pct = ((curr - prior) / Math.abs(prior)) * 100;
    return `${pct >= 0 ? "+" : ""}${pct.toFixed(1)}%`;
  };
  const renderDeltaCells = (curr: number, prior: number | undefined) => {
    if (!comp) return null;
    const p = prior ?? 0;
    const diff = curr - p;
    return (
      <span className="flex items-center gap-3 text-[11px] font-mono tabular-nums shrink-0">
        <span className="text-zinc-400 w-24 text-right">{formatCurrency(p)}</span>
        <span className={`w-24 text-right ${diff >= 0 ? "text-emerald-300" : "text-rose-300"}`}>
          {diff >= 0 ? "+" : ""}
          {formatCurrency(diff)}
        </span>
        <span className="text-zinc-400 w-16 text-right">{formatDeltaPct(curr, p)}</span>
      </span>
    );
  };

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* KPI Strip */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-2 sm:gap-2.5">
        <div className="cq-card p-3 sm:p-4 rounded-xl bg-[#0a0c10] border border-white/10 min-w-0">
          <div className="text-[10px] uppercase tracking-wider text-zinc-400 font-bold">Total Assets</div>
          <div className="fluid-kpi-xl font-black font-mono tabular-nums text-emerald-300 mt-1 whitespace-nowrap">
            {formatCurrency(report.totalAssets)}
          </div>
          <div className="text-[10px] text-zinc-500 mt-0.5">{(report.assets || []).length} asset accounts</div>
        </div>
        <div className="cq-card p-3 sm:p-4 rounded-xl bg-[#0a0c10] border border-white/10 min-w-0">
          <div className="text-[10px] uppercase tracking-wider text-zinc-400 font-bold">Total Liabilities</div>
          <div className="fluid-kpi-xl font-black font-mono tabular-nums text-amber-300 mt-1 whitespace-nowrap">
            {formatCurrency(report.totalLiabilities)}
          </div>
          <div className="text-[10px] text-zinc-500 mt-0.5">
            {(report.liabilities || []).length} liability accounts
          </div>
        </div>
        <div className="cq-card p-3 sm:p-4 rounded-xl bg-[#0a0c10] border border-white/10 min-w-0">
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <span className="text-[10px] uppercase tracking-wider text-zinc-400 font-bold">
              Total Equity (incl. Net Income)
            </span>
            <Badge variant={effectiveBasis === "CASH" ? "info" : "success"} size="sm">
              {effectiveBasis === "CASH" ? "Cash" : "Accrual"}
            </Badge>
          </div>
          <div className="fluid-kpi-xl font-black font-mono tabular-nums text-sky-300 mt-1 whitespace-nowrap">
            {formatCurrency(report.totalEquity)}
          </div>
          <div className="text-[10px] text-zinc-500 mt-0.5 font-mono">
            Net Income: {formatCurrency(report.netIncome)}
          </div>
        </div>
      </div>

      {/* Equation Verification Bar */}
      <div
        className={`p-3 rounded-xl border text-xs flex flex-wrap items-center justify-between gap-2 ${
          report.isBalanced
            ? "bg-emerald-500/10 border-emerald-500/30 text-emerald-300"
            : "bg-rose-500/10 border-rose-500/30 text-rose-200"
        }`}
      >
        <span className="font-semibold">
          {report.isBalanced
            ? "Accounting Equation Balanced: Assets = Liabilities + Equity"
            : `Out of Balance by ${formatCurrency(report.varianceCents / 100)}`}
        </span>
        <div className="flex items-center gap-2">
          <span className="font-mono text-[11px]">
            As of {formatDateMMDDYYYY(report.asOfDate)} ({effectiveBasis} Basis)
          </span>
          {!report.isBalanced && onOpenTrialBalance && (
            <button
              type="button"
              onClick={onOpenTrialBalance}
              className="px-2 py-1 rounded bg-rose-500/20 border border-rose-500/40 text-rose-100 hover:bg-rose-500/30 font-semibold cursor-pointer"
            >
              Inspect Trial Balance →
            </button>
          )}
        </div>
      </div>

      {/* Actionable Warnings */}
      {negativeCashAccounts.length > 0 && (
        <ReportWarningBanner
          severity="error"
          title="Overdrawn / Negative Cash Balance"
          badgeText={`${negativeCashAccounts.length} Account(s)`}
          message={
            <>
              Cash account(s) showing negative balance:{" "}
              {negativeCashAccounts.map((a) => `${a.accountCode} ${a.accountName} (${formatCurrency(a.balance)})`).join(", ")}.
              Review missing deposits or duplicate outflows.
            </>
          }
          actions={
            onInspectAccount
              ? [
                  {
                    label: `Inspect ${negativeCashAccounts[0].accountCode} →`,
                    onClick: () =>
                      onInspectAccount(negativeCashAccounts[0].accountCode, negativeCashAccounts[0].accountId),
                    variant: "danger",
                  },
                ]
              : []
          }
        />
      )}

      {openingBalEquity && (
        <ReportWarningBanner
          severity="warning"
          title="Opening Balance Equity (3090) Not Cleared"
          badgeText={formatCurrency(openingBalEquity.balance)}
          message="Account 3090 carries an unallocated opening equity balance. Reclassify to Owner's Capital or Retained Earnings before year-end close."
          actions={[
            ...(onInspectAccount
              ? [
                  {
                    label: "Inspect 3090 GL →",
                    onClick: () => onInspectAccount(openingBalEquity.accountCode, openingBalEquity.accountId),
                    variant: "warning" as const,
                  },
                ]
              : []),
            ...(onViewUncategorized
              ? [
                  {
                    label: "Open Ledger →",
                    onClick: onViewUncategorized,
                    variant: "secondary" as const,
                  },
                ]
              : []),
          ]}
        />
      )}

      {clearingAccounts.length > 0 && (
        <ReportWarningBanner
          severity="warning"
          title="Uncleared Funds in Transit (1040 / 1090)"
          badgeText={`${clearingAccounts.length} Account(s)`}
          message={
            <>
              Non-zero clearing balances:{" "}
              {clearingAccounts.map((a) => `${a.accountCode} ${a.accountName}: ${formatCurrency(a.balance)}`).join(" • ")}.
              Match bank payouts to invoices to clear transit accounts.
            </>
          }
          actions={
            onInspectAccount
              ? [
                  {
                    label: `Inspect ${clearingAccounts[0].accountCode} →`,
                    onClick: () => onInspectAccount(clearingAccounts[0].accountCode, clearingAccounts[0].accountId),
                    variant: "warning",
                  },
                ]
              : []
          }
        />
      )}

      {/* Assets vs Liabilities & Equity Grid */}
      {comp && (
        <div className="px-3.5 py-2 rounded-xl border border-sky-500/25 bg-sky-500/10 text-xs flex flex-wrap items-center justify-between gap-2 text-sky-200">
          <span>
            Comparing Current ({formatDateMMDDYYYY(report.asOfDate)}) vs Prior (
            {formatDateMMDDYYYY(comp.asOfDate)})
          </span>
          <span className="font-mono text-[11px] text-zinc-300">
            Columns: Current | Prior Period | $ Change | % Change
          </span>
        </div>
      )}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="border border-white/10 rounded-xl bg-[#0a0c10] overflow-hidden">
          <div className="px-4 py-2.5 bg-zinc-900/90 border-b border-white/10 flex items-center justify-between">
            <span className="font-semibold text-sm text-emerald-300">Assets</span>
            {comp ? (
              <span className="flex items-center gap-3 text-[10px] font-mono uppercase text-zinc-400">
                <span className="w-24 text-right">Current</span>
                <span className="w-24 text-right">Prior Period</span>
                <span className="w-24 text-right">$ Change</span>
                <span className="w-16 text-right">% Change</span>
              </span>
            ) : (
              <span className="text-[11px] text-zinc-500">Click row to inspect GL</span>
            )}
          </div>
          <div className="divide-y divide-white/[0.06]">
            {(report.assets || []).map((a) => (
              <button
                type="button"
                key={a.accountId || a.accountCode}
                onClick={() => onInspectAccount?.(a.accountCode, a.accountId)}
                className={`w-full text-left px-4 py-2.5 flex items-center justify-between gap-2 text-xs ${
                  onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer transition-colors" : ""
                }`}
              >
                <span className="text-zinc-200 flex items-center gap-2 min-w-0">
                  <span className="font-mono text-zinc-400 shrink-0">{a.accountCode}</span>
                  <span className="truncate">{a.accountName}</span>
                  {a.balance < 0 && !a.isContra && (
                    <Badge variant="danger" size="sm">Negative</Badge>
                  )}
                </span>
                <span className="flex items-center gap-3 shrink-0">
                  <span className={`font-mono tabular-nums font-medium ${comp ? "w-24 text-right" : ""} ${a.balance < 0 ? "text-rose-300" : "text-white"}`}>
                    {formatCurrency(a.balance)}
                  </span>
                  {renderDeltaCells(a.balance, comp?.accountsByCode?.[a.accountCode])}
                </span>
              </button>
            ))}
            <div className="px-4 py-2.5 bg-zinc-950/80 flex items-center justify-between gap-2 text-xs font-bold text-emerald-300 border-t border-white/10">
              <span>Total Assets</span>
              <span className="flex items-center gap-3 shrink-0">
                <span className={`font-mono tabular-nums ${comp ? "w-24 text-right" : ""}`}>
                  {formatCurrency(report.totalAssets)}
                </span>
                {renderDeltaCells(report.totalAssets, comp?.totalAssets)}
              </span>
            </div>
          </div>
        </div>

        <div className="space-y-4">
          <div className="border border-white/10 rounded-xl bg-[#0a0c10] overflow-hidden">
            <div className="px-4 py-2.5 bg-zinc-900/90 border-b border-white/10 flex items-center justify-between font-semibold text-sm text-amber-300">
              <span>Liabilities</span>
              {comp && (
                <span className="flex items-center gap-3 text-[10px] font-mono uppercase text-zinc-400 font-normal">
                  <span className="w-24 text-right">Current</span>
                  <span className="w-24 text-right">Prior Period</span>
                  <span className="w-24 text-right">$ Change</span>
                  <span className="w-16 text-right">% Change</span>
                </span>
              )}
            </div>
            <div className="divide-y divide-white/[0.06]">
              {(report.liabilities || []).map((l) => (
                <button
                  type="button"
                  key={l.accountId || l.accountCode}
                  onClick={() => onInspectAccount?.(l.accountCode, l.accountId)}
                  className={`w-full text-left px-4 py-2.5 flex items-center justify-between gap-2 text-xs ${
                    onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer transition-colors" : ""
                  }`}
                >
                  <span className="text-zinc-200 truncate">
                    <span className="font-mono text-zinc-400 mr-2">{l.accountCode}</span>
                    {l.accountName}
                  </span>
                  <span className="flex items-center gap-3 shrink-0">
                    <span className={`font-mono tabular-nums text-white ${comp ? "w-24 text-right" : ""}`}>
                      {formatCurrency(l.balance)}
                    </span>
                    {renderDeltaCells(l.balance, comp?.accountsByCode?.[l.accountCode])}
                  </span>
                </button>
              ))}
              <div className="px-4 py-2.5 bg-zinc-950/80 flex items-center justify-between gap-2 text-xs font-bold text-amber-300 border-t border-white/10">
                <span>Total Liabilities</span>
                <span className="flex items-center gap-3 shrink-0">
                  <span className={`font-mono tabular-nums ${comp ? "w-24 text-right" : ""}`}>
                    {formatCurrency(report.totalLiabilities)}
                  </span>
                  {renderDeltaCells(report.totalLiabilities, comp?.totalLiabilities)}
                </span>
              </div>
            </div>
          </div>

          <div className="border border-white/10 rounded-xl bg-[#0a0c10] overflow-hidden">
            <div className="px-4 py-2.5 bg-zinc-900/90 border-b border-white/10 flex items-center justify-between font-semibold text-sm text-sky-300">
              <span>Equity</span>
              {comp && (
                <span className="flex items-center gap-3 text-[10px] font-mono uppercase text-zinc-400 font-normal">
                  <span className="w-24 text-right">Current</span>
                  <span className="w-24 text-right">Prior Period</span>
                  <span className="w-24 text-right">$ Change</span>
                  <span className="w-16 text-right">% Change</span>
                </span>
              )}
            </div>
            <div className="divide-y divide-white/[0.06]">
              {(report.equity || []).map((eq) => (
                <button
                  type="button"
                  key={eq.accountId || eq.accountCode}
                  onClick={() => onInspectAccount?.(eq.accountCode, eq.accountId)}
                  className={`w-full text-left px-4 py-2.5 flex items-center justify-between gap-2 text-xs ${
                    onInspectAccount ? "hover:bg-white/[0.04] cursor-pointer transition-colors" : ""
                  }`}
                >
                  <span className="text-zinc-200 flex items-center gap-2 min-w-0">
                    <span className="font-mono text-zinc-400 shrink-0">{eq.accountCode}</span>
                    <span className="truncate">{eq.accountName}</span>
                    {eq.accountCode === "3090" && Math.abs(eq.balance) > 0.009 && (
                      <Badge variant="warning" size="sm">Needs Reclass</Badge>
                    )}
                  </span>
                  <span className="flex items-center gap-3 shrink-0">
                    <span className={`font-mono tabular-nums text-white ${comp ? "w-24 text-right" : ""}`}>
                      {formatCurrency(eq.balance)}
                    </span>
                    {renderDeltaCells(eq.balance, comp?.accountsByCode?.[eq.accountCode])}
                  </span>
                </button>
              ))}
              <div className="px-4 py-2.5 flex items-center justify-between gap-2 text-xs">
                <span className="text-zinc-300 italic">Current Period Net Income</span>
                <span className="flex items-center gap-3 shrink-0">
                  <span className={`font-mono tabular-nums text-white ${comp ? "w-24 text-right" : ""}`}>
                    {formatCurrency(report.netIncome)}
                  </span>
                  {renderDeltaCells(report.netIncome, comp?.netIncome)}
                </span>
              </div>
              <div className="px-4 py-2.5 bg-zinc-950/80 flex items-center justify-between gap-2 text-xs font-bold text-sky-300 border-t border-white/10">
                <span>Total Liabilities + Equity</span>
                <span className="flex items-center gap-3 shrink-0">
                  <span className={`font-mono tabular-nums ${comp ? "w-24 text-right" : ""}`}>
                    {formatCurrency(report.liabilitiesPlusEquity)}
                  </span>
                  {renderDeltaCells(
                    report.liabilitiesPlusEquity,
                    comp ? comp.totalLiabilities + comp.totalEquity : undefined
                  )}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
