import { useCallback, useEffect, useMemo, useState } from "react";
import {
  getActivityAuditLogDetail,
  getActivityAuditLogs,
  undoActivityAuditLog,
} from "../services/api";
import type { ActivityAuditLog, ActivityAuditLogFilters } from "../types/models";
import { useLiveEvent } from "../utils/useLiveSync";
import { useViewportTier } from "../utils/useViewportTier";
import DatabaseSnapshotsPanel from "./DatabaseSnapshotsPanel";
import { Button } from "./ui/Button";
import { DataTable, type DataTableColumn, type DataTableSortDirection } from "./ui/DataTable";
import { Input } from "./ui/Input";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { Modal } from "./ui/Modal";
import Pagination from "./ui/Pagination";
import { Select } from "./ui/Select";
import { useConfirm } from "./ui/confirmContext";

function getActionBadgeClass(action: string): string {
  const upper = (action || "").toUpperCase();
  if (upper.includes("DELETE") || upper === "WRITE_OFF" || upper === "DISPOSE" || upper === "DEMO_REMOVE") {
    return "bg-rose-500/15 text-rose-300 border-rose-500/30";
  }
  if (upper.includes("EXCLUDE") || upper === "SPLIT" || upper === "MERGE") {
    return "bg-purple-500/15 text-purple-300 border-purple-500/30";
  }
  if (upper.includes("RESTORE") || upper === "VOID" || upper === "REVERSE" || upper === "CANCEL" || upper === "REOPEN") {
    return "bg-amber-500/15 text-amber-300 border-amber-500/30";
  }
  if (upper.includes("CREATE") || upper.includes("SEED") || upper.includes("UPLOAD")) {
    return "bg-emerald-500/15 text-emerald-300 border-emerald-500/30";
  }
  if (upper.includes("LINK") || upper.includes("RECONCILE") || upper.includes("MATCH") || upper.includes("PAY") || upper.includes("SETTLE")) {
    return "bg-cyan-500/15 text-cyan-300 border-cyan-500/30";
  }
  if (upper.includes("UPDATE") || upper.includes("SETTINGS") || upper.includes("RESOLVE") || upper.includes("CATEGORIZE") || upper.includes("APPLY")) {
    return "bg-blue-500/15 text-blue-300 border-blue-500/30";
  }
  return "bg-zinc-500/15 text-zinc-300 border-white/15";
}

function formatJsonBlock(raw?: string): string {
  if (!raw || !raw.trim()) return "";
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}

function formatAuditTimestamp(iso: string): string {
  if (!iso) return "—";
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return iso;
  return dt.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

export default function AuditLogsView({ compact: _compact = false }: { compact?: boolean }) {
  const { confirm } = useConfirm();
  const { isMobile } = useViewportTier();
  const [mobileFiltersOpen, setMobileFiltersOpen] = useState(false);
  const [subTab, setSubTab] = useState<"activity" | "snapshots">("activity");
  const [items, setItems] = useState<ActivityAuditLog[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [totalPages, setTotalPages] = useState(1);
  const [categories, setCategories] = useState<string[]>([]);
  const [actions, setActions] = useState<string[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [undoBanner, setUndoBanner] = useState<{ type: "success" | "error"; text: string } | null>(null);
  const [undoingId, setUndoingId] = useState<number | null>(null);

  const [searchInput, setSearchInput] = useState("");
  const [debouncedSearch, setDebouncedSearch] = useState("");
  const [category, setCategory] = useState("ALL");
  const [action, setAction] = useState("ALL");
  const [outcome, setOutcome] = useState<"ALL" | "SUCCESS" | "FAILED">("ALL");
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");

  const [selectedLog, setSelectedLog] = useState<ActivityAuditLog | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [sortField, setSortField] = useState<string>("timestamp");
  const [sortDirection, setSortDirection] = useState<DataTableSortDirection>("desc");

  const handleSort = useCallback(
    (field: string) => {
      if (sortField === field) {
        setSortDirection((d) => (d === "asc" ? "desc" : "asc"));
      } else {
        setSortField(field);
        setSortDirection(field === "timestamp" || field === "statusCode" ? "desc" : "asc");
      }
    },
    [sortField]
  );

  const sortedItems = useMemo(() => {
    return [...items].sort((a, b) => {
      let cmp = 0;
      switch (sortField) {
        case "timestamp":
          cmp = (new Date(a.createdAt).getTime() || 0) - (new Date(b.createdAt).getTime() || 0);
          break;
        case "action":
          cmp = (a.action || "").localeCompare(b.action || "");
          break;
        case "category":
          cmp = (a.category || "").localeCompare(b.category || "");
          break;
        case "summary":
          cmp = (a.summary || "").localeCompare(b.summary || "");
          break;
        case "endpoint":
          cmp = `${a.method} ${a.path}`.localeCompare(`${b.method} ${b.path}`);
          break;
        case "statusCode":
          cmp = (a.statusCode || 0) - (b.statusCode || 0);
          break;
      }
      if (cmp === 0) cmp = a.id - b.id;
      return sortDirection === "asc" ? cmp : -cmp;
    });
  }, [items, sortField, sortDirection]);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedSearch(searchInput.trim());
      setPage(1);
    }, 220);
    return () => window.clearTimeout(timer);
  }, [searchInput]);

  const filters: ActivityAuditLogFilters = useMemo(
    () => ({
      page,
      limit: 50,
      search: debouncedSearch || undefined,
      category: category !== "ALL" ? category : undefined,
      action: action !== "ALL" ? action : undefined,
      outcome: outcome !== "ALL" ? outcome : undefined,
      startDate: startDate || undefined,
      endDate: endDate || undefined,
    }),
    [page, debouncedSearch, category, action, outcome, startDate, endDate]
  );

  const fetchLogs = useCallback(async () => {
    setIsLoading(true);
    setError(null);
    try {
      const res = await getActivityAuditLogs(filters);
      setItems(res.items || []);
      setTotal(res.total || 0);
      setTotalPages(res.totalPages || 1);
      if (Array.isArray(res.categories)) setCategories(res.categories);
      if (Array.isArray(res.actions)) setActions(res.actions);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load audit logs");
    } finally {
      setIsLoading(false);
    }
  }, [filters]);

  useEffect(() => {
    let active = true;
    void Promise.resolve().then(() => {
      if (active) void fetchLogs();
    });
    return () => {
      active = false;
    };
  }, [fetchLogs]);

  useLiveEvent("AUDIT_LOG_CREATED", () => {
    void fetchLogs();
  });

  const handleInspectRow = async (row: ActivityAuditLog) => {
    setSelectedLog(row);
    setDetailError(null);
    setDetailLoading(true);
    try {
      const full = await getActivityAuditLogDetail(row.id);
      setSelectedLog(full);
    } catch (err) {
      setDetailError(err instanceof Error ? err.message : "Failed to load audit log detail");
    } finally {
      setDetailLoading(false);
    }
  };

  const handleUndoRow = async (row: ActivityAuditLog) => {
    const ok = await confirm({
      title: `Undo "${row.action}" Action?`,
      message: `Revert "${row.summary}"? This will restore the prior state recorded by the Audit Gateway.`,
      confirmText: "Undo Action",
      variant: "primary",
    });
    if (!ok) return;

    setUndoingId(row.id);
    setUndoBanner(null);
    try {
      const res = await undoActivityAuditLog(row.id);
      setUndoBanner({ type: "success", text: res.message || `Undid event #${row.id}` });
      if (selectedLog?.id === row.id) {
        setSelectedLog((prev) => (prev ? { ...prev, undoneAt: res.undoneAt } : null));
      }
      await fetchLogs();
    } catch (err) {
      setUndoBanner({
        type: "error",
        text: err instanceof Error ? err.message : "Failed to undo action",
      });
    } finally {
      setUndoingId(null);
    }
  };

  const hasActiveFilters =
    Boolean(searchInput.trim()) ||
    category !== "ALL" ||
    action !== "ALL" ||
    outcome !== "ALL" ||
    Boolean(startDate) ||
    Boolean(endDate);

  const resetFilters = () => {
    setSearchInput("");
    setDebouncedSearch("");
    setCategory("ALL");
    setAction("ALL");
    setOutcome("ALL");
    setStartDate("");
    setEndDate("");
    setPage(1);
  };

  return (
    <section
      aria-label="Application Audit Logs"
      className="flex-1 flex flex-col min-h-0 overflow-hidden"
    >
      {/* HEADER */}
      <div className="pb-4 mb-4 border-b border-white/10 flex flex-wrap items-center justify-between gap-3 shrink-0">
        <div>
          <div className="flex items-center gap-2.5">
            <h2 className="text-base font-semibold text-white tracking-tight">Audit Logs</h2>
            <span className="px-2 py-0.5 rounded-full bg-white/5 border border-white/10 text-[11px] font-mono text-zinc-300 tabular-nums">
              {total.toLocaleString()} {total === 1 ? "event" : "events"}
            </span>
            <span className="hidden sm:inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full bg-emerald-500/10 border border-emerald-500/25 text-[10px] font-medium text-emerald-300">
              <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 motion-safe:animate-pulse" />
              Gateway Active
            </span>
          </div>
          <p className="text-xs text-zinc-400 mt-0.5">
            Immutable activity trail captured at the backend API gateway.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div
            role="tablist"
            aria-label="Audit logs views"
            className="inline-flex items-center p-0.5 rounded-lg bg-[#0a0c10] border border-white/10"
          >
            <button
              type="button"
              role="tab"
              aria-selected={subTab === "activity"}
              onClick={() => setSubTab("activity")}
              className={`px-3 py-1 rounded-md text-xs font-semibold transition-colors cursor-pointer ${
                subTab === "activity"
                  ? "bg-emerald-500/20 text-emerald-300 border border-emerald-500/30"
                  : "text-zinc-300 hover:text-white border border-transparent"
              }`}
            >
              Activity Log
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={subTab === "snapshots"}
              onClick={() => setSubTab("snapshots")}
              className={`px-3 py-1 rounded-md text-xs font-semibold transition-colors cursor-pointer ${
                subTab === "snapshots"
                  ? "bg-emerald-500/20 text-emerald-300 border border-emerald-500/30"
                  : "text-zinc-300 hover:text-white border border-transparent"
              }`}
            >
              Database Snapshots
            </button>
          </div>
        </div>
      </div>

      <div className="flex-1 flex flex-col min-h-0 overflow-hidden rounded-xl border border-white/10 bg-[#0a0c10]">

      {subTab === "snapshots" ? (
        <DatabaseSnapshotsPanel />
      ) : (
        <>
          {undoBanner && (
            <div
              role="status"
              className={`mx-5 mt-3 px-3 py-2 rounded-lg text-xs border flex items-center justify-between gap-2 shrink-0 ${
                undoBanner.type === "error"
                  ? "bg-rose-500/10 border-rose-500/30 text-rose-300"
                  : "bg-emerald-500/10 border-emerald-500/30 text-emerald-300"
              }`}
            >
              <span>{undoBanner.text}</span>
              <button
                type="button"
                onClick={() => setUndoBanner(null)}
                className="text-current opacity-70 hover:opacity-100 cursor-pointer"
                aria-label="Dismiss notification"
              >
                ×
              </button>
            </div>
          )}

      {/* FILTER BAR */}
      <div className="px-3 sm:px-5 py-2.5 sm:py-3 border-b border-white/[0.08] bg-[#07080b] flex flex-wrap items-end gap-2.5 sm:gap-3 shrink-0">
        <div className="flex items-center gap-2 w-full sm:w-auto">
          <div className="flex-1 min-w-[160px] sm:flex-initial sm:w-64">
            <Input
              aria-label="Search audit logs"
              placeholder="Search summary, path, ID..."
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              className="h-8 text-xs"
              icon={
                <svg className="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
                </svg>
              }
            />
          </div>
          {isMobile && (
            <Button
              type="button"
              variant="secondary"
              size="sm"
              aria-expanded={mobileFiltersOpen}
              onClick={() => setMobileFiltersOpen((v) => !v)}
              className="h-8 shrink-0 text-xs"
            >
              {mobileFiltersOpen ? "Filters ▴" : "Filters ▾"}
            </Button>
          )}
        </div>

        {(!isMobile || mobileFiltersOpen) && (
          <>
            <div className="w-full sm:w-40">
              <Select
                aria-label="Filter by category"
                value={category}
                onChange={(e) => {
                  setCategory(e.target.value);
                  setPage(1);
                }}
                className="h-8 text-xs"
              >
                <option value="ALL">All Categories</option>
                {categories.map((cat) => (
                  <option key={cat} value={cat}>
                    {cat}
                  </option>
                ))}
              </Select>
            </div>

            <div className="w-full sm:w-40">
              <Select
                aria-label="Filter by action"
                value={action}
                onChange={(e) => {
                  setAction(e.target.value);
                  setPage(1);
                }}
                className="h-8 text-xs"
              >
                <option value="ALL">All Actions</option>
                {actions.map((act) => (
                  <option key={act} value={act}>
                    {act}
                  </option>
                ))}
              </Select>
            </div>

            <div
              role="group"
              aria-label="Filter by outcome"
              className="inline-flex items-center p-0.5 rounded-lg bg-white/[0.04] border border-white/10 h-8"
            >
              {(["ALL", "SUCCESS", "FAILED"] as const).map((opt) => (
                <button
                  key={opt}
                  type="button"
                  onClick={() => {
                    setOutcome(opt);
                    setPage(1);
                  }}
                  aria-pressed={outcome === opt}
                  className={`px-2.5 py-1 rounded-md text-[11px] font-medium transition-colors cursor-pointer ${
                    outcome === opt
                      ? opt === "FAILED"
                        ? "bg-rose-500/20 text-rose-300 border border-rose-500/30"
                        : "bg-emerald-500/20 text-emerald-300 border border-emerald-500/30"
                      : "text-zinc-400 hover:text-white border border-transparent"
                  }`}
                >
                  {opt === "ALL" ? "All" : opt === "SUCCESS" ? "Success" : "Failed"}
                </button>
              ))}
            </div>

            <div className="flex flex-wrap items-center gap-2 w-full sm:w-auto">
              <input
                aria-label="Audit logs start date"
                type="date"
                value={startDate}
                onChange={(e) => {
                  setStartDate(e.target.value);
                  setPage(1);
                }}
                className="h-8 flex-1 min-w-[130px] sm:flex-initial bg-white/5 border border-white/10 rounded-lg px-2.5 text-xs text-zinc-300 font-mono focus:outline-none focus:border-emerald-500/60"
              />
              <span className="text-zinc-500 text-xs">to</span>
              <input
                aria-label="Audit logs end date"
                type="date"
                value={endDate}
                onChange={(e) => {
                  setEndDate(e.target.value);
                  setPage(1);
                }}
                className="h-8 flex-1 min-w-[130px] sm:flex-initial bg-white/5 border border-white/10 rounded-lg px-2.5 text-xs text-zinc-300 font-mono focus:outline-none focus:border-emerald-500/60"
              />
            </div>

            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={resetFilters}
              disabled={!hasActiveFilters}
              className="h-8"
            >
              Reset Filters
            </Button>
          </>
        )}
      </div>

      {/* CONTENT TABLE */}
      <div className="flex-1 overflow-auto custom-scrollbar">
        {error ? (
          <div className="m-5 p-4 rounded-xl bg-rose-500/10 border border-rose-500/25 text-xs text-rose-300 flex items-center justify-between">
            <span>{error}</span>
            <Button type="button" variant="secondary" size="sm" onClick={() => void fetchLogs()}>
              Retry
            </Button>
          </div>
        ) : isLoading && items.length === 0 ? (
          <div className="flex flex-col items-center justify-center py-20 gap-3 text-zinc-400 text-xs">
            <LoadingSpinner size="md" color="text-emerald-400" />
            <span>Loading audit logs...</span>
          </div>
        ) : items.length === 0 ? (
          <div className="flex flex-col items-center justify-center py-20 px-6 text-center">
            <div className="w-11 h-11 rounded-xl bg-white/5 border border-white/10 flex items-center justify-center text-zinc-400 mb-3">
              <svg className="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z" />
              </svg>
            </div>
            <p className="text-sm font-medium text-zinc-200">No audit log events found</p>
            <p className="text-xs text-zinc-500 mt-1 max-w-md">
              {hasActiveFilters
                ? "Try clearing or adjusting your search and filter criteria."
                : "Actions like creating expenses, editing transactions, deleting items, or changing settings will appear here automatically."}
            </p>
          </div>
        ) : (
          <DataTable
            columns={
              [
                {
                  key: "timestamp",
                  label: "Timestamp",
                  sortable: true,
                  cellClassName: "text-zinc-300 font-mono text-[11px] whitespace-nowrap tabular-nums",
                  render: (row) => formatAuditTimestamp(row.createdAt),
                },
                {
                  key: "action",
                  label: "Action",
                  sortable: true,
                  cellClassName: "whitespace-nowrap",
                  render: (row) => (
                    <span
                      className={`inline-flex items-center px-2 py-0.5 rounded-md border text-[10px] font-bold tracking-wide ${getActionBadgeClass(
                        row.action
                      )}`}
                    >
                      {row.action}
                    </span>
                  ),
                },
                {
                  key: "category",
                  label: "Category",
                  sortable: true,
                  cellClassName: "whitespace-nowrap font-mono text-[11px] text-zinc-400",
                  render: (row) => row.category,
                },
                {
                  key: "summary",
                  label: "Summary",
                  sortable: true,
                  cellClassName: "text-zinc-100 max-w-md",
                  render: (row) => (
                    <>
                      <div className="truncate font-medium">{row.summary}</div>
                      {row.entityType && (
                        <div className="text-[10px] text-zinc-500 font-mono truncate">
                          {row.entityType}
                          {row.entityId ? ` • ${row.entityId}` : ""}
                          {row.actor ? ` • ${row.actor}` : ""}
                        </div>
                      )}
                    </>
                  ),
                },
                {
                  key: "endpoint",
                  label: "Endpoint",
                  sortable: true,
                  headerClassName: "hidden lg:table-cell",
                  cellClassName: "hidden lg:table-cell whitespace-nowrap font-mono text-[11px] text-zinc-400",
                  render: (row) => (
                    <>
                      <span className="text-zinc-500 mr-1.5">{row.method}</span>
                      <span>{row.path}</span>
                    </>
                  ),
                },
                {
                  key: "statusCode",
                  label: "Status",
                  sortable: true,
                  align: "right",
                  cellClassName: "whitespace-nowrap font-mono text-[11px] tabular-nums",
                  render: (row) => (
                    <>
                      <span
                        className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded border ${
                          row.outcome === "FAILED" || row.statusCode >= 400
                            ? "bg-rose-500/10 text-rose-300 border-rose-500/25"
                            : "bg-emerald-500/10 text-emerald-300 border-emerald-500/25"
                        }`}
                      >
                        {row.statusCode}
                      </span>
                      <span className="text-zinc-500 ml-1.5 text-[10px]">{row.durationMs}ms</span>
                    </>
                  ),
                },
                {
                  key: "actions",
                  label: "Actions",
                  align: "right",
                  cellClassName: "whitespace-nowrap",
                  render: (row) => (
                    <div className="inline-flex items-center gap-1.5">
                      {row.undoneAt ? (
                        <span className="px-2 py-0.5 rounded-md bg-amber-500/15 text-amber-300 border border-amber-500/30 text-[10px] font-semibold">
                          Undone
                        </span>
                      ) : row.undoable && row.outcome === "SUCCESS" ? (
                        <Button
                          type="button"
                          variant="warning"
                          size="sm"
                          isLoading={undoingId === row.id}
                          onClick={(e) => {
                            e.stopPropagation();
                            void handleUndoRow(row);
                          }}
                        >
                          Undo
                        </Button>
                      ) : null}
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        onClick={(e) => {
                          e.stopPropagation();
                          void handleInspectRow(row);
                        }}
                      >
                        Details
                      </Button>
                    </div>
                  ),
                },
              ] satisfies DataTableColumn<ActivityAuditLog>[]
            }
            data={sortedItems}
            rowKey={(row) => row.id}
            onRowClick={(row) => void handleInspectRow(row)}
            mobileCardRender={(row) => (
              <div
                onClick={() => void handleInspectRow(row)}
                className="p-3.5 space-y-2 text-xs cursor-pointer hover:bg-white/[0.03] transition-colors"
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-center gap-1.5 flex-wrap min-w-0">
                    <span
                      className={`inline-flex items-center px-2 py-0.5 rounded-md border text-[10px] font-bold tracking-wide ${getActionBadgeClass(
                        row.action
                      )}`}
                    >
                      {row.action}
                    </span>
                    <span className="font-mono text-[10px] text-zinc-400">{row.category}</span>
                  </div>
                  <div className="font-mono text-[10px] tabular-nums shrink-0 whitespace-nowrap">
                    <span
                      className={`inline-flex items-center px-1.5 py-0.5 rounded border ${
                        row.outcome === "FAILED" || row.statusCode >= 400
                          ? "bg-rose-500/10 text-rose-300 border-rose-500/25"
                          : "bg-emerald-500/10 text-emerald-300 border-emerald-500/25"
                      }`}
                    >
                      {row.statusCode}
                    </span>
                    <span className="text-zinc-500 ml-1">{row.durationMs}ms</span>
                  </div>
                </div>
                <div className="font-medium text-zinc-100 break-words">{row.summary}</div>
                <div className="text-[10px] text-zinc-500 font-mono break-words">
                  {formatAuditTimestamp(row.createdAt)}
                  {row.entityType ? ` · ${row.entityType}` : ""}
                  {row.entityId ? ` #${row.entityId}` : ""}
                </div>
                <div className="flex items-center justify-end gap-1.5 pt-1 border-t border-white/[0.06]">
                  {row.undoneAt ? (
                    <span className="px-2 py-0.5 rounded-md bg-amber-500/15 text-amber-300 border border-amber-500/30 text-[10px] font-semibold">
                      Undone
                    </span>
                  ) : row.undoable && row.outcome === "SUCCESS" ? (
                    <Button
                      type="button"
                      variant="warning"
                      size="sm"
                      isLoading={undoingId === row.id}
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleUndoRow(row);
                      }}
                    >
                      Undo
                    </Button>
                  ) : null}
                  <Button
                    type="button"
                    variant="secondary"
                    size="sm"
                    onClick={(e) => {
                      e.stopPropagation();
                      void handleInspectRow(row);
                    }}
                  >
                    Details
                  </Button>
                </div>
              </div>
            )}
            sortField={sortField}
            sortDirection={sortDirection}
            onSort={handleSort}
            wrapperClassName="border-0 rounded-none bg-transparent"
          />
        )}
      </div>

      {/* PAGINATION FOOTER */}
      <div className="px-3 sm:px-5 py-2 border-t border-white/10 bg-[#08090c] flex flex-wrap items-center justify-between gap-2 sm:gap-3 shrink-0">
        <span className="text-xs font-mono text-zinc-400 tabular-nums">
          Page {page} of {totalPages} • {total.toLocaleString()} total
        </span>
        <Pagination
          currentPage={page}
          totalPages={totalPages}
          onPageChange={setPage}
          className="mt-0 py-0"
        />
      </div>
        </>
      )}
      </div>

      {/* DETAIL INSPECTOR MODAL */}
      <Modal
        isOpen={Boolean(selectedLog)}
        onClose={() => setSelectedLog(null)}
        maxWidth="2xl"
        title={
          selectedLog ? (
            <div className="flex items-center gap-2.5">
              <span
                className={`px-2 py-0.5 rounded-md border text-[10px] font-bold ${getActionBadgeClass(
                  selectedLog.action
                )}`}
              >
                {selectedLog.action}
              </span>
              <span className="text-sm font-semibold text-white truncate">
                Audit Event #{selectedLog.id}
              </span>
            </div>
          ) : (
            "Audit Event"
          )
        }
        footer={
          <div className="flex items-center justify-end gap-2">
            {selectedLog && !selectedLog.undoneAt && selectedLog.undoable && selectedLog.outcome === "SUCCESS" && (
              <Button
                type="button"
                variant="warning"
                size="sm"
                isLoading={undoingId === selectedLog.id}
                onClick={() => void handleUndoRow(selectedLog)}
              >
                Undo Action
              </Button>
            )}
            <Button type="button" variant="secondary" size="sm" onClick={() => setSelectedLog(null)}>
              Close
            </Button>
          </div>
        }
      >
        {selectedLog && (
          <div className="space-y-4 text-xs">
            <div className="p-3 rounded-xl bg-white/[0.03] border border-white/10">
              <div className="text-sm font-semibold text-white">{selectedLog.summary}</div>
              <div className="text-[11px] text-zinc-400 font-mono mt-1">
                {selectedLog.method} {selectedLog.path}
              </div>
            </div>

            {detailError && (
              <div className="p-2.5 rounded-lg bg-rose-500/10 border border-rose-500/25 text-rose-300">
                {detailError}
              </div>
            )}

            <div className="grid grid-cols-1 min-[360px]:grid-cols-2 sm:grid-cols-3 gap-3 p-3 rounded-xl bg-black/40 border border-white/[0.08]">
              <div>
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Timestamp</div>
                <div className="font-mono text-zinc-200 mt-0.5">
                  {formatAuditTimestamp(selectedLog.createdAt)}
                </div>
              </div>
              <div>
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Outcome</div>
                <div
                  className={`font-semibold mt-0.5 ${
                    selectedLog.outcome === "FAILED" ? "text-rose-400" : "text-emerald-400"
                  }`}
                >
                  {selectedLog.outcome} ({selectedLog.statusCode})
                </div>
              </div>
              <div>
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Duration</div>
                <div className="font-mono text-zinc-200 mt-0.5">{selectedLog.durationMs} ms</div>
              </div>
              <div>
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Category</div>
                <div className="font-mono text-zinc-200 mt-0.5">{selectedLog.category}</div>
              </div>
              <div>
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Entity</div>
                <div className="font-mono text-zinc-200 mt-0.5">
                  {selectedLog.entityType || "—"}
                  {selectedLog.entityId ? ` #${selectedLog.entityId}` : ""}
                </div>
              </div>
              <div>
                <div className="text-[10px] uppercase tracking-wider text-zinc-500">Actor / IP</div>
                <div className="font-mono text-zinc-200 mt-0.5">
                  {selectedLog.actor || "User"} • {selectedLog.ipAddress || "—"}
                </div>
              </div>
            </div>

            {detailLoading ? (
              <div className="flex items-center gap-2 text-zinc-400 py-4">
                <LoadingSpinner size="sm" color="text-emerald-400" />
                <span>Loading captured payloads...</span>
              </div>
            ) : (
              <>
                <div>
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-400 mb-1.5">
                    Request Payload
                  </div>
                  <pre className="p-3 rounded-xl bg-black/60 border border-white/10 text-[11px] font-mono text-zinc-300 overflow-x-auto max-h-48 custom-scrollbar whitespace-pre-wrap break-all">
                    {formatJsonBlock(selectedLog.requestBody) || "(empty body)"}
                  </pre>
                </div>

                <div>
                  <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-400 mb-1.5">
                    Response Payload
                  </div>
                  <pre className="p-3 rounded-xl bg-black/60 border border-white/10 text-[11px] font-mono text-zinc-300 overflow-x-auto max-h-48 custom-scrollbar whitespace-pre-wrap break-all">
                    {formatJsonBlock(selectedLog.responseBody) || "(empty response)"}
                  </pre>
                </div>

                {selectedLog.beforeSnapshotJson && (
                  <div>
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-400 mb-1.5">
                      Before Snapshot (Undo State)
                    </div>
                    <pre className="p-3 rounded-xl bg-black/60 border border-white/10 text-[11px] font-mono text-zinc-300 overflow-x-auto max-h-40 custom-scrollbar whitespace-pre-wrap break-all">
                      {formatJsonBlock(selectedLog.beforeSnapshotJson)}
                    </pre>
                  </div>
                )}

                {selectedLog.metadataJson && (
                  <div>
                    <div className="text-[10px] font-bold uppercase tracking-wider text-zinc-400 mb-1.5">
                      Gateway Metadata
                    </div>
                    <pre className="p-3 rounded-xl bg-black/60 border border-white/10 text-[11px] font-mono text-zinc-300 overflow-x-auto max-h-36 custom-scrollbar whitespace-pre-wrap break-all">
                      {formatJsonBlock(selectedLog.metadataJson)}
                    </pre>
                  </div>
                )}
              </>
            )}
          </div>
        )}
      </Modal>
    </section>
  );
}
