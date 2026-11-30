import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import { Select } from "../ui/Select";
import type { EntityTaxSummaryReport } from "../../types/models";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatCurrency } from "../../utils/formatCurrency";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface TaxSummaryTabProps {
  report: EntityTaxSummaryReport | null;
  isLoading: boolean;
  taxYear: number;
  taxYearOptions: number[];
  entityType: string;
  taxMethod: string;
  onTaxYearChange: (year: number) => void;
  onEntityTypeChange: (entityType: string) => void;
  onTaxMethodChange: (method: string) => void;
  onDownloadTaxPack: () => void;
  onInspectAccount?: (accountCode: string, accountId?: number) => void;
  onOpenBalanceSheet?: () => void;
}

export function TaxSummaryTab({
  report,
  isLoading,
  taxYear,
  taxYearOptions,
  entityType,
  taxMethod,
  onTaxYearChange,
  onEntityTypeChange,
  onTaxMethodChange,
  onDownloadTaxPack,
  onInspectAccount,
  onOpenBalanceSheet,
}: TaxSummaryTabProps) {
  const m1Variance = report?.scheduleM1 ? Math.abs(report.scheduleM1.reconciliationVariance || 0) : 0;
  const hasM1Variance = m1Variance > 0.01;
  const schLBalanced = report?.scheduleL ? report.scheduleL.isBalanced : true;

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* Entity Tax Profile Controls Card */}
      <div className="bg-[#0a0c10] border border-white/10 rounded-xl p-3.5 flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-wrap items-end gap-3 w-full sm:w-auto">
          <div className="w-full min-[360px]:w-28">
            <Select
              label="Tax Year"
              value={String(taxYear)}
              onChange={(e) => onTaxYearChange(Number(e.target.value))}
            >
              {taxYearOptions.map((y) => (
                <option key={y} value={y}>
                  {y}
                </option>
              ))}
            </Select>
          </div>

          <div className="w-full sm:w-56">
            <Select
              label="Entity Form"
              value={entityType}
              onChange={(e) => onEntityTypeChange(e.target.value)}
            >
              <option value="SOLE_PROP">Sole Prop (Schedule C)</option>
              <option value="PARTNERSHIP">Partnership (Form 1065)</option>
              <option value="S_CORP">S-Corp (Form 1120-S)</option>
              <option value="C_CORP">C-Corp (Form 1120)</option>
            </Select>
          </div>

          <div className="w-full min-[360px]:w-40">
            <Select
              label="Tax Method"
              value={taxMethod}
              onChange={(e) => onTaxMethodChange(e.target.value)}
            >
              <option value="CASH">Cash Method</option>
              <option value="ACCRUAL">Accrual Method</option>
            </Select>
          </div>
        </div>

        <Button variant="primary" size="md" onClick={onDownloadTaxPack}>
          1-Click CPA Audit Vault (.zip)
        </Button>
      </div>

      {!report && isLoading ? (
        <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
          <LoadingSpinner size="lg" color="text-emerald-500" className="mb-3" />
          <p className="text-sm">Compiling IRS Entity Workpapers &amp; Schedule M-1 Bridge...</p>
        </div>
      ) : !report ? (
        <div className="py-10 text-center text-zinc-500 text-sm rounded-xl border border-white/10 bg-[#0a0c10]">
          Select a Tax Year and Entity Form to generate your IRS return mapping.
        </div>
      ) : (
        <>
          {/* Form Header Banner */}
          <div className="bg-[#0a0c10] border border-white/10 rounded-xl p-3.5 flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="flex items-center gap-2 flex-wrap">
                <span className="text-sm font-bold text-white">{report.formCode}</span>
                <Badge variant={report.taxAccountingMethod === "CASH" ? "info" : "purple"} size="sm">
                  {report.taxAccountingMethod === "CASH" ? "Cash Tax Method" : "Accrual Tax Method"}
                </Badge>
              </div>
              <p className="text-xs text-zinc-400 mt-0.5">{report.formTitle}</p>
            </div>
            <div className="text-xs text-zinc-400 font-mono">
              {formatDateMMDDYYYY(report.startDate)} – {formatDateMMDDYYYY(report.endDate)}
            </div>
          </div>

          {/* Interactive Warnings */}
          {hasM1Variance && (
            <ReportWarningBanner
              severity="error"
              title="Schedule M-1 Book-to-Tax Reconciliation Variance"
              badgeText={`Variance: ${formatCurrency(report.scheduleM1.reconciliationVariance)}`}
              message="Book Net Income plus M-1 permanent/timing adjustments does not reconcile cleanly to Tax-Basis Ordinary Income."
            />
          )}

          {!schLBalanced && (
            <ReportWarningBanner
              severity="error"
              title="Schedule L Balance Sheet Out of Balance"
              badgeText="Sch L Imbalanced"
              message={`Assets (${formatCurrency(report.scheduleL.totalAssets)}) != Liabilities + Equity (${formatCurrency(
                report.scheduleL.totalLiabilities + report.scheduleL.totalEquity
              )}).`}
              actions={
                onOpenBalanceSheet
                  ? [
                      {
                        label: "Open Balance Sheet →",
                        variant: "danger",
                        onClick: onOpenBalanceSheet,
                      },
                    ]
                  : []
              }
            />
          )}

          {(report.scheduleM1?.nondeductibleMeals || 0) > 0 && (
            <ReportWarningBanner
              severity="info"
              title="Permanent & Timing M-1 Adjustments Active"
              badgeText={`+${formatCurrency(report.scheduleM1.nondeductibleMeals)} 50% Meals Addback`}
              message="50% Meals disallowance and Book-vs-Tax depreciation (§179/MACRS) are automatically bridged between GAAP Net Income and Taxable Income."
            />
          )}

          {/* KPI Summary Strip */}
          <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
            <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
                Total Income
              </span>
              <p className="fluid-kpi-xl font-black text-emerald-400 mt-1 font-mono tabular-nums whitespace-nowrap">
                {formatCurrency(report.totalIncome)}
              </p>
              <span className="text-[10px] text-zinc-500">
                Net Receipts: {formatCurrency(report.netReceipts)}
              </span>
            </div>

            <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
                Tax-Basis Deductions
              </span>
              <p className="fluid-kpi-xl font-black text-rose-400 mt-1 font-mono tabular-nums whitespace-nowrap">
                {formatCurrency(report.totalDeductionsTax)}
              </p>
              <span className="text-[10px] text-zinc-500 font-mono">
                Book Gross: {formatCurrency(report.totalDeductionsGross)}
              </span>
            </div>

            <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
                Ordinary Business Income
              </span>
              <p
                className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${
                  report.taxBasisOrdinaryNet >= 0 ? "text-white" : "text-rose-400"
                }`}
              >
                {formatCurrency(report.taxBasisOrdinaryNet)}
              </p>
              <span className="text-[10px] text-zinc-500">{report.formCode} taxable bottom line</span>
            </div>

            <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
              <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
                Est. QBI / Tax Liability
              </span>
              <p className="fluid-kpi-xl font-black text-amber-300 mt-1 font-mono tabular-nums whitespace-nowrap">
                {formatCurrency(
                  report.entityType === "C_CORP" ? report.estimatedTaxLiability : report.estimatedQbiDeduction
                )}
              </p>
              <span className="text-[10px] text-zinc-500">
                {report.entityType === "C_CORP" ? "Flat 21% Corporate Estimate" : "Est. 20% §199A QBI Deduction"}
              </span>
            </div>
          </div>

          {/* Schedule M-1 + Schedule L Two-Column Grid */}
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            {/* Schedule M-1 Bridge */}
            <div className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden">
              <div className="px-4 py-2.5 border-b border-white/10 flex items-center justify-between bg-white/[0.02]">
                <h4 className="text-xs font-bold uppercase tracking-wider text-zinc-200">
                  Schedule M-1 · Book-to-Tax Bridge
                </h4>
                <Badge variant={hasM1Variance ? "danger" : "success"} size="sm">
                  Variance: {formatCurrency(report.scheduleM1.reconciliationVariance)}
                </Badge>
              </div>
              <div className="divide-y divide-white/[0.06] text-xs">
                <div className="px-4 py-2.5 flex justify-between">
                  <span className="text-zinc-300">Book Net Income (GAAP Accrual)</span>
                  <span className="font-mono font-bold text-white">
                    {formatCurrency(report.scheduleM1.bookNetIncomeGaap)}
                  </span>
                </div>
                {(report.scheduleM1.adjustments || []).map((adj) => (
                  <div key={adj.key} className="px-4 py-2 flex items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="text-zinc-200 truncate">{adj.label}</div>
                      <div className="text-[10px] text-zinc-500 truncate">{adj.description}</div>
                    </div>
                    <span
                      className={`font-mono font-semibold shrink-0 ${
                        adj.amount >= 0 ? "text-amber-300" : "text-emerald-400"
                      }`}
                    >
                      {adj.amount >= 0 ? "+" : ""}
                      {formatCurrency(adj.amount)}
                    </span>
                  </div>
                ))}
                <div className="px-4 py-2.5 flex justify-between bg-emerald-500/5 font-bold">
                  <span className="text-emerald-300">Estimated Taxable Income</span>
                  <span className="font-mono text-emerald-400">
                    {formatCurrency(report.scheduleM1.estimatedTaxableIncome)}
                  </span>
                </div>
              </div>
            </div>

            {/* Schedule L Balance Sheet Snapshot */}
            <div className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden flex flex-col justify-between">
              <div>
                <div className="px-4 py-2.5 border-b border-white/10 flex items-center justify-between bg-white/[0.02]">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-zinc-200">
                    Schedule L · Year-End Balance Sheet
                  </h4>
                  <Badge variant={schLBalanced ? "success" : "danger"} size="sm">
                    {schLBalanced ? "Sch L Balanced" : "Sch L Out of Balance"}
                  </Badge>
                </div>
                <div className="divide-y divide-white/[0.06] text-xs">
                  <div className="px-4 py-3 flex justify-between">
                    <span className="text-zinc-300">Total Year-End Assets</span>
                    <span className="font-mono font-bold text-emerald-400">
                      {formatCurrency(report.scheduleL.totalAssets)}
                    </span>
                  </div>
                  <div className="px-4 py-3 flex justify-between">
                    <span className="text-zinc-300">Total Year-End Liabilities</span>
                    <span className="font-mono font-bold text-amber-300">
                      {formatCurrency(report.scheduleL.totalLiabilities)}
                    </span>
                  </div>
                  <div className="px-4 py-3 flex justify-between">
                    <span className="text-zinc-300">Total Year-End Equity</span>
                    <span className="font-mono font-bold text-sky-300">
                      {formatCurrency(report.scheduleL.totalEquity)}
                    </span>
                  </div>
                </div>
              </div>
              <div className="px-4 py-2.5 border-t border-white/10 bg-white/[0.02] flex items-center justify-between text-[11px] text-zinc-500">
                <span>Basis: {report.scheduleL.basis} · As of {formatDateMMDDYYYY(report.scheduleL.asOfDate)}</span>
                {onOpenBalanceSheet && (
                  <button
                    type="button"
                    onClick={onOpenBalanceSheet}
                    className="text-emerald-400 hover:text-emerald-300 font-medium cursor-pointer"
                  >
                    Full Balance Sheet →
                  </button>
                )}
              </div>
            </div>
          </div>

          {/* Mapped Form Lines */}
          <div className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden">
            <div className="px-4 py-2.5 border-b border-white/10 flex items-center justify-between bg-white/[0.02]">
              <h4 className="text-xs font-bold uppercase tracking-wider text-zinc-200">
                {report.formCode} Mapped Income &amp; Deduction Lines
              </h4>
              <span className="text-[11px] text-zinc-500">Click any account code badge to inspect GL</span>
            </div>
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-white/10 text-[10px] font-bold uppercase tracking-wider text-zinc-400 bg-white/[0.02]">
                  <tr>
                    <th className="px-4 py-2">Form Line</th>
                    <th className="px-4 py-2">IRS Description</th>
                    <th className="px-4 py-2">Accounts</th>
                    <th className="px-4 py-2 text-right">Book Gross</th>
                    <th className="px-4 py-2 text-right">Allowable Tax</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-white/[0.06]">
                  {[...(report.incomeLines || []), ...(report.deductionLines || [])].map((line, i) => (
                    <tr key={`${line.section}-${line.formLine}-${i}`} className="hover:bg-white/[0.02]">
                      <td className="px-4 py-2.5 font-mono text-zinc-300 whitespace-nowrap">{line.formLine}</td>
                      <td className="px-4 py-2.5 text-white font-medium">{line.lineTitle}</td>
                      <td className="px-4 py-2.5">
                        <div className="flex flex-wrap gap-1">
                          {(line.accountCodes || []).map((code) =>
                            onInspectAccount ? (
                              <button
                                key={code}
                                type="button"
                                onClick={() => onInspectAccount(code)}
                                className="px-1.5 py-0.5 rounded bg-white/[0.05] hover:bg-emerald-500/15 border border-white/10 text-[10px] font-mono text-zinc-300 cursor-pointer"
                              >
                                {code}
                              </button>
                            ) : (
                              <span
                                key={code}
                                className="px-1.5 py-0.5 rounded bg-white/[0.05] border border-white/10 text-[10px] font-mono text-zinc-400"
                              >
                                {code}
                              </span>
                            )
                          )}
                        </div>
                      </td>
                      <td className="px-4 py-2.5 text-right font-mono tabular-nums text-zinc-400">
                        {formatCurrency(line.grossAmount)}
                      </td>
                      <td
                        className={`px-4 py-2.5 text-right font-mono font-bold tabular-nums ${
                          line.section === "INCOME" ? "text-emerald-400" : "text-rose-400"
                        }`}
                      >
                        {formatCurrency(line.allowableDeduction)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        </>
      )}
    </div>
  );
}
