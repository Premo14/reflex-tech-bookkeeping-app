import { useState } from "react";
import { clearRecentExtractions } from "../services/api";
import type { AIExtractionResult, AIModelState, AIStatus } from "../types/models";
import { LoadingSpinner } from "./ui/LoadingSpinner";

function clampPercent(pct: number): number {
  if (!Number.isFinite(pct)) return 0;
  return Math.max(0, Math.min(100, Math.round(pct)));
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let val = bytes;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx >= 3 ? 1 : 0)} ${units[idx]}`;
}

function getPhaseHeadline(status: AIStatus, compact: boolean): string {
  if (status.ready) {
    return status.draining ? "Local AI: Processing queue..." : "Local AI: Ready";
  }
  switch (status.phase) {
    case "connecting":
      return compact ? "Local AI: Connecting..." : "Connecting to Local AI...";
    case "error":
      return compact ? "AI download retrying..." : "AI Download Interrupted — Retrying...";
    default:
      return compact ? "Downloading Local AI" : "Downloading Local AI Models";
  }
}

function modelProgressText(m: AIModelState): string {
  if (m.installed) return "Ready";
  if (m.pulling) {
    const pct = `${clampPercent(m.percent)}%`;
    if (m.total > 0) {
      return `${pct} (${formatBytes(m.completed)} / ${formatBytes(m.total)})`;
    }
    return pct;
  }
  return "Waiting";
}

function resultBadgeStyle(status: AIExtractionResult["status"]): {
  label: string;
  classes: string;
} {
  switch (status) {
    case "success":
      return {
        label: "Extracted",
        classes: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30",
      };
    case "fallback":
      return {
        label: "Needs Review",
        classes: "bg-amber-500/15 text-amber-300 border-amber-500/30",
      };
    case "duplicate":
      return {
        label: "Duplicate",
        classes: "bg-zinc-700/40 text-zinc-300 border-white/10",
      };
    default:
      return {
        label: "Failed",
        classes: "bg-rose-500/15 text-rose-300 border-rose-500/30",
      };
  }
}

interface AIStatusDisplayProps {
  aiStatus: AIStatus | null;
  variant: "sidebar" | "uploader";
  onRefresh?: () => void;
}

export function AIStatusDisplay({ aiStatus, variant, onRefresh }: AIStatusDisplayProps) {
  const [sidebarQueueOpen, setSidebarQueueOpen] = useState(false);
  const [sidebarResultsOpen, setSidebarResultsOpen] = useState(false);
  const [clearedResultIds, setClearedResultIds] = useState<string[]>([]);

  if (!aiStatus) return null;

  const pct = clampPercent(aiStatus.percent);
  const extractingFiles = aiStatus.extractingFiles ?? [];
  const extractingCount = aiStatus.extracting ?? extractingFiles.length;
  const recentResults = (aiStatus.recentResults ?? []).filter(
    (r) => !clearedResultIds.includes(r.id)
  );
  const issueCount = recentResults.filter(
    (r) => r.status === "error" || r.status === "fallback"
  ).length;

  const handleClearRecent = async () => {
    setClearedResultIds((prev) => [
      ...prev,
      ...(aiStatus.recentResults ?? []).map((r) => r.id),
    ]);
    setSidebarResultsOpen(false);
    try {
      await clearRecentExtractions();
      onRefresh?.();
    } catch {
      // Local clearedResultIds already hides dismissed items if offline/in tests.
    }
  };

  const dotColor = aiStatus.ready
    ? extractingCount > 0
      ? "bg-emerald-400 motion-safe:animate-pulse"
      : "bg-emerald-400"
    : aiStatus.phase === "error"
      ? "bg-rose-400"
      : "bg-amber-400 motion-safe:animate-pulse";

  if (variant === "sidebar") {
    const showDownloadBar = !aiStatus.ready;
    const showExtracting = aiStatus.ready && extractingCount > 0;
    const showQueueBadge = aiStatus.queued > 0;
    const showRecent = recentResults.length > 0;

    if (aiStatus.ready && !showExtracting && !showQueueBadge && !aiStatus.draining && !showRecent) {
      return (
        <div className="text-[9px] text-zinc-400 flex items-center gap-1 font-mono mt-0.5">
          <span className={`w-1.5 h-1.5 rounded-full ${dotColor}`} />
          <span>Local AI: Ready</span>
        </div>
      );
    }

    return (
      <div className="mt-1.5 space-y-1 font-mono">
        <div className="flex items-center justify-between gap-1.5 text-[9px] text-zinc-300">
          <div className="flex items-center gap-1.5 min-w-0">
            {showExtracting ? (
              <LoadingSpinner size="xs" color="text-emerald-400" />
            ) : (
              <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${dotColor}`} />
            )}
            <span className="truncate">
              {showExtracting
                ? `Extracting ${extractingCount} ${extractingCount === 1 ? "receipt" : "receipts"}...`
                : getPhaseHeadline(aiStatus, true)}
            </span>
          </div>
          {showDownloadBar && (
            <span className="text-amber-300 tabular-nums shrink-0 font-semibold">
              {aiStatus.phase === "connecting" ? "..." : `${pct}%`}
            </span>
          )}
        </div>

        {showDownloadBar && (
          <div
            role="progressbar"
            aria-label="Local AI model download progress"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={pct}
            className="h-1.5 w-full rounded-full bg-zinc-800 overflow-hidden border border-white/5"
          >
            <div
              className={`h-full rounded-full transition-all duration-300 ${
                aiStatus.phase === "connecting"
                  ? "w-1/3 bg-amber-400/80 motion-safe:animate-pulse"
                  : aiStatus.phase === "error"
                    ? "bg-rose-400"
                    : "bg-gradient-to-r from-amber-400 to-emerald-400"
              }`}
              style={
                aiStatus.phase === "connecting"
                  ? undefined
                  : { width: `${Math.max(4, pct)}%` }
              }
            />
          </div>
        )}

        {showExtracting && (
          <>
            <div
              role="progressbar"
              aria-label="Receipt extraction in progress"
              aria-valuemin={0}
              aria-valuemax={100}
              className="h-1.5 w-full rounded-full bg-zinc-800 overflow-hidden border border-white/5"
            >
              <div className="h-full w-1/2 rounded-full bg-gradient-to-r from-emerald-500 to-teal-300 motion-safe:animate-pulse" />
            </div>
            {extractingFiles.length > 0 && (
              <p className="text-[9px] text-emerald-300/90 truncate">
                {extractingFiles.map((f) => f.name).join(", ")}
              </p>
            )}
          </>
        )}

        {(aiStatus.currentModel || showQueueBadge) && (
          <div className="flex items-center justify-between gap-1.5 text-[9px]">
            <span className="text-zinc-500 truncate">
              {!aiStatus.ready && aiStatus.currentModel ? aiStatus.currentModel : ""}
            </span>
            {showQueueBadge && (
              <button
                type="button"
                onClick={() => setSidebarQueueOpen((prev) => !prev)}
                aria-expanded={sidebarQueueOpen}
                title="Show queued files waiting for Local AI"
                className="px-1.5 py-0.5 rounded-full bg-amber-500/15 text-amber-300 border border-amber-500/30 hover:bg-amber-500/25 transition-colors tabular-nums shrink-0 cursor-pointer"
              >
                {aiStatus.queued} queued
              </button>
            )}
          </div>
        )}

        {sidebarQueueOpen && aiStatus.queued > 0 && (
          <ul
            aria-label="Sidebar AI queue list"
            className="mt-1 max-h-24 overflow-y-auto custom-scrollbar rounded bg-black/50 border border-white/10 p-1.5 space-y-1 text-[9px] text-zinc-300"
          >
            {aiStatus.queuedFiles.map((file, idx) => (
              <li key={`${file.name}-${idx}`} className="flex items-center justify-between gap-1.5 truncate">
                <span className="truncate">{file.name}</span>
                <span className="text-zinc-500 shrink-0">
                  {extractingCount === 0 && aiStatus.draining && idx === 0 ? "Processing" : "Queued"}
                </span>
              </li>
            ))}
          </ul>
        )}

        {showRecent && (
          <div className="pt-0.5 space-y-1">
            <div className="flex items-center justify-between gap-1 text-[9px]">
              <button
                type="button"
                onClick={() => setSidebarResultsOpen((prev) => !prev)}
                aria-expanded={sidebarResultsOpen}
                className={`truncate text-left cursor-pointer hover:underline ${
                  issueCount > 0 ? "text-amber-300" : "text-emerald-300"
                }`}
                title={recentResults[0].message}
              >
                {issueCount > 0
                  ? `${issueCount} extraction ${issueCount === 1 ? "issue" : "issues"}`
                  : `${recentResults[0].name}: ${recentResults[0].message}`}
              </button>
              <button
                type="button"
                onClick={() => void handleClearRecent()}
                aria-label="Dismiss recent extraction status"
                className="text-zinc-500 hover:text-white px-1 cursor-pointer shrink-0"
              >
                ✕
              </button>
            </div>
            {sidebarResultsOpen && (
              <ul
                aria-label="Sidebar recent extraction results"
                className="max-h-24 overflow-y-auto custom-scrollbar rounded bg-black/50 border border-white/10 p-1.5 space-y-1 text-[9px]"
              >
                {recentResults.map((res) => (
                  <li key={res.id} className="space-y-0.5">
                    <div className="flex items-center justify-between gap-1">
                      <span className="text-zinc-200 truncate">{res.name}</span>
                      <span
                        className={
                          res.status === "success"
                            ? "text-emerald-400"
                            : res.status === "fallback"
                              ? "text-amber-300"
                              : res.status === "duplicate"
                                ? "text-zinc-400"
                                : "text-rose-400"
                        }
                      >
                        {resultBadgeStyle(res.status).label}
                      </span>
                    </div>
                    <p className="text-zinc-400 break-words leading-tight">{res.message}</p>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>
    );
  }

  // variant === "uploader"
  const showDownloadCard = !aiStatus.ready;
  const showExtractingCard = extractingCount > 0;
  const showQueueCard = aiStatus.queued > 0;
  const showRecentCard = recentResults.length > 0;
  if (!showDownloadCard && !showExtractingCard && !showQueueCard && !showRecentCard) return null;

  return (
    <div className="space-y-3">
      {showDownloadCard && (
        <div
          className={`rounded-xl border p-4 space-y-2.5 ${
            aiStatus.phase === "error"
              ? "border-rose-500/30 bg-rose-500/5"
              : "border-amber-500/30 bg-amber-500/5"
          }`}
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <span className={`w-2 h-2 rounded-full shrink-0 ${dotColor}`} />
              <span className="text-xs font-semibold text-white truncate">
                {getPhaseHeadline(aiStatus, false)}
              </span>
              {aiStatus.currentModel && (
                <span className="px-1.5 py-0.5 rounded bg-black/40 border border-white/10 text-[10px] font-mono text-zinc-300 shrink-0">
                  {aiStatus.currentModel}
                </span>
              )}
            </div>
            <div className="flex items-center gap-2 shrink-0">
              {aiStatus.queued > 0 && (
                <span className="px-2 py-0.5 rounded-full bg-amber-500/15 border border-amber-500/30 text-[10px] font-mono font-semibold text-amber-300 tabular-nums">
                  {aiStatus.queued} queued
                </span>
              )}
              <span className="text-xs font-mono font-bold text-amber-300 tabular-nums">
                {aiStatus.phase === "connecting" ? "..." : `${pct}%`}
              </span>
            </div>
          </div>

          <div
            role="progressbar"
            aria-label="Local AI model download progress"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={pct}
            className="h-2 w-full rounded-full bg-zinc-800 overflow-hidden border border-white/10"
          >
            <div
              className={`h-full rounded-full transition-all duration-300 ${
                aiStatus.phase === "connecting"
                  ? "w-1/3 bg-amber-400/80 motion-safe:animate-pulse"
                  : aiStatus.phase === "error"
                    ? "bg-rose-400"
                    : "bg-gradient-to-r from-amber-400 to-emerald-400"
              }`}
              style={
                aiStatus.phase === "connecting"
                  ? undefined
                  : { width: `${Math.max(4, pct)}%` }
              }
            />
          </div>

          {aiStatus.models.length > 0 && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5 pt-0.5">
              {aiStatus.models.map((m) => (
                <div
                  key={m.name}
                  className="flex items-center justify-between gap-2 px-2.5 py-1 rounded-lg bg-black/40 border border-white/5 text-[11px] font-mono"
                >
                  <span className="text-zinc-300 truncate">{m.name}</span>
                  <span
                    className={`shrink-0 tabular-nums ${
                      m.installed
                        ? "text-emerald-400"
                        : m.pulling
                          ? "text-amber-300"
                          : "text-zinc-500"
                    }`}
                  >
                    {modelProgressText(m)}
                  </span>
                </div>
              ))}
            </div>
          )}

          {aiStatus.error && (
            <p className="text-[11px] text-rose-300 font-mono break-words">{aiStatus.error}</p>
          )}

          <p className="text-[11px] text-zinc-400 leading-snug">
            You can upload files now — receipts wait in the queue below and process automatically once the local AI is ready.
          </p>
        </div>
      )}

      {showExtractingCard && (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/5 p-3.5 space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <LoadingSpinner size="xs" color="text-emerald-400" />
              <span className="text-xs font-semibold text-white truncate">
                Extracting {extractingCount} {extractingCount === 1 ? "Receipt" : "Receipts"}...
              </span>
            </div>
            <span className="text-[10px] font-mono text-emerald-300 shrink-0">
              Running OCR &amp; local AI
            </span>
          </div>

          <div
            role="progressbar"
            aria-label="Receipt extraction in progress"
            aria-valuemin={0}
            aria-valuemax={100}
            className="h-1.5 w-full rounded-full bg-zinc-800 overflow-hidden border border-white/10"
          >
            <div className="h-full w-1/2 rounded-full bg-gradient-to-r from-emerald-500 to-teal-300 motion-safe:animate-pulse" />
          </div>

          {extractingFiles.length > 0 && (
            <ul
              aria-label="Currently extracting receipts"
              className="divide-y divide-white/5 rounded-lg bg-black/40 border border-white/5"
            >
              {extractingFiles.map((file, idx) => (
                <li
                  key={`${file.name}-${idx}`}
                  className="px-3 py-1.5 flex items-center justify-between gap-2 text-xs"
                >
                  <span className="text-zinc-200 font-mono truncate">{file.name}</span>
                  <span className="text-[10px] font-mono text-emerald-400 shrink-0">
                    Extracting...
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      {showQueueCard && (
        <div className="rounded-xl border border-white/10 bg-zinc-900/70 p-3.5 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              {aiStatus.draining && <LoadingSpinner size="xs" color="text-emerald-400" />}
              <span className="text-xs font-semibold text-zinc-200">
                AI Processing Queue
              </span>
            </div>
            <span className="px-2 py-0.5 rounded-full bg-amber-500/15 border border-amber-500/30 text-[10px] font-mono font-semibold text-amber-300 tabular-nums">
              {aiStatus.queued} queued
            </span>
          </div>

          {aiStatus.queuedFiles.length > 0 && (
            <ul
              aria-label="Queued files for AI processing"
              className="max-h-36 overflow-y-auto custom-scrollbar divide-y divide-white/5 rounded-lg bg-black/40 border border-white/5"
            >
              {aiStatus.queuedFiles.map((file, idx) => {
                const isProcessing = extractingCount === 0 && aiStatus.draining && idx === 0;
                return (
                  <li
                    key={`${file.name}-${idx}`}
                    className="px-3 py-1.5 flex items-center justify-between gap-2 text-xs"
                  >
                    <span className="text-zinc-200 font-mono truncate">{file.name}</span>
                    <span
                      className={`text-[10px] font-mono shrink-0 ${
                        isProcessing ? "text-emerald-400" : "text-amber-300"
                      }`}
                    >
                      {isProcessing ? "Processing..." : "Queued"}
                    </span>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      )}

      {showRecentCard && (
        <div className="rounded-xl border border-white/10 bg-zinc-900/60 p-3.5 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold text-zinc-200">Recent Extractions</span>
            <button
              type="button"
              onClick={() => void handleClearRecent()}
              className="text-[11px] text-zinc-400 hover:text-white transition-colors cursor-pointer"
            >
              Clear
            </button>
          </div>
          <ul
            aria-label="Recent extraction outcomes"
            className="max-h-40 overflow-y-auto custom-scrollbar divide-y divide-white/5 rounded-lg bg-black/40 border border-white/5"
          >
            {recentResults.map((res) => {
              const badge = resultBadgeStyle(res.status);
              return (
                <li key={res.id} className="px-3 py-2 space-y-1 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-zinc-200 font-mono truncate">{res.name}</span>
                    <span
                      className={`px-1.5 py-0.5 rounded-full border text-[10px] font-mono shrink-0 ${badge.classes}`}
                    >
                      {badge.label}
                    </span>
                  </div>
                  <p className="text-[11px] text-zinc-400 break-words">{res.message}</p>
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </div>
  );
}
