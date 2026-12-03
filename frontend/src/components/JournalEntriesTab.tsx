import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import {
  ApiError,
  createManualJournalEntry,
  getJournalEntries,
  reverseManualJournalEntry,
  updateManualJournalEntry,
  voidManualJournalEntry,
} from "../services/api";
import type { ChartAccount, JournalEntry, ManualJournalEntryInput } from "../types/models";
import { getGroupedAccounts } from "../utils/accountHierarchy";
import { formatDateMMDDYYYY, toLocalISODate } from "../utils/dateUtils";
import { formatCurrency, toCents } from "../utils/formatCurrency";
import { Badge } from "./ui/Badge";
import { Button } from "./ui/Button";
import { useConfirm } from "./ui/confirmContext";
import { Input } from "./ui/Input";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { Modal } from "./ui/Modal";
import { Select } from "./ui/Select";
import { RecordAuditHistoryPanel } from "./detail-drawer/RecordAuditHistoryPanel";

interface JournalEntriesTabProps {
  accounts: ChartAccount[];
  booksClosedDate?: string;
  onUpdated?: () => void;
  initialAdjustingDraft?: { memo: string; date?: string } | null;
}

interface EditableJournalLine {
  chartAccountId: string;
  debit: string;
  credit: string;
  description: string;
  vendorOrClient: string;
}

interface EditorState {
  mode: "create" | "edit";
  entryId?: number;
  entryNumber?: string;
  entryDate: string;
  memo: string;
  sourceType: "MANUAL" | "OPENING_BALANCE";
  basisScope: "BOTH" | "ACCRUAL_ONLY" | "CASH_ONLY";
  isAdjusting: boolean;
  autoReverseDate: string;
  lines: EditableJournalLine[];
}

const SOURCE_OPTIONS = [
  "ALL",
  "MANUAL",
  "OPENING_BALANCE",
  "YEAR_END_CLOSE",
  "ACCRUAL_SCHEDULE",
  "DEPRECIATION",
  "LOAN_PAYMENT",
  "AUTO_REVERSE",
] as const;

function emptyLine(): EditableJournalLine {
  return { chartAccountId: "", debit: "", credit: "", description: "", vendorOrClient: "" };
}

function getApiErrMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    const msg = err.data?.error;
    if (typeof msg === "string" && msg.trim()) return msg;
  }
  return err instanceof Error && err.message ? err.message : fallback;
}

function toIsoDateOnly(val?: string | null): string {
  if (!val) return "";
  return val.length >= 10 ? val.slice(0, 10) : val;
}

export function JournalEntriesTab({
  accounts,
  booksClosedDate,
  onUpdated,
  initialAdjustingDraft,
}: JournalEntriesTabProps) {
  const { confirm, alert } = useConfirm();
  const [entries, setEntries] = useState<JournalEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // Filters
  const [search, setSearch] = useState("");
  const [sourceFilter, setSourceFilter] = useState<string>("ALL");
  const [statusFilter, setStatusFilter] = useState<string>("ALL");
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");

  // Expanded rows
  const [expandedIds, setExpandedIds] = useState<Set<number>>(new Set());

  // Editor modal state (lazily supports initialAdjustingDraft without synchronous effect setState)
  const [editor, setEditor] = useState<EditorState | null>(() => {
    if (!initialAdjustingDraft) return null;
    return {
      mode: "create",
      entryDate: initialAdjustingDraft.date || toLocalISODate(new Date()),
      memo: initialAdjustingDraft.memo || "",
      sourceType: "MANUAL",
      basisScope: "BOTH",
      isAdjusting: true,
      autoReverseDate: "",
      lines: [emptyLine(), emptyLine()],
    };
  });
  const [saving, setSaving] = useState(false);

  // Reverse modal state
  const [reversingEntry, setReversingEntry] = useState<JournalEntry | null>(null);
  const [reversalDate, setReversalDate] = useState(() => toLocalISODate(new Date()));
  const [actingId, setActingId] = useState<number | null>(null);

  const accountGroups = useMemo(
    () => getGroupedAccounts(accounts, ["ASSET", "LIABILITY", "EQUITY", "REVENUE", "EXPENSE"]),
    [accounts]
  );

  const loadEntries = useCallback(async () => {
    if (typeof getJournalEntries !== "function") {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const list = await getJournalEntries({
        startDate: startDate || undefined,
        endDate: endDate || undefined,
        sourceType: sourceFilter !== "ALL" ? sourceFilter : undefined,
        status: statusFilter !== "ALL" ? statusFilter : "ALL",
        search: search.trim() || undefined,
        limit: 200,
      });
      setEntries(Array.isArray(list) ? list : []);
    } catch (err) {
      setError(getApiErrMessage(err, "Failed to load journal entries"));
    } finally {
      setLoading(false);
    }
  }, [startDate, endDate, sourceFilter, statusFilter, search]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) {
        void loadEntries();
      }
    });
    return () => {
      cancelled = true;
    };
  }, [loadEntries]);

  const filteredEntries = useMemo(() => {
    const q = search.trim().toLowerCase();
    return entries.filter((je) => {
      if (sourceFilter !== "ALL" && (je.sourceType || "").toUpperCase() !== sourceFilter) {
        return false;
      }
      if (statusFilter !== "ALL" && (je.status || "").toUpperCase() !== statusFilter) {
        return false;
      }
      const iso = toIsoDateOnly(je.entryDate);
      if (startDate && iso && iso < startDate) return false;
      if (endDate && iso && iso > endDate) return false;
      if (q) {
        const hay = `${je.entryNumber || ""} ${je.memo || ""} ${je.description || ""}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [entries, search, sourceFilter, statusFilter, startDate, endDate]);

  const toggleExpand = (id: number) => {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const openCreateModal = () => {
    setEditor({
      mode: "create",
      entryDate: toLocalISODate(new Date()),
      memo: "",
      sourceType: "MANUAL",
      basisScope: "BOTH",
      isAdjusting: false,
      autoReverseDate: "",
      lines: [emptyLine(), emptyLine()],
    });
  };

  const openEditModal = (je: JournalEntry) => {
    const mappedLines: EditableJournalLine[] = (je.lines || []).map((l) => ({
      chartAccountId: l.chartAccountId ? String(l.chartAccountId) : "",
      debit: l.debit > 0 ? l.debit.toFixed(2) : "",
      credit: l.credit > 0 ? l.credit.toFixed(2) : "",
      description: l.description || "",
      vendorOrClient: l.vendorOrClient || "",
    }));
    while (mappedLines.length < 2) mappedLines.push(emptyLine());
    setEditor({
      mode: "edit",
      entryId: je.id,
      entryNumber: je.entryNumber,
      entryDate: toIsoDateOnly(je.entryDate) || toLocalISODate(new Date()),
      memo: je.memo || je.description || "",
      sourceType: je.sourceType === "OPENING_BALANCE" ? "OPENING_BALANCE" : "MANUAL",
      basisScope:
        je.basisScope === "ACCRUAL_ONLY" || je.basisScope === "CASH_ONLY" ? je.basisScope : "BOTH",
      isAdjusting: Boolean(je.isAdjusting),
      autoReverseDate: toIsoDateOnly(je.autoReverseDate),
      lines: mappedLines,
    });
  };

  const editorMetrics = useMemo(() => {
    if (!editor) {
      return { drCents: 0, crCents: 0, diffCents: 0, validLineCount: 0, canSubmit: false };
    }
    let drCents = 0;
    let crCents = 0;
    let validLineCount = 0;
    for (const l of editor.lines) {
      const dr = toCents(Number(l.debit) || 0);
      const cr = toCents(Number(l.credit) || 0);
      drCents += dr;
      crCents += cr;
      if (l.chartAccountId && (dr > 0 || cr > 0) && !(dr > 0 && cr > 0)) {
        validLineCount += 1;
      }
    }
    const diffCents = Math.abs(drCents - crCents);
    const canSubmit =
      Boolean(editor.entryDate) &&
      editor.memo.trim().length > 0 &&
      validLineCount >= 2 &&
      drCents > 0 &&
      drCents === crCents;
    return { drCents, crCents, diffCents, validLineCount, canSubmit };
  }, [editor]);

  const handleSaveEditor = async () => {
    if (!editor || !editorMetrics.canSubmit) return;
    setSaving(true);
    try {
      const payload: ManualJournalEntryInput = {
        entryDate: editor.entryDate,
        memo: editor.memo.trim(),
        sourceType: editor.sourceType,
        basisScope: editor.basisScope,
        isAdjusting: editor.isAdjusting,
        autoReverseDate: editor.autoReverseDate || undefined,
        lines: editor.lines
          .filter((l) => l.chartAccountId && (toCents(Number(l.debit) || 0) > 0 || toCents(Number(l.credit) || 0) > 0))
          .map((l) => ({
            chartAccountId: Number(l.chartAccountId),
            debit: Number(l.debit) || 0,
            credit: Number(l.credit) || 0,
            description: l.description.trim() || undefined,
            vendorOrClient: l.vendorOrClient.trim() || undefined,
          })),
      };
      if (editor.mode === "edit" && editor.entryId) {
        await updateManualJournalEntry(editor.entryId, payload);
      } else {
        await createManualJournalEntry(payload);
      }
      setEditor(null);
      await loadEntries();
      onUpdated?.();
    } catch (err) {
      await alert({
        title: "Save Failed",
        message: getApiErrMessage(err, "Failed to save journal entry"),
        variant: "danger",
      });
    } finally {
      setSaving(false);
    }
  };

  const handleVoid = async (je: JournalEntry) => {
    const ok = await confirm({
      title: "Void Journal Entry",
      message: `Void ${je.entryNumber || `JE-${je.id}`}? Its lines will remain on record as VOIDED for audit traceability.`,
      confirmText: "Void Entry",
      variant: "danger",
    });
    if (!ok) return;
    setActingId(je.id);
    try {
      await voidManualJournalEntry(je.id);
      await loadEntries();
      onUpdated?.();
    } catch (err) {
      await alert({
        title: "Void Failed",
        message: getApiErrMessage(err, "Failed to void journal entry"),
        variant: "danger",
      });
    } finally {
      setActingId(null);
    }
  };

  const handleConfirmReverse = async () => {
    if (!reversingEntry) return;
    setActingId(reversingEntry.id);
    try {
      await reverseManualJournalEntry(reversingEntry.id, reversalDate || undefined);
      setReversingEntry(null);
      await loadEntries();
      onUpdated?.();
    } catch (err) {
      await alert({
        title: "Reverse Failed",
        message: getApiErrMessage(err, "Failed to create reversing journal entry"),
        variant: "danger",
      });
    } finally {
      setActingId(null);
    }
  };

  return (
    <section className="space-y-4">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 pb-3 border-b border-white/10">
        <div>
          <h2 className="text-base font-semibold text-white tracking-tight">
            Journal Entries (General Ledger)
          </h2>
          <p className="text-xs text-zinc-400 mt-0.5">
            Create adjusting, opening balance, and multi-line manual journal entries or inspect posted GL entries.
          </p>
        </div>
        <Button onClick={openCreateModal}>+ New Journal Entry</Button>
      </div>

      {/* Filters */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-2.5">
        <Input
          aria-label="Search journal entries"
          placeholder="Search entry # or memo…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <Select
          aria-label="Source filter"
          value={sourceFilter}
          onChange={(e) => setSourceFilter(e.target.value)}
        >
          {SOURCE_OPTIONS.map((src) => (
            <option key={src} value={src}>
              {src === "ALL" ? "All Sources" : src}
            </option>
          ))}
        </Select>
        <Select
          aria-label="Status filter"
          value={statusFilter}
          onChange={(e) => setStatusFilter(e.target.value)}
        >
          <option value="ALL">All Statuses</option>
          <option value="POSTED">POSTED</option>
          <option value="VOIDED">VOIDED</option>
        </Select>
        <Input
          aria-label="Start date"
          type="date"
          value={startDate}
          onChange={(e) => setStartDate(e.target.value)}
        />
        <Input
          aria-label="End date"
          type="date"
          value={endDate}
          onChange={(e) => setEndDate(e.target.value)}
        />
      </div>

      {error && (
        <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
          {error}
        </div>
      )}

      {loading ? (
        <div className="py-12 flex items-center justify-center gap-2 text-xs text-zinc-400">
          <LoadingSpinner size="md" />
          <span>Loading journal entries…</span>
        </div>
      ) : filteredEntries.length === 0 ? (
        <div className="rounded-xl border border-white/10 bg-[#0a0c10] py-10 text-center text-xs text-zinc-500">
          No journal entries match the selected filters.
        </div>
      ) : (
        <div className="rounded-xl border border-white/10 bg-[#0a0c10] overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="bg-white/[0.03] text-[11px] uppercase tracking-wider text-zinc-400 border-b border-white/10">
                <tr>
                  <th className="px-3 py-2.5">Entry #</th>
                  <th className="px-3 py-2.5">Date</th>
                  <th className="px-3 py-2.5">Tags &amp; Status</th>
                  <th className="px-3 py-2.5">Memo</th>
                  <th className="px-3 py-2.5 text-right">Total Debits</th>
                  <th className="px-3 py-2.5 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/[0.06]">
                {filteredEntries.map((je) => {
                  const totalDebits = (je.lines || []).reduce((s, l) => s + (l.debit || 0), 0);
                  const isExpanded = expandedIds.has(je.id);
                  const isEditableSource =
                    je.sourceType === "MANUAL" || je.sourceType === "OPENING_BALANCE";
                  const entryIso = toIsoDateOnly(je.entryDate);
                  const isClosed = Boolean(booksClosedDate && entryIso && entryIso <= booksClosedDate);
                  const isVoided = (je.status || "").toUpperCase() === "VOIDED";
                  const disabledReason = isVoided
                    ? "Already voided"
                    : isClosed
                    ? `Period locked through ${booksClosedDate}`
                    : undefined;

                  return (
                    <Fragment key={je.id}>
                      <tr className="hover:bg-white/[0.02]">
                        <td className="px-3 py-2.5 font-mono font-semibold text-white whitespace-nowrap">
                          <button
                            type="button"
                            onClick={() => toggleExpand(je.id)}
                            className="inline-flex items-center gap-1.5 hover:text-emerald-300 cursor-pointer"
                            aria-expanded={isExpanded}
                          >
                            <span className="text-[10px] text-zinc-400">{isExpanded ? "▼" : "▶"}</span>
                            <span>{je.entryNumber || `JE-${je.id}`}</span>
                          </button>
                        </td>
                        <td className="px-3 py-2.5 font-mono text-zinc-300 whitespace-nowrap">
                          {formatDateMMDDYYYY(je.entryDate)}
                        </td>
                        <td className="px-3 py-2.5">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <Badge variant="neutral" size="sm">
                              {je.sourceType || "MANUAL"}
                            </Badge>
                            {je.isAdjusting && (
                              <Badge variant="info" size="sm">
                                Adjusting
                              </Badge>
                            )}
                            {je.autoReverseDate && (
                              <Badge variant="warning" size="sm">
                                Auto-Reverse {toIsoDateOnly(je.autoReverseDate)}
                              </Badge>
                            )}
                            <Badge
                              variant={
                                isVoided
                                  ? "danger"
                                  : je.status === "UNCATEGORIZED"
                                  ? "warning"
                                  : "success"
                              }
                              size="sm"
                            >
                              {je.status || "POSTED"}
                            </Badge>
                            {isClosed && (
                              <Badge variant="warning" size="sm">
                                Closed Period
                              </Badge>
                            )}
                          </div>
                        </td>
                        <td className="px-3 py-2.5 text-zinc-200 max-w-xs truncate">
                          {je.memo || je.description || "—"}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono tabular-nums text-emerald-300 whitespace-nowrap">
                          {formatCurrency(totalDebits)}
                        </td>
                        <td className="px-3 py-2.5 text-right whitespace-nowrap">
                          <div className="inline-flex items-center gap-1.5">
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() => toggleExpand(je.id)}
                            >
                              {isExpanded ? "Hide" : "Lines"}
                            </Button>
                            {isEditableSource && (
                              <>
                                <Button
                                  variant="secondary"
                                  size="sm"
                                  disabled={isClosed || isVoided || actingId === je.id}
                                  title={disabledReason}
                                  onClick={() => openEditModal(je)}
                                >
                                  Edit
                                </Button>
                                <Button
                                  variant="secondary"
                                  size="sm"
                                  disabled={isClosed || isVoided || actingId === je.id}
                                  title={disabledReason}
                                  onClick={() => {
                                    setReversingEntry(je);
                                    setReversalDate(toLocalISODate(new Date()));
                                  }}
                                >
                                  Reverse
                                </Button>
                                <Button
                                  variant="danger"
                                  size="sm"
                                  disabled={isClosed || isVoided || actingId === je.id}
                                  title={disabledReason}
                                  onClick={() => void handleVoid(je)}
                                >
                                  Void
                                </Button>
                              </>
                            )}
                          </div>
                        </td>
                      </tr>

                      {isExpanded && (
                        <tr key={`${je.id}-lines`} className="bg-black/40">
                          <td colSpan={6} className="px-4 py-3">
                            <div className="rounded-lg border border-white/[0.08] overflow-x-auto">
                              <table className="w-full text-left text-[11px]">
                                <thead className="bg-white/[0.03] text-zinc-400">
                                  <tr>
                                    <th className="px-3 py-1.5">Account</th>
                                    <th className="px-3 py-1.5">Description</th>
                                    <th className="px-3 py-1.5">Payee</th>
                                    <th className="px-3 py-1.5 text-right">Debit</th>
                                    <th className="px-3 py-1.5 text-right">Credit</th>
                                  </tr>
                                </thead>
                                <tbody className="divide-y divide-white/[0.05]">
                                  {(je.lines || []).map((line, i) => (
                                    <tr key={line.id || `${je.id}-l-${i}`}>
                                      <td className="px-3 py-1.5 text-zinc-200 font-medium whitespace-nowrap">
                                        <span className="font-mono text-zinc-400 mr-1.5">
                                          {line.chartAccount?.code || line.chartAccountId || "—"}
                                        </span>
                                        {line.chartAccount?.name || "Account"}
                                      </td>
                                      <td className="px-3 py-1.5 text-zinc-300">
                                        {line.description || "—"}
                                      </td>
                                      <td className="px-3 py-1.5 text-zinc-400">
                                        {line.vendorOrClient || "—"}
                                      </td>
                                      <td className="px-3 py-1.5 text-right font-mono tabular-nums text-emerald-400">
                                        {line.debit > 0 ? formatCurrency(line.debit) : ""}
                                      </td>
                                      <td className="px-3 py-1.5 text-right font-mono tabular-nums text-sky-400">
                                        {line.credit > 0 ? formatCurrency(line.credit) : ""}
                                      </td>
                                    </tr>
                                  ))}
                                </tbody>
                              </table>
                            </div>
                            <div className="mt-3">
                              <RecordAuditHistoryPanel entityType="journal_entry" entityId={je.id} />
                            </div>
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Create / Edit Manual Journal Entry Modal */}
      <Modal
        isOpen={Boolean(editor)}
        onClose={() => {
          if (!saving) setEditor(null);
        }}
        title={
          editor?.mode === "edit"
            ? `Edit Journal Entry ${editor.entryNumber || `#${editor.entryId}`}`
            : "New Manual Journal Entry"
        }
        maxWidth="2xl"
        footer={
          <div className="flex flex-wrap items-center justify-between gap-3 w-full">
            <div className="text-xs font-mono tabular-nums flex items-center gap-3">
              <span className="text-emerald-300">
                Debits: {formatCurrency(editorMetrics.drCents / 100)}
              </span>
              <span className="text-cyan-300">
                Credits: {formatCurrency(editorMetrics.crCents / 100)}
              </span>
              {editorMetrics.drCents > 0 && editorMetrics.diffCents === 0 ? (
                <Badge variant="success" size="sm">
                  Balanced ✓
                </Badge>
              ) : (
                <Badge variant="danger" size="sm">
                  Out of balance ({formatCurrency(editorMetrics.diffCents / 100)})
                </Badge>
              )}
            </div>
            <div className="flex items-center gap-2">
              <Button variant="ghost" onClick={() => setEditor(null)} disabled={saving}>
                Cancel
              </Button>
              <Button
                onClick={() => void handleSaveEditor()}
                disabled={!editorMetrics.canSubmit || saving}
              >
                {saving
                  ? "Saving…"
                  : editor?.mode === "edit"
                  ? "Save Changes"
                  : "Post Journal Entry"}
              </Button>
            </div>
          </div>
        }
      >
        {editor && (
          <div className="space-y-4 text-xs">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <Input
                label="Entry Date"
                type="date"
                value={editor.entryDate}
                onChange={(e) =>
                  setEditor((prev) => (prev ? { ...prev, entryDate: e.target.value } : prev))
                }
              />
              <div className="sm:col-span-2">
                <Input
                  label="Journal Memo"
                  placeholder="e.g. Month-end prepaid adjustment"
                  value={editor.memo}
                  onChange={(e) =>
                    setEditor((prev) => (prev ? { ...prev, memo: e.target.value } : prev))
                  }
                />
              </div>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-4 gap-3 items-end">
              <Select
                label="Entry Source"
                value={editor.sourceType}
                disabled={editor.mode === "edit"}
                onChange={(e) =>
                  setEditor((prev) =>
                    prev
                      ? {
                          ...prev,
                          sourceType:
                            e.target.value === "OPENING_BALANCE" ? "OPENING_BALANCE" : "MANUAL",
                        }
                      : prev
                  )
                }
              >
                <option value="MANUAL">MANUAL</option>
                <option value="OPENING_BALANCE">OPENING_BALANCE</option>
              </Select>
              <Select
                label="Basis Scope"
                value={editor.basisScope}
                onChange={(e) =>
                  setEditor((prev) =>
                    prev
                      ? {
                          ...prev,
                          basisScope: e.target.value as EditorState["basisScope"],
                        }
                      : prev
                  )
                }
              >
                <option value="BOTH">Both Accrual &amp; Cash</option>
                <option value="ACCRUAL_ONLY">Accrual Only</option>
                <option value="CASH_ONLY">Cash Only</option>
              </Select>
              <Input
                label="Auto-Reverse Date"
                type="date"
                value={editor.autoReverseDate}
                onChange={(e) =>
                  setEditor((prev) =>
                    prev ? { ...prev, autoReverseDate: e.target.value } : prev
                  )
                }
              />
              <label className="flex items-center gap-2 px-3 py-2.5 rounded-lg bg-white/[0.03] border border-white/10 text-zinc-200 cursor-pointer">
                <input
                  type="checkbox"
                  checked={editor.isAdjusting}
                  onChange={(e) =>
                    setEditor((prev) =>
                      prev ? { ...prev, isAdjusting: e.target.checked } : prev
                    )
                  }
                  className="accent-emerald-500"
                />
                <span>Adjusting Entry</span>
              </label>
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
                  Journal Lines
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setEditor((prev) =>
                      prev ? { ...prev, lines: [...prev.lines, emptyLine()] } : prev
                    )
                  }
                  className="text-xs text-emerald-400 hover:text-emerald-300 cursor-pointer"
                >
                  + Add Line
                </button>
              </div>

              <div className="space-y-2">
                {editor.lines.map((line, idx) => (
                  <div
                    key={idx}
                    className="grid grid-cols-2 sm:grid-cols-12 gap-2 items-center p-2 rounded-lg bg-white/[0.02] border border-white/[0.08]"
                  >
                    <select
                      aria-label={`Account line ${idx + 1}`}
                      value={line.chartAccountId}
                      onChange={(e) =>
                        setEditor((prev) =>
                          prev
                            ? {
                                ...prev,
                                lines: prev.lines.map((r, i) =>
                                  i === idx ? { ...r, chartAccountId: e.target.value } : r
                                ),
                              }
                            : prev
                        )
                      }
                      className="col-span-2 sm:col-span-5 bg-black border border-white/12 rounded-lg px-2 py-2 text-xs text-white focus:outline-none focus:border-emerald-500 min-w-0"
                    >
                      <option value="">Select GL account…</option>
                      {accountGroups.map((g) => (
                        <optgroup key={g.subClassId} label={g.label}>
                          {g.options.map((opt) => (
                            <option key={opt.account.id} value={opt.account.id}>
                              {opt.displayName}
                            </option>
                          ))}
                        </optgroup>
                      ))}
                    </select>
                    <input
                      aria-label={`Debit line ${idx + 1}`}
                      type="number"
                      step="0.01"
                      min="0"
                      placeholder="Debit"
                      value={line.debit}
                      onChange={(e) =>
                        setEditor((prev) =>
                          prev
                            ? {
                                ...prev,
                                lines: prev.lines.map((r, i) =>
                                  i === idx
                                    ? {
                                        ...r,
                                        debit: e.target.value,
                                        credit: e.target.value ? "" : r.credit,
                                      }
                                    : r
                                ),
                              }
                            : prev
                        )
                      }
                      className="col-span-1 sm:col-span-3 bg-black border border-white/12 rounded-lg px-2 py-2 font-mono text-xs text-emerald-300 focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <input
                      aria-label={`Credit line ${idx + 1}`}
                      type="number"
                      step="0.01"
                      min="0"
                      placeholder="Credit"
                      value={line.credit}
                      onChange={(e) =>
                        setEditor((prev) =>
                          prev
                            ? {
                                ...prev,
                                lines: prev.lines.map((r, i) =>
                                  i === idx
                                    ? {
                                        ...r,
                                        credit: e.target.value,
                                        debit: e.target.value ? "" : r.debit,
                                      }
                                    : r
                                ),
                              }
                            : prev
                        )
                      }
                      className="col-span-1 sm:col-span-3 bg-black border border-white/12 rounded-lg px-2 py-2 font-mono text-xs text-cyan-300 focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <button
                      type="button"
                      disabled={editor.lines.length <= 2}
                      onClick={() =>
                        setEditor((prev) =>
                          prev
                            ? { ...prev, lines: prev.lines.filter((_, i) => i !== idx) }
                            : prev
                        )
                      }
                      className="col-span-2 sm:col-span-1 justify-self-end sm:justify-self-auto text-zinc-500 hover:text-rose-400 disabled:opacity-30 cursor-pointer"
                      aria-label={`Remove line ${idx + 1}`}
                    >
                      ✕
                    </button>
                    <input
                      aria-label={`Description line ${idx + 1}`}
                      type="text"
                      placeholder="Line description"
                      value={line.description}
                      onChange={(e) =>
                        setEditor((prev) =>
                          prev
                            ? {
                                ...prev,
                                lines: prev.lines.map((r, i) =>
                                  i === idx ? { ...r, description: e.target.value } : r
                                ),
                              }
                            : prev
                        )
                      }
                      className="col-span-2 sm:col-span-6 bg-black border border-white/10 rounded-lg px-2 py-1.5 text-[11px] text-zinc-200 focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                    <input
                      aria-label={`Payee line ${idx + 1}`}
                      type="text"
                      placeholder="Payee / Vendor / Client"
                      value={line.vendorOrClient}
                      onChange={(e) =>
                        setEditor((prev) =>
                          prev
                            ? {
                                ...prev,
                                lines: prev.lines.map((r, i) =>
                                  i === idx ? { ...r, vendorOrClient: e.target.value } : r
                                ),
                              }
                            : prev
                        )
                      }
                      className="col-span-2 sm:col-span-6 bg-black border border-white/10 rounded-lg px-2 py-1.5 text-[11px] text-zinc-200 focus:outline-none focus:border-emerald-500 min-w-0"
                    />
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}
      </Modal>

      {/* Reverse Entry Modal */}
      <Modal
        isOpen={Boolean(reversingEntry)}
        onClose={() => {
          if (actingId === null) setReversingEntry(null);
        }}
        title={`Reverse ${reversingEntry?.entryNumber || "Journal Entry"}`}
        maxWidth="sm"
        footer={
          <div className="flex items-center justify-end gap-2">
            <Button
              variant="ghost"
              onClick={() => setReversingEntry(null)}
              disabled={actingId !== null}
            >
              Cancel
            </Button>
            <Button onClick={() => void handleConfirmReverse()} disabled={actingId !== null}>
              {actingId !== null ? "Reversing…" : "Confirm Reversal"}
            </Button>
          </div>
        }
      >
        <div className="space-y-3 text-xs text-zinc-300">
          <p>
            Creates a new posted reversing journal entry with swapped Debits and Credits on the selected date.
          </p>
          <Input
            label="Reversal Date"
            type="date"
            value={reversalDate}
            onChange={(e) => setReversalDate(e.target.value)}
          />
        </div>
      </Modal>
    </section>
  );
}
