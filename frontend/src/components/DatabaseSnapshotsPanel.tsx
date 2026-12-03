import { useCallback, useEffect, useState } from "react";
import {
  createDatabaseSnapshot,
  deleteDatabaseSnapshot,
  getDatabaseSnapshotDownloadUrl,
  getDatabaseSnapshots,
  restoreDatabaseSnapshot,
  updateSnapshotConfig,
} from "../services/api";
import type { DatabaseSnapshot } from "../types/models";
import { useLiveEvent } from "../utils/useLiveSync";
import { Button } from "./ui/Button";
import { Input } from "./ui/Input";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { Select } from "./ui/Select";
import { useConfirm } from "./ui/confirmContext";

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "0 B";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function getTriggerBadgeClass(trigger: string): string {
  switch ((trigger || "").toUpperCase()) {
    case "MANUAL":
      return "bg-emerald-500/15 text-emerald-300 border-emerald-500/30";
    case "PRE_RESTORE":
      return "bg-amber-500/15 text-amber-300 border-amber-500/30";
    case "SCHEDULED":
    default:
      return "bg-blue-500/15 text-blue-300 border-blue-500/30";
  }
}

function formatSnapshotTimestamp(iso: string): string {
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

export default function DatabaseSnapshotsPanel() {
  const { confirm } = useConfirm();
  const [snapshots, setSnapshots] = useState<DatabaseSnapshot[]>([]);
  const [intervalHours, setIntervalHours] = useState<number>(6);
  const [retentionCount, setRetentionCount] = useState<number>(24);
  const [nextScheduledAt, setNextScheduledAt] = useState<string>("");
  const [labelInput, setLabelInput] = useState("");
  const [isLoading, setIsLoading] = useState(true);
  const [isCreating, setIsCreating] = useState(false);
  const [isSavingConfig, setIsSavingConfig] = useState(false);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [banner, setBanner] = useState<{ type: "success" | "error"; text: string } | null>(null);

  const loadSnapshots = useCallback(async () => {
    setIsLoading(true);
    try {
      const res = await getDatabaseSnapshots();
      setSnapshots(res.items || []);
      if (res.config) {
        setIntervalHours(res.config.intervalHours);
        setRetentionCount(res.config.retentionCount);
      }
      setNextScheduledAt(res.nextScheduledAt || "");
    } catch (err) {
      setBanner({
        type: "error",
        text: err instanceof Error ? err.message : "Failed to load database snapshots",
      });
    } finally {
      setIsLoading(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    void Promise.resolve().then(() => {
      if (active) void loadSnapshots();
    });
    return () => {
      active = false;
    };
  }, [loadSnapshots]);

  useLiveEvent(["SNAPSHOT_CREATED", "SNAPSHOT_RESTORED"], () => {
    void loadSnapshots();
  });

  const handleCreateSnapshot = async () => {
    setIsCreating(true);
    setBanner(null);
    try {
      const created = await createDatabaseSnapshot(labelInput.trim() || undefined);
      setLabelInput("");
      setBanner({
        type: "success",
        text: `Created snapshot #${created.id}: ${created.label}`,
      });
      await loadSnapshots();
    } catch (err) {
      setBanner({
        type: "error",
        text: err instanceof Error ? err.message : "Failed to create snapshot",
      });
    } finally {
      setIsCreating(false);
    }
  };

  const handleSaveConfig = async () => {
    setIsSavingConfig(true);
    setBanner(null);
    try {
      const updated = await updateSnapshotConfig({ intervalHours, retentionCount });
      setIntervalHours(updated.intervalHours);
      setRetentionCount(updated.retentionCount);
      setBanner({
        type: "success",
        text:
          updated.intervalHours === 0
            ? "Automatic periodic snapshots disabled."
            : `Scheduled snapshots saved: every ${updated.intervalHours}h, keeping latest ${updated.retentionCount}.`,
      });
      await loadSnapshots();
    } catch (err) {
      setBanner({
        type: "error",
        text: err instanceof Error ? err.message : "Failed to save snapshot schedule",
      });
    } finally {
      setIsSavingConfig(false);
    }
  };

  const handleRestore = async (snap: DatabaseSnapshot) => {
    const ok = await confirm({
      title: `Restore Snapshot #${snap.id}?`,
      message: `This will restore the entire database to "${snap.label}" (${formatSnapshotTimestamp(
        snap.createdAt
      )}). A pre-restore safety snapshot of your current state will be captured automatically first.`,
      confirmText: "Restore Snapshot",
      variant: "primary",
    });
    if (!ok) return;

    setBusyId(snap.id);
    setBanner(null);
    try {
      const res = await restoreDatabaseSnapshot(snap.id);
      setBanner({
        type: "success",
        text: `Database restored to snapshot #${snap.id}.${
          res.safetySnapshotId ? ` Safety snapshot #${res.safetySnapshotId} saved.` : ""
        }`,
      });
      await loadSnapshots();
    } catch (err) {
      setBanner({
        type: "error",
        text: err instanceof Error ? err.message : "Failed to restore snapshot",
      });
    } finally {
      setBusyId(null);
    }
  };

  const handleDelete = async (snap: DatabaseSnapshot) => {
    const ok = await confirm({
      title: `Delete Snapshot #${snap.id}?`,
      message: `Permanently delete "${snap.label}" (${formatBytes(snap.sizeBytes)})? This cannot be undone.`,
      confirmText: "Delete Snapshot",
      variant: "danger",
    });
    if (!ok) return;

    setBusyId(snap.id);
    setBanner(null);
    try {
      await deleteDatabaseSnapshot(snap.id);
      setBanner({ type: "success", text: `Deleted snapshot #${snap.id}.` });
      await loadSnapshots();
    } catch (err) {
      setBanner({
        type: "error",
        text: err instanceof Error ? err.message : "Failed to delete snapshot",
      });
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="flex-1 flex flex-col min-h-0 overflow-hidden">
      {/* SCHEDULE & MANUAL SNAPSHOT CONTROLS */}
      <div className="px-5 py-3.5 border-b border-white/[0.08] bg-[#07080b] space-y-3 shrink-0">
        {banner && (
          <div
            role="status"
            className={`px-3 py-2 rounded-lg text-xs border flex items-center justify-between gap-2 ${
              banner.type === "error"
                ? "bg-rose-500/10 border-rose-500/30 text-rose-300"
                : "bg-emerald-500/10 border-emerald-500/30 text-emerald-300"
            }`}
          >
            <span>{banner.text}</span>
            <button
              type="button"
              onClick={() => setBanner(null)}
              className="text-current opacity-70 hover:opacity-100 cursor-pointer"
              aria-label="Dismiss notification"
            >
              ×
            </button>
          </div>
        )}

        <div className="flex flex-wrap items-end justify-between gap-4">
          {/* Manual snapshot trigger */}
          <div className="flex flex-wrap items-end gap-2 w-full sm:w-auto">
            <div className="w-full sm:w-64">
              <Input
                label="New Manual Snapshot"
                aria-label="Snapshot label"
                placeholder="Optional label (e.g. Before Month Close)"
                value={labelInput}
                onChange={(e) => setLabelInput(e.target.value)}
                className="h-8 text-xs"
              />
            </div>
            <Button
              type="button"
              variant="primary"
              size="sm"
              onClick={() => void handleCreateSnapshot()}
              isLoading={isCreating}
              className="h-8"
            >
              Take Snapshot Now
            </Button>
          </div>

          {/* Periodic schedule config */}
          <div className="flex flex-wrap items-end gap-2.5 w-full sm:w-auto">
            <div className="w-full min-[360px]:w-44 sm:w-40">
              <Select
                label="Auto Schedule"
                aria-label="Snapshot interval"
                value={String(intervalHours)}
                onChange={(e) => setIntervalHours(Number(e.target.value))}
                className="h-8 text-xs"
              >
                <option value="0">Disabled</option>
                <option value="1">Every 1 hour</option>
                <option value="6">Every 6 hours</option>
                <option value="12">Every 12 hours</option>
                <option value="24">Every 24 hours</option>
                <option value="168">Weekly</option>
              </Select>
            </div>
            <div className="w-28">
              <Input
                label="Keep Latest"
                aria-label="Snapshot retention count"
                type="number"
                min={1}
                max={200}
                value={String(retentionCount)}
                onChange={(e) => setRetentionCount(Math.max(1, Math.min(200, Number(e.target.value) || 1)))}
                className="h-8 text-xs font-mono"
              />
            </div>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => void handleSaveConfig()}
              isLoading={isSavingConfig}
              className="h-8"
            >
              Save Schedule
            </Button>
          </div>
        </div>

        {nextScheduledAt && intervalHours > 0 && (
          <div className="text-[11px] text-zinc-500 font-mono">
            Next scheduled snapshot due after: {formatSnapshotTimestamp(nextScheduledAt)}
          </div>
        )}
      </div>

      {/* SNAPSHOTS TABLE */}
      <div className="flex-1 overflow-auto custom-scrollbar">
        {isLoading && snapshots.length === 0 ? (
          <div className="flex flex-col items-center justify-center py-20 gap-3 text-zinc-400 text-xs">
            <LoadingSpinner size="md" color="text-emerald-400" />
            <span>Loading database snapshots...</span>
          </div>
        ) : snapshots.length === 0 ? (
          <div className="flex flex-col items-center justify-center py-20 px-6 text-center">
            <p className="text-sm font-medium text-zinc-200">No database snapshots stored yet</p>
            <p className="text-xs text-zinc-500 mt-1 max-w-md">
              Take a manual snapshot above or leave automatic periodic snapshots enabled to capture point-in-time recovery points.
            </p>
          </div>
        ) : (
          <table className="w-full text-left text-xs border-collapse">
            <thead className="bg-[#0b0d12] sticky top-0 z-10 border-b border-white/10">
              <tr className="text-[10px] font-bold text-zinc-400 uppercase tracking-wider">
                <th className="py-2.5 px-4">Created</th>
                <th className="py-2.5 px-3">Type</th>
                <th className="py-2.5 px-3">Label</th>
                <th className="py-2.5 px-3 text-right">Records</th>
                <th className="py-2.5 px-3 text-right">Compressed Size</th>
                <th className="py-2.5 px-4 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-white/[0.06]">
              {snapshots.map((snap) => (
                <tr key={snap.id} className="hover:bg-white/[0.03] transition-colors">
                  <td className="py-2.5 px-4 text-zinc-300 font-mono text-[11px] whitespace-nowrap tabular-nums">
                    {formatSnapshotTimestamp(snap.createdAt)}
                  </td>
                  <td className="py-2.5 px-3 whitespace-nowrap">
                    <span
                      className={`inline-flex items-center px-2 py-0.5 rounded-md border text-[10px] font-bold tracking-wide ${getTriggerBadgeClass(
                        snap.triggerType
                      )}`}
                    >
                      {snap.triggerType}
                    </span>
                  </td>
                  <td className="py-2.5 px-3 text-zinc-100 font-medium">
                    <div>{snap.label}</div>
                    <div className="text-[10px] text-zinc-500 font-mono">Snapshot #{snap.id}</div>
                  </td>
                  <td className="py-2.5 px-3 text-right font-mono text-zinc-300 tabular-nums">
                    {snap.recordCount.toLocaleString()}
                  </td>
                  <td className="py-2.5 px-3 text-right font-mono text-zinc-400 tabular-nums">
                    {formatBytes(snap.sizeBytes)}
                    {snap.uncompressedBytes > 0 && (
                      <span className="text-[10px] text-zinc-500 ml-1">
                        ({formatBytes(snap.uncompressedBytes)} raw)
                      </span>
                    )}
                  </td>
                  <td className="py-2.5 px-4 text-right whitespace-nowrap">
                    <div className="inline-flex items-center gap-1.5">
                      <Button
                        type="button"
                        variant="warning"
                        size="sm"
                        isLoading={busyId === snap.id}
                        onClick={() => void handleRestore(snap)}
                      >
                        Restore
                      </Button>
                      <a
                        href={getDatabaseSnapshotDownloadUrl(snap.id)}
                        download
                        className="px-2.5 py-1 rounded-lg bg-white/5 hover:bg-white/10 text-xs font-medium text-zinc-300 hover:text-white border border-white/10 transition-colors"
                      >
                        Download
                      </a>
                      <Button
                        type="button"
                        variant="danger"
                        size="sm"
                        disabled={busyId === snap.id}
                        onClick={() => void handleDelete(snap)}
                      >
                        Delete
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
