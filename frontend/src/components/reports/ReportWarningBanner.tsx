import React, { useState } from "react";
import { Badge } from "../ui/Badge";
import { useViewportTier } from "../../utils/useViewportTier";

export interface ReportWarningAction {
  label: string;
  onClick: () => void;
  variant?: "primary" | "secondary" | "warning" | "danger";
}

interface ReportWarningBannerProps {
  severity: "error" | "warning" | "info";
  title: string;
  message: React.ReactNode;
  badgeText?: string;
  actions?: ReportWarningAction[];
}

const SEVERITY_STYLES = {
  error: {
    container: "bg-rose-500/10 border-rose-500/30 text-rose-200",
    title: "text-rose-300",
    icon: "text-rose-400",
    badge: "danger" as const,
  },
  warning: {
    container: "bg-amber-500/10 border-amber-500/30 text-amber-100",
    title: "text-amber-300",
    icon: "text-amber-400",
    badge: "warning" as const,
  },
  info: {
    container: "bg-sky-500/10 border-sky-500/25 text-sky-100",
    title: "text-sky-300",
    icon: "text-sky-400",
    badge: "info" as const,
  },
};

export function ReportWarningBanner({
  severity,
  title,
  message,
  badgeText,
  actions = [],
}: ReportWarningBannerProps) {
  const styles = SEVERITY_STYLES[severity];
  const { isNarrow } = useViewportTier();
  const [expanded, setExpanded] = useState(false);

  if (isNarrow) {
    return (
      <div
        className={`rounded-xl border p-2.5 space-y-2 ${styles.container}`}
        role="status"
      >
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="flex items-start gap-2 min-w-0 flex-1">
            <svg
              className={`w-4 h-4 shrink-0 mt-0.5 ${styles.icon}`}
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              aria-hidden="true"
            >
              {severity === "info" ? (
                <path
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  strokeWidth={2}
                  d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z"
                />
              ) : (
                <path
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  strokeWidth={2}
                  d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"
                />
              )}
            </svg>
            <div className="flex flex-wrap items-center gap-1.5 min-w-0 flex-1">
              <span className={`text-xs font-bold uppercase tracking-wider leading-snug break-words ${styles.title}`}>
                {title}
              </span>
              {badgeText && (
                <Badge variant={styles.badge} size="sm">
                  {badgeText}
                </Badge>
              )}
            </div>
          </div>

          <div className="flex items-center gap-1.5 flex-wrap max-w-full">
            <button
              type="button"
              aria-expanded={expanded}
              onClick={() => setExpanded((v) => !v)}
              className="px-2 py-1 rounded-lg text-[11px] font-medium bg-white/5 hover:bg-white/10 border border-white/10 cursor-pointer shrink-0"
            >
              {expanded ? "Hide ▲" : "Details ▾"}
            </button>
            {actions.map((act) => (
              <button
                key={act.label}
                type="button"
                onClick={act.onClick}
                className={`px-2 py-1 rounded-lg text-[11px] font-semibold transition-colors cursor-pointer text-left leading-snug max-w-full border ${
                  act.variant === "danger"
                    ? "bg-rose-500/20 border-rose-500/40 text-rose-200 hover:bg-rose-500/30"
                    : act.variant === "warning"
                    ? "bg-amber-500/20 border-amber-500/40 text-amber-200 hover:bg-amber-500/30"
                    : act.variant === "primary"
                    ? "bg-emerald-500/20 border-emerald-500/40 text-emerald-200 hover:bg-emerald-500/30"
                    : "bg-white/10 border-white/15 text-white hover:bg-white/15"
                }`}
              >
                {act.label}
              </button>
            ))}
          </div>
        </div>

        {expanded && (
          <div className="text-xs opacity-90 leading-relaxed pl-6">{message}</div>
        )}
      </div>
    );
  }

  return (
    <div
      className={`rounded-xl border p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 ${styles.container}`}
      role="status"
    >
      <div className="flex items-start gap-2.5 min-w-0">
        <svg
          className={`w-4 h-4 shrink-0 mt-0.5 ${styles.icon}`}
          fill="none"
          viewBox="0 0 24 24"
          stroke="currentColor"
          aria-hidden="true"
        >
          {severity === "info" ? (
            <path
              strokeLinecap="round"
              strokeLinejoin="round"
              strokeWidth={2}
              d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z"
            />
          ) : (
            <path
              strokeLinecap="round"
              strokeLinejoin="round"
              strokeWidth={2}
              d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"
            />
          )}
        </svg>
        <div className="min-w-0">
          <div className="flex items-center gap-2 flex-wrap">
            <span className={`text-xs font-bold uppercase tracking-wider ${styles.title}`}>
              {title}
            </span>
            {badgeText && (
              <Badge variant={styles.badge} size="sm">
                {badgeText}
              </Badge>
            )}
          </div>
          <div className="text-xs opacity-90 mt-0.5 leading-relaxed">{message}</div>
        </div>
      </div>

      {actions.length > 0 && (
        <div className="flex items-center gap-2 flex-wrap shrink-0">
          {actions.map((act) => (
            <button
              key={act.label}
              type="button"
              onClick={act.onClick}
              className={`px-2.5 py-1.5 rounded-lg text-xs font-semibold transition-colors cursor-pointer whitespace-nowrap border ${
                act.variant === "danger"
                  ? "bg-rose-500/20 border-rose-500/40 text-rose-200 hover:bg-rose-500/30"
                  : act.variant === "warning"
                  ? "bg-amber-500/20 border-amber-500/40 text-amber-200 hover:bg-amber-500/30"
                  : act.variant === "primary"
                  ? "bg-emerald-500/20 border-emerald-500/40 text-emerald-200 hover:bg-emerald-500/30"
                  : "bg-white/10 border-white/15 text-white hover:bg-white/15"
              }`}
            >
              {act.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
