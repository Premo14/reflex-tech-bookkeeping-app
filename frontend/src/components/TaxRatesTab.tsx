import { useCallback, useEffect, useState } from "react";
import type { ChartAccount, TaxRate } from "../types/models";
import {
  createTaxRate,
  deleteTaxRate,
  getChartAccounts,
  getTaxRates,
  updateTaxRate,
} from "../services/api";
import { Button } from "./ui/Button";
import { Input } from "./ui/Input";
import { Select } from "./ui/Select";

interface TaxRatesTabProps {
  onUpdated?: () => void;
}

export function TaxRatesTab({ onUpdated }: TaxRatesTabProps) {
  const [rates, setRates] = useState<TaxRate[]>([]);
  const [accounts, setAccounts] = useState<ChartAccount[]>([]);
  const [showInactive, setShowInactive] = useState(false);
  const [isLoading, setIsLoading] = useState(true);
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [editingId, setEditingId] = useState<number | null>(null);
  const [name, setName] = useState("");
  const [code, setCode] = useState("");
  const [jurisdiction, setJurisdiction] = useState("");
  const [agency, setAgency] = useState("");
  const [ratePercent, setRatePercent] = useState("8.75");
  const [isCompound, setIsCompound] = useState(false);
  const [isTaxExempt, setIsTaxExempt] = useState(false);
  const [taxPayableAccountId, setTaxPayableAccountId] = useState<string>("");

  const loadData = useCallback(async () => {
    setIsLoading(true);
    setError(null);
    try {
      const [rateList, acctList] = await Promise.all([
        getTaxRates({ activeOnly: false }),
        getChartAccounts(),
      ]);
      setRates(rateList);
      const liabilityAccts = acctList.filter((a) => a.type === "LIABILITY" && a.active);
      setAccounts(liabilityAccts);
      setTaxPayableAccountId((prev) => {
        if (prev) return prev;
        const def = liabilityAccts.find((a) => a.code === "2150") || liabilityAccts[0];
        return def ? String(def.id) : "";
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load tax rates");
    } finally {
      setIsLoading(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    void Promise.resolve().then(() => {
      if (active) void loadData();
    });
    return () => {
      active = false;
    };
  }, [loadData]);

  const resetForm = () => {
    setEditingId(null);
    setName("");
    setCode("");
    setJurisdiction("");
    setAgency("");
    setRatePercent("8.75");
    setIsCompound(false);
    setIsTaxExempt(false);
    const def = accounts.find((a) => a.code === "2150") || accounts[0];
    setTaxPayableAccountId(def ? String(def.id) : "");
  };

  const handleEdit = (r: TaxRate) => {
    setEditingId(r.id);
    setName(r.name);
    setCode(r.code);
    setJurisdiction(r.jurisdiction);
    setAgency(r.agency || "");
    setRatePercent(String(r.ratePercent));
    setIsCompound(Boolean(r.isCompound));
    setIsTaxExempt(Boolean(r.isTaxExempt));
    setTaxPayableAccountId(r.taxPayableAccountId ? String(r.taxPayableAccountId) : "");
    setError(null);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmedName = name.trim();
    const trimmedCode = code.trim().toUpperCase();
    const trimmedJurisdiction = jurisdiction.trim();
    if (!trimmedName || !trimmedCode || !trimmedJurisdiction) {
      setError("Name, code, and jurisdiction are required.");
      return;
    }
    const parsedRate = isTaxExempt ? 0 : Number(ratePercent);
    if (!Number.isFinite(parsedRate) || parsedRate < 0 || parsedRate > 100) {
      setError("Rate % must be between 0 and 100.");
      return;
    }
    setIsSaving(true);
    setError(null);
    try {
      const payload = {
        name: trimmedName,
        code: trimmedCode,
        jurisdiction: trimmedJurisdiction,
        agency: agency.trim(),
        ratePercent: parsedRate,
        isCompound,
        isTaxExempt,
        taxPayableAccountId: taxPayableAccountId ? Number(taxPayableAccountId) : null,
      };
      if (editingId) {
        await updateTaxRate(editingId, payload);
      } else {
        await createTaxRate(payload);
      }
      resetForm();
      await loadData();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save tax rate");
    } finally {
      setIsSaving(false);
    }
  };

  const handleToggleActive = async (r: TaxRate) => {
    setError(null);
    try {
      await updateTaxRate(r.id, { active: !r.active });
      await loadData();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update tax rate status");
    }
  };

  const handleDelete = async (r: TaxRate) => {
    setError(null);
    try {
      await deleteTaxRate(r.id);
      if (editingId === r.id) resetForm();
      await loadData();
      onUpdated?.();
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : "Cannot delete tax rate — deactivate it instead if used by existing line items."
      );
    }
  };

  const visibleRates = rates.filter((r) => (showInactive ? true : r.active));

  return (
    <div className="space-y-4 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-base font-semibold text-white">Sales Tax Rates & Jurisdictions</h3>
          <p className="text-xs text-zinc-400">
            Configure multi-jurisdiction sales & use tax rates for per-line invoice calculation and Sales Tax Liability reporting.
          </p>
        </div>
        <label className="flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
          <input
            type="checkbox"
            checked={showInactive}
            onChange={(e) => setShowInactive(e.target.checked)}
            className="rounded border-zinc-700 bg-zinc-900"
          />
          Show Archived Rates
        </label>
      </div>

      {error && (
        <div className="p-3 rounded-lg bg-red-500/10 border border-red-500/30 text-red-300 text-xs">
          {error}
        </div>
      )}

      <form onSubmit={handleSubmit} className="surface-glass border border-white/10 rounded-xl p-4 space-y-3">
        <div className="text-xs font-semibold text-zinc-200">
          {editingId ? "Edit Tax Rate" : "Add Tax Rate"}
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
          <div>
            <label htmlFor="tax-rate-name" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
              Name *
            </label>
            <Input
              id="tax-rate-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. Oneida County + NY Combined"
            />
          </div>
          <div>
            <label htmlFor="tax-rate-code" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
              Code *
            </label>
            <Input
              id="tax-rate-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
              placeholder="e.g. NY-ONEIDA-875"
            />
          </div>
          <div>
            <label htmlFor="tax-rate-jurisdiction" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
              Jurisdiction *
            </label>
            <Input
              id="tax-rate-jurisdiction"
              value={jurisdiction}
              onChange={(e) => setJurisdiction(e.target.value)}
              placeholder="e.g. Oneida County, NY"
            />
          </div>
          <div>
            <label htmlFor="tax-rate-agency" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
              Tax Agency
            </label>
            <Input
              id="tax-rate-agency"
              value={agency}
              onChange={(e) => setAgency(e.target.value)}
              placeholder="e.g. NYS Dept. of Taxation"
            />
          </div>
          <div>
            <label htmlFor="tax-rate-percent" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
              Rate (%)
            </label>
            <Input
              id="tax-rate-percent"
              type="number"
              step="0.0001"
              min="0"
              max="100"
              disabled={isTaxExempt}
              value={isTaxExempt ? "0" : ratePercent}
              onChange={(e) => setRatePercent(e.target.value)}
            />
          </div>
          <div>
            <label htmlFor="tax-rate-account" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
              Tax Payable Liability Account
            </label>
            <Select
              id="tax-rate-account"
              value={taxPayableAccountId}
              onChange={(e) => setTaxPayableAccountId(e.target.value)}
            >
              <option value="">Default (2150 Sales Tax Payable)</option>
              {accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.code} — {a.name}
                </option>
              ))}
            </Select>
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
          <div className="flex flex-wrap items-center gap-4 text-xs text-zinc-300">
            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={isTaxExempt}
                onChange={(e) => setIsTaxExempt(e.target.checked)}
                className="rounded border-zinc-700 bg-zinc-900"
              />
              Tax Exempt (0%)
            </label>
            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={isCompound}
                onChange={(e) => setIsCompound(e.target.checked)}
                className="rounded border-zinc-700 bg-zinc-900"
              />
              Compound Rate
            </label>
          </div>
          <div className="flex items-center gap-2">
            {editingId && (
              <Button type="button" variant="secondary" size="sm" onClick={resetForm}>
                Cancel Edit
              </Button>
            )}
            <Button type="submit" variant="primary" size="sm" isLoading={isSaving}>
              {editingId ? "Update Rate" : "Add Tax Rate"}
            </Button>
          </div>
        </div>
      </form>

      <div className="border border-white/10 rounded-xl overflow-hidden">
        {isLoading ? (
          <div className="p-6 text-center text-xs text-zinc-400">Loading tax rates...</div>
        ) : visibleRates.length === 0 ? (
          <div className="p-6 text-center text-xs text-zinc-400">
            No tax rates configured yet. Add one above to enable per-line sales tax on invoices.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr className="border-b border-white/10 bg-white/[0.02] text-zinc-400 uppercase text-[10px] tracking-wider">
                  <th className="py-2.5 px-3">Code / Name</th>
                  <th className="py-2.5 px-3">Jurisdiction</th>
                  <th className="py-2.5 px-3">Agency</th>
                  <th className="py-2.5 px-3 text-right">Rate</th>
                  <th className="py-2.5 px-3">Payable Acct</th>
                  <th className="py-2.5 px-3">Status</th>
                  <th className="py-2.5 px-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/5">
                {visibleRates.map((r) => (
                  <tr key={r.id} className="hover:bg-white/[0.02]">
                    <td className="py-2.5 px-3">
                      <div className="font-mono text-emerald-300 text-[11px]">{r.code}</div>
                      <div className="text-white font-medium">{r.name}</div>
                    </td>
                    <td className="py-2.5 px-3 text-zinc-300">{r.jurisdiction}</td>
                    <td className="py-2.5 px-3 text-zinc-400">{r.agency || "—"}</td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-white">
                      {r.isTaxExempt ? "0.00% (Exempt)" : `${r.ratePercent.toFixed(2)}%`}
                    </td>
                    <td className="py-2.5 px-3 text-zinc-300 font-mono text-[11px]">
                      {r.taxPayableAccount ? `${r.taxPayableAccount.code} ${r.taxPayableAccount.name}` : "2150"}
                    </td>
                    <td className="py-2.5 px-3">
                      <span
                        className={`px-2 py-0.5 rounded-full text-[10px] font-medium ${
                          r.active
                            ? "bg-emerald-500/15 text-emerald-300 border border-emerald-500/30"
                            : "bg-zinc-700/40 text-zinc-400 border border-zinc-600/30"
                        }`}
                      >
                        {r.active ? "Active" : "Archived"}
                      </span>
                    </td>
                    <td className="py-2.5 px-3 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <Button type="button" variant="secondary" size="sm" onClick={() => handleEdit(r)}>
                          Edit
                        </Button>
                        <Button
                          type="button"
                          variant="secondary"
                          size="sm"
                          onClick={() => void handleToggleActive(r)}
                        >
                          {r.active ? "Archive" : "Restore"}
                        </Button>
                        <Button type="button" variant="danger" size="sm" onClick={() => void handleDelete(r)}>
                          Delete
                        </Button>
                      </div>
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
