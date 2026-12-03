import { useMemo, useState } from "react";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { DataTable, type DataTableColumn, type DataTableSortDirection } from "../ui/DataTable";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import type { ARAgingInvoiceItem, ARAgingReport, ARClientSummary } from "../../types/models";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatCurrency } from "../../utils/formatCurrency";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface ARAgingTabProps {
  report: ARAgingReport | null;
  isLoading: boolean;
  onOpenInvoiceDetail?: (invoiceId: number) => void;
}

type EnrichedARInvoice = ARAgingInvoiceItem & { bucketName: string };

export function ARAgingTab({
  report,
  isLoading,
  onOpenInvoiceDetail,
}: ARAgingTabProps) {
  const [selectedBucket, setSelectedBucket] = useState<string>("ALL");
  const [selectedClient, setSelectedClient] = useState<string>("ALL");
  const [invSortField, setInvSortField] = useState<string>("daysOverdue");
  const [invSortDir, setInvSortDir] = useState<DataTableSortDirection>("desc");
  const [clientSortField, setClientSortField] = useState<string>("totalOutstanding");
  const [clientSortDir, setClientSortDir] = useState<DataTableSortDirection>("desc");

  const allInvoices: EnrichedARInvoice[] = useMemo(
    () =>
      report
        ? (report.buckets ?? []).flatMap((b) =>
            (b.invoices || []).map((inv) => ({ ...inv, bucketName: b.bucketName }))
          )
        : [],
    [report]
  );

  const critical60Plus = useMemo(
    () => allInvoices.filter((inv) => inv.daysOverdue >= 60),
    [allInvoices]
  );

  const filteredInvoices = useMemo(() => {
    const list = allInvoices.filter((inv) => {
      if (selectedBucket !== "ALL" && inv.bucketName !== selectedBucket) return false;
      if (selectedClient !== "ALL" && inv.clientName !== selectedClient) return false;
      return true;
    });
    return [...list].sort((a, b) => {
      let cmp: number;
      switch (invSortField) {
        case "invoiceNumber":
          cmp = a.invoiceNumber.localeCompare(b.invoiceNumber);
          break;
        case "clientName":
          cmp = a.clientName.localeCompare(b.clientName);
          break;
        case "dueDate":
          cmp = a.dueDate.localeCompare(b.dueDate);
          break;
        case "balanceDue":
          cmp = a.balanceDue - b.balanceDue;
          break;
        case "daysOverdue":
          cmp = a.daysOverdue - b.daysOverdue;
          break;
        default:
          cmp = a.totalAmount - b.totalAmount;
          break;
      }
      return invSortDir === "asc" ? cmp : -cmp;
    });
  }, [allInvoices, invSortDir, invSortField, selectedBucket, selectedClient]);

  const sortedClients = useMemo(() => {
    const clients = report?.clients || [];
    return [...clients].sort((a, b) => {
      let cmp: number;
      switch (clientSortField) {
        case "clientName":
          cmp = a.clientName.localeCompare(b.clientName);
          break;
        case "invoiceCount":
          cmp = a.invoiceCount - b.invoiceCount;
          break;
        case "currentAmount":
          cmp = a.currentAmount - b.currentAmount;
          break;
        case "overdueAmount":
          cmp = a.overdueAmount - b.overdueAmount;
          break;
        default:
          cmp = a.totalOutstanding - b.totalOutstanding;
          break;
      }
      return clientSortDir === "asc" ? cmp : -cmp;
    });
  }, [clientSortDir, clientSortField, report?.clients]);

  const handleInvSort = (field: string) => {
    if (invSortField === field) {
      setInvSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setInvSortField(field);
      setInvSortDir(field === "invoiceNumber" || field === "clientName" ? "asc" : "desc");
    }
  };

  const handleClientSort = (field: string) => {
    if (clientSortField === field) {
      setClientSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setClientSortField(field);
      setClientSortDir(field === "clientName" ? "asc" : "desc");
    }
  };

  if (isLoading && !report) {
    return (
      <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
        <LoadingSpinner size="lg" color="text-rose-400" className="mb-3" />
        <p className="text-sm">Calculating A/R aging buckets and invoice statuses...</p>
      </div>
    );
  }

  if (!report) return null;

  const invoiceColumns: DataTableColumn<EnrichedARInvoice>[] = [
    {
      key: "invoiceNumber",
      label: "Invoice #",
      sortable: true,
      render: (inv) => <span className="font-mono font-bold text-white">{inv.invoiceNumber}</span>,
    },
    {
      key: "clientName",
      label: "Customer / Client",
      sortable: true,
      render: (inv) => <span className="font-semibold text-zinc-200">{inv.clientName}</span>,
    },
    {
      key: "dueDate",
      label: "Issue / Due",
      sortable: true,
      render: (inv) => (
        <div className="text-zinc-400 font-mono tabular-nums">
          <span>{formatDateMMDDYYYY(inv.issueDate)}</span>
          <span className="text-[10px] text-zinc-500 block">Due: {formatDateMMDDYYYY(inv.dueDate)}</span>
        </div>
      ),
    },
    {
      key: "status",
      label: "Status",
      render: (inv) => {
        const badgeVariant =
          inv.status === "OVERDUE"
            ? "danger"
            : inv.status === "PARTIALLY_PAID"
            ? "warning"
            : "info";
        return (
          <Badge variant={badgeVariant} size="sm" glow={inv.status === "OVERDUE"}>
            {inv.status === "PARTIALLY_PAID" ? "PARTIAL" : inv.status}
          </Badge>
        );
      },
    },
    {
      key: "daysOverdue",
      label: "Overdue",
      sortable: true,
      render: (inv) =>
        inv.daysOverdue > 0 ? (
          <Badge variant="danger" size="sm" className="font-mono">
            {inv.daysOverdue}d overdue
          </Badge>
        ) : (
          <Badge variant="success" size="sm">Current</Badge>
        ),
    },
    {
      key: "bucketName",
      label: "Aging Bucket",
      render: (inv) => <Badge variant="neutral" size="sm">{inv.bucketName}</Badge>,
    },
    {
      key: "totalAmount",
      label: "Invoiced",
      sortable: true,
      align: "right",
      render: (inv) => <span className="font-mono tabular-nums text-zinc-300">{formatCurrency(inv.totalAmount)}</span>,
    },
    {
      key: "amountPaid",
      label: "Paid",
      align: "right",
      render: (inv) => (
        <span className="font-mono tabular-nums text-zinc-400">
          {inv.amountPaid > 0 ? formatCurrency(inv.amountPaid) : "—"}
        </span>
      ),
    },
    {
      key: "balanceDue",
      label: "Balance Due",
      sortable: true,
      align: "right",
      render: (inv) => <span className="font-mono tabular-nums font-bold text-white">{formatCurrency(inv.balanceDue)}</span>,
    },
    {
      key: "actions",
      label: <span className="sr-only">Actions</span>,
      align: "right",
      render: (inv) =>
        onOpenInvoiceDetail ? (
          <Button
            variant="secondary"
            size="sm"
            onClick={(e) => {
              e.stopPropagation();
              onOpenInvoiceDetail(inv.id);
            }}
            title="Inspect invoice & record payment"
          >
            View
          </Button>
        ) : null,
    },
  ];

  const clientColumns: DataTableColumn<ARClientSummary>[] = [
    {
      key: "clientName",
      label: "Client Name",
      sortable: true,
      render: (c) => (
        <span className="font-semibold text-white flex items-center gap-2">
          <span>{c.clientName}</span>
          {selectedClient === c.clientName && <Badge variant="info" size="sm">Filtered</Badge>}
        </span>
      ),
    },
    {
      key: "invoiceCount",
      label: "Open Invoices",
      sortable: true,
      align: "right",
      render: (c) => <span className="font-mono tabular-nums text-zinc-300">{c.invoiceCount}</span>,
    },
    {
      key: "currentAmount",
      label: "Current",
      sortable: true,
      align: "right",
      render: (c) => <span className="font-mono tabular-nums text-emerald-400">{formatCurrency(c.currentAmount)}</span>,
    },
    {
      key: "overdueAmount",
      label: "Overdue",
      sortable: true,
      align: "right",
      render: (c) => (
        <span className={`font-mono tabular-nums font-bold ${c.overdueAmount > 0 ? "text-rose-400" : "text-zinc-400"}`}>
          {formatCurrency(c.overdueAmount)}
        </span>
      ),
    },
    {
      key: "totalOutstanding",
      label: "Total Outstanding",
      sortable: true,
      align: "right",
      render: (c) => <span className="font-mono tabular-nums font-bold text-white">{formatCurrency(c.totalOutstanding)}</span>,
    },
  ];

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* KPI Cards */}
      <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-3 gap-2 sm:gap-2.5">
        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Total Receivables
          </span>
          <p className="fluid-kpi-xl font-black text-white mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalReceivables)}
          </p>
          <span className="text-[10px] text-zinc-500">Uncollected invoice balance</span>
        </div>

        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Current (Not Due Yet)
          </span>
          <p className="fluid-kpi-xl font-black text-emerald-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalCurrent)}
          </p>
          <span className="text-[10px] text-zinc-500">Within payment terms</span>
        </div>

        <div className="cq-card bg-rose-500/10 border border-rose-500/30 rounded-xl p-2.5 sm:p-3.5 min-w-0">
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[10px] font-bold uppercase tracking-wider text-rose-300">
              Total Overdue
            </span>
            {report.totalOverdue > 0 && (
              <Badge variant="danger" size="sm" glow>Action Needed</Badge>
            )}
          </div>
          <p className="fluid-kpi-xl font-black text-rose-300 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalOverdue)}
          </p>
          <span className="text-[10px] text-rose-400/80">Past contractual due date</span>
        </div>

        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Open Invoices
          </span>
          <p className="fluid-kpi-xl font-black text-zinc-200 mt-1 font-mono tabular-nums whitespace-nowrap">
            {report.invoiceCount}
          </p>
          <span className="text-[10px] text-zinc-500">
            Across {(report.clients || []).length} clients
          </span>
        </div>

        <div className="cq-card bg-[#0a0c10] border border-white/10 rounded-xl p-2.5 sm:p-3.5 min-w-0">
          <div className="flex items-center justify-between gap-1.5 flex-wrap">
            <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
              DSO (Days Sales Outstanding)
            </span>
            <Badge variant="neutral" size="sm" className="font-mono">
              {report.salesDays}d window
            </Badge>
          </div>
          <p className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${report.dsoDays > 60 ? "text-rose-300" : "text-cyan-300"}`}>
            {report.dsoDays.toFixed(1)} days
          </p>
          <span className="text-[10px] text-zinc-400 font-mono tabular-nums">
            vs {formatCurrency(report.creditSales)} credit sales
          </span>
        </div>

        <div className="cq-card bg-rose-500/10 border border-rose-500/30 rounded-xl p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-rose-300">
            Delinquency Rate
          </span>
          <p className={`fluid-kpi-xl font-black mt-1 font-mono tabular-nums whitespace-nowrap ${report.delinquencyRate > 20 ? "text-rose-300" : "text-emerald-400"}`}>
            {report.delinquencyRate.toFixed(1)}%
          </p>
          <span className="text-[10px] text-rose-400/80">Share of receivables past due</span>
        </div>
      </div>

      {/* Actionable Collections Warnings */}
      {critical60Plus.length > 0 && (
        <ReportWarningBanner
          severity="error"
          title="Severe Delinquency (60+ Days Overdue)"
          badgeText={`${critical60Plus.length} Invoice(s)`}
          message={
            <>
              {critical60Plus.length} invoice(s) are 60+ days overdue (
              <strong>{critical60Plus[0].invoiceNumber}</strong> — {critical60Plus[0].clientName},{" "}
              {critical60Plus[0].daysOverdue}d). Follow up or record write-off if uncollectible.
            </>
          }
          actions={
            onOpenInvoiceDetail
              ? [
                  {
                    label: `Inspect ${critical60Plus[0].invoiceNumber} →`,
                    onClick: () => onOpenInvoiceDetail(critical60Plus[0].id),
                    variant: "danger",
                  },
                ]
              : []
          }
        />
      )}

      {(report.dsoDays > 45 || report.delinquencyRate > 20) && (
        <ReportWarningBanner
          severity="warning"
          title="Elevated DSO / Delinquency Risk"
          badgeText={`${report.dsoDays.toFixed(1)}d DSO`}
          message={`Delinquency rate is ${report.delinquencyRate.toFixed(1)}% with ${formatCurrency(report.totalOverdue)} overdue. Click any bucket below to isolate late invoices or click a client row to filter.`}
        />
      )}

      {/* Clickable Aging Distribution Buckets */}
      <div>
        <div className="flex items-center justify-between mb-2">
          <h4 className="text-[11px] font-bold uppercase tracking-wider text-zinc-400">
            Aging Distribution Buckets (As of {formatDateMMDDYYYY(report.asOfDate)}) — Click to Filter
          </h4>
          {(selectedBucket !== "ALL" || selectedClient !== "ALL") && (
            <button
              type="button"
              onClick={() => {
                setSelectedBucket("ALL");
                setSelectedClient("ALL");
              }}
              className="text-xs text-rose-300 hover:text-rose-200 font-semibold cursor-pointer"
            >
              Clear Filter ✕
            </button>
          )}
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-5 gap-2.5">
          {(report.buckets ?? []).map((b) => {
            const isPastDue = b.bucketName !== "Current (Not Due)";
            const hasBalance = b.totalAmount > 0;
            const share = report.totalReceivables > 0 ? (b.totalAmount / report.totalReceivables) * 100 : 0;
            const isSelected = selectedBucket === b.bucketName;
            return (
              <button
                type="button"
                key={b.bucketName}
                onClick={() => setSelectedBucket((cur) => (cur === b.bucketName ? "ALL" : b.bucketName))}
                className={`text-left p-2.5 rounded-xl border transition-all cursor-pointer ${
                  isSelected
                    ? "ring-2 ring-rose-400/60 border-rose-400 bg-rose-950/30"
                    : hasBalance && isPastDue
                    ? "bg-rose-950/20 border-rose-500/30 text-rose-200 hover:border-rose-400/50"
                    : hasBalance
                    ? "bg-emerald-950/20 border-emerald-500/30 text-emerald-200 hover:border-emerald-400/50"
                    : "bg-[#0a0c10] border-white/10 text-zinc-400 hover:border-white/20"
                }`}
              >
                <div className="flex items-start justify-between gap-1.5 min-h-[1.75rem]">
                  <span className="text-[10px] font-bold uppercase tracking-wider leading-tight text-white/90">
                    {b.bucketName}
                  </span>
                  <span className="text-[10px] font-mono tabular-nums px-1.5 py-0.5 rounded bg-white/10 shrink-0">
                    {b.count}
                  </span>
                </div>
                <p
                  className={`text-base font-black mt-1 font-mono tabular-nums ${
                    hasBalance && isPastDue ? "text-rose-400" : hasBalance ? "text-emerald-400" : "text-zinc-400"
                  }`}
                >
                  {formatCurrency(b.totalAmount)}
                </p>
                <div className="flex items-center justify-between text-[10px] mt-0.5 text-zinc-400">
                  <span>Share</span>
                  <span className="font-mono tabular-nums font-semibold">{share.toFixed(1)}%</span>
                </div>
              </button>
            );
          })}
        </div>
      </div>

      {/* Outstanding Invoices DataTable */}
      <div className="space-y-2">
        <div className="flex items-center justify-between">
          <div>
            <h4 className="text-xs font-bold text-white uppercase tracking-wider">Outstanding Invoices Ledger</h4>
            <p className="text-[11px] text-zinc-400">
              Click any invoice to inspect journal postings, send reminders, or record payment
            </p>
          </div>
          <span className="text-[11px] font-mono tabular-nums text-zinc-400">
            {filteredInvoices.length} open invoices
          </span>
        </div>

        <DataTable
          columns={invoiceColumns}
          data={filteredInvoices}
          rowKey={(inv) => inv.id}
          onRowClick={onOpenInvoiceDetail ? (inv) => onOpenInvoiceDetail(inv.id) : undefined}
          sortField={invSortField}
          sortDirection={invSortDir}
          onSort={handleInvSort}
          mobileCardRender={(inv) => (
            <div
              onClick={onOpenInvoiceDetail ? () => onOpenInvoiceDetail(inv.id) : undefined}
              className={`p-3 space-y-1.5 ${onOpenInvoiceDetail ? "hover:bg-white/[0.03] cursor-pointer" : ""}`}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5 flex-wrap">
                    <span className="font-mono font-bold text-white text-xs">{inv.invoiceNumber}</span>
                    <Badge
                      variant={inv.status === "OVERDUE" ? "danger" : inv.status === "PARTIALLY_PAID" ? "warning" : "info"}
                      size="sm"
                    >
                      {inv.status === "PARTIALLY_PAID" ? "PARTIAL" : inv.status}
                    </Badge>
                    {inv.daysOverdue > 0 && (
                      <Badge variant="danger" size="sm" className="font-mono">
                        {inv.daysOverdue}d overdue
                      </Badge>
                    )}
                  </div>
                  <div className="text-xs font-semibold text-zinc-200 mt-0.5 break-words">{inv.clientName}</div>
                </div>
                <div className="text-right shrink-0">
                  <div className="font-mono tabular-nums font-bold text-white text-xs whitespace-nowrap">
                    {formatCurrency(inv.balanceDue)}
                  </div>
                  <div className="text-[10px] font-mono text-zinc-400 whitespace-nowrap">
                    Tot {formatCurrency(inv.totalAmount)}
                  </div>
                </div>
              </div>
              <div className="flex items-center justify-between gap-2 text-[10px] font-mono text-zinc-400">
                <span>Due {formatDateMMDDYYYY(inv.dueDate)} · {inv.bucketName}</span>
                {onOpenInvoiceDetail && (
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={(e) => {
                      e.stopPropagation();
                      onOpenInvoiceDetail(inv.id);
                    }}
                  >
                    View
                  </Button>
                )}
              </div>
            </div>
          )}
          emptyState={
            <div className="py-8 text-center text-zinc-400 text-xs rounded-xl border border-white/10 bg-[#0a0c10]">
              {allInvoices.length === 0
                ? "No unpaid invoices found! All invoices are fully collected."
                : "No open invoices match the selected aging bucket or client filter."}
            </div>
          }
        />
      </div>

      {/* Client Concentration DataTable */}
      {sortedClients.length > 0 && (
        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <div>
              <h4 className="text-xs font-bold text-white uppercase tracking-wider">Client Receivables Concentration</h4>
              <p className="text-[11px] text-zinc-400">Click a client row to filter the invoices table above</p>
            </div>
            <span className="text-[11px] font-mono tabular-nums text-zinc-400">{sortedClients.length} clients</span>
          </div>

          <DataTable
            columns={clientColumns}
            data={sortedClients}
            rowKey={(c) => c.clientName}
            onRowClick={(c) => setSelectedClient((cur) => (cur === c.clientName ? "ALL" : c.clientName))}
            sortField={clientSortField}
            sortDirection={clientSortDir}
            onSort={handleClientSort}
          />
        </div>
      )}
    </div>
  );
}
