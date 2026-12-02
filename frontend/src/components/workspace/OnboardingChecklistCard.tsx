import { useState } from "react";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { updateSettings } from "../../services/api";

interface OnboardingChecklistCardProps {
  settings: Record<string, string>;
  hasLedgerActivity: boolean;
  onOpenSettings?: () => void;
  onOpenUpload?: () => void;
  onSeedDemo?: () => Promise<void> | void;
  onDismissed?: () => void;
}

export function OnboardingChecklistCard({
  settings,
  hasLedgerActivity,
  onOpenSettings,
  onOpenUpload,
  onSeedDemo,
  onDismissed,
}: OnboardingChecklistCardProps) {
  const [dismissing, setDismissing] = useState(false);
  const [seeding, setSeeding] = useState(false);

  if (settings["OnboardingDismissed"] === "true") {
    return null;
  }
  const hasCompanyName = Boolean(
    settings["CompanyName"] &&
      settings["CompanyName"].trim() !== "" &&
      settings["CompanyName"] !== "Unnamed Company"
  );
  if (hasCompanyName && hasLedgerActivity) {
    return null;
  }

  const profileReady =
    hasCompanyName && Boolean(settings["EntityType"] && settings["EntityType"].trim() !== "");
  const basisReady = Boolean(settings["DefaultAccountingBasis"] || settings["FiscalYearStart"]);

  const steps = [
    {
      id: "profile",
      title: "Set Business Profile & Entity Type",
      done: profileReady,
      actionLabel: "Open Settings",
      onAction: onOpenSettings,
    },
    {
      id: "basis",
      title: "Confirm Accounting Basis & Fiscal Year",
      done: basisReady,
      actionLabel: "Review Basis",
      onAction: onOpenSettings,
    },
    {
      id: "import",
      title: "Import Bank Statement, CoA, or Trial Balance",
      done: hasLedgerActivity,
      actionLabel: "Upload / Migrate",
      onAction: onOpenUpload,
    },
    {
      id: "seed",
      title: "Drop First Receipt or Try Demo Sandbox",
      done: hasLedgerActivity,
      actionLabel: seeding ? "Seeding..." : "Seed Demo Sandbox",
      onAction: onSeedDemo
        ? async () => {
            setSeeding(true);
            try {
              await onSeedDemo();
            } finally {
              setSeeding(false);
            }
          }
        : undefined,
    },
  ];

  const doneCount = steps.filter((s) => s.done).length;

  const handleDismiss = async () => {
    setDismissing(true);
    try {
      await updateSettings("OnboardingDismissed", "true");
      onDismissed?.();
    } finally {
      setDismissing(false);
    }
  };

  return (
    <div className="rounded-2xl border border-emerald-500/25 bg-gradient-to-br from-emerald-500/[0.08] via-[#0a0c10] to-[#0a0c10] p-4 sm:p-5 space-y-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="space-y-0.5">
          <div className="flex items-center gap-2">
            <h3 className="text-sm font-bold text-white">Guided Company Setup</h3>
            <Badge variant="success" size="sm">
              {doneCount} / {steps.length} Complete
            </Badge>
          </div>
          <p className="text-xs text-zinc-400">
            Finish setting up your company profile, chart of accounts, and opening books.
          </p>
        </div>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          isLoading={dismissing}
          onClick={() => void handleDismiss()}
        >
          Dismiss
        </Button>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2.5">
        {steps.map((st, idx) => (
          <div
            key={st.id}
            className="rounded-xl border border-white/10 bg-black/30 p-3 flex flex-col justify-between gap-2.5"
          >
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-mono text-zinc-500">Step {idx + 1}</span>
                <Badge variant={st.done ? "success" : "neutral"} size="sm">
                  {st.done ? "Done" : "Pending"}
                </Badge>
              </div>
              <div className="text-xs font-medium text-zinc-200 leading-snug">{st.title}</div>
            </div>
            {st.onAction && (
              <Button
                type="button"
                variant="secondary"
                size="sm"
                onClick={() => void st.onAction?.()}
                disabled={seeding}
              >
                {st.actionLabel}
              </Button>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}
