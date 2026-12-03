import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  getChartAccounts,
  getDemoStatus,
  getReviewQueueCounts,
  getSettings,
  removeDemoData,
  resetDemoData,
  seedDemoData,
  uploadFile,
} from "../services/api";
import type { ChartAccount, Expense, Invoice } from "../types/models";
import { useLiveEvent } from "../utils/useLiveSync";
import { useAIStatus } from "../utils/useAIStatus";
import { useViewportTier } from "../utils/useViewportTier";
import { applyAppearanceToDocument } from "../utils/theme";
import { addDaysToISODate, formatDateMMDDYYYY } from "../utils/dateUtils";
import { useConfirm } from "../components/ui/confirmContext";
import { Button } from "../components/ui/Button";
import { LoadingSpinner } from "../components/ui/LoadingSpinner";
import type { ReviewRow } from "../components/review/reviewHelpers";

import LedgerGrid from "../components/LedgerGrid";
import AuditLogsView from "../components/AuditLogsView";
import DetailDrawer from "../components/DetailDrawer";
import UploadModal from "../components/UploadModal";
import AppSettingsModal from "../components/AppSettingsModal";
import InvoicingModal from "../components/InvoicingModal";
import BillPaymentModal from "../components/BillPaymentModal";
import VendorsCustomersModal from "../components/VendorsCustomersModal";
import ReportsModal, { type ReportTab } from "../components/ReportsModal";
import AccountManager from "../components/AccountManager";
import BankRulesTab from "../components/BankRulesTab";
import { DocumentVaultView } from "../components/DocumentVaultView";
import PeriodLockTab from "../components/PeriodLockTab";
import StatementReconcileModal from "../components/StatementReconcileModal";
import AccrualHubModal, { type AccrualPrefillExpense } from "../components/AccrualHubModal";
import { JournalEntriesTab } from "../components/JournalEntriesTab";
import { RecurringTemplatesTab } from "../components/RecurringTemplatesTab";
import { TaxRatesTab } from "../components/TaxRatesTab";
import MigrationImportWizardModal from "../components/MigrationImportWizardModal";

import { EventOverviewSection } from "../components/workspace/EventOverviewSection";
import { EventReviewQueueSection } from "../components/workspace/EventReviewQueueSection";
import { EventExportHubModal } from "../components/workspace/EventExportHubModal";
import { EventCreateModal, type CreateRecordType } from "../components/workspace/EventCreateModal";
import { EventCommandCenter } from "../components/workspace/EventCommandCenter";
import {
  RealAccountPickerPopover,
  RealDatePresetPopover,
} from "../components/workspace/EventDateAndAccountFilters";

type NavSection = "home" | "ledger" | "ar_ap" | "documents" | "reports" | "accounting" | "audit_logs" | "settings";
type ArApSubTab = "invoices" | "bills" | "directory";
type AccountingSubTab = "coa" | "journals" | "accruals" | "recurring" | "tax_rates" | "rules" | "period_lock";

export default function WorkspacePage() {
  const { confirm, alert } = useConfirm();
  const { aiStatus, refreshAIStatus } = useAIStatus();

  /* ── Shared Bookkeeping State (Parity with LedgerPage) ────────────────── */
  const [accounts, setAccounts] = useState<ChartAccount[]>([]);
  const [settings, setSettings] = useState<Record<string, string>>({});
  const [startDate, setStartDate] = useState<string>("");
  const [endDate, setEndDate] = useState<string>("");
  const [activeAccountId, setActiveAccountId] = useState<number | null>(null);
  const [basis, setBasis] = useState<"ACCRUAL" | "CASH">("ACCRUAL");

  const [isAccountsLoading, setIsAccountsLoading] = useState(true);
  const [pendingCount, setPendingCount] = useState(0);
  const [excludedCount, setExcludedCount] = useState(0);
  const [warningsIgnoredCount, setWarningsIgnoredCount] = useState(0);
  const [deletedCount, setDeletedCount] = useState(0);
  const [pendingRows, setPendingRows] = useState<ReviewRow[]>([]);
  const [refreshTrigger, setRefreshTrigger] = useState(0);

  const [viewUnlinkedTrigger, setViewUnlinkedTrigger] = useState(0);
  const [viewUncategorizedTrigger, setViewUncategorizedTrigger] = useState(0);

  const hasInitializedOpenBooksRef = useRef(false);
  const hasInitializedBasisRef = useRef(false);
  const prevClosedDateRef = useRef<string>("");

  /* ── Shell & Section Navigation ───────────────────────────────────────── */
  const { isMobile, isNarrow } = useViewportTier();
  const [activeNav, setActiveNav] = useState<NavSection>("home");
  const [sidebarCollapsed, setSidebarCollapsed] = useState(() =>
    typeof window !== "undefined" ? window.innerWidth < 1024 : false
  );
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const desktopCollapsedRef = useRef(false);
  const prevNarrowRef = useRef(isNarrow);
  const [arApTab, setArApTab] = useState<ArApSubTab>("invoices");
  const [accountingTab, setAccountingTab] = useState<AccountingSubTab>("coa");
  const [coaCreateTrigger, setCoaCreateTrigger] = useState(0);
  const [adjustingDraft, setAdjustingDraft] = useState<{ memo: string; date?: string } | null>(null);
  const [activeReportTab, setActiveReportTab] = useState<ReportTab>("pl");
  const [reportTabKey, setReportTabKey] = useState(0);

  /* ── Deep-Link State (Invoices & Rules) ───────────────────────────────── */
  const [arDeepLinkInvoiceId, setArDeepLinkInvoiceId] = useState<number | undefined>(undefined);
  const [arDeepLinkMode, setArDeepLinkMode] = useState<"inspect" | "edit" | "print">("inspect");
  const [initialRuleData, setInitialRuleData] = useState<{
    name?: string;
    descriptionKeyword?: string;
    categoryAccountId?: number | null;
  } | null>(null);

  /* ── Real DetailDrawer + Review Queue Stepping ────────────────────────── */
  const [drawerConfig, setDrawerConfig] = useState<{
    type: "transaction" | "receipt" | "invoice" | null;
    id: number | null;
  }>({ type: null, id: null });
  const [queueWalkList, setQueueWalkList] = useState<ReviewRow[]>([]);

  /* ── On-Demand Daily Modals & Menus ───────────────────────────────────── */
  const [cmdOpen, setCmdOpen] = useState(false);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const [createMenuOpen, setCreateMenuOpen] = useState(false);
  const [createModalType, setCreateModalType] = useState<CreateRecordType | null>(null);
  const [reconcileModalOpen, setReconcileModalOpen] = useState(false);
  const [reconcileAccountId, setReconcileAccountId] = useState<number | null>(null);
  const [importWizardOpen, setImportWizardOpen] = useState(false);
  const [accrualInitialTab, setAccrualInitialTab] = useState<"accruals" | "assets" | "loans">("accruals");
  const [accrualPrefillExpense, setAccrualPrefillExpense] = useState<AccrualPrefillExpense | null>(null);

  /* ── Demo Sandbox Controls (Full Parity with Header.tsx) ──────────────── */
  const [demoMenuOpen, setDemoMenuOpen] = useState(false);
  const [demoMenuStyle, setDemoMenuStyle] = useState<React.CSSProperties>({});
  const [demoActive, setDemoActive] = useState(false);
  const [demoBusyAction, setDemoBusyAction] = useState<"seed" | "reset" | "remove" | null>(null);

  /* ── Global Window Drop & Toast State ─────────────────────────────────── */
  const [windowDragActive, setWindowDragActive] = useState(false);
  const [isWindowUploading, setIsWindowUploading] = useState(false);
  const [toast, setToast] = useState<{ id: number; message: string } | null>(null);

  const createMenuRef = useRef<HTMLDivElement>(null);
  const demoMenuRef = useRef<HTMLDivElement>(null);
  const demoPopoverRef = useRef<HTMLDivElement>(null);
  const dragDepthRef = useRef(0);
  const lastGPressRef = useRef(0);

  /* ── Reactive Viewport Sync for Sidebar ───────────────────────────────── */
  useEffect(() => {
    const wasNarrow = prevNarrowRef.current;
    prevNarrowRef.current = isNarrow;
    if (!wasNarrow && isNarrow) {
      desktopCollapsedRef.current = sidebarCollapsed;
      setSidebarCollapsed(true);
    } else if (wasNarrow && !isNarrow) {
      setSidebarCollapsed(desktopCollapsedRef.current);
      setMobileMenuOpen(false);
    }
  }, [isNarrow, sidebarCollapsed]);

  useEffect(() => {
    if (!isMobile) {
      setMobileMenuOpen(false);
    }
  }, [isMobile]);

  const toggleSidebar = useCallback(() => {
    setSidebarCollapsed((prev) => {
      const next = !prev;
      if (!isNarrow) {
        desktopCollapsedRef.current = next;
      }
      return next;
    });
  }, [isNarrow]);

  const navigateToSection = useCallback(
    (section: NavSection) => {
      setActiveNav(section);
      if (isMobile) {
        setMobileMenuOpen(false);
      } else if (isNarrow) {
        setSidebarCollapsed(true);
      }
    },
    [isMobile, isNarrow]
  );

  useEffect(() => {
    if (!demoMenuOpen) return;
    const updateDemoPos = () => {
      const rect = demoMenuRef.current?.getBoundingClientRect();
      if (!rect) return;
      const panelW = Math.min(240, window.innerWidth - 16);
      const preferredLeft = rect.right + 8;
      const fitsRight = preferredLeft + panelW <= window.innerWidth - 8;
      const left = fitsRight
        ? preferredLeft
        : Math.max(8, Math.min(rect.left, window.innerWidth - panelW - 8));
      const bottom = Math.max(8, window.innerHeight - rect.bottom);
      setDemoMenuStyle({
        position: "fixed",
        left,
        bottom,
        width: panelW,
        zIndex: 120,
      });
    };
    updateDemoPos();
    window.addEventListener("resize", updateDemoPos);
    return () => window.removeEventListener("resize", updateDemoPos);
  }, [demoMenuOpen]);

  const showToast = useCallback((message: string) => {
    const id = Date.now();
    setToast({ id, message });
    window.setTimeout(() => {
      setToast((prev) => (prev?.id === id ? null : prev));
    }, 3600);
  }, []);

  /* ── Core Data Loaders ────────────────────────────────────────────────── */
  const fetchQueueCounts = useCallback(async () => {
    try {
      const counts = await getReviewQueueCounts();
      setPendingCount(counts.pending);
      setExcludedCount(counts.excluded);
      setWarningsIgnoredCount(counts.warningsIgnored);
      setDeletedCount(counts.deleted);
    } catch (err) {
      console.error("Failed to load queue counts:", err);
    }
  }, []);

  const fetchAccounts = useCallback(async (showSpinner = false) => {
    if (showSpinner) setIsAccountsLoading(true);
    try {
      const data = await getChartAccounts();
      setAccounts(data || []);
    } catch (err) {
      console.error("Failed to load accounts:", err);
    } finally {
      setIsAccountsLoading(false);
    }
  }, []);

  const fetchSettings = useCallback(async () => {
    try {
      const data = await getSettings();
      setSettings(data || {});
      const defaultBasis = data?.["DefaultAccountingBasis"];
      if (!hasInitializedBasisRef.current && (defaultBasis === "CASH" || defaultBasis === "ACCRUAL")) {
        hasInitializedBasisRef.current = true;
        setBasis(defaultBasis);
      }
      const closedDate = data?.["BooksClosedDate"] || "";
      const prevClosedDate = prevClosedDateRef.current;
      prevClosedDateRef.current = closedDate;

      if (!hasInitializedOpenBooksRef.current && closedDate) {
        hasInitializedOpenBooksRef.current = true;
        setStartDate(addDaysToISODate(closedDate, 1));
        setEndDate("");
      } else if (prevClosedDate !== closedDate) {
        if (closedDate) {
          hasInitializedOpenBooksRef.current = true;
          setStartDate(addDaysToISODate(closedDate, 1));
          setEndDate("");
        } else {
          hasInitializedOpenBooksRef.current = false;
          setStartDate("");
          setEndDate("");
        }
      }
    } catch (err) {
      console.error("Failed to load settings:", err);
    }
  }, []);

  const fetchDemoStatus = useCallback(async () => {
    try {
      const status = await getDemoStatus();
      setDemoActive(Boolean(status?.active));
    } catch {
      // Non-critical check
    }
  }, []);

  const refreshAllData = useCallback(async () => {
    await Promise.all([
      fetchAccounts(false),
      fetchSettings(),
      fetchQueueCounts(),
      fetchDemoStatus(),
    ]);
    setRefreshTrigger((n) => n + 1);
  }, [fetchAccounts, fetchSettings, fetchQueueCounts, fetchDemoStatus]);

  useEffect(() => {
    let active = true;
    void Promise.resolve().then(() => {
      if (!active) return;
      void fetchAccounts(false);
      void fetchSettings();
      void fetchQueueCounts();
      void fetchDemoStatus();
    });
    return () => {
      active = false;
    };
  }, [fetchAccounts, fetchSettings, fetchQueueCounts, fetchDemoStatus]);

  /* ── Real-Time SSE Live Sync ──────────────────────────────────────────── */
  useLiveEvent(["QUEUE_UPDATED", "RECONCILIATION_UPDATED"], () => {
    void fetchQueueCounts();
  });
  useLiveEvent(["ACCOUNTS_UPDATED", "TRANSACTIONS_UPDATED", "EXPENSES_UPDATED", "INVOICES_UPDATED", "RULES_UPDATED", "SNAPSHOT_RESTORED"], () => {
    void fetchAccounts(false);
    void fetchQueueCounts();
    void fetchDemoStatus();
    if (typeof window !== "undefined") {
      setRefreshTrigger((n) => n + 1);
    }
  });
  useLiveEvent("SETTINGS_UPDATED", () => {
    void fetchSettings();
  });

  /* ── Popover Click-Outside Listeners ──────────────────────────────────── */
  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (createMenuRef.current && !createMenuRef.current.contains(target)) {
        setCreateMenuOpen(false);
      }
      if (
        demoMenuRef.current &&
        !demoMenuRef.current.contains(target) &&
        (!demoPopoverRef.current || !demoPopoverRef.current.contains(target))
      ) {
        setDemoMenuOpen(false);
      }
    };
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, []);

  /* ── Global Keyboard Shortcuts (⌘K, U, N, E, [, G+H/L/I/R/A) ─────────── */
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setCmdOpen((v) => !v);
        return;
      }

      const target = e.target as HTMLElement | null;
      const tag = target?.tagName || "";
      if (["INPUT", "TEXTAREA", "SELECT"].includes(tag) || target?.isContentEditable) {
        return;
      }
      if (
        cmdOpen ||
        uploadOpen ||
        exportOpen ||
        createModalType ||
        reconcileModalOpen ||
        importWizardOpen ||
        drawerConfig.type
      ) {
        if (e.key === "Escape") {
          setCreateMenuOpen(false);
          setDemoMenuOpen(false);
        }
        return;
      }

      const key = e.key.toLowerCase();
      const now = Date.now();
      if (now - lastGPressRef.current < 800) {
        if (key === "h") {
          e.preventDefault();
          setActiveNav("home");
          lastGPressRef.current = 0;
          return;
        }
        if (key === "l") {
          e.preventDefault();
          setActiveNav("ledger");
          lastGPressRef.current = 0;
          return;
        }
        if (key === "i") {
          e.preventDefault();
          setActiveNav("ar_ap");
          lastGPressRef.current = 0;
          return;
        }
        if (key === "r") {
          e.preventDefault();
          setActiveNav("reports");
          lastGPressRef.current = 0;
          return;
        }
        if (key === "a") {
          e.preventDefault();
          setActiveNav("accounting");
          lastGPressRef.current = 0;
          return;
        }
        if (key === "u") {
          e.preventDefault();
          setActiveNav("audit_logs");
          lastGPressRef.current = 0;
          return;
        }
        if (key === "d") {
          e.preventDefault();
          setActiveNav("documents");
          lastGPressRef.current = 0;
          return;
        }
      }

      if (key === "g") {
        lastGPressRef.current = now;
      } else if (key === "[") {
        e.preventDefault();
        if (isMobile) setMobileMenuOpen((v) => !v);
        else toggleSidebar();
      } else if (key === "u") {
        e.preventDefault();
        setUploadOpen(true);
      } else if (key === "e") {
        e.preventDefault();
        setExportOpen(true);
      } else if (key === "n") {
        e.preventDefault();
        setCreateModalType("expense");
      } else if (key === "escape") {
        setCreateMenuOpen(false);
        setDemoMenuOpen(false);
        setMobileMenuOpen(false);
        if (isNarrow && !isMobile) setSidebarCollapsed(true);
      }
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [cmdOpen, uploadOpen, exportOpen, createModalType, importWizardOpen, reconcileModalOpen, drawerConfig.type, isMobile, isNarrow, toggleSidebar]);

  /* ── Demo Sandbox Handlers (Exact Parity with Header.tsx) ─────────────── */
  const handleSeedDemo = async () => {
    setDemoBusyAction("seed");
    try {
      const res = await seedDemoData();
      setDemoActive(Boolean(res?.demo?.active ?? true));
      await refreshAllData();
      showToast("Demo dataset seeded");
      setDemoMenuOpen(false);
    } catch (err) {
      await alert({
        title: "Demo Seed Failed",
        message: err instanceof Error ? err.message : "Failed to seed demo data",
        variant: "danger",
      });
    } finally {
      setDemoBusyAction(null);
    }
  };

  const handleResetDemo = async () => {
    const ok = await confirm({
      title: "Reset Demo Data?",
      message:
        "All seeded demo statements, transactions, synthetic receipts, and demo invoices will be reset to their clean starting state. Any non-demo records you imported or entered yourself remain untouched.",
      confirmText: "Reset Demo Data",
      variant: "primary",
    });
    if (!ok) return;
    setDemoBusyAction("reset");
    try {
      const res = await resetDemoData();
      setDemoActive(Boolean(res?.demo?.active ?? true));
      await refreshAllData();
      showToast("Demo dataset reset");
      setDemoMenuOpen(false);
    } catch (err) {
      await alert({
        title: "Demo Reset Failed",
        message: err instanceof Error ? err.message : "Failed to reset demo data",
        variant: "danger",
      });
    } finally {
      setDemoBusyAction(null);
    }
  };

  const handleRemoveDemo = async () => {
    const ok = await confirm({
      title: "Remove Demo Data?",
      message:
        "This removes all demo statements, transactions, synthetic receipt PNGs, and demo invoices. Any real bank imports, receipts, or invoices you created separately are kept safe.",
      confirmText: "Remove Demo Data",
      variant: "danger",
    });
    if (!ok) return;
    setDemoBusyAction("remove");
    try {
      const res = await removeDemoData();
      setDemoActive(Boolean(res?.demo?.active ?? false));
      await refreshAllData();
      showToast("Demo dataset removed");
      setDemoMenuOpen(false);
    } catch (err) {
      await alert({
        title: "Demo Removal Failed",
        message: err instanceof Error ? err.message : "Failed to remove demo data",
        variant: "danger",
      });
    } finally {
      setDemoBusyAction(null);
    }
  };

  /* ── Global Window Drag-and-Drop Real Upload Handler ──────────────────── */
  const handleWindowDragEnter = (e: React.DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer.types.includes("Files") || uploadOpen) return;
    e.preventDefault();
    dragDepthRef.current += 1;
    setWindowDragActive(true);
  };

  const handleWindowDragOver = (e: React.DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer.types.includes("Files") || uploadOpen) return;
    e.preventDefault();
  };

  const handleWindowDragLeave = (e: React.DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer.types.includes("Files") || uploadOpen) return;
    e.preventDefault();
    dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
    if (dragDepthRef.current === 0) setWindowDragActive(false);
  };

  const handleWindowDrop = async (e: React.DragEvent<HTMLDivElement>) => {
    if (uploadOpen) return;
    e.preventDefault();
    dragDepthRef.current = 0;
    setWindowDragActive(false);

    if (!e.dataTransfer.files || e.dataTransfer.files.length === 0) return;
    const rawFiles = Array.from(e.dataTransfer.files);
    const candidateFiles =
      rawFiles.length > 1
        ? rawFiles.filter((f) => !f.name.startsWith(".") && f.name.includes("."))
        : rawFiles;
    const uploadList = candidateFiles.length > 0 ? candidateFiles : rawFiles;

    setIsWindowUploading(true);
    let successCount = 0;
    let queuedCount = 0;
    let totalImported = 0;
    let totalSkipped = 0;
    const errors: string[] = [];

    try {
      for (const file of uploadList) {
        try {
          const res = await uploadFile(file);
          successCount++;
          if (res?.queued) queuedCount++;
          if (typeof res?.imported === "number" || typeof res?.skippedDuplicates === "number") {
            totalImported += res?.imported ?? 0;
            totalSkipped += res?.skippedDuplicates ?? 0;
          }
        } catch (err) {
          errors.push(`${file.name}: ${err instanceof Error ? err.message : "Upload failed"}`);
        }
      }
      if (successCount > 0) {
        await refreshAIStatus();
        await refreshAllData();
        const importCounts =
          totalImported > 0 || totalSkipped > 0
            ? ` — imported ${totalImported} transaction(s)${
                totalSkipped > 0 ? ` (${totalSkipped} duplicate(s) skipped)` : ""
              }`
            : "";
        showToast(
          queuedCount > 0
            ? `Uploaded ${successCount} file(s) (${queuedCount} queued for Local AI)${importCounts}`
            : importCounts
              ? `Uploaded ${successCount} file(s)${importCounts}`
              : `Uploaded ${successCount} file(s) — processing now`
        );
      }
      if (errors.length > 0) {
        await alert({
          title: "Some Files Failed to Upload",
          message: errors.join("\n"),
          variant: "danger",
        });
      }
    } finally {
      setIsWindowUploading(false);
    }
  };

  /* ── Deep-Link & Rule Helpers ─────────────────────────────────────────── */
  const handleCreateRuleFromAnywhere = useCallback(
    (data: {
      name: string;
      descriptionKeyword: string;
      categoryAccountId?: number | null;
      ruleScope?: "BANK_FEED" | "TRANSACTION_EXPENSE" | "EXPENSE_LINE_ITEM";
      normalizedItemName?: string;
      vendorFilter?: string;
      ofxAccountId?: string;
    }) => {
      setInitialRuleData(data);
      setActiveNav("accounting");
      setAccountingTab("rules");
    },
    []
  );

  const handleOpenInvoiceDeepLink = useCallback(
    (inv: Invoice, mode: "inspect" | "edit" | "print") => {
      setArDeepLinkInvoiceId(inv.id);
      setArDeepLinkMode(mode);
      setActiveNav("ar_ap");
      setArApTab("invoices");
    },
    []
  );

  const handleViewUnlinkedByDate = useCallback((date: string) => {
    setStartDate("");
    setEndDate(date);
    setActiveNav("ledger");
    setViewUnlinkedTrigger((v) => v + 1);
  }, []);

  const handleViewUncategorized = useCallback(() => {
    setActiveNav("ledger");
    setViewUncategorizedTrigger((v) => v + 1);
  }, []);

  /* ── Queue Stepping with Real DetailDrawer ────────────────────────────── */
  const openReviewRowInDrawer = useCallback((row: ReviewRow, visibleList: ReviewRow[]) => {
    setQueueWalkList(visibleList);
    setDrawerConfig({
      type: row.type === "expense" ? "receipt" : row.type,
      id: row.id,
    });
  }, []);

  const currentWalkIndex = useMemo(() => {
    if (!drawerConfig.type || drawerConfig.id === null || queueWalkList.length === 0) return -1;
    const matchType = drawerConfig.type === "receipt" ? "expense" : drawerConfig.type;
    return queueWalkList.findIndex((r) => r.type === matchType && r.id === drawerConfig.id);
  }, [drawerConfig, queueWalkList]);

  const stepQueueDrawer = (delta: -1 | 1) => {
    if (queueWalkList.length < 2 || currentWalkIndex < 0) return;
    const nextIdx = (currentWalkIndex + delta + queueWalkList.length) % queueWalkList.length;
    const target = queueWalkList[nextIdx];
    setDrawerConfig({
      type: target.type === "expense" ? "receipt" : target.type,
      id: target.id,
    });
  };

  const openReconcileForAccount = useCallback((accountId: number | null) => {
    setReconcileAccountId(accountId);
    setReconcileModalOpen(true);
  }, []);

  const openAccrualPrefill = useCallback((exp: Expense, targetTab: "accruals" | "assets") => {
    setDrawerConfig({ type: null, id: null });
    setQueueWalkList([]);
    setAccrualInitialTab(targetTab);
    setAccrualPrefillExpense({
      id: exp.id,
      vendor: exp.vendor || "",
      description: exp.description || "",
      amount: exp.amount || 0,
      date: exp.timestamp || "",
    });
    setActiveNav("accounting");
    setAccountingTab("accruals");
  }, []);

  /* ── Command Center Dispatcher ────────────────────────────────────────── */
  const handleRunCommand = (cmdId: string) => {
    if (cmdId === "action:upload") setUploadOpen(true);
    else if (cmdId === "action:export") setExportOpen(true);
    else if (cmdId === "action:reconcile") openReconcileForAccount(activeAccountId);
    else if (cmdId === "action:import") setImportWizardOpen(true);
    else if (cmdId === "action:toggle-sidebar") {
      if (isMobile) setMobileMenuOpen((v) => !v);
      else toggleSidebar();
    } else if (cmdId === "action:settings") {
      setActiveNav("settings");
    } else if (cmdId.startsWith("create:")) {
      setCreateModalType(cmdId.replace("create:", "") as CreateRecordType);
    } else if (cmdId === "nav:home") setActiveNav("home");
    else if (cmdId === "nav:ledger") setActiveNav("ledger");
    else if (cmdId === "nav:reports") setActiveNav("reports");
    else if (cmdId === "nav:documents") setActiveNav("documents");
    else if (cmdId === "nav:audit_logs") setActiveNav("audit_logs");
    else if (cmdId.startsWith("nav:ar_ap:")) {
      setActiveNav("ar_ap");
      setArApTab(cmdId.replace("nav:ar_ap:", "") as ArApSubTab);
    } else if (cmdId.startsWith("nav:accounting:")) {
      setActiveNav("accounting");
      setAccountingTab(cmdId.replace("nav:accounting:", "") as AccountingSubTab);
    } else if (cmdId.startsWith("account:")) {
      const id = Number(cmdId.replace("account:", ""));
      if (!Number.isNaN(id)) setActiveAccountId(id);
    } else if (cmdId.startsWith("inspect:")) {
      const [, rawType, rawId] = cmdId.split(":");
      const idNum = Number(rawId);
      if (!Number.isNaN(idNum)) {
        setQueueWalkList(pendingRows);
        setDrawerConfig({
          type: rawType === "expense" ? "receipt" : (rawType as "transaction" | "invoice"),
          id: idNum,
        });
      }
    } else if (cmdId === "demo:seed") void handleSeedDemo();
    else if (cmdId === "demo:reset") void handleResetDemo();
    else if (cmdId === "demo:remove") void handleRemoveDemo();
  };

  /* ── Tax-Season Closing Reminder (Parity with Header.tsx) ─────────────── */
  const currentYear = new Date().getFullYear();
  const booksClosedDateStr = settings["BooksClosedDate"] || "";
  const isTaxWarning = useMemo(() => {
    if (!settings || Object.keys(settings).length === 0) return false;
    const now = new Date();
    if (now.getMonth() < 1) return false;
    if (!booksClosedDateStr) return true;
    const closedDate = new Date(booksClosedDateStr);
    const lastYearEnd = new Date(currentYear - 1, 11, 31);
    return closedDate < lastYearEnd;
  }, [settings, booksClosedDateStr, currentYear]);

  const companyName = settings["CompanyName"] || "Unnamed Company";
  const companyIcon = settings["CompanyIcon"] || "";
  const companyEmail = settings["CompanyEmail"] || "";
  const companyPhone = settings["CompanyPhone"] || "";
  const companyAddress = settings["CompanyAddress"] || "";

  useEffect(() => {
    applyAppearanceToDocument(settings);
  }, [settings]);
  const extractingCount = aiStatus?.extracting ?? 0;
  const queuedCount = aiStatus?.queued ?? 0;
  const aiDownloading = aiStatus?.phase === "downloading";

  /* ── 5 Clean Sidebar Destinations ─────────────────────────────────────── */
  const navItems: {
    id: NavSection;
    label: string;
    shortcut: string;
    badge?: number;
    icon: React.ReactNode;
  }[] = [
    {
      id: "home",
      label: "Home",
      shortcut: "G H",
      badge: pendingCount,
      icon: (
        <svg className="w-[18px] h-[18px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M3 10.5L12 3l9 7.5M5.25 9.75V19.5A1.5 1.5 0 006.75 21h10.5a1.5 1.5 0 001.5-1.5V9.75" />
        </svg>
      ),
    },
    {
      id: "ledger",
      label: "Ledger",
      shortcut: "G L",
      icon: (
        <svg className="w-[18px] h-[18px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M4 6h16M4 12h16M4 18h10" />
        </svg>
      ),
    },
    {
      id: "ar_ap",
      label: "Invoices & Bills",
      shortcut: "G I",
      icon: (
        <svg className="w-[18px] h-[18px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
        </svg>
      ),
    },
    {
      id: "documents",
      label: "Documents",
      shortcut: "G D",
      icon: (
        <svg className="w-[18px] h-[18px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M3 7v10a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-6l-2-2H5a2 2 0 00-2 2z" />
        </svg>
      ),
    },
    {
      id: "reports",
      label: "Reports",
      shortcut: "G R",
      icon: (
        <svg className="w-[18px] h-[18px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z" />
        </svg>
      ),
    },
    {
      id: "accounting",
      label: "Accounting",
      shortcut: "G A",
      icon: (
        <svg className="w-[18px] h-[18px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M3 6l3 1m0 0l-3 9a5.002 5.002 0 006.001 0M6 7l3 9M6 7l6-2m6 2l3-1m-3 1l-3 9a5.002 5.002 0 006.001 0M18 7l3 9m-3-9l-6-2m0-2v2m0 16V5m0 16H9m3 0h3" />
        </svg>
      ),
    },
    {
      id: "audit_logs",
      label: "Audit Logs",
      shortcut: "G U",
      icon: (
        <svg className="w-[18px] h-[18px]" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z" />
        </svg>
      ),
    },
  ];

  const pageTitleMap: Record<NavSection, string> = {
    home: "Home",
    ledger: "Ledger",
    ar_ap: "Invoices & Bills",
    documents: "Document Vault",
    reports: "Reports",
    accounting: "Accounting",
    audit_logs: "Audit Logs",
    settings: "Settings",
  };

  const effectiveCollapsed = isMobile ? false : sidebarCollapsed;
  const tabletDrawerExpanded = isNarrow && !isMobile && !sidebarCollapsed;

  return (
    <div
      className="flex h-screen h-dvh bg-[#050505] text-zinc-100 font-sans overflow-hidden relative print:block print:h-auto print:overflow-visible print:bg-white print:text-black"
      onDragEnter={handleWindowDragEnter}
      onDragOver={handleWindowDragOver}
      onDragLeave={handleWindowDragLeave}
      onDrop={(e) => void handleWindowDrop(e)}
    >
      {/* GLOBAL DRAG-AND-DROP OVERLAY */}
      {windowDragActive && (
        <div className="fixed inset-0 z-[130] bg-black/80 backdrop-blur-sm flex items-center justify-center p-6 pointer-events-none">
          <div className="w-full max-w-lg rounded-2xl border-2 border-dashed border-emerald-400 bg-emerald-500/10 p-10 text-center space-y-2">
            <div className="w-12 h-12 rounded-xl bg-emerald-500/20 border border-emerald-400/40 mx-auto flex items-center justify-center text-emerald-300">
              <svg className="w-6 h-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12" />
              </svg>
            </div>
            <div className="text-base font-semibold text-white">Drop anywhere to upload</div>
            <p className="text-xs text-zinc-300">
              Receipts (.png, .jpg, .heic, .webp, .pdf) &amp; Bank Statements (.ofx, .qfx, .qbo, .csv, .xlsx)
            </p>
          </div>
        </div>
      )}

      {/* TABLET SPACER (PRESERVES RAIL SPACE WHEN EXPANDED OVER CONTENT) */}
      {tabletDrawerExpanded && <div className="print:hidden w-16 shrink-0" aria-hidden="true" />}

      {/* DRAWER BACKDROP (MOBILE & TABLET OVERLAY) */}
      {((isMobile && mobileMenuOpen) || tabletDrawerExpanded) && (
        <div
          className="print:hidden fixed inset-0 z-40 bg-black/65 backdrop-blur-xs"
          aria-hidden="true"
          onClick={() => {
            if (isMobile) setMobileMenuOpen(false);
            else setSidebarCollapsed(true);
          }}
        />
      )}

      {/* COLLAPSIBLE / RESPONSIVE SIDEBAR */}
      <aside
        aria-hidden={isMobile && !mobileMenuOpen ? true : undefined}
        className={`print:hidden shrink-0 bg-[#08090c] border-r border-white/[0.08] flex flex-col overflow-x-hidden ${
          isMobile
            ? `fixed inset-y-0 left-0 z-50 w-[min(248px,calc(100dvw-48px))] h-dvh transition-transform duration-200 ease-out ${
                mobileMenuOpen ? "translate-x-0 shadow-2xl" : "-translate-x-full pointer-events-none"
              }`
            : tabletDrawerExpanded
            ? "fixed inset-y-0 left-0 z-50 w-[228px] h-full shadow-2xl transition-[width] duration-200 ease-out"
            : `h-full transition-[width] duration-200 ease-out z-30 ${
                effectiveCollapsed ? "w-16" : "w-[228px]"
              }`
        }`}
      >
        {/* Brand Header */}
        <div
          className={`h-14 border-b border-white/[0.08] flex items-center shrink-0 ${
            effectiveCollapsed ? "justify-center px-2" : "justify-between px-3.5"
          }`}
        >
          {!effectiveCollapsed && (
            <button
              type="button"
              onClick={() => navigateToSection("home")}
              className="flex items-center gap-2.5 min-w-0 cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400/70 rounded-lg"
              title={`Bookkeeping · ${companyName}`}
              aria-label={`Bookkeeping · ${companyName}`}
            >
              <div className="w-8 h-8 rounded-lg border brand-icon-badge transition-colors flex items-center justify-center font-black text-xs shrink-0 overflow-hidden">
                {companyIcon ? (
                  <img src={companyIcon} alt={companyName} className="w-full h-full object-cover" />
                ) : (
                  companyName.charAt(0).toUpperCase()
                )}
              </div>
              <div className="min-w-0 text-left">
                <div className="text-xs font-semibold text-white leading-tight truncate">Bookkeeping</div>
                <div className="text-[10px] text-zinc-500 truncate">{companyName}</div>
              </div>
            </button>
          )}

          <button
            type="button"
            onClick={() => {
              if (isMobile) setMobileMenuOpen(false);
              else toggleSidebar();
            }}
            title={
              isMobile
                ? "Close navigation menu"
                : effectiveCollapsed
                ? "Expand sidebar ([)"
                : "Collapse sidebar ([)"
            }
            aria-label={
              isMobile
                ? "Close navigation menu"
                : effectiveCollapsed
                ? "Expand sidebar"
                : "Collapse sidebar"
            }
            className="p-1.5 rounded-lg text-zinc-500 hover:text-zinc-200 hover:bg-white/[0.06] transition-colors cursor-pointer shrink-0"
          >
            <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
              <path
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth={1.75}
                d={
                  isMobile
                    ? "M6 18L18 6M6 6l12 12"
                    : effectiveCollapsed
                    ? "M13 5l7 7-7 7M5 5l7 7-7 7"
                    : "M11 19l-7-7 7-7m8 14l-7-7 7-7"
                }
              />
            </svg>
          </button>
        </div>

        {/* Navigation Links */}
        <nav aria-label="Primary Navigation" className="flex-1 flex flex-col py-3 px-2 space-y-1 overflow-y-auto overflow-x-hidden no-scrollbar">
          {navItems.map((item) => {
            const active = activeNav === item.id;
            const hasBadge = typeof item.badge === "number" && item.badge > 0;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => navigateToSection(item.id)}
                title={effectiveCollapsed ? `${item.label}${hasBadge ? ` (${item.badge})` : ""} · ${item.shortcut}` : undefined}
                data-tooltip-position="right"
                aria-current={active ? "page" : undefined}
                className={`group relative w-full flex items-center rounded-xl transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--brand-primary)] ${
                  effectiveCollapsed ? "justify-center h-10 px-0" : "justify-between px-3 py-2"
                } ${
                  active
                    ? "brand-active-item border"
                    : "text-zinc-400 hover:text-zinc-100 hover:bg-white/[0.04] border border-transparent"
                }`}
              >
                <span className="flex items-center gap-2.5 min-w-0">
                  <span className="relative shrink-0">
                    {item.icon}
                    {effectiveCollapsed && hasBadge && (
                      <span className="absolute -top-1 -right-1 w-2 h-2 rounded-full bg-amber-400 ring-2 ring-[#08090c]" />
                    )}
                  </span>
                  {!effectiveCollapsed && <span className="text-xs font-medium truncate">{item.label}</span>}
                </span>

                {!effectiveCollapsed && hasBadge && (
                  <span className="px-1.5 py-0.5 rounded-full bg-amber-500/15 border border-amber-500/30 text-amber-300 font-mono text-[10px] font-semibold tabular-nums shrink-0">
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
          {/* Bottom-pinned Settings nav item */}
          <div className="mt-auto pt-2 border-t border-white/[0.06]">
            <button
              type="button"
              onClick={() => navigateToSection("settings")}
              title={effectiveCollapsed ? "Settings" : undefined}
              data-tooltip-position="right"
              aria-current={activeNav === "settings" ? "page" : undefined}
              className={`group relative w-full flex items-center rounded-xl transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--brand-primary)] ${
                effectiveCollapsed ? "justify-center h-10" : "justify-between px-3 py-2"
              } ${
                activeNav === "settings"
                  ? "brand-active-item border"
                  : "text-zinc-400 hover:text-zinc-100 hover:bg-white/[0.04] border border-transparent"
              }`}
            >
              <span className="flex items-center gap-2.5 min-w-0">
                <svg className="w-[18px] h-[18px] shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065z" />
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M15 12a3 3 0 11-6 0 3 3 0 016 0z" />
                </svg>
                {!effectiveCollapsed && <span className="text-xs font-medium truncate">Settings</span>}
              </span>
            </button>
          </div>
        </nav>

        {/* Sidebar Footer: Demo Sandbox Popover & Real Local AI Status */}
        <div className="p-2 border-t border-white/[0.08] space-y-1 shrink-0 pb-3">
          {/* Demo Sandbox Controls (Quiet Popover) */}
          <div className="relative" ref={demoMenuRef}>
            <button
              type="button"
              onClick={() => setDemoMenuOpen((v) => !v)}
              title={effectiveCollapsed ? `Demo Sandbox (${demoActive ? "Active" : "Off"})` : undefined}
              data-tooltip-position="right"
              className={`group relative w-full flex items-center rounded-xl text-zinc-400 hover:text-zinc-100 hover:bg-white/[0.04] transition-colors cursor-pointer ${
                effectiveCollapsed ? "justify-center h-9" : "justify-between px-3 py-2"
              }`}
            >
              <span className="flex items-center gap-2.5 min-w-0">
                <span className={`w-2 h-2 rounded-full shrink-0 ${demoActive ? "bg-emerald-400" : "bg-zinc-600"}`} />
                {!effectiveCollapsed && <span className="text-xs font-medium truncate">Demo Sandbox</span>}
              </span>
              {!effectiveCollapsed && (
                <span className="text-[10px] font-mono text-zinc-500">{demoActive ? "Active" : "Off"}</span>
              )}
            </button>

            {demoMenuOpen &&
              createPortal(
                <div
                  ref={demoPopoverRef}
                  style={demoMenuStyle}
                  className="rounded-xl bg-[#0d1017] border border-white/12 shadow-2xl p-3 space-y-2"
                >
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="font-semibold text-white">Client Demo Sandbox</span>
                    <span className={`font-mono text-[10px] ${demoActive ? "text-emerald-400" : "text-zinc-500"}`}>
                      {demoActive ? "Active" : "Inactive"}
                    </span>
                  </div>
                  <p className="text-[11px] text-zinc-400">
                    Safe alongside your real books — seed, reset, or remove sample 2026 records.
                  </p>
                  <div className="flex flex-col gap-1.5 pt-1">
                    <Button
                      variant="primary"
                      size="sm"
                      onClick={handleSeedDemo}
                      disabled={demoBusyAction !== null || demoActive}
                      isLoading={demoBusyAction === "seed"}
                      className="w-full"
                    >
                      Seed Demo Data
                    </Button>
                    <Button
                      variant="warning"
                      size="sm"
                      onClick={handleResetDemo}
                      disabled={demoBusyAction !== null}
                      isLoading={demoBusyAction === "reset"}
                      className="w-full"
                    >
                      Reset Demo Data
                    </Button>
                    <Button
                      variant="danger"
                      size="sm"
                      onClick={handleRemoveDemo}
                      disabled={demoBusyAction !== null || !demoActive}
                      isLoading={demoBusyAction === "remove"}
                      className="w-full"
                    >
                      Remove Demo Data
                    </Button>
                  </div>
                </div>,
                document.body
              )}
          </div>

          <button
            type="button"
            onClick={() => {
              if (isMobile) setMobileMenuOpen(false);
              setUploadOpen(true);
            }}
            title={
              extractingCount > 0
                ? `Extracting ${extractingCount} file(s)`
                : aiDownloading
                ? `Downloading Local AI (${aiStatus?.percent ?? 0}%)`
                : aiStatus?.phase === "error"
                ? `Local AI Error: ${aiStatus.error || "Check status"}`
                : "Local AI Ready"
            }
            data-tooltip-position="right"
            className={`w-full flex items-center rounded-lg text-[11px] text-zinc-500 hover:bg-white/[0.04] transition-colors cursor-pointer ${
              effectiveCollapsed ? "justify-center py-1.5" : "gap-2 px-3 py-1.5"
            }`}
          >
            <span
              className={`w-2 h-2 rounded-full shrink-0 ${
                aiStatus?.phase === "error"
                  ? "bg-rose-400"
                  : extractingCount > 0 || queuedCount > 0 || aiDownloading
                  ? "bg-amber-400 motion-safe:animate-pulse"
                  : "bg-emerald-400"
              }`}
            />
            {!effectiveCollapsed && (
              <span className="truncate font-mono text-[10px]">
                {extractingCount > 0
                  ? `AI Extracting (${extractingCount})…`
                  : queuedCount > 0
                  ? `AI Queued (${queuedCount})`
                  : aiDownloading
                  ? `AI Download ${aiStatus?.percent ?? 0}%`
                  : aiStatus?.phase === "error"
                  ? "Local AI Issue"
                  : "Local AI Ready"}
              </span>
            )}
          </button>
        </div>
      </aside>

      {/* MAIN COLUMN */}
      <div className="flex-1 flex flex-col min-w-0 h-full overflow-hidden print:block print:h-auto print:overflow-visible">
        {/* TAX-SEASON LOCK BOOKS REMINDER BANNER (PARITY WITH HEADER.TSX) */}
        {isTaxWarning && (
          <div className="print:hidden bg-amber-500/12 border-b border-amber-500/20 px-5 py-2.5 flex flex-wrap items-center justify-between gap-3 text-xs text-amber-200 shrink-0">
            <div className="flex items-center gap-2.5">
              <svg className="w-4 h-4 text-amber-400 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
              </svg>
              <span>
                <strong>Reminder:</strong> Your books for {currentYear - 1} are not locked yet. Set a Closing Date to protect prior records.
              </span>
            </div>
            <Button
              variant="warning"
              size="sm"
              onClick={() => {
                setActiveNav("accounting");
                setAccountingTab("period_lock");
              }}
            >
              Lock Books
            </Button>
          </div>
        )}

        {/* QUIET TOP COMMAND & ACTION HEADER */}
        <header className="print:hidden h-14 px-3 sm:px-5 border-b border-white/[0.08] bg-[#07080b]/90 backdrop-blur-md flex items-center justify-between gap-2 sm:gap-3 shrink-0 z-20">
          {/* Left: Mobile Menu Button + View Title + Books Closed Pill + Ephemeral AI Pill */}
          <div className="flex items-center gap-2 sm:gap-3 min-w-0">
            {isMobile && (
              <button
                type="button"
                onClick={() => setMobileMenuOpen(true)}
                aria-label="Open navigation menu"
                aria-expanded={mobileMenuOpen}
                className="relative p-1.5 -ml-1 rounded-lg text-zinc-300 hover:text-white hover:bg-white/[0.06] border border-white/10 transition-colors cursor-pointer shrink-0"
              >
                <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 6h16M4 12h16M4 18h16" />
                </svg>
                {pendingCount > 0 && (
                  <span className="absolute -top-0.5 -right-0.5 w-2 h-2 rounded-full bg-amber-400 ring-2 ring-[#07080b]" />
                )}
              </button>
            )}
            <h1 className="text-sm font-semibold text-white tracking-tight truncate min-w-0">
              {pageTitleMap[activeNav]}
            </h1>
            <button
              type="button"
              onClick={() => {
                setActiveNav("accounting");
                setAccountingTab("period_lock");
              }}
              className="hidden xl:inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full bg-white/[0.03] hover:bg-white/[0.07] border border-white/[0.08] text-[11px] text-zinc-400 hover:text-zinc-200 transition-colors cursor-pointer whitespace-nowrap shrink-0"
              title="Manage Accounting Period Lock"
            >
              <span className={`w-1.5 h-1.5 rounded-full ${booksClosedDateStr ? "bg-emerald-400" : "bg-amber-400"}`} />
              <span className="font-mono">
                {booksClosedDateStr ? `Closed thru ${formatDateMMDDYYYY(booksClosedDateStr)}` : "Books Open"}
              </span>
            </button>

            {(extractingCount > 0 || queuedCount > 0 || isWindowUploading || aiDownloading) && (
              <button
                type="button"
                onClick={() => setUploadOpen(true)}
                className="inline-flex items-center gap-1.5 px-2 sm:px-2.5 py-1 rounded-full bg-amber-500/12 border border-amber-500/30 text-[11px] font-mono text-amber-300 cursor-pointer whitespace-nowrap shrink-0"
              >
                <LoadingSpinner size="xs" color="text-amber-400" />
                <span className="hidden lg:inline">
                  {isWindowUploading
                    ? "Uploading…"
                    : extractingCount > 0
                    ? `${extractingCount} extracting`
                    : queuedCount > 0
                    ? `${queuedCount} queued`
                    : `AI ${aiStatus?.percent ?? 0}%`}
                </span>
                <span className="lg:hidden">
                  {isWindowUploading
                    ? "…"
                    : extractingCount > 0
                    ? extractingCount
                    : queuedCount > 0
                    ? queuedCount
                    : `${aiStatus?.percent ?? 0}%`}
                </span>
              </button>
            )}
          </div>

          {/* Center: Command Center Trigger */}
          <button
            type="button"
            onClick={() => setCmdOpen(true)}
            className="hidden md:flex flex-1 min-w-[160px] items-center justify-between gap-3 h-9 w-full max-w-sm px-3.5 rounded-xl bg-white/[0.03] hover:bg-white/[0.06] border border-white/[0.09] hover:border-white/20 text-xs text-zinc-400 transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400/70"
          >
            <span className="flex items-center gap-2 truncate">
              <svg className="w-3.5 h-3.5 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-5.2-5.2m1.7-4.8a6.5 6.5 0 11-13 0 6.5 6.5 0 0113 0z" />
              </svg>
              <span className="truncate">Search or run a command…</span>
            </span>
            <kbd className="px-1.5 py-0.5 rounded bg-black/60 border border-white/10 font-mono text-[10px] text-zinc-300 shrink-0">
              ⌘K
            </kbd>
          </button>

          {/* Right: Exactly 3 Universal Actions (Upload, Export, + New) + mobile Command trigger */}
          <div className="flex items-center gap-1.5 sm:gap-2 shrink-0">
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setCmdOpen(true)}
              aria-label="Open Command Center"
              title="Command Center (⌘K)"
              className="md:hidden h-8.5 px-2.5"
            >
              <svg className="w-3.5 h-3.5 text-zinc-300" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-5.2-5.2m1.7-4.8a6.5 6.5 0 11-13 0 6.5 6.5 0 0113 0z" />
              </svg>
            </Button>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setUploadOpen(true)}
              aria-label="Upload"
              title="Upload any file type (Shortcut: U)"
              className="h-8.5 px-2.5 sm:px-3"
            >
              <svg className="w-3.5 h-3.5 text-emerald-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12" />
              </svg>
              <span className="hidden sm:inline">Upload</span>
            </Button>

            <Button
              variant="secondary"
              size="sm"
              onClick={() => setExportOpen(true)}
              aria-label="Export"
              title="Export reports, CSVs, Tax Pack, or backup (Shortcut: E)"
              className="h-8.5 px-2.5 sm:px-3"
            >
              <svg className="w-3.5 h-3.5 text-zinc-300" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4" />
              </svg>
              <span className="hidden md:inline">Export</span>
            </Button>

            <div className="relative" ref={createMenuRef}>
              <Button
                variant="primary"
                size="sm"
                aria-label="+ Create"
                title="Create new record"
                onClick={() => setCreateMenuOpen((v) => !v)}
                aria-expanded={createMenuOpen}
                aria-haspopup="menu"
                className="h-8.5 px-2.5 sm:px-3"
              >
                <span className="hidden min-[400px]:inline">+ Create</span>
                <span className="min-[400px]:hidden font-bold">+</span>
                <svg
                  className={`w-3 h-3 opacity-80 transition-transform duration-200 ${
                    createMenuOpen ? "rotate-180" : ""
                  }`}
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                  aria-hidden="true"
                >
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2.5} d="M19 9l-7 7-7-7" />
                </svg>
              </Button>

              {createMenuOpen && (
                <div
                  role="menu"
                  className="absolute right-0 top-full mt-1.5 w-60 max-w-[calc(100dvw-1rem)] rounded-xl bg-[#0a0c10]/95 backdrop-blur-2xl border border-white/15 shadow-[0_16px_40px_rgba(0,0,0,0.85)] p-1.5 z-50 animate-dropdown-reveal"
                >
                  {[
                    { id: "expense" as const, label: "Expense / Receipt", sub: "Manual receipt, line items & file" },
                    { id: "transaction" as const, label: "Bank Transaction", sub: "Debit, deposit, or payment" },
                    { id: "invoice" as const, label: "Client Invoice (A/R)", sub: "Bill a customer with Net terms" },
                    { id: "bill" as const, label: "Vendor Bill (A/P)", sub: "Unpaid bill ready for Pay Bills" },
                    { id: "journal" as const, label: "Manual Journal Entry", sub: "Balanced double-entry DR = CR" },
                  ].map((opt) => (
                    <button
                      key={opt.id}
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setCreateMenuOpen(false);
                        setCreateModalType(opt.id);
                      }}
                      className="w-full text-left px-3 py-2 rounded-lg hover:bg-white/[0.06] transition-colors cursor-pointer"
                    >
                      <div className="text-xs font-medium text-white">{opt.label}</div>
                      <div className="text-[10px] text-zinc-500">{opt.sub}</div>
                    </button>
                  ))}
                  <div className="my-1 border-t border-white/10" />
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setCreateMenuOpen(false);
                      setActiveNav("ar_ap");
                      setArApTab("directory");
                    }}
                    className="w-full text-left px-3 py-1.5 rounded-lg hover:bg-white/[0.06] transition-colors cursor-pointer"
                  >
                    <div className="text-xs font-medium text-zinc-300">Vendor / Customer / Retainer</div>
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setCreateMenuOpen(false);
                      setActiveNav("accounting");
                      setAccountingTab("coa");
                      setCoaCreateTrigger((n) => n + 1);
                    }}
                    className="w-full text-left px-3 py-1.5 rounded-lg hover:bg-white/[0.06] transition-colors cursor-pointer"
                  >
                    <div className="text-xs font-medium text-zinc-300">Chart of Accounts Entry</div>
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>

        {/* ACTIVE WORKSPACE VIEWPORT */}
        {activeNav === "ledger" ? (
          <div className="flex-1 flex flex-col min-h-0 overflow-hidden">
            <LedgerGrid
              startDate={startDate}
              endDate={endDate}
              accounts={accounts}
              activeAccountId={activeAccountId}
              basis={basis}
              booksClosedDate={booksClosedDateStr}
              viewUnlinkedTrigger={viewUnlinkedTrigger}
              viewUncategorizedTrigger={viewUncategorizedTrigger}
              scopeControls={
                <div className="flex flex-wrap items-center gap-2">
                  <RealDatePresetPopover
                    startDate={startDate}
                    endDate={endDate}
                    setStartDate={setStartDate}
                    setEndDate={setEndDate}
                    booksClosedDate={booksClosedDateStr}
                  />
                  <RealAccountPickerPopover
                    accounts={accounts}
                    activeAccountId={activeAccountId}
                    setActiveAccountId={setActiveAccountId}
                    isLoading={isAccountsLoading}
                    onManageAccounts={() => {
                      setActiveNav("accounting");
                      setAccountingTab("coa");
                    }}
                  />
                </div>
              }
              onItemsChanged={refreshAllData}
              onCreateRule={handleCreateRuleFromAnywhere}
              onOpenInvoices={() => {
                setArDeepLinkInvoiceId(undefined);
                setArDeepLinkMode("inspect");
                setActiveNav("ar_ap");
                setArApTab("invoices");
              }}
              onEditInvoice={(inv) => handleOpenInvoiceDeepLink(inv, "edit")}
              onPrintInvoice={(inv) => handleOpenInvoiceDeepLink(inv, "print")}
              onReconcileAccount={openReconcileForAccount}
              onPostAdjustingEntry={(ref) => {
                setAdjustingDraft({
                  memo: `Current-period adjustment for ${ref.recordType} #${ref.recordId}: ${ref.description}`,
                });
                setActiveNav("accounting");
                setAccountingTab("journals");
              }}
              onOpenPeriodLock={() => {
                setActiveNav("accounting");
                setAccountingTab("period_lock");
              }}
            />
          </div>
        ) : (
          <main className="flex-1 overflow-y-auto custom-scrollbar px-3 sm:px-6 lg:px-8 py-3.5 sm:py-5 lg:py-6 pb-10 sm:pb-16 lg:pb-24 print:p-0 print:overflow-visible">
            <div className="max-w-7xl mx-auto print:max-w-none">
              {/* ── VIEW 1: EVENT-DRIVEN HOME ─────────────────────────────────── */}
              {activeNav === "home" && (
                <div className="space-y-8">
                  <EventOverviewSection
                    accounts={accounts}
                    isAccountsLoading={isAccountsLoading}
                    startDate={startDate}
                    endDate={endDate}
                    setStartDate={setStartDate}
                    setEndDate={setEndDate}
                    activeAccountId={activeAccountId}
                    setActiveAccountId={setActiveAccountId}
                    basis={basis}
                    setBasis={setBasis}
                    booksClosedDate={booksClosedDateStr}
                    refreshTrigger={refreshTrigger}
                    onManageAccounts={() => {
                      setActiveNav("accounting");
                      setAccountingTab("coa");
                    }}
                    onSelectCategoryAccount={(accountId) => {
                      setActiveAccountId(accountId);
                      setActiveNav("ledger");
                    }}
                    onSelectAccountForLedger={(accountId) => {
                      setActiveAccountId(accountId);
                      setActiveNav("ledger");
                    }}
                    docsNeedReviewCount={pendingRows.filter((r) => r.type === "expense").length}
                    onOpenDocumentsReview={() => setActiveNav("documents")}
                    onOpenLedgerNeedsAttention={() => {
                      setActiveNav("ledger");
                      setViewUnlinkedTrigger((v) => v + 1);
                    }}
                    onOpenInvoices={() => {
                      setArDeepLinkInvoiceId(undefined);
                      setArDeepLinkMode("inspect");
                      setActiveNav("ar_ap");
                      setArApTab("invoices");
                    }}
                    onOpenBills={() => {
                      setActiveNav("ar_ap");
                      setArApTab("bills");
                    }}
                    onOpenReportTab={(tab) => {
                      setActiveReportTab(tab);
                      setReportTabKey((k) => k + 1);
                      setActiveNav("reports");
                    }}
                    onOpenLedgerUncategorized={() => {
                      setActiveNav("ledger");
                      setViewUncategorizedTrigger((v) => v + 1);
                    }}
                    settings={settings}
                    onOpenSettings={() => navigateToSection("settings")}
                    onOpenUpload={() => setUploadOpen(true)}
                    onSeedDemo={handleSeedDemo}
                    onSettingsUpdated={() => {
                      void refreshAllData();
                    }}
                  />

                  <EventReviewQueueSection
                    pendingCount={pendingCount}
                    excludedCount={excludedCount}
                    warningsIgnoredCount={warningsIgnoredCount}
                    deletedCount={deletedCount}
                    refreshTrigger={refreshTrigger}
                    accounts={accounts}
                    onInspectRow={openReviewRowInDrawer}
                    onOpenPeriodLock={() => {
                      setActiveNav("accounting");
                      setAccountingTab("period_lock");
                    }}
                    onPendingRowsLoaded={setPendingRows}
                    onUpdateSuccess={refreshAllData}
                  />
                </div>
              )}

              {/* ── VIEW 3: INVOICES & BILLS (REAL INLINE SUBLEDGERS) ────── */}
              {activeNav === "ar_ap" && (
                <div className="space-y-5">
                  <div className="flex flex-wrap items-center justify-between gap-3 border-b border-white/10 pb-3">
                    <div className="flex flex-wrap items-center gap-1.5">
                      {(
                        [
                          { id: "invoices", label: "Invoices" },
                          { id: "bills", label: "Bills" },
                          { id: "directory", label: "Vendors & Customers" },
                        ] as const
                      ).map((t) => (
                        <button
                          key={t.id}
                          type="button"
                          onClick={() => setArApTab(t.id)}
                          className={`px-3.5 py-1.5 rounded-lg text-xs border transition-colors cursor-pointer ${
                            arApTab === t.id
                              ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                              : "text-zinc-300 hover:text-white hover:bg-white/[0.04] border-transparent font-medium"
                          }`}
                        >
                          {t.label}
                        </button>
                      ))}
                    </div>
                    <p className="text-xs text-zinc-400">
                      {arApTab === "invoices"
                        ? "Send client invoices and match incoming payments."
                        : arApTab === "bills"
                        ? "Track unpaid vendor bills and record payments."
                        : "Manage vendors, 1099 details, customers, and retainers."}
                    </p>
                  </div>

                  {arApTab === "invoices" && (
                    <InvoicingModal
                      isOpen
                      inline
                      onClose={() => setActiveNav("home")}
                      initialInvoiceId={arDeepLinkInvoiceId}
                      initialMode={arDeepLinkMode}
                      companyName={companyName}
                      companyIcon={companyIcon}
                      companyEmail={companyEmail}
                      companyPhone={companyPhone}
                      companyAddress={companyAddress}
                      onInvoicesUpdated={refreshAllData}
                    />
                  )}
                  {arApTab === "bills" && (
                    <BillPaymentModal
                      isOpen
                      inline
                      onClose={() => setActiveNav("home")}
                      accounts={accounts}
                      onUpdated={refreshAllData}
                    />
                  )}
                  {arApTab === "directory" && (
                    <VendorsCustomersModal
                      isOpen
                      inline
                      onClose={() => setActiveNav("home")}
                      accounts={accounts}
                      onUpdated={refreshAllData}
                    />
                  )}
                </div>
              )}

              {/* ── VIEW 4: FULL INTERACTIVE REPORTS (ALL 10 REAL REPORTS) ── */}
              {activeNav === "reports" && (
                <div className="space-y-3">
                  <div className="print:hidden hidden lg:flex flex-wrap items-center justify-between gap-2 text-xs text-zinc-400">
                    <span>
                      Interactive GAAP &amp; IRS reporting studio — preview reports, switch Accounting Basis, or export CSV &amp; PDF directly below.
                    </span>
                    <button
                      type="button"
                      onClick={() => setExportOpen(true)}
                      className="text-emerald-400 hover:text-emerald-300 font-medium cursor-pointer"
                    >
                      Open Quick Export Hub (E) →
                    </button>
                  </div>

                  <ReportsModal
                    key={`${activeReportTab}-${reportTabKey}`}
                    isOpen
                    inline
                    onClose={() => setActiveNav("home")}
                    initialTab={activeReportTab}
                    initialStartDate={startDate}
                    initialEndDate={endDate}
                    basis={basis}
                    onBasisChange={setBasis}
                    companyName={companyName}
                    companyIcon={companyIcon}
                    companyEmail={companyEmail}
                    companyPhone={companyPhone}
                    companyAddress={companyAddress}
                    booksClosedDate={booksClosedDateStr}
                    onViewUncategorized={handleViewUncategorized}
                    onCreateRule={handleCreateRuleFromAnywhere}
                    onOpenInvoiceDetail={(invoiceId) => {
                      setQueueWalkList([]);
                      setDrawerConfig({ type: "invoice", id: invoiceId });
                    }}
                  />
                </div>
              )}

              {/* ── VIEW 5: ACCOUNTING CONTROLS ───────────────────────────── */}
              {activeNav === "accounting" && (
                <div className="space-y-5">
                  <div className="flex flex-wrap items-center gap-1.5 border-b border-white/10 pb-3">
                    {(
                      [
                        { id: "coa", label: "Chart of Accounts" },
                        { id: "journals", label: "Journal Entries" },
                        { id: "accruals", label: "Fixed Assets, Loans & Accruals" },
                        { id: "recurring", label: "Recurring Schedules" },
                        { id: "tax_rates", label: "Tax Rates" },
                        { id: "rules", label: "Bank Rules" },
                        { id: "period_lock", label: "Period Lock & Close" },
                      ] as const
                    ).map((t) => (
                      <button
                        key={t.id}
                        type="button"
                        onClick={() => setAccountingTab(t.id)}
                        className={`px-3.5 py-1.5 rounded-lg text-xs border transition-colors cursor-pointer ${
                          accountingTab === t.id
                            ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                            : "text-zinc-300 hover:text-white hover:bg-white/[0.04] border-transparent font-medium"
                        }`}
                      >
                        {t.label}
                      </button>
                    ))}
                  </div>

                  {accountingTab === "coa" && (
                    <AccountManager
                      isOpen
                      inline
                      onClose={() => setActiveNav("home")}
                      accounts={accounts}
                      refreshAccounts={refreshAllData}
                      openCreateTrigger={coaCreateTrigger}
                      onReconcileAccount={(accId) => openReconcileForAccount(accId)}
                    />
                  )}

                  {accountingTab === "journals" && (
                    <JournalEntriesTab
                      key={adjustingDraft ? adjustingDraft.memo : "journals-default"}
                      accounts={accounts}
                      booksClosedDate={booksClosedDateStr}
                      initialAdjustingDraft={adjustingDraft}
                      onUpdated={() => {
                        setAdjustingDraft(null);
                        void refreshAllData();
                      }}
                    />
                  )}

                  {accountingTab === "accruals" && (
                    <AccrualHubModal
                      key={`${accrualInitialTab}-${accrualPrefillExpense?.id ?? 0}`}
                      isOpen
                      inline
                      onClose={() => setActiveNav("home")}
                      accounts={accounts}
                      initialTab={accrualInitialTab}
                      prefillExpense={accrualPrefillExpense}
                      onPrefillConsumed={() => setAccrualPrefillExpense(null)}
                      onUpdated={refreshAllData}
                    />
                  )}

                  {accountingTab === "recurring" && (
                    <RecurringTemplatesTab onGenerated={refreshAllData} />
                  )}

                  {accountingTab === "tax_rates" && (
                    <TaxRatesTab onUpdated={refreshAllData} />
                  )}

                  {accountingTab === "rules" && (
                    <section className="w-full space-y-5 overflow-x-clip">
                      <div className="pb-4 border-b border-white/10">
                        <h2 className="text-base font-semibold text-white tracking-tight">Bank Rules</h2>
                        <p className="text-xs text-zinc-400 mt-0.5">
                          Rules clean up names and pick categories automatically when you upload bank files and receipts.
                        </p>
                      </div>
                      <BankRulesTab
                        initialRuleData={initialRuleData}
                        onRulesApplied={refreshAllData}
                      />
                    </section>
                  )}

                  {accountingTab === "period_lock" && (
                    <PeriodLockTab
                      onClose={() => setActiveNav("home")}
                      refreshData={refreshAllData}
                      onViewItems={handleViewUnlinkedByDate}
                      onOpenReconcile={() => setReconcileModalOpen(true)}
                    />
                  )}
                </div>
              )}

              {/* ── VIEW 4b: DOCUMENT VAULT ── */}
              {activeNav === "documents" && (
                <DocumentVaultView
                  onOpenExpense={(expenseId) => {
                    setQueueWalkList([]);
                    setDrawerConfig({ type: "receipt", id: expenseId });
                  }}
                  onOpenVendorDirectory={() => {
                    setActiveNav("ar_ap");
                    setArApTab("directory");
                  }}
                  onOpenUpload={() => setUploadOpen(true)}
                />
              )}

              {/* ── VIEW 6: APPLICATION AUDIT LOGS ── */}
              {activeNav === "audit_logs" && (
                <div className="h-[calc(100dvh-6rem)] sm:h-[calc(100dvh-8rem)] flex flex-col">
                  <AuditLogsView />
                </div>
              )}

              {/* ── VIEW 7: SETTINGS & STORAGE ── */}
              {activeNav === "settings" && (
                <AppSettingsModal
                  isOpen
                  settings={settings}
                  refreshSettings={refreshAllData}
                />
              )}
            </div>
          </main>
        )}
      </div>

      {/* LIVE TOAST FEEDBACK */}
      {toast && (
        <div
          role="status"
          aria-live="polite"
          className="print:hidden fixed top-16 right-5 z-[125] px-4 py-2.5 rounded-xl bg-[#11151e] border border-emerald-500/35 text-xs text-zinc-100 shadow-2xl flex items-center gap-2 animate-in fade-in"
        >
          <span className="w-1.5 h-1.5 rounded-full bg-emerald-400" />
          <span>{toast.message}</span>
        </div>
      )}

      {/* REAL DETAIL DRAWER (FOR REVIEW QUEUE & REPORT DRILLDOWN) */}
      <DetailDrawer
        type={drawerConfig.type}
        id={drawerConfig.id}
        headerExtra={
          queueWalkList.length > 1 && currentWalkIndex >= 0 ? (
            <div
              aria-label="Review queue navigation"
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-white/[0.04] border border-white/10 text-xs"
            >
              <span className="text-zinc-400 font-mono text-[11px] tabular-nums">
                Queue {currentWalkIndex + 1} / {queueWalkList.length}
              </span>
              <div className="w-px h-3.5 bg-white/12" />
              <button
                type="button"
                onClick={() => stepQueueDrawer(-1)}
                className="px-2 py-0.5 rounded bg-white/5 hover:bg-white/12 text-zinc-200 font-mono text-[11px] cursor-pointer transition-colors"
              >
                ← Prev
              </button>
              <button
                type="button"
                onClick={() => stepQueueDrawer(1)}
                className="px-2 py-0.5 rounded bg-white/5 hover:bg-white/12 text-zinc-200 font-mono text-[11px] cursor-pointer transition-colors"
              >
                Next →
              </button>
            </div>
          ) : undefined
        }
        onClose={() => {
          setDrawerConfig({ type: null, id: null });
          setQueueWalkList([]);
          void refreshAllData();
        }}
        onCreateRule={(data) => {
          setDrawerConfig({ type: null, id: null });
          setQueueWalkList([]);
          handleCreateRuleFromAnywhere(data);
        }}
        onOpenInvoices={() => {
          setDrawerConfig({ type: null, id: null });
          setQueueWalkList([]);
          setActiveNav("ar_ap");
          setArApTab("invoices");
        }}
        onEditInvoice={(inv) => {
          setDrawerConfig({ type: null, id: null });
          setQueueWalkList([]);
          handleOpenInvoiceDeepLink(inv, "edit");
        }}
        onPrintInvoice={(inv) => {
          setDrawerConfig({ type: null, id: null });
          setQueueWalkList([]);
          handleOpenInvoiceDeepLink(inv, "print");
        }}
        onOpenAccrualPrefill={openAccrualPrefill}
        onStepQueue={stepQueueDrawer}
        onAccountsRefresh={() => {
          void refreshAllData();
        }}
        onPostAdjustingEntry={(ref) => {
          setDrawerConfig({ type: null, id: null });
          setQueueWalkList([]);
          setAdjustingDraft({
            memo: `Current-period adjustment for ${ref.recordType} #${ref.recordId}: ${ref.description}`,
          });
          setActiveNav("accounting");
          setAccountingTab("journals");
        }}
        onOpenPeriodLock={() => {
          setDrawerConfig({ type: null, id: null });
          setQueueWalkList([]);
          setActiveNav("accounting");
          setAccountingTab("period_lock");
        }}
      />

      <StatementReconcileModal
        isOpen={reconcileModalOpen}
        onClose={() => setReconcileModalOpen(false)}
        accounts={accounts}
        initialAccountId={reconcileAccountId}
        onUpdated={refreshAllData}
      />

      <MigrationImportWizardModal
        isOpen={importWizardOpen}
        onClose={() => setImportWizardOpen(false)}
        onImported={refreshAllData}
      />

      {/* REAL UNIVERSAL UPLOAD MODAL */}
      <UploadModal
        isOpen={uploadOpen}
        onClose={() => setUploadOpen(false)}
        onUploadSuccess={() => {
          void refreshAIStatus();
          void refreshAllData();
        }}
      />

      {/* REAL UNIVERSAL EXPORT HUB */}
      <EventExportHubModal
        isOpen={exportOpen}
        onClose={() => setExportOpen(false)}
        startDate={startDate}
        endDate={endDate}
        activeAccountId={activeAccountId}
        basis={basis}
        booksClosedDate={booksClosedDateStr}
        onOpenReportTab={(tab) => {
          setActiveReportTab(tab);
          setReportTabKey((k) => k + 1);
          setActiveNav("reports");
        }}
        onExportToast={showToast}
      />

      {/* REAL UNIFIED MANUAL RECORD CREATOR */}
      <EventCreateModal
        isOpen={Boolean(createModalType)}
        initialType={createModalType || "expense"}
        accounts={accounts}
        activeAccountId={activeAccountId}
        onClose={() => setCreateModalType(null)}
        onCreated={(msg) => {
          showToast(msg);
          void refreshAllData();
        }}
      />

      {/* REAL LIVE COMMAND CENTER (⌘K) */}
      <EventCommandCenter
        isOpen={cmdOpen}
        onClose={() => setCmdOpen(false)}
        accounts={accounts}
        pendingRows={pendingRows}
        demoActive={demoActive}
        onRunCommand={handleRunCommand}
      />
    </div>
  );
}
