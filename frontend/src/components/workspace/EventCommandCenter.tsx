import { useEffect, useMemo, useState } from "react";
import type { ChartAccount } from "../../types/models";
import type { ReviewRow } from "../review/reviewHelpers";
import { formatCurrency } from "../../utils/formatCurrency";
import { formatDate } from "../../utils/dateUtils";

export interface EventCommandEntry {
  id: string;
  group: string;
  label: string;
  hint: string;
  kbd?: string;
  accent?: string;
}

interface EventCommandCenterProps {
  isOpen: boolean;
  onClose: () => void;
  accounts: ChartAccount[];
  pendingRows: ReviewRow[];
  demoActive: boolean;
  onRunCommand: (commandId: string) => void;
}

export function EventCommandCenter(props: EventCommandCenterProps) {
  if (!props.isOpen) return null;
  return <EventCommandCenterBody {...props} />;
}

function EventCommandCenterBody({
  onClose,
  accounts,
  pendingRows,
  demoActive,
  onRunCommand,
}: EventCommandCenterProps) {
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);

  useEffect(() => {
    const onGlobalKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
      }
    };
    document.addEventListener("keydown", onGlobalKey);
    return () => document.removeEventListener("keydown", onGlobalKey);
  }, [onClose]);

  const commands = useMemo<EventCommandEntry[]>(() => {
    const reviewItems: EventCommandEntry[] = pendingRows.slice(0, 6).map((row) => ({
      id: `inspect:${row.type}:${row.id}`,
      group: "Needs Review",
      label: `Review ${row.title}`,
      hint: `${formatDate(row.date)} · ${formatCurrency(row.amount)} · ${row.issues.join(", ")}`,
      accent: "text-amber-400",
    }));

    const actions: EventCommandEntry[] = [
      { id: "action:upload", group: "Daily Actions", label: "Upload Any File (Receipts, PDFs, OFX/QFX)", hint: "Universal uploader & AI extraction", kbd: "U", accent: "text-emerald-400" },
      { id: "create:expense", group: "Daily Actions", label: "New Expense / Receipt", hint: "Manual receipt, line items & attachment", kbd: "N", accent: "text-emerald-400" },
      { id: "create:transaction", group: "Daily Actions", label: "New Bank Transaction", hint: "Debit, deposit, or payment", accent: "text-cyan-400" },
      { id: "create:invoice", group: "Daily Actions", label: "New Client Invoice (A/R)", hint: "Bill a customer with Net terms", accent: "text-purple-400" },
      { id: "create:bill", group: "Daily Actions", label: "New Vendor Bill (A/P)", hint: "Record unpaid bill for Pay Bills", accent: "text-amber-400" },
      { id: "create:journal", group: "Daily Actions", label: "New Manual Journal Entry", hint: "Balanced double-entry DR = CR", accent: "text-blue-400" },
      { id: "action:reconcile", group: "Daily Actions", label: "Statement Reconciliation & Clearing Sweep", hint: "Reconcile bank/card statements & settle payouts", accent: "text-emerald-400" },
      { id: "action:import", group: "Daily Actions", label: "Import / Migrate Data (CSV / XLSX)", hint: "Chart of Accounts, Opening TB, Contacts & Bank Profiles", accent: "text-sky-400" },
      { id: "action:export", group: "Daily Actions", label: "Export Reports, CSVs, Tax Pack or Backup", hint: "Unified Export Hub", kbd: "E", accent: "text-cyan-400" },
      { id: "action:toggle-sidebar", group: "Daily Actions", label: "Toggle Sidebar (Icon Rail)", hint: "Collapse or expand navigation", kbd: "[", accent: "text-zinc-400" },
    ];

    const views: EventCommandEntry[] = [
      { id: "nav:home", group: "Views", label: "Home (Overview & Review Queue)", hint: "Event-driven daily workspace", kbd: "G H", accent: "text-emerald-400" },
      { id: "nav:ledger", group: "Views", label: "Ledger (Transactions, Receipts & Invoices)", hint: "Browse & edit individual records", kbd: "G L", accent: "text-zinc-300" },
      { id: "nav:ar_ap:invoices", group: "Views", label: "Client Invoices (A/R)", hint: "Receivables, credit memos & payments", kbd: "G I", accent: "text-purple-400" },
      { id: "nav:ar_ap:bills", group: "Views", label: "Pay Vendor Bills (A/P)", hint: "Pay open bills & payment history", accent: "text-amber-400" },
      { id: "nav:ar_ap:directory", group: "Views", label: "Vendors, Customers & Retainers", hint: "Directory, 1099/W-9 & retainers", accent: "text-purple-300" },
      { id: "nav:documents", group: "Views", label: "Documents Vault", hint: "Receipts, vendor bills & bank statements", kbd: "G D", accent: "text-sky-300" },
      { id: "nav:reports", group: "Views", label: "Financial & Tax Reports", hint: "P&L, Balance Sheet, Cash Flow, Schedule C, GL", kbd: "G R", accent: "text-cyan-400" },
      { id: "nav:accounting:coa", group: "Views", label: "Chart of Accounts & Register", hint: "Manage accounts & running balances", kbd: "G A", accent: "text-emerald-400" },
      { id: "nav:accounting:journals", group: "Views", label: "Journal Entries (General Ledger)", hint: "Manual, recurring & closing entries", accent: "text-blue-400" },
      { id: "nav:accounting:accruals", group: "Views", label: "Fixed Assets, Loans & Accruals", hint: "Prepaids, deferred revenue, depreciation & debt", accent: "text-amber-400" },
      { id: "nav:accounting:recurring", group: "Views", label: "Recurring Schedules & Templates", hint: "Auto-generate recurring invoices, bills & JEs", accent: "text-emerald-300" },
      { id: "nav:accounting:tax_rates", group: "Views", label: "Sales Tax Rates & Jurisdictions", hint: "Manage sales tax rates & liabilities", accent: "text-cyan-300" },
      { id: "nav:accounting:rules", group: "Views", label: "Automated Bank Rules", hint: "Categorization & exclusion rules", accent: "text-purple-400" },
      { id: "nav:accounting:period_lock", group: "Views", label: "Period Lock & Year-End Close", hint: "Closing preflight, lock books & audit logs", accent: "text-amber-400" },
      { id: "nav:audit_logs", group: "Views", label: "Audit Logs", hint: "Full application activity trail captured by gateway", kbd: "G U", accent: "text-emerald-400" },
      { id: "action:settings", group: "Views", label: "Settings, Storage Folder & JSON Backup", hint: "Company profile, watched folder & restore", accent: "text-zinc-400" },
    ];

    const demoActions: EventCommandEntry[] = [
      !demoActive
        ? { id: "demo:seed", group: "Demo Sandbox", label: "Seed Demo Data", hint: "Populate sample 2026 bookkeeping dataset", accent: "text-emerald-400" }
        : { id: "demo:remove", group: "Demo Sandbox", label: "Remove Demo Data", hint: "Remove demo records while keeping real records safe", accent: "text-rose-400" },
      { id: "demo:reset", group: "Demo Sandbox", label: "Reset Demo Data", hint: "Refresh demo records to clean starting state", accent: "text-amber-400" },
    ];

    const accountEntries: EventCommandEntry[] = accounts
      .filter((a) => a.active)
      .slice(0, 25)
      .map((a) => ({
        id: `account:${a.id}`,
        group: "Filter by Account",
        label: `${a.code} — ${a.name}`,
        hint: a.type,
        accent: "text-zinc-400",
      }));

    return [...reviewItems, ...actions, ...views, ...demoActions, ...accountEntries];
  }, [pendingRows, accounts, demoActive]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) {
      // Keep initial view concise before typing; show accounts when user searches
      return commands.filter((c) => c.group !== "Filter by Account");
    }
    return commands.filter(
      (c) =>
        c.label.toLowerCase().includes(q) ||
        c.hint.toLowerCase().includes(q) ||
        c.group.toLowerCase().includes(q)
    );
  }, [commands, query]);

  const groups = useMemo(() => Array.from(new Set(filtered.map((c) => c.group))), [filtered]);
  const clampedIndex = filtered.length === 0 ? 0 : Math.min(activeIndex, filtered.length - 1);

  return (
    <div
      className="fixed inset-0 z-[110] bg-black/75 backdrop-blur-sm flex items-start justify-center pt-14 sm:pt-20 px-4 animate-in fade-in"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Command Center"
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.preventDefault();
            onClose();
          } else if (e.key === "ArrowDown") {
            e.preventDefault();
            setActiveIndex((prev) => (filtered.length ? (prev + 1) % filtered.length : 0));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setActiveIndex((prev) => (filtered.length ? (prev - 1 + filtered.length) % filtered.length : 0));
          } else if (e.key === "Enter" && filtered[clampedIndex]) {
            e.preventDefault();
            const id = filtered[clampedIndex].id;
            onClose();
            onRunCommand(id);
          }
        }}
        className="w-[calc(100dvw-1.5rem)] sm:w-full max-w-2xl rounded-2xl bg-[#0b0d12] border border-white/12 shadow-[0_24px_70px_rgba(0,0,0,0.85)] overflow-hidden animate-in zoom-in-95"
      >
        <div className="px-3.5 sm:px-4 py-3 border-b border-white/10 flex items-center gap-2.5 sm:gap-3">
          <svg className="w-4 h-4 text-zinc-400 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-5.2-5.2m1.7-4.8a6.5 6.5 0 11-13 0 6.5 6.5 0 0113 0z" />
          </svg>
          <input
            type="text"
            autoFocus
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActiveIndex(0);
            }}
            placeholder="Search actions, views, accounts, exports, or items needing review…"
            className="flex-1 bg-transparent text-sm text-white placeholder-zinc-500 focus:outline-none"
          />
          <button
            type="button"
            onClick={onClose}
            className="px-2 py-0.5 rounded bg-white/5 border border-white/10 text-[10px] font-mono text-zinc-400 hover:text-white cursor-pointer"
          >
            ESC
          </button>
        </div>

        <div className="max-h-[420px] overflow-y-auto p-2 custom-scrollbar space-y-3">
          {groups.length === 0 ? (
            <div className="py-10 text-center text-xs text-zinc-500">
              No matching commands or accounts for “{query}”.
            </div>
          ) : (
            groups.map((grp) => (
              <div key={grp}>
                <div className="px-3 py-1 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
                  {grp}
                </div>
                <div className="space-y-0.5">
                  {filtered
                    .filter((item) => item.group === grp)
                    .map((item) => {
                      const idx = filtered.indexOf(item);
                      const focused = idx === clampedIndex;
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onMouseEnter={() => setActiveIndex(idx)}
                          onClick={() => {
                            onClose();
                            onRunCommand(item.id);
                          }}
                          className={`w-full px-3 py-2 rounded-xl text-left flex items-center justify-between gap-3 transition-colors cursor-pointer ${
                            focused ? "bg-white/[0.08] text-white" : "text-zinc-300 hover:bg-white/[0.04]"
                          }`}
                        >
                          <div className="flex items-center gap-2.5 min-w-0">
                            <span className={`text-[9px] ${item.accent || "text-zinc-400"}`}>●</span>
                            <span className="text-xs font-medium truncate">{item.label}</span>
                            <span className="text-[11px] text-zinc-500 hidden sm:inline truncate">
                              {item.hint}
                            </span>
                          </div>
                          {item.kbd && (
                            <kbd className="px-1.5 py-0.5 rounded bg-black/60 border border-white/10 text-[10px] font-mono text-zinc-400 shrink-0">
                              {item.kbd}
                            </kbd>
                          )}
                        </button>
                      );
                    })}
                </div>
              </div>
            ))
          )}
        </div>

        <div className="px-4 py-2 border-t border-white/8 bg-black/30 flex flex-wrap items-center justify-between gap-2 text-[11px] text-zinc-500">
          <div className="flex flex-wrap items-center gap-3 font-mono">
            <span>↑↓ Navigate</span>
            <span>↵ Run</span>
            <span>Esc Close</span>
          </div>
          <span className="hidden sm:inline font-mono text-[10px] text-emerald-400/80">Type any account code or vendor to filter</span>
        </div>
      </div>
    </div>
  );
}
