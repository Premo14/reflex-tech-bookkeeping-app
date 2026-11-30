import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { ChartAccount } from "../../types/models";
import { LoadingSpinner } from "../ui/LoadingSpinner";
import { addDaysToISODate, formatDateMMDDYYYY } from "../../utils/dateUtils";

function getMonthRange(year: number, monthIndex: number) {
  const dt = new Date(year, monthIndex, 1);
  const y = dt.getFullYear();
  const m = dt.getMonth();
  const mm = String(m + 1).padStart(2, "0");
  const lastDay = new Date(y, m + 1, 0).getDate();
  const dd = String(lastDay).padStart(2, "0");
  return {
    startIso: `${y}-${mm}-01`,
    endIso: `${y}-${mm}-${dd}`,
    label: `${mm}/01/${y} – ${mm}/${dd}/${y}`,
  };
}

export interface RealDatePresetPopoverProps {
  startDate: string;
  endDate: string;
  setStartDate: (date: string) => void;
  setEndDate: (date: string) => void;
  booksClosedDate?: string;
}

export function RealDatePresetPopover({
  startDate,
  endDate,
  setStartDate,
  setEndDate,
  booksClosedDate = "",
}: RealDatePresetPopoverProps) {
  const [open, setOpen] = useState(false);
  const [popoverStyle, setPopoverStyle] = useState<React.CSSProperties>({});
  const ref = useRef<HTMLDivElement>(null);
  const popoverRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onDoc = (e: MouseEvent) => {
      const target = e.target as Node;
      if (
        ref.current &&
        !ref.current.contains(target) &&
        (!popoverRef.current || !popoverRef.current.contains(target))
      ) {
        setOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onKey);
    };
  }, []);

  useEffect(() => {
    if (!open) return;
    const updatePos = () => {
      const rect = ref.current?.getBoundingClientRect();
      if (!rect) return;
      const panelW = Math.min(288, window.innerWidth - 16);
      const left = Math.max(8, Math.min(rect.left, window.innerWidth - panelW - 8));
      const spaceBelow = window.innerHeight - rect.bottom;
      const openUp = spaceBelow < 280 && rect.top > spaceBelow;
      setPopoverStyle({
        position: "fixed",
        left,
        width: panelW,
        maxWidth: "calc(100dvw - 16px)",
        maxHeight: Math.min(420, Math.max(180, (openUp ? rect.top : spaceBelow) - 16)),
        overflowY: "auto",
        zIndex: 120,
        ...(openUp
          ? { bottom: window.innerHeight - rect.top + 8 }
          : { top: rect.bottom + 8 }),
      });
    };
    updatePos();
    window.addEventListener("resize", updatePos);
    window.addEventListener("scroll", updatePos, true);
    return () => {
      window.removeEventListener("resize", updatePos);
      window.removeEventListener("scroll", updatePos, true);
    };
  }, [open]);

  const now = useMemo(() => new Date(), []);
  const thisMonthRange = useMemo(() => getMonthRange(now.getFullYear(), now.getMonth()), [now]);
  const lastMonthRange = useMemo(() => {
    const lm = new Date(now.getFullYear(), now.getMonth() - 1, 1);
    return getMonthRange(lm.getFullYear(), lm.getMonth());
  }, [now]);
  const thisYearRange = useMemo(() => {
    const y = now.getFullYear();
    return {
      startIso: `${y}-01-01`,
      endIso: `${y}-12-31`,
      label: `01/01/${y} – 12/31/${y}`,
    };
  }, [now]);

  const openStartDate = useMemo(
    () => (booksClosedDate ? addDaysToISODate(booksClosedDate, 1) : ""),
    [booksClosedDate]
  );

  const activePreset = useMemo(() => {
    if (booksClosedDate) {
      if (startDate === openStartDate && endDate === "") return "OPEN_BOOKS";
      if (startDate === "" && endDate === booksClosedDate) return "CLOSED_BOOKS";
    } else if (startDate === "" && endDate === "") {
      return "OPEN_BOOKS";
    }
    if (startDate === thisMonthRange.startIso && endDate === thisMonthRange.endIso) return "THIS_MONTH";
    if (startDate === lastMonthRange.startIso && endDate === lastMonthRange.endIso) return "LAST_MONTH";
    if (startDate === thisYearRange.startIso && endDate === thisYearRange.endIso) return "THIS_YEAR";
    return "CUSTOM";
  }, [booksClosedDate, openStartDate, startDate, endDate, thisMonthRange, lastMonthRange, thisYearRange]);

  const activeLabel = useMemo(() => {
    switch (activePreset) {
      case "OPEN_BOOKS":
        return "Open Books";
      case "CLOSED_BOOKS":
        return "Closed Books";
      case "THIS_MONTH":
        return "This Month";
      case "LAST_MONTH":
        return "Last Month";
      case "THIS_YEAR":
        return "This Year";
      default:
        return startDate || endDate
          ? `${startDate ? formatDateMMDDYYYY(startDate) : "Start"} – ${endDate ? formatDateMMDDYYYY(endDate) : "Now"}`
          : "Custom Range";
    }
  }, [activePreset, startDate, endDate]);

  const presets = [
    {
      id: "OPEN_BOOKS",
      label: "Open Books",
      sub: booksClosedDate && openStartDate ? `${formatDateMMDDYYYY(openStartDate)} – present` : "Past – present",
      apply: () => {
        setStartDate(booksClosedDate ? addDaysToISODate(booksClosedDate, 1) : "");
        setEndDate("");
      },
    },
    {
      id: "CLOSED_BOOKS",
      label: "Closed Books",
      sub: booksClosedDate ? `Past – ${formatDateMMDDYYYY(booksClosedDate)}` : "None (Books Open)",
      apply: () => {
        setStartDate("");
        setEndDate(booksClosedDate || "1970-01-01");
      },
    },
    {
      id: "THIS_MONTH",
      label: "This Month",
      sub: thisMonthRange.label,
      apply: () => {
        setStartDate(thisMonthRange.startIso);
        setEndDate(thisMonthRange.endIso);
      },
    },
    {
      id: "LAST_MONTH",
      label: "Last Month",
      sub: lastMonthRange.label,
      apply: () => {
        setStartDate(lastMonthRange.startIso);
        setEndDate(lastMonthRange.endIso);
      },
    },
    {
      id: "THIS_YEAR",
      label: "This Year",
      sub: thisYearRange.label,
      apply: () => {
        setStartDate(thisYearRange.startIso);
        setEndDate(thisYearRange.endIso);
      },
    },
  ];

  return (
    <div className="relative min-w-0" ref={ref}>
      <button
        type="button"
        aria-label="Select date range filter"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className={`h-9 px-2.5 sm:px-3 rounded-xl bg-[#0a0c10] border text-xs font-medium flex items-center gap-2 transition-colors cursor-pointer max-w-full ${
          open ? "border-emerald-500/60 text-white" : "border-white/10 hover:border-white/20 text-zinc-200"
        }`}
      >
        <svg className="w-3.5 h-3.5 text-zinc-400 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={1.75} d="M8 7V3m8 4V3m-9 8h10M5 21h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z" />
        </svg>
        <span className="truncate max-w-[145px] sm:max-w-[220px]">{activeLabel}</span>
        <svg className={`w-3 h-3 text-zinc-500 transition-transform shrink-0 ${open ? "rotate-180" : ""}`} fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M19 9l-7 7-7-7" />
        </svg>
      </button>

      {open &&
        createPortal(
          <div
            ref={popoverRef}
            style={popoverStyle}
            className="rounded-2xl bg-[#0c0e14]/98 border border-white/12 backdrop-blur-xl shadow-2xl p-2 animate-in zoom-in-95 space-y-1 custom-scrollbar"
          >
            {presets.map((p) => {
              const isActive = activePreset === p.id;
              return (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => {
                    p.apply();
                    setOpen(false);
                  }}
                  className={`w-full px-3 py-2 rounded-xl text-left flex items-center justify-between cursor-pointer transition-colors ${
                    isActive
                      ? "bg-emerald-500/12 text-emerald-300 border border-emerald-500/25"
                      : "text-zinc-300 hover:bg-white/[0.05] border border-transparent"
                  }`}
                >
                  <div className="min-w-0">
                    <div className="text-xs font-medium">{p.label}</div>
                    <div className="text-[10px] font-mono text-zinc-500 truncate">{p.sub}</div>
                  </div>
                  {isActive && <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 shrink-0" />}
                </button>
              );
            })}

            <div className="pt-2 mt-1 border-t border-white/10 grid grid-cols-1 min-[360px]:grid-cols-2 gap-2 px-1 pb-1">
              <div>
                <label htmlFor="ed-start-date" className="block text-[9px] uppercase font-semibold text-zinc-500 mb-1">
                  Start Date
                </label>
                <input
                  id="ed-start-date"
                  type="date"
                  value={startDate}
                  onChange={(e) => setStartDate(e.target.value)}
                  className="w-full bg-black border border-white/10 rounded-lg px-2 py-1 text-[11px] font-mono text-zinc-200 focus:outline-none focus:border-emerald-500"
                />
              </div>
              <div>
                <label htmlFor="ed-end-date" className="block text-[9px] uppercase font-semibold text-zinc-500 mb-1">
                  End Date
                </label>
                <input
                  id="ed-end-date"
                  type="date"
                  value={endDate}
                  onChange={(e) => setEndDate(e.target.value)}
                  className="w-full bg-black border border-white/10 rounded-lg px-2 py-1 text-[11px] font-mono text-zinc-200 focus:outline-none focus:border-emerald-500"
                />
              </div>
            </div>
          </div>,
          document.body
        )}
    </div>
  );
}

export interface RealAccountPickerPopoverProps {
  accounts: ChartAccount[];
  activeAccountId: number | null;
  setActiveAccountId: (id: number | null) => void;
  isLoading?: boolean;
  onManageAccounts?: () => void;
}

export function RealAccountPickerPopover({
  accounts,
  activeAccountId,
  setActiveAccountId,
  isLoading = false,
  onManageAccounts,
}: RealAccountPickerPopoverProps) {
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [popoverStyle, setPopoverStyle] = useState<React.CSSProperties>({});
  const ref = useRef<HTMLDivElement>(null);
  const popoverRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onDoc = (e: MouseEvent) => {
      const target = e.target as Node;
      if (
        ref.current &&
        !ref.current.contains(target) &&
        (!popoverRef.current || !popoverRef.current.contains(target))
      ) {
        setOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onKey);
    };
  }, []);

  useEffect(() => {
    if (!open) return;
    const updatePos = () => {
      const rect = ref.current?.getBoundingClientRect();
      if (!rect) return;
      const panelW = Math.min(320, window.innerWidth - 16);
      const left = Math.max(8, Math.min(rect.left, window.innerWidth - panelW - 8));
      const spaceBelow = window.innerHeight - rect.bottom;
      const openUp = spaceBelow < 280 && rect.top > spaceBelow;
      setPopoverStyle({
        position: "fixed",
        left,
        width: panelW,
        maxWidth: "calc(100dvw - 16px)",
        maxHeight: Math.min(420, Math.max(180, (openUp ? rect.top : spaceBelow) - 16)),
        zIndex: 120,
        ...(openUp
          ? { bottom: window.innerHeight - rect.top + 8 }
          : { top: rect.bottom + 8 }),
      });
    };
    updatePos();
    window.addEventListener("resize", updatePos);
    window.addEventListener("scroll", updatePos, true);
    return () => {
      window.removeEventListener("resize", updatePos);
      window.removeEventListener("scroll", updatePos, true);
    };
  }, [open]);

  const selectedAccount = activeAccountId ? accounts.find((a) => a.id === activeAccountId) || null : null;
  const parentAccount = selectedAccount?.parentId
    ? accounts.find((p) => p.id === selectedAccount.parentId) || null
    : null;
  const childCountForSelected = selectedAccount
    ? accounts.filter((a) => a.parentId === selectedAccount.id).length
    : 0;

  const selectedText = selectedAccount
    ? (parentAccount
        ? `↳ ${selectedAccount.code} — ${selectedAccount.name}`
        : `${selectedAccount.code} — ${selectedAccount.name}`) +
      (!selectedAccount.active ? " (Archived)" : "")
    : "All Accounts (Global View)";

  const groupedAccounts = useMemo(() => {
    return accounts.reduce((acc, account) => {
      if (!acc[account.type]) acc[account.type] = [];
      acc[account.type].push(account);
      return acc;
    }, {} as Record<string, ChartAccount[]>);
  }, [accounts]);

  const accountTypes: ChartAccount["type"][] = ["ASSET", "LIABILITY", "EQUITY", "REVENUE", "EXPENSE"];

  const buildHierarchyList = (typeAccounts: ChartAccount[]) => {
    if (search.trim()) {
      const q = search.toLowerCase();
      return typeAccounts
        .filter((a) => a.code.toLowerCase().includes(q) || a.name.toLowerCase().includes(q))
        .map((a) => ({ account: a, depth: 0, childCount: 0 }));
    }

    const list: { account: ChartAccount; depth: number; childCount: number }[] = [];
    const topLevel = typeAccounts.filter((a) => !a.parentId).sort((a, b) => a.code.localeCompare(b.code));

    const addNode = (parent: ChartAccount, depth: number) => {
      const children = typeAccounts
        .filter((a) => a.parentId === parent.id)
        .sort((a, b) => a.code.localeCompare(b.code));
      list.push({ account: parent, depth, childCount: children.length });
      children.forEach((child) => addNode(child, depth + 1));
    };

    topLevel.forEach((a) => addNode(a, 0));

    const addedIds = new Set(list.map((i) => i.account.id));
    typeAccounts
      .filter((a) => !addedIds.has(a.id))
      .sort((a, b) => a.code.localeCompare(b.code))
      .forEach((a) => list.push({ account: a, depth: 1, childCount: 0 }));

    return list;
  };

  return (
    <div className="relative min-w-0" ref={ref}>
      <button
        type="button"
        aria-label="Select active account"
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className={`h-9 px-2.5 sm:px-3 rounded-xl bg-[#0a0c10] border text-xs font-medium flex items-center gap-2 transition-colors cursor-pointer max-w-full ${
          open ? "border-emerald-500/60 text-white" : "border-white/10 hover:border-white/20 text-zinc-200"
        }`}
      >
        {isLoading ? (
          <LoadingSpinner size="xs" color="text-emerald-400" />
        ) : (
          <span className="w-2 h-2 rounded-full bg-emerald-400 shrink-0" />
        )}
        <span className="truncate max-w-[145px] sm:max-w-[220px]">{selectedText}</span>
        {childCountForSelected > 0 && (
          <span className="text-[10px] text-emerald-400/80 bg-emerald-500/10 border border-emerald-500/20 px-1.5 rounded font-mono shrink-0">
            +{childCountForSelected}
          </span>
        )}
        <svg className={`w-3 h-3 text-zinc-500 transition-transform shrink-0 ${open ? "rotate-180" : ""}`} fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M19 9l-7 7-7-7" />
        </svg>
      </button>

      {open &&
        createPortal(
          <div
            ref={popoverRef}
            style={popoverStyle}
            className="overflow-y-auto custom-scrollbar rounded-2xl bg-[#0c0e14]/98 border border-white/12 backdrop-blur-xl shadow-2xl p-2 animate-in zoom-in-95"
          >
          <div className="sticky top-0 bg-[#0c0e14] pb-2 mb-1 border-b border-white/10 flex items-center gap-1.5 z-10">
            <div className="relative flex-1">
              <input
                type="text"
                autoFocus
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Filter accounts..."
                className="w-full bg-black border border-white/10 rounded-lg pl-2.5 pr-6 py-1.5 text-xs text-white placeholder-zinc-500 focus:outline-none focus:border-emerald-500"
              />
              {search && (
                <button
                  type="button"
                  aria-label="Clear account filter"
                  onClick={() => setSearch("")}
                  className="absolute right-2 top-1.5 text-zinc-400 hover:text-white text-xs cursor-pointer"
                >
                  ✕
                </button>
              )}
            </div>
            {onManageAccounts && (
              <button
                type="button"
                onClick={() => {
                  setOpen(false);
                  onManageAccounts();
                }}
                className="px-2.5 py-1.5 rounded-lg bg-white/[0.05] hover:bg-white/[0.1] border border-white/10 text-[11px] font-medium text-emerald-300 cursor-pointer shrink-0"
              >
                Manage
              </button>
            )}
          </div>

          {!search && (
            <button
              type="button"
              onClick={() => {
                setActiveAccountId(null);
                setOpen(false);
                setSearch("");
              }}
              className={`w-full text-left px-3 py-2 rounded-lg text-xs font-medium cursor-pointer transition-colors ${
                activeAccountId === null
                  ? "bg-emerald-500/15 text-emerald-300"
                  : "text-zinc-300 hover:bg-white/[0.05]"
              }`}
            >
              All Accounts (Global View)
            </button>
          )}

          {accountTypes.map((type) => {
            const hierarchy = buildHierarchyList(groupedAccounts[type] || []);
            if (hierarchy.length === 0) return null;
            return (
              <div key={type} className="mt-2">
                <div className="px-3 py-1 text-[10px] font-semibold uppercase tracking-widest text-zinc-500 flex items-center justify-between">
                  <span>{type}</span>
                  <span>{hierarchy.length}</span>
                </div>
                {hierarchy.map(({ account: acc, depth, childCount }) => (
                  <button
                    key={acc.id}
                    type="button"
                    onClick={() => {
                      setActiveAccountId(acc.id);
                      setOpen(false);
                      setSearch("");
                    }}
                    style={{ paddingLeft: `${12 + Math.min(depth, 3) * 12}px` }}
                    className={`w-full pr-3 py-1.5 rounded-lg text-left text-xs flex items-center gap-2 cursor-pointer transition-colors ${
                      activeAccountId === acc.id
                        ? "bg-emerald-500/15 text-emerald-300 font-semibold"
                        : "text-zinc-300 hover:bg-white/[0.05] hover:text-white"
                    }`}
                  >
                    {depth > 0 && <span className="text-zinc-500 select-none text-[11px] shrink-0">↳</span>}
                    <span className="font-mono text-[11px] text-zinc-400 shrink-0">{acc.code}</span>
                    <span className="truncate">{acc.name}</span>
                    {childCount > 0 && depth === 0 && (
                      <span className="text-[9px] text-zinc-400 bg-white/5 px-1 rounded ml-auto shrink-0">
                        {childCount} sub
                      </span>
                    )}
                    {!acc.active && (
                      <span className="text-[9px] bg-red-500/20 text-red-400 px-1.5 rounded uppercase font-semibold ml-auto shrink-0">
                        Inactive
                      </span>
                    )}
                  </button>
                ))}
              </div>
            );
          })}
          </div>,
          document.body
        )}
    </div>
  );
}
