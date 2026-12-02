import { useCallback, useEffect, useState } from "react";
import { getAccountRegister } from "../services/api";
import type { AccountRegisterResponse, ChartAccount } from "../types/models";
import { formatDateMMDDYYYY } from "../utils/dateUtils";
import { formatCurrency } from "../utils/formatCurrency";
import { Badge } from "./ui/Badge";
import { Button } from "./ui/Button";
import { Input } from "./ui/Input";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { Modal } from "./ui/Modal";

interface AccountRegisterModalProps {
  isOpen: boolean;
  onClose: () => void;
  account: ChartAccount | null;
}

export function AccountRegisterModal({
  isOpen,
  onClose,
  account,
}: AccountRegisterModalProps) {
  const [startDate, setStartDate] = useState("");
  const [endDate, setEndDate] = useState("");
  const [data, setData] = useState<AccountRegisterResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const loadRegister = useCallback(async () => {
    if (!account || typeof getAccountRegister !== "function") return;
    setLoading(true);
    setError(null);
    try {
      const res = await getAccountRegister(account.id, {
        startDate: startDate || undefined,
        endDate: endDate || undefined,
      });
      setData(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load account register");
    } finally {
      setLoading(false);
    }
  }, [account, startDate, endDate]);

  useEffect(() => {
    if (!isOpen || !account) return;
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadRegister();
    });
    return () => {
      cancelled = true;
    };
  }, [isOpen, account, loadRegister]);

  return (
    <Modal
      isOpen={isOpen && Boolean(account)}
      onClose={onClose}
      title={
        account ? (
          <div className="flex items-center gap-2 flex-wrap">
            <span>Account Register</span>
            <Badge variant="info" className="font-mono">
              {account.code} — {account.name}
            </Badge>
          </div>
        ) : (
          "Account Register"
        )
      }
      maxWidth="5xl"
    >
      <div className="space-y-4 text-xs">
        <div className="flex flex-wrap items-end justify-between gap-3 pb-3 border-b border-white/10">
          <div className="flex flex-wrap items-end gap-2.5">
            <Input
              label="From Date"
              type="date"
              value={startDate}
              onChange={(e) => setStartDate(e.target.value)}
            />
            <Input
              label="To Date"
              type="date"
              value={endDate}
              onChange={(e) => setEndDate(e.target.value)}
            />
            {(startDate || endDate) && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  setStartDate("");
                  setEndDate("");
                }}
              >
                Clear Dates
              </Button>
            )}
          </div>

          {data && (
            <div className="flex flex-wrap items-center gap-4 font-mono tabular-nums">
              <div>
                <span className="text-zinc-400 mr-1.5">Opening:</span>
                <span className="text-zinc-200 font-semibold">
                  {formatCurrency(data.openingBalance ?? 0)}
                </span>
              </div>
              <div>
                <span className="text-zinc-400 mr-1.5">Closing:</span>
                <span className="text-emerald-300 font-bold">
                  {formatCurrency(data.closingBalance ?? 0)}
                </span>
              </div>
            </div>
          )}
        </div>

        {error && (
          <div role="alert" className="p-3 rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300">
            {error}
          </div>
        )}

        {loading ? (
          <div className="py-12 flex items-center justify-center gap-2 text-zinc-400">
            <LoadingSpinner size="md" />
            <span>Loading account register…</span>
          </div>
        ) : !data || data.lines.length === 0 ? (
          <div className="py-10 text-center text-zinc-500 border border-dashed border-white/10 rounded-xl">
            No posted register entries found for this account in the selected range.
          </div>
        ) : (
          <div className="rounded-xl border border-white/10 bg-[#0a0c10] overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="bg-white/[0.03] text-[11px] uppercase tracking-wider text-zinc-400 border-b border-white/10">
                <tr>
                  <th className="px-3 py-2.5">Date</th>
                  <th className="px-3 py-2.5">Entry #</th>
                  <th className="px-3 py-2.5">Source</th>
                  <th className="px-3 py-2.5">Description</th>
                  <th className="px-3 py-2.5 text-right">Debit</th>
                  <th className="px-3 py-2.5 text-right">Credit</th>
                  <th className="px-3 py-2.5 text-right">Running Balance</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/[0.06]">
                {data.lines.map((line, idx) => (
                  <tr key={line.journalLineId || `${line.journalEntryId}-${idx}`} className="hover:bg-white/[0.02]">
                    <td className="px-3 py-2 font-mono text-zinc-300 whitespace-nowrap">
                      {formatDateMMDDYYYY(line.date)}
                    </td>
                    <td className="px-3 py-2 font-mono text-white whitespace-nowrap">
                      {line.entryNumber || `JE-${line.journalEntryId}`}
                    </td>
                    <td className="px-3 py-2 whitespace-nowrap">
                      <Badge variant="neutral" size="sm">
                        {line.sourceType || "POSTED"}
                      </Badge>
                    </td>
                    <td className="px-3 py-2 text-zinc-200 max-w-xs truncate">
                      {line.description || line.memo || "—"}
                    </td>
                    <td className="px-3 py-2 text-right font-mono tabular-nums text-emerald-400 whitespace-nowrap">
                      {line.debit > 0 ? formatCurrency(line.debit) : ""}
                    </td>
                    <td className="px-3 py-2 text-right font-mono tabular-nums text-sky-400 whitespace-nowrap">
                      {line.credit > 0 ? formatCurrency(line.credit) : ""}
                    </td>
                    <td className="px-3 py-2 text-right font-mono tabular-nums font-semibold text-white whitespace-nowrap">
                      {formatCurrency(line.runningBalance)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </Modal>
  );
}
