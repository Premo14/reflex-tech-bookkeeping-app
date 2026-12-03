import { useCallback, useEffect, useState } from "react";
import type { ChartAccount, Customer, RecurringTemplate, Vendor } from "../types/models";
import {
  createRecurringTemplate,
  deleteRecurringTemplate,
  getChartAccounts,
  getCustomers,
  getRecurringTemplates,
  getVendors,
  runDueRecurringTemplates,
  updateRecurringTemplate,
} from "../services/api";
import { Badge } from "./ui/Badge";
import { Button } from "./ui/Button";
import { Input } from "./ui/Input";
import { Modal } from "./ui/Modal";
import { Select } from "./ui/Select";
import { formatDateMMDDYYYY, toLocalISODate } from "../utils/dateUtils";

interface RecurringTemplatesTabProps {
  onGenerated?: () => void;
}

export function RecurringTemplatesTab({ onGenerated }: RecurringTemplatesTabProps) {
  const [templates, setTemplates] = useState<RecurringTemplate[]>([]);
  const [accounts, setAccounts] = useState<ChartAccount[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [vendors, setVendors] = useState<Vendor[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [isRunning, setIsRunning] = useState(false);
  const [statusMessage, setStatusMessage] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const [isCreateOpen, setIsCreateOpen] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [name, setName] = useState("");
  const [entityType, setEntityType] = useState<"INVOICE" | "BILL" | "JOURNAL_ENTRY">("INVOICE");
  const [frequency, setFrequency] = useState<"WEEKLY" | "BIWEEKLY" | "MONTHLY" | "QUARTERLY" | "ANNUALLY">("MONTHLY");
  const [intervalCount, setIntervalCount] = useState(1);
  const [startDate, setStartDate] = useState(() => toLocalISODate());
  const [endDate, setEndDate] = useState("");
  const [autoPost, setAutoPost] = useState(true);

  // Invoice template fields
  const [invCustomerId, setInvCustomerId] = useState("");
  const [invClientName, setInvClientName] = useState("");
  const [invDueDays, setInvDueDays] = useState(30);
  const [invItemDesc, setInvItemDesc] = useState("Monthly Retainer Services");
  const [invAmount, setInvAmount] = useState("500");
  const [invAccountId, setInvAccountId] = useState("");

  // Bill template fields
  const [billVendorId, setBillVendorId] = useState("");
  const [billVendor, setBillVendor] = useState("");
  const [billDesc, setBillDesc] = useState("");
  const [billAmount, setBillAmount] = useState("100");
  const [billDueDays, setBillDueDays] = useState(30);
  const [billAccountId, setBillAccountId] = useState("");

  // Journal Entry template lines
  const [jeMemo, setJeMemo] = useState("");
  const [jeLines, setJeLines] = useState<
    Array<{ chartAccountId: string; debit: string; credit: string; description: string }>
  >([
    { chartAccountId: "", debit: "100", credit: "0", description: "Debit leg" },
    { chartAccountId: "", debit: "0", credit: "100", description: "Credit leg" },
  ]);

  const loadData = useCallback(async () => {
    setIsLoading(true);
    setError(null);
    try {
      const [tmplList, acctList, custRes, vendRes] = await Promise.all([
        getRecurringTemplates(),
        getChartAccounts(),
        getCustomers(),
        getVendors(),
      ]);
      setTemplates(tmplList);
      setAccounts(acctList.filter((a) => a.active));
      setCustomers((custRes.customers || []).filter((c) => c.active !== false));
      setVendors((vendRes.vendors || []).filter((v) => v.active !== false));
      const revDefault = acctList.find((a) => a.code === "4010" && a.active) || acctList.find((a) => a.type === "REVENUE" && a.active);
      const expDefault = acctList.find((a) => a.type === "EXPENSE" && a.active);
      if (revDefault) setInvAccountId((prev) => prev || String(revDefault.id));
      if (expDefault) setBillAccountId((prev) => prev || String(expDefault.id));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load recurring templates");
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

  const handleRunDue = async () => {
    setIsRunning(true);
    setError(null);
    setStatusMessage(null);
    try {
      const res = await runDueRecurringTemplates(toLocalISODate());
      setStatusMessage(
        `Generated ${res.generated} recurring record(s)${res.skippedClosed ? ` (${res.skippedClosed} skipped in closed periods)` : ""}.`
      );
      await loadData();
      if (res.generated > 0) onGenerated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to run due templates");
    } finally {
      setIsRunning(false);
    }
  };

  const handleToggleActive = async (t: RecurringTemplate) => {
    setError(null);
    try {
      await updateRecurringTemplate(t.id, { active: !t.active });
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update template status");
    }
  };

  const handleDelete = async (t: RecurringTemplate) => {
    setError(null);
    try {
      await deleteRecurringTemplate(t.id);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to delete template");
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !startDate) {
      setError("Template name and start date are required.");
      return;
    }

    let spec: Record<string, unknown>;
    if (entityType === "INVOICE") {
      const amt = Number(invAmount);
      if (!invClientName.trim() || !Number.isFinite(amt) || amt <= 0) {
        setError("Client name and a positive line amount are required for recurring invoices.");
        return;
      }
      spec = {
        customerId: invCustomerId ? Number(invCustomerId) : undefined,
        clientName: invClientName.trim(),
        dueDays: Math.max(1, Number(invDueDays) || 30),
        categoryAccountId: invAccountId ? Number(invAccountId) : undefined,
        items: [
          {
            description: invItemDesc.trim() || name.trim(),
            quantity: 1,
            unitPrice: amt,
            chartAccountId: invAccountId ? Number(invAccountId) : undefined,
          },
        ],
      };
    } else if (entityType === "BILL") {
      const amt = Number(billAmount);
      if (!billVendor.trim() || !Number.isFinite(amt) || amt <= 0) {
        setError("Vendor name and a positive amount are required for recurring bills.");
        return;
      }
      spec = {
        vendorId: billVendorId ? Number(billVendorId) : undefined,
        vendor: billVendor.trim(),
        description: billDesc.trim() || name.trim(),
        amount: amt,
        dueDays: Math.max(1, Number(billDueDays) || 30),
        chartAccountId: billAccountId ? Number(billAccountId) : undefined,
      };
    } else {
      const parsedLines = jeLines.map((l) => ({
        chartAccountId: Number(l.chartAccountId),
        debit: Number(l.debit) || 0,
        credit: Number(l.credit) || 0,
        description: l.description.trim(),
      }));
      if (parsedLines.some((l) => !l.chartAccountId)) {
        setError("All journal entry lines require an account.");
        return;
      }
      const dr = Math.round(parsedLines.reduce((s, l) => s + l.debit, 0) * 100);
      const cr = Math.round(parsedLines.reduce((s, l) => s + l.credit, 0) * 100);
      if (dr <= 0 || dr !== cr) {
        setError("Journal entry debits must equal credits and be greater than zero.");
        return;
      }
      spec = {
        memo: jeMemo.trim() || name.trim(),
        lines: parsedLines,
      };
    }

    setIsSaving(true);
    setError(null);
    try {
      await createRecurringTemplate({
        name: name.trim(),
        entityType,
        frequency,
        intervalCount: Math.max(1, Number(intervalCount) || 1),
        startDate,
        endDate: endDate || null,
        autoPost,
        templateJson: JSON.stringify(spec),
      });
      setIsCreateOpen(false);
      setName("");
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create recurring template");
    } finally {
      setIsSaving(false);
    }
  };

  return (
    <div className="space-y-4 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 className="text-base font-semibold text-white">Recurring Templates Scheduler</h3>
          <p className="text-xs text-zinc-400">
            Automate repeating client invoices, AP vendor bills, and manual journal entries on weekly, monthly, quarterly, or annual schedules.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button type="button" variant="secondary" size="sm" onClick={() => void handleRunDue()} isLoading={isRunning}>
            Run Due Now
          </Button>
          <Button type="button" variant="primary" size="sm" onClick={() => setIsCreateOpen(true)}>
            + New Schedule
          </Button>
        </div>
      </div>

      {statusMessage && (
        <div className="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-emerald-300 text-xs">
          {statusMessage}
        </div>
      )}
      {error && (
        <div className="p-3 rounded-lg bg-red-500/10 border border-red-500/30 text-red-300 text-xs">
          {error}
        </div>
      )}

      <div className="border border-white/10 rounded-xl overflow-hidden">
        {isLoading ? (
          <div className="p-6 text-center text-xs text-zinc-400">Loading recurring schedules...</div>
        ) : templates.length === 0 ? (
          <div className="p-6 text-center text-xs text-zinc-400">
            No recurring templates configured yet. Click + New Schedule to automate repeating invoices, bills, or journal entries.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr className="border-b border-white/10 bg-white/[0.02] text-zinc-400 uppercase text-[10px] tracking-wider">
                  <th className="py-2.5 px-3">Schedule</th>
                  <th className="py-2.5 px-3">Type</th>
                  <th className="py-2.5 px-3">Cadence</th>
                  <th className="py-2.5 px-3">Next Run</th>
                  <th className="py-2.5 px-3 text-right">Generated</th>
                  <th className="py-2.5 px-3">Mode</th>
                  <th className="py-2.5 px-3">Status</th>
                  <th className="py-2.5 px-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/5">
                {templates.map((t) => (
                  <tr key={t.id} className="hover:bg-white/[0.02]">
                    <td className="py-2.5 px-3 font-medium text-white">{t.name}</td>
                    <td className="py-2.5 px-3">
                      <Badge variant="info">{t.entityType.replace("_", " ")}</Badge>
                    </td>
                    <td className="py-2.5 px-3 text-zinc-300">
                      Every {t.intervalCount > 1 ? `${t.intervalCount} × ` : ""}{t.frequency}
                    </td>
                    <td className="py-2.5 px-3 font-mono text-zinc-200">
                      {formatDateMMDDYYYY(t.nextRunDate)}
                    </td>
                    <td className="py-2.5 px-3 text-right font-mono tabular-nums text-zinc-300">
                      {t.generatedCount}
                    </td>
                    <td className="py-2.5 px-3 text-zinc-400">
                      {t.autoPost ? "Auto-Post" : "Draft"}
                    </td>
                    <td className="py-2.5 px-3">
                      <Badge variant={t.active ? "success" : "neutral"}>
                        {t.active ? "Active" : "Paused"}
                      </Badge>
                    </td>
                    <td className="py-2.5 px-3 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <Button type="button" variant="secondary" size="sm" onClick={() => void handleToggleActive(t)}>
                          {t.active ? "Pause" : "Resume"}
                        </Button>
                        <Button type="button" variant="danger" size="sm" onClick={() => void handleDelete(t)}>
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

      <Modal
        isOpen={isCreateOpen}
        onClose={() => setIsCreateOpen(false)}
        title="Create Recurring Schedule"
        maxWidth="2xl"
      >
        <form onSubmit={handleCreate} className="space-y-4 text-xs">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label htmlFor="rec-name" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
                Schedule Name *
              </label>
              <Input
                id="rec-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="e.g. Monthly SaaS Retainer"
              />
            </div>
            <div>
              <label htmlFor="rec-entity" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
                Record Type
              </label>
              <Select
                id="rec-entity"
                value={entityType}
                onChange={(e) => setEntityType(e.target.value as "INVOICE" | "BILL" | "JOURNAL_ENTRY")}
              >
                <option value="INVOICE">Client Invoice</option>
                <option value="BILL">AP Vendor Bill</option>
                <option value="JOURNAL_ENTRY">Journal Entry</option>
              </Select>
            </div>
            <div>
              <label htmlFor="rec-freq" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
                Frequency
              </label>
              <Select
                id="rec-freq"
                value={frequency}
                onChange={(e) =>
                  setFrequency(
                    e.target.value as "WEEKLY" | "BIWEEKLY" | "MONTHLY" | "QUARTERLY" | "ANNUALLY"
                  )
                }
              >
                <option value="WEEKLY">Weekly</option>
                <option value="BIWEEKLY">Bi-Weekly</option>
                <option value="MONTHLY">Monthly</option>
                <option value="QUARTERLY">Quarterly</option>
                <option value="ANNUALLY">Annually</option>
              </Select>
            </div>
            <div>
              <label htmlFor="rec-interval" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
                Interval Count
              </label>
              <Input
                id="rec-interval"
                type="number"
                min="1"
                value={intervalCount}
                onChange={(e) => setIntervalCount(Math.max(1, Number(e.target.value) || 1))}
              />
            </div>
            <div>
              <label htmlFor="rec-start" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
                Start / First Run Date *
              </label>
              <Input
                id="rec-start"
                type="date"
                value={startDate}
                onChange={(e) => setStartDate(e.target.value)}
              />
            </div>
            <div>
              <label htmlFor="rec-end" className="text-[11px] font-medium text-zinc-400 uppercase block mb-1">
                End Date (Optional)
              </label>
              <Input
                id="rec-end"
                type="date"
                value={endDate}
                onChange={(e) => setEndDate(e.target.value)}
              />
            </div>
          </div>

          <label className="flex items-center gap-2 text-zinc-300 cursor-pointer">
            <input
              type="checkbox"
              checked={autoPost}
              onChange={(e) => setAutoPost(e.target.checked)}
              className="rounded border-zinc-700 bg-zinc-900"
            />
            Auto-Post immediately when generated (unchecked creates as Draft)
          </label>

          {entityType === "INVOICE" && (
            <div className="p-3 rounded-xl border border-white/10 bg-white/[0.02] space-y-3">
              <div className="font-semibold text-zinc-200">Invoice Template Details</div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <Select
                  label="Customer (Optional)"
                  value={invCustomerId}
                  onChange={(e) => {
                    const id = e.target.value;
                    setInvCustomerId(id);
                    const found = customers.find((c) => String(c.id) === id);
                    if (found) setInvClientName(found.name);
                  }}
                >
                  <option value="">Select or type client below...</option>
                  {customers.map((c) => (
                    <option key={c.id} value={c.id}>{c.name}</option>
                  ))}
                </Select>
                <Input
                  label="Client Name *"
                  value={invClientName}
                  onChange={(e) => setInvClientName(e.target.value)}
                  placeholder="Acme Client"
                />
                <Input
                  label="Line Description"
                  value={invItemDesc}
                  onChange={(e) => setInvItemDesc(e.target.value)}
                />
                <Input
                  label="Amount ($) *"
                  type="number"
                  step="0.01"
                  min="0.01"
                  value={invAmount}
                  onChange={(e) => setInvAmount(e.target.value)}
                />
                <Select
                  label="Revenue Account"
                  value={invAccountId}
                  onChange={(e) => setInvAccountId(e.target.value)}
                >
                  {accounts.filter((a) => a.type === "REVENUE").map((a) => (
                    <option key={a.id} value={a.id}>{a.code} — {a.name}</option>
                  ))}
                </Select>
                <Input
                  label="Due Days"
                  type="number"
                  min="1"
                  value={invDueDays}
                  onChange={(e) => setInvDueDays(Number(e.target.value) || 30)}
                />
              </div>
            </div>
          )}

          {entityType === "BILL" && (
            <div className="p-3 rounded-xl border border-white/10 bg-white/[0.02] space-y-3">
              <div className="font-semibold text-zinc-200">Vendor Bill Template Details</div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <Select
                  label="Vendor (Optional)"
                  value={billVendorId}
                  onChange={(e) => {
                    const id = e.target.value;
                    setBillVendorId(id);
                    const found = vendors.find((v) => String(v.id) === id);
                    if (found) setBillVendor(found.name);
                  }}
                >
                  <option value="">Select or type vendor below...</option>
                  {vendors.map((v) => (
                    <option key={v.id} value={v.id}>{v.name}</option>
                  ))}
                </Select>
                <Input
                  label="Vendor Name *"
                  value={billVendor}
                  onChange={(e) => setBillVendor(e.target.value)}
                  placeholder="AWS Cloud"
                />
                <Input
                  label="Description"
                  value={billDesc}
                  onChange={(e) => setBillDesc(e.target.value)}
                  placeholder="Monthly hosting subscription"
                />
                <Input
                  label="Amount ($) *"
                  type="number"
                  step="0.01"
                  min="0.01"
                  value={billAmount}
                  onChange={(e) => setBillAmount(e.target.value)}
                />
                <Select
                  label="Expense Account"
                  value={billAccountId}
                  onChange={(e) => setBillAccountId(e.target.value)}
                >
                  {accounts.filter((a) => a.type === "EXPENSE").map((a) => (
                    <option key={a.id} value={a.id}>{a.code} — {a.name}</option>
                  ))}
                </Select>
                <Input
                  label="Due Days"
                  type="number"
                  min="1"
                  value={billDueDays}
                  onChange={(e) => setBillDueDays(Number(e.target.value) || 30)}
                />
              </div>
            </div>
          )}

          {entityType === "JOURNAL_ENTRY" && (
            <div className="p-3 rounded-xl border border-white/10 bg-white/[0.02] space-y-3">
              <div className="font-semibold text-zinc-200">Balanced Journal Entry Template</div>
              <Input
                label="Memo"
                value={jeMemo}
                onChange={(e) => setJeMemo(e.target.value)}
                placeholder="Monthly recurring accrual / amortization"
              />
              {jeLines.map((line, idx) => (
                <div key={idx} className="grid grid-cols-12 gap-2 items-center">
                  <div className="col-span-5">
                    <Select
                      aria-label={`Line ${idx + 1} account`}
                      value={line.chartAccountId}
                      onChange={(e) =>
                        setJeLines((prev) =>
                          prev.map((p, i) => (i === idx ? { ...p, chartAccountId: e.target.value } : p))
                        )
                      }
                    >
                      <option value="">Account...</option>
                      {accounts.map((a) => (
                        <option key={a.id} value={a.id}>{a.code} — {a.name}</option>
                      ))}
                    </Select>
                  </div>
                  <div className="col-span-3">
                    <Input
                      aria-label={`Line ${idx + 1} debit`}
                      type="number"
                      step="0.01"
                      min="0"
                      value={line.debit}
                      onChange={(e) =>
                        setJeLines((prev) =>
                          prev.map((p, i) => (i === idx ? { ...p, debit: e.target.value } : p))
                        )
                      }
                      placeholder="Debit"
                    />
                  </div>
                  <div className="col-span-3">
                    <Input
                      aria-label={`Line ${idx + 1} credit`}
                      type="number"
                      step="0.01"
                      min="0"
                      value={line.credit}
                      onChange={(e) =>
                        setJeLines((prev) =>
                          prev.map((p, i) => (i === idx ? { ...p, credit: e.target.value } : p))
                        )
                      }
                      placeholder="Credit"
                    />
                  </div>
                  <div className="col-span-1 text-right">
                    {jeLines.length > 2 && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => setJeLines((prev) => prev.filter((_, i) => i !== idx))}
                      >
                        ×
                      </Button>
                    )}
                  </div>
                </div>
              ))}
              <Button
                type="button"
                variant="secondary"
                size="sm"
                onClick={() =>
                  setJeLines((prev) => [
                    ...prev,
                    { chartAccountId: "", debit: "0", credit: "0", description: "" },
                  ])
                }
              >
                + Add Line
              </Button>
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2 border-t border-white/10">
            <Button type="button" variant="secondary" onClick={() => setIsCreateOpen(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" isLoading={isSaving}>
              Save Schedule
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
