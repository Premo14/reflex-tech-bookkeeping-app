import { useMemo, useState } from "react";
import { Badge } from "../ui/Badge";
import { DataTable, type DataTableColumn } from "../ui/DataTable";
import { Input } from "../ui/Input";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import type { TrialBalanceAccountLine, TrialBalanceReport } from "../../types/models";
import { formatDateMMDDYYYY } from "../../utils/dateUtils";
import { formatCurrency } from "../../utils/formatCurrency";
import { ReportWarningBanner } from "./ReportWarningBanner";

interface TrialBalanceTabProps {
  report: TrialBalanceReport | null;
  isLoading: boolean;
  typeFilter: string;
  onTypeFilterChange: (filter: string) => void;
  onInspectAccount: (accountCode: string, accountId?: number) => void;
  onViewUncategorized?: () => void;
  onClose?: () => void;
}

const ACCOUNT_TYPE_FILTER_OPTIONS = [
  { key: "ALL", label: "All Types" },
  { key: "ASSET", label: "Assets" },
  { key: "LIABILITY", label: "Liabilities" },
  { key: "EQUITY", label: "Equity" },
  { key: "REVENUE", label: "Revenue" },
  { key: "EXPENSE", label: "Expenses" },
];

type SortKey = "accountCode" | "accountName" | "accountType" | "grossDebit" | "netDebit" | "netCredit";

export function TrialBalanceTab({
  report,
  isLoading,
  typeFilter,
  onTypeFilterChange,
  onInspectAccount,
  onViewUncategorized,
  onClose,
}: TrialBalanceTabProps) {
  const [searchQuery, setSearchQuery] = useState("");
  const [showActivityCols, setShowActivityCols] = useState(false);
  const [sortField, setSortField] = useState<SortKey>("accountCode");
  const [sortDirection, setSortDirection] = useState<"asc" | "desc">("asc");

  const suspenseAccounts = useMemo(() => {
    if (!report?.accounts) return [];
    return report.accounts.filter(
      (a) => (a.accountCode === "9998" || a.accountCode === "9999") && (a.netDebit > 0 || a.netCredit > 0)
    );
  }, [report]);

  const filteredAccounts = useMemo(() => {
    if (!report?.accounts) return [];
    const q = searchQuery.trim().toLowerCase();
    const list = report.accounts.filter((a) => {
      if (typeFilter !== "ALL" && a.accountType !== typeFilter) return false;
      if (
        q &&
        !a.accountCode.toLowerCase().includes(q) &&
        !a.accountName.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });

    return [...list].sort((a, b) => {
      let cmp = 0;
      switch (sortField) {
        case "accountCode":
          cmp = a.accountCode.localeCompare(b.accountCode);
          break;
        case "accountName":
          cmp = a.accountName.localeCompare(b.accountName);
          break;
        case "accountType":
          cmp = a.accountType.localeCompare(b.accountType);
          break;
        case "grossDebit":
          cmp = (a.grossDebit || 0) - (b.grossDebit || 0);
          break;
        case "netDebit":
          cmp = a.netDebit - b.netDebit;
          break;
        case "netCredit":
          cmp = a.netCredit - b.netCredit;
          break;
      }
      return sortDirection === "asc" ? cmp : -cmp;
    });
  }, [report, typeFilter, searchQuery, sortField, sortDirection]);

  const handleSort = (field: string) => {
    const nextField = field as SortKey;
    if (sortField === nextField) {
      setSortDirection((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortField(nextField);
      setSortDirection(nextField === "netDebit" || nextField === "netCredit" ? "desc" : "asc");
    }
  };

  if (!report && isLoading) {
    return (
      <div className="py-12 flex items-center justify-center text-zinc-400 flex-col">
        <LoadingSpinner size="lg" color="text-sky-500" className="mb-3" />
        <p className="text-sm">Calculating General Ledger Trial Balance...</p>
      </div>
    );
  }

  if (!report) {
    return (
      <div className="py-10 text-center text-zinc-500 text-sm rounded-xl border border-white/10 bg-[#0a0c10]">
        No trial balance data loaded.
      </div>
    );
  }

  const columns: DataTableColumn<TrialBalanceAccountLine>[] = [
    {
      key: "accountCode",
      label: "Code",
      sortable: true,
      cellClassName: "font-mono font-bold text-zinc-300 whitespace-nowrap",
      render: (line) => line.accountCode,
    },
    {
      key: "accountName",
      label: "Account Name",
      sortable: true,
      render: (line) => (
        <div className="flex items-center gap-2 min-w-0">
          <span className="font-medium text-white truncate">{line.accountName}</span>
          {(line.accountCode === "9998" || line.accountCode === "9999") && (
            <Badge variant="danger" size="sm">
              Suspense
            </Badge>
          )}
        </div>
      ),
    },
    {
      key: "accountType",
      label: "Type",
      sortable: true,
      render: (line) => (
        <Badge
          variant={
            line.accountType === "ASSET"
              ? "success"
              : line.accountType === "LIABILITY"
              ? "warning"
              : line.accountType === "REVENUE"
              ? "info"
              : line.accountType === "EXPENSE"
              ? "danger"
              : "neutral"
          }
          size="sm"
        >
          {line.accountType}
        </Badge>
      ),
    },
    ...(showActivityCols
      ? ([
          {
            key: "grossDebit",
            label: "Period Debits",
            sortable: true,
            align: "right" as const,
            cellClassName: "font-mono tabular-nums text-zinc-400 text-xs",
            render: (line: TrialBalanceAccountLine) =>
              line.grossDebit > 0 ? formatCurrency(line.grossDebit) : "—",
          },
          {
            key: "grossCredit",
            label: "Period Credits",
            align: "right" as const,
            cellClassName: "font-mono tabular-nums text-zinc-400 text-xs",
            render: (line: TrialBalanceAccountLine) =>
              line.grossCredit > 0 ? formatCurrency(line.grossCredit) : "—",
          },
        ] as DataTableColumn<TrialBalanceAccountLine>[])
      : []),
    {
      key: "netDebit",
      label: "Net Debit",
      sortable: true,
      align: "right",
      cellClassName: "font-mono font-semibold tabular-nums text-emerald-400",
      render: (line) => (line.netDebit > 0 ? formatCurrency(line.netDebit) : "—"),
    },
    {
      key: "netCredit",
      label: "Net Credit",
      sortable: true,
      align: "right",
      cellClassName: "font-mono font-semibold tabular-nums text-sky-400",
      render: (line) => (line.netCredit > 0 ? formatCurrency(line.netCredit) : "—"),
    },
  ];

  return (
    <div className={`space-y-4 transition-opacity duration-200 ${isLoading ? "opacity-50 pointer-events-none" : ""}`}>
      {/* KPI Summary Strip */}
      <div className="grid grid-cols-1 min-[340px]:grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Total Net Debits
          </span>
          <p className="fluid-kpi-xl font-black text-emerald-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalDebit)}
          </p>
          <span className="text-[10px] text-zinc-500">
            {report.startDate ? `${formatDateMMDDYYYY(report.startDate)} – ` : "Through "}
            {report.endDate ? formatDateMMDDYYYY(report.endDate) : "Present"}
          </span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Total Net Credits
          </span>
          <p className="fluid-kpi-xl font-black text-sky-400 mt-1 font-mono tabular-nums whitespace-nowrap">
            {formatCurrency(report.totalCredit)}
          </p>
          <span className="text-[10px] text-zinc-500">Double-entry credit total</span>
        </div>

        <div className="cq-card rounded-xl border border-white/10 bg-[#0a0c10] p-2.5 sm:p-3.5 min-w-0">
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Active GL Accounts
          </span>
          <p className="fluid-kpi-xl font-black text-white mt-1 font-mono tabular-nums whitespace-nowrap">
            {report.accounts.length}
          </p>
          <span className="text-[10px] text-zinc-500">Click any account row for GL drilldown</span>
        </div>

        <div
          className={`cq-card rounded-xl border p-2.5 sm:p-3.5 min-w-0 ${
            report.isBalanced
              ? "border-emerald-500/25 bg-emerald-500/5"
              : "border-rose-500/40 bg-rose-500/10"
          }`}
        >
          <span className="text-[10px] font-bold uppercase tracking-wider text-zinc-400">
            Trial Balance Tie-Out
          </span>
          <p
            className={`fluid-kpi-xl font-black mt-1 font-mono whitespace-nowrap ${
              report.isBalanced ? "text-emerald-300" : "text-rose-300"
            }`}
          >
            {report.isBalanced ? "Balanced" : formatCurrency((report.varianceCents || 0) / 100)}
          </p>
          <span className="text-[10px] text-zinc-500">
            {report.isBalanced ? "Debits == Credits ($0.00 variance)" : "Out of balance — inspect variance"}
          </span>
        </div>
      </div>

      {/* Imbalance & Suspense Warnings */}
      {!report.isBalanced && (
        <ReportWarningBanner
          severity="error"
          title="Trial Balance Out of Balance"
          badgeText={`Variance: ${formatCurrency((report.varianceCents || 0) / 100)}`}
          message={`Total Debits (${formatCurrency(report.totalDebit)}) do not equal Total Credits (${formatCurrency(
            report.totalCredit
          )}). Run Tie-Out Diagnostics above to pinpoint imbalanced journal entries.`}
        />
      )}

      {suspenseAccounts.length > 0 && (
        <ReportWarningBanner
          severity="warning"
          title="Uncategorized Suspense Accounts Carrying Balances"
          badgeText={`${suspenseAccounts.length} Suspense Account${suspenseAccounts.length === 1 ? "" : "s"}`}
          message={`Suspense account(s) ${suspenseAccounts.map((s) => s.accountCode).join(", ")} carry temporary balances that should be reclassified before period close.`}
          actions={[
            {
              label: `Inspect ${suspenseAccounts[0].accountCode} GL`,
              variant: "warning",
              onClick: () =>
                onInspectAccount(suspenseAccounts[0].accountCode, suspenseAccounts[0].accountId),
            },
            ...(onViewUncategorized
              ? [
                  {
                    label: "Review in Ledger →",
                    variant: "secondary" as const,
                    onClick: () => {
                      onClose?.();
                      onViewUncategorized();
                    },
                  },
                ]
              : []),
          ]}
        />
      )}

      {/* Filter & Search Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2.5 bg-[#0a0c10] border border-white/10 rounded-xl p-2.5">
        <div className="flex items-center gap-1 flex-wrap">
          {ACCOUNT_TYPE_FILTER_OPTIONS.map((opt) => (
            <button
              key={opt.key}
              type="button"
              onClick={() => onTypeFilterChange(opt.key)}
              className={`px-2.5 py-1 rounded-lg text-xs font-medium transition-colors cursor-pointer ${
                typeFilter === opt.key
                  ? "bg-white/15 text-white"
                  : "text-zinc-400 hover:text-white hover:bg-white/5"
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-2 flex-wrap">
          <button
            type="button"
            onClick={() => setShowActivityCols((v) => !v)}
            className={`px-2.5 py-1 rounded-lg text-xs font-medium border transition-colors cursor-pointer ${
              showActivityCols
                ? "bg-sky-500/15 text-sky-300 border-sky-500/30"
                : "text-zinc-400 border-white/10 hover:text-white hover:bg-white/5"
            }`}
          >
            {showActivityCols ? "Hide Gross Activity" : "Show Gross Activity"}
          </button>

          <div className="w-full sm:w-56">
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="Search code or account..."
              aria-label="Search trial balance accounts"
              className="text-xs py-1.5"
            />
          </div>
        </div>
      </div>

      {/* Trial Balance DataTable */}
      <div className="bg-[#0a0c10] border border-white/10 rounded-xl overflow-hidden">
        <DataTable
          columns={columns}
          data={filteredAccounts}
          rowKey={(row) => `${row.accountId}-${row.accountCode}`}
          sortField={sortField}
          sortDirection={sortDirection}
          onSort={handleSort}
          onRowClick={(line) => onInspectAccount(line.accountCode, line.accountId)}
          rowTitle={(line) => `Inspect General Ledger register for ${line.accountCode} ${line.accountName}`}
          emptyState="No Trial Balance accounts match the active filter."
        />

        {/* Grand Totals Footer */}
        <div className="px-4 py-3 border-t border-white/15 bg-white/[0.03] flex flex-wrap items-center justify-between gap-2 text-xs font-bold">
          <span className="uppercase tracking-wider text-zinc-300">
            Total Trial Balance ({filteredAccounts.length} shown of {report.accounts.length})
          </span>
          <div className="flex items-center gap-6 font-mono tabular-nums">
            <span className="text-emerald-400">DR {formatCurrency(report.totalDebit)}</span>
            <span className="text-sky-400">CR {formatCurrency(report.totalCredit)}</span>
          </div>
        </div>
      </div>
    </div>
  );
}
