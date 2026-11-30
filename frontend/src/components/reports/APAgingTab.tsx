import { useMemo, useState } from "react";
import { Badge } from "../ui/Badge";
import { DataTable, type DataTableColumn } from "../ui/DataTable";
import { Input } from "../ui/Input";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import type { APAgingExpenseItem, APAgingReport } from "../../types/models";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatCurrency } from "../../utils/formatCurrency";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface APAgingTabProps {
  report: APAgingReport | null;
  isLoading: boolean;
  basis?: "ACCRUAL" | "CASH";
  onInspectBill?: (expenseId: number) => void;
}

interface APAgingRow extends APAgingExpenseItem {
  bucketName: string;
}

type SortKey = "vendor" | "billDate" | "dueDate" | "daysOverdue" | "totalAmount" | "balanceDue";

export function APAgingTab({
  report,
  isLoading,
  onInspectBill,
}: APAgingTabProps) {
  const [bucketFilter, setBucketFilter] = useState<string>("ALL");
  const [searchQuery, setSearchQuery] = useState("");
  const [overdueOnly, setOverdueOnly] = useState(false);
  const [sortField, setSortField] = useState<SortKey>("daysOverdue");
  const [sortDirection, setSortDirection] = useState<"asc" | "desc">("desc");

  const allBills: APAgingRow[] = useMemo(() => {
    if (!report?.buckets) return [];
    return report.buckets.flatMap((b) =>
      (b.expenses || []).map((exp) => ({ ...exp, bucketName: b.bucketName }))
    );
  }, [report]);

  const severelyOverdueBills = useMemo(
    () => allBills.filter((b) => b.daysOverdue >= 30),
    [allBills]
  );

  const severelyOverdueTotal = useMemo(
    () => severelyOverdueBills.reduce((sum, b) => sum + b.balanceDue, 0),
    [severelyOverdueBills]
  );

  const topOverdueBill = useMemo(
    () => [...allBills].sort((a, b) => b.daysOverdue - a.daysOverdue || b.balanceDue - a.balanceDue)[0],
    [allBills]
  );

  const filteredRows = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const list = allBills.filter((item) => {
      if (bucketFilter !== "ALL" && item.bucketName !== bucketFilter) return false;
      if (overdueOnly && item.daysOverdue <= 0) return false;
      if (
        q &&
        !item.vendor.toLowerCase().includes(q) &&
        !(item.description || "").toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });

    return [...list].sort((a, b) => {
      let cmp = 0;
      switch (sortField) {
        case "vendor":
          cmp = a.vendor.localeCompare(b.vendor);
          break;
        case "billDate":
          cmp = (a.billDate || "").localeCompare(b.billDate || "");
          break;
        case "dueDate":
          cmp = (a.dueDate || "").localeCompare(b.dueDate || "");
          break;
        case "daysOverdue":
          cmp = a.daysOverdue - b.daysOverdue;
          break;
        case "totalAmount":
          cmp = a.totalAmount - b.totalAmount;
          break;
        case "balanceDue":
          cmp = a.balanceDue - b.balanceDue;
          break;
      }
      return sortDirection === "asc" ? cmp : -cmp;
    });
  }, [allBills, bucketFilter, overdueOnly, searchQuery, sortField, sortDirection]);

  const handleSort = (field: string) => {
    const nextField = field as SortKey;
    if (sortField === nextField) {
      setSortDirection((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortField(nextField);
      setSortDirection(nextField === "vendor" ? "asc" : "desc");
    }
  };

  if (!report && isLoading) {
    return (
      <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
        <LoadingSpinner size="lg" color="text-rose-500" className="mb-3" />
        <p className="text-sm">Calculating Accounts Payable Aging buckets...</p>
      </div>
    );
  }

  if (!report) {
    return (
      <div className="py-10 text-center text-zinc-500 text-sm rounded-xl border border-white/10 bg-[#0a0c10]">
        No Accounts Payable aging data loaded.
      </div>
    );
  }

  const columns: DataTableColumn<APAgingRow>[] = [
    {
      key: "vendor",
      label: "Vendor / Bill",
      sortable: true,
      render: (bill) => (
        <div className="min-w-0">
          <div className="font-semibold text-white truncate max-w-[220px]">{bill.vendor}</div>
          {bill.description && (
            <div className="text-[11px] text-zinc-500 truncate max-w-[260px]">{bill.description}</div>
          )}
        </div>
      ),
    },
    {
      key: "billDate",
      label: "Bill Date",
      sortable: true,
      cellClassName: "text-zinc-400 font-mono text-xs whitespace-nowrap",
      render: (bill) => formatDateMMDDYYYY(bill.billDate),
    },
    {
      key: "dueDate",
      label: "Due Date",
      sortable: true,
      cellClassName: "text-zinc-300 font-mono text-xs whitespace-nowrap",
      render: (bill) => formatDateMMDDYYYY(bill.dueDate),
    },
    {
      key: "daysOverdue",
      label: "Aging",
      sortable: true,
      render: (bill) => {
        if (bill.daysOverdue > 60) {
          return <Badge variant="danger">{bill.daysOverdue}d overdue</Badge>;
        }
        if (bill.daysOverdue > 0) {
          return <Badge variant="warning">{bill.daysOverdue}d overdue</Badge>;
        }
        return <Badge variant="success">Current</Badge>;
      },
    },
    {
      key: "totalAmount",
      label: "Bill Total",
      sortable: true,
      align: "right",
      cellClassName: "text-zinc-400 font-mono tabular-nums text-xs",
      render: (bill) => formatCurrency(bill.totalAmount),
    },
    {
      key: "balanceDue",
      label: "Balance Due",
      sortable: true,
      align: "right",
      cellClassName: "text-rose-400 font-mono font-bold tabular-nums",
      render: (bill) => formatCurrency(bill.balanceDue),
    },
  ];

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* KPI Summary Strip */}
      <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Total Open Payables
          </span>
          <p className="fluid-kpi-xl font-black text-rose-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalPayables)}
          </p>
          <span className="text-[10px] text-zinc-500">
            As of {formatDateMMDDYYYY(report.asOfDate)}
          </span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Current (Not Due)
          </span>
          <p className="fluid-kpi-xl font-black text-emerald-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalCurrent)}
          </p>
          <span className="text-[10px] text-zinc-500">
            Within vendor payment terms
          </span>
        </div>

        <div
          className={`cq-card rounded-xl border p-2.5 sm:p-3.5 min-w-0 ${
            report.totalOverdue > 0
              ? "border-amber-500/30 bg-amber-500/5"
              : "border-white/10 bg-[#0a0c10]"
          }`}
        >
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Total Overdue A/P
          </span>
          <p
            className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${
              report.totalOverdue > 0 ? "text-amber-300" : "text-zinc-300"
            }`}
          >
            {formatCurrency(report.totalOverdue)}
          </p>
          <span className="text-[10px] text-zinc-500">
            {report.totalPayables > 0
              ? `${((report.totalOverdue / report.totalPayables) * 100).toFixed(0)}% past due`
              : "No overdue payables"}
          </span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Open Unpaid Bills
          </span>
          <p className="fluid-kpi-xl font-black text-white mt-1 font-mono tabular-nums whitespace-nowrap">
            {report.billCount}
          </p>
          <span className="text-[10px] text-zinc-500">
            Accrual GL 2000 sub-ledger
          </span>
        </div>
      </div>

      {/* Interactive Overdue Warning */}
      {severelyOverdueBills.length > 0 && (
        <ReportWarningBanner
          severity={severelyOverdueBills.some((b) => b.daysOverdue > 60) ? "error" : "warning"}
          title="Overdue Vendor Payables Attention Needed"
          badgeText={`${severelyOverdueBills.length} Bill${severelyOverdueBills.length === 1 ? "" : "s"} 30+ Days Past Due`}
          message={`${formatCurrency(severelyOverdueTotal)} in vendor bills are 30+ days past due${
            topOverdueBill
              ? ` (oldest: ${topOverdueBill.vendor} — ${topOverdueBill.daysOverdue}d overdue, ${formatCurrency(
                  topOverdueBill.balanceDue
                )}).`
              : "."
          }`}
          actions={[
            {
              label: overdueOnly ? "Show All Bills" : "Filter Overdue Bills",
              variant: "warning",
              onClick: () => {
                setBucketFilter("ALL");
                setOverdueOnly((v) => !v);
              },
            },
            ...(topOverdueBill && onInspectBill
              ? [
                  {
                    label: `Inspect ${topOverdueBill.vendor}`,
                    variant: "secondary" as const,
                    onClick: () => onInspectBill(topOverdueBill.id),
                  },
                ]
              : []),
          ]}
        />
      )}

      {/* Interactive 5-Bucket Filter Cards */}
      <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-2">
        {(report.buckets || []).map((b) => {
          const isSelected = bucketFilter === b.bucketName;
          return (
            <button
              key={b.bucketName}
              type="button"
              onClick={() => setBucketFilter((prev) => (prev === b.bucketName ? "ALL" : b.bucketName))}
              className={`cq-card rounded-xl border p-2.5 text-left transition-all cursor-pointer min-w-0 ${
                isSelected
                  ? "bg-rose-500/15 border-rose-500/40 ring-1 ring-rose-500/30"
                  : "bg-[#0a0c10] border-white/10 hover:border-white/20 hover:bg-white/[0.03]"
              }`}
            >
              <div className="flex items-center justify-between gap-1">
                <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
                  {b.bucketName}
                </span>
                <span className="text-[10px] font-mono text-zinc-500">{b.count}</span>
              </div>
              <p className="fluid-kpi-base font-black text-white font-mono tabular-nums mt-1 whitespace-nowrap">
                {formatCurrency(b.totalAmount)}
              </p>
            </button>
          );
        })}
      </div>

      {/* Filter & Search Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2.5 bg-[#0a0c10] border border-white/10 rounded-xl p-2.5">
        <div className="flex items-center gap-1.5 flex-wrap">
          <button
            type="button"
            onClick={() => {
              setBucketFilter("ALL");
              setOverdueOnly(false);
            }}
            className={`px-2.5 py-1 rounded-lg text-xs font-medium transition-colors cursor-pointer ${
              bucketFilter === "ALL" && !overdueOnly
                ? "bg-white/15 text-white"
                : "text-zinc-400 hover:text-white hover:bg-white/5"
            }`}
          >
            All Open ({allBills.length})
          </button>
          <button
            type="button"
            onClick={() => setOverdueOnly((v) => !v)}
            className={`px-2.5 py-1 rounded-lg text-xs font-medium transition-colors cursor-pointer ${
              overdueOnly
                ? "bg-amber-500/20 text-amber-300 border border-amber-500/30"
                : "text-zinc-400 hover:text-white hover:bg-white/5"
            }`}
          >
            Overdue Only ({allBills.filter((b) => b.daysOverdue > 0).length})
          </button>
          {bucketFilter !== "ALL" && (
            <Badge variant="info" size="sm">
              Bucket: {bucketFilter}
            </Badge>
          )}
        </div>

        <div className="w-full sm:w-64">
          <Input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="Search vendor or bill..."
            aria-label="Search open payables"
            className="text-xs py-1.5"
          />
        </div>
      </div>

      {/* Bills Table */}
      <div className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden">
        <DataTable
          columns={columns}
          data={filteredRows}
          rowKey={(row) => `${row.bucketName}-${row.id}`}
          sortField={sortField}
          sortDirection={sortDirection}
          onSort={handleSort}
          onRowClick={onInspectBill ? (bill) => onInspectBill(bill.id) : undefined}
          rowTitle={onInspectBill ? (bill) => `Inspect bill from ${bill.vendor}` : undefined}
          mobileCardRender={(bill) => (
            <div
              onClick={onInspectBill ? () => onInspectBill(bill.id) : undefined}
              className={`p-3 space-y-1.5 ${onInspectBill ? "hover:bg-white/[0.03] cursor-pointer" : ""}`}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <div className="font-semibold text-white text-xs break-words">{bill.vendor}</div>
                  {bill.description && (
                    <div className="text-[11px] text-zinc-500 truncate">{bill.description}</div>
                  )}
                </div>
                <div className="text-right shrink-0">
                  <div className="font-mono font-bold tabular-nums text-rose-400 text-xs whitespace-nowrap">
                    {formatCurrency(bill.balanceDue)}
                  </div>
                  <div className="text-[10px] font-mono text-zinc-400 whitespace-nowrap">
                    Tot {formatCurrency(bill.totalAmount)}
                  </div>
                </div>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-2 text-[10px] font-mono text-zinc-400">
                <span>Due {formatDateMMDDYYYY(bill.dueDate)}</span>
                {bill.daysOverdue > 60 ? (
                  <Badge variant="danger">{bill.daysOverdue}d overdue</Badge>
                ) : bill.daysOverdue > 0 ? (
                  <Badge variant="warning">{bill.daysOverdue}d overdue</Badge>
                ) : (
                  <Badge variant="success">Current</Badge>
                )}
              </div>
            </div>
          )}
          emptyState={
            allBills.length === 0
              ? "Zero open unpaid vendor bills as of this date."
              : "No bills match the selected bucket or search filter."
          }
        />
      </div>
    </div>
  );
}
