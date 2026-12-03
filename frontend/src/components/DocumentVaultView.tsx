import { useCallback, useEffect, useState } from "react";
import type { DocumentVaultItem, Receipt } from "../types/models";
import { getDocuments, updateDocumentMeta } from "../services/api";
import { ReceiptCanvasPane } from "./detail-drawer/ReceiptCanvasPane";
import { Badge } from "./ui/Badge";
import { Button } from "./ui/Button";
import { Input } from "./ui/Input";
import { Select } from "./ui/Select";
import { formatDateMMDDYYYY } from "../utils/dateUtils";

interface DocumentVaultViewProps {
  onOpenExpense: (expenseId: number) => void;
  onOpenVendorDirectory: () => void;
  onOpenUpload?: () => void;
}

const DOC_TYPES = ["ALL", "RECEIPT", "VENDOR_BILL", "STATEMENT", "W9", "OTHER"];
const DOC_STATUSES = ["ALL", "PENDING", "EXTRACTING", "NEEDS_REVIEW", "APPROVED", "LINKED", "FAILED"];

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "—";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function DocumentVaultView({
  onOpenExpense,
  onOpenVendorDirectory,
  onOpenUpload,
}: DocumentVaultViewProps) {
  const [documents, setDocuments] = useState<DocumentVaultItem[]>([]);
  const [search, setSearch] = useState("");
  const [docType, setDocType] = useState("ALL");
  const [statusFilter, setStatusFilter] = useState("ALL");
  const [tagFilter, setTagFilter] = useState("");
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [editingTagId, setEditingTagId] = useState<string | null>(null);
  const [tagDraft, setTagDraft] = useState("");

  const [previewReceipt, setPreviewReceipt] = useState<Receipt | null>(null);
  const [zoom, setZoom] = useState(1);
  const [rotation, setRotation] = useState(0);

  const loadDocuments = useCallback(async () => {
    setIsLoading(true);
    setError(null);
    try {
      const list = await getDocuments({
        q: search.trim() || undefined,
        documentType: docType,
        status: statusFilter,
        tag: tagFilter.trim() || undefined,
      });
      setDocuments(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load Document Vault");
    } finally {
      setIsLoading(false);
    }
  }, [search, docType, statusFilter, tagFilter]);

  useEffect(() => {
    let active = true;
    void Promise.resolve().then(() => {
      if (active) void loadDocuments();
    });
    return () => {
      active = false;
    };
  }, [loadDocuments]);

  const handleSaveTags = async (doc: DocumentVaultItem) => {
    if (doc.source !== "receipt") {
      setEditingTagId(null);
      return;
    }
    try {
      await updateDocumentMeta(doc.source, doc.id, { tags: tagDraft });
      setEditingTagId(null);
      await loadDocuments();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save tags");
    }
  };

  const handleOpenPreview = (doc: DocumentVaultItem) => {
    if (!doc.documentUri) return;
    if (doc.source === "receipt" || doc.source === "w9") {
      setZoom(1);
      setRotation(0);
      setPreviewReceipt({
        id: doc.id,
        expenseId: doc.linkedEntityType === "expense" ? doc.linkedEntityId : undefined,
        documentUri: doc.documentUri,
        fileExt: doc.fileExt || ".png",
        originalFilename: doc.filename,
        createdAt: doc.createdAt,
      });
    } else {
      window.open(doc.documentUri, "_blank", "noopener,noreferrer");
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold text-white">Document Vault</h2>
          <p className="text-xs text-zinc-400">
            Unified repository of uploaded receipts, vendor bills, OFX bank statements, and contractor W-9 files.
          </p>
        </div>
        <div className="flex items-center gap-2">
          {onOpenUpload && (
            <Button type="button" variant="primary" size="sm" onClick={onOpenUpload}>
              + Upload Document
            </Button>
          )}
          <Button type="button" variant="secondary" size="sm" onClick={() => void loadDocuments()}>
            Refresh
          </Button>
        </div>
      </div>

      <div className="surface-glass border border-white/10 rounded-xl p-3 flex flex-wrap items-center gap-3">
        <div className="flex-1 min-w-[200px]">
          <Input
            aria-label="Search documents"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search filename, vendor, account, tags..."
          />
        </div>
        <div className="w-40">
          <Select
            aria-label="Filter by document type"
            value={docType}
            onChange={(e) => setDocType(e.target.value)}
          >
            {DOC_TYPES.map((t) => (
              <option key={t} value={t}>
                {t === "ALL" ? "All Types" : t.replace("_", " ")}
              </option>
            ))}
          </Select>
        </div>
        <div className="w-40">
          <Select
            aria-label="Filter by status"
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value)}
          >
            {DOC_STATUSES.map((s) => (
              <option key={s} value={s}>
                {s === "ALL" ? "All Statuses" : s.replace("_", " ")}
              </option>
            ))}
          </Select>
        </div>
        <div className="w-40">
          <Input
            aria-label="Filter by tag"
            value={tagFilter}
            onChange={(e) => setTagFilter(e.target.value)}
            placeholder="Tag filter..."
          />
        </div>
      </div>

      {error && (
        <div className="p-3 rounded-lg bg-red-500/10 border border-red-500/30 text-red-300 text-xs">
          {error}
        </div>
      )}

      <div className="border border-white/10 rounded-xl overflow-hidden">
        {isLoading ? (
          <div className="p-8 text-center text-xs text-zinc-400">Loading documents...</div>
        ) : documents.length === 0 ? (
          <div className="p-8 text-center text-xs text-zinc-400">
            No documents match the current filters.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr className="border-b border-white/10 bg-white/[0.02] text-zinc-400 uppercase text-[10px] tracking-wider">
                  <th className="py-2.5 px-3">File</th>
                  <th className="py-2.5 px-3">Type</th>
                  <th className="py-2.5 px-3">Status</th>
                  <th className="py-2.5 px-3">Confidence</th>
                  <th className="py-2.5 px-3">Linked Record</th>
                  <th className="py-2.5 px-3">Tags</th>
                  <th className="py-2.5 px-3">Uploaded</th>
                  <th className="py-2.5 px-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/5">
                {documents.map((doc) => {
                  const key = `${doc.source}-${doc.id}`;
                  const isEditingTags = editingTagId === key;
                  const confPct = Math.round((doc.confidenceScore || 0) * 100);
                  return (
                    <tr key={key} className="hover:bg-white/[0.02]">
                      <td className="py-2.5 px-3">
                        <div className="font-medium text-white truncate max-w-[200px]" title={doc.filename}>
                          {doc.filename}
                        </div>
                        <div className="text-[10px] text-zinc-500 font-mono">
                          {doc.fileExt || ""} • {formatBytes(doc.fileSizeBytes)}
                        </div>
                      </td>
                      <td className="py-2.5 px-3">
                        <Badge variant="info">{doc.documentType}</Badge>
                      </td>
                      <td className="py-2.5 px-3">
                        <Badge
                          variant={
                            doc.status === "FAILED"
                              ? "danger"
                              : doc.status === "NEEDS_REVIEW" || doc.status === "PENDING"
                                ? "warning"
                                : "success"
                          }
                        >
                          {doc.status}
                        </Badge>
                      </td>
                      <td className="py-2.5 px-3 font-mono tabular-nums text-zinc-300">
                        {confPct}%
                      </td>
                      <td className="py-2.5 px-3 text-zinc-300 max-w-[220px] truncate" title={doc.linkedLabel}>
                        {doc.linkedLabel || "—"}
                      </td>
                      <td className="py-2.5 px-3">
                        {isEditingTags ? (
                          <Input
                            aria-label={`Edit tags for ${doc.filename}`}
                            value={tagDraft}
                            onChange={(e) => setTagDraft(e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === "Enter") {
                                e.preventDefault();
                                void handleSaveTags(doc);
                              } else if (e.key === "Escape") {
                                setEditingTagId(null);
                              }
                            }}
                            onBlur={() => void handleSaveTags(doc)}
                            placeholder="tag1, tag2"
                            autoFocus
                          />
                        ) : (
                          <button
                            type="button"
                            disabled={doc.source !== "receipt"}
                            onClick={() => {
                              setEditingTagId(key);
                              setTagDraft(doc.tags || "");
                            }}
                            className="text-left text-zinc-400 hover:text-emerald-300 disabled:hover:text-zinc-400 disabled:cursor-default cursor-pointer"
                            title={doc.source === "receipt" ? "Click to edit tags (Enter to save)" : undefined}
                          >
                            {doc.tags ? (
                              <span className="font-mono text-emerald-300">{doc.tags}</span>
                            ) : doc.source === "receipt" ? (
                              <span className="italic text-zinc-500">+ Add tags</span>
                            ) : (
                              "—"
                            )}
                          </button>
                        )}
                      </td>
                      <td className="py-2.5 px-3 text-zinc-400 whitespace-nowrap">
                        {formatDateMMDDYYYY(doc.createdAt) || "—"}
                      </td>
                      <td className="py-2.5 px-3 text-right">
                        <div className="inline-flex items-center gap-1.5">
                          {doc.documentUri && (
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              onClick={() => handleOpenPreview(doc)}
                            >
                              Preview
                            </Button>
                          )}
                          {doc.linkedEntityType === "expense" && doc.linkedEntityId > 0 && (
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              onClick={() => onOpenExpense(doc.linkedEntityId)}
                            >
                              Open Expense
                            </Button>
                          )}
                          {doc.linkedEntityType === "vendor" && (
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              onClick={onOpenVendorDirectory}
                            >
                              Open Vendor
                            </Button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <ReceiptCanvasPane
        isOpen={previewReceipt !== null}
        receipts={previewReceipt ? [previewReceipt] : []}
        activeReceiptIdx={0}
        onChangeActiveReceiptIdx={() => {}}
        zoom={zoom}
        onChangeZoom={setZoom}
        rotation={rotation}
        onChangeRotation={setRotation}
        isClosed={true}
        isSaving={false}
        onDeleteReceipt={() => {}}
        onClose={() => setPreviewReceipt(null)}
      />
    </div>
  );
}
