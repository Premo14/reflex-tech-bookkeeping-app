import React, { useRef, useState } from "react";
import { uploadFile } from "../services/api";
import { useAIStatus } from "../utils/useAIStatus";
import { AIStatusDisplay } from "./AIStatusDisplay";
import { useConfirm } from "./ui/confirmContext";
import { LoadingSpinner } from "./ui/LoadingSpinner";

interface FileUploaderProps {
  onUploadSuccess?: (result?: { queuedOnly?: boolean }) => void;
}

export default function FileUploader({ onUploadSuccess }: FileUploaderProps) {
  const { alert } = useConfirm();
  const { aiStatus, refreshAIStatus } = useAIStatus();
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [isUploading, setIsUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [isDragging, setIsDragging] = useState(false);
  const [uploadMode, setUploadMode] = useState<"separate" | "batch">("separate");
  const [stagedBatchFiles, setStagedBatchFiles] = useState<File[]>([]);

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    if (e.target.files && e.target.files.length > 0) {
      const picked = Array.from(e.target.files);
      if (uploadMode === "batch") {
        setStagedBatchFiles((prev) => [...prev, ...picked]);
        if (fileInputRef.current) fileInputRef.current.value = "";
        return;
      }
      await processUpload(picked);
    }
  };

  const handleDragOver = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    setIsDragging(true);
  };

  const handleDragEnter = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    setIsDragging(true);
  };

  const handleDragLeave = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    setIsDragging(false);
  };

  const handleDrop = async (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    setIsDragging(false);

    if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
      const dropped = Array.from(e.dataTransfer.files);
      if (uploadMode === "batch") {
        setStagedBatchFiles((prev) => [...prev, ...dropped]);
        return;
      }
      await processUpload(dropped);
    }
  };

  const moveBatchFile = (index: number, delta: -1 | 1) => {
    setStagedBatchFiles((prev) => {
      const nextIdx = index + delta;
      if (nextIdx < 0 || nextIdx >= prev.length) return prev;
      const copy = [...prev];
      const [item] = copy.splice(index, 1);
      copy.splice(nextIdx, 0, item);
      return copy;
    });
  };

  const removeBatchFile = (index: number) => {
    setStagedBatchFiles((prev) => prev.filter((_, idx) => idx !== index));
  };

  const processUpload = async (files: File[], batchGroupId?: string) => {
    setIsUploading(true);
    setError(null);
    let successCount = 0;
    let queuedCount = 0;
    let totalImported = 0;
    let totalSkipped = 0;
    let hasStatementCounts = false;
    let mappingNeededCount = 0;
    const errors: string[] = [];

    // When bulk-dropping an entire folder/Desktop selection, skip directories (no extension) and OS dotfiles.
    const candidateFiles =
      files.length > 1
        ? files.filter((f) => !f.name.startsWith(".") && f.name.includes("."))
        : files;
    const uploadList = candidateFiles.length > 0 ? candidateFiles : files;

    try {
      for (const file of uploadList) {
        try {
          const res = await uploadFile(file, batchGroupId);
          successCount++;
          if (res?.queued) {
            queuedCount++;
          }
          if (typeof res?.imported === "number" || typeof res?.skippedDuplicates === "number") {
            hasStatementCounts = true;
            totalImported += res?.imported ?? 0;
            totalSkipped += res?.skippedDuplicates ?? 0;
          }
          if (res?.needsColumnMapping) {
            mappingNeededCount++;
          }
        } catch (err: unknown) {
          const msg = err instanceof Error ? err.message : "Failed to upload file";
          errors.push(uploadList.length > 1 ? `${file.name}: ${msg}` : msg);
        }
      }
      if (errors.length > 0) {
        setError(errors.join(" • "));
      }
      if (successCount > 0) {
        await refreshAIStatus();
        if (onUploadSuccess) {
          onUploadSuccess({ queuedOnly: queuedCount > 0 });
        }
        const statementSummary = hasStatementCounts
          ? ` Imported ${totalImported} transaction${totalImported === 1 ? "" : "s"}${
              totalSkipped > 0 ? ` (${totalSkipped} duplicate${totalSkipped === 1 ? "" : "s"} skipped)` : ""
            }.`
          : "";
        const mappingNote =
          mappingNeededCount > 0
            ? ` ${mappingNeededCount} spreadsheet${mappingNeededCount === 1 ? "" : "s"} need manual column mapping.`
            : "";
        await alert({
          title: queuedCount > 0 ? "Added to AI Queue" : "Upload Complete",
          message:
            queuedCount > 0
              ? queuedCount === successCount
                ? `${queuedCount} ${queuedCount === 1 ? "file" : "files"} uploaded and added to the AI queue! ${queuedCount === 1 ? "It" : "They"} will be processed automatically once the local AI is ready.`
                : `${successCount} files uploaded (${queuedCount} queued for AI, ${successCount - queuedCount} processed immediately).${statementSummary}${mappingNote}`
              : hasStatementCounts
                ? `${successCount} ${successCount === 1 ? "file" : "files"} processed.${statementSummary}${mappingNote}`
                : successCount > 1
                  ? `${successCount} files uploaded successfully! They are now being processed.`
                  : "File uploaded successfully! It is now being processed.",
        });
      }
    } finally {
      if (fileInputRef.current) {
        fileInputRef.current.value = "";
      }
      setIsUploading(false);
    }
  };

  return (
    <div className="space-y-4">
      <AIStatusDisplay aiStatus={aiStatus} variant="uploader" onRefresh={() => void refreshAIStatus()} />

      <div className="flex flex-wrap items-center justify-between gap-2 bg-zinc-900/60 border border-white/10 rounded-xl p-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => {
              setUploadMode("separate");
              setStagedBatchFiles([]);
            }}
            className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition-all cursor-pointer border ${
              uploadMode === "separate"
                ? "bg-emerald-500/20 text-emerald-300 border-emerald-500/40 shadow-sm"
                : "bg-white/[0.04] text-zinc-300 border-white/10 hover:bg-white/[0.08] hover:text-white"
            }`}
          >
            Separate Receipts
          </button>
          <button
            type="button"
            onClick={() => setUploadMode("batch")}
            className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition-all cursor-pointer border ${
              uploadMode === "batch"
                ? "bg-amber-500/20 text-amber-300 border-amber-500/40 shadow-sm"
                : "bg-white/[0.04] text-zinc-300 border-white/10 hover:bg-white/[0.08] hover:text-white"
            }`}
          >
            Single Multi-Photo Receipt
          </button>
        </div>
        <span className="text-[11px] text-zinc-400 px-1">
          {uploadMode === "batch"
            ? "All staged photos will be stitched sequentially into 1 expense"
            : "Each file creates its own expense or bank import"}
        </span>
      </div>

      <div
        role="button"
        tabIndex={0}
        aria-label="Upload financial documents"
        className={`border-2 border-dashed rounded-xl p-6 md:p-8 text-center transition-all cursor-pointer group relative touch-glow-emerald focus:outline-none focus-visible:ring-2 focus-visible:ring-emerald-400/70 focus-visible:ring-offset-2 focus-visible:ring-offset-[#050505] ${
          isDragging
            ? "border-emerald-400/70 bg-emerald-500/10 glow-border-emerald"
            : "border-zinc-700 bg-zinc-900/40 hover:bg-zinc-900/80 hover:border-emerald-500/40"
        }`}
        onClick={() => fileInputRef.current?.click()}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            fileInputRef.current?.click();
          }
        }}
        onDragOver={handleDragOver}
        onDragEnter={handleDragEnter}
        onDragLeave={handleDragLeave}
        onDrop={handleDrop}
      >
        <input
          type="file"
          ref={fileInputRef}
          multiple
          className="hidden"
          onChange={handleFileChange}
          accept=".png,.jpg,.jpeg,.webp,.heic,.pdf,.ofx,.qfx,.qbo,.csv,.xlsx"
          aria-label="Select files to upload"
        />

        <div className="mx-auto w-12 h-12 bg-zinc-800/90 rounded-full flex items-center justify-center mb-4 group-hover:bg-emerald-500/15 border border-white/10 group-hover:border-emerald-500/35 transition-all">
          {isUploading ? (
            <LoadingSpinner size="lg" color="text-emerald-400" />
          ) : (
            <svg
              aria-hidden="true"
              className="w-6 h-6 text-zinc-400 group-hover:text-emerald-400 transition-colors"
              fill="none"
              stroke="currentColor"
              viewBox="0 0 24 24"
            >
              <path
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth="2"
                d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"
              />
            </svg>
          )}
        </div>

        <h3 className="text-lg font-semibold text-white mb-1">Upload Files</h3>
        <p className="text-sm text-zinc-400">Drag & drop or click to browse</p>
        <p className="text-xs text-zinc-400 mt-4 font-mono">
          Accepts: .png, .jpg, .heic, .webp, .pdf, .ofx, .qfx, .qbo, .csv, .xlsx
        </p>

        {error && (
          <p role="alert" className="text-rose-400 text-sm mt-4 font-medium">
            {error}
          </p>
        )}
      </div>

      {uploadMode === "batch" && stagedBatchFiles.length > 0 && (
        <div className="bg-zinc-900/70 border border-amber-500/30 rounded-xl p-4 space-y-3">
          <div className="flex items-center justify-between">
            <h4 className="text-sm font-semibold text-amber-300">
              Staged Receipt Photos ({stagedBatchFiles.length} {stagedBatchFiles.length === 1 ? "part" : "parts"})
            </h4>
            <button
              type="button"
              onClick={() => setStagedBatchFiles([])}
              className="text-xs text-zinc-400 hover:text-rose-300"
            >
              Clear
            </button>
          </div>
          <div className="space-y-1.5 max-h-48 overflow-y-auto">
            {stagedBatchFiles.map((f, idx) => (
              <div
                key={`${f.name}-${idx}`}
                className="flex items-center justify-between gap-2 bg-zinc-950/70 border border-white/10 rounded-lg px-3 py-1.5 text-xs"
              >
                <span className="text-zinc-200 truncate">
                  <span className="text-amber-400 font-mono mr-2">Part {idx + 1}</span>
                  {f.name}
                </span>
                <div className="flex items-center gap-1 shrink-0">
                  <button
                    type="button"
                    disabled={idx === 0}
                    onClick={() => moveBatchFile(idx, -1)}
                    className="px-1.5 py-0.5 rounded bg-zinc-800 text-zinc-300 disabled:opacity-30"
                    title="Move up"
                  >
                    ↑
                  </button>
                  <button
                    type="button"
                    disabled={idx === stagedBatchFiles.length - 1}
                    onClick={() => moveBatchFile(idx, 1)}
                    className="px-1.5 py-0.5 rounded bg-zinc-800 text-zinc-300 disabled:opacity-30"
                    title="Move down"
                  >
                    ↓
                  </button>
                  <button
                    type="button"
                    onClick={() => removeBatchFile(idx)}
                    className="px-1.5 py-0.5 rounded bg-rose-950/60 text-rose-300 hover:bg-rose-900/70"
                    title="Remove"
                  >
                    ✕
                  </button>
                </div>
              </div>
            ))}
          </div>
          <button
            type="button"
            disabled={isUploading}
            onClick={async () => {
              const groupId = `batch-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
              const filesToSend = [...stagedBatchFiles];
              setStagedBatchFiles([]);
              await processUpload(filesToSend, groupId);
            }}
            className="w-full py-2 px-4 rounded-lg bg-amber-500 hover:bg-amber-400 text-zinc-950 font-semibold text-sm transition-colors disabled:opacity-50"
          >
            {isUploading
              ? "Uploading & Stitching..."
              : `Upload & Stitch ${stagedBatchFiles.length} ${stagedBatchFiles.length === 1 ? "Photo" : "Photos"} Into 1 Expense`}
          </button>
        </div>
      )}
    </div>
  );
}
