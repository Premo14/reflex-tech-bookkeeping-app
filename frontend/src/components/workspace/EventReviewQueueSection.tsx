import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  batchCategorizeItems,
  deleteItemsBulk,
  deleteItemsPermanent,
  getFlaggedItems,
  getReviewQueue,
  mergeExpenses,
  moveDeletedToExcluded,
  resolveReviewItems,
  restoreDeletedItems,
  restoreItems,
  type ReviewStatusType,
} from "../../services/api";
import type { BankTransaction, ChartAccount, ExclusionReason, Expense, Invoice } from "../../types/models";
import { useConfirm } from "../ui/confirmContext";
import {
  PAGE_SIZE,
  QUEUE_TABS,
  appendExpenseRow,
  appendInvoiceRow,
  appendTransactionRow,
  computeDaysRemaining,
  computeTargetReopenDate,
  getErrorMessage,
  resolveAllocationIssue,
  type IssueType,
  type ReviewRow,
} from "../review/reviewHelpers";
import { ReviewBulkToolbar } from "../review/ReviewBulkToolbar";
import { ReviewConfirmModals } from "../review/ReviewConfirmModals";
import ExcludeItemModal from "../ExcludeItemModal";
import { EXCLUSION_REASON_LABELS, matchesAmountQuery } from "../../utils/ledgerStatus";
import { formatCurrency, toCents } from "../../utils/formatCurrency";
import { formatDate } from "../../utils/dateUtils";
import { Badge, type BadgeVariant } from "../ui/Badge";
import { Button } from "../ui/Button";
import { Input } from "../ui/Input";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import Pagination from "../ui/Pagination";
import { Select } from "../ui/Select";
import { useLiveEvent } from "../../utils/useLiveSync";

const ISSUE_BADGE_MAP: Record<IssueType, { label: string; variant: BadgeVariant }> = {
  CLOSED_PERIOD: { label: "Closed Period", variant: "danger" },
  UNLINKED: { label: "Unlinked", variant: "info" },
  UNDER_ALLOCATED: { label: "Under-Allocated", variant: "warning" },
  OVER_ALLOCATED: { label: "Over-Allocated", variant: "danger" },
  OVERDUE: { label: "Overdue", variant: "danger" },
  UNPAID: { label: "Unpaid", variant: "purple" },
  IGNORED: { label: "Excluded", variant: "purple" },
  WARNINGS_IGNORED: { label: "Warning Silenced", variant: "info" },
  DELETED: { label: "Deleted (30d)", variant: "danger" },
};

interface EventReviewQueueSectionProps {
  pendingCount: number;
  excludedCount: number;
  warningsIgnoredCount: number;
  deletedCount: number;
  refreshTrigger: number;
  accounts?: ChartAccount[];
  onInspectRow: (row: ReviewRow, visibleList: ReviewRow[]) => void;
  onOpenPeriodLock: () => void;
  onPendingRowsLoaded?: (rows: ReviewRow[]) => void;
  onUpdateSuccess?: () => void;
}

export function EventReviewQueueSection({
  pendingCount,
  excludedCount,
  warningsIgnoredCount,
  deletedCount,
  refreshTrigger,
  accounts = [],
  onInspectRow,
  onOpenPeriodLock,
  onPendingRowsLoaded,
  onUpdateSuccess,
}: EventReviewQueueSectionProps) {
  const { confirm } = useConfirm();
  const [activeTab, setActiveTab] = useState<ReviewStatusType>("PENDING");
  const [rows, setRows] = useState<ReviewRow[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [infoMessage, setInfoMessage] = useState<string | null>(null);

  const [typeFilter, setTypeFilter] = useState<"ALL" | "transaction" | "expense" | "invoice">("ALL");
  const [issueFilter, setIssueFilter] = useState<string>("ALL");
  const [search, setSearch] = useState("");
  const [sortBy, setSortBy] = useState<"date_desc" | "date_asc" | "amount_desc" | "amount_asc">("date_desc");
  const [currentPage, setCurrentPage] = useState(1);
  const [focusedRowKey, setFocusedRowKey] = useState<string | null>(null);

  // Inline bulk selection & batch resolution state
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [isResolving, setIsResolving] = useState(false);
  const [showAllowConfirm, setShowAllowConfirm] = useState(false);
  const [showExcludeModal, setShowExcludeModal] = useState(false);
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const [showPermanentDeleteConfirm, setShowPermanentDeleteConfirm] = useState(false);
  const [showMoveToExcludedModal, setShowMoveToExcludedModal] = useState(false);
  const [moveToExcludedReason, setMoveToExcludedReason] = useState<ExclusionReason | "">("");
  const [moveToExcludedNote, setMoveToExcludedNote] = useState("");

  const selectAllRef = useRef<HTMLInputElement>(null);
  const activeRequestId = useRef(0);

  const loadQueue = useCallback(
    async (targetTab: ReviewStatusType, silent = false) => {
      const reqId = ++activeRequestId.current;
      if (!silent) setIsLoading(true);
      setError(null);

      try {
        const queueRes = await getReviewQueue(targetTab);
        if (reqId !== activeRequestId.current) return;

        const closedDate = queueRes.booksClosedDate || "";
        const rowMap = new Map<string, ReviewRow>();

        if (targetTab === "PENDING") {
          (queueRes.transactions || []).forEach((tx: BankTransaction) => {
            const isClosed = Boolean(closedDate && tx.reviewStatus === "PENDING");
            const issues: IssueType[] = [];
            if (isClosed) issues.push("CLOSED_PERIOD");
            if (tx.allocationStatus && tx.allocationStatus !== "BALANCED") {
              issues.push(resolveAllocationIssue(tx.allocationStatus, tx.linkStatus));
            }
            if (issues.length === 0) issues.push(isClosed ? "CLOSED_PERIOD" : "UNLINKED");
            appendTransactionRow(rowMap, closedDate, tx, issues);
          });
          (queueRes.expenses || []).forEach((exp: Expense) => {
            const isClosed = Boolean(closedDate && exp.reviewStatus === "PENDING");
            const issues: IssueType[] = [];
            if (isClosed) issues.push("CLOSED_PERIOD");
            if (exp.allocationStatus && exp.allocationStatus !== "BALANCED") {
              issues.push(resolveAllocationIssue(exp.allocationStatus, exp.linkStatus));
            }
            if (issues.length === 0) issues.push(isClosed ? "CLOSED_PERIOD" : "UNLINKED");
            appendExpenseRow(rowMap, closedDate, exp, issues);
          });
          (queueRes.invoices || []).forEach((inv: Invoice) => {
            const isClosed = Boolean(closedDate && inv.reviewStatus === "PENDING");
            const issues: IssueType[] = [];
            if (isClosed) issues.push("CLOSED_PERIOD");
            if (inv.status === "OVERDUE") issues.push("OVERDUE");
            else if (inv.status === "SENT") issues.push("UNPAID");
            else if (inv.status === "PARTIALLY_PAID") issues.push("UNDER_ALLOCATED");
            if (issues.length === 0) issues.push(isClosed ? "CLOSED_PERIOD" : "UNPAID");
            appendInvoiceRow(rowMap, closedDate, inv, issues);
          });

          try {
            const flagged = await getFlaggedItems();
            if (reqId !== activeRequestId.current) return;
            (flagged.transactions || []).forEach((tx: BankTransaction) => {
              appendTransactionRow(rowMap, closedDate, tx, [
                resolveAllocationIssue(tx.allocationStatus, tx.linkStatus),
              ]);
            });
            (flagged.expenses || []).forEach((exp: Expense) => {
              appendExpenseRow(rowMap, closedDate, exp, [
                resolveAllocationIssue(exp.allocationStatus, exp.linkStatus),
              ]);
            });
          } catch (flagErr) {
            console.warn("Non-critical flagged items fetch failed; continuing with review queue:", flagErr);
          }
        } else if (targetTab === "IGNORED") {
          (queueRes.transactions || []).forEach((tx: BankTransaction) =>
            appendTransactionRow(rowMap, closedDate, tx, ["IGNORED"])
          );
          (queueRes.expenses || []).forEach((exp: Expense) =>
            appendExpenseRow(rowMap, closedDate, exp, ["IGNORED"])
          );
          (queueRes.invoices || []).forEach((inv: Invoice) =>
            appendInvoiceRow(rowMap, closedDate, inv, ["IGNORED"])
          );
        } else if (targetTab === "WARNINGS_IGNORED") {
          (queueRes.transactions || []).forEach((tx: BankTransaction) => {
            const sub = resolveAllocationIssue(tx.allocationStatus, tx.linkStatus);
            appendTransactionRow(rowMap, closedDate, tx, ["WARNINGS_IGNORED", sub]);
          });
          (queueRes.expenses || []).forEach((exp: Expense) => {
            const sub = resolveAllocationIssue(exp.allocationStatus, exp.linkStatus);
            appendExpenseRow(rowMap, closedDate, exp, ["WARNINGS_IGNORED", sub]);
          });
          (queueRes.invoices || []).forEach((inv: Invoice) => {
            const sub: IssueType = inv.status === "OVERDUE" ? "OVERDUE" : "UNPAID";
            appendInvoiceRow(rowMap, closedDate, inv, ["WARNINGS_IGNORED", sub]);
          });
        } else if (targetTab === "DELETED") {
          (queueRes.transactions || []).forEach((tx: BankTransaction) =>
            appendTransactionRow(rowMap, closedDate, tx, ["DELETED"], {
              deletedAt: tx.deletedAt,
              daysRemaining: computeDaysRemaining(tx.deletedAt),
              clearReason: true,
            })
          );
          (queueRes.expenses || []).forEach((exp: Expense) =>
            appendExpenseRow(rowMap, closedDate, exp, ["DELETED"], {
              deletedAt: exp.deletedAt,
              daysRemaining: computeDaysRemaining(exp.deletedAt),
              clearReason: true,
            })
          );
          (queueRes.invoices || []).forEach((inv: Invoice) =>
            appendInvoiceRow(rowMap, closedDate, inv, ["DELETED"], {
              deletedAt: inv.deletedAt,
              daysRemaining: computeDaysRemaining(inv.deletedAt),
              clearReason: true,
            })
          );
        }

        if (reqId !== activeRequestId.current) return;
        const list = Array.from(rowMap.values());
        setRows(list);
        setSelected((prev) => {
          const next = new Set<string>();
          for (const k of prev) {
            if (rowMap.has(k)) next.add(k);
          }
          return next;
        });
        if (targetTab === "PENDING") {
          onPendingRowsLoaded?.(list);
        }
      } catch (err) {
        if (reqId !== activeRequestId.current) return;
        setError(getErrorMessage(err, "Failed to load review queue"));
      } finally {
        if (reqId === activeRequestId.current) setIsLoading(false);
      }
    },
    [onPendingRowsLoaded]
  );

  useEffect(() => {
    let active = true;
    void Promise.resolve().then(() => {
      if (active) void loadQueue(activeTab, false);
    });
    return () => {
      active = false;
    };
  }, [activeTab, loadQueue, refreshTrigger]);

  useLiveEvent(
    ["QUEUE_UPDATED", "RECONCILIATION_UPDATED", "TRANSACTIONS_UPDATED", "EXPENSES_UPDATED", "INVOICES_UPDATED"],
    () => {
      void loadQueue(activeTab, true);
    }
  );

  const visibleRows = useMemo(() => {
    const q = search.trim().toLowerCase();
    const isIgnored = activeTab === "IGNORED";
    const filtered = rows.filter((r) => {
      if (typeFilter !== "ALL" && r.type !== typeFilter) return false;
      if (issueFilter !== "ALL") {
        if (isIgnored) {
          if (issueFilter === "LOCKED" && !r.isLocked) return false;
          if (issueFilter === "OPEN" && r.isLocked) return false;
          if (
            ["DUPLICATE", "PERSONAL", "CLOSED_PERIOD", "OTHER"].includes(issueFilter) &&
            r.reason !== issueFilter
          ) {
            return false;
          }
        } else if (!r.issues.includes(issueFilter as IssueType)) {
          return false;
        }
      }
      if (!q) return true;
      if (matchesAmountQuery(r.amount, q)) return true;

      const haystack = [
        r.title,
        r.subtitle,
        r.note,
        r.bankAccount ? `${r.bankAccount.code} ${r.bankAccount.name}` : "",
        r.categoryAccount ? `${r.categoryAccount.code} ${r.categoryAccount.name}` : "uncategorized",
        EXCLUSION_REASON_LABELS[r.reason] || r.reason,
        r.issues.join(" "),
      ]
        .join(" ")
        .toLowerCase();
      return haystack.includes(q);
    });

    const sorted = [...filtered];
    sorted.sort((a, b) => {
      switch (sortBy) {
        case "date_asc":
          return (new Date(a.date).getTime() || 0) - (new Date(b.date).getTime() || 0);
        case "amount_desc":
          return toCents(Math.abs(b.amount)) - toCents(Math.abs(a.amount));
        case "amount_asc":
          return toCents(Math.abs(a.amount)) - toCents(Math.abs(b.amount));
        default:
          return (new Date(b.date).getTime() || 0) - (new Date(a.date).getTime() || 0);
      }
    });
    return sorted;
  }, [rows, activeTab, typeFilter, issueFilter, search, sortBy]);

  const totalPages = Math.max(1, Math.ceil(visibleRows.length / PAGE_SIZE));
  const safePage = Math.min(currentPage, totalPages);
  const paginatedRows = useMemo(() => {
    const start = (safePage - 1) * PAGE_SIZE;
    return visibleRows.slice(start, start + PAGE_SIZE);
  }, [visibleRows, safePage]);

  useEffect(() => {
    if (paginatedRows.length === 0) return;
    const onQueueKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (
        (tag && ["INPUT", "TEXTAREA", "SELECT"].includes(tag)) ||
        (e.target as HTMLElement | null)?.isContentEditable ||
        e.metaKey ||
        e.ctrlKey ||
        e.altKey ||
        document.querySelector('[role="dialog"], [aria-label="Close detail drawer"]')
      ) {
        return;
      }
      const lower = e.key.toLowerCase();
      if (lower === "j" || lower === "k") {
        e.preventDefault();
        const currIdx = focusedRowKey ? paginatedRows.findIndex((r) => r.key === focusedRowKey) : -1;
        const nextIdx =
          lower === "j"
            ? currIdx < paginatedRows.length - 1
              ? currIdx + 1
              : 0
            : currIdx > 0
            ? currIdx - 1
            : paginatedRows.length - 1;
        const target = paginatedRows[nextIdx];
        if (target) setFocusedRowKey(target.key);
      } else if (e.key === "Enter" && focusedRowKey) {
        const target = paginatedRows.find((r) => r.key === focusedRowKey);
        if (target) {
          e.preventDefault();
          onInspectRow(target, visibleRows);
        }
      }
    };
    window.addEventListener("keydown", onQueueKey);
    return () => window.removeEventListener("keydown", onQueueKey);
  }, [paginatedRows, focusedRowKey, onInspectRow, visibleRows]);

  const toggleRowSelection = (key: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };

  const somePageSelected = paginatedRows.some((r) => selected.has(r.key));
  const allPageSelected = paginatedRows.length > 0 && paginatedRows.every((r) => selected.has(r.key));

  useEffect(() => {
    if (selectAllRef.current) {
      selectAllRef.current.indeterminate = paginatedRows.length > 0 && somePageSelected && !allPageSelected;
    }
  }, [paginatedRows, somePageSelected, allPageSelected]);

  const toggleAllPage = () => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (allPageSelected) {
        paginatedRows.forEach((r) => next.delete(r.key));
      } else {
        paginatedRows.forEach((r) => next.add(r.key));
      }
      return next;
    });
  };

  const selectedRows = useMemo(() => visibleRows.filter((r) => selected.has(r.key)), [visibleRows, selected]);
  const totalSelected = selectedRows.length;

  const isPending = activeTab === "PENDING";
  const isIgnored = activeTab === "IGNORED";
  const canMassAllow = isPending && totalSelected > 0 && selectedRows.every((r) => r.issues.includes("CLOSED_PERIOD"));
  const canIgnoreWarnings = isPending && totalSelected > 0 && selectedRows.every((r) => !r.issues.includes("CLOSED_PERIOD"));
  const canSendToQueue = isIgnored && totalSelected > 0 && selectedRows.every((r) => r.isLocked);
  const canDirectRestore = isIgnored && totalSelected > 0 && selectedRows.every((r) => !r.isLocked);
  const targetOpenDateStr = useMemo(() => computeTargetReopenDate(selectedRows), [selectedRows]);

  const afterBulkAction = useCallback(async () => {
    onUpdateSuccess?.();
    await loadQueue(activeTab, true);
  }, [onUpdateSuccess, loadQueue, activeTab]);

  const handleBulkResolve = async (action: "ignore_warnings" | "restore_warnings" | "pending") => {
    if (totalSelected === 0) return;
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      await resolveReviewItems(
        action,
        selectedRows.filter((r) => r.type === "transaction").map((r) => r.id),
        selectedRows.filter((r) => r.type === "expense").map((r) => r.id),
        selectedRows.filter((r) => r.type === "invoice").map((r) => r.id)
      );
      setInfoMessage(
        action === "ignore_warnings"
          ? `Silenced warnings for ${totalSelected} item(s).`
          : action === "restore_warnings"
          ? `Restored warnings for ${totalSelected} item(s).`
          : `Sent ${totalSelected} item(s) to Pending Review.`
      );
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Bulk action failed"));
    } finally {
      setIsResolving(false);
    }
  };

  const executeAllow = async () => {
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      const res = await resolveReviewItems(
        "allow",
        selectedRows.filter((r) => r.type === "transaction").map((r) => r.id),
        selectedRows.filter((r) => r.type === "expense").map((r) => r.id),
        selectedRows.filter((r) => r.type === "invoice").map((r) => r.id)
      );
      setShowAllowConfirm(false);
      let msg = "Items allowed.";
      if (res.rolledBack && res.booksClosedDate) {
        msg += ` Books reopened back to ${res.booksClosedDate}.`;
      }
      if (res.autoApproved && res.autoApproved > 0) {
        msg += ` ${res.autoApproved} subsequent item(s) approved.`;
      }
      setInfoMessage(msg);
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Failed to allow items"));
    } finally {
      setIsResolving(false);
    }
  };

  const handleRestoreIgnored = async () => {
    if (totalSelected === 0) return;
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      const targets = selectedRows.map((r) => ({ type: r.type, id: r.id }));
      const res = await restoreItems(targets);
      const count = (res.affected || []).length || totalSelected;
      setInfoMessage(`Restored ${count} item(s) to active books.`);
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Failed to restore items"));
    } finally {
      setIsResolving(false);
    }
  };

  const handleBatchCategorize = async (categoryId: number) => {
    if (totalSelected === 0 || typeof batchCategorizeItems !== "function") return;
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      const res = await batchCategorizeItems(
        selectedRows.filter((r) => r.type === "transaction").map((r) => r.id),
        selectedRows.filter((r) => r.type === "expense").map((r) => r.id),
        categoryId,
        selectedRows.filter((r) => r.type === "invoice").map((r) => r.id)
      );
      setInfoMessage(res.message || `Categorized ${res.count || totalSelected} item(s).`);
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Failed to batch categorize items"));
    } finally {
      setIsResolving(false);
    }
  };

  const handleMergeExpenses = async () => {
    const expenseIds = selectedRows.filter((r) => r.type === "expense").map((r) => r.id);
    if (expenseIds.length < 2 || typeof mergeExpenses !== "function") return;
    const ok = await confirm({
      title: "Merge Selected Expenses",
      message: `Merge ${expenseIds.length} expenses into a single combined expense with all receipts and line items attached?`,
      confirmText: "Merge Expenses",
      variant: "primary",
    });
    if (!ok) return;
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      await mergeExpenses(expenseIds);
      setInfoMessage(`Merged ${expenseIds.length} expenses into one record.`);
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Failed to merge expenses"));
    } finally {
      setIsResolving(false);
    }
  };

  const executeBulkDelete = async () => {
    if (totalSelected === 0) return;
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      const targets = selectedRows.map((r) => ({ type: r.type, id: r.id }));
      const res = await deleteItemsBulk(targets);
      setShowDeleteConfirm(false);
      setInfoMessage(`Moved ${res.deletedCount || totalSelected} item(s) to Deleted Items.`);
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Failed to delete items"));
    } finally {
      setIsResolving(false);
    }
  };

  const executeRestoreDeleted = async () => {
    if (totalSelected === 0) return;
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      const targets = selectedRows.map((r) => ({ type: r.type, id: r.id }));
      const res = await restoreDeletedItems(targets);
      setInfoMessage(`Restored ${res.restoredCount || totalSelected} item(s) back to active books.`);
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Failed to restore deleted items"));
    } finally {
      setIsResolving(false);
    }
  };

  const executeMoveToExcluded = async () => {
    if (totalSelected === 0 || !moveToExcludedReason) return;
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      const targets = selectedRows.map((r) => ({ type: r.type, id: r.id }));
      const res = await moveDeletedToExcluded(targets, moveToExcludedReason, moveToExcludedNote);
      setShowMoveToExcludedModal(false);
      setMoveToExcludedReason("");
      setMoveToExcludedNote("");
      setInfoMessage(`Moved ${res.movedCount || totalSelected} item(s) to Excluded Items.`);
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Failed to move items to excluded"));
    } finally {
      setIsResolving(false);
    }
  };

  const executePermanentDelete = async () => {
    if (totalSelected === 0) return;
    setIsResolving(true);
    setError(null);
    setInfoMessage(null);
    try {
      const targets = selectedRows.map((r) => ({ type: r.type, id: r.id }));
      const res = await deleteItemsPermanent(targets);
      setShowPermanentDeleteConfirm(false);
      setInfoMessage(`Permanently removed ${res.deletedCount || totalSelected} item(s).`);
      setSelected(new Set());
      await afterBulkAction();
    } catch (err) {
      setError(getErrorMessage(err, "Failed to permanently delete items"));
    } finally {
      setIsResolving(false);
    }
  };

  const tabCounts: Record<ReviewStatusType, number> = {
    PENDING: activeTab === "PENDING" && !isLoading ? rows.length : pendingCount,
    IGNORED: activeTab === "IGNORED" && !isLoading ? rows.length : excludedCount,
    WARNINGS_IGNORED: activeTab === "WARNINGS_IGNORED" && !isLoading ? rows.length : warningsIgnoredCount,
    DELETED: activeTab === "DELETED" && !isLoading ? rows.length : deletedCount,
  };

  const effectivePendingCount = tabCounts.PENDING;

  return (
    <section aria-label="Review Queue" className="pt-6 border-t border-white/10 space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <div className="flex items-center gap-2.5">
            <h2 className="text-base font-semibold text-white tracking-tight">Review Queue</h2>
            {isLoading && <LoadingSpinner size="xs" color="text-amber-400" />}
            {!isLoading && effectivePendingCount > 0 ? (
              <Badge variant="warning" size="md">
                {effectivePendingCount} blocking close
              </Badge>
            ) : !isLoading ? (
              <Badge variant="success" size="md">
                Ready to close
              </Badge>
            ) : null}
          </div>
          <p className="text-xs text-zinc-400 mt-1">
            Inspect receipt proof, allocations, and GL postings, or check multiple rows for inline bulk actions.
          </p>
        </div>

        {effectivePendingCount === 0 && !isLoading && (
          <div className="flex items-center gap-2">
            <Button variant="primary" size="sm" onClick={onOpenPeriodLock}>
              Lock Books
            </Button>
          </div>
        )}
      </div>

      {/* 4 Real Queue Tabs + Filters */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-white/10 pb-3">
        <div role="tablist" aria-label="Review queue buckets" className="flex flex-wrap items-center gap-1.5">
          {QUEUE_TABS.map((tab) => {
            const active = activeTab === tab.id;
            const count = tabCounts[tab.id];
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => {
                  setActiveTab(tab.id);
                  setIssueFilter("ALL");
                  setSelected(new Set());
                  setCurrentPage(1);
                  setError(null);
                  setInfoMessage(null);
                }}
                className={`inline-flex items-center gap-2 px-3 py-1.5 rounded-lg text-xs border transition-colors cursor-pointer ${
                  active
                    ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                    : "text-zinc-300 border-transparent hover:text-white hover:bg-white/[0.04] font-medium"
                }`}
              >
                <span>{tab.label}</span>
                <span
                  className={`px-1.5 py-0.2 rounded-full font-mono text-[10px] border tabular-nums ${
                    count > 0 ? tab.badgeColor : "text-zinc-400 bg-white/5 border-white/10"
                  }`}
                >
                  {count}
                </span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-2 w-full sm:w-auto">
          <div className="inline-flex flex-wrap p-0.5 rounded-lg bg-[#0a0c10] border border-white/10 text-xs max-w-full">
            {(
              [
                { id: "ALL", label: "All" },
                { id: "transaction", label: "Txns" },
                { id: "expense", label: "Expenses" },
                { id: "invoice", label: "Invoices" },
              ] as const
            ).map((rt) => (
              <button
                key={rt.id}
                type="button"
                onClick={() => {
                  setTypeFilter(rt.id);
                  setCurrentPage(1);
                }}
                className={`px-2 py-1 rounded-md transition-colors cursor-pointer ${
                  typeFilter === rt.id ? "bg-white/10 text-white font-medium" : "text-zinc-400 hover:text-zinc-200"
                }`}
              >
                {rt.label}
              </button>
            ))}
          </div>

          {activeTab === "PENDING" && (
            <Select
              aria-label="Filter by issue type"
              autoWidth
              value={issueFilter}
              onChange={(e) => {
                setIssueFilter(e.target.value);
                setCurrentPage(1);
              }}
              className="h-8! min-h-[32px]! py-1! text-xs! bg-[#0a0c10]!"
            >
              <option value="ALL">All Issues</option>
              <option value="CLOSED_PERIOD">Closed Period</option>
              <option value="UNLINKED">Unlinked</option>
              <option value="UNDER_ALLOCATED">Under-Allocated</option>
              <option value="OVER_ALLOCATED">Over-Allocated</option>
              <option value="OVERDUE">Overdue Invoice</option>
              <option value="UNPAID">Unpaid Invoice</option>
            </Select>
          )}

          {activeTab === "IGNORED" && (
            <Select
              aria-label="Filter excluded reason"
              autoWidth
              value={issueFilter}
              onChange={(e) => {
                setIssueFilter(e.target.value);
                setCurrentPage(1);
              }}
              className="h-8! min-h-[32px]! py-1! text-xs! bg-[#0a0c10]!"
            >
              <option value="ALL">All Reasons</option>
              <option value="DUPLICATE">Duplicate</option>
              <option value="PERSONAL">Personal</option>
              <option value="CLOSED_PERIOD">Closed Period</option>
              <option value="OTHER">Other</option>
              <option value="LOCKED">In Locked Period</option>
              <option value="OPEN">In Open Period</option>
            </Select>
          )}

          <Select
            aria-label="Sort review queue"
            autoWidth
            value={sortBy}
            onChange={(e) =>
              setSortBy(e.target.value as "date_desc" | "date_asc" | "amount_desc" | "amount_asc")
            }
            className="h-8! min-h-[32px]! py-1! text-xs! bg-[#0a0c10]!"
          >
            <option value="date_desc">Newest</option>
            <option value="date_asc">Oldest</option>
            <option value="amount_desc">Largest $</option>
            <option value="amount_asc">Smallest $</option>
          </Select>

          <div className="w-full sm:w-48">
            <Input
              type="search"
              aria-label="Filter review queue"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setCurrentPage(1);
              }}
              placeholder="Filter queue…"
              className="h-8! text-xs! bg-[#0a0c10]!"
            />
          </div>
        </div>
      </div>

      {error && (
        <div role="alert" className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300">
          {error}
        </div>
      )}

      {infoMessage && (
        <div role="status" className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300">
          {infoMessage}
        </div>
      )}

      {/* Always-Visible Inline Bulk Action Toolbar */}
      {(!isLoading || rows.length > 0) && (
        <div className="rounded-xl border border-white/10 bg-[#0d1017] px-4 py-3">
          <ReviewBulkToolbar
            activeTab={activeTab}
            accounts={accounts}
            selectAllRef={selectAllRef}
            allPageSelected={allPageSelected}
            onToggleAllPage={toggleAllPage}
            paginatedCount={paginatedRows.length}
            visibleRows={visibleRows}
            selectedRows={selectedRows}
            onSelectAllVisible={() => setSelected(new Set(visibleRows.map((r) => r.key)))}
            onClearSelection={() => setSelected(new Set())}
            isResolving={isResolving}
            canMassAllow={canMassAllow}
            canIgnoreWarnings={canIgnoreWarnings}
            canSendToQueue={canSendToQueue}
            canDirectRestore={canDirectRestore}
            onShowDeleteConfirm={() => setShowDeleteConfirm(true)}
            onShowExcludeModal={() => setShowExcludeModal(true)}
            onShowAllowConfirm={() => setShowAllowConfirm(true)}
            onShowPermanentDeleteConfirm={() => setShowPermanentDeleteConfirm(true)}
            onShowMoveToExcludedModal={() => setShowMoveToExcludedModal(true)}
            onIgnoreWarnings={() => void handleBulkResolve("ignore_warnings")}
            onBatchCategorize={(catId) => void handleBatchCategorize(catId)}
            onMergeExpenses={() => void handleMergeExpenses()}
            onSendToQueue={() => void handleBulkResolve("pending")}
            onRestoreIgnored={() => void handleRestoreIgnored()}
            onRestoreWarnings={() => void handleBulkResolve("restore_warnings")}
            onRestoreDeleted={() => void executeRestoreDeleted()}
            onOpenSingleDrawer={() => {
              if (selectedRows[0]) {
                onInspectRow(selectedRows[0], visibleRows);
              }
            }}
          />
        </div>
      )}

      {/* Queue List */}
      {isLoading && rows.length === 0 ? (
        <div className="rounded-xl border border-white/10 bg-[#0a0c10] py-14 flex flex-col items-center justify-center gap-2 text-xs text-zinc-300">
          <LoadingSpinner size="md" color="text-amber-400" />
          <span>Loading review queue…</span>
        </div>
      ) : paginatedRows.length === 0 ? (
        <div className="rounded-xl border border-white/10 bg-[#0a0c10] px-6 py-10 text-center space-y-2">
          <div className="w-10 h-10 rounded-full bg-emerald-500/15 border border-emerald-500/30 mx-auto flex items-center justify-center text-emerald-400">
            ✓
          </div>
          <div className="text-sm font-medium text-white">
            {activeTab === "PENDING" && rows.length === 0
              ? "All caught up — books are clean"
              : "No items match your current filter"}
          </div>
          <p className="text-xs text-zinc-400 max-w-md mx-auto">
            {activeTab === "PENDING" && rows.length === 0
              ? "All flagged transactions, receipts, and invoices have been reviewed."
              : "Clear your queue filter or switch tabs to view other review records."}
          </p>
          {(typeFilter !== "ALL" || issueFilter !== "ALL" || search) && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setTypeFilter("ALL");
                setIssueFilter("ALL");
                setSearch("");
                setCurrentPage(1);
              }}
            >
              Reset filters
            </Button>
          )}
        </div>
      ) : (
        <>
          <div className="rounded-xl border border-white/10 bg-[#0a0c10] overflow-hidden">
            <div className="divide-y divide-white/[0.08]">
              {paginatedRows.map((row) => {
                const isChecked = selected.has(row.key);
                const reasonLine = row.reason
                  ? `${EXCLUSION_REASON_LABELS[row.reason] || row.reason}${row.note ? ` · ${row.note}` : ""}`
                  : row.daysRemaining !== undefined
                  ? `Deleted · ${row.daysRemaining} day${row.daysRemaining === 1 ? "" : "s"} remaining before purge`
                  : row.hasSuggestions
                  ? "Suggested match ready for review"
                  : row.categoryAccount
                  ? `${row.categoryAccount.code} · ${row.categoryAccount.name}`
                  : row.subtitle || "Needs review";

                return (
                  <div
                    key={row.key}
                    className={`group flex items-center gap-3 px-4 sm:px-5 py-3.5 transition-colors ${
                      focusedRowKey === row.key
                        ? "bg-emerald-500/[0.08] ring-1 ring-inset ring-emerald-500/35"
                        : isChecked
                        ? "bg-emerald-500/[0.05]"
                        : "hover:bg-white/[0.03]"
                    }`}
                  >
                    <input
                      type="checkbox"
                      checked={isChecked}
                      onChange={() => toggleRowSelection(row.key)}
                      aria-label={`Select ${row.title}`}
                      className="w-4 h-4 rounded border-zinc-700 bg-zinc-900 accent-emerald-500 cursor-pointer shrink-0"
                    />

                    <button
                      type="button"
                      onClick={() => onInspectRow(row, visibleRows)}
                      className="flex-1 min-w-0 text-left flex flex-col sm:flex-row sm:items-center justify-between gap-2 sm:gap-3 cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400/70 rounded-lg"
                    >
                      <div className="flex items-center gap-3 min-w-0 flex-1">
                        <span className="w-10 py-1 text-center rounded-md bg-white/[0.04] border border-white/[0.08] font-mono text-[10px] font-semibold text-zinc-400 shrink-0">
                          {row.type === "transaction" ? "TXN" : row.type === "expense" ? "EXP" : "INV"}
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-2 min-w-0">
                            <span className="text-xs sm:text-[13px] font-medium text-white truncate">
                              {row.title}
                            </span>
                            {row.bankAccount && (
                              <span className="hidden md:inline text-[11px] font-mono text-zinc-500 shrink-0">
                                {row.bankAccount.code} · {row.bankAccount.name}
                              </span>
                            )}
                          </div>
                          <div className="text-[11px] text-zinc-400 truncate mt-0.5">{reasonLine}</div>
                        </div>
                      </div>

                      <div className="flex flex-wrap sm:flex-nowrap items-center justify-between sm:justify-end gap-2 sm:gap-4 shrink-0 pl-13 sm:pl-0 sm:ml-auto">
                        <div className="flex items-center gap-1.5 flex-wrap">
                          {row.issues.slice(0, 2).map((tag) => (
                            <Badge key={tag} variant={ISSUE_BADGE_MAP[tag].variant} size="sm">
                              {ISSUE_BADGE_MAP[tag].label}
                            </Badge>
                          ))}
                        </div>

                        <div className="flex items-center gap-3 sm:gap-4 shrink-0 ml-auto sm:ml-0">
                          <span className="text-[11px] font-mono text-zinc-500 tabular-nums sm:w-20 text-right">
                            {formatDate(row.date)}
                          </span>

                          <span
                            className={`text-xs sm:text-[13px] font-mono font-semibold tabular-nums whitespace-nowrap text-right sm:min-w-[6rem] ${
                              row.type === "invoice" || row.amount > 0 ? "text-emerald-400" : "text-zinc-100"
                            }`}
                          >
                            {formatCurrency(row.amount)}
                          </span>

                          <span className="hidden sm:inline-flex items-center gap-1 text-[11px] font-medium text-zinc-500 group-hover:text-emerald-400 group-focus-visible:text-emerald-400 transition-colors w-16 justify-end">
                            <span>Inspect</span>
                            <span className="transition-transform group-hover:translate-x-0.5">→</span>
                          </span>
                        </div>
                      </div>
                    </button>
                  </div>
                );
              })}
            </div>
          </div>

          {totalPages > 1 && (
            <Pagination currentPage={safePage} totalPages={totalPages} onPageChange={setCurrentPage} />
          )}
        </>
      )}

      {/* Confirm & Exclude Modals for Inline Bulk Actions */}
      <ReviewConfirmModals
        totalSelected={totalSelected}
        isResolving={isResolving}
        showAllowConfirm={showAllowConfirm}
        targetOpenDateStr={targetOpenDateStr}
        onCloseAllow={() => setShowAllowConfirm(false)}
        onConfirmAllow={() => void executeAllow()}
        showDeleteConfirm={showDeleteConfirm}
        onCloseDelete={() => setShowDeleteConfirm(false)}
        onConfirmDelete={() => void executeBulkDelete()}
        showPermanentDeleteConfirm={showPermanentDeleteConfirm}
        onClosePermanentDelete={() => setShowPermanentDeleteConfirm(false)}
        onConfirmPermanentDelete={() => void executePermanentDelete()}
        showMoveToExcludedModal={showMoveToExcludedModal}
        moveToExcludedReason={moveToExcludedReason}
        moveToExcludedNote={moveToExcludedNote}
        onMoveToExcludedReasonChange={setMoveToExcludedReason}
        onMoveToExcludedNoteChange={setMoveToExcludedNote}
        onCloseMoveToExcluded={() => {
          setShowMoveToExcludedModal(false);
          setMoveToExcludedReason("");
          setMoveToExcludedNote("");
        }}
        onConfirmMoveToExcluded={() => void executeMoveToExcluded()}
      />

      <ExcludeItemModal
        isOpen={showExcludeModal}
        onClose={() => setShowExcludeModal(false)}
        targets={selectedRows.map((r) => ({ type: r.type, id: r.id }))}
        onExcluded={async () => {
          setShowExcludeModal(false);
          setInfoMessage(`Excluded ${totalSelected} item(s) from the books.`);
          setSelected(new Set());
          await afterBulkAction();
        }}
      />
    </section>
  );
}
