import { useMemo, useState } from "react";
import type { CustomerIncomeItem, CustomerIncomeReport } from "../../types/models";
import { formatCurrency } from "../../utils/formatCurrency";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { DataTable, type DataTableColumn, type DataTableSortDirection } from "../ui/DataTable";
import { Input } from "../ui/Input";
import { LoadingSpinner } from "../ui/LoadingSpinner";

interface CustomerIncomeTabProps {
  report: CustomerIncomeReport | null;
  isLoading: boolean;
  basis?: "ACCRUAL" | "CASH";
}

function downloadCustomerIncomeCSV(report: CustomerIncomeReport) {
  const esc = (v: string | number) => {
    const raw = String(v ?? "");
    const safe = /^[=+\-@\t\r]/.test(raw) ? `'${raw}` : raw;
    return `"${safe.replace(/"/g, '""')}"`;
  };
  const header = [
    "Customer",
    "Invoices",
    "Gross Invoiced",
    "Credit Memos",
    "Net Income",
    "% of Total",
    "Open A/R Balance",
  ];
  const rows = (report.customers || []).map((c) => [
    esc(c.customerName),
    c.invoiceCount,
    c.grossInvoiced.toFixed(2),
    c.creditMemos.toFixed(2),
    c.netIncome.toFixed(2),
    `${c.percentOfTotal.toFixed(2)}%`,
    c.openBalance.toFixed(2),
  ]);
  const csv = ["\uFEFF" + header.join(","), ...rows.map((r) => r.join(","))].join("\n");
  const blob = new Blob([csv], { type: "text/csv;charset=utf-8;" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `income-by-customer-${report.basis.toLowerCase()}.csv`;
  a.click();
  URL.revokeObjectURL(url);
}

export function CustomerIncomeTab({ report, isLoading, basis = "ACCRUAL" }: CustomerIncomeTabProps) {
  const [searchQuery, setSearchQuery] = useState("");
  const [sortField, setSortField] = useState<string>("netIncome");
  const [sortDir, setSortDir] = useState<DataTableSortDirection>("desc");

  const customers = useMemo(() => report?.customers ?? [], [report?.customers]);

  const totalOpenAR = useMemo(
    () => customers.reduce((sum, c) => sum + (c.openBalance || 0), 0),
    [customers]
  );

  const sortedCustomers = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const filtered = q
      ? customers.filter((c) => c.customerName.toLowerCase().includes(q))
      : customers;
    return [...filtered].sort((a, b) => {
      let cmp: number;
      switch (sortField) {
        case "customerName":
          cmp = a.customerName.localeCompare(b.customerName);
          break;
        case "invoiceCount":
          cmp = a.invoiceCount - b.invoiceCount;
          break;
        case "grossInvoiced":
          cmp = a.grossInvoiced - b.grossInvoiced;
          break;
        case "creditMemos":
          cmp = a.creditMemos - b.creditMemos;
          break;
        case "openBalance":
          cmp = a.openBalance - b.openBalance;
          break;
        case "percentOfTotal":
          cmp = a.percentOfTotal - b.percentOfTotal;
          break;
        default:
          cmp = a.netIncome - b.netIncome;
          break;
      }
      return sortDir === "asc" ? cmp : -cmp;
    });
  }, [customers, searchQuery, sortField, sortDir]);

  const handleSort = (field: string) => {
    if (sortField === field) {
      setSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortField(field);
      setSortDir(field === "customerName" ? "asc" : "desc");
    }
  };

  if (isLoading && !report) {
    return (
      <div className="py-12 flex justify-center">
        <LoadingSpinner size="lg" color="text-emerald-400" />
      </div>
    );
  }

  if (!report) {
    return (
      <div className="py-10 text-center text-zinc-400 text-sm rounded-xl border border-white/10 bg-[#0a0c10]">
        No customer income data available for this date range.
      </div>
    );
  }

  const effectiveBasis = (report.basis || basis).toUpperCase() === "CASH" ? "CASH" : "ACCRUAL";

  const columns: DataTableColumn<CustomerIncomeItem>[] = [
    {
      key: "customerName",
      label: "Customer",
      sortable: true,
      render: (c) => <span className="font-medium text-white">{c.customerName}</span>,
    },
    {
      key: "invoiceCount",
      label: "Invoices",
      sortable: true,
      align: "right",
      render: (c) => <span className="font-mono tabular-nums text-zinc-300">{c.invoiceCount}</span>,
    },
    {
      key: "grossInvoiced",
      label: effectiveBasis === "CASH" ? "Net Receipts (excl. Tax)" : "Gross Invoiced",
      sortable: true,
      align: "right",
      render: (c) => (
        <span className="font-mono tabular-nums text-zinc-200">{formatCurrency(c.grossInvoiced)}</span>
      ),
    },
    {
      key: "creditMemos",
      label: "Credit Memos",
      sortable: true,
      align: "right",
      render: (c) => (
        <span className="font-mono tabular-nums text-amber-300">{formatCurrency(c.creditMemos)}</span>
      ),
    },
    {
      key: "netIncome",
      label: "Net Income",
      sortable: true,
      align: "right",
      render: (c) => (
        <span className="font-mono tabular-nums font-bold text-emerald-300">
          {formatCurrency(c.netIncome)}
        </span>
      ),
    },
    {
      key: "percentOfTotal",
      label: "Share",
      sortable: true,
      render: (c) => {
        const width = Math.max(0, Math.min(100, c.percentOfTotal));
        return (
          <div className="flex items-center gap-2 min-w-[110px]">
            <div className="flex-1 h-1.5 rounded-full bg-white/10 overflow-hidden">
              <div
                className="h-full bg-emerald-400 rounded-full"
                style={{ width: `${width}%` }}
              />
            </div>
            <span className="text-[11px] font-mono tabular-nums text-zinc-300 w-12 text-right">
              {c.percentOfTotal.toFixed(1)}%
            </span>
          </div>
        );
      },
    },
    {
      key: "openBalance",
      label: "Open A/R",
      sortable: true,
      align: "right",
      render: (c) => (
        <span className={`font-mono tabular-nums ${c.openBalance > 0 ? "text-amber-300" : "text-zinc-500"}`}>
          {formatCurrency(c.openBalance)}
        </span>
      ),
    },
  ];

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-3.5 min-w-0">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
              Total Customer Revenue
            </span>
            <Badge variant={effectiveBasis === "CASH" ? "info" : "success"} size="sm">
              {effectiveBasis === "CASH" ? "Cash" : "Accrual"}
            </Badge>
          </div>
          <p className="fluid-kpi-xl font-black font-mono tabular-nums text-emerald-300 mt-1 whitespace-nowrap">
            {formatCurrency(report.totalRevenue)}
          </p>
        </div>

        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Active Revenue Sources
          </span>
          <p className="fluid-kpi-xl font-black font-mono tabular-nums text-white mt-1">
            {report.customerCount}
          </p>
        </div>

        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Total Open A/R Balance
          </span>
          <p className="fluid-kpi-xl font-black font-mono tabular-nums text-amber-300 mt-1 whitespace-nowrap">
            {formatCurrency(totalOpenAR)}
          </p>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="w-full sm:w-64">
          <Input
            placeholder="Filter by customer name..."
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            className="text-xs"
          />
        </div>
        <Button
          type="button"
          variant="secondary"
          size="sm"
          onClick={() => downloadCustomerIncomeCSV(report)}
          disabled={customers.length === 0}
        >
          Export Customer CSV
        </Button>
      </div>

      <DataTable
        columns={columns}
        data={sortedCustomers}
        rowKey={(c) => (c.customerId ? `cid-${c.customerId}` : `cname-${c.customerName}`)}
        sortField={sortField}
        sortDirection={sortDir}
        onSort={handleSort}
        emptyState={
          <div className="py-8 text-center text-zinc-400 text-xs rounded-xl border border-white/10 bg-[#0a0c10]">
            No customer income recorded in this date range.
          </div>
        }
      />
    </div>
  );
}
