import type {
  APAgingReport,
  ARAgingReport,
  BalanceSheetReport,
  CashFlowReport,
  EntityTaxSummaryReport,
  JournalEntry,
  ProfitLossReport,
  ScheduleCReport,
  VendorSpendReport,
} from "../../types/models";
import type { ReportTab } from "../ReportsModal";
import { addDaysToISODate, formatDateMMDDYYYY, toLocalISODate } from "../../utils/dateUtils";
import { formatFixedDollars } from "../../utils/formatCurrency";

export type ReportPreset =
  | "all_time"
  | "open_books"
  | "closed_books"
  | "this_month"
  | "last_month"
  | "ytd"
  | "full_year";

export interface ReportPresetOption {
  id: ReportPreset;
  label: string;
  rangeLabel: string;
  start: string;
  end: string;
}

export interface ReportBasisMeta {
  effectiveBasis: "ACCRUAL" | "CASH";
  badgeLabel: string;
  exportLabel: string;
  divergenceWarning?: string;
}

/**
 * Resolves the canonical accounting basis label and any statutory divergence warning
 * for a report tab, so previews, CSV exports, and printed PDFs stay strictly transparent.
 */
export function getReportBasisMeta(
  tab: ReportTab,
  workspaceBasis: "ACCRUAL" | "CASH",
  taxMethod?: string
): ReportBasisMeta {
  const isCash = workspaceBasis === "CASH";

  switch (tab) {
    case "pl":
    case "balance_sheet":
    case "trial_balance":
    case "general_ledger":
    case "cash_flow":
    case "sales_tax":
    case "customer_income": {
      const label = isCash ? "Cash Basis" : "Accrual Basis";
      return {
        effectiveBasis: workspaceBasis,
        badgeLabel: label,
        exportLabel: `${label} (Double-Entry GL)`,
      };
    }
    case "tax_summary": {
      const methodUpper = (taxMethod || workspaceBasis).toUpperCase() === "ACCRUAL" ? "ACCRUAL" : "CASH";
      const label = methodUpper === "CASH" ? "Cash Tax Method" : "Accrual Tax Method";
      const divergenceWarning =
        methodUpper !== workspaceBasis
          ? `Tax Method (${methodUpper}) differs from workspace viewing mode (${workspaceBasis}).`
          : undefined;
      return {
        effectiveBasis: methodUpper,
        badgeLabel: label,
        exportLabel: `${label} (IRS Entity Workpaper)`,
        divergenceWarning,
      };
    }
    case "schedule_c":
      return {
        effectiveBasis: "CASH",
        badgeLabel: "Cash Basis (IRS Schedule C)",
        exportLabel: "Cash Basis (IRS Form 1040 Schedule C)",
        divergenceWarning:
          workspaceBasis === "ACCRUAL"
            ? "Schedule C compiles IRS cash-basis receipts and deductible outflows regardless of Accrual workspace mode."
            : undefined,
      };
    case "vendor_spend":
      return {
        effectiveBasis: "CASH",
        badgeLabel: "Cash Disbursements (IRS 1099-NEC)",
        exportLabel: "Cash Disbursements (IRS 1099-NEC)",
        divergenceWarning:
          workspaceBasis === "ACCRUAL"
            ? "1099-NEC eligibility always tracks actual disbursements paid (non-card cash, check, ACH, and wire)."
            : undefined,
      };
    case "ar_aging":
    case "ap_aging":
      return {
        effectiveBasis: "ACCRUAL",
        badgeLabel: "Accrual Sub-Ledger (Open Balances)",
        exportLabel: "Accrual Sub-Ledger (Open Unpaid Balances)",
        divergenceWarning:
          workspaceBasis === "CASH"
            ? `Open ${tab === "ar_aging" ? "A/R invoices" : "A/P bills"} remain tracked here for collections/payables even though excluded from Cash-basis P&L and Balance Sheet.`
            : undefined,
      };
  }
}

/** Computes YYYY-MM-DD bounds for quick date-range presets using local calendar dates. */
export function computePresetRange(
  preset: ReportPreset,
  now: Date = new Date(),
  booksClosedDate = ""
): { start: string; end: string } {
  if (preset === "all_time") {
    return { start: "", end: "" };
  }
  if (preset === "open_books") {
    return {
      start: booksClosedDate ? addDaysToISODate(booksClosedDate, 1) : "",
      end: "",
    };
  }
  if (preset === "closed_books") {
    return {
      start: "",
      end: booksClosedDate || "1970-01-01",
    };
  }
  if (preset === "this_month") {
    return {
      start: toLocalISODate(new Date(now.getFullYear(), now.getMonth(), 1)),
      end: toLocalISODate(new Date(now.getFullYear(), now.getMonth() + 1, 0)),
    };
  }
  if (preset === "last_month") {
    return {
      start: toLocalISODate(new Date(now.getFullYear(), now.getMonth() - 1, 1)),
      end: toLocalISODate(new Date(now.getFullYear(), now.getMonth(), 0)),
    };
  }
  if (preset === "ytd") {
    return {
      start: toLocalISODate(new Date(now.getFullYear(), 0, 1)),
      end: toLocalISODate(now),
    };
  }
  return {
    start: toLocalISODate(new Date(now.getFullYear(), 0, 1)),
    end: toLocalISODate(new Date(now.getFullYear(), 11, 31)),
  };
}

/** Builds the Quick Preset descriptors with human-readable MM/DD/YYYY range subtitles. */
export function getReportPresetOptions(
  now: Date = new Date(),
  booksClosedDate = ""
): ReportPresetOption[] {
  const allTime = computePresetRange("all_time", now, booksClosedDate);
  const openBooks = computePresetRange("open_books", now, booksClosedDate);
  const closedBooks = computePresetRange("closed_books", now, booksClosedDate);
  const thisMonth = computePresetRange("this_month", now, booksClosedDate);
  const lastMonth = computePresetRange("last_month", now, booksClosedDate);
  const ytd = computePresetRange("ytd", now, booksClosedDate);
  const fullYear = computePresetRange("full_year", now, booksClosedDate);

  return [
    {
      id: "all_time",
      label: "All Time",
      rangeLabel: "Past – Present",
      ...allTime,
    },
    {
      id: "open_books",
      label: "Open Books",
      rangeLabel:
        booksClosedDate && openBooks.start
          ? `${formatDateMMDDYYYY(openBooks.start)} – Present`
          : "Past – Present",
      ...openBooks,
    },
    {
      id: "closed_books",
      label: "Closed Books",
      rangeLabel: booksClosedDate
        ? `Past – ${formatDateMMDDYYYY(booksClosedDate)}`
        : "None (Books Open)",
      ...closedBooks,
    },
    {
      id: "this_month",
      label: "This Month",
      rangeLabel: `${formatDateMMDDYYYY(thisMonth.start)} – ${formatDateMMDDYYYY(thisMonth.end)}`,
      ...thisMonth,
    },
    {
      id: "last_month",
      label: "Last Month",
      rangeLabel: `${formatDateMMDDYYYY(lastMonth.start)} – ${formatDateMMDDYYYY(lastMonth.end)}`,
      ...lastMonth,
    },
    {
      id: "ytd",
      label: "Year to Date (YTD)",
      rangeLabel: `${formatDateMMDDYYYY(ytd.start)} – ${formatDateMMDDYYYY(ytd.end)}`,
      ...ytd,
    },
    {
      id: "full_year",
      label: "Full Year",
      rangeLabel: `${formatDateMMDDYYYY(fullYear.start)} – ${formatDateMMDDYYYY(fullYear.end)}`,
      ...fullYear,
    },
  ];
}

/** Formats a YYYY-MM period key as a short readable month/year label (e.g., "Mar 2025"). */
export function formatMonthLabel(period: string): string {
  if (!period) return "";
  const parts = period.split("-");
  if (parts.length === 2) {
    const year = parseInt(parts[0], 10);
    const month = parseInt(parts[1], 10) - 1;
    if (!Number.isNaN(year) && !Number.isNaN(month)) {
      const date = new Date(year, month, 1);
      return date.toLocaleString("en-US", { month: "short", year: "numeric" });
    }
  }
  return period;
}

/** Escapes CSV formula triggers (=, +, -, @, tab, CR) and quotes cell values safely. */
export function sanitizeCSV(val: string | number): string {
  let str = String(val ?? "");
  if (/^[=+\-@\t\r]/.test(str)) {
    str = `'${str}`;
  }
  return `"${str.replace(/"/g, '""')}"`;
}

/** Downloads a 2D array of already-sanitized CSV rows as a UTF-8 BOM CSV file. */
export function downloadCSVFile(rows: string[][], filename: string): void {
  const csvContent = "\uFEFF" + rows.map((r) => r.join(",")).join("\r\n");
  const blob = new Blob([csvContent], { type: "text/csv;charset=utf-8;" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
}

function resolveBasisString(reportBasis?: string, fallback: "ACCRUAL" | "CASH" = "ACCRUAL"): "ACCRUAL" | "CASH" {
  return (reportBasis || fallback).toUpperCase() === "CASH" ? "CASH" : "ACCRUAL";
}

/** Exports the Profit & Loss statement to CSV. */
export function exportProfitLossCSV(report: ProfitLossReport, basis?: "ACCRUAL" | "CASH"): void {
  const effBasis = resolveBasisString(report.basis, basis || "ACCRUAL");
  const basisMeta = getReportBasisMeta("pl", effBasis);
  const rows: string[][] = [
    [sanitizeCSV("PROFIT & LOSS STATEMENT")],
    [sanitizeCSV(`Accounting Basis: ${basisMeta.exportLabel}`)],
    [sanitizeCSV(`Period: ${formatDateMMDDYYYY(report.startDate) || "Beginning"} to ${formatDateMMDDYYYY(report.endDate) || "Present"}`)],
    [sanitizeCSV(`Generated: ${new Date().toLocaleDateString()}`)],
    [],
    [sanitizeCSV("TYPE"), sanitizeCSV("ACCOUNT CODE"), sanitizeCSV("ACCOUNT NAME"), sanitizeCSV("AMOUNT")],
    [sanitizeCSV("REVENUE"), "", "", ""],
  ];

  (report.revenue ?? []).forEach((r) => {
    rows.push([
      sanitizeCSV("Revenue"),
      sanitizeCSV(r.accountCode),
      sanitizeCSV(r.accountName),
      sanitizeCSV(formatFixedDollars(r.total)),
    ]);
  });
  rows.push([sanitizeCSV("Total Revenue"), "", "", sanitizeCSV(formatFixedDollars(report.totalRevenue))]);
  rows.push([]);

  if (report.totalCogs && report.totalCogs !== 0) {
    rows.push([sanitizeCSV("COST OF GOODS SOLD"), "", "", ""]);
    (report.cogs ?? []).forEach((c) => {
      rows.push([
        sanitizeCSV("COGS"),
        sanitizeCSV(c.accountCode),
        sanitizeCSV(c.accountName),
        sanitizeCSV(formatFixedDollars(c.total)),
      ]);
    });
    rows.push([sanitizeCSV("Total Cost of Goods Sold"), "", "", sanitizeCSV(formatFixedDollars(report.totalCogs))]);
    rows.push([sanitizeCSV("GROSS PROFIT"), "", "", sanitizeCSV(formatFixedDollars(report.grossProfit ?? 0))]);
    rows.push([]);
  }

  const opExLines =
    report.totalCogs && report.totalCogs !== 0 && report.operatingExpenses?.length
      ? report.operatingExpenses
      : report.expenses ?? [];
  const opExTotal =
    report.totalCogs && report.totalCogs !== 0 && report.totalOperatingExpenses !== undefined
      ? report.totalOperatingExpenses
      : report.totalExpenses;

  rows.push([sanitizeCSV("OPERATING EXPENSES"), "", "", ""]);
  opExLines.forEach((e) => {
    rows.push([
      sanitizeCSV("Expense"),
      sanitizeCSV(e.accountCode),
      sanitizeCSV(e.accountName),
      sanitizeCSV(formatFixedDollars(e.total)),
    ]);
  });
  rows.push([
    sanitizeCSV("Total Operating Expenses"),
    "",
    "",
    sanitizeCSV(formatFixedDollars(opExTotal)),
  ]);
  rows.push([]);

  rows.push([sanitizeCSV("NET INCOME"), "", "", sanitizeCSV(formatFixedDollars(report.netIncome))]);
  if (report.netMarginPercent !== undefined) {
    rows.push([sanitizeCSV("Net Profit Margin"), "", "", sanitizeCSV(`${report.netMarginPercent.toFixed(1)}%`)]);
  }
  if (report.totalTax && report.totalTax > 0) {
    rows.push([sanitizeCSV("Sales Tax Paid (Receipts)"), "", "", sanitizeCSV(formatFixedDollars(report.totalTax))]);
  }

  downloadCSVFile(
    rows,
    `profit_loss_${effBasis.toLowerCase()}_${report.startDate || "all"}_to_${report.endDate || "now"}.csv`
  );
}

/** Exports the Balance Sheet statement to CSV. */
export function exportBalanceSheetCSV(report: BalanceSheetReport, basis?: "ACCRUAL" | "CASH"): void {
  const effBasis = resolveBasisString(report.basis, basis || "ACCRUAL");
  const basisMeta = getReportBasisMeta("balance_sheet", effBasis);
  const rows: string[][] = [
    [sanitizeCSV("BALANCE SHEET")],
    [sanitizeCSV(`Accounting Basis: ${basisMeta.exportLabel}`)],
    [sanitizeCSV(`As Of: ${formatDateMMDDYYYY(report.asOfDate)}`)],
    [sanitizeCSV(`Equation Status: ${report.isBalanced ? "BALANCED" : `OUT OF BALANCE (${formatFixedDollars(report.varianceCents / 100)})`}`)],
    [],
    [sanitizeCSV("SECTION"), sanitizeCSV("CODE"), sanitizeCSV("ACCOUNT"), sanitizeCSV("BALANCE")],
    ...(report.assets || []).map((l) => [
      sanitizeCSV("Assets"),
      sanitizeCSV(l.accountCode),
      sanitizeCSV(l.accountName),
      sanitizeCSV(formatFixedDollars(l.balance)),
    ]),
    [sanitizeCSV("TOTAL ASSETS"), "", "", sanitizeCSV(formatFixedDollars(report.totalAssets))],
    [],
    ...(report.liabilities || []).map((l) => [
      sanitizeCSV("Liabilities"),
      sanitizeCSV(l.accountCode),
      sanitizeCSV(l.accountName),
      sanitizeCSV(formatFixedDollars(l.balance)),
    ]),
    [sanitizeCSV("TOTAL LIABILITIES"), "", "", sanitizeCSV(formatFixedDollars(report.totalLiabilities))],
    [],
    ...(report.equity || []).map((l) => [
      sanitizeCSV("Equity"),
      sanitizeCSV(l.accountCode),
      sanitizeCSV(l.accountName),
      sanitizeCSV(formatFixedDollars(l.balance)),
    ]),
    [sanitizeCSV("Current Period Net Income"), "", "", sanitizeCSV(formatFixedDollars(report.netIncome))],
    [sanitizeCSV("TOTAL EQUITY"), "", "", sanitizeCSV(formatFixedDollars(report.totalEquity))],
    [sanitizeCSV("TOTAL LIABILITIES & EQUITY"), "", "", sanitizeCSV(formatFixedDollars(report.liabilitiesPlusEquity))],
  ];
  downloadCSVFile(rows, `Balance_Sheet_${effBasis.toLowerCase()}_${report.asOfDate}.csv`);
}

/** Exports the Cash Flow statement (GAAP Indirect + Monthly Trajectory) to CSV. */
export function exportCashFlowCSV(report: CashFlowReport, basis?: "ACCRUAL" | "CASH"): void {
  const effBasis = resolveBasisString(report.basis || report.indirectCashFlow?.basis, basis || "ACCRUAL");
  const basisMeta = getReportBasisMeta("cash_flow", effBasis);
  const rows: string[][] = [
    [sanitizeCSV("CASH FLOW SUMMARY STATEMENT")],
    [sanitizeCSV(`Accounting Basis: ${basisMeta.exportLabel}`)],
    [sanitizeCSV(`Period: ${formatDateMMDDYYYY(report.startDate) || "Beginning"} to ${formatDateMMDDYYYY(report.endDate) || "Present"}`)],
    [sanitizeCSV(`Generated: ${new Date().toLocaleDateString()}`)],
    [],
  ];

  if (report.indirectCashFlow) {
    const ind = report.indirectCashFlow;
    rows.push(
      [sanitizeCSV("GAAP INDIRECT STATEMENT OF CASH FLOWS"), sanitizeCSV("SECTION"), sanitizeCSV("AMOUNT")],
      [sanitizeCSV("Net Income"), sanitizeCSV("Operating"), sanitizeCSV(formatFixedDollars(ind.netIncome))],
      ...(ind.nonCashAdjustments || []).map((l) => [
        sanitizeCSV(l.label),
        sanitizeCSV("Operating (Non-Cash)"),
        sanitizeCSV(formatFixedDollars(l.amount)),
      ]),
      ...(ind.workingCapitalChanges || []).map((l) => [
        sanitizeCSV(l.label),
        sanitizeCSV("Operating (Working Capital)"),
        sanitizeCSV(formatFixedDollars(l.amount)),
      ]),
      [sanitizeCSV("Net Cash Provided by Operating Activities"), sanitizeCSV("Operating Total"), sanitizeCSV(formatFixedDollars(ind.operatingCashFlow))],
      ...(ind.investingActivities || []).map((l) => [
        sanitizeCSV(l.label),
        sanitizeCSV("Investing"),
        sanitizeCSV(formatFixedDollars(l.amount)),
      ]),
      [sanitizeCSV("Net Cash Used in Investing Activities"), sanitizeCSV("Investing Total"), sanitizeCSV(formatFixedDollars(ind.investingCashFlow))],
      ...(ind.financingActivities || []).map((l) => [
        sanitizeCSV(l.label),
        sanitizeCSV("Financing"),
        sanitizeCSV(formatFixedDollars(l.amount)),
      ]),
      [sanitizeCSV("Net Cash Provided by Financing Activities"), sanitizeCSV("Financing Total"), sanitizeCSV(formatFixedDollars(ind.financingCashFlow))],
      [sanitizeCSV("Net Change in Cash"), sanitizeCSV("Summary"), sanitizeCSV(formatFixedDollars(ind.netChangeInCash))],
      [sanitizeCSV("Beginning Cash"), sanitizeCSV("Summary"), sanitizeCSV(formatFixedDollars(ind.beginningCash))],
      [sanitizeCSV("Ending Cash"), sanitizeCSV("Summary"), sanitizeCSV(formatFixedDollars(ind.endingCash))],
      [sanitizeCSV("Reconciliation Status"), sanitizeCSV("Summary"), sanitizeCSV(ind.isReconciled ? "RECONCILED" : `VARIANCE (${formatFixedDollars(ind.varianceCents / 100)})`)],
      []
    );
  }

  rows.push(
    [sanitizeCSV("MONTHLY LIQUIDITY SUMMARY METRICS"), sanitizeCSV("AMOUNT")],
    [sanitizeCSV("Total Cash Inflow (Deposits)"), sanitizeCSV(formatFixedDollars(report.totalCashIn))],
    [sanitizeCSV("Total Cash Outflow (Disbursements)"), sanitizeCSV(formatFixedDollars(report.totalCashOut))],
    [sanitizeCSV("Net Cash Flow"), sanitizeCSV(formatFixedDollars(report.netCashFlow))],
    [sanitizeCSV("Savings / Cash Retention Rate"), sanitizeCSV(`${report.savingsRatePercent.toFixed(1)}%`)],
    [sanitizeCSV("Average Monthly Inflow"), sanitizeCSV(formatFixedDollars(report.avgMonthlyInflow))],
    [sanitizeCSV("Average Monthly Outflow"), sanitizeCSV(formatFixedDollars(report.avgMonthlyOutflow))],
    [],
    [
      sanitizeCSV("PERIOD (MONTH)"),
      sanitizeCSV("CASH INFLOW"),
      sanitizeCSV("CASH OUTFLOW"),
      sanitizeCSV("NET CASH FLOW"),
      sanitizeCSV("RUNNING POSITION"),
    ]
  );

  (report.periods ?? []).forEach((p) => {
    rows.push([
      sanitizeCSV(p.period),
      sanitizeCSV(formatFixedDollars(p.cashIn)),
      sanitizeCSV(formatFixedDollars(p.cashOut)),
      sanitizeCSV(formatFixedDollars(p.netCashFlow)),
      sanitizeCSV(formatFixedDollars(p.runningCashTotal)),
    ]);
  });

  downloadCSVFile(rows, `Cash_Flow_${effBasis.toLowerCase()}_${report.startDate || "start"}_to_${report.endDate || "end"}.csv`);
}

/** Exports the Vendor Spend & 1099-NEC analytics report to CSV. */
export function exportVendorSpendCSV(report: VendorSpendReport, workspaceBasis: "ACCRUAL" | "CASH" = "ACCRUAL"): void {
  const basisMeta = getReportBasisMeta("vendor_spend", workspaceBasis);
  const rows: string[][] = [
    [sanitizeCSV("VENDOR SPEND & PAYEE ANALYTICS REPORT")],
    [sanitizeCSV(`Accounting Basis: ${basisMeta.exportLabel}`)],
    [sanitizeCSV(`Period: ${formatDateMMDDYYYY(report.startDate) || "Beginning"} to ${formatDateMMDDYYYY(report.endDate) || "Present"}`)],
    [sanitizeCSV(`Generated: ${new Date().toLocaleDateString()}`)],
    [],
    [sanitizeCSV("SUMMARY METRICS"), sanitizeCSV("VALUE")],
    [sanitizeCSV("Total Outflow Analyzed"), sanitizeCSV(formatFixedDollars(report.totalSpend))],
    [sanitizeCSV("Unique Payees / Vendors"), sanitizeCSV(report.totalVendors.toString())],
    [sanitizeCSV("Top 5 Payee Concentration"), sanitizeCSV(`${report.top5Percent.toFixed(1)}%`)],
    [sanitizeCSV("Reportable 1099-NEC Contractors (>= $600 non-card)"), sanitizeCSV((report.contractorsOver600Nec ?? report.contractorsOver600 ?? 0).toString())],
    [sanitizeCSV("Total 1099-NEC Eligible Spend"), sanitizeCSV(formatFixedDollars(report.total1099NecSpend ?? report.total1099Spend ?? 0))],
    [],
    [
      sanitizeCSV("RANK"),
      sanitizeCSV("VENDOR / PAYEE"),
      sanitizeCSV("TOTAL SPEND"),
      sanitizeCSV("1099-NEC ELIGIBLE"),
      sanitizeCSV("1099-K EXCLUDED"),
      sanitizeCSV("% OF TOTAL"),
      sanitizeCSV("TRANSACTIONS"),
      sanitizeCSV("AVG TICKET"),
      sanitizeCSV("PRIMARY CATEGORY"),
      sanitizeCSV("W-9 STATUS"),
      sanitizeCSV("ENTITY CLASS"),
      sanitizeCSV("1099-NEC REQUIRED"),
    ],
  ];

  (report.vendors ?? []).forEach((v, idx) => {
    const isReportable = Boolean(v.reportable1099Nec ?? v.requires1099Nec ?? v.requires1099);
    const statusLabel = isReportable
      ? "YES (>= $600)"
      : v.isCorpExempt
      ? "NO (Corp Exempt)"
      : "NO";
    rows.push([
      sanitizeCSV((idx + 1).toString()),
      sanitizeCSV(v.vendorName),
      sanitizeCSV(formatFixedDollars(v.totalSpend)),
      sanitizeCSV(formatFixedDollars(v.nonCardSpend ?? 0)),
      sanitizeCSV(formatFixedDollars(v.cardSpend ?? 0)),
      sanitizeCSV(`${v.percentOfTotal.toFixed(1)}%`),
      sanitizeCSV(v.transactionCount.toString()),
      sanitizeCSV(formatFixedDollars(v.averageSpend)),
      sanitizeCSV(v.primaryCategoryName || "Uncategorized"),
      sanitizeCSV(v.w9Status || "MISSING"),
      sanitizeCSV(v.entityClassification || "UNSPECIFIED"),
      sanitizeCSV(statusLabel),
    ]);
  });

  downloadCSVFile(rows, `Vendor_Spend_${report.startDate || "start"}_to_${report.endDate || "end"}.csv`);
}

/** Exports the Accounts Receivable Aging report to CSV. */
export function exportARAgingCSV(report: ARAgingReport, workspaceBasis: "ACCRUAL" | "CASH" = "ACCRUAL"): void {
  const basisMeta = getReportBasisMeta("ar_aging", workspaceBasis);
  const rows: string[][] = [
    [sanitizeCSV("ACCOUNTS RECEIVABLE (A/R) AGING SUMMARY")],
    [sanitizeCSV(`Accounting Basis: ${basisMeta.exportLabel}`)],
    [sanitizeCSV(`As Of Date: ${formatDateMMDDYYYY(report.asOfDate)}`)],
    [sanitizeCSV(`Generated: ${new Date().toLocaleDateString()}`)],
    [],
    [sanitizeCSV("SUMMARY METRICS"), sanitizeCSV("VALUE")],
    [sanitizeCSV("Total Outstanding Receivables"), sanitizeCSV(formatFixedDollars(report.totalReceivables))],
    [sanitizeCSV("Current (Not Due Yet)"), sanitizeCSV(formatFixedDollars(report.totalCurrent))],
    [sanitizeCSV("Total Overdue"), sanitizeCSV(formatFixedDollars(report.totalOverdue))],
    [sanitizeCSV("Total Open Invoices"), sanitizeCSV(report.invoiceCount.toString())],
    [sanitizeCSV(`Days Sales Outstanding (DSO, ${report.salesDays}-day window)`), sanitizeCSV(report.dsoDays.toFixed(1))],
    [
      sanitizeCSV("Delinquency Rate (Overdue / Total Receivables)"),
      sanitizeCSV(`${report.delinquencyRate.toFixed(1)}%`),
    ],
    [
      sanitizeCSV(`Credit Sales (Trailing ${report.salesDays} Days, DSO Denominator)`),
      sanitizeCSV(formatFixedDollars(report.creditSales)),
    ],
    [],
    [sanitizeCSV("AGING BUCKETS SUMMARY"), sanitizeCSV("AMOUNT"), sanitizeCSV("INVOICES COUNT"), sanitizeCSV("% OF TOTAL")],
  ];

  (report.buckets ?? []).forEach((b) => {
    const share = report.totalReceivables > 0 ? (b.totalAmount / report.totalReceivables) * 100 : 0;
    rows.push([
      sanitizeCSV(b.bucketName),
      sanitizeCSV(formatFixedDollars(b.totalAmount)),
      sanitizeCSV(b.count.toString()),
      sanitizeCSV(`${share.toFixed(1)}%`),
    ]);
  });

  rows.push([]);
  rows.push([
    sanitizeCSV("INVOICE #"),
    sanitizeCSV("CUSTOMER / CLIENT"),
    sanitizeCSV("ISSUE DATE"),
    sanitizeCSV("DUE DATE"),
    sanitizeCSV("STATUS"),
    sanitizeCSV("DAYS OVERDUE"),
    sanitizeCSV("AGING BUCKET"),
    sanitizeCSV("INVOICED (FACE)"),
    sanitizeCSV("PAID TO DATE"),
    sanitizeCSV("BALANCE DUE"),
  ]);

  const allInvoices = (report.buckets ?? []).flatMap((b) =>
    (b.invoices || []).map((inv) => ({ ...inv, bucketName: b.bucketName }))
  );

  allInvoices.forEach((inv) => {
    rows.push([
      sanitizeCSV(inv.invoiceNumber),
      sanitizeCSV(inv.clientName),
      sanitizeCSV(formatDateMMDDYYYY(inv.issueDate)),
      sanitizeCSV(formatDateMMDDYYYY(inv.dueDate)),
      sanitizeCSV(inv.status),
      sanitizeCSV(inv.daysOverdue > 0 ? `${inv.daysOverdue} days` : "Current (0)"),
      sanitizeCSV(inv.bucketName),
      sanitizeCSV(formatFixedDollars(inv.totalAmount)),
      sanitizeCSV(formatFixedDollars(inv.amountPaid)),
      sanitizeCSV(formatFixedDollars(inv.balanceDue)),
    ]);
  });

  rows.push([]);
  rows.push([
    sanitizeCSV("CLIENT CONCENTRATION SUMMARY"),
    sanitizeCSV("TOTAL OUTSTANDING"),
    sanitizeCSV("CURRENT"),
    sanitizeCSV("OVERDUE"),
    sanitizeCSV("OPEN INVOICES"),
  ]);

  (report.clients || []).forEach((c) => {
    rows.push([
      sanitizeCSV(c.clientName),
      sanitizeCSV(formatFixedDollars(c.totalOutstanding)),
      sanitizeCSV(formatFixedDollars(c.currentAmount)),
      sanitizeCSV(formatFixedDollars(c.overdueAmount)),
      sanitizeCSV(c.invoiceCount.toString()),
    ]);
  });

  downloadCSVFile(rows, `AR_Aging_Report_${report.asOfDate}.csv`);
}

/** Exports the Accounts Payable Aging report to CSV. */
export function exportAPAgingCSV(report: APAgingReport, workspaceBasis: "ACCRUAL" | "CASH" = "ACCRUAL"): void {
  const basisMeta = getReportBasisMeta("ap_aging", workspaceBasis);
  const rows: string[][] = [
    [sanitizeCSV("ACCOUNTS PAYABLE (A/P) AGING SUMMARY")],
    [sanitizeCSV(`Accounting Basis: ${basisMeta.exportLabel}`)],
    [sanitizeCSV(`As Of Date: ${formatDateMMDDYYYY(report.asOfDate)}`)],
    [sanitizeCSV(`Generated: ${new Date().toLocaleDateString()}`)],
    [],
    [sanitizeCSV("SUMMARY METRICS"), sanitizeCSV("VALUE")],
    [sanitizeCSV("TOTAL PAYABLES"), sanitizeCSV(formatFixedDollars(report.totalPayables))],
    [sanitizeCSV("CURRENT (NOT DUE)"), sanitizeCSV(formatFixedDollars(report.totalCurrent))],
    [sanitizeCSV("TOTAL OVERDUE"), sanitizeCSV(formatFixedDollars(report.totalOverdue))],
    [sanitizeCSV("OPEN VENDOR BILLS"), sanitizeCSV(String(report.billCount))],
    [],
    [
      sanitizeCSV("BUCKET"),
      sanitizeCSV("VENDOR"),
      sanitizeCSV("DESCRIPTION"),
      sanitizeCSV("BILL DATE"),
      sanitizeCSV("DUE DATE"),
      sanitizeCSV("DAYS OVERDUE"),
      sanitizeCSV("TOTAL BILL"),
      sanitizeCSV("PAID TO DATE"),
      sanitizeCSV("BALANCE DUE"),
    ],
  ];
  for (const bucket of report.buckets || []) {
    for (const exp of bucket.expenses || []) {
      rows.push([
        sanitizeCSV(bucket.bucketName),
        sanitizeCSV(exp.vendor),
        sanitizeCSV(exp.description),
        sanitizeCSV(formatDateMMDDYYYY(exp.billDate)),
        sanitizeCSV(formatDateMMDDYYYY(exp.dueDate)),
        sanitizeCSV(exp.daysOverdue > 0 ? `${exp.daysOverdue} days` : "Current (0)"),
        sanitizeCSV(formatFixedDollars(exp.totalAmount)),
        sanitizeCSV(formatFixedDollars(exp.amountPaid)),
        sanitizeCSV(formatFixedDollars(exp.balanceDue)),
      ]);
    }
  }
  downloadCSVFile(rows, `AP_Aging_${report.asOfDate}.csv`);
}

/** Exports the IRS Form 1040 Schedule C report to CSV. */
export function exportScheduleCCSV(report: ScheduleCReport, workspaceBasis: "ACCRUAL" | "CASH" = "CASH"): void {
  const basisMeta = getReportBasisMeta("schedule_c", workspaceBasis);
  const rows: string[][] = [
    [sanitizeCSV("IRS FORM 1040 SCHEDULE C - PROFIT OR LOSS FROM BUSINESS")],
    [sanitizeCSV(`Accounting Basis: ${basisMeta.exportLabel}`)],
    [
      sanitizeCSV(
        `Tax Year: ${report.year} (${formatDateMMDDYYYY(report.startDate)} to ${formatDateMMDDYYYY(report.endDate)})`
      ),
    ],
    [sanitizeCSV(`Generated: ${new Date().toLocaleDateString()}`)],
    [],
    [sanitizeCSV("PART I: INCOME"), sanitizeCSV("LINE"), sanitizeCSV("AMOUNT")],
    [sanitizeCSV("Gross receipts or sales"), sanitizeCSV("Line 1"), sanitizeCSV(formatFixedDollars(report.grossReceipts))],
    [
      sanitizeCSV("Returns and allowances"),
      sanitizeCSV("Line 2"),
      sanitizeCSV(formatFixedDollars(report.returnsAndAllowances)),
    ],
    [sanitizeCSV("Net receipts"), sanitizeCSV("Line 3"), sanitizeCSV(formatFixedDollars(report.netReceipts))],
    [sanitizeCSV("Cost of goods sold"), sanitizeCSV("Line 4"), sanitizeCSV(formatFixedDollars(report.costOfGoodsSold))],
    [sanitizeCSV("Gross profit"), sanitizeCSV("Line 5"), sanitizeCSV(formatFixedDollars(report.grossProfit))],
    [sanitizeCSV("Other income"), sanitizeCSV("Line 6"), sanitizeCSV(formatFixedDollars(report.otherIncome))],
    [sanitizeCSV("Gross income"), sanitizeCSV("Line 7"), sanitizeCSV(formatFixedDollars(report.grossIncome))],
    [],
    [
      sanitizeCSV("PART II: EXPENSES"),
      sanitizeCSV("LINE"),
      sanitizeCSV("GROSS SPEND"),
      sanitizeCSV("DEDUCTIBLE %"),
      sanitizeCSV("ALLOWABLE DEDUCTION"),
    ],
  ];

  (report.expenseLines ?? []).forEach((l) => {
    rows.push([
      sanitizeCSV(l.lineName),
      sanitizeCSV(l.lineNumber),
      sanitizeCSV(formatFixedDollars(l.grossAmount)),
      sanitizeCSV(`${l.deductiblePercent}%`),
      sanitizeCSV(formatFixedDollars(l.deductibleAmount)),
    ]);
  });

  rows.push([]);
  rows.push([
    sanitizeCSV("TOTAL EXPENSES"),
    sanitizeCSV("Line 28"),
    sanitizeCSV(formatFixedDollars(report.totalExpensesGross)),
    "",
    sanitizeCSV(formatFixedDollars(report.totalExpensesDeductible)),
  ]);
  rows.push([
    sanitizeCSV("Nondeductible Meals (50% IRS Cap)"),
    sanitizeCSV("Line 24b"),
    sanitizeCSV(formatFixedDollars(report.nondeductibleMeals)),
    "",
    "0.00",
  ]);
  rows.push([
    sanitizeCSV("NET PROFIT OR (LOSS)"),
    sanitizeCSV("Line 31"),
    "",
    "",
    sanitizeCSV(formatFixedDollars(report.netProfitOrLoss)),
  ]);

  downloadCSVFile(rows, `Schedule_C_${report.year}_Tax_Report.csv`);
}

/** Exports the Multi-Entity Tax Workpaper & Schedule M-1 / Schedule L report to CSV. */
export function exportEntityTaxCSV(report: EntityTaxSummaryReport): void {
  const rows: string[][] = [
    [sanitizeCSV(`ENTITY TAX WORKPAPER (${report.formCode} - ${report.formTitle})`)],
    [sanitizeCSV(`Accounting Basis: ${report.taxAccountingMethod === "ACCRUAL" ? "Accrual Tax Method" : "Cash Tax Method"}`)],
    [sanitizeCSV(`Tax Year: ${report.year} | Entity: ${report.entityType}`)],
    [sanitizeCSV(`Generated: ${new Date().toLocaleDateString()}`)],
    [],
    [sanitizeCSV("SECTION"), sanitizeCSV("FORM LINE"), sanitizeCSV("TITLE"), sanitizeCSV("GROSS"), sanitizeCSV("DEDUCTIBLE %"), sanitizeCSV("ALLOWABLE")],
    ...(report.incomeLines || []).map((l) => [
      sanitizeCSV("Income"),
      sanitizeCSV(l.formLine),
      sanitizeCSV(l.lineTitle),
      sanitizeCSV(formatFixedDollars(l.grossAmount)),
      sanitizeCSV(`${l.deductiblePercent}%`),
      sanitizeCSV(formatFixedDollars(l.allowableDeduction)),
    ]),
    ...(report.deductionLines || []).map((l) => [
      sanitizeCSV(l.section || "Deduction"),
      sanitizeCSV(l.formLine),
      sanitizeCSV(l.lineTitle),
      sanitizeCSV(formatFixedDollars(l.grossAmount)),
      sanitizeCSV(`${l.deductiblePercent}%`),
      sanitizeCSV(formatFixedDollars(l.allowableDeduction)),
    ]),
    [],
    [sanitizeCSV("SCHEDULE M-1 BRIDGE"), "", "", "", "", ""],
    [sanitizeCSV("Book Net Income (GAAP Accrual)"), "", "", "", "", sanitizeCSV(formatFixedDollars(report.scheduleM1.bookNetIncomeGaap))],
    ...(report.scheduleM1.adjustments || []).map((adj) => [
      sanitizeCSV(adj.label),
      sanitizeCSV(adj.category),
      sanitizeCSV(adj.description),
      "",
      "",
      sanitizeCSV(formatFixedDollars(adj.amount)),
    ]),
    [sanitizeCSV("Total M-1 Adjustments"), "", "", "", "", sanitizeCSV(formatFixedDollars(report.scheduleM1.totalM1Adjustments))],
    [sanitizeCSV("Estimated Taxable Income"), "", "", "", "", sanitizeCSV(formatFixedDollars(report.scheduleM1.estimatedTaxableIncome))],
    [],
    [sanitizeCSV(`SCHEDULE L BALANCE SHEET (${report.scheduleL.basis} Basis as of ${report.scheduleL.asOfDate})`), "", "", "", "", ""],
    [sanitizeCSV("Total Assets"), "", "", "", "", sanitizeCSV(formatFixedDollars(report.scheduleL.totalAssets))],
    [sanitizeCSV("Total Liabilities"), "", "", "", "", sanitizeCSV(formatFixedDollars(report.scheduleL.totalLiabilities))],
    [sanitizeCSV("Total Equity"), "", "", "", "", sanitizeCSV(formatFixedDollars(report.scheduleL.totalEquity))],
  ];
  downloadCSVFile(rows, `Entity_Tax_Workpaper_${report.formCode.replace(/\s+/g, "_")}_${report.taxAccountingMethod.toLowerCase()}_${report.year}.csv`);
}

/** Exports the chronological General Ledger Journal Tape to CSV. */
export function exportGeneralLedgerCSV(
  entries: JournalEntry[],
  startDate: string,
  endDate: string,
  basis: "ACCRUAL" | "CASH" = "ACCRUAL"
): void {
  const basisMeta = getReportBasisMeta("general_ledger", basis);
  let totalDebit = 0;
  let totalCredit = 0;

  const rows: string[][] = [
    [sanitizeCSV("GENERAL LEDGER JOURNAL")],
    [sanitizeCSV(`Accounting Basis: ${basisMeta.exportLabel}`)],
    [sanitizeCSV(`Period: ${startDate ? formatDateMMDDYYYY(startDate) : "Beginning"} to ${endDate ? formatDateMMDDYYYY(endDate) : "Present"}`)],
    [sanitizeCSV(`Generated: ${new Date().toLocaleDateString()}`)],
    [],
    [
      sanitizeCSV("ENTRY #"),
      sanitizeCSV("DATE"),
      sanitizeCSV("SOURCE"),
      sanitizeCSV("BASIS SCOPE"),
      sanitizeCSV("ACCOUNT"),
      sanitizeCSV("DESCRIPTION / MEMO"),
      sanitizeCSV("DEBIT"),
      sanitizeCSV("CREDIT"),
    ],
  ];

  for (const je of entries) {
    for (const line of je.lines || []) {
      totalDebit += line.debit || 0;
      totalCredit += line.credit || 0;
      rows.push([
        sanitizeCSV(je.entryNumber || `JE-${je.id}`),
        sanitizeCSV(je.entryDate ? je.entryDate.split("T")[0] : ""),
        sanitizeCSV(je.sourceType),
        sanitizeCSV(je.basisScope || "BOTH"),
        sanitizeCSV(line.chartAccount ? `${line.chartAccount.code} ${line.chartAccount.name}` : String(line.chartAccountId || "Suspense")),
        sanitizeCSV(line.description || line.memo || je.description || je.memo || ""),
        sanitizeCSV(formatFixedDollars(line.debit)),
        sanitizeCSV(formatFixedDollars(line.credit)),
      ]);
    }
  }

  rows.push([]);
  rows.push([
    sanitizeCSV("TOTALS"),
    "",
    "",
    "",
    "",
    sanitizeCSV(`${entries.length} entries`),
    sanitizeCSV(formatFixedDollars(totalDebit)),
    sanitizeCSV(formatFixedDollars(totalCredit)),
  ]);

  downloadCSVFile(rows, `General_Ledger_${basis.toLowerCase()}_${startDate || "all"}_to_${endDate || "now"}.csv`);
}
