import { useCallback, useEffect, useMemo, useState } from "react";
import { getRecordAuditHistory } from "../../services/api";
import type {
  ActivityAuditLog,
  ItemAuditLog,
  Receipt,
  RecordAuditEntityType,
  RecordAuditHistoryResponse,
} from "../../types/models";
import { formatCurrency } from "../../utils/formatCurrency";
import { Badge } from "../ui/Badge";
import { LoadingSpinner } from "../ui/LoadingSpinner";

export interface RecordAuditHistoryPanelProps {
  entityType: RecordAuditEntityType;
  entityId: number;
  receipts?: Receipt[];
  currentRecord?: {
    vendor?: string;
    date?: string;
    amount?: number;
    taxAmount?: number;
    description?: string;
  };
}

interface ParsedDiffRow {
  field: string;
  before: string;
  after: string;
}

function safeJsonParse(raw?: string): Record<string, unknown> | null {
  if (!raw || !raw.trim()) return null;
  try {
    const val = JSON.parse(raw);
    return val && typeof val === "object" && !Array.isArray(val)
      ? (val as Record<string, unknown>)
      : null;
  } catch {
    return null;
  }
}

function normalizeDatePrefix(val: unknown): string {
  if (typeof val !== "string") return "";
  return val.length >= 10 ? val.slice(0, 10) : val;
}

function formatAuditDate(iso?: string): string {
  if (!iso) return "—";
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return iso;
  return dt.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function computeSnapshotDiff(beforeJson?: string, requestJson?: string): ParsedDiffRow[] {
  const before = safeJsonParse(beforeJson);
  const req = safeJsonParse(requestJson);
  if (!before || !req) return [];

  const rows: ParsedDiffRow[] = [];
  const skipKeys = new Set(["overrideReason", "reason", "lineItems", "directSplits", "lines"]);
  for (const key of Object.keys(req)) {
    if (skipKeys.has(key)) continue;
    const nextVal = req[key];
    if (nextVal === undefined || nextVal === null || typeof nextVal === "object") continue;
    const prevVal = before[key];
    const prevStr = prevVal === undefined || prevVal === null ? "" : String(prevVal);
    const nextStr = String(nextVal);
    if (prevStr !== nextStr) {
      rows.push({
        field: key,
        before: prevStr || "—",
        after: nextStr || "—",
      });
    }
  }
  return rows.slice(0, 6);
}

interface MergedAuditEvent {
  id: string;
  action: string;
  actor: string;
  createdAt: string;
  summary: string;
  reason?: string;
  diffs: ParsedDiffRow[];
}

export function RecordAuditHistoryPanel({
  entityType,
  entityId,
  receipts = [],
  currentRecord,
}: RecordAuditHistoryPanelProps) {
  const [expanded, setExpanded] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [history, setHistory] = useState<RecordAuditHistoryResponse | null>(null);

  const loadHistory = useCallback(async () => {
    if (typeof getRecordAuditHistory !== "function") return;
    setLoading(true);
    setError(null);
    try {
      const res = await getRecordAuditHistory(entityType, entityId);
      setHistory(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load audit history");
    } finally {
      setLoading(false);
    }
  }, [entityType, entityId]);

  useEffect(() => {
    if (!expanded || !entityId) return;
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadHistory();
    });
    return () => {
      cancelled = true;
    };
  }, [expanded, entityId, loadHistory]);

  const aiComparison = useMemo(() => {
    const receiptWithAi = receipts.find((r) => Boolean(r.rawExtractedJson?.trim()));
    if (!receiptWithAi || !currentRecord) return null;
    const raw = safeJsonParse(receiptWithAi.rawExtractedJson);
    if (!raw) return null;

    const diffs: Array<{ label: string; aiVal: string; userVal: string; changed: boolean }> = [];

    const aiVendor = typeof raw.vendor === "string" ? raw.vendor.trim() : "";
    if (aiVendor || currentRecord.vendor) {
      const curVendor = (currentRecord.vendor || "").trim();
      diffs.push({
        label: "Vendor",
        aiVal: aiVendor || "—",
        userVal: curVendor || "—",
        changed: Boolean(aiVendor && curVendor && aiVendor !== curVendor),
      });
    }

    const aiDate = normalizeDatePrefix(raw.date || raw.timestamp);
    const curDate = normalizeDatePrefix(currentRecord.date);
    if (aiDate || curDate) {
      diffs.push({
        label: "Date",
        aiVal: aiDate || "—",
        userVal: curDate || "—",
        changed: Boolean(aiDate && curDate && aiDate !== curDate),
      });
    }

    const aiAmt = typeof raw.amount === "number" ? raw.amount : Number(raw.amount);
    if (!Number.isNaN(aiAmt) && currentRecord.amount !== undefined) {
      diffs.push({
        label: "Amount",
        aiVal: formatCurrency(aiAmt),
        userVal: formatCurrency(currentRecord.amount),
        changed: Math.round(aiAmt * 100) !== Math.round(currentRecord.amount * 100),
      });
    }

    const aiTax = typeof raw.taxAmount === "number" ? raw.taxAmount : Number(raw.taxAmount);
    if (!Number.isNaN(aiTax) && currentRecord.taxAmount !== undefined) {
      diffs.push({
        label: "Tax",
        aiVal: formatCurrency(aiTax),
        userVal: formatCurrency(currentRecord.taxAmount),
        changed: Math.round(aiTax * 100) !== Math.round(currentRecord.taxAmount * 100),
      });
    }

    const aiDesc = typeof raw.description === "string" ? raw.description.trim() : "";
    if (aiDesc || currentRecord.description) {
      const curDesc = (currentRecord.description || "").trim();
      diffs.push({
        label: "Description",
        aiVal: aiDesc || "—",
        userVal: curDesc || "—",
        changed: Boolean(aiDesc && curDesc && aiDesc !== curDesc),
      });
    }

    return {
      confidenceScore: receiptWithAi.confidenceScore,
      diffs: diffs.filter((d) => d.changed),
      hasAnyRaw: diffs.length > 0,
    };
  }, [receipts, currentRecord]);

  const timeline = useMemo<MergedAuditEvent[]>(() => {
    if (!history) return [];
    const events: MergedAuditEvent[] = [];

    for (const act of (history.activityLogs || []) as ActivityAuditLog[]) {
      const meta = safeJsonParse(act.metadataJson);
      const reqBody = safeJsonParse(act.requestBody);
      const reasonRaw =
        meta?.overrideReason || meta?.reason || reqBody?.overrideReason || reqBody?.reason;
      events.push({
        id: `act-${act.id}`,
        action: act.action || "UPDATE",
        actor: act.actor || "Owner",
        createdAt: act.createdAt,
        summary: act.summary || `${act.method} ${act.path}`,
        reason: typeof reasonRaw === "string" && reasonRaw.trim() ? reasonRaw.trim() : undefined,
        diffs: computeSnapshotDiff(act.beforeSnapshotJson, act.requestBody),
      });
    }

    for (const item of (history.itemLogs || []) as ItemAuditLog[]) {
      events.push({
        id: `item-${item.id}`,
        action: item.action || "UPDATED",
        actor: "Owner",
        createdAt: item.createdAt,
        summary: item.note || `${item.itemType} #${item.itemId} ${item.action}`,
        reason: item.reason?.trim() || undefined,
        diffs: [],
      });
    }

    events.sort(
      (a, b) => (new Date(b.createdAt).getTime() || 0) - (new Date(a.createdAt).getTime() || 0)
    );
    return events;
  }, [history]);

  return (
    <div className="rounded-xl border border-white/10 bg-[#0a0c10] overflow-hidden text-xs">
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded((v) => !v)}
        className="w-full px-4 py-2.5 flex items-center justify-between gap-2 bg-white/[0.02] hover:bg-white/[0.05] text-left transition-colors cursor-pointer"
      >
        <div className="flex items-center gap-2">
          <span className="font-semibold text-zinc-200">Audit History &amp; AI Overrides</span>
          {aiComparison && aiComparison.diffs.length > 0 && (
            <Badge variant="info" size="sm">
              {aiComparison.diffs.length} AI Override{aiComparison.diffs.length === 1 ? "" : "s"}
            </Badge>
          )}
        </div>
        <span className="text-[11px] text-zinc-400 font-mono">
          {expanded ? "Hide ▲" : "Show ▼"}
        </span>
      </button>

      {expanded && (
        <div className="p-4 border-t border-white/10 space-y-4">
          {aiComparison && aiComparison.hasAnyRaw && (
            <div className="rounded-lg border border-emerald-500/20 bg-emerald-500/[0.04] p-3 space-y-2">
              <div className="flex items-center justify-between gap-2 flex-wrap">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-emerald-300">
                  AI Extraction vs. Current Values
                </span>
                {typeof aiComparison.confidenceScore === "number" && (
                  <Badge variant="info" size="sm">
                    Confidence {Math.round(aiComparison.confidenceScore * 100)}%
                  </Badge>
                )}
              </div>
              {aiComparison.diffs.length === 0 ? (
                <p className="text-[11px] text-zinc-400">
                  All extracted AI fields match the current record without manual overrides.
                </p>
              ) : (
                <div className="space-y-1.5">
                  {aiComparison.diffs.map((d) => (
                    <div key={d.label} className="flex flex-wrap items-center gap-2 text-[11px]">
                      <span className="text-zinc-400 font-medium w-20">{d.label}:</span>
                      <span className="line-through text-zinc-500 font-mono">{d.aiVal}</span>
                      <span className="text-zinc-500">→</span>
                      <Badge variant="success" size="sm">
                        User Override
                      </Badge>
                      <span className="text-zinc-100 font-mono font-semibold">{d.userVal}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {error && (
            <div role="alert" className="p-2.5 rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300">
              {error}
            </div>
          )}

          {loading ? (
            <div className="py-6 flex items-center justify-center gap-2 text-zinc-400">
              <LoadingSpinner size="sm" />
              <span>Loading audit history…</span>
            </div>
          ) : timeline.length === 0 ? (
            <p className="text-zinc-500 text-center py-4">
              No recorded audit events for this {entityType.replace("_", " ")} yet.
            </p>
          ) : (
            <div className="space-y-2.5">
              {timeline.map((ev) => (
                <div
                  key={ev.id}
                  className="p-3 rounded-lg border border-white/[0.08] bg-white/[0.02] space-y-1.5"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 flex-wrap">
                      <Badge variant="neutral" size="sm">
                        {ev.action}
                      </Badge>
                      <span className="text-zinc-300 font-medium">{ev.actor}</span>
                    </div>
                    <span className="text-[11px] font-mono text-zinc-500">
                      {formatAuditDate(ev.createdAt)}
                    </span>
                  </div>
                  <p className="text-zinc-200">{ev.summary}</p>
                  {ev.reason && (
                    <div className="px-2.5 py-1.5 rounded bg-amber-500/10 border border-amber-500/20 text-[11px] text-amber-200">
                      <strong className="font-semibold">Reason:</strong> {ev.reason}
                    </div>
                  )}
                  {ev.diffs.length > 0 && (
                    <div className="pt-1 space-y-0.5 text-[11px] font-mono text-zinc-400">
                      {ev.diffs.map((df) => (
                        <div key={df.field}>
                          {df.field}: <span className="line-through text-zinc-500">{df.before}</span> →{" "}
                          <span className="text-emerald-300">{df.after}</span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
