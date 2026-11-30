import { useState } from "react";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { Input } from "../ui/Input";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import { Select } from "../ui/Select";
import type { ScheduleCReport } from "../../types/models";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatCurrency } from "../../utils/formatCurrency";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface ScheduleCTabProps {
  report: ScheduleCReport | null;
  isLoading: boolean;
  taxYear: number;
  expandedLines: Set<string>;
  onToggleLineExpand: (lineNumber: string) => void;
  onInspectAccount?: (accountCode: string, accountId?: number) => void;
  onViewUncategorized?: () => void;
  onClose: () => void;
}

const IRS_MILEAGE_RATES: Record<string, number> = {
  "2024": 0.67,
  "2025": 0.7,
  "2026": 0.7,
};

export function ScheduleCTab({
  report,
  isLoading,
  taxYear,
  expandedLines,
  onToggleLineExpand,
  onInspectAccount,
  onViewUncategorized,
  onClose,
}: ScheduleCTabProps) {
  const [mileageYear, setMileageYear] = useState<string>(
    IRS_MILEAGE_RATES[String(taxYear)] ? String(taxYear) : "2026"
  );
  const [annualMiles, setAnnualMiles] = useState<string>("");
  const [officeSqFt, setOfficeSqFt] = useState<string>("");

  if (!report && isLoading) {
    return (
      <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
        <LoadingSpinner size="lg" color="text-amber-500" className="mb-3" />
        <p className="text-sm">Compiling IRS Schedule C Tax Summary...</p>
      </div>
    );
  }

  if (!report) {
    return (
      <div className="py-10 flex items-center justify-center text-zinc-400 flex-col rounded-xl border border-white/10 bg-[#0a0c10]">
        <p className="text-sm">Select a Tax Year above to generate IRS Form 1040 Schedule C.</p>
      </div>
    );
  }

  const uncatTotalCount = (report.uncategorizedTxCount || 0) + (report.uncategorizedExpCount || 0);
  const pastDeadlines = (report.quarterlyDeadlines || []).filter((q) => q.isPast);
  const mealsLine = (report.expenseLines || []).find((l) => l.lineNumber.includes("24b"));
  const carLine = (report.expenseLines || []).find((l) => /^Line 9\b/i.test(l.lineNumber));

  const parsedMiles = Math.max(0, Number(annualMiles) || 0);
  const mileageRate = IRS_MILEAGE_RATES[mileageYear] ?? 0.7;
  const standardMileageDeduction = Math.round(parsedMiles * mileageRate * 100) / 100;
  const actualVehicleExpense = carLine?.deductibleAmount || 0;
  const mileageDelta = Math.round((standardMileageDeduction - actualVehicleExpense) * 100) / 100;

  const parsedSqFt = Math.max(0, Number(officeSqFt) || 0);
  const clampedSqFt = Math.min(300, parsedSqFt);
  const homeOfficeDeduction = clampedSqFt * 5;
  const potentialAdditionalWriteOffs =
    Math.max(0, mileageDelta) + homeOfficeDeduction;

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* KPI Summary Strip */}
      <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Net Receipts (Line 3)
          </span>
          <p className="fluid-kpi-xl font-black text-emerald-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.netReceipts)}
          </p>
          <span className="text-[10px] text-zinc-500">Tax Year {taxYear} cash receipts</span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Gross Profit (Line 7)
          </span>
          <p className="fluid-kpi-xl font-black text-white mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.grossProfit)}
          </p>
          <span className="text-[10px] text-zinc-500">
            COGS: {formatCurrency(report.costOfGoodsSold)}
          </span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Allowable Deductions
          </span>
          <p className="fluid-kpi-xl font-black text-rose-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalExpensesDeductible)}
          </p>
          <span className="text-[10px] text-zinc-500 font-mono">
            {report.nondeductibleMeals > 0
              ? `Excludes ${formatCurrency(report.nondeductibleMeals)} 50% meals`
              : "IRC cash-basis deductible total"}
          </span>
        </div>

        <div
          className={`cq-card rounded-xl border p-2.5 sm:p-3.5 min-w-0 ${
            report.netProfitOrLoss >= 0
              ? "border-amber-500/30 bg-amber-500/5"
              : "border-rose-500/30 bg-rose-500/5"
          }`}
        >
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Line 31 — Net Profit or (Loss)
          </span>
          <p
            className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${
              report.netProfitOrLoss >= 0 ? "text-amber-300" : "text-rose-400"
            }`}
          >
            {formatCurrency(report.netProfitOrLoss)}
          </p>
          <span className="text-[10px] text-zinc-500">
            {report.estimatedQuarterlyTax
              ? `Est. Quarterly 1040-ES: ${formatCurrency(report.estimatedQuarterlyTax)}`
              : "IRS Schedule C taxable profit"}
          </span>
        </div>
      </div>

      {/* Interactive Filing Readiness Warnings */}
      {uncatTotalCount > 0 && (
        <ReportWarningBanner
          severity="error"
          title="Uncategorized Items Missing From Schedule C"
          badgeText={`${uncatTotalCount} Uncategorized Item${uncatTotalCount === 1 ? "" : "s"}`}
          message={`Unclassified activity (${formatCurrency(report.uncategorizedIncomeAmount)} income, ${formatCurrency(
            report.uncategorizedExpenseAmount
          )} expenses) is excluded from IRS deduction lines until assigned to a Chart of Accounts category.`}
          actions={
            onViewUncategorized
              ? [
                  {
                    label: "Resolve Uncategorized in Ledger →",
                    variant: "danger",
                    onClick: () => {
                      onClose();
                      onViewUncategorized();
                    },
                  },
                ]
              : []
          }
        />
      )}

      {report.nondeductibleMeals > 0 && (
        <ReportWarningBanner
          severity="info"
          title="IRC §274 Meals Disallowance Applied (50%)"
          badgeText={`${formatCurrency(report.nondeductibleMeals)} Disallowed`}
          message="Schedule C Line 24b automatically caps business meals at 50% deductibility for IRS tax return preparation."
          actions={
            mealsLine
              ? [
                  {
                    label: expandedLines.has(mealsLine.lineNumber)
                      ? "Hide Line 24b Detail"
                      : "Inspect Line 24b Meals →",
                    variant: "secondary",
                    onClick: () => onToggleLineExpand(mealsLine.lineNumber),
                  },
                ]
              : []
          }
        />
      )}

      {pastDeadlines.length > 0 && (report.estimatedQuarterlyTax || 0) > 0 && (
        <ReportWarningBanner
          severity="warning"
          title="IRS Form 1040-ES Estimated Payment Dates Passed"
          badgeText={`${pastDeadlines.length} Past Window${pastDeadlines.length === 1 ? "" : "s"}`}
          message={`Past due windows (${pastDeadlines.map((d) => `${d.quarter}: ${d.dueDate}`).join(", ")}) may carry underpayment interest if unpaid.`}
        />
      )}

      {/* Part I: Income */}
      <div className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden">
        <div className="px-4 py-2.5 border-b border-white/10 flex items-center justify-between bg-emerald-950/15">
          <h4 className="text-xs font-bold uppercase tracking-wider text-emerald-400">
            Part I — Income &amp; Gross Receipts
          </h4>
          <span className="text-[11px] font-mono text-zinc-500">
            {formatDateMMDDYYYY(report.startDate)} – {formatDateMMDDYYYY(report.endDate)}
          </span>
        </div>

        <div className="divide-y divide-white/[0.06] text-xs">
          {(report.incomeLines || []).map((line) => (
            <div key={line.lineNumber} className="px-4 py-2.5">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <span className="font-mono text-zinc-400 w-16 shrink-0">{line.lineNumber}</span>
                  <span className="font-medium text-white truncate">{line.lineName}</span>
                </div>
                <span className="font-mono font-bold tabular-nums text-emerald-400">
                  {formatCurrency(line.amount)}
                </span>
              </div>
              {line.accounts && line.accounts.length > 0 && (
                <div className="mt-1.5 pl-16 flex flex-wrap gap-1.5">
                  {line.accounts.map((acc) =>
                    onInspectAccount ? (
                      <button
                        key={acc.accountCode}
                        type="button"
                        onClick={() => onInspectAccount(acc.accountCode, acc.accountId)}
                        className="px-2 py-0.5 rounded bg-white/[0.04] hover:bg-emerald-500/15 border border-white/10 hover:border-emerald-500/30 text-[11px] text-zinc-300 font-mono transition-colors cursor-pointer"
                      >
                        {acc.accountCode} · {acc.accountName}: {formatCurrency(acc.total)}
                      </button>
                    ) : (
                      <span
                        key={acc.accountCode}
                        className="px-2 py-0.5 rounded bg-white/[0.03] border border-white/10 text-[11px] text-zinc-400 font-mono"
                      >
                        {acc.accountCode} · {acc.accountName}: {formatCurrency(acc.total)}
                      </span>
                    )
                  )}
                </div>
              )}
            </div>
          ))}

          <div className="px-4 py-2.5 flex items-center justify-between bg-white/[0.02]">
            <span className="font-semibold text-zinc-300">Line 4 · Cost of Goods Sold</span>
            <span className="font-mono tabular-nums text-zinc-300">
              {formatCurrency(report.costOfGoodsSold)}
            </span>
          </div>
          <div className="px-4 py-3 flex items-center justify-between bg-emerald-500/5 font-bold">
            <span className="text-emerald-300 uppercase tracking-wide">Line 7 · Gross Income</span>
            <span className="text-sm font-mono tabular-nums text-emerald-400">
              {formatCurrency(report.grossIncome)}
            </span>
          </div>
        </div>
      </div>

      {/* Part II: Expenses */}
      <div className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden">
        <div className="px-4 py-2.5 border-b border-white/10 flex items-center justify-between bg-rose-950/15">
          <h4 className="text-xs font-bold uppercase tracking-wider text-rose-400">
            Part II — Deductible Business Expenses (Lines 8–27a &amp; 48)
          </h4>
          <span className="text-[11px] text-zinc-500">Click any line to inspect mapped GL accounts</span>
        </div>

        {(report.expenseLines || []).length === 0 ? (
          <div className="p-6 text-center text-xs text-zinc-500">
            No categorized Schedule C expenses recorded in {taxYear}.
          </div>
        ) : (
          <div className="divide-y divide-white/[0.06] text-xs">
            {report.expenseLines.map((line) => {
              const isExpanded = expandedLines.has(line.lineNumber);
              return (
                <div key={line.lineNumber} className="transition-colors">
                  <button
                    type="button"
                    aria-expanded={isExpanded}
                    onClick={() => onToggleLineExpand(line.lineNumber)}
                    className="w-full px-4 py-2.5 flex items-center justify-between gap-2 hover:bg-white/[0.03] text-left cursor-pointer"
                  >
                    <div className="flex items-center gap-2 min-w-0">
                      <span className="text-zinc-500 text-[10px] w-3" aria-hidden="true">
                        {isExpanded ? "▼" : "▶"}
                      </span>
                      <span className="font-mono text-amber-400/90 w-16 shrink-0">{line.lineNumber}</span>
                      <span className="font-medium text-white truncate">{line.lineName}</span>
                      {line.deductiblePercent < 100 && (
                        <Badge variant="warning" size="sm">
                          {line.deductiblePercent}% Deductible
                        </Badge>
                      )}
                    </div>
                    <div className="flex items-center gap-4 shrink-0 font-mono tabular-nums">
                      {line.deductiblePercent < 100 && (
                        <span className="text-[11px] text-zinc-500 hidden sm:inline">
                          Gross {formatCurrency(line.grossAmount)}
                        </span>
                      )}
                      <span className="font-bold text-rose-400">
                        {formatCurrency(line.deductibleAmount)}
                      </span>
                    </div>
                  </button>

                  {isExpanded && (
                    <div className="px-4 pb-3 pt-1 pl-10 bg-black/30 flex flex-wrap gap-2">
                      {(line.accounts || []).map((acc) => (
                        <div
                          key={acc.accountCode}
                          className="flex items-center gap-2 rounded-lg border border-white/10 bg-white/[0.03] px-2.5 py-1.5"
                        >
                          <span className="font-mono text-[11px] text-zinc-400">
                            {acc.accountCode} — {acc.accountName}
                          </span>
                          <span className="font-mono text-xs font-bold text-rose-300">
                            {formatCurrency(acc.total)}
                          </span>
                          {onInspectAccount && (
                            <Button
                              variant="secondary"
                              size="sm"
                              onClick={() => onInspectAccount(acc.accountCode, acc.accountId)}
                            >
                              GL →
                            </Button>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              );
            })}

            <div className="px-4 py-3 flex items-center justify-between bg-rose-500/5 font-bold">
              <span className="text-rose-300 uppercase tracking-wide">
                Line 28 · Total Allowable Expenses
              </span>
              <span className="text-sm font-mono tabular-nums text-rose-400">
                {formatCurrency(report.totalExpensesDeductible)}
              </span>
            </div>
          </div>
        )}
      </div>

      {/* Form 1040-ES Quarterly Estimated Taxes & Schedule SE */}
      {(report.selfEmploymentTax !== undefined ||
        (report.quarterlyDeadlines && report.quarterlyDeadlines.length > 0)) && (
        <div className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden">
          <div className="px-4 py-2.5 border-b border-white/10 flex flex-wrap items-center justify-between gap-2 bg-white/[0.02]">
            <h4 className="text-xs font-bold uppercase tracking-wider text-zinc-200">
              IRS Form 1040-ES Quarterly Estimated Taxes &amp; Schedule SE
            </h4>
            {report.totalEstimatedTax !== undefined && (
              <span className="text-xs font-mono font-bold text-amber-300">
                Annual Est: {formatCurrency(report.totalEstimatedTax)}
              </span>
            )}
          </div>

          <div className="p-3.5 space-y-3">
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 text-xs font-mono">
              <div className="rounded-lg bg-white/[0.03] border border-white/10 p-2.5">
                <span className="text-[10px] text-zinc-400 block">Schedule SE (15.3%)</span>
                <span className="text-white font-bold">
                  {formatCurrency(report.selfEmploymentTax ?? 0)}
                </span>
              </div>
              <div className="rounded-lg bg-white/[0.03] border border-white/10 p-2.5">
                <span className="text-[10px] text-zinc-400 block">1/2 SE Deduction</span>
                <span className="text-emerald-400 font-bold">
                  {formatCurrency(report.deductibleSelfEmploymentTax ?? 0)}
                </span>
              </div>
              <div className="rounded-lg bg-white/[0.03] border border-white/10 p-2.5">
                <span className="text-[10px] text-zinc-400 block">Est. Income Tax</span>
                <span className="text-white font-bold">
                  {formatCurrency(report.estimatedIncomeTax ?? 0)}
                </span>
              </div>
              <div className="rounded-lg bg-white/[0.03] border border-white/10 p-2.5">
                <span className="text-[10px] text-zinc-400 block">Per Quarter 1040-ES</span>
                <span className="text-amber-300 font-bold">
                  {formatCurrency(report.estimatedQuarterlyTax ?? 0)}
                </span>
              </div>
            </div>

            {report.quarterlyDeadlines && report.quarterlyDeadlines.length > 0 && (
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2 text-xs">
                {report.quarterlyDeadlines.map((qd) => (
                  <div
                    key={qd.quarter}
                    className={`rounded-lg border p-2.5 ${
                      qd.isPast
                        ? "border-amber-500/30 bg-amber-500/5"
                        : "border-white/10 bg-white/[0.02]"
                    }`}
                  >
                    <div className="flex items-center justify-between">
                      <span className="font-bold text-white">{qd.quarter}</span>
                      <Badge variant={qd.isPast ? "warning" : "info"} size="sm">
                        {qd.dueDate}
                      </Badge>
                    </div>
                    <div className="text-[11px] text-zinc-400 mt-1">{qd.period}</div>
                    <div className="text-sm font-mono font-bold text-amber-300 mt-1">
                      {formatCurrency(qd.amountDue)}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {/* Collapsible Solopreneur Tax Deduction Calculators (reusing shared Select & Input) */}
      <details className="bg-[#0a0c10] border border-white/10 rounded-xl p-3.5 text-xs text-zinc-300">
        <summary className="cursor-pointer font-semibold text-zinc-200 hover:text-white flex items-center justify-between">
          <span>Solopreneur Tax Deduction Calculators (Mileage &amp; Home Office)</span>
          <span className="text-xs font-mono text-emerald-400">
            Potential Additional Tax Write-Offs: {formatCurrency(potentialAdditionalWriteOffs)}
          </span>
        </summary>

        <div className="mt-3 pt-3 border-t border-white/10 grid grid-cols-1 lg:grid-cols-2 gap-4">
          {/* Standard Mileage vs Actual Vehicle */}
          <div className="rounded-xl border border-white/10 bg-black/25 p-3 space-y-2.5">
            <div className="flex items-center justify-between">
              <span className="font-bold text-white">Standard Mileage vs. Actual Vehicle</span>
              <span className="font-mono text-[11px] text-zinc-400">
                ${mileageRate.toFixed(2)} / mile ({mileageYear})
              </span>
            </div>

            <div className="grid grid-cols-1 min-[380px]:grid-cols-2 gap-2.5">
              <Select
                label="Tax Rate Year"
                value={mileageYear}
                onChange={(e) => setMileageYear(e.target.value)}
              >
                <option value="2026">2026 ($0.70/mi)</option>
                <option value="2025">2025 ($0.70/mi)</option>
                <option value="2024">2024 ($0.67/mi)</option>
              </Select>

              <Input
                label="Annual Business Miles"
                type="number"
                min={0}
                value={annualMiles}
                onChange={(e) => setAnnualMiles(e.target.value)}
                placeholder="e.g. 5000"
              />
            </div>

            <div className="flex items-center justify-between pt-1 text-[11px] font-mono">
              <span className="text-zinc-400">
                Std: {formatCurrency(standardMileageDeduction)} vs Actual:{" "}
                {formatCurrency(actualVehicleExpense)}
              </span>
              <span className={mileageDelta >= 0 ? "text-emerald-400 font-bold" : "text-amber-300 font-bold"}>
                {mileageDelta >= 0 ? "+" : "-"}
                {formatCurrency(Math.abs(mileageDelta))} (
                {mileageDelta >= 0 ? "Mileage better" : "Actual better"})
              </span>
            </div>
          </div>

          {/* Simplified Home Office Deduction */}
          <div className="rounded-xl border border-white/10 bg-black/25 p-3 space-y-2.5">
            <div className="flex items-center justify-between">
              <span className="font-bold text-white">Simplified Home Office (Form 8829 Alt)</span>
              <span className="font-mono text-[11px] text-zinc-400">$5 / sq ft (300 max)</span>
            </div>

            <Input
              label="Dedicated Office Area (sq ft, max 300)"
              type="number"
              min={0}
              value={officeSqFt}
              onChange={(e) => setOfficeSqFt(e.target.value)}
              placeholder="e.g. 250"
            />

            <div className="flex items-center justify-between pt-1 text-[11px] font-mono">
              <span className="text-zinc-400">
                Claimed area: {clampedSqFt} sq ft × $5
              </span>
              <span className="text-emerald-400 font-bold">{formatCurrency(homeOfficeDeduction)}</span>
            </div>
          </div>
        </div>
      </details>
    </div>
  );
}
