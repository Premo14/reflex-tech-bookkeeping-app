import type { SalesTaxLiabilityReport } from "../../types/models";
import { formatCurrency } from "../../utils/formatCurrency";
import { Button } from "../ui/Button";

interface SalesTaxTabProps {
  report: SalesTaxLiabilityReport | null;
  isLoading: boolean;
  basis: "ACCRUAL" | "CASH";
}

function escapeCSV(val: string | number): string {
  const s = String(val ?? "");
  if (/[",\n]/.test(s)) {
    return `"${s.replace(/"/g, '""')}"`;
  }
  return s;
}

export function SalesTaxTab({ report, isLoading, basis }: SalesTaxTabProps) {
  const handleExportCSV = () => {
    if (!report) return;
    const headers = [
      "Jurisdiction",
      "Tax Agency",
      "Tax Rate Name",
      "Code",
      "Rate (%)",
      "Invoices",
      "Taxable Sales",
      "Exempt Sales",
      "Tax Collected",
    ];
    const rows = report.jurisdictions.map((j) =>
      [
        j.jurisdiction,
        j.agency || "—",
        j.name,
        j.code,
        j.ratePercent.toFixed(4),
        j.invoiceCount,
        j.taxableSales.toFixed(2),
        j.exemptSales.toFixed(2),
        j.taxCollected.toFixed(2),
      ]
        .map(escapeCSV)
        .join(",")
    );
    const csv = [headers.join(","), ...rows].join("\n");
    const blob = new Blob([csv], { type: "text/csv;charset=utf-8;" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `sales_tax_liability_${basis.toLowerCase()}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  if (isLoading && !report) {
    return (
      <div className="p-8 text-center text-xs text-zinc-400">
        Loading Sales Tax Liability Report...
      </div>
    );
  }

  if (!report) {
    return (
      <div className="p-8 text-center text-xs text-zinc-400">
        No sales tax liability data available for the selected range.
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 className="text-sm font-semibold text-white">
            Sales Tax Liability Summary ({basis === "CASH" ? "Cash Basis" : "Accrual Basis"})
          </h3>
          <p className="text-xs text-zinc-400">
            Taxable vs. exempt revenue and sales tax owed broken out by jurisdiction & tax rate.
          </p>
        </div>
        <Button type="button" variant="secondary" size="sm" onClick={handleExportCSV}>
          Export CSV
        </Button>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div className="surface-glass border border-white/10 rounded-xl p-3.5">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Total Taxable Sales</div>
          <div className="text-lg font-mono font-bold text-white mt-1">
            {formatCurrency(report.totalTaxableSales)}
          </div>
        </div>
        <div className="surface-glass border border-white/10 rounded-xl p-3.5">
          <div className="text-[11px] uppercase tracking-wider text-zinc-400">Total Exempt / Untaxed Sales</div>
          <div className="text-lg font-mono font-bold text-zinc-300 mt-1">
            {formatCurrency(report.totalExemptSales)}
          </div>
        </div>
        <div className="surface-glass border border-emerald-500/20 rounded-xl p-3.5">
          <div className="text-[11px] uppercase tracking-wider text-emerald-300">Total Sales Tax Collected</div>
          <div className="text-lg font-mono font-bold text-emerald-400 mt-1">
            {formatCurrency(report.totalTaxCollected)}
          </div>
        </div>
      </div>

      <div className="border border-white/10 rounded-xl overflow-hidden">
        {report.jurisdictions.length === 0 ? (
          <div className="p-6 text-center text-xs text-zinc-400">
            No issued or paid invoices recorded in this period.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr className="border-b border-white/10 bg-white/[0.02] text-zinc-400 uppercase text-[10px] tracking-wider">
                  <th className="py-2.5 px-3">Jurisdiction</th>
                  <th className="py-2.5 px-3">Agency</th>
                  <th className="py-2.5 px-3">Tax Rate</th>
                  <th className="py-2.5 px-3 text-right">Rate %</th>
                  <th className="py-2.5 px-3 text-right">Invoices</th>
                  <th className="py-2.5 px-3 text-right">Taxable Sales</th>
                  <th className="py-2.5 px-3 text-right">Exempt Sales</th>
                  <th className="py-2.5 px-3 text-right">Tax Collected</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/5">
                {report.jurisdictions.map((row, idx) => (
                  <tr key={`${row.code}-${idx}`} className="hover:bg-white/[0.02]">
                    <td className="py-2.5 px-3 font-medium text-white">{row.jurisdiction}</td>
                    <td className="py-2.5 px-3 text-zinc-400">{row.agency || "—"}</td>
                    <td className="py-2.5 px-3 text-zinc-300">
                      {row.name} <span className="text-zinc-500 font-mono text-[10px]">({row.code})</span>
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-zinc-300">
                      {row.ratePercent.toFixed(2)}%
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-zinc-400">
                      {row.invoiceCount}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-white">
                      {formatCurrency(row.taxableSales)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-zinc-300">
                      {formatCurrency(row.exemptSales)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums font-bold text-emerald-400">
                      {formatCurrency(row.taxCollected)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
