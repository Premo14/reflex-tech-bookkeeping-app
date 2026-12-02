import { useMemo, useState } from "react";
import { reverseManualJournalEntry, voidManualJournalEntry } from "../../services/api";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { useConfirm } from "../ui/confirmContext";
import { Input } from "../ui/Input";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import { Select } from "../ui/Select";
import type { JournalEntry } from "../../types/models";
import { formatDateMMDDYYYY, toLocalISODate } from "../../utils/dateUtils";
import { formatCurrency } from "../../utils/formatCurrency";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface GeneralLedgerTabProps {
  entries: JournalEntry[];
  isLoading: boolean;
  basis?: "ACCRUAL" | "CASH";
  onInspectAccount?: (accountCode: string, accountId?: number) => void;
  onInspectSource?: (sourceType: string, sourceId: number) => void;
  onViewUncategorized?: () => void;
  onRefresh?: () => void;
  onClose?: () => void;
}

const DEFAULT_PAGE_LIMIT = 80;

export function GeneralLedgerTab({
  entries,
  isLoading,
  onInspectAccount,
  onInspectSource,
  onViewUncategorized,
  onRefresh,
  onClose,
}: GeneralLedgerTabProps) {
  const { confirm, alert } = useConfirm();
  const [searchQuery, setSearchQuery] = useState("");
  const [sourceFilter, setSourceFilter] = useState("ALL");
  const [issuesOnly, setIssuesOnly] = useState(false);
  const [showAllEntries, setShowAllEntries] = useState(false);
  const [reversingEntryId, setReversingEntryId] = useState<number | null>(null);
  const [reversalDate, setReversalDate] = useState(() => toLocalISODate(new Date()));
  const [actingId, setActingId] = useState<number | null>(null);

  const metrics = useMemo(() => {
    let totalDebits = 0;
    let totalCredits = 0;
    let totalLines = 0;
    let unbalancedCount = 0;
    let suspenseEntryCount = 0;

    for (const je of entries) {
      let jeDr = 0;
      let jeCr = 0;
      let hasSuspense = je.status === "UNCATEGORIZED";
      for (const line of je.lines || []) {
        totalLines += 1;
        jeDr += line.debit || 0;
        jeCr += line.credit || 0;
        const code = line.chartAccount?.code;
        if (code === "9998" || code === "9999") {
          hasSuspense = true;
        }
      }
      totalDebits += jeDr;
      totalCredits += jeCr;
      if (Math.abs(jeDr - jeCr) > 0.01) unbalancedCount += 1;
      if (hasSuspense) suspenseEntryCount += 1;
    }

    return {
      totalDebits,
      totalCredits,
      totalLines,
      unbalancedCount,
      suspenseEntryCount,
    };
  }, [entries]);

  const sourceTypes = useMemo(() => {
    const set = new Set<string>();
    entries.forEach((e) => {
      if (e.sourceType) set.add(e.sourceType);
    });
    return Array.from(set).sort();
  }, [entries]);

  const filteredEntries = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return entries.filter((je) => {
      if (sourceFilter !== "ALL" && je.sourceType !== sourceFilter) return false;
      const lines = je.lines || [];
      const jeDr = lines.reduce((s, l) => s + (l.debit || 0), 0);
      const jeCr = lines.reduce((s, l) => s + (l.credit || 0), 0);
      const isUnbalanced = Math.abs(jeDr - jeCr) > 0.01;
      const hasSuspense =
        je.status === "UNCATEGORIZED" ||
        lines.some((l) => l.chartAccount?.code === "9998" || l.chartAccount?.code === "9999");

      if (issuesOnly && !isUnbalanced && !hasSuspense) return false;

      if (q) {
        const entryHit =
          (je.entryNumber || "").toLowerCase().includes(q) ||
          (je.memo || "").toLowerCase().includes(q) ||
          (je.description || "").toLowerCase().includes(q) ||
          (je.sourceType || "").toLowerCase().includes(q);
        const lineHit = lines.some(
          (l) =>
            (l.chartAccount?.code || "").toLowerCase().includes(q) ||
            (l.chartAccount?.name || "").toLowerCase().includes(q) ||
            (l.description || "").toLowerCase().includes(q) ||
            (l.vendorOrClient || "").toLowerCase().includes(q)
        );
        if (!entryHit && !lineHit) return false;
      }

      return true;
    });
  }, [entries, sourceFilter, issuesOnly, searchQuery]);

  const visibleEntries = showAllEntries
    ? filteredEntries
    : filteredEntries.slice(0, DEFAULT_PAGE_LIMIT);

  if (entries.length === 0 && isLoading) {
    return (
      <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
        <LoadingSpinner size="lg" color="text-emerald-500" className="mb-3" />
        <p className="text-sm">Loading Double-Entry General Ledger journal entries...</p>
      </div>
    );
  }

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* KPI Summary Strip */}
      <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Journal Entries
          </span>
          <p className="fluid-kpi-xl font-black text-white mt-1 font-mono tabular-nums whitespace-nowrap">
            {entries.length}
          </p>
          <span className="text-[10px] text-zinc-500">{metrics.totalLines} double-entry lines</span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Posted Debits
          </span>
          <p className="fluid-kpi-xl font-black text-emerald-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(metrics.totalDebits)}
          </p>
          <span className="text-[10px] text-zinc-500">Basis-filtered GL debit volume</span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Posted Credits
          </span>
          <p className="fluid-kpi-xl font-black text-sky-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(metrics.totalCredits)}
          </p>
          <span className="text-[10px] text-zinc-500">Basis-filtered GL credit volume</span>
        </div>

        <div
          className={`cq-card rounded-xl border p-2.5 sm:p-3.5 min-w-0 ${
            metrics.unbalancedCount > 0 || metrics.suspenseEntryCount > 0
              ? "border-amber-500/30 bg-amber-500/5"
              : "border-emerald-500/25 bg-emerald-500/5"
          }`}
        >
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Ledger Integrity
          </span>
          <p
            className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${
              metrics.unbalancedCount > 0
                ? "text-rose-400"
                : metrics.suspenseEntryCount > 0
                ? "text-amber-300"
                : "text-emerald-400"
            }`}
          >
            {metrics.unbalancedCount > 0
              ? `${metrics.unbalancedCount} Imbalanced`
              : metrics.suspenseEntryCount > 0
              ? `${metrics.suspenseEntryCount} Suspense`
              : "100% Clean"}
          </p>
          <span className="text-[10px] text-zinc-500">
            Debits == Credits verification
          </span>
        </div>
      </div>

      {/* Warnings */}
      {metrics.unbalancedCount > 0 && (
        <ReportWarningBanner
          severity="error"
          title="Imbalanced Journal Entries Detected"
          badgeText={`${metrics.unbalancedCount} Entry Exception${metrics.unbalancedCount === 1 ? "" : "s"}`}
          message="One or more journal entries have unequal debit and credit sums."
          actions={[
            {
              label: issuesOnly ? "Show All Entries" : "Filter Exceptions Only",
              variant: "danger",
              onClick: () => setIssuesOnly((v) => !v),
            },
          ]}
        />
      )}

      {metrics.suspenseEntryCount > 0 && (
        <ReportWarningBanner
          severity="warning"
          title="Journal Entries Posted to Suspense / Uncategorized"
          badgeText={`${metrics.suspenseEntryCount} Entr${metrics.suspenseEntryCount === 1 ? "y" : "ies"}`}
          message="Entries routed through 9998/9999 Suspense await final COA classification in the Ledger."
          actions={[
            {
              label: issuesOnly ? "Show All Entries" : "Filter Suspense Entries",
              variant: "warning",
              onClick: () => setIssuesOnly((v) => !v),
            },
            ...(onViewUncategorized
              ? [
                  {
                    label: "Resolve in Ledger →",
                    variant: "secondary" as const,
                    onClick: () => {
                      onClose?.();
                      onViewUncategorized();
                    },
                  },
                ]
              : []),
          ]}
        />
      )}

      {/* Search & Filter Toolbar */}
      <div className="bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex items-center gap-2 flex-wrap w-full sm:w-auto">
          <div className="w-full sm:w-44">
            <Select
              aria-label="Filter GL by source"
              value={sourceFilter}
              onChange={(e) => setSourceFilter(e.target.value)}
            >
              <option value="ALL">All Sources ({entries.length})</option>
              {sourceTypes.map((st) => (
                <option key={st} value={st}>
                  {st}
                </option>
              ))}
            </Select>
          </div>

          {(metrics.unbalancedCount > 0 || metrics.suspenseEntryCount > 0) && (
            <button
              type="button"
              onClick={() => setIssuesOnly((v) => !v)}
              className={`px-2.5 py-1.5 rounded-lg text-xs font-medium border transition-colors cursor-pointer ${
                issuesOnly
                  ? "bg-amber-500/20 text-amber-300 border-amber-500/30"
                  : "text-zinc-400 border-white/10 hover:text-white hover:bg-white/5"
              }`}
            >
              Exceptions Only ({metrics.unbalancedCount + metrics.suspenseEntryCount})
            </button>
          )}
        </div>

        <div className="w-full sm:w-72">
          <Input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="Search JE #, account, memo, vendor..."
            aria-label="Search general ledger"
            className="text-xs py-1.5"
          />
        </div>
      </div>

      {/* Journal Entries List */}
      {filteredEntries.length === 0 ? (
        <div className="py-10 text-center text-zinc-500 text-sm rounded-xl border border-white/10 bg-[#0a0c10]">
          No posted General Ledger entries match the selected filters and date range.
        </div>
      ) : (
        <div className="space-y-2.5">
          {visibleEntries.map((je) => {
            const jeDr = (je.lines || []).reduce((s, l) => s + (l.debit || 0), 0);
            const jeCr = (je.lines || []).reduce((s, l) => s + (l.credit || 0), 0);
            const isBalanced = Math.abs(jeDr - jeCr) <= 0.01;
            const canInspectSource = Boolean(
              onInspectSource &&
                je.sourceId &&
                ["TRANSACTION", "EXPENSE", "INVOICE"].includes((je.sourceType || "").toUpperCase())
            );

            return (
              <div
                key={je.id}
                className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden"
              >
                <div className="px-3 sm:px-4 py-2 border-b border-white/[0.07] bg-white/[0.02] flex flex-wrap items-center justify-between gap-2 text-xs">
                  <div className="flex items-center gap-2 flex-wrap min-w-0">
                    <span className="font-mono font-bold text-white">
                      {je.entryNumber || `JE-${je.id}`}
                    </span>
                    <span className="font-mono text-zinc-400">
                      {formatDateMMDDYYYY(je.entryDate)}
                    </span>
                    <Badge variant="neutral" size="sm">
                      {je.sourceType || "MANUAL"}
                    </Badge>
                    {je.basisScope && je.basisScope !== "BOTH" && (
                      <Badge variant="info" size="sm">
                        {je.basisScope}
                      </Badge>
                    )}
                    {!isBalanced && (
                      <Badge variant="danger" size="sm">
                        Imbalanced
                      </Badge>
                    )}
                    <span className="text-zinc-300 truncate max-w-[180px] sm:max-w-[320px]">
                      {je.memo || je.description || ""}
                    </span>
                  </div>

                  <div className="flex items-center gap-2 shrink-0">
                    {(je.sourceType === "MANUAL" || je.sourceType === "OPENING_BALANCE") &&
                      je.status !== "VOIDED" && (
                        <>
                          <Button
                            variant="secondary"
                            size="sm"
                            disabled={actingId === je.id}
                            onClick={() => {
                              setReversingEntryId((prev) => (prev === je.id ? null : je.id));
                              setReversalDate(toLocalISODate(new Date()));
                            }}
                          >
                            Reverse
                          </Button>
                          <Button
                            variant="danger"
                            size="sm"
                            disabled={actingId === je.id}
                            onClick={async () => {
                              const ok = await confirm({
                                title: "Void Journal Entry",
                                message: `Void ${je.entryNumber || `JE-${je.id}`} (${je.memo || je.description || ""})?`,
                                confirmText: "Void Entry",
                                variant: "danger",
                              });
                              if (!ok) return;
                              setActingId(je.id);
                              try {
                                await voidManualJournalEntry(je.id);
                                onRefresh?.();
                              } catch (err) {
                                await alert({
                                  title: "Void Failed",
                                  message: err instanceof Error ? err.message : "Failed to void entry",
                                  variant: "danger",
                                });
                              } finally {
                                setActingId(null);
                              }
                            }}
                          >
                            Void
                          </Button>
                        </>
                      )}
                    {canInspectSource && je.sourceId && (
                      <Button
                        variant="secondary"
                        size="sm"
                        onClick={() => onInspectSource?.(je.sourceType, je.sourceId!)}
                      >
                        Inspect {je.sourceType.toLowerCase()} →
                      </Button>
                    )}
                  </div>
                </div>

                {reversingEntryId === je.id && (
                  <div className="px-3 sm:px-4 py-2 border-b border-white/[0.07] bg-amber-500/[0.05] flex flex-wrap items-center justify-end gap-2 text-xs">
                    <label className="text-zinc-300 flex items-center gap-2">
                      <span>Reversal Date</span>
                      <input
                        type="date"
                        value={reversalDate}
                        onChange={(e) => setReversalDate(e.target.value)}
                        className="px-2 py-1 rounded bg-black border border-white/15 text-xs text-white"
                      />
                    </label>
                    <Button
                      size="sm"
                      disabled={actingId === je.id}
                      onClick={async () => {
                        setActingId(je.id);
                        try {
                          await reverseManualJournalEntry(je.id, reversalDate || undefined);
                          setReversingEntryId(null);
                          onRefresh?.();
                        } catch (err) {
                          await alert({
                            title: "Reversal Failed",
                            message: err instanceof Error ? err.message : "Failed to reverse entry",
                            variant: "danger",
                          });
                        } finally {
                          setActingId(null);
                        }
                      }}
                    >
                      Confirm Reversal
                    </Button>
                    <Button variant="ghost" size="sm" onClick={() => setReversingEntryId(null)}>
                      Cancel
                    </Button>
                  </div>
                )}

                <div className="overflow-x-auto">
                  <table className="w-full text-left text-xs">
                    <tbody className="divide-y divide-white/[0.04]">
                      {(je.lines || []).map((line, idx) => {
                        const code = line.chartAccount?.code || String(line.chartAccountId || "");
                        const name = line.chartAccount?.name || line.description || "Unmapped Account";
                        const isSuspense = code === "9998" || code === "9999";
                        return (
                          <tr key={line.id || `${je.id}-${idx}`} className="hover:bg-white/[0.02]">
                            <td className="px-2 sm:px-4 py-2 w-14 sm:w-28">
                              {onInspectAccount && code ? (
                                <button
                                  type="button"
                                  onClick={() => onInspectAccount(code, line.chartAccountId ?? undefined)}
                                  className={`px-2 py-0.5 rounded font-mono text-[11px] border transition-colors cursor-pointer ${
                                    isSuspense
                                      ? "bg-rose-500/15 text-rose-300 border-rose-500/30"
                                      : "bg-white/[0.04] text-zinc-300 border-white/10 hover:bg-emerald-500/15 hover:border-emerald-500/30"
                                  }`}
                                >
                                  {code}
                                </button>
                              ) : (
                                <span className="font-mono text-zinc-400">{code}</span>
                              )}
                            </td>
                            <td className="px-2 sm:px-4 py-2 text-zinc-200 min-w-0">
                              <span className="font-medium">{name}</span>
                              {(line.vendorOrClient || line.description) && (
                                <span className="text-zinc-500 ml-2 text-[11px]">
                                  · {line.vendorOrClient || line.description}
                                </span>
                              )}
                            </td>
                            <td className="px-2 sm:px-4 py-2 text-right font-mono tabular-nums text-emerald-400 whitespace-nowrap w-20 sm:w-32">
                              {line.debit > 0 ? formatCurrency(line.debit) : ""}
                            </td>
                            <td className="px-2 sm:px-4 py-2 text-right font-mono tabular-nums text-sky-400 whitespace-nowrap w-20 sm:w-32">
                              {line.credit > 0 ? formatCurrency(line.credit) : ""}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              </div>
            );
          })}

          {filteredEntries.length > DEFAULT_PAGE_LIMIT && !showAllEntries && (
            <div className="text-center py-2">
              <Button variant="secondary" size="sm" onClick={() => setShowAllEntries(true)}>
                Show all {filteredEntries.length} Journal Entries (showing first {DEFAULT_PAGE_LIMIT})
              </Button>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
