import { useMemo, useState } from "react";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { DataTable, type DataTableColumn, type DataTableSortDirection } from "../ui/DataTable";
import { Input } from "../ui/Input";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import type { VendorSpendItem, VendorSpendReport } from "../../types/models";
import { formatCurrency } from "../../utils/formatCurrency";
import { ReportWarningBanner } from "./ReportWarningBanner";
import { VendorTaxQuickFixModal } from "./VendorTaxQuickFixModal";

interface VendorSpendTabProps {
  report: VendorSpendReport | null;
  isLoading: boolean;
  onRefresh?: () => void;
  onViewUncategorized?: () => void;
  onClose?: () => void;
}

type VendorFilterMode = "ALL" | "MISSING_W9" | "NEC_REPORTABLE" | "UNCATEGORIZED";

export function VendorSpendTab({
  report,
  isLoading,
  onRefresh,
  onViewUncategorized,
  onClose,
}: VendorSpendTabProps) {
  const [filterMode, setFilterMode] = useState<VendorFilterMode>("ALL");
  const [searchQuery, setSearchQuery] = useState("");
  const [sortField, setSortField] = useState<string>("totalSpend");
  const [sortDir, setSortDir] = useState<DataTableSortDirection>("desc");
  const [editingVendor, setEditingVendor] = useState<VendorSpendItem | null>(null);

  const vendors = useMemo(() => report?.vendors ?? [], [report?.vendors]);

  const missingW9Vendors = useMemo(
    () =>
      vendors.filter((v) => {
        const st = (v.w9Status || "MISSING").toUpperCase();
        return !v.isCorpExempt && (st === "MISSING" || st === "REQUESTED");
      }),
    [vendors]
  );

  const missingW9Over600 = useMemo(
    () =>
      missingW9Vendors.filter((v) =>
        Boolean(v.reportable1099Nec ?? v.requires1099Nec ?? v.requires1099)
      ),
    [missingW9Vendors]
  );

  const necReportableVendors = useMemo(
    () =>
      vendors.filter((v) =>
        Boolean(v.reportable1099Nec ?? v.requires1099Nec ?? v.requires1099)
      ),
    [vendors]
  );

  const uncategorizedVendors = useMemo(
    () =>
      vendors.filter(
        (v) =>
          !v.primaryCategoryCode ||
          v.primaryCategoryCode === "9999" ||
          (v.primaryCategoryName || "").toLowerCase() === "uncategorized"
      ),
    [vendors]
  );

  const filteredVendors = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const list = vendors.filter((v) => {
      if (filterMode === "MISSING_W9") {
        const st = (v.w9Status || "MISSING").toUpperCase();
        if (v.isCorpExempt || (st !== "MISSING" && st !== "REQUESTED")) return false;
      } else if (filterMode === "NEC_REPORTABLE") {
        if (!(v.reportable1099Nec ?? v.requires1099Nec ?? v.requires1099)) return false;
      } else if (filterMode === "UNCATEGORIZED") {
        const isUncat =
          !v.primaryCategoryCode ||
          v.primaryCategoryCode === "9999" ||
          (v.primaryCategoryName || "").toLowerCase() === "uncategorized";
        if (!isUncat) return false;
      }
      if (!q) return true;
      return (
        v.vendorName.toLowerCase().includes(q) ||
        (v.primaryCategoryName || "").toLowerCase().includes(q) ||
        (v.primaryCategoryCode || "").toLowerCase().includes(q)
      );
    });

    return [...list].sort((a, b) => {
      let cmp: number;
      switch (sortField) {
        case "vendorName":
          cmp = a.vendorName.localeCompare(b.vendorName);
          break;
        case "nonCardSpend":
          cmp = (a.nonCardSpend ?? 0) - (b.nonCardSpend ?? 0);
          break;
        case "cardSpend":
          cmp = (a.cardSpend ?? 0) - (b.cardSpend ?? 0);
          break;
        case "transactionCount":
          cmp = a.transactionCount - b.transactionCount;
          break;
        case "averageSpend":
          cmp = a.averageSpend - b.averageSpend;
          break;
        case "w9Status":
          cmp = (a.w9Status || "MISSING").localeCompare(b.w9Status || "MISSING");
          break;
        default:
          cmp = a.totalSpend - b.totalSpend;
          break;
      }
      return sortDir === "asc" ? cmp : -cmp;
    });
  }, [filterMode, searchQuery, sortDir, sortField, vendors]);

  const handleSort = (field: string) => {
    if (sortField === field) {
      setSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortField(field);
      setSortDir(field === "vendorName" || field === "w9Status" ? "asc" : "desc");
    }
  };

  if (isLoading && !report) {
    return (
      <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
        <LoadingSpinner size="lg" color="text-purple-400" className="mb-3" />
        <p className="text-sm">Aggregating vendor spend and payee concentration...</p>
      </div>
    );
  }

  if (!report) return null;

  const columns: DataTableColumn<VendorSpendItem>[] = [
    {
      key: "rank",
      label: "Rank",
      headerClassName: "w-14 text-center",
      cellClassName: "text-center font-mono tabular-nums",
      render: (_v, idx) => (
        <span
          className={`inline-flex items-center justify-center text-[10px] font-bold ${
            idx === 0
              ? "w-5 h-5 rounded-full bg-amber-500/20 text-amber-300"
              : idx === 1
              ? "w-5 h-5 rounded-full bg-zinc-400/20 text-zinc-300"
              : idx === 2
              ? "w-5 h-5 rounded-full bg-amber-700/20 text-amber-500"
              : "text-zinc-400"
          }`}
        >
          {idx < 3 ? idx + 1 : `#${idx + 1}`}
        </span>
      ),
    },
    {
      key: "vendorName",
      label: "Payee / Vendor",
      sortable: true,
      render: (v) => (
        <div className="flex items-center gap-1.5 flex-wrap">
          <span className="font-semibold text-white">{v.vendorName}</span>
          {(v.reportable1099Nec ?? v.requires1099Nec) ? (
            <Badge variant="warning" size="sm">1099-NEC</Badge>
          ) : v.isCorpExempt ? (
            <Badge variant="info" size="sm">Corp Exempt</Badge>
          ) : null}
        </div>
      ),
    },
    {
      key: "w9Status",
      label: "W-9 Status",
      sortable: true,
      render: (v) => {
        const status = v.w9Status || "MISSING";
        const isActionable = !v.isCorpExempt && (status === "MISSING" || status === "REQUESTED");
        return (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              setEditingVendor(v);
            }}
            className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[10px] font-semibold border transition-colors cursor-pointer ${
              status === "ON_FILE"
                ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 hover:bg-emerald-500/25"
                : status === "EXEMPT"
                ? "bg-zinc-500/15 text-zinc-300 border-white/15 hover:bg-white/10"
                : status === "REQUESTED"
                ? "bg-amber-500/15 text-amber-300 border-amber-500/30 hover:bg-amber-500/25"
                : "bg-rose-500/15 text-rose-300 border-rose-500/35 hover:bg-rose-500/25"
            }`}
            title="Click to update W-9 & 1099 entity status"
          >
            <span>W-9: {status}</span>
            <span className="opacity-75">{isActionable ? "• Fix" : "✎"}</span>
          </button>
        );
      },
    },
    {
      key: "totalSpend",
      label: "Total Spent",
      sortable: true,
      align: "right",
      render: (v) => (
        <div className="flex flex-col items-end gap-0.5">
          <span className="font-mono tabular-nums font-bold text-white">
            {formatCurrency(v.totalSpend)}
          </span>
          <div className="flex items-center gap-1.5">
            <div className="w-16 bg-white/10 rounded-full h-1 overflow-hidden">
              <div
                className="bg-purple-500 h-1 rounded-full"
                style={{ width: `${Math.min(v.percentOfTotal, 100)}%` }}
              />
            </div>
            <span className="text-[10px] font-mono tabular-nums text-zinc-400">
              {v.percentOfTotal.toFixed(1)}%
            </span>
          </div>
        </div>
      ),
    },
    {
      key: "nonCardSpend",
      label: "1099-NEC Eligible",
      sortable: true,
      align: "right",
      render: (v) => (
        <span className="font-mono tabular-nums text-amber-300">
          {formatCurrency(v.nonCardSpend ?? 0)}
        </span>
      ),
    },
    {
      key: "cardSpend",
      label: "1099-K Excluded",
      sortable: true,
      align: "right",
      render: (v) => (
        <span className="font-mono tabular-nums text-zinc-400">
          {formatCurrency(v.cardSpend ?? 0)}
        </span>
      ),
    },
    {
      key: "transactionCount",
      label: "Txns",
      sortable: true,
      align: "right",
      render: (v) => (
        <span className="font-mono tabular-nums text-zinc-300">{v.transactionCount}</span>
      ),
    },
    {
      key: "averageSpend",
      label: "Avg Ticket",
      sortable: true,
      align: "right",
      render: (v) => (
        <span className="font-mono tabular-nums text-zinc-300">{formatCurrency(v.averageSpend)}</span>
      ),
    },
    {
      key: "primaryCategoryName",
      label: "Primary Category",
      render: (v) => {
        const isUncat =
          !v.primaryCategoryCode ||
          v.primaryCategoryCode === "9999" ||
          (v.primaryCategoryName || "").toLowerCase() === "uncategorized";
        if (isUncat && onViewUncategorized) {
          return (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onViewUncategorized();
                onClose?.();
              }}
              className="px-2 py-0.5 rounded-full text-[10px] font-semibold bg-amber-500/15 border border-amber-500/35 text-amber-300 hover:bg-amber-500/25 cursor-pointer"
              title="Categorize uncategorized vendor items in Ledger"
            >
              Uncategorized • Fix →
            </button>
          );
        }
        return (
          <Badge variant="neutral" size="sm">
            {v.primaryCategoryName || "Uncategorized"}
          </Badge>
        );
      },
    },
  ];

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* KPI Strip */}
      <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 lg:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Total Outflow Analyzed
          </span>
          <p className="fluid-kpi-xl font-black text-purple-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalSpend)}
          </p>
          <span className="text-[10px] text-zinc-500">Cash / ACH / Card disbursements</span>
        </div>

        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 lg:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Unique Payees / Vendors
          </span>
          <p className="fluid-kpi-xl font-black text-white mt-1 font-mono tabular-nums whitespace-nowrap">
            {report.totalVendors}
          </p>
          <span className="text-[10px] text-zinc-400">
            {(report.contractorsOver600 || 0) > 0
              ? `${report.contractorsOver600} at >= $600 (${formatCurrency(report.total1099Spend || 0)})`
              : `${necReportableVendors.length} reportable 1099-NEC`}
          </span>
        </div>

        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 lg:p-3.5 min-w-0">
          <div className="flex items-center justify-between gap-1 flex-wrap">
            <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
              Top 5 Concentration
            </span>
            <Badge variant={report.top5Percent > 75 ? "warning" : "success"} size="sm">
              {report.top5Percent > 75 ? "High Risk" : "Balanced"}
            </Badge>
          </div>
          <p className="fluid-kpi-xl font-black text-amber-300 mt-1 font-mono tabular-nums whitespace-nowrap">
            {report.top5Percent.toFixed(1)}%
          </p>
          <span className="text-[10px] text-zinc-500">Spend captured by top 5 payees</span>
        </div>

        <div className="cq-card bg-purple-500/10 border border-purple-500/30 rounded-xl p-2.5 lg:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-purple-300">
            #1 Top Payee
          </span>
          <p className="text-sm font-black text-white break-words lg:truncate mt-1" title={vendors[0]?.vendorName}>
            {vendors[0]?.vendorName || "None"}
          </p>
          <span className="text-[10px] text-purple-300/80 font-mono tabular-nums">
            {vendors[0]
              ? `${formatCurrency(vendors[0].totalSpend)} (${vendors[0].percentOfTotal.toFixed(1)}%)`
              : "No spend recorded"}
          </span>
        </div>
      </div>

      {/* Actionable Compliance & Categorization Warnings */}
      {missingW9Over600.length > 0 ? (
        <ReportWarningBanner
          severity="error"
          title="1099-NEC Contractors Missing W-9"
          badgeText={`${missingW9Over600.length} Critical`}
          message={
            <>
              {missingW9Over600.length} payee(s) crossed the $600 non-card 1099-NEC threshold without a W-9 on file:{" "}
              <strong>{missingW9Over600.slice(0, 3).map((v) => v.vendorName).join(", ")}</strong>
              {missingW9Over600.length > 3 ? ` +${missingW9Over600.length - 3} more` : ""}. Click any{" "}
              <strong>W-9</strong> badge below to record W-9 status, entity class, or corporate exemption.
            </>
          }
          actions={[
            {
              label: filterMode === "MISSING_W9" ? "Show All Vendors" : `Filter Missing W-9 (${missingW9Vendors.length})`,
              onClick: () => setFilterMode((m) => (m === "MISSING_W9" ? "ALL" : "MISSING_W9")),
              variant: "danger",
            },
            {
              label: `Fix ${missingW9Over600[0].vendorName} Now →`,
              onClick: () => setEditingVendor(missingW9Over600[0]),
              variant: "warning",
            },
          ]}
        />
      ) : missingW9Vendors.length > 0 ? (
        <ReportWarningBanner
          severity="warning"
          title="Vendors Missing W-9 Records"
          badgeText={`${missingW9Vendors.length} Vendors`}
          message="Click any W-9 badge in the table below to update Form W-9 status, mark corporate exemptions (S-Corp/C-Corp), or save TIN last 4."
          actions={[
            {
              label: filterMode === "MISSING_W9" ? "Show All Vendors" : `Show Missing W-9 (${missingW9Vendors.length})`,
              onClick: () => setFilterMode((m) => (m === "MISSING_W9" ? "ALL" : "MISSING_W9")),
              variant: "warning",
            },
          ]}
        />
      ) : null}

      {uncategorizedVendors.length > 0 && (
        <ReportWarningBanner
          severity="warning"
          title="Payees Assigned to Uncategorized (9999)"
          badgeText={`${uncategorizedVendors.length} Payees`}
          message={`${uncategorizedVendors.map((v) => v.vendorName).slice(0, 3).join(", ")} still have uncategorized expenses as their primary category.`}
          actions={[
            {
              label: filterMode === "UNCATEGORIZED" ? "Show All" : "Filter Uncategorized",
              onClick: () => setFilterMode((m) => (m === "UNCATEGORIZED" ? "ALL" : "UNCATEGORIZED")),
              variant: "warning",
            },
            ...(onViewUncategorized
              ? [
                  {
                    label: "Open Ledger Uncategorized →",
                    onClick: () => {
                      onViewUncategorized();
                      onClose?.();
                    },
                    variant: "primary" as const,
                  },
                ]
              : []),
          ]}
        />
      )}

      {/* Filter & Search Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 bg-[#0a0c10] border border-white/10 rounded-xl px-3 py-2 sm:px-3.5 sm:py-2.5">
        <div className="flex items-center gap-1.5 overflow-x-auto no-scrollbar max-w-full sm:flex-wrap">
          {(
            [
              { id: "ALL", label: `All Payees (${vendors.length})` },
              { id: "MISSING_W9", label: `Missing W-9 (${missingW9Vendors.length})` },
              { id: "NEC_REPORTABLE", label: `1099-NEC (${necReportableVendors.length})` },
              { id: "UNCATEGORIZED", label: `Uncategorized (${uncategorizedVendors.length})` },
            ] as const
          ).map((chip) => (
            <button
              key={chip.id}
              type="button"
              onClick={() => setFilterMode(chip.id)}
              className={`px-2.5 py-1 rounded-lg text-xs font-semibold border cursor-pointer transition-colors whitespace-nowrap shrink-0 ${
                filterMode === chip.id
                  ? "bg-purple-500/20 text-purple-200 border-purple-500/40"
                  : "bg-white/5 text-zinc-400 border-white/10 hover:text-white hover:bg-white/10"
              }`}
            >
              {chip.label}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-2 w-full sm:w-auto">
          <div className="flex-1 min-w-[160px] sm:w-56">
            <Input
              type="search"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="Search vendor or category..."
              aria-label="Search vendor spend"
              className="text-xs py-1.5"
            />
          </div>
          {(filterMode !== "ALL" || searchQuery) && (
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => {
                setFilterMode("ALL");
                setSearchQuery("");
              }}
            >
              Reset
            </Button>
          )}
        </div>
      </div>

      {/* Sortable Vendor Table */}
      <DataTable
        columns={columns}
        data={filteredVendors}
        rowKey={(v) => `${v.vendorId || "uv"}-${v.vendorName}`}
        onRowClick={(v) => setEditingVendor(v)}
        rowTitle={(v) => `Click to manage W-9 & 1099 status for ${v.vendorName}`}
        sortField={sortField}
        sortDirection={sortDir}
        onSort={handleSort}
        mobileCardRender={(v, idx) => {
          const w9 = v.w9Status || "MISSING";
          const isActionable = !v.isCorpExempt && (w9 === "MISSING" || w9 === "REQUESTED");
          const isUncat =
            !v.primaryCategoryCode ||
            v.primaryCategoryCode === "9999" ||
            (v.primaryCategoryName || "").toLowerCase() === "uncategorized";
          return (
            <div
              onClick={() => setEditingVendor(v)}
              className="p-3 space-y-2 hover:bg-white/[0.03] cursor-pointer transition-colors"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0 flex-1 flex-wrap">
                  <span className="text-[10px] font-mono font-bold text-zinc-400 shrink-0">#{idx + 1}</span>
                  <span className="font-semibold text-white text-xs break-words">{v.vendorName}</span>
                  {(v.reportable1099Nec ?? v.requires1099Nec) ? (
                    <Badge variant="warning" size="sm">1099-NEC</Badge>
                  ) : v.isCorpExempt ? (
                    <Badge variant="info" size="sm">Corp Exempt</Badge>
                  ) : null}
                </div>
                <div className="text-right shrink-0">
                  <div className="font-mono tabular-nums font-bold text-white text-xs whitespace-nowrap">
                    {formatCurrency(v.totalSpend)}
                  </div>
                  <div className="text-[10px] font-mono tabular-nums text-zinc-400">
                    {v.percentOfTotal.toFixed(1)}%
                  </div>
                </div>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-2 text-[11px]">
                <div className="flex items-center gap-1.5 flex-wrap">
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      setEditingVendor(v);
                    }}
                    className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10px] font-semibold border cursor-pointer ${
                      w9 === "ON_FILE"
                        ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30"
                        : w9 === "EXEMPT"
                        ? "bg-zinc-500/15 text-zinc-300 border-white/15"
                        : w9 === "REQUESTED"
                        ? "bg-amber-500/15 text-amber-300 border-amber-500/30"
                        : "bg-rose-500/15 text-rose-300 border-rose-500/35"
                    }`}
                  >
                    <span>W-9: {w9}</span>
                    <span className="opacity-75">{isActionable ? "• Fix" : "✎"}</span>
                  </button>
                  {isUncat && onViewUncategorized ? (
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        onViewUncategorized();
                        onClose?.();
                      }}
                      className="px-2 py-0.5 rounded-full text-[10px] font-semibold bg-amber-500/15 border border-amber-500/35 text-amber-300 cursor-pointer"
                    >
                      Uncategorized • Fix →
                    </button>
                  ) : (
                    <Badge variant="neutral" size="sm">
                      {v.primaryCategoryName || "Uncategorized"}
                    </Badge>
                  )}
                </div>
                <span className="text-[10px] font-mono tabular-nums text-zinc-400 whitespace-nowrap">
                  {v.transactionCount} txns · NEC {formatCurrency(v.nonCardSpend ?? 0)}
                </span>
              </div>
            </div>
          );
        }}
        emptyState={
          <div className="py-8 text-center text-zinc-400 text-xs rounded-xl border border-white/10 bg-[#0a0c10]">
            {vendors.length === 0
              ? "No vendor expenses found in this date range."
              : "No vendors match the current W-9 or search filter."}
          </div>
        }
      />

      <VendorTaxQuickFixModal
        vendor={editingVendor}
        onClose={() => setEditingVendor(null)}
        onSaved={() => onRefresh?.()}
      />
    </div>
  );
}
