import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Badge } from "./ui/Badge";
import { Button } from "./ui/Button";
import { DataTable, type DataTableColumn } from "./ui/DataTable";
import { Input } from "./ui/Input";
import { Modal } from "./ui/Modal";
import { Select } from "./ui/Select";
import DetailDrawer from "./DetailDrawer";
import {
  downloadReportXLSX,
  getAPAgingReport,
  getARAgingReport,
  getBalanceSheet,
  getCashFlowReport,
  getCustomerIncomeReport,
  getEntityTaxSummary,
  getGeneralLedgerReport,
  getProfitLoss,
  getReportDrilldown,
  getSalesTaxLiabilityReport,
  getScheduleCReport,
  getSettings,
  getTaxPackDownloadUrl,
  getTieOutDiagnostics,
  getTrialBalance,
  getTrialBalanceExportUrl,
  getVendorSpendReport,
  updateSettings,
} from "../services/api";
import type {
  APAgingReport,
  ARAgingReport,
  BalanceSheetReport,
  CashFlowReport,
  CustomerIncomeReport,
  DrilldownLineItem,
  DrilldownResponse,
  EntityTaxSummaryReport,
  JournalEntry,
  ProfitLossReport,
  SalesTaxLiabilityReport,
  ScheduleCReport,
  TieOutDiagnostics,
  TrialBalanceReport,
  VendorSpendReport,
} from "../types/models";
import {
  addDaysToISODate,
  formatDateMMDDYYYY,
  toLocalISODate,
} from "../utils/dateUtils";
import { formatCurrency } from "../utils/formatCurrency";
import { useViewportTier } from "../utils/useViewportTier";
import { APAgingTab } from "./reports/APAgingTab";
import { ARAgingTab } from "./reports/ARAgingTab";
import { BalanceSheetTab } from "./reports/BalanceSheetTab";
import { CashFlowTab } from "./reports/CashFlowTab";
import { CustomerIncomeTab } from "./reports/CustomerIncomeTab";
import { GeneralLedgerTab } from "./reports/GeneralLedgerTab";
import { ProfitLossTab } from "./reports/ProfitLossTab";
import { ReportPrintDocument } from "./reports/ReportPrintDocument";
import { SalesTaxTab } from "./reports/SalesTaxTab";
import { ScheduleCTab } from "./reports/ScheduleCTab";
import { TaxSummaryTab } from "./reports/TaxSummaryTab";
import { TrialBalanceTab } from "./reports/TrialBalanceTab";
import { VendorSpendTab } from "./reports/VendorSpendTab";
import {
  computePresetRange,
  exportAPAgingCSV,
  exportARAgingCSV,
  exportBalanceSheetCSV,
  exportCashFlowCSV,
  exportEntityTaxCSV,
  exportGeneralLedgerCSV,
  exportProfitLossCSV,
  exportScheduleCCSV,
  exportVendorSpendCSV,
  getReportBasisMeta,
  getReportPresetOptions,
  type ReportPreset,
} from "./reports/reportHelpers";

export type ReportTab =
  | "pl"
  | "balance_sheet"
  | "cash_flow"
  | "vendor_spend"
  | "customer_income"
  | "ar_aging"
  | "ap_aging"
  | "schedule_c"
  | "tax_summary"
  | "sales_tax"
  | "trial_balance"
  | "general_ledger";

interface ReportsModalProps {
  isOpen?: boolean;
  inline?: boolean;
  onClose: () => void;
  initialTab?: ReportTab;
  initialStartDate?: string;
  initialEndDate?: string;
  companyName?: string;
  companyIcon?: string;
  companyEmail?: string;
  companyPhone?: string;
  companyAddress?: string;
  booksClosedDate?: string;
  basis?: "ACCRUAL" | "CASH";
  onBasisChange?: (basis: "ACCRUAL" | "CASH") => void;
  onViewUncategorized?: () => void;
  onCreateRule?: (data: {
    name: string;
    descriptionKeyword: string;
    categoryAccountId?: number | null;
    ruleScope?: "BANK_FEED" | "TRANSACTION_EXPENSE" | "EXPENSE_LINE_ITEM";
    normalizedItemName?: string;
    vendorFilter?: string;
    ofxAccountId?: string;
  }) => void;
  onOpenInvoiceDetail?: (invoiceId: number) => void;
}

const REPORT_TABS: Array<{ id: ReportTab; label: string }> = [
  { id: "pl", label: "Profit & Loss" },
  { id: "balance_sheet", label: "Balance Sheet" },
  { id: "cash_flow", label: "Cash Flow" },
  { id: "vendor_spend", label: "Vendor Spend" },
  { id: "customer_income", label: "Income by Customer" },
  { id: "ar_aging", label: "A/R Aging" },
  { id: "ap_aging", label: "A/P Aging" },
  { id: "schedule_c", label: "Schedule C" },
  { id: "tax_summary", label: "Tax Summary" },
  { id: "sales_tax", label: "Sales Tax" },
  { id: "trial_balance", label: "Trial Balance" },
  { id: "general_ledger", label: "General Ledger" },
];

const RANGE_TABS = new Set<ReportTab>([
  "pl",
  "cash_flow",
  "vendor_spend",
  "customer_income",
  "sales_tax",
  "trial_balance",
  "general_ledger",
]);

const POINT_IN_TIME_TABS = new Set<ReportTab>([
  "balance_sheet",
  "ar_aging",
  "ap_aging",
]);

export default function ReportsModal({
  isOpen = true,
  inline = false,
  onClose,
  initialTab = "pl",
  initialStartDate,
  initialEndDate,
  companyName = "My Business",
  companyIcon = "",
  companyEmail = "",
  companyPhone = "",
  companyAddress = "",
  booksClosedDate = "",
  basis: controlledBasis,
  onBasisChange,
  onViewUncategorized,
  onCreateRule,
  onOpenInvoiceDetail,
}: ReportsModalProps) {
  const [activeTab, setActiveTab] = useState<ReportTab>(initialTab);
  const [localBasis, setLocalBasis] = useState<"ACCRUAL" | "CASH">(controlledBasis ?? "ACCRUAL");
  const basis = controlledBasis ?? localBasis;

  const setBasis = useCallback(
    (nextBasis: "ACCRUAL" | "CASH") => {
      setLocalBasis(nextBasis);
      onBasisChange?.(nextBasis);
    },
    [onBasisChange]
  );

  const [startDate, setStartDate] = useState<string>(() => {
    if (initialStartDate !== undefined) return initialStartDate;
    if (booksClosedDate) return addDaysToISODate(booksClosedDate, 1);
    return "";
  });
  const [endDate, setEndDate] = useState<string>(() => {
    if (initialEndDate !== undefined) return initialEndDate;
    return "";
  });

  const [asOfDate, setAsOfDate] = useState<string>(() => toLocalISODate(new Date()));
  const [dsoWindow, setDsoWindow] = useState<number>(365);
  const [taxYear, setTaxYear] = useState<number>(new Date().getFullYear());
  const [entityType, setEntityType] = useState<string>("SOLE_PROP");
  const [taxMethod, setTaxMethod] = useState<string>("CASH");
  const [tbTypeFilter, setTbTypeFilter] = useState<string>("ALL");

  const [compareEnabled, setCompareEnabled] = useState<boolean>(false);
  const [compareStart, setCompareStart] = useState<string>("");
  const [compareEnd, setCompareEnd] = useState<string>("");
  const [compareAsOf, setCompareAsOf] = useState<string>(() => {
    const d = new Date();
    d.setFullYear(d.getFullYear() - 1);
    return toLocalISODate(d);
  });

  // Loaded reports
  const [plReport, setPlReport] = useState<ProfitLossReport | null>(null);
  const [balanceSheetReport, setBalanceSheetReport] = useState<BalanceSheetReport | null>(null);
  const [cashFlowReport, setCashFlowReport] = useState<CashFlowReport | null>(null);
  const [vendorSpendReport, setVendorSpendReport] = useState<VendorSpendReport | null>(null);
  const [customerIncomeReport, setCustomerIncomeReport] = useState<CustomerIncomeReport | null>(null);
  const [arAgingReport, setArAgingReport] = useState<ARAgingReport | null>(null);
  const [apAgingReport, setApAgingReport] = useState<APAgingReport | null>(null);
  const [scheduleCReport, setScheduleCReport] = useState<ScheduleCReport | null>(null);
  const [entityTaxReport, setEntityTaxReport] = useState<EntityTaxSummaryReport | null>(null);
  const [salesTaxReport, setSalesTaxReport] = useState<SalesTaxLiabilityReport | null>(null);
  const [trialBalanceReport, setTrialBalanceReport] = useState<TrialBalanceReport | null>(null);
  const [glEntries, setGlEntries] = useState<JournalEntry[]>([]);

  const [expandedScheduleCLines, setExpandedScheduleCLines] = useState<Set<string>>(new Set());
  const [isLoading, setIsLoading] = useState<boolean>(false);
  const [error, setError] = useState<string | null>(null);
  const [isPrinting, setIsPrinting] = useState<boolean>(false);

  // Tie-out diagnostics & narrow control drawer
  const { isNarrow } = useViewportTier();
  const [narrowControlsOpen, setNarrowControlsOpen] = useState(false);
  const [tieOutDiagnostics, setTieOutDiagnostics] = useState<TieOutDiagnostics | null>(null);
  const [showTieOutPanel, setShowTieOutPanel] = useState<boolean>(false);

  const filterSummaryLabel = useMemo(() => {
    if (RANGE_TABS.has(activeTab)) {
      if (startDate || endDate) {
        return `${startDate ? formatDateMMDDYYYY(startDate) : "Start"} – ${endDate ? formatDateMMDDYYYY(endDate) : "Now"}`;
      }
      return "All Dates";
    }
    if (POINT_IN_TIME_TABS.has(activeTab)) {
      return `As of ${formatDateMMDDYYYY(asOfDate)}`;
    }
    return `Tax Year ${taxYear}`;
  }, [activeTab, startDate, endDate, asOfDate, taxYear]);

  // GL drilldown & DetailDrawer state
  const [drilldown, setDrilldown] = useState<DrilldownResponse | null>(null);
  const [isDrilldownLoading, setIsDrilldownLoading] = useState<boolean>(false);
  const [drawerTarget, setDrawerTarget] = useState<{
    type: "transaction" | "receipt" | "invoice";
    id: number;
  } | null>(null);

  const prevOpenRef = useRef(isOpen);
  const prevInitialTabRef = useRef(initialTab);
  const prevInitialStartRef = useRef(initialStartDate);
  const prevInitialEndRef = useRef(initialEndDate);

  useEffect(() => {
    if (prevInitialTabRef.current === initialTab) return;
    prevInitialTabRef.current = initialTab;
    let active = true;
    void Promise.resolve().then(() => {
      if (active) setActiveTab(initialTab);
    });
    return () => {
      active = false;
    };
  }, [initialTab]);

  useEffect(() => {
    if (!isOpen) return;
    const onBeforePrint = () => {
      flushSync(() => {
        setIsPrinting(true);
      });
    };
    const onAfterPrint = () => {
      flushSync(() => {
        setIsPrinting(false);
      });
    };
    window.addEventListener("beforeprint", onBeforePrint);
    window.addEventListener("afterprint", onAfterPrint);
    return () => {
      window.removeEventListener("beforeprint", onBeforePrint);
      window.removeEventListener("afterprint", onAfterPrint);
    };
  }, [isOpen]);

  useEffect(() => {
    const justOpened = isOpen && !prevOpenRef.current;
    prevOpenRef.current = isOpen;
    const startChanged = initialStartDate !== prevInitialStartRef.current;
    const endChanged = initialEndDate !== prevInitialEndRef.current;
    prevInitialStartRef.current = initialStartDate;
    prevInitialEndRef.current = initialEndDate;
    if (
      (justOpened || startChanged || endChanged) &&
      (initialStartDate !== undefined || initialEndDate !== undefined)
    ) {
      let active = true;
      void Promise.resolve().then(() => {
        if (!active) return;
        if (initialStartDate !== undefined) setStartDate(initialStartDate);
        if (initialEndDate !== undefined) setEndDate(initialEndDate);
      });
      return () => {
        active = false;
      };
    }
  }, [isOpen, initialStartDate, initialEndDate]);

  // Load company tax settings once when modal opens or tax_summary tab activates
  useEffect(() => {
    if (!isOpen || activeTab !== "tax_summary") return;
    if (typeof getSettings !== "function") return;
    getSettings()
      .then((s) => {
        if (s?.EntityType) setEntityType(s.EntityType);
        if (s?.TaxAccountingMethod) setTaxMethod(s.TaxAccountingMethod);
      })
      .catch(() => {});
  }, [isOpen, activeTab]);

  const loadTieOut = useCallback(async () => {
    if (typeof getTieOutDiagnostics !== "function") return;
    try {
      const diag = await getTieOutDiagnostics({ asOfDate, basis });
      setTieOutDiagnostics(diag);
    } catch {
      // Tie-out is advisory; don't block main report load
    }
  }, [asOfDate, basis]);

  const loadActiveReport = useCallback(async () => {
    if (!isOpen) return;
    setIsLoading(true);
    setError(null);

    try {
      switch (activeTab) {
        case "pl": {
          const data = await getProfitLoss(
            startDate,
            endDate,
            basis,
            compareEnabled ? compareStart : undefined,
            compareEnabled ? compareEnd : undefined
          );
          setPlReport(data);
          break;
        }
        case "balance_sheet": {
          const data = await getBalanceSheet({
            asOfDate,
            basis,
            compareAsOf: compareEnabled ? compareAsOf : undefined,
          });
          setBalanceSheetReport(data);
          break;
        }
        case "cash_flow": {
          const data = await getCashFlowReport({
            startDate,
            endDate,
            basis,
            compareStartDate: compareEnabled ? compareStart : undefined,
            compareEndDate: compareEnabled ? compareEnd : undefined,
          });
          setCashFlowReport(data);
          break;
        }
        case "vendor_spend": {
          const data = await getVendorSpendReport({ startDate, endDate });
          setVendorSpendReport(data);
          break;
        }
        case "customer_income": {
          if (typeof getCustomerIncomeReport === "function") {
            const data = await getCustomerIncomeReport({ startDate, endDate, basis });
            setCustomerIncomeReport(data);
          }
          break;
        }
        case "ar_aging": {
          const data = await getARAgingReport({ asOfDate, salesDays: dsoWindow, basis });
          setArAgingReport(data);
          break;
        }
        case "ap_aging": {
          const data = await getAPAgingReport({ asOfDate, basis });
          setApAgingReport(data);
          break;
        }
        case "schedule_c": {
          const data = await getScheduleCReport({
            year: taxYear,
            startDate: `${taxYear}-01-01`,
            endDate: `${taxYear}-12-31`,
          });
          setScheduleCReport(data);
          break;
        }
        case "tax_summary": {
          const data = await getEntityTaxSummary({ year: taxYear, taxMethod });
          setEntityTaxReport(data);
          break;
        }
        case "sales_tax": {
          const data = await getSalesTaxLiabilityReport({ startDate, endDate, basis });
          setSalesTaxReport(data);
          break;
        }
        case "trial_balance": {
          const data = await getTrialBalance({ startDate, endDate, basis });
          setTrialBalanceReport(data);
          break;
        }
        case "general_ledger": {
          const entries = await getGeneralLedgerReport({ startDate, endDate, basis });
          setGlEntries(entries);
          break;
        }
      }
    } catch (err: unknown) {
      console.error("Failed to load report:", err);
      setError(err instanceof Error ? err.message : "Failed to load report data");
    } finally {
      setIsLoading(false);
    }
  }, [
    isOpen,
    activeTab,
    startDate,
    endDate,
    basis,
    compareEnabled,
    compareStart,
    compareEnd,
    compareAsOf,
    asOfDate,
    dsoWindow,
    taxYear,
    taxMethod,
  ]);

  useEffect(() => {
    if (!isOpen) return;
    let active = true;
    void Promise.resolve().then(() => {
      if (active) {
        void loadActiveReport();
        void loadTieOut();
      }
    });
    return () => {
      active = false;
    };
  }, [isOpen, loadActiveReport, loadTieOut]);

  const handleInspectAccount = useCallback(
    async (accountCode: string, accountId?: number) => {
      if (typeof getReportDrilldown !== "function") return;
      setIsDrilldownLoading(true);
      try {
        const res = await getReportDrilldown({
          accountCode,
          accountId,
          startDate: activeTab === "balance_sheet" ? "" : startDate,
          endDate: activeTab === "balance_sheet" ? asOfDate : endDate,
          basis,
        });
        setDrilldown(res);
      } catch (err: unknown) {
        setError(err instanceof Error ? err.message : "Failed to load account ledger drilldown");
      } finally {
        setIsDrilldownLoading(false);
      }
    },
    [activeTab, startDate, endDate, asOfDate, basis]
  );

  const handleInspectSource = useCallback(
    (sourceType: string, sourceId: number) => {
      const normalized = sourceType.toUpperCase();
      if (normalized === "INVOICE") {
        if (onOpenInvoiceDetail) {
          onOpenInvoiceDetail(sourceId);
        } else {
          setDrawerTarget({ type: "invoice", id: sourceId });
        }
        return;
      }
      if (normalized === "EXPENSE" || normalized === "RECEIPT" || normalized === "BILL") {
        setDrawerTarget({ type: "receipt", id: sourceId });
        return;
      }
      if (normalized === "TRANSACTION" || normalized === "BANK_TRANSACTION") {
        setDrawerTarget({ type: "transaction", id: sourceId });
      }
    },
    [onOpenInvoiceDetail]
  );

  const handlePresetApply = (preset: ReportPreset) => {
    const range = computePresetRange(preset, new Date(), booksClosedDate);
    setStartDate(range.start);
    setEndDate(range.end);
  };

  const presetOptions = useMemo(
    () => getReportPresetOptions(new Date(), booksClosedDate),
    [booksClosedDate]
  );

  const taxYearOptions = useMemo(() => {
    const currentYear = new Date().getFullYear();
    return [currentYear, currentYear - 1, currentYear - 2, currentYear - 3];
  }, []);

  const basisMeta = useMemo(
    () => getReportBasisMeta(activeTab, basis, entityTaxReport?.taxAccountingMethod || taxMethod),
    [activeTab, basis, entityTaxReport?.taxAccountingMethod, taxMethod]
  );

  const handleExportCSV = () => {
    switch (activeTab) {
      case "pl":
        if (plReport) exportProfitLossCSV(plReport, basis);
        break;
      case "balance_sheet":
        if (balanceSheetReport) exportBalanceSheetCSV(balanceSheetReport, basis);
        break;
      case "cash_flow":
        if (cashFlowReport) exportCashFlowCSV(cashFlowReport, basis);
        break;
      case "vendor_spend":
        if (vendorSpendReport) exportVendorSpendCSV(vendorSpendReport, basis);
        break;
      case "ar_aging":
        if (arAgingReport) exportARAgingCSV(arAgingReport, basis);
        break;
      case "ap_aging":
        if (apAgingReport) exportAPAgingCSV(apAgingReport, basis);
        break;
      case "schedule_c":
        if (scheduleCReport) exportScheduleCCSV(scheduleCReport, basis);
        break;
      case "tax_summary":
        if (entityTaxReport) exportEntityTaxCSV(entityTaxReport);
        break;
      case "trial_balance":
        window.open(getTrialBalanceExportUrl({ startDate, endDate, basis }), "_blank");
        break;
      case "general_ledger":
        exportGeneralLedgerCSV(glEntries, startDate, endDate, basis);
        break;
    }
  };

  const handleExportXLSX = () => {
    if (typeof downloadReportXLSX !== "function") return;
    const keyMap: Record<ReportTab, string> = {
      pl: "pl",
      balance_sheet: "balance-sheet",
      cash_flow: "cash-flow",
      vendor_spend: "vendor-spend",
      customer_income: "customer-income",
      ar_aging: "ar-aging",
      ap_aging: "ap-aging",
      schedule_c: "schedule-c",
      tax_summary: "tax-summary",
      sales_tax: "sales-tax",
      trial_balance: "trial-balance",
      general_ledger: "general-ledger",
    };
    const reportKey = keyMap[activeTab];
    if (!reportKey) return;
    downloadReportXLSX(reportKey, {
      startDate: startDate || undefined,
      endDate: endDate || undefined,
      asOf: asOfDate || undefined,
      basis,
      year: taxYear,
    });
  };

  const canExportCSV =
    (activeTab === "pl" && Boolean(plReport)) ||
    (activeTab === "balance_sheet" && Boolean(balanceSheetReport)) ||
    (activeTab === "cash_flow" && Boolean(cashFlowReport)) ||
    (activeTab === "vendor_spend" && Boolean(vendorSpendReport)) ||
    (activeTab === "ar_aging" && Boolean(arAgingReport)) ||
    (activeTab === "ap_aging" && Boolean(apAgingReport)) ||
    (activeTab === "schedule_c" && Boolean(scheduleCReport)) ||
    (activeTab === "tax_summary" && Boolean(entityTaxReport)) ||
    (activeTab === "trial_balance" && Boolean(trialBalanceReport)) ||
    (activeTab === "general_ledger" && glEntries.length > 0);

  const handlePrint = () => {
    const prevTitle = document.title;
    const activeTabLabel = REPORT_TABS.find((t) => t.id === activeTab)?.label || "Report";
    const safeCompany = (companyName || "Business").replace(/[^a-zA-Z0-9 _-]+/g, "").trim();
    document.title = `${safeCompany} - ${activeTabLabel} - ${basisMeta.badgeLabel}`;
    flushSync(() => {
      setIsPrinting(true);
    });
    window.print();
    setTimeout(() => {
      document.title = prevTitle;
    }, 300);
  };

  const handleEntityTypeChange = async (nextType: string) => {
    setEntityType(nextType);
    if (typeof updateSettings === "function") {
      try {
        await updateSettings("EntityType", nextType);
        await loadActiveReport();
      } catch {
        // Keep selected UI state even if offline/mocked
      }
    }
  };

  const handleTaxMethodChange = async (nextMethod: string) => {
    setTaxMethod(nextMethod);
    if (typeof updateSettings === "function") {
      try {
        await updateSettings("TaxAccountingMethod", nextMethod);
      } catch {
        // Ignore
      }
    }
  };

  const handleToggleScheduleCLine = (lineNumber: string) => {
    setExpandedScheduleCLines((prev) => {
      const next = new Set(prev);
      if (next.has(lineNumber)) next.delete(lineNumber);
      else next.add(lineNumber);
      return next;
    });
  };

  const handleTieOutCheckAction = (checkKey: string) => {
    setShowTieOutPanel(false);
    const k = checkKey.toUpperCase();
    if (k.includes("TRIAL") || k.includes("EQUATION")) {
      setActiveTab("trial_balance");
      return;
    }
    if (k.includes("AR")) {
      setActiveTab("ar_aging");
      return;
    }
    if (k.includes("AP")) {
      setActiveTab("ap_aging");
      return;
    }
    if (k.includes("SUSPENSE") || k.includes("UNCAT")) {
      if (onViewUncategorized) {
        onClose();
        onViewUncategorized();
      } else {
        setActiveTab("general_ledger");
      }
      return;
    }
    setActiveTab("balance_sheet");
  };

  if (!isOpen) return null;

  const tieOutIssueCount = (tieOutDiagnostics?.errorCount || 0) + (tieOutDiagnostics?.warningCount || 0);

  const drilldownColumns: DataTableColumn<DrilldownLineItem>[] = [
    {
      key: "entryDate",
      label: "Date",
      cellClassName: "font-mono text-xs text-zinc-400 whitespace-nowrap",
      render: (l) => formatDateMMDDYYYY(l.entryDate),
    },
    {
      key: "entryNumber",
      label: "JE #",
      cellClassName: "font-mono text-xs text-white whitespace-nowrap",
      render: (l) => l.entryNumber || `JE-${l.journalEntryId}`,
    },
    {
      key: "description",
      label: "Source / Counterparty / Memo",
      render: (l) => (
        <div className="min-w-0">
          <div className="text-xs font-medium text-white truncate max-w-[280px]">
            {l.vendorOrClient || l.memo || l.description}
          </div>
          <div className="text-[11px] text-zinc-500 truncate max-w-[320px]">
            {l.sourceType} {l.memo && l.vendorOrClient ? `· ${l.memo}` : ""}
          </div>
        </div>
      ),
    },
    {
      key: "debit",
      label: "Debit",
      align: "right",
      cellClassName: "font-mono text-xs text-emerald-400 tabular-nums",
      render: (l) => (l.debit > 0 ? formatCurrency(l.debit) : "—"),
    },
    {
      key: "credit",
      label: "Credit",
      align: "right",
      cellClassName: "font-mono text-xs text-sky-400 tabular-nums",
      render: (l) => (l.credit > 0 ? formatCurrency(l.credit) : "—"),
    },
    {
      key: "netEffect",
      label: "Net",
      align: "right",
      cellClassName: "font-mono text-xs font-bold text-white tabular-nums",
      render: (l) => formatCurrency(l.netEffect),
    },
  ];

  const headerTitleContent = (
    <div className="flex items-center gap-3">
      <div className="hidden sm:flex w-10 h-10 rounded-xl bg-emerald-500/10 border border-emerald-500/20 items-center justify-center shrink-0">
        <svg className="w-5 h-5 text-emerald-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path
            strokeLinecap="round"
            strokeLinejoin="round"
            strokeWidth={1.8}
            d="M9 17v-2m3 2v-4m3 4v-6m2 10H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z"
          />
        </svg>
      </div>
      <div className="min-w-0">
        <div className="text-sm sm:text-lg font-bold text-white tracking-tight">
          Financial Reports &amp; Tax Center
        </div>
        <p className="hidden sm:block text-xs text-zinc-400">
          GAAP Statements, Sub-Ledger Aging &amp; IRS Schedules
        </p>
      </div>
    </div>
  );

  const basisSwitchNode = (
    <div
      role="group"
      aria-label="Accounting Basis Mode"
      className="inline-flex rounded-lg border border-white/15 bg-black/50 p-0.5 shrink-0"
    >
      <button
        type="button"
        aria-pressed={basis === "ACCRUAL"}
        onClick={() => setBasis("ACCRUAL")}
        className={`px-2.5 sm:px-3 py-1 rounded-md text-xs font-bold transition-all cursor-pointer ${
          basis === "ACCRUAL"
            ? "bg-emerald-500/20 text-emerald-300 border border-emerald-500/40 shadow-sm"
            : "text-zinc-400 hover:text-white border border-transparent"
        }`}
      >
        Accrual
      </button>
      <button
        type="button"
        aria-pressed={basis === "CASH"}
        onClick={() => setBasis("CASH")}
        className={`px-2.5 sm:px-3 py-1 rounded-md text-xs font-bold transition-all cursor-pointer ${
          basis === "CASH"
            ? "bg-amber-500/20 text-amber-300 border border-amber-500/40 shadow-sm"
            : "text-zinc-400 hover:text-white border border-transparent"
        }`}
      >
        Cash
      </button>
    </div>
  );

  const modalBody = (
    <div className="space-y-3 sm:space-y-4">
      {/* Row 1: Single-Row Scrollable Report Tabs */}
      <div className="print:hidden border-b border-white/10 -mx-1 px-1">
        <div
          role="tablist"
          aria-label="Financial Report Categories"
          className="flex items-center gap-1 overflow-x-auto no-scrollbar pb-1"
        >
          {REPORT_TABS.map((tab) => {
            const isSelected = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                role="tab"
                type="button"
                aria-selected={isSelected}
                onClick={() => setActiveTab(tab.id)}
                className={`px-2.5 sm:px-3 py-1.5 sm:py-2 text-xs font-semibold whitespace-nowrap border-b-2 rounded-t-lg transition-colors cursor-pointer ${
                  isSelected
                    ? "border-emerald-400 text-white bg-white/[0.06]"
                    : "border-transparent text-zinc-400 hover:text-zinc-200 hover:bg-white/[0.03]"
                }`}
              >
                {tab.label}
              </button>
            );
          })}
        </div>
      </div>

      {/* Narrow/Mobile Compact Bar (<1024px) */}
      {isNarrow && (
        <div className="print:hidden bg-[#0a0c10] border border-white/10 rounded-xl p-2 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 flex-wrap">
            {basisSwitchNode}
            <button
              type="button"
              aria-expanded={narrowControlsOpen}
              onClick={() => setNarrowControlsOpen((v) => !v)}
              className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg border border-white/12 bg-white/[0.04] hover:bg-white/[0.08] text-xs font-medium text-zinc-200 cursor-pointer transition-colors"
            >
              <span className="truncate max-w-[165px] font-mono text-[11px]">{filterSummaryLabel}</span>
              {tieOutIssueCount > 0 && (
                <span className="w-1.5 h-1.5 rounded-full bg-amber-400 shrink-0" />
              )}
              <span className="text-[10px] text-zinc-400">{narrowControlsOpen ? "▲" : "▾"}</span>
            </button>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            <Button
              variant="secondary"
              size="sm"
              onClick={handleExportCSV}
              disabled={!canExportCSV}
            >
              Export CSV
            </Button>
            <Button variant="primary" size="sm" onClick={handlePrint}>
              Print / PDF
            </Button>
          </div>
        </div>
      )}

      {/* Row 2: Dedicated Accounting Basis & Export Control Bar (Full on Desktop, Collapsible on Narrow) */}
      {(!isNarrow || narrowControlsOpen) && (
        <div className="print:hidden bg-[#0a0c10] border border-white/10 rounded-xl p-3 flex flex-col lg:flex-row lg:items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-3">
            {!isNarrow && (
              <div className="flex items-center gap-2">
                <span className="text-[11px] font-bold uppercase tracking-wider text-zinc-400">
                  Accounting Basis
                </span>
                {basisSwitchNode}
              </div>
            )}

            {/* Explicit Active Report Mode Readout */}
            <div className="flex items-center gap-2 flex-wrap">
              <Badge
                variant={basisMeta.effectiveBasis === "CASH" ? "warning" : "info"}
                size="md"
              >
                Mode: {basisMeta.badgeLabel}
              </Badge>
              {basisMeta.divergenceWarning && (
                <span className="text-[11px] text-amber-300/90 max-w-md leading-snug">
                  {basisMeta.divergenceWarning}
                </span>
              )}
            </div>
          </div>

          {/* Report Export & Verification Actions */}
          <div className="flex items-center gap-2 flex-wrap shrink-0">
            {tieOutDiagnostics && (
              <Button
                variant={tieOutIssueCount > 0 ? "warning" : "secondary"}
                size="sm"
                onClick={() => setShowTieOutPanel((v) => !v)}
              >
                {tieOutDiagnostics.allHealthy
                  ? "Tie-Out: Healthy"
                  : `Tie-Out (${tieOutIssueCount})`}
              </Button>
            )}

            {(activeTab === "schedule_c" || activeTab === "tax_summary") && (
              <Button
                variant="warning"
                size="sm"
                onClick={() => {
                  window.open(
                    getTaxPackDownloadUrl({
                      year: taxYear,
                      startDate: `${taxYear}-01-01`,
                      endDate: `${taxYear}-12-31`,
                      basis: activeTab === "schedule_c" ? "CASH" : basis,
                    }),
                    "_blank"
                  );
                }}
              >
                1-Click CPA Tax Pack (.zip)
              </Button>
            )}

            {!isNarrow && (
              <>
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={handleExportCSV}
                  disabled={!canExportCSV}
                >
                  Export CSV
                </Button>

                <Button
                  variant="secondary"
                  size="sm"
                  onClick={handleExportXLSX}
                >
                  Export XLSX
                </Button>

                <Button variant="primary" size="sm" onClick={handlePrint}>
                  Print / PDF
                </Button>
              </>
            )}
          </div>
        </div>
      )}

      {/* Expandable Tie-Out Diagnostics Panel */}
      {showTieOutPanel && tieOutDiagnostics && (
        <div className="print:hidden bg-[#0a0c10] border border-white/15 rounded-xl p-3.5 space-y-2.5">
          <div className="flex items-center justify-between">
            <div>
              <h4 className="text-xs font-bold uppercase tracking-wider text-zinc-200">
                Accounting Tie-Out Diagnostics ({basis})
              </h4>
              <p className="text-[11px] text-zinc-400">
                Automated sub-ledger vs General Ledger integrity verification as of{" "}
                {formatDateMMDDYYYY(tieOutDiagnostics.asOfDate)}
              </p>
            </div>
            <button
              type="button"
              onClick={() => setShowTieOutPanel(false)}
              className="text-xs text-zinc-400 hover:text-white cursor-pointer"
            >
              Dismiss
            </button>
          </div>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-2">
            {(tieOutDiagnostics.checks || []).map((chk) => {
              const badgeLabel = chk.passed
                ? "OK"
                : chk.severity === "ERROR"
                ? "ERROR"
                : "WARN";
              return (
                <div
                  key={chk.key}
                  className={`rounded-lg border p-2.5 flex items-center justify-between gap-2 text-xs ${
                    !chk.passed && chk.severity === "ERROR"
                      ? "bg-rose-500/10 border-rose-500/30"
                      : !chk.passed
                      ? "bg-amber-500/10 border-amber-500/30"
                      : "bg-white/[0.02] border-white/10"
                  }`}
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <Badge
                        variant={
                          chk.passed
                            ? "success"
                            : chk.severity === "ERROR"
                            ? "danger"
                            : "warning"
                        }
                        size="sm"
                      >
                        {badgeLabel}
                      </Badge>
                      <span className="font-semibold text-white truncate">{chk.title}</span>
                    </div>
                    <p className="text-[11px] text-zinc-400 mt-1">{chk.description}</p>
                  </div>
                  {!chk.passed && (
                    <Button
                      variant="secondary"
                      size="sm"
                      onClick={() => handleTieOutCheckAction(chk.key)}
                    >
                      Fix →
                    </Button>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}

      {/* Row 3: Contextual Filters Bar */}
      {(!isNarrow || narrowControlsOpen) && (
      <div className="print:hidden bg-[#0a0c10] border border-white/10 rounded-xl p-3 space-y-2.5">
        {RANGE_TABS.has(activeTab) && (
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div className="flex flex-wrap items-center gap-1.5">
              {presetOptions.map((p) => {
                const isActive = startDate === p.start && endDate === p.end;
                return (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => handlePresetApply(p.id)}
                    title={p.rangeLabel}
                    className={`px-2.5 py-1 rounded-lg text-[11px] font-medium transition-colors cursor-pointer ${
                      isActive
                        ? "bg-emerald-500/20 text-emerald-300 border border-emerald-500/30"
                        : "bg-white/[0.04] text-zinc-400 hover:text-white border border-white/5"
                    }`}
                  >
                    {p.label}
                  </button>
                );
              })}
            </div>

            <div className="flex flex-wrap items-end gap-2 w-full sm:w-auto">
              <div className="w-full min-[380px]:w-36">
                <Input
                  label="Start Date"
                  type="date"
                  aria-label="Start Date"
                  value={startDate}
                  onChange={(e) => setStartDate(e.target.value)}
                  className="text-xs py-1 font-mono"
                />
              </div>

              <div className="w-full min-[380px]:w-36">
                <Input
                  label="End Date"
                  type="date"
                  aria-label="End Date"
                  value={endDate}
                  onChange={(e) => setEndDate(e.target.value)}
                  className="text-xs py-1 font-mono"
                />
              </div>

              {(activeTab === "pl" || activeTab === "cash_flow") && (
                <label className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-white/[0.03] border border-white/10 text-xs text-zinc-300 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={compareEnabled}
                    onChange={(e) => setCompareEnabled(e.target.checked)}
                    className="accent-emerald-500"
                  />
                  <span>Compare Period</span>
                </label>
              )}

              <Button
                variant="secondary"
                size="sm"
                onClick={() => {
                  loadActiveReport();
                  loadTieOut();
                }}
              >
                Update Report
              </Button>
            </div>
          </div>
        )}

        {RANGE_TABS.has(activeTab) && (activeTab === "pl" || activeTab === "cash_flow") && compareEnabled && (
          <div className="pt-2 border-t border-white/10 flex flex-wrap items-end gap-3">
            <span className="text-[11px] text-zinc-400">Prior Comparison Period:</span>
            <div className="w-full min-[380px]:w-36">
              <Input
                type="date"
                aria-label="Compare Start Date"
                value={compareStart}
                onChange={(e) => setCompareStart(e.target.value)}
                className="text-xs py-1 font-mono"
              />
            </div>
            <span className="text-zinc-500 text-xs pb-1.5">to</span>
            <div className="w-full min-[380px]:w-36">
              <Input
                type="date"
                aria-label="Compare End Date"
                value={compareEnd}
                onChange={(e) => setCompareEnd(e.target.value)}
                className="text-xs py-1 font-mono"
              />
            </div>
          </div>
        )}

        {POINT_IN_TIME_TABS.has(activeTab) && (
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div className="flex flex-wrap items-end gap-3 w-full sm:w-auto">
              <div className="w-full min-[380px]:w-36">
                <Input
                  label="As Of Date"
                  type="date"
                  aria-label="As Of Date"
                  value={asOfDate}
                  onChange={(e) => setAsOfDate(e.target.value)}
                  className="text-xs py-1 font-mono"
                />
              </div>

              {activeTab === "balance_sheet" && (
                <>
                  <label className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-white/[0.03] border border-white/10 text-xs text-zinc-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={compareEnabled}
                      onChange={(e) => setCompareEnabled(e.target.checked)}
                      className="accent-emerald-500"
                    />
                    <span>Compare Prior Date</span>
                  </label>
                  {compareEnabled && (
                    <div className="w-full min-[380px]:w-36">
                      <Input
                        label="Compare As Of"
                        type="date"
                        aria-label="Compare As Of Date"
                        value={compareAsOf}
                        onChange={(e) => setCompareAsOf(e.target.value)}
                        className="text-xs py-1 font-mono"
                      />
                    </div>
                  )}
                </>
              )}

              {activeTab === "ar_aging" && (
                <div className="w-full min-[380px]:w-40">
                  <Select
                    label="DSO Window"
                    value={String(dsoWindow)}
                    onChange={(e) => setDsoWindow(Number(e.target.value))}
                  >
                    <option value="30">Last 30 Days</option>
                    <option value="60">Last 60 Days</option>
                    <option value="90">Last 90 Days</option>
                    <option value="365">Last 365 Days</option>
                  </Select>
                </div>
              )}
            </div>

            <Button
              variant="secondary"
              size="sm"
              onClick={() => {
                loadActiveReport();
                loadTieOut();
              }}
            >
              Refresh Snapshot
            </Button>
          </div>
        )}

        {activeTab === "schedule_c" && (
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div className="flex flex-wrap items-end gap-3">
              <div className="w-full min-[380px]:w-32">
                <Select
                  label="Tax Year"
                  value={String(taxYear)}
                  onChange={(e) => setTaxYear(Number(e.target.value))}
                >
                  {taxYearOptions.map((yr) => (
                    <option key={yr} value={yr}>
                      {yr}
                    </option>
                  ))}
                </Select>
              </div>
              <span className="text-xs text-zinc-400 pb-1.5">
                IRS Form 1040 Schedule C (Cash Basis)
              </span>
            </div>

            <Button variant="secondary" size="sm" onClick={loadActiveReport}>
              Recompile {taxYear}
            </Button>
          </div>
        )}
      </div>
      )}

      {/* Error Alert */}
      {error && (
        <div
          role="alert"
          className="print:hidden rounded-xl border border-rose-500/35 bg-rose-500/10 p-3 flex items-center justify-between gap-2 text-xs text-rose-200"
        >
          <span>{error}</span>
          <Button variant="secondary" size="sm" onClick={loadActiveReport}>
            Retry
          </Button>
        </div>
      )}

      {/* Active Report Screen Tab */}
      <div className="print:hidden">
        {activeTab === "pl" && (
          <ProfitLossTab
            report={plReport}
            isLoading={isLoading}
            basis={basis}
            onInspectAccount={handleInspectAccount}
            onViewUncategorized={onViewUncategorized}
            onClose={onClose}
          />
        )}

        {activeTab === "balance_sheet" && (
          <BalanceSheetTab
            report={balanceSheetReport}
            isLoading={isLoading}
            basis={basis}
            onInspectAccount={handleInspectAccount}
            onOpenTrialBalance={() => setActiveTab("trial_balance")}
            onViewUncategorized={onViewUncategorized}
          />
        )}

        {activeTab === "cash_flow" && (
          <CashFlowTab
            report={cashFlowReport}
            isLoading={isLoading}
            basis={basis}
            onInspectAccount={handleInspectAccount}
            onOpenTrialBalance={() => setActiveTab("trial_balance")}
          />
        )}

        {activeTab === "vendor_spend" && (
          <VendorSpendTab
            report={vendorSpendReport}
            isLoading={isLoading}
            onRefresh={loadActiveReport}
            onViewUncategorized={onViewUncategorized}
            onClose={onClose}
          />
        )}

        {activeTab === "customer_income" && (
          <CustomerIncomeTab
            report={customerIncomeReport}
            isLoading={isLoading}
            basis={basis}
          />
        )}

        {activeTab === "ar_aging" && (
          <ARAgingTab
            report={arAgingReport}
            isLoading={isLoading}
            onOpenInvoiceDetail={(invoiceId) => handleInspectSource("INVOICE", invoiceId)}
          />
        )}

        {activeTab === "ap_aging" && (
          <APAgingTab
            report={apAgingReport}
            isLoading={isLoading}
            basis={basis}
            onInspectBill={(expenseId) => handleInspectSource("EXPENSE", expenseId)}
          />
        )}

        {activeTab === "schedule_c" && (
          <ScheduleCTab
            report={scheduleCReport}
            isLoading={isLoading}
            taxYear={taxYear}
            expandedLines={expandedScheduleCLines}
            onToggleLineExpand={handleToggleScheduleCLine}
            onInspectAccount={handleInspectAccount}
            onViewUncategorized={onViewUncategorized}
            onClose={onClose}
          />
        )}

        {activeTab === "tax_summary" && (
          <TaxSummaryTab
            report={entityTaxReport}
            isLoading={isLoading}
            taxYear={taxYear}
            taxYearOptions={taxYearOptions}
            entityType={entityType}
            taxMethod={taxMethod}
            onTaxYearChange={setTaxYear}
            onEntityTypeChange={handleEntityTypeChange}
            onTaxMethodChange={handleTaxMethodChange}
            onDownloadTaxPack={() => {
              window.open(
                getTaxPackDownloadUrl({
                  year: taxYear,
                  startDate: `${taxYear}-01-01`,
                  endDate: `${taxYear}-12-31`,
                  basis: taxMethod === "ACCRUAL" ? "ACCRUAL" : "CASH",
                }),
                "_blank"
              );
            }}
            onInspectAccount={handleInspectAccount}
            onOpenBalanceSheet={() => setActiveTab("balance_sheet")}
          />
        )}

        {activeTab === "sales_tax" && (
          <SalesTaxTab
            report={salesTaxReport}
            isLoading={isLoading}
            basis={basis}
          />
        )}

        {activeTab === "trial_balance" && (
          <TrialBalanceTab
            report={trialBalanceReport}
            isLoading={isLoading}
            typeFilter={tbTypeFilter}
            onTypeFilterChange={setTbTypeFilter}
            onInspectAccount={handleInspectAccount}
            onViewUncategorized={onViewUncategorized}
            onClose={onClose}
          />
        )}

        {activeTab === "general_ledger" && (
          <GeneralLedgerTab
            entries={glEntries}
            isLoading={isLoading}
            basis={basis}
            onInspectAccount={handleInspectAccount}
            onInspectSource={handleInspectSource}
            onViewUncategorized={onViewUncategorized}
            onRefresh={() => {
              void loadActiveReport();
            }}
            onClose={onClose}
          />
        )}
      </div>

      {/* Dedicated Print / Save-as-PDF Document Layer */}
      {isOpen && isPrinting && (
        <ReportPrintDocument
          activeTab={activeTab}
          basis={basis}
          taxMethod={entityTaxReport?.taxAccountingMethod || taxMethod}
          companyName={companyName}
          companyIcon={companyIcon}
          companyEmail={companyEmail}
          companyPhone={companyPhone}
          companyAddress={companyAddress}
          startDate={startDate}
          endDate={endDate}
          asOfDate={asOfDate}
          dsoWindow={dsoWindow}
          taxYear={taxYear}
          tbTypeFilter={tbTypeFilter}
          plReport={plReport}
          balanceSheetReport={balanceSheetReport}
          cashFlowReport={cashFlowReport}
          vendorSpendReport={vendorSpendReport}
          arAgingReport={arAgingReport}
          apAgingReport={apAgingReport}
          scheduleCReport={scheduleCReport}
          entityTaxReport={entityTaxReport}
          trialBalanceReport={trialBalanceReport}
          glEntries={glEntries}
        />
      )}

      {/* GL Account Drilldown Modal */}
      {(drilldown || isDrilldownLoading) && (
        <Modal
          isOpen={true}
          onClose={() => setDrilldown(null)}
          maxWidth="4xl"
          title={
            drilldown
              ? `${drilldown.account.code} · ${drilldown.account.name} (${drilldown.basis})`
              : "Loading GL Account Drilldown..."
          }
        >
          {isDrilldownLoading || !drilldown ? (
            <div className="py-10 text-center text-xs text-zinc-400">
              Loading posted General Ledger entries...
            </div>
          ) : (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-white/10 bg-[#0a0c10] p-3 text-xs">
                <div className="flex items-center gap-2">
                  <Badge variant="info" size="sm">
                    {drilldown.basis}
                  </Badge>
                  <span className="text-zinc-400">
                    {drilldown.startDate ? formatDateMMDDYYYY(drilldown.startDate) : "Inception"} –{" "}
                    {drilldown.endDate ? formatDateMMDDYYYY(drilldown.endDate) : "Present"}
                  </span>
                </div>
                <span className="font-mono font-bold text-white">
                  Net Account Movement: {formatCurrency(drilldown.totalNet)}
                </span>
              </div>

              <div className="rounded-xl border border-white/10 bg-[#0a0c10] overflow-hidden">
                <DataTable
                  columns={drilldownColumns}
                  data={drilldown.lines || []}
                  rowKey={(l) => `${l.journalEntryId}-${l.journalLineId}`}
                  onRowClick={(l) => {
                    if (l.sourceId && l.sourceType) {
                      handleInspectSource(l.sourceType, l.sourceId);
                    }
                  }}
                  rowTitle={(l) =>
                    l.sourceId
                      ? `Open ${l.sourceType.toLowerCase()} #${l.sourceId}`
                      : `Entry ${l.entryNumber || l.journalEntryId}`
                  }
                  emptyState="No GL lines matched this account for the active period and basis."
                />
              </div>
            </div>
          )}
        </Modal>
      )}

      {/* Embedded Detail Drawer for inspecting Bills / Receipts / Transactions / Invoices directly */}
      {drawerTarget && (
        <DetailDrawer
          type={drawerTarget.type}
          id={drawerTarget.id}
          onClose={() => {
            setDrawerTarget(null);
            loadActiveReport();
            loadTieOut();
          }}
          onCreateRule={onCreateRule}
        />
      )}
    </div>
  );

  const modalElement = (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      inline={inline}
      maxWidth="6xl"
      title={headerTitleContent}
      headerClassName="print:hidden"
    >
      {modalBody}
    </Modal>
  );

  if (inline) {
    return (
      <div className="bg-[#0d1016]/90 border border-white/10 rounded-2xl p-3 sm:p-4 lg:p-5 print:bg-white print:border-none print:p-0 print:rounded-none">
        {modalElement}
      </div>
    );
  }

  return modalElement;
}
