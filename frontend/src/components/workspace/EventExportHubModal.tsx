import { useEffect, useMemo, useState } from "react";
import {
  downloadFixedAssetsExport,
  downloadLoansExport,
  downloadReportXLSX,
  getAPAgingReport,
  getARAgingReport,
  getActivityAuditLogsExportUrl,
  getAvailableTaxYears,
  getBalanceSheet,
  getCashFlowReport,
  getEntityTaxSummary,
  getGeneralLedgerReport,
  getInvoices,
  getProfitLoss,
  getScheduleCReport,
  getSystemBackupDownloadUrl,
  getTaxPackDownloadUrl,
  getTrialBalance,
  getTrialBalanceExportUrl,
  getVendorSpendReport,
} from "../../services/api";
import {
  downloadCSVFile,
  exportAPAgingCSV,
  exportARAgingCSV,
  exportBalanceSheetCSV,
  exportCashFlowCSV,
  exportEntityTaxCSV,
  exportGeneralLedgerCSV,
  exportProfitLossCSV,
  exportScheduleCCSV,
  exportVendorSpendCSV,
  sanitizeCSV,
} from "../reports/reportHelpers";
import type { ReportTab } from "../ReportsModal";
import { Modal } from "../ui/Modal";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import { Select } from "../ui/Select";
import { addDaysToISODate, formatDateMMDDYYYY, toLocalISODate } from "../../utils/dateUtils";
import { formatFixedDollars } from "../../utils/formatCurrency";

interface EventExportHubModalProps {
  isOpen: boolean;
  onClose: () => void;
  startDate: string;
  endDate: string;
  activeAccountId: number | null;
  basis: "ACCRUAL" | "CASH";
  booksClosedDate?: string;
  onOpenReportTab: (tab: ReportTab) => void;
  onExportToast?: (msg: string) => void;
}

export function EventExportHubModal(props: EventExportHubModalProps) {
  if (!props.isOpen) return null;
  return <EventExportHubBody {...props} />;
}

function EventExportHubBody({
  onClose,
  startDate,
  endDate,
  activeAccountId,
  basis,
  booksClosedDate,
  onOpenReportTab,
  onExportToast,
}: EventExportHubModalProps) {
  const todayIso = useMemo(() => toLocalISODate(new Date()), []);
  const currentYear = new Date().getFullYear();
  const ytdStart = `${currentYear}-01-01`;

  const [expStart, setExpStart] = useState(startDate || ytdStart);
  const [expEnd, setExpEnd] = useState(endDate || todayIso);
  const [expBasis, setExpBasis] = useState<"ACCRUAL" | "CASH">(basis);
  const [taxYear, setTaxYear] = useState<number>(currentYear);
  const [availableTaxYears, setAvailableTaxYears] = useState<number[]>([currentYear]);
  const [busyId, setBusyId] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    void getAvailableTaxYears()
      .then((years) => {
        if (!active || !Array.isArray(years) || years.length === 0) return;
        setAvailableTaxYears(years);
        if (!years.includes(taxYear)) {
          setTaxYear(years[0]);
        }
      })
      .catch(() => {
        // Keep currentYear fallback
      });
    return () => {
      active = false;
    };
  }, [taxYear]);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [doneId, setDoneId] = useState<string | null>(null);

  const now = useMemo(() => new Date(), []);
  const thisMonthStart = useMemo(() => `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-01`, [now]);
  const thisMonthEnd = useMemo(() => {
    const last = new Date(now.getFullYear(), now.getMonth() + 1, 0).getDate();
    return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(last).padStart(2, "0")}`;
  }, [now]);
  const lastMonthStart = useMemo(() => {
    const d = new Date(now.getFullYear(), now.getMonth() - 1, 1);
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-01`;
  }, [now]);
  const lastMonthEnd = useMemo(() => {
    const d = new Date(now.getFullYear(), now.getMonth(), 0);
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  }, [now]);
  const openBooksStart = booksClosedDate ? addDaysToISODate(booksClosedDate, 1) : "";

  const activePreset = useMemo(() => {
    if (expStart === ytdStart && expEnd === todayIso) return "YTD";
    if (booksClosedDate && expStart === openBooksStart && expEnd === todayIso) return "OPEN_BOOKS";
    if (!booksClosedDate && expStart === "" && expEnd === todayIso) return "OPEN_BOOKS";
    if (booksClosedDate && expStart === "" && expEnd === booksClosedDate) return "CLOSED_BOOKS";
    if (expStart === thisMonthStart && expEnd === thisMonthEnd) return "THIS_MONTH";
    if (expStart === lastMonthStart && expEnd === lastMonthEnd) return "LAST_MONTH";
    if (expStart === ytdStart && expEnd === `${currentYear}-12-31`) return "THIS_YEAR";
    return "CUSTOM";
  }, [expStart, expEnd, ytdStart, todayIso, booksClosedDate, openBooksStart, thisMonthStart, thisMonthEnd, lastMonthStart, lastMonthEnd, currentYear]);

  const activeScopeLabel = useMemo(() => {
    const rangeText = `${expStart ? formatDateMMDDYYYY(expStart) : "Beginning"} – ${expEnd ? formatDateMMDDYYYY(expEnd) : "Present"}`;
    const presetNames: Record<string, string> = {
      YTD: "YTD (Default)",
      OPEN_BOOKS: "Open Books",
      CLOSED_BOOKS: "Closed Books",
      THIS_MONTH: "This Month",
      LAST_MONTH: "Last Month",
      THIS_YEAR: "This Year",
      CUSTOM: "Custom Range",
    };
    return `${presetNames[activePreset]} · ${rangeText} · ${expBasis === "ACCRUAL" ? "Accrual" : "Cash"} Basis`;
  }, [activePreset, expStart, expEnd, expBasis]);

  const runExport = async (id: string, label: string, fn: () => Promise<void> | void) => {
    setBusyId(id);
    setErrorMsg(null);
    try {
      await fn();
      setDoneId(id);
      onExportToast?.(`Exported ${label}`);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : `Failed to export ${label}`);
    } finally {
      setBusyId(null);
    }
  };

  const buildLedgerExportUrl = (endpoint: string, format: "csv" | "json" = "csv") => {
    const params = new URLSearchParams();
    if (expStart) params.set("startDate", expStart);
    if (expEnd) params.set("endDate", expEnd);
    if (activeAccountId) params.set("accountId", String(activeAccountId));
    if (format === "json") params.set("format", "json");
    const qs = params.toString();
    return qs ? `${endpoint}?${qs}` : endpoint;
  };

  const downloadJSONFile = (data: unknown, filename: string) => {
    const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  const periodSuffix = `${expStart || "all"}_to_${expEnd || "now"}`;
  const jsonBtnClass =
    "px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-emerald-500/15 text-emerald-300 border border-emerald-500/30 hover:bg-emerald-500/25 transition-colors cursor-pointer inline-flex items-center gap-1.5 disabled:opacity-50";

  const triggerUrlDownload = (url: string, newTab = false) => {
    if (newTab) {
      window.open(url, "_blank");
    } else {
      window.location.href = url;
    }
  };

  const handleExportBalanceSheetCSV = async () => {
    const asOf = expEnd || todayIso;
    const report = await getBalanceSheet({ asOfDate: asOf, basis: expBasis });
    exportBalanceSheetCSV(report, expBasis);
  };

  const handleExportAPAgingCSV = async () => {
    const asOf = expEnd || todayIso;
    const report = await getAPAgingReport({ asOfDate: asOf, basis: expBasis });
    exportAPAgingCSV(report, expBasis);
  };

  const handleExportGeneralLedgerCSV = async () => {
    const entries = await getGeneralLedgerReport({
      startDate: expStart || undefined,
      endDate: expEnd || undefined,
      accountId: activeAccountId || undefined,
      basis: expBasis,
    });
    exportGeneralLedgerCSV(entries, expStart, expEnd, expBasis);
  };

  const handleExportEntityTaxCSV = async () => {
    const report = await getEntityTaxSummary({ year: taxYear, taxMethod: expBasis });
    exportEntityTaxCSV(report);
  };

  const fetchFilteredInvoices = async () => {
    const res = await getInvoices({ status: "ALL" });
    return (res.invoices || []).filter((inv) => {
      const d = (inv.issueDate || "").slice(0, 10);
      if (expStart && d < expStart) return false;
      if (expEnd && d > expEnd) return false;
      return true;
    });
  };

  const exportInvoicesCSV = async () => {
    const filtered = await fetchFilteredInvoices();
    const rows: string[][] = [
      [sanitizeCSV("CLIENT INVOICES LEDGER")],
      [sanitizeCSV(`Period: ${expStart || "Beginning"} to ${expEnd || "Present"}`)],
      [],
      [
        sanitizeCSV("INVOICE #"),
        sanitizeCSV("CLIENT NAME"),
        sanitizeCSV("CLIENT EMAIL"),
        sanitizeCSV("ISSUE DATE"),
        sanitizeCSV("DUE DATE"),
        sanitizeCSV("TERMS"),
        sanitizeCSV("SUBTOTAL"),
        sanitizeCSV("TAX"),
        sanitizeCSV("TOTAL"),
        sanitizeCSV("PAID"),
        sanitizeCSV("BALANCE DUE"),
        sanitizeCSV("STATUS"),
        sanitizeCSV("REVENUE ACCOUNT"),
      ],
      ...filtered.map((inv) => [
        sanitizeCSV(inv.invoiceNumber),
        sanitizeCSV(inv.clientName),
        sanitizeCSV(inv.clientEmail || ""),
        sanitizeCSV(formatDateMMDDYYYY(inv.issueDate)),
        sanitizeCSV(formatDateMMDDYYYY(inv.dueDate)),
        sanitizeCSV(inv.paymentTerms || "Net 30"),
        sanitizeCSV(formatFixedDollars(inv.subtotal || 0)),
        sanitizeCSV(formatFixedDollars(inv.taxAmount || 0)),
        sanitizeCSV(formatFixedDollars(inv.totalAmount || 0)),
        sanitizeCSV(formatFixedDollars(inv.amountPaid || 0)),
        sanitizeCSV(formatFixedDollars(inv.balanceDue ?? 0)),
        sanitizeCSV(inv.status),
        sanitizeCSV(inv.categoryAccount?.name || ""),
      ]),
    ];
    downloadCSVFile(rows, `Client_Invoices_${periodSuffix}.csv`);
  };

  const financialRows: {
    id: string;
    title: string;
    description: string;
    reportTab: ReportTab;
    xlsxKey: string;
    action: () => Promise<void> | void;
    jsonData: () => Promise<unknown>;
    jsonName: string;
  }[] = [
    {
      id: "pl",
      title: "Profit & Loss Statement",
      description: "Operating revenue, categorized expenses & net margin",
      reportTab: "pl",
      xlsxKey: "pl",
      action: async () => {
        const report = await getProfitLoss(expStart, expEnd, expBasis);
        exportProfitLossCSV(report, expBasis);
      },
      jsonData: () => getProfitLoss(expStart, expEnd, expBasis),
      jsonName: `Profit_Loss_${periodSuffix}.json`,
    },
    {
      id: "balance_sheet",
      title: "Balance Sheet",
      description: "Assets, Liabilities & Equity snapshot as of end date",
      reportTab: "balance_sheet",
      xlsxKey: "balance-sheet",
      action: handleExportBalanceSheetCSV,
      jsonData: () => getBalanceSheet({ asOfDate: expEnd || todayIso, basis: expBasis }),
      jsonName: `Balance_Sheet_${expEnd || todayIso}.json`,
    },
    {
      id: "cash_flow",
      title: "Cash Flow Summary",
      description: "Monthly cash inflows, outflows, net liquidity & savings rate",
      reportTab: "cash_flow",
      xlsxKey: "cash-flow",
      action: async () => {
        const report = await getCashFlowReport({ startDate: expStart, endDate: expEnd, basis: expBasis });
        exportCashFlowCSV(report, expBasis);
      },
      jsonData: () => getCashFlowReport({ startDate: expStart, endDate: expEnd, basis: expBasis }),
      jsonName: `Cash_Flow_${periodSuffix}.json`,
    },
    {
      id: "vendor_spend",
      title: "Vendor Spend & 1099-NEC Analytics",
      description: "Payee ranking, concentration & $600 1099 contractor tracker",
      reportTab: "vendor_spend",
      xlsxKey: "vendor-spend",
      action: async () => {
        const report = await getVendorSpendReport({ startDate: expStart, endDate: expEnd });
        exportVendorSpendCSV(report, expBasis);
      },
      jsonData: () => getVendorSpendReport({ startDate: expStart, endDate: expEnd }),
      jsonName: `Vendor_Spend_${periodSuffix}.json`,
    },
    {
      id: "ar_aging",
      title: "Accounts Receivable (A/R) Aging",
      description: "Open client invoices across 30/60/90+ day buckets & DSO",
      reportTab: "ar_aging",
      xlsxKey: "ar-aging",
      action: async () => {
        const report = await getARAgingReport({ asOfDate: expEnd || todayIso, basis: expBasis });
        exportARAgingCSV(report, expBasis);
      },
      jsonData: () => getARAgingReport({ asOfDate: expEnd || todayIso, basis: expBasis }),
      jsonName: `AR_Aging_${expEnd || todayIso}.json`,
    },
    {
      id: "ap_aging",
      title: "Accounts Payable (A/P) Aging",
      description: "Unpaid vendor bills by aging bucket",
      reportTab: "ap_aging",
      xlsxKey: "ap-aging",
      action: handleExportAPAgingCSV,
      jsonData: () => getAPAgingReport({ asOfDate: expEnd || todayIso, basis: expBasis }),
      jsonName: `AP_Aging_${expEnd || todayIso}.json`,
    },
    {
      id: "trial_balance",
      title: "GAAP Trial Balance",
      description: "Verified balanced General Ledger debits & credits",
      reportTab: "trial_balance",
      xlsxKey: "trial-balance",
      action: () => {
        triggerUrlDownload(getTrialBalanceExportUrl({ startDate: expStart, endDate: expEnd, basis: expBasis }), true);
      },
      jsonData: () => getTrialBalance({ startDate: expStart, endDate: expEnd, basis: expBasis }),
      jsonName: `Trial_Balance_${periodSuffix}.json`,
    },
    {
      id: "general_ledger",
      title: "General Ledger Journal Tape",
      description: "Chronological double-entry journal postings",
      reportTab: "general_ledger",
      xlsxKey: "general-ledger",
      action: handleExportGeneralLedgerCSV,
      jsonData: () =>
        getGeneralLedgerReport({
          startDate: expStart || undefined,
          endDate: expEnd || undefined,
          accountId: activeAccountId || undefined,
          basis: expBasis,
        }),
      jsonName: `General_Ledger_${periodSuffix}.json`,
    },
  ];

  return (
    <Modal
      isOpen
      onClose={onClose}
      title="Export Reports & Data"
      maxWidth="2xl"
    >
      <div className="space-y-5 text-xs">
        {/* Scope Controls */}
        <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/[0.04] p-3.5 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <span className="w-2 h-2 rounded-full bg-emerald-400 shrink-0" />
              <span className="text-[11px] font-semibold text-emerald-300 font-mono">
                Active Scope: {activeScopeLabel}
              </span>
            </div>
          </div>

          {/* Quick Date Presets */}
          <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Quick export date presets">
            {[
              { id: "YTD", label: "YTD (Default)", start: ytdStart, end: todayIso },
              { id: "OPEN_BOOKS", label: "Open Books", start: openBooksStart, end: todayIso },
              ...(booksClosedDate
                ? [{ id: "CLOSED_BOOKS", label: "Closed Books", start: "", end: booksClosedDate }]
                : []),
              { id: "THIS_MONTH", label: "This Month", start: thisMonthStart, end: thisMonthEnd },
              { id: "LAST_MONTH", label: "Last Month", start: lastMonthStart, end: lastMonthEnd },
              { id: "THIS_YEAR", label: "This Year", start: ytdStart, end: `${currentYear}-12-31` },
            ].map((p) => {
              const active = activePreset === p.id;
              return (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => {
                    setExpStart(p.start);
                    setExpEnd(p.end);
                  }}
                  aria-pressed={active}
                  className={`px-2.5 py-1 rounded-lg text-[11px] font-medium border transition-colors cursor-pointer ${
                    active
                      ? "bg-emerald-500/20 text-emerald-300 border-emerald-500/40"
                      : "bg-black/40 text-zinc-400 border-white/10 hover:text-white hover:border-white/20"
                  }`}
                >
                  {p.label}
                </button>
              );
            })}
            {activePreset === "CUSTOM" && (
              <span className="px-2.5 py-1 rounded-lg text-[11px] font-medium bg-amber-500/15 text-amber-300 border border-amber-500/30">
                Custom Range
              </span>
            )}
          </div>

          <div className="flex flex-wrap items-end justify-between gap-3 pt-1 border-t border-white/[0.06]">
            <div className="flex flex-wrap items-end gap-2.5">
              <div>
                <label htmlFor="export-start" className="block text-[10px] uppercase font-semibold text-zinc-500 mb-1">
                  Start Date
                </label>
                <input
                  id="export-start"
                  type="date"
                  value={expStart}
                  onChange={(e) => setExpStart(e.target.value)}
                  className="bg-black border border-white/12 rounded-lg px-2.5 py-1.5 font-mono text-xs text-white focus:outline-none focus:border-emerald-500"
                />
              </div>
              <div>
                <label htmlFor="export-end" className="block text-[10px] uppercase font-semibold text-zinc-500 mb-1">
                  End / As-Of Date
                </label>
                <input
                  id="export-end"
                  type="date"
                  value={expEnd}
                  onChange={(e) => setExpEnd(e.target.value)}
                  className="bg-black border border-white/12 rounded-lg px-2.5 py-1.5 font-mono text-xs text-white focus:outline-none focus:border-emerald-500"
                />
              </div>
            </div>

            <div>
              <div className="text-[10px] uppercase font-semibold text-zinc-500 mb-1">
                Report Basis
              </div>
              <div className="inline-flex p-0.5 rounded-lg bg-black border border-white/10">
                {(["ACCRUAL", "CASH"] as const).map((b) => (
                  <button
                    key={b}
                    type="button"
                    onClick={() => setExpBasis(b)}
                    className={`px-2.5 py-1 rounded-md text-[11px] font-medium cursor-pointer transition-colors ${
                      expBasis === b ? "bg-emerald-500/20 text-emerald-300" : "text-zinc-500 hover:text-zinc-300"
                    }`}
                  >
                    {b === "ACCRUAL" ? "Accrual" : "Cash"}
                  </button>
                ))}
              </div>
            </div>
          </div>
        </div>

        {errorMsg && (
          <div role="alert" className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-3.5 py-2 text-rose-300">
            {errorMsg}
          </div>
        )}

        {/* Section 1: Financial Reports */}
        <div className="space-y-2">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
            Financial Reports (JSON, CSV or Open Printable View)
          </div>
          <div className="divide-y divide-white/[0.06] rounded-xl border border-white/10 bg-white/[0.015] overflow-hidden">
            {financialRows.map((row) => (
              <div
                key={row.id}
                className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025] transition-colors"
              >
                <div className="min-w-0 flex-1">
                  <div className="font-medium text-white">{row.title}</div>
                  <div className="text-[11px] text-zinc-400 break-words sm:truncate">{row.description}</div>
                </div>
                <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    onClick={() => {
                      onClose();
                      onOpenReportTab(row.reportTab);
                    }}
                    className="px-2.5 py-1 rounded-lg text-[11px] text-zinc-400 hover:text-white hover:bg-white/8 transition-colors cursor-pointer"
                  >
                    Open / Print
                  </button>
                  <button
                    type="button"
                    disabled={busyId !== null}
                    onClick={() =>
                      void runExport(`${row.id}_json`, `${row.title} (JSON)`, async () => {
                        downloadJSONFile(await row.jsonData(), row.jsonName);
                      })
                    }
                    className={jsonBtnClass}
                  >
                    {busyId === `${row.id}_json` ? <LoadingSpinner size="xs" /> : doneId === `${row.id}_json` ? "✓ Saved" : "↓ JSON"}
                  </button>
                  <button
                    type="button"
                    disabled={busyId !== null}
                    onClick={() => void runExport(row.id, `${row.title} (CSV)`, row.action)}
                    className={`px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold border transition-colors cursor-pointer inline-flex items-center gap-1.5 disabled:opacity-50 ${
                      doneId === row.id
                        ? "bg-emerald-500/20 text-emerald-300 border-emerald-500/40"
                        : "bg-white/5 text-zinc-200 border-white/10 hover:bg-white/10"
                    }`}
                  >
                    {busyId === row.id ? <LoadingSpinner size="xs" /> : doneId === row.id ? "✓ Saved" : "↓ CSV"}
                  </button>
                  <button
                    type="button"
                    disabled={busyId !== null}
                    onClick={() =>
                      void runExport(`${row.id}_xlsx`, `${row.title} (XLSX)`, () => {
                        downloadReportXLSX(row.xlsxKey, {
                          startDate: expStart || undefined,
                          endDate: expEnd || undefined,
                          asOf: expEnd || todayIso,
                          basis: expBasis,
                          year: taxYear,
                        });
                      })
                    }
                    className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-sky-500/15 text-sky-300 border border-sky-500/30 hover:bg-sky-500/25 transition-colors cursor-pointer"
                  >
                    ↓ XLSX
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>

        {/* Section 2: Tax & Close Packages */}
        <div className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-2.5 min-w-0">
              <div className="inline-flex items-center gap-2 px-2.5 py-1 rounded-lg bg-[#141923] border border-white/15">
                <span className="text-[10px] uppercase font-semibold text-zinc-400">Tax Year</span>
                <Select
                  id="export-tax-year"
                  aria-label="Tax Year"
                  value={String(taxYear)}
                  onChange={(e) => setTaxYear(Number(e.target.value))}
                  className="h-7 text-xs font-mono w-24 bg-[#0b0e14] border-white/20"
                >
                  {availableTaxYears.map((y) => (
                    <option key={y} value={String(y)}>
                      {y}
                    </option>
                  ))}
                </Select>
              </div>
              <div className="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
                Tax &amp; Accountant Packages ({taxYear})
              </div>
            </div>
          </div>
          <div className="divide-y divide-white/[0.06] rounded-xl border border-white/10 bg-white/[0.015] overflow-hidden">
            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">1-Click CPA Tax Pack</div>
                <div className="text-[11px] text-zinc-400">
                  Bundled Schedule C, Trial Balance, ledgers &amp; receipt archive (.zip)
                </div>
              </div>
              <button
                type="button"
                onClick={() =>
                  void runExport("tax_pack", `CPA Tax Pack (${taxYear} ZIP)`, () => {
                    triggerUrlDownload(
                      getTaxPackDownloadUrl({
                        year: taxYear,
                        startDate: `${taxYear}-01-01`,
                        endDate: `${taxYear}-12-31`,
                        basis: expBasis,
                      }),
                      true
                    );
                  })
                }
                className="px-3 py-1 rounded-lg text-[11px] font-mono font-semibold bg-emerald-500 hover:bg-emerald-400 text-black border border-emerald-400 transition-colors cursor-pointer"
              >
                ↓ ZIP Pack
              </button>
            </div>

            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">IRS Form 1040 Schedule C</div>
                <div className="text-[11px] text-zinc-400">
                  IRS line-mapped deductions, 50% meals cap &amp; quarterly tax estimates
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    onOpenReportTab("schedule_c");
                  }}
                  className="px-2.5 py-1 rounded-lg text-[11px] text-zinc-400 hover:text-white hover:bg-white/8 cursor-pointer"
                >
                  Open / Print
                </button>
                <button
                  type="button"
                  disabled={busyId !== null}
                  onClick={() =>
                    void runExport("schedule_c_json", `Schedule C ${taxYear} (JSON)`, async () => {
                      const report = await getScheduleCReport({
                        year: taxYear,
                        startDate: `${taxYear}-01-01`,
                        endDate: `${taxYear}-12-31`,
                      });
                      downloadJSONFile(report, `Schedule_C_${taxYear}.json`);
                    })
                  }
                  className={jsonBtnClass}
                >
                  {busyId === "schedule_c_json" ? <LoadingSpinner size="xs" /> : "↓ JSON"}
                </button>
                <button
                  type="button"
                  disabled={busyId !== null}
                  onClick={() =>
                    void runExport("schedule_c", `Schedule C ${taxYear} (CSV)`, async () => {
                      const report = await getScheduleCReport({
                        year: taxYear,
                        startDate: `${taxYear}-01-01`,
                        endDate: `${taxYear}-12-31`,
                      });
                      exportScheduleCCSV(report);
                    })
                  }
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-white/5 text-zinc-200 border border-white/10 hover:bg-white/10 cursor-pointer"
                >
                  {busyId === "schedule_c" ? <LoadingSpinner size="xs" /> : "↓ CSV"}
                </button>
              </div>
            </div>

            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">Entity Tax Workpaper &amp; Schedule M-1</div>
                <div className="text-[11px] text-zinc-400">
                  Multi-entity tax mapping (Schedule C / 1065 / 1120-S / 1120) &amp; book-to-tax bridge
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    onOpenReportTab("tax_summary");
                  }}
                  className="px-2.5 py-1 rounded-lg text-[11px] text-zinc-400 hover:text-white hover:bg-white/8 cursor-pointer"
                >
                  Open
                </button>
                <button
                  type="button"
                  disabled={busyId !== null}
                  onClick={() =>
                    void runExport("tax_summary_json", `Entity Tax Workpaper ${taxYear} (JSON)`, async () => {
                      downloadJSONFile(await getEntityTaxSummary({ year: taxYear, taxMethod: expBasis }), `Entity_Tax_Workpaper_${taxYear}.json`);
                    })
                  }
                  className={jsonBtnClass}
                >
                  {busyId === "tax_summary_json" ? <LoadingSpinner size="xs" /> : "↓ JSON"}
                </button>
                <button
                  type="button"
                  disabled={busyId !== null}
                  onClick={() => void runExport("tax_summary", `Entity Tax Workpaper ${taxYear} (CSV)`, handleExportEntityTaxCSV)}
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-white/5 text-zinc-200 border border-white/10 hover:bg-white/10 cursor-pointer"
                >
                  {busyId === "tax_summary" ? <LoadingSpinner size="xs" /> : "↓ CSV"}
                </button>
              </div>
            </div>
            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">Fixed Asset Register &amp; Form 4562 Basis</div>
                <div className="text-[11px] text-zinc-400">
                  Capitalized assets, Book/Tax accumulated depreciation, NBV &amp; disposals
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() =>
                    void runExport("fa_csv", "Fixed Asset Register (CSV)", () => {
                      downloadFixedAssetsExport("csv");
                    })
                  }
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-white/5 text-zinc-200 border border-white/10 hover:bg-white/10 cursor-pointer"
                >
                  ↓ CSV
                </button>
                <button
                  type="button"
                  onClick={() =>
                    void runExport("fa_xlsx", "Fixed Asset Register (XLSX)", () => {
                      downloadFixedAssetsExport("xlsx");
                    })
                  }
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-sky-500/15 text-sky-300 border border-sky-500/30 hover:bg-sky-500/25 cursor-pointer"
                >
                  ↓ XLSX
                </button>
              </div>
            </div>

            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">Loan Schedules &amp; Balance Roll-Forward</div>
                <div className="text-[11px] text-zinc-400">
                  Loan principal roll-forward and line-by-line P&amp;I amortization tables
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() =>
                    void runExport("loans_csv", "Loan Schedules (CSV)", () => {
                      downloadLoansExport("csv");
                    })
                  }
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-white/5 text-zinc-200 border border-white/10 hover:bg-white/10 cursor-pointer"
                >
                  ↓ CSV
                </button>
                <button
                  type="button"
                  onClick={() =>
                    void runExport("loans_xlsx", "Loan Schedules (XLSX)", () => {
                      downloadLoansExport("xlsx");
                    })
                  }
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-sky-500/15 text-sky-300 border border-sky-500/30 hover:bg-sky-500/25 cursor-pointer"
                >
                  ↓ XLSX
                </button>
              </div>
            </div>
          </div>
        </div>

        {/* Section 3: Raw Ledger & Local Backup */}
        <div className="space-y-2">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
            Raw Ledger &amp; Full Local Backup
          </div>
          <div className="divide-y divide-white/[0.06] rounded-xl border border-white/10 bg-white/[0.015] overflow-hidden">
            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">Bank Transactions</div>
                <div className="text-[11px] text-zinc-400">Filtered by selected date range &amp; account</div>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() =>
                    void runExport("tx_json", "Bank Transactions (JSON)", () => {
                      triggerUrlDownload(buildLedgerExportUrl("/api/transactions/export", "json"));
                    })
                  }
                  className={jsonBtnClass}
                >
                  ↓ JSON
                </button>
                <button
                  type="button"
                  onClick={() =>
                    void runExport("tx_csv", "Bank Transactions (CSV)", () => {
                      triggerUrlDownload(buildLedgerExportUrl("/api/transactions/export"));
                    })
                  }
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-white/5 text-zinc-200 border border-white/10 hover:bg-white/10 cursor-pointer"
                >
                  ↓ CSV
                </button>
              </div>
            </div>

            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">Expenses &amp; Receipts</div>
                <div className="text-[11px] text-zinc-400">Filtered by selected date range &amp; account</div>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() =>
                    void runExport("exp_json", "Expenses & Receipts (JSON)", () => {
                      triggerUrlDownload(buildLedgerExportUrl("/api/expenses/export", "json"));
                    })
                  }
                  className={jsonBtnClass}
                >
                  ↓ JSON
                </button>
                <button
                  type="button"
                  onClick={() =>
                    void runExport("exp_csv", "Expenses & Receipts (CSV)", () => {
                      triggerUrlDownload(buildLedgerExportUrl("/api/expenses/export"));
                    })
                  }
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-white/5 text-zinc-200 border border-white/10 hover:bg-white/10 cursor-pointer"
                >
                  ↓ CSV
                </button>
              </div>
            </div>

            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">Client Invoices</div>
                <div className="text-[11px] text-zinc-400">Filtered by selected issue date range</div>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() =>
                    void runExport("inv_json", "Client Invoices (JSON)", async () => {
                      const list = await fetchFilteredInvoices();
                      downloadJSONFile(list, `Client_Invoices_${periodSuffix}.json`);
                    })
                  }
                  className={jsonBtnClass}
                >
                  {busyId === "inv_json" ? <LoadingSpinner size="xs" /> : "↓ JSON"}
                </button>
                <button
                  type="button"
                  onClick={() => void runExport("inv_csv", "Client Invoices (CSV)", exportInvoicesCSV)}
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-white/5 text-zinc-200 border border-white/10 hover:bg-white/10 cursor-pointer"
                >
                  {busyId === "inv_csv" ? <LoadingSpinner size="xs" /> : "↓ CSV"}
                </button>
              </div>
            </div>

            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">Application Audit Logs</div>
                <div className="text-[11px] text-zinc-400">
                  Full gateway activity log for selected date range (JSON or CSV)
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <a
                  href={getActivityAuditLogsExportUrl({ startDate: expStart, endDate: expEnd }, "json")}
                  download
                  onClick={() => onExportToast?.("Exported Audit Logs (JSON)")}
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-emerald-500/15 text-emerald-300 border border-emerald-500/30 hover:bg-emerald-500/25 transition-colors"
                >
                  ↓ JSON
                </a>
                <a
                  href={getActivityAuditLogsExportUrl({ startDate: expStart, endDate: expEnd }, "csv")}
                  download
                  onClick={() => onExportToast?.("Exported Audit Logs (CSV)")}
                  className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-white/5 text-zinc-200 border border-white/10 hover:bg-white/10 transition-colors"
                >
                  ↓ CSV
                </a>
              </div>
            </div>

            <div className="px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3 hover:bg-white/[0.025]">
              <div className="min-w-0 flex-1">
                <div className="font-medium text-white">Full System Backup</div>
                <div className="text-[11px] text-zinc-400">
                  Complete self-contained JSON snapshot of your entire Reflex database
                </div>
              </div>
              <a
                href={getSystemBackupDownloadUrl()}
                download
                onClick={() => onExportToast?.("Downloading Full System Backup (.json)")}
                className="px-2.5 py-1 rounded-lg text-[11px] font-mono font-semibold bg-emerald-500/15 text-emerald-300 border border-emerald-500/30 hover:bg-emerald-500/25 transition-colors"
              >
                ↓ JSON
              </a>
            </div>
          </div>
        </div>
      </div>
    </Modal>
  );
}
