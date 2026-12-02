import type {
  APAgingReport,
  ARAgingReport,
  BalanceSheetReport,
  CashFlowReport,
  EntityTaxSummaryReport,
  JournalEntry,
  ProfitLossReport,
  ScheduleCReport,
  TrialBalanceReport,
  VendorSpendReport,
} from "../../types/models";
import type { ReportTab } from "../ReportsModal";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatCents, formatCurrency, toCents } from "../../utils/formatCurrency";
import { formatMonthLabel, getReportBasisMeta } from "./reportHelpers";

interface ReportPrintDocumentProps {
  activeTab: ReportTab;
  basis?: "ACCRUAL" | "CASH";
  taxMethod?: string;
  companyName: string;
  companyIcon?: string;
  companyEmail?: string;
  companyPhone?: string;
  companyAddress?: string;
  startDate: string;
  endDate: string;
  asOfDate: string;
  dsoWindow: number;
  taxYear: number;
  tbTypeFilter: string;
  plReport: ProfitLossReport | null;
  balanceSheetReport?: BalanceSheetReport | null;
  cashFlowReport: CashFlowReport | null;
  vendorSpendReport: VendorSpendReport | null;
  arAgingReport: ARAgingReport | null;
  apAgingReport?: APAgingReport | null;
  scheduleCReport: ScheduleCReport | null;
  entityTaxReport?: EntityTaxSummaryReport | null;
  trialBalanceReport: TrialBalanceReport | null;
  glEntries?: JournalEntry[];
}

export function ReportPrintDocument({
  activeTab,
  basis = "ACCRUAL",
  taxMethod,
  companyName,
  companyIcon = "",
  companyEmail = "",
  companyPhone = "",
  companyAddress = "",
  startDate,
  endDate,
  asOfDate,
  dsoWindow,
  taxYear,
  tbTypeFilter,
  plReport,
  balanceSheetReport = null,
  cashFlowReport,
  vendorSpendReport,
  arAgingReport,
  apAgingReport = null,
  scheduleCReport,
  entityTaxReport = null,
  trialBalanceReport,
  glEntries = [],
}: ReportPrintDocumentProps) {
  const displayCompany = (companyName || "").trim() || "Unnamed Company";
  const periodLabel =
    startDate || endDate
      ? `${formatDateMMDDYYYY(startDate) || "Beginning"} – ${formatDateMMDDYYYY(endDate) || "Present"}`
      : "All Time (Open Books)";

  const basisMeta = getReportBasisMeta(activeTab, basis, taxMethod || entityTaxReport?.taxAccountingMethod);

  const getMeta = () => {
    switch (activeTab) {
      case "pl":
        return {
          title: "Profit & Loss Statement (Income Statement)",
          subtitle: "Operating revenue, cost of goods sold, business expenses & net income",
          period: `Reporting Period: ${
            plReport?.startDate || plReport?.endDate
              ? `${formatDateMMDDYYYY(plReport.startDate) || "Beginning"} – ${formatDateMMDDYYYY(plReport.endDate) || "Present"}`
              : periodLabel
          }`,
        };
      case "balance_sheet":
        return {
          title: "Balance Sheet (Statement of Financial Position)",
          subtitle: "Assets, Liabilities & Owner's Equity verification schedule",
          period: `As of Date: ${formatDateMMDDYYYY(balanceSheetReport?.asOfDate || asOfDate)}`,
        };
      case "cash_flow":
        return {
          title: "Statement of Cash Flows & Liquidity Summary",
          subtitle: "GAAP indirect cash flow reconciliation & monthly cash trajectory",
          period: `Reporting Period: ${
            cashFlowReport?.startDate || cashFlowReport?.endDate
              ? `${formatDateMMDDYYYY(cashFlowReport.startDate) || "Beginning"} – ${formatDateMMDDYYYY(cashFlowReport.endDate) || "Present"}`
              : periodLabel
          }`,
        };
      case "vendor_spend":
        return {
          title: "Vendor Spend & 1099-NEC Compliance Report",
          subtitle: "Payee outflow ranking, W-9 compliance & IRS 1099-NEC vs 1099-K thresholds",
          period: `Reporting Period: ${
            vendorSpendReport?.startDate || vendorSpendReport?.endDate
              ? `${formatDateMMDDYYYY(vendorSpendReport.startDate) || "Beginning"} – ${formatDateMMDDYYYY(vendorSpendReport.endDate) || "Present"}`
              : periodLabel
          }`,
        };
      case "ar_aging":
        return {
          title: "Accounts Receivable (A/R) Aging Schedule",
          subtitle: "Unpaid customer invoices categorized by 30/60/90+ day delinquency buckets",
          period: `As of Date: ${formatDateMMDDYYYY(arAgingReport?.asOfDate || asOfDate)} • DSO Window: ${
            arAgingReport?.salesDays || dsoWindow
          } Days`,
        };
      case "ap_aging":
        return {
          title: "Accounts Payable (A/P) Aging Schedule",
          subtitle: "Unpaid vendor bills categorized by 30/60/90+ day due buckets",
          period: `As of Date: ${formatDateMMDDYYYY(apAgingReport?.asOfDate || asOfDate)}`,
        };
      case "schedule_c":
        return {
          title: `IRS Form 1040 Schedule C — Tax Year ${scheduleCReport?.year || taxYear}`,
          subtitle: "Profit or Loss From Business (Sole Proprietorship / Single-Member LLC)",
          period: `Tax Period: 01/01/${scheduleCReport?.year || taxYear} – 12/31/${scheduleCReport?.year || taxYear}`,
        };
      case "tax_summary":
        return {
          title: entityTaxReport?.formTitle || `Entity Tax Workpaper (${entityTaxReport?.formCode || "IRS"})`,
          subtitle: "Form line mapping, Schedule M-1 Book-to-Tax Reconciliation & Schedule L",
          period: `Tax Year: ${entityTaxReport?.year || taxYear} • Entity: ${entityTaxReport?.entityType || "SOLE_PROP"}`,
        };
      case "trial_balance":
        return {
          title: "General Ledger Trial Balance",
          subtitle: "Double-entry debit & credit mathematical verification schedule",
          period: `Reporting Period: ${
            trialBalanceReport?.startDate || trialBalanceReport?.endDate
              ? `${formatDateMMDDYYYY(trialBalanceReport.startDate) || "Beginning"} – ${formatDateMMDDYYYY(trialBalanceReport.endDate) || "Present"}`
              : periodLabel
          }`,
        };
      case "general_ledger":
        return {
          title: "General Ledger Journal Tape",
          subtitle: "Chronological posted double-entry journal entries & debit/credit lines",
          period: `Reporting Period: ${periodLabel}`,
        };
      case "sales_tax":
        return {
          title: "Sales Tax Liability Summary",
          subtitle: "Taxable vs. exempt revenue & sales tax collected by jurisdiction",
          period: `Reporting Period: ${periodLabel}`,
        };
      case "customer_income":
        return {
          title: "Income by Customer Summary",
          subtitle: "Customer-attributed revenue, credit memos & open A/R balances",
          period: `Reporting Period: ${periodLabel}`,
        };
    }
  };

  const meta = getMeta();

  return (
    <div
      data-testid="report-print-document"
      className="hidden print:block bg-white text-black font-sans text-xs leading-normal w-full"
    >
      {/* Formal Financial Statement Header */}
      <div className="border-b-2 border-zinc-900 pb-3 mb-4 flex justify-between items-end gap-4">
        <div className="flex items-start gap-3">
          {companyIcon && (
            <img
              src={companyIcon}
              alt={displayCompany}
              className="w-10 h-10 rounded-lg object-cover border border-zinc-300 shrink-0"
            />
          )}
          <div>
            <p className="text-[10px] font-bold uppercase tracking-widest text-zinc-600">
              {displayCompany}
              {(companyAddress || companyEmail || companyPhone) && (
                <span className="font-normal normal-case tracking-normal text-zinc-500 ml-2">
                  {[companyAddress, companyEmail, companyPhone].filter(Boolean).join(" · ")}
                </span>
              )}
            </p>
            <h1 className="text-lg font-black uppercase tracking-tight text-zinc-950 mt-0.5">
              {meta.title}
            </h1>
            <p className="text-[11px] text-zinc-600">{meta.subtitle}</p>
          </div>
        </div>
        <div className="text-right font-mono text-[11px] text-zinc-700 shrink-0 space-y-0.5">
          <p className="font-bold text-zinc-950">{meta.period}</p>
          <p className="inline-block border border-zinc-900 bg-zinc-100 px-1.5 py-0.5 text-[10px] font-bold uppercase text-zinc-950">
            Accounting Basis: {basisMeta.exportLabel}
          </p>
          <p className="text-[10px] text-zinc-500">
            Generated: {formatDateMMDDYYYY(new Date().toISOString().slice(0, 10))}
          </p>
        </div>
      </div>

      {basisMeta.divergenceWarning && (
        <div className="border border-zinc-400 bg-zinc-50 px-2.5 py-1.5 mb-3 text-[10px] text-zinc-800 print-avoid-break">
          <strong className="uppercase">Basis Notice:</strong> {basisMeta.divergenceWarning}
        </div>
      )}

      {/* 1. PROFIT & LOSS PRINT VIEW */}
      {activeTab === "pl" && plReport && (() => {
        const hasCogs = Boolean(plReport.totalCogs && plReport.totalCogs !== 0);
        const opExLines =
          hasCogs && plReport.operatingExpenses?.length
            ? plReport.operatingExpenses
            : plReport.expenses ?? [];
        const opExTotal =
          hasCogs && plReport.totalOperatingExpenses !== undefined
            ? plReport.totalOperatingExpenses
            : plReport.totalExpenses;

        return (
          <div className="space-y-4">
            <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Revenue</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(plReport.totalRevenue)}
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">
                  {hasCogs ? "Gross Profit" : "Operating Expenses"}
                </span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(hasCogs ? plReport.grossProfit ?? 0 : plReport.totalExpenses)}
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Net Operating Income</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(plReport.netIncome)}
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Net Profit Margin</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {(plReport.netMarginPercent ?? 0).toFixed(1)}%
                </span>
              </div>
            </div>

            <div>
              <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">
                I. Operating Revenue
              </h2>
              <table className="w-full border-collapse text-xs">
                <thead>
                  <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                    <th className="py-1.5 px-2 text-left w-24">Code</th>
                    <th className="py-1.5 px-2 text-left">Account Name</th>
                    <th className="py-1.5 px-2 text-right w-28">Share %</th>
                    <th className="py-1.5 px-2 text-right w-32">Amount</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-200">
                  {(plReport.revenue ?? []).map((line) => {
                    const pct =
                      plReport.totalRevenue > 0 ? (line.total / plReport.totalRevenue) * 100 : 0;
                    return (
                      <tr key={line.accountCode}>
                        <td className="py-1.5 px-2 font-mono font-bold text-zinc-700">{line.accountCode}</td>
                        <td className="py-1.5 px-2 text-zinc-900">{line.accountName}</td>
                        <td className="py-1.5 px-2 text-right font-mono tabular-nums text-zinc-600">
                          {pct.toFixed(1)}%
                        </td>
                        <td className="py-1.5 px-2 text-right font-mono tabular-nums font-medium text-zinc-950">
                          {formatCurrency(line.total)}
                        </td>
                      </tr>
                    );
                  })}
                  {(plReport.revenue ?? []).length === 0 && (
                    <tr>
                      <td colSpan={4} className="py-2 px-2 text-zinc-500 italic">
                        No operating revenue recorded in this period.
                      </td>
                    </tr>
                  )}
                </tbody>
                <tfoot>
                  <tr className="border-t border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                    <td colSpan={3} className="py-1.5 px-2 uppercase text-[11px]">
                      Total Operating Revenue
                    </td>
                    <td className="py-1.5 px-2 text-right font-mono tabular-nums text-zinc-950">
                      {formatCurrency(plReport.totalRevenue)}
                    </td>
                  </tr>
                </tfoot>
              </table>
            </div>

            {hasCogs && (
              <div>
                <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">
                  II. Cost of Goods Sold (COGS)
                </h2>
                <table className="w-full border-collapse text-xs">
                  <thead>
                    <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                      <th className="py-1.5 px-2 text-left w-24">Code</th>
                      <th className="py-1.5 px-2 text-left">Account Name</th>
                      <th className="py-1.5 px-2 text-right w-28">% Revenue</th>
                      <th className="py-1.5 px-2 text-right w-32">Amount</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-zinc-200">
                    {(plReport.cogs ?? []).map((line) => (
                      <tr key={line.accountCode}>
                        <td className="py-1.5 px-2 font-mono font-bold text-zinc-700">{line.accountCode}</td>
                        <td className="py-1.5 px-2 text-zinc-900">{line.accountName}</td>
                        <td className="py-1.5 px-2 text-right font-mono tabular-nums text-zinc-600">
                          {plReport.totalRevenue > 0 ? ((line.total / plReport.totalRevenue) * 100).toFixed(1) : "0.0"}%
                        </td>
                        <td className="py-1.5 px-2 text-right font-mono tabular-nums font-medium text-zinc-950">
                          {formatCurrency(line.total)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                  <tfoot>
                    <tr className="border-t border-zinc-900 bg-zinc-50 font-bold">
                      <td colSpan={3} className="py-1.5 px-2 uppercase text-[11px]">
                        Total Cost of Goods Sold
                      </td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        ({formatCurrency(plReport.totalCogs ?? 0)})
                      </td>
                    </tr>
                    <tr className="border-t border-b-2 border-zinc-900 bg-zinc-100 font-bold">
                      <td colSpan={3} className="py-1.5 px-2 uppercase text-[11px]">
                        Gross Profit ({(plReport.grossMarginPercent ?? 0).toFixed(1)}% Margin)
                      </td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(plReport.grossProfit ?? 0)}
                      </td>
                    </tr>
                  </tfoot>
                </table>
              </div>
            )}

            <div>
              <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">
                {hasCogs ? "III." : "II."} Operating Expenses
              </h2>
              <table className="w-full border-collapse text-xs">
                <thead>
                  <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                    <th className="py-1.5 px-2 text-left w-24">Code</th>
                    <th className="py-1.5 px-2 text-left">Account Name</th>
                    <th className="py-1.5 px-2 text-right w-28">% of Expense</th>
                    <th className="py-1.5 px-2 text-right w-32">Amount</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-200">
                  {opExLines.map((line) => {
                    const pct = opExTotal > 0 ? (line.total / opExTotal) * 100 : 0;
                    return (
                      <tr key={line.accountCode}>
                        <td className="py-1.5 px-2 font-mono font-bold text-zinc-700">{line.accountCode}</td>
                        <td className="py-1.5 px-2 text-zinc-900">{line.accountName}</td>
                        <td className="py-1.5 px-2 text-right font-mono tabular-nums text-zinc-600">
                          {pct.toFixed(1)}%
                        </td>
                        <td className="py-1.5 px-2 text-right font-mono tabular-nums font-medium text-zinc-950">
                          {formatCurrency(line.total)}
                        </td>
                      </tr>
                    );
                  })}
                  {opExLines.length === 0 && (
                    <tr>
                      <td colSpan={4} className="py-2 px-2 text-zinc-500 italic">
                        No operating expenses recorded in this period.
                      </td>
                    </tr>
                  )}
                </tbody>
                <tfoot>
                  <tr className="border-t border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                    <td colSpan={3} className="py-1.5 px-2 uppercase text-[11px]">
                      Total Operating Expenses
                    </td>
                    <td className="py-1.5 px-2 text-right font-mono tabular-nums text-zinc-950">
                      {formatCurrency(opExTotal)}
                    </td>
                  </tr>
                </tfoot>
              </table>
            </div>

            <div className="border-t-2 border-b-4 border-double border-zinc-900 py-2.5 px-2 bg-zinc-50 flex justify-between items-center print-avoid-break">
              <div>
                <span className="text-sm font-black uppercase tracking-wider text-zinc-950">
                  Net Operating Income (Profit / Loss)
                </span>
                <span className="block text-[10px] font-mono text-zinc-600">
                  Net Margin: {(plReport.netMarginPercent ?? 0).toFixed(1)}%
                  {Boolean(plReport.totalTax && plReport.totalTax > 0) &&
                    ` • Extracted Receipt Sales Tax: ${formatCurrency(plReport.totalTax ?? 0)}`}
                </span>
              </div>
              <span className="text-base font-black font-mono tabular-nums text-zinc-950">
                {formatCurrency(plReport.netIncome)}
              </span>
            </div>

            {((plReport.uncategorizedTxCount || 0) + (plReport.uncategorizedExpCount || 0) > 0 ||
              (plReport.excludedTxCount || 0) + (plReport.excludedExpCount || 0) > 0) && (
              <div className="border border-zinc-300 p-2.5 text-[10px] text-zinc-700 space-y-1 print-avoid-break">
                <p className="font-bold uppercase text-zinc-900">Audit &amp; Reconciliation Notes:</p>
                {(plReport.uncategorizedTxCount || 0) + (plReport.uncategorizedExpCount || 0) > 0 && (
                  <p>
                    • Suspense Items Included: {plReport.uncategorizedTxCount} bank transactions and{" "}
                    {plReport.uncategorizedExpCount} standalone expenses are currently assigned to Suspense (Accounts
                    9998 / 9999).
                  </p>
                )}
                {(plReport.excludedTxCount || 0) + (plReport.excludedExpCount || 0) > 0 && (
                  <p>
                    • Excluded Non-Operating Items Omitted:{" "}
                    {plReport.excludedTxCount > 0 &&
                      `${plReport.excludedTxCount} transactions (${formatCurrency(plReport.excludedTxTotal)})`}
                    {plReport.excludedTxCount > 0 && plReport.excludedExpCount > 0 && "; "}
                    {plReport.excludedExpCount > 0 &&
                      `${plReport.excludedExpCount} expenses (${formatCurrency(plReport.excludedExpTotal)})`}
                    .
                  </p>
                )}
              </div>
            )}
          </div>
        );
      })()}

      {/* 2. BALANCE SHEET PRINT VIEW */}
      {activeTab === "balance_sheet" && balanceSheetReport && (
        <div className="space-y-4">
          <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Assets</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(balanceSheetReport.totalAssets)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Liabilities</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(balanceSheetReport.totalLiabilities)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Equity</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(balanceSheetReport.totalEquity)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Equation Status</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {balanceSheetReport.isBalanced
                  ? "BALANCED ($0.00)"
                  : `VARIANCE (${formatCents(balanceSheetReport.varianceCents)})`}
              </span>
            </div>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">I. Assets</h2>
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1.5 px-2 text-left w-24">Code</th>
                  <th className="py-1.5 px-2 text-left">Account Name</th>
                  <th className="py-1.5 px-2 text-right w-36">Balance</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                {(balanceSheetReport.assets || []).map((a) => (
                  <tr key={a.accountId || a.accountCode}>
                    <td className="py-1.5 px-2 font-mono font-bold text-zinc-700">{a.accountCode}</td>
                    <td className="py-1.5 px-2 text-zinc-900">{a.accountName}</td>
                    <td className="py-1.5 px-2 text-right font-mono tabular-nums font-medium text-zinc-950">
                      {formatCurrency(a.balance)}
                    </td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t-2 border-b-4 border-double border-zinc-900 bg-zinc-50 font-bold">
                  <td colSpan={2} className="py-1.5 px-2 uppercase text-[11px]">Total Assets</td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(balanceSheetReport.totalAssets)}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">II. Liabilities</h2>
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1.5 px-2 text-left w-24">Code</th>
                  <th className="py-1.5 px-2 text-left">Account Name</th>
                  <th className="py-1.5 px-2 text-right w-36">Balance</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                {(balanceSheetReport.liabilities || []).map((l) => (
                  <tr key={l.accountId || l.accountCode}>
                    <td className="py-1.5 px-2 font-mono font-bold text-zinc-700">{l.accountCode}</td>
                    <td className="py-1.5 px-2 text-zinc-900">{l.accountName}</td>
                    <td className="py-1.5 px-2 text-right font-mono tabular-nums font-medium text-zinc-950">
                      {formatCurrency(l.balance)}
                    </td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                  <td colSpan={2} className="py-1.5 px-2 uppercase text-[11px]">Total Liabilities</td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(balanceSheetReport.totalLiabilities)}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">III. Owner&apos;s Equity</h2>
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1.5 px-2 text-left w-24">Code</th>
                  <th className="py-1.5 px-2 text-left">Account Name</th>
                  <th className="py-1.5 px-2 text-right w-36">Balance</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                {(balanceSheetReport.equity || []).map((eq) => (
                  <tr key={eq.accountId || eq.accountCode}>
                    <td className="py-1.5 px-2 font-mono font-bold text-zinc-700">{eq.accountCode}</td>
                    <td className="py-1.5 px-2 text-zinc-900">{eq.accountName}</td>
                    <td className="py-1.5 px-2 text-right font-mono tabular-nums font-medium text-zinc-950">
                      {formatCurrency(eq.balance)}
                    </td>
                  </tr>
                ))}
                <tr>
                  <td className="py-1.5 px-2 font-mono text-zinc-500">—</td>
                  <td className="py-1.5 px-2 text-zinc-900 italic">Current Period Net Income</td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums font-medium text-zinc-950">
                    {formatCurrency(balanceSheetReport.netIncome)}
                  </td>
                </tr>
              </tbody>
              <tfoot>
                <tr className="border-t border-zinc-900 bg-zinc-50 font-bold">
                  <td colSpan={2} className="py-1.5 px-2 uppercase text-[11px]">Total Equity</td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(balanceSheetReport.totalEquity)}
                  </td>
                </tr>
                <tr className="border-t-2 border-b-4 border-double border-zinc-900 bg-zinc-100 font-black">
                  <td colSpan={2} className="py-2 px-2 uppercase text-[11px]">Total Liabilities + Equity</td>
                  <td className="py-2 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(balanceSheetReport.liabilitiesPlusEquity)}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        </div>
      )}

      {/* 3. CASH FLOW PRINT VIEW */}
      {activeTab === "cash_flow" && cashFlowReport && (
        <div className="space-y-4">
          {cashFlowReport.indirectCashFlow && (
            <div className="space-y-3">
              <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
                <div className="p-2.5">
                  <span className="text-[10px] font-bold uppercase text-zinc-600 block">Operating Cash</span>
                  <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                    {formatCurrency(cashFlowReport.indirectCashFlow.operatingCashFlow)}
                  </span>
                </div>
                <div className="p-2.5">
                  <span className="text-[10px] font-bold uppercase text-zinc-600 block">Investing Cash</span>
                  <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                    {formatCurrency(cashFlowReport.indirectCashFlow.investingCashFlow)}
                  </span>
                </div>
                <div className="p-2.5">
                  <span className="text-[10px] font-bold uppercase text-zinc-600 block">Financing Cash</span>
                  <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                    {formatCurrency(cashFlowReport.indirectCashFlow.financingCashFlow)}
                  </span>
                </div>
                <div className="p-2.5">
                  <span className="text-[10px] font-bold uppercase text-zinc-600 block">Ending Cash</span>
                  <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                    {formatCurrency(cashFlowReport.indirectCashFlow.endingCash)}
                  </span>
                </div>
              </div>

              <div>
                <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">
                  I. GAAP Indirect Statement of Cash Flows ({cashFlowReport.indirectCashFlow.basis} Basis)
                </h2>
                <table className="w-full border-collapse text-xs">
                  <thead>
                    <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                      <th className="py-1.5 px-2 text-left">Section / Line Item</th>
                      <th className="py-1.5 px-2 text-right w-36">Amount</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-zinc-200">
                    <tr className="bg-zinc-50 font-semibold">
                      <td className="py-1.5 px-2">Operating Activities — Net Income</td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(cashFlowReport.indirectCashFlow.netIncome)}
                      </td>
                    </tr>
                    {(cashFlowReport.indirectCashFlow.nonCashAdjustments || []).map((l, idx) => (
                      <tr key={`nc-${idx}`}>
                        <td className="py-1 px-2 pl-5 text-zinc-700">{l.label}</td>
                        <td className="py-1 px-2 text-right font-mono tabular-nums">{formatCurrency(l.amount)}</td>
                      </tr>
                    ))}
                    {(cashFlowReport.indirectCashFlow.workingCapitalChanges || []).map((l, idx) => (
                      <tr key={`wc-${idx}`}>
                        <td className="py-1 px-2 pl-5 text-zinc-700">{l.label}</td>
                        <td className="py-1 px-2 text-right font-mono tabular-nums">{formatCurrency(l.amount)}</td>
                      </tr>
                    ))}
                    <tr className="bg-zinc-50 font-bold border-t border-zinc-400">
                      <td className="py-1.5 px-2">Net Cash Provided by Operating Activities</td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(cashFlowReport.indirectCashFlow.operatingCashFlow)}
                      </td>
                    </tr>
                    {(cashFlowReport.indirectCashFlow.investingActivities || []).map((l, idx) => (
                      <tr key={`inv-${idx}`}>
                        <td className="py-1 px-2 pl-5 text-zinc-700">Investing — {l.label}</td>
                        <td className="py-1 px-2 text-right font-mono tabular-nums">{formatCurrency(l.amount)}</td>
                      </tr>
                    ))}
                    <tr className="bg-zinc-50 font-bold">
                      <td className="py-1.5 px-2">Net Cash Used in Investing Activities</td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(cashFlowReport.indirectCashFlow.investingCashFlow)}
                      </td>
                    </tr>
                    {(cashFlowReport.indirectCashFlow.financingActivities || []).map((l, idx) => (
                      <tr key={`fin-${idx}`}>
                        <td className="py-1 px-2 pl-5 text-zinc-700">Financing — {l.label}</td>
                        <td className="py-1 px-2 text-right font-mono tabular-nums">{formatCurrency(l.amount)}</td>
                      </tr>
                    ))}
                    <tr className="bg-zinc-50 font-bold">
                      <td className="py-1.5 px-2">Net Cash Provided by Financing Activities</td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(cashFlowReport.indirectCashFlow.financingCashFlow)}
                      </td>
                    </tr>
                  </tbody>
                  <tfoot>
                    <tr className="border-t border-zinc-900">
                      <td className="py-1.5 px-2 font-semibold">Beginning Cash</td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(cashFlowReport.indirectCashFlow.beginningCash)}
                      </td>
                    </tr>
                    <tr>
                      <td className="py-1.5 px-2 font-semibold">Net Change in Cash</td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(cashFlowReport.indirectCashFlow.netChangeInCash)}
                      </td>
                    </tr>
                    <tr className="border-t-2 border-b-4 border-double border-zinc-900 bg-zinc-100 font-black">
                      <td className="py-2 px-2 uppercase">
                        Ending Cash ({cashFlowReport.indirectCashFlow.isReconciled ? "Reconciled" : "Variance"})
                      </td>
                      <td className="py-2 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(cashFlowReport.indirectCashFlow.endingCash)}
                      </td>
                    </tr>
                  </tfoot>
                </table>
              </div>
            </div>
          )}

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">
              {cashFlowReport.indirectCashFlow ? "II." : "I."} Monthly Liquidity Schedule
            </h2>
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1.5 px-2 text-left">Month / Period</th>
                  <th className="py-1.5 px-2 text-right">Cash In (+)</th>
                  <th className="py-1.5 px-2 text-right">Cash Out (-)</th>
                  <th className="py-1.5 px-2 text-right">Net Cash Flow</th>
                  <th className="py-1.5 px-2 text-center">Status</th>
                  <th className="py-1.5 px-2 text-right">Cumulative Position</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                {(cashFlowReport.periods ?? []).map((p) => {
                  const isPos = p.netCashFlow >= 0;
                  return (
                    <tr key={p.period}>
                      <td className="py-1.5 px-2 font-medium text-zinc-900">
                        {formatMonthLabel(p.period)}{" "}
                        <span className="font-mono text-[10px] text-zinc-500">({p.period})</span>
                      </td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums text-zinc-900">
                        {formatCurrency(p.cashIn)}
                      </td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums text-zinc-900">
                        {formatCurrency(p.cashOut)}
                      </td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums font-bold text-zinc-950">
                        {isPos ? "+" : ""}
                        {formatCurrency(p.netCashFlow)}
                      </td>
                      <td className="py-1.5 px-2 text-center font-mono text-[10px] uppercase text-zinc-700">
                        {isPos ? "Surplus" : "Burn"}
                      </td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums font-semibold text-zinc-900">
                        {p.runningCashTotal >= 0 ? "+" : ""}
                        {formatCurrency(p.runningCashTotal)}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
              <tfoot>
                <tr className="border-t-2 border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                  <td className="py-1.5 px-2 uppercase text-[11px]">Total Period</td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(cashFlowReport.totalCashIn)}
                  </td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(cashFlowReport.totalCashOut)}
                  </td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {cashFlowReport.netCashFlow >= 0 ? "+" : ""}
                    {formatCurrency(cashFlowReport.netCashFlow)}
                  </td>
                  <td className="py-1.5 px-2 text-center text-[10px] uppercase font-mono">
                    {cashFlowReport.savingsRatePercent.toFixed(1)}% Saved
                  </td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(cashFlowReport.netCashFlow)}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        </div>
      )}

      {/* 4. VENDOR SPEND PRINT VIEW */}
      {activeTab === "vendor_spend" && vendorSpendReport && (
        <div className="space-y-4">
          <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Outflow Analyzed</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(vendorSpendReport.totalSpend)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Unique Payees</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {vendorSpendReport.totalVendors}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Top 5 Concentration</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {vendorSpendReport.top5Percent.toFixed(1)}%
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Reportable 1099-NEC</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {vendorSpendReport.contractorsOver600Nec ?? vendorSpendReport.contractorsOver600 ?? 0} (
                {formatCurrency(vendorSpendReport.total1099NecSpend ?? vendorSpendReport.total1099Spend ?? 0)})
              </span>
            </div>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1.5">
              Vendor Ranking &amp; 1099-NEC / W-9 Compliance Schedule
            </h2>
            <table className="w-full border-collapse text-[11px]">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[9px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1.5 px-1.5 text-center w-10">Rank</th>
                  <th className="py-1.5 px-1.5 text-left">Vendor / Payee</th>
                  <th className="py-1.5 px-1.5 text-center">W-9 Status</th>
                  <th className="py-1.5 px-1.5 text-center">1099-NEC</th>
                  <th className="py-1.5 px-1.5 text-left">Primary Category</th>
                  <th className="py-1.5 px-1.5 text-center">Txns</th>
                  <th className="py-1.5 px-1.5 text-right">1099-NEC Elig.</th>
                  <th className="py-1.5 px-1.5 text-right">1099-K Excl.</th>
                  <th className="py-1.5 px-1.5 text-right">Total Spend</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                {(vendorSpendReport.vendors ?? []).map((v, idx) => {
                  const isReportable = Boolean(v.reportable1099Nec ?? v.requires1099Nec ?? v.requires1099);
                  return (
                    <tr key={v.vendorName}>
                      <td className="py-1.5 px-1.5 text-center font-mono tabular-nums text-zinc-700">#{idx + 1}</td>
                      <td className="py-1.5 px-1.5 font-semibold text-zinc-950">{v.vendorName}</td>
                      <td className="py-1.5 px-1.5 text-center font-mono text-[10px]">
                        {v.w9Status || "MISSING"}
                      </td>
                      <td className="py-1.5 px-1.5 text-center font-mono text-[10px]">
                        {isReportable ? (
                          <span className="font-bold text-zinc-950">YES</span>
                        ) : v.isCorpExempt ? (
                          <span className="text-zinc-600">CORP EXEMPT</span>
                        ) : (
                          <span className="text-zinc-400">—</span>
                        )}
                      </td>
                      <td className="py-1.5 px-1.5 text-zinc-700">
                        {v.primaryCategoryCode
                          ? `${v.primaryCategoryCode} — ${v.primaryCategoryName}`
                          : v.primaryCategoryName || "Uncategorized"}
                      </td>
                      <td className="py-1.5 px-1.5 text-center font-mono tabular-nums text-zinc-700">
                        {v.transactionCount}
                      </td>
                      <td className="py-1.5 px-1.5 text-right font-mono tabular-nums text-zinc-800">
                        {formatCurrency(v.nonCardSpend ?? 0)}
                      </td>
                      <td className="py-1.5 px-1.5 text-right font-mono tabular-nums text-zinc-500">
                        {formatCurrency(v.cardSpend ?? 0)}
                      </td>
                      <td className="py-1.5 px-1.5 text-right font-mono tabular-nums font-bold text-zinc-950">
                        {formatCurrency(v.totalSpend)}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
              <tfoot>
                <tr className="border-t-2 border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                  <td colSpan={6} className="py-1.5 px-1.5 uppercase text-[10px]">
                    Total Vendor Outflow ({vendorSpendReport.totalVendors} Payees)
                  </td>
                  <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">
                    {formatCurrency(vendorSpendReport.total1099NecSpend ?? vendorSpendReport.total1099Spend ?? 0)}
                  </td>
                  <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">
                    {formatCurrency(vendorSpendReport.total1099KSpend ?? 0)}
                  </td>
                  <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">
                    {formatCurrency(vendorSpendReport.totalSpend)}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        </div>
      )}

      {/* 5. A/R AGING PRINT VIEW */}
      {activeTab === "ar_aging" && arAgingReport && (() => {
        const allInvoices = (arAgingReport.buckets ?? []).flatMap((b) =>
          (b.invoices || []).map((inv) => ({ ...inv, bucketName: b.bucketName }))
        );
        const totalInvoicedCents = allInvoices.reduce((s, inv) => s + toCents(inv.totalAmount), 0);
        const totalPaidCents = allInvoices.reduce((s, inv) => s + toCents(inv.amountPaid), 0);

        return (
          <div className="space-y-4">
            <div className="grid grid-cols-6 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Total Receivables</span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(arAgingReport.totalReceivables)}
                </span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Current (Not Due)</span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(arAgingReport.totalCurrent)}
                </span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Total Overdue</span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(arAgingReport.totalOverdue)}
                </span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Open Invoices</span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {arAgingReport.invoiceCount} ({(arAgingReport.clients || []).length} clients)
                </span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">
                  DSO ({arAgingReport.salesDays}d)
                </span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {arAgingReport.dsoDays.toFixed(1)} days
                </span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Delinquency Rate</span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {arAgingReport.delinquencyRate.toFixed(1)}%
                </span>
              </div>
            </div>

            <div className="print-avoid-break">
              <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
                I. Aging Bucket Distribution (As of {formatDateMMDDYYYY(arAgingReport.asOfDate)})
              </h2>
              <div className="grid grid-cols-5 border border-zinc-300 divide-x divide-zinc-300 text-xs">
                {(arAgingReport.buckets ?? []).map((b) => {
                  const share =
                    arAgingReport.totalReceivables > 0
                      ? (b.totalAmount / arAgingReport.totalReceivables) * 100
                      : 0;
                  return (
                    <div key={b.bucketName} className="p-2">
                      <div className="flex justify-between items-center text-[10px] font-bold uppercase text-zinc-700">
                        <span>{b.bucketName}</span>
                        <span className="font-mono">({b.count})</span>
                      </div>
                      <p className="text-xs font-bold font-mono tabular-nums text-zinc-950 mt-0.5">
                        {formatCurrency(b.totalAmount)}
                      </p>
                      <p className="text-[10px] font-mono tabular-nums text-zinc-500">
                        Share: {share.toFixed(1)}%
                      </p>
                    </div>
                  );
                })}
              </div>
            </div>

            <div>
              <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
                II. Outstanding Invoices Ledger ({allInvoices.length} Open Invoices)
              </h2>
              <table className="w-full border-collapse text-[11px]">
                <thead>
                  <tr className="border-y border-zinc-900 bg-zinc-100 text-[9px] font-bold uppercase tracking-wider text-zinc-800">
                    <th className="py-1.5 px-1.5 text-left">Invoice #</th>
                    <th className="py-1.5 px-1.5 text-left">Customer / Client</th>
                    <th className="py-1.5 px-1.5 text-left">Issue Date</th>
                    <th className="py-1.5 px-1.5 text-left">Due Date</th>
                    <th className="py-1.5 px-1.5 text-center">Status</th>
                    <th className="py-1.5 px-1.5 text-center">Overdue</th>
                    <th className="py-1.5 px-1.5 text-left">Aging Bucket</th>
                    <th className="py-1.5 px-1.5 text-right">Invoiced</th>
                    <th className="py-1.5 px-1.5 text-right">Paid</th>
                    <th className="py-1.5 px-1.5 text-right">Balance Due</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-200">
                  {allInvoices.map((inv) => (
                    <tr key={inv.id}>
                      <td className="py-1 px-1.5 font-mono font-bold text-zinc-950">{inv.invoiceNumber}</td>
                      <td className="py-1 px-1.5 font-medium text-zinc-900">{inv.clientName}</td>
                      <td className="py-1 px-1.5 font-mono tabular-nums text-zinc-700">
                        {formatDateMMDDYYYY(inv.issueDate)}
                      </td>
                      <td className="py-1 px-1.5 font-mono tabular-nums text-zinc-700">
                        {formatDateMMDDYYYY(inv.dueDate)}
                      </td>
                      <td className="py-1 px-1.5 text-center font-mono text-[10px] uppercase font-semibold text-zinc-800">
                        {inv.status === "PARTIALLY_PAID" ? "PARTIAL" : inv.status}
                      </td>
                      <td className="py-1 px-1.5 text-center font-mono tabular-nums text-[10px] text-zinc-800">
                        {inv.daysOverdue > 0 ? `${inv.daysOverdue}d` : "Current"}
                      </td>
                      <td className="py-1 px-1.5 text-[10px] text-zinc-700">{inv.bucketName}</td>
                      <td className="py-1 px-1.5 text-right font-mono tabular-nums text-zinc-800">
                        {formatCurrency(inv.totalAmount)}
                      </td>
                      <td className="py-1 px-1.5 text-right font-mono tabular-nums text-zinc-600">
                        {inv.amountPaid > 0 ? formatCurrency(inv.amountPaid) : "—"}
                      </td>
                      <td className="py-1 px-1.5 text-right font-mono tabular-nums font-bold text-zinc-950">
                        {formatCurrency(inv.balanceDue)}
                      </td>
                    </tr>
                  ))}
                </tbody>
                <tfoot>
                  <tr className="border-t-2 border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                    <td colSpan={7} className="py-1.5 px-1.5 text-right uppercase text-[10px]">
                      Total Balance Due:
                    </td>
                    <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">
                      {formatCents(totalInvoicedCents)}
                    </td>
                    <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">
                      {formatCents(totalPaidCents)}
                    </td>
                    <td className="py-1.5 px-1.5 text-right font-mono tabular-nums text-zinc-950">
                      {formatCurrency(arAgingReport.totalReceivables)}
                    </td>
                  </tr>
                </tfoot>
              </table>
            </div>

            {(arAgingReport.clients || []).length > 0 && (
              <div>
                <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
                  III. Client Receivables Concentration ({(arAgingReport.clients || []).length} Clients)
                </h2>
                <table className="w-full border-collapse text-[11px]">
                  <thead>
                    <tr className="border-y border-zinc-900 bg-zinc-100 text-[9px] font-bold uppercase tracking-wider text-zinc-800">
                      <th className="py-1.5 px-2 text-left">Client Name</th>
                      <th className="py-1.5 px-2 text-center">Open Invoices</th>
                      <th className="py-1.5 px-2 text-right">Current (Not Due)</th>
                      <th className="py-1.5 px-2 text-right">Overdue Balance</th>
                      <th className="py-1.5 px-2 text-right">Total Outstanding</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-zinc-200">
                    {(arAgingReport.clients || []).map((c) => (
                      <tr key={c.clientName}>
                        <td className="py-1 px-2 font-semibold text-zinc-950">{c.clientName}</td>
                        <td className="py-1 px-2 text-center font-mono tabular-nums text-zinc-700">
                          {c.invoiceCount}
                        </td>
                        <td className="py-1 px-2 text-right font-mono tabular-nums text-zinc-800">
                          {formatCurrency(c.currentAmount)}
                        </td>
                        <td className="py-1 px-2 text-right font-mono tabular-nums font-semibold text-zinc-900">
                          {formatCurrency(c.overdueAmount)}
                        </td>
                        <td className="py-1 px-2 text-right font-mono tabular-nums font-bold text-zinc-950">
                          {formatCurrency(c.totalOutstanding)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                  <tfoot>
                    <tr className="border-t-2 border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                      <td className="py-1.5 px-2 uppercase text-[10px]">Total Client Receivables</td>
                      <td className="py-1.5 px-2 text-center font-mono tabular-nums">{arAgingReport.invoiceCount}</td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(arAgingReport.totalCurrent)}
                      </td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(arAgingReport.totalOverdue)}
                      </td>
                      <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                        {formatCurrency(arAgingReport.totalReceivables)}
                      </td>
                    </tr>
                  </tfoot>
                </table>
              </div>
            )}
          </div>
        );
      })()}

      {/* 6. A/P AGING PRINT VIEW */}
      {activeTab === "ap_aging" && apAgingReport && (() => {
        const allBills = (apAgingReport.buckets ?? []).flatMap((b) =>
          (b.expenses || []).map((exp) => ({ ...exp, bucketName: b.bucketName }))
        );
        const totalBilledCents = allBills.reduce((s, exp) => s + toCents(exp.totalAmount), 0);
        const totalPaidCents = allBills.reduce((s, exp) => s + toCents(exp.amountPaid), 0);

        return (
          <div className="space-y-4">
            <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Payables</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(apAgingReport.totalPayables)}
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Current (Not Due)</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(apAgingReport.totalCurrent)}
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Overdue</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(apAgingReport.totalOverdue)}
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Open Bills</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {apAgingReport.billCount}
                </span>
              </div>
            </div>

            <div className="print-avoid-break">
              <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
                I. Payables Aging Buckets (As of {formatDateMMDDYYYY(apAgingReport.asOfDate)})
              </h2>
              <div className="grid grid-cols-5 border border-zinc-300 divide-x divide-zinc-300 text-xs">
                {(apAgingReport.buckets ?? []).map((b) => (
                  <div key={b.bucketName} className="p-2">
                    <div className="flex justify-between items-center text-[10px] font-bold uppercase text-zinc-700">
                      <span>{b.bucketName}</span>
                      <span className="font-mono">({b.count})</span>
                    </div>
                    <p className="text-xs font-bold font-mono tabular-nums text-zinc-950 mt-0.5">
                      {formatCurrency(b.totalAmount)}
                    </p>
                  </div>
                ))}
              </div>
            </div>

            <div>
              <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
                II. Unpaid Vendor Bills Ledger ({allBills.length} Bills)
              </h2>
              <table className="w-full border-collapse text-[11px]">
                <thead>
                  <tr className="border-y border-zinc-900 bg-zinc-100 text-[9px] font-bold uppercase tracking-wider text-zinc-800">
                    <th className="py-1.5 px-1.5 text-left">Vendor</th>
                    <th className="py-1.5 px-1.5 text-left">Description</th>
                    <th className="py-1.5 px-1.5 text-left">Bill Date</th>
                    <th className="py-1.5 px-1.5 text-left">Due Date</th>
                    <th className="py-1.5 px-1.5 text-center">Overdue</th>
                    <th className="py-1.5 px-1.5 text-left">Bucket</th>
                    <th className="py-1.5 px-1.5 text-right">Total Bill</th>
                    <th className="py-1.5 px-1.5 text-right">Paid</th>
                    <th className="py-1.5 px-1.5 text-right">Balance Due</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-200">
                  {allBills.map((bill) => (
                    <tr key={bill.id}>
                      <td className="py-1 px-1.5 font-semibold text-zinc-950">{bill.vendor || "Unknown Vendor"}</td>
                      <td className="py-1 px-1.5 text-zinc-700">{bill.description}</td>
                      <td className="py-1 px-1.5 font-mono tabular-nums text-zinc-700">
                        {formatDateMMDDYYYY(bill.billDate)}
                      </td>
                      <td className="py-1 px-1.5 font-mono tabular-nums text-zinc-700">
                        {formatDateMMDDYYYY(bill.dueDate)}
                      </td>
                      <td className="py-1 px-1.5 text-center font-mono text-[10px]">
                        {bill.daysOverdue > 0 ? `${bill.daysOverdue}d` : "Current"}
                      </td>
                      <td className="py-1 px-1.5 text-[10px] text-zinc-700">{bill.bucketName}</td>
                      <td className="py-1 px-1.5 text-right font-mono tabular-nums text-zinc-800">
                        {formatCurrency(bill.totalAmount)}
                      </td>
                      <td className="py-1 px-1.5 text-right font-mono tabular-nums text-zinc-600">
                        {bill.amountPaid > 0 ? formatCurrency(bill.amountPaid) : "—"}
                      </td>
                      <td className="py-1 px-1.5 text-right font-mono tabular-nums font-bold text-zinc-950">
                        {formatCurrency(bill.balanceDue)}
                      </td>
                    </tr>
                  ))}
                  {allBills.length === 0 && (
                    <tr>
                      <td colSpan={9} className="py-3 px-2 text-center text-zinc-500 italic">
                        No unpaid vendor bills as of {formatDateMMDDYYYY(apAgingReport.asOfDate)}.
                      </td>
                    </tr>
                  )}
                </tbody>
                <tfoot>
                  <tr className="border-t-2 border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                    <td colSpan={6} className="py-1.5 px-1.5 text-right uppercase text-[10px]">
                      Total Payables Balance Due:
                    </td>
                    <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">
                      {formatCents(totalBilledCents)}
                    </td>
                    <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">
                      {formatCents(totalPaidCents)}
                    </td>
                    <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">
                      {formatCurrency(apAgingReport.totalPayables)}
                    </td>
                  </tr>
                </tfoot>
              </table>
            </div>
          </div>
        );
      })()}

      {/* 7. SCHEDULE C PRINT VIEW */}
      {activeTab === "schedule_c" && scheduleCReport && (
        <div className="space-y-4">
          <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">
                Gross Income (Line 7)
              </span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(scheduleCReport.grossIncome)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">
                Deductible Expenses (Line 28)
              </span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(scheduleCReport.totalExpensesDeductible)}
              </span>
              <span className="text-[10px] font-mono text-zinc-500 block">
                Gross: {formatCurrency(scheduleCReport.totalExpensesGross)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">
                Net Profit / Loss (Line 31)
              </span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(scheduleCReport.netProfitOrLoss)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">
                50% Meals Disallowed
              </span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(scheduleCReport.nondeductibleMeals)}
              </span>
            </div>
          </div>

          <div className="print-avoid-break">
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
              Part I: Income (IRS Form 1040 Schedule C, Lines 1–7)
            </h2>
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1 px-2 text-left w-24">IRS Line</th>
                  <th className="py-1 px-2 text-left">Description</th>
                  <th className="py-1 px-2 text-right w-36">Amount</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                <tr>
                  <td className="py-1 px-2 font-mono font-bold">Line 1</td>
                  <td className="py-1 px-2">Gross receipts or sales</td>
                  <td className="py-1 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(scheduleCReport.grossReceipts)}
                  </td>
                </tr>
                <tr>
                  <td className="py-1 px-2 font-mono font-bold">Line 2</td>
                  <td className="py-1 px-2">Returns and allowances</td>
                  <td className="py-1 px-2 text-right font-mono tabular-nums">
                    ({formatCurrency(scheduleCReport.returnsAndAllowances)})
                  </td>
                </tr>
                <tr>
                  <td className="py-1 px-2 font-mono font-bold">Line 3</td>
                  <td className="py-1 px-2">Net receipts (Line 1 minus Line 2)</td>
                  <td className="py-1 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(scheduleCReport.netReceipts)}
                  </td>
                </tr>
                <tr>
                  <td className="py-1 px-2 font-mono font-bold">Line 4</td>
                  <td className="py-1 px-2">Cost of goods sold (COGS)</td>
                  <td className="py-1 px-2 text-right font-mono tabular-nums">
                    ({formatCurrency(scheduleCReport.costOfGoodsSold)})
                  </td>
                </tr>
                <tr>
                  <td className="py-1 px-2 font-mono font-bold">Line 5</td>
                  <td className="py-1 px-2">Gross profit (Line 3 minus Line 4)</td>
                  <td className="py-1 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(scheduleCReport.grossProfit)}
                  </td>
                </tr>
                <tr>
                  <td className="py-1 px-2 font-mono font-bold">Line 6</td>
                  <td className="py-1 px-2">
                    Other income (interest, refunds)
                    {scheduleCReport.uncategorizedIncomeAmount > 0 &&
                      ` (includes ${formatCurrency(scheduleCReport.uncategorizedIncomeAmount)} Suspense 9998)`}
                  </td>
                  <td className="py-1 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(scheduleCReport.otherIncome)}
                  </td>
                </tr>
              </tbody>
              <tfoot>
                <tr className="border-t border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                  <td className="py-1.5 px-2 font-mono">Line 7</td>
                  <td className="py-1.5 px-2 uppercase text-[11px]">Gross Income</td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(scheduleCReport.grossIncome)}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
              Part II: Expenses (IRS Form 1040 Schedule C, Lines 8–28)
            </h2>
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1 px-2 text-left w-20">IRS Line</th>
                  <th className="py-1 px-2 text-left">Category &amp; Underlying Accounts</th>
                  <th className="py-1 px-2 text-right w-28">Gross Spend</th>
                  <th className="py-1 px-2 text-center w-16">Rate</th>
                  <th className="py-1 px-2 text-right w-32">Allowable Deduction</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                {(scheduleCReport.expenseLines ?? []).map((line) => (
                  <tr key={`${line.lineNumber}-${line.lineName}`}>
                    <td className="py-1.5 px-2 font-mono font-bold align-top">{line.lineNumber}</td>
                    <td className="py-1.5 px-2 align-top">
                      <div className="font-semibold text-zinc-950">{line.lineName}</div>
                      {(line.accounts ?? []).length > 0 && (
                        <div className="text-[10px] font-mono text-zinc-600 mt-0.5 space-x-2">
                          {line.accounts.map((acc) => (
                            <span key={acc.accountId || acc.accountCode} className="inline-block">
                              [{acc.accountCode} {acc.accountName}: {formatCurrency(acc.total)}]
                            </span>
                          ))}
                        </div>
                      )}
                    </td>
                    <td className="py-1.5 px-2 text-right font-mono tabular-nums align-top text-zinc-700">
                      {formatCurrency(line.grossAmount)}
                    </td>
                    <td className="py-1.5 px-2 text-center font-mono tabular-nums align-top text-zinc-700">
                      {line.deductiblePercent}%
                    </td>
                    <td className="py-1.5 px-2 text-right font-mono tabular-nums font-bold align-top text-zinc-950">
                      {formatCurrency(line.deductibleAmount)}
                    </td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t border-zinc-900 bg-zinc-50 font-bold">
                  <td className="py-1.5 px-2 font-mono">Line 28</td>
                  <td className="py-1.5 px-2 uppercase text-[11px]">Total Allowable Deductions</td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(scheduleCReport.totalExpensesGross)}
                  </td>
                  <td />
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(scheduleCReport.totalExpensesDeductible)}
                  </td>
                </tr>
                <tr className="border-t-2 border-b-4 border-double border-zinc-900 bg-zinc-100 font-black text-sm">
                  <td className="py-2 px-2 font-mono">Line 31</td>
                  <td colSpan={3} className="py-2 px-2 uppercase">
                    Net Profit or (Loss) (Line 7 minus Line 28)
                  </td>
                  <td className="py-2 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(scheduleCReport.netProfitOrLoss)}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>

          <div className="print-avoid-break">
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
              Part III: IRS Form 1040-ES Quarterly Estimated Tax &amp; Schedule SE Projection
            </h2>
            <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs">
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">
                  Schedule SE Tax (15.3%)
                </span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(scheduleCReport.selfEmploymentTax || 0)}
                </span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">
                  50% SE Tax Deduction
                </span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(scheduleCReport.deductibleSelfEmploymentTax || 0)}
                </span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">
                  Total Annual Est. Tax
                </span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(scheduleCReport.totalEstimatedTax || 0)}
                </span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">
                  Quarterly 1040-ES Voucher
                </span>
                <span className="text-xs font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(scheduleCReport.estimatedQuarterlyTax || 0)}
                </span>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* 8. ENTITY TAX SUMMARY & M-1 PRINT VIEW */}
      {activeTab === "tax_summary" && entityTaxReport && (
        <div className="space-y-4">
          <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Book Net Income (GAAP)</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(entityTaxReport.scheduleM1.bookNetIncomeGaap)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">M-1 Net Adjustments</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(entityTaxReport.scheduleM1.totalM1Adjustments, { signed: true })}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Est. Taxable Income</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(entityTaxReport.scheduleM1.estimatedTaxableIncome)}
              </span>
            </div>
            <div className="p-2.5">
              <span className="text-[10px] font-bold uppercase text-zinc-600 block">Est. Tax Liability</span>
              <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                {formatCurrency(entityTaxReport.estimatedTaxLiability)}
              </span>
            </div>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
              I. Schedule M-1: Reconciliation of GAAP Book Income to Taxable Income
            </h2>
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1.5 px-2 text-left">Line / Item</th>
                  <th className="py-1.5 px-2 text-left">Description</th>
                  <th className="py-1.5 px-2 text-right w-36">Amount</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                <tr>
                  <td className="py-1.5 px-2 font-semibold">1. Net Income per Books (GAAP Accrual)</td>
                  <td className="py-1.5 px-2 text-zinc-600">Accrual P&amp;L</td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums font-semibold">
                    {formatCurrency(entityTaxReport.scheduleM1.bookNetIncomeGaap)}
                  </td>
                </tr>
                {(entityTaxReport.scheduleM1.adjustments || []).map((adj, idx) => (
                  <tr key={adj.key}>
                    <td className="py-1.5 px-2">{idx + 2}. {adj.label}</td>
                    <td className="py-1.5 px-2 text-zinc-600">{adj.description}</td>
                    <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                      {formatCurrency(adj.amount, { signed: true })}
                    </td>
                  </tr>
                ))}
              </tbody>
              <tfoot>
                <tr className="border-t-2 border-b-2 border-zinc-900 bg-zinc-50 font-bold">
                  <td colSpan={2} className="py-1.5 px-2 uppercase text-[11px]">
                    Estimated Taxable Income per {entityTaxReport.formCode} ({entityTaxReport.taxAccountingMethod})
                  </td>
                  <td className="py-1.5 px-2 text-right font-mono tabular-nums">
                    {formatCurrency(entityTaxReport.scheduleM1.estimatedTaxableIncome)}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>

          <div>
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
              II. {entityTaxReport.formCode} Line Mapping
            </h2>
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1.5 px-2 text-left w-24">Line</th>
                  <th className="py-1.5 px-2 text-left">Description</th>
                  <th className="py-1.5 px-2 text-left w-28">Accounts</th>
                  <th className="py-1.5 px-2 text-right w-28">Gross</th>
                  <th className="py-1.5 px-2 text-center w-16">Rate</th>
                  <th className="py-1.5 px-2 text-right w-28">Allowable</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                {[...(entityTaxReport.incomeLines || []), ...(entityTaxReport.deductionLines || [])].map((line, idx) => (
                  <tr key={`${line.section}-${line.formLine}-${idx}`}>
                    <td className="py-1 px-2 font-mono font-bold">{line.formLine}</td>
                    <td className="py-1 px-2">{line.lineTitle}</td>
                    <td className="py-1 px-2 font-mono text-[10px] text-zinc-600">
                      {(line.accountCodes || []).join(", ")}
                    </td>
                    <td className="py-1 px-2 text-right font-mono tabular-nums">{formatCurrency(line.grossAmount)}</td>
                    <td className="py-1 px-2 text-center font-mono tabular-nums">{line.deductiblePercent}%</td>
                    <td className="py-1 px-2 text-right font-mono tabular-nums font-bold">
                      {formatCurrency(line.allowableDeduction)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="print-avoid-break">
            <h2 className="text-[11px] font-bold uppercase tracking-wider text-zinc-800 mb-1">
              III. Schedule L — Balance Sheet per Tax Books ({entityTaxReport.scheduleL.basis} as of {formatDateMMDDYYYY(entityTaxReport.scheduleL.asOfDate)})
            </h2>
            <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs">
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Total Assets</span>
                <span className="font-bold font-mono tabular-nums">{formatCurrency(entityTaxReport.scheduleL.totalAssets)}</span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Total Liabilities</span>
                <span className="font-bold font-mono tabular-nums">{formatCurrency(entityTaxReport.scheduleL.totalLiabilities)}</span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Total Equity</span>
                <span className="font-bold font-mono tabular-nums">{formatCurrency(entityTaxReport.scheduleL.totalEquity)}</span>
              </div>
              <div className="p-2">
                <span className="text-[9px] font-bold uppercase text-zinc-600 block">Schedule L Check</span>
                <span className="font-bold font-mono tabular-nums">
                  {entityTaxReport.scheduleL.isBalanced ? "BALANCED" : "VARIANCE"}
                </span>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* 9. TRIAL BALANCE PRINT VIEW */}
      {activeTab === "trial_balance" && trialBalanceReport && (() => {
        const accounts = trialBalanceReport.accounts ?? [];
        const filteredAccounts = accounts.filter(
          (acc) => tbTypeFilter === "ALL" || acc.accountType.toUpperCase() === tbTypeFilter
        );
        const filteredDebitSubtotal = filteredAccounts.reduce((s, a) => s + (a.netDebit || 0), 0);
        const filteredCreditSubtotal = filteredAccounts.reduce((s, a) => s + (a.netCredit || 0), 0);

        return (
          <div className="space-y-4">
            <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Debits (Dr)</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(trialBalanceReport.totalDebit)}
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Credits (Cr)</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCurrency(trialBalanceReport.totalCredit)}
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Ledger Variance</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {formatCents(trialBalanceReport.varianceCents)} (
                  {trialBalanceReport.isBalanced ? "BALANCED" : "OUT OF BALANCE"})
                </span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Active Accounts</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {accounts.length} {tbTypeFilter !== "ALL" ? `(Filtered: ${tbTypeFilter})` : ""}
                </span>
              </div>
            </div>

            <div>
              <table className="w-full border-collapse text-xs">
                <thead>
                  <tr className="border-y border-zinc-900 bg-zinc-100 text-[10px] font-bold uppercase tracking-wider text-zinc-800">
                    <th className="py-1.5 px-2 text-left w-16">Code</th>
                    <th className="py-1.5 px-2 text-left">Account Name</th>
                    <th className="py-1.5 px-2 text-left w-24">Type</th>
                    <th className="py-1.5 px-2 text-left w-24">Normal Bal</th>
                    <th className="py-1.5 px-2 text-right w-32">Debit ($)</th>
                    <th className="py-1.5 px-2 text-right w-32">Credit ($)</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-200 font-mono">
                  {filteredAccounts.map((acc) => {
                    const isDebitNormal =
                      acc.accountType === "ASSET" || acc.accountType === "EXPENSE";
                    return (
                      <tr key={acc.accountId || acc.accountCode}>
                        <td className="py-1 px-2 font-bold text-zinc-800">{acc.accountCode}</td>
                        <td className="py-1 px-2 font-sans text-zinc-950 font-medium">
                          <span>{acc.accountName}</span>
                          {acc.grossDebit > 0 && acc.grossCredit > 0 && (
                            <span className="block text-[9px] font-mono text-zinc-500">
                              Gross Dr {formatCurrency(acc.grossDebit)} / Cr{" "}
                              {formatCurrency(acc.grossCredit)}
                            </span>
                          )}
                        </td>
                        <td className="py-1 px-2 font-sans text-[10px] uppercase font-semibold text-zinc-700">
                          {acc.accountType}
                        </td>
                        <td className="py-1 px-2 font-sans text-[10px] text-zinc-600">
                          {isDebitNormal ? "Debit (Dr)" : "Credit (Cr)"}
                        </td>
                        <td className="py-1 px-2 text-right tabular-nums text-zinc-950">
                          {acc.netDebit > 0 ? formatCurrency(acc.netDebit) : "—"}
                        </td>
                        <td className="py-1 px-2 text-right tabular-nums text-zinc-950">
                          {acc.netCredit > 0 ? formatCurrency(acc.netCredit) : "—"}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
                <tfoot className="font-mono font-bold">
                  {tbTypeFilter !== "ALL" && filteredAccounts.length > 0 && (
                    <tr className="border-t border-zinc-400 bg-zinc-50">
                      <td colSpan={4} className="py-1 px-2 font-sans uppercase text-[10px]">
                        Filtered Subtotal ({tbTypeFilter})
                      </td>
                      <td className="py-1 px-2 text-right tabular-nums">
                        {formatCurrency(filteredDebitSubtotal)}
                      </td>
                      <td className="py-1 px-2 text-right tabular-nums">
                        {formatCurrency(filteredCreditSubtotal)}
                      </td>
                    </tr>
                  )}
                  <tr className="border-t-2 border-b-4 border-double border-zinc-900 bg-zinc-100">
                    <td colSpan={4} className="py-1.5 px-2 font-sans uppercase text-[11px]">
                      Totals (All Accounts)
                    </td>
                    <td className="py-1.5 px-2 text-right tabular-nums">
                      {formatCurrency(trialBalanceReport.totalDebit)}
                    </td>
                    <td className="py-1.5 px-2 text-right tabular-nums">
                      {formatCurrency(trialBalanceReport.totalCredit)}
                    </td>
                  </tr>
                </tfoot>
              </table>
            </div>
          </div>
        );
      })()}

      {/* 10. GENERAL LEDGER PRINT VIEW */}
      {activeTab === "general_ledger" && (() => {
        let totalDr = 0;
        let totalCr = 0;
        for (const je of glEntries) {
          for (const line of je.lines || []) {
            totalDr += line.debit || 0;
            totalCr += line.credit || 0;
          }
        }
        const isBalanced = Math.abs(totalDr - totalCr) < 0.005;

        return (
          <div className="space-y-4">
            <div className="grid grid-cols-4 border border-zinc-300 bg-zinc-50 divide-x divide-zinc-300 text-xs print-avoid-break">
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Journal Entries</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">{glEntries.length}</span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Debits</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">{formatCurrency(totalDr)}</span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Total Credits</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">{formatCurrency(totalCr)}</span>
              </div>
              <div className="p-2.5">
                <span className="text-[10px] font-bold uppercase text-zinc-600 block">Ledger Status</span>
                <span className="text-sm font-bold font-mono tabular-nums text-zinc-950">
                  {isBalanced ? "BALANCED" : "UNBALANCED"}
                </span>
              </div>
            </div>

            <table className="w-full border-collapse text-[11px]">
              <thead>
                <tr className="border-y border-zinc-900 bg-zinc-100 text-[9px] font-bold uppercase tracking-wider text-zinc-800">
                  <th className="py-1.5 px-1.5 text-left">Date</th>
                  <th className="py-1.5 px-1.5 text-left">Entry #</th>
                  <th className="py-1.5 px-1.5 text-left">Source</th>
                  <th className="py-1.5 px-1.5 text-left">Account</th>
                  <th className="py-1.5 px-1.5 text-left">Description / Memo</th>
                  <th className="py-1.5 px-1.5 text-right">Debit ($)</th>
                  <th className="py-1.5 px-1.5 text-right">Credit ($)</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200">
                {glEntries.flatMap((je) =>
                  (je.lines || []).map((line, idx) => (
                    <tr key={`${je.id}-${line.id ?? idx}`}>
                      <td className="py-1 px-1.5 font-mono text-zinc-700">
                        {je.entryDate ? formatDateMMDDYYYY(je.entryDate.split("T")[0]) : ""}
                      </td>
                      <td className="py-1 px-1.5 font-mono font-bold text-zinc-900">
                        {je.entryNumber || `JE-${je.id}`}
                      </td>
                      <td className="py-1 px-1.5 text-[10px] text-zinc-600">{je.sourceType}</td>
                      <td className="py-1 px-1.5 font-mono text-zinc-800">
                        {line.chartAccount ? `${line.chartAccount.code} ${line.chartAccount.name}` : "9999 Suspense"}
                      </td>
                      <td className="py-1 px-1.5 text-zinc-700">
                        {line.description || line.memo || je.memo || je.description || "—"}
                      </td>
                      <td className="py-1 px-1.5 text-right font-mono tabular-nums">
                        {line.debit > 0 ? formatCurrency(line.debit) : "—"}
                      </td>
                      <td className="py-1 px-1.5 text-right font-mono tabular-nums">
                        {line.credit > 0 ? formatCurrency(line.credit) : "—"}
                      </td>
                    </tr>
                  ))
                )}
                {glEntries.length === 0 && (
                  <tr>
                    <td colSpan={7} className="py-3 px-2 text-center text-zinc-500 italic">
                      No posted journal entries found in this period.
                    </td>
                  </tr>
                )}
              </tbody>
              <tfoot>
                <tr className="border-t-2 border-b-4 border-double border-zinc-900 bg-zinc-50 font-bold">
                  <td colSpan={5} className="py-1.5 px-1.5 uppercase text-[10px]">
                    General Ledger Totals ({glEntries.length} Entries)
                  </td>
                  <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">{formatCurrency(totalDr)}</td>
                  <td className="py-1.5 px-1.5 text-right font-mono tabular-nums">{formatCurrency(totalCr)}</td>
                </tr>
              </tfoot>
            </table>
          </div>
        );
      })()}
    </div>
  );
}
