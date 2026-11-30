import type { JournalEntry } from "../../types/models";
import { formatCents, formatCurrency, toCents } from "../../utils/formatCurrency";

interface JournalPostingInspectorProps {
  entries?: JournalEntry[];
}

export function JournalPostingInspector({ entries }: JournalPostingInspectorProps) {
  if (!entries || entries.length === 0) return null;

  const entryStats = entries.map((je) => {
    const lines = je.lines || [];
    const drCents = lines.reduce((sum, l) => sum + toCents(l.debit || 0), 0);
    const crCents = lines.reduce((sum, l) => sum + toCents(l.credit || 0), 0);
    const balanced = drCents > 0 && drCents === crCents;
    return { je, drCents, crCents, balanced };
  });

  const allBalanced = entryStats.every((s) => s.balanced);

  return (
    <div className="border border-white/10 rounded-xl p-3 bg-[#0a0c10] space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[11px] font-semibold text-zinc-300 uppercase tracking-wider">
          General Ledger Posting (Debits &amp; Credits)
        </span>
        <span
          className={`text-[10px] font-mono font-semibold ${
            allBalanced ? "text-emerald-400" : "text-red-400"
          }`}
        >
          {allBalanced ? "Balanced" : "Out of Balance"}
        </span>
      </div>
      <div className="space-y-2">
        {entryStats.map(({ je, drCents, crCents }) => (
          <div key={je.id} className="border border-white/[0.08] rounded-lg p-2.5 bg-zinc-950/60 space-y-1.5">
            <div className="flex items-center justify-between text-[11px] text-zinc-400">
              <span className="font-mono text-zinc-200">{je.entryNumber || `JE-${je.id}`}</span>
              <span>{je.entryDate ? je.entryDate.split("T")[0] : ""}</span>
            </div>
            <div className="divide-y divide-white/[0.06] text-xs">
              {(je.lines || []).map((line, idx) => (
                <div key={line.id ?? idx} className="py-1.5 flex flex-col min-[420px]:flex-row min-[420px]:items-center justify-between gap-1.5 sm:gap-2">
                  <div className="min-w-0 break-words sm:truncate text-zinc-200">
                    {line.chartAccount
                      ? `${line.chartAccount.code} ${line.chartAccount.name}`
                      : "Uncategorized Suspense"}
                    {line.memo ? (
                      <span className="text-[10px] text-zinc-400 ml-1.5">({line.memo})</span>
                    ) : null}
                  </div>
                  <div className="flex items-center gap-3 font-mono tabular-nums shrink-0 text-[11px] flex-wrap">
                    <span className={line.debit > 0 ? "text-emerald-300" : "text-zinc-600"}>
                      DR {formatCurrency(line.debit)}
                    </span>
                    <span className={line.credit > 0 ? "text-zinc-200" : "text-zinc-600"}>
                      CR {formatCurrency(line.credit)}
                    </span>
                  </div>
                </div>
              ))}
              <div className="pt-1.5 mt-1 flex flex-wrap items-center justify-between gap-2 text-[11px] font-mono tabular-nums text-zinc-400">
                <span>Total</span>
                <div className="flex items-center gap-3">
                  <span className="text-zinc-200 font-semibold">DR {formatCents(drCents)}</span>
                  <span className="text-zinc-200 font-semibold">CR {formatCents(crCents)}</span>
                </div>
              </div>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
