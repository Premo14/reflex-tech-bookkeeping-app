import { useState, useRef, useEffect } from "react";
import { Button } from "./ui/Button";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { useConfirm } from "./ui/confirmContext";
import { getDemoStatus, seedDemoData, resetDemoData, removeDemoData } from "../services/api";
import { useAIStatus } from "../utils/useAIStatus";
import { useLiveEvent } from "../utils/useLiveSync";
import type { ChartAccount } from "../types/models";
import UploadModal from "./UploadModal";
import AccountManager from "./AccountManager";
import SettingsModal from "./SettingsModal";
import ReportsModal from "./ReportsModal";
import { useNavigationStack } from "../context/navigationStackContext";

interface HeaderProps {
  setIsSidebarOpen: (isOpen: boolean) => void;
  accounts: ChartAccount[];
  activeAccountId: number | null;
  setActiveAccountId: (id: number | null) => void;
  refreshData: () => void;
  settings: Record<string, string>;
  onViewItems?: (date: string) => void;
  onViewUncategorized?: () => void;
  onOpenInvoices?: () => void;
  isAccountsLoading?: boolean;
  startDate?: string;
  endDate?: string;
  onOpenInvoiceDetail?: (invoiceId: number) => void;
}

export default function Header({
  setIsSidebarOpen,
  accounts,
  activeAccountId,
  setActiveAccountId,
  refreshData,
  settings,
  onViewItems,
  onViewUncategorized,
  onOpenInvoices,
  isAccountsLoading = false,
  startDate,
  endDate,
  onOpenInvoiceDetail
}: HeaderProps) {
  const nav = useNavigationStack();
  const [showUploadModal, setShowUploadModal] = useState(false);
  const [showAccountManager, setShowAccountManager] = useState(false);
  const [showSettingsModal, setShowSettingsModal] = useState(false);
  const [showReportsModal, setShowReportsModal] = useState(false);
  const [isDropdownOpen, setIsDropdownOpen] = useState(false);
  const [accountSearch, setAccountSearch] = useState("");
  const [demoActive, setDemoActive] = useState(false);
  const [demoBusyAction, setDemoBusyAction] = useState<"seed" | "reset" | "remove" | null>(null);
  const { aiStatus } = useAIStatus();
  const dropdownRef = useRef<HTMLDivElement>(null);
  const { confirm, alert } = useConfirm();

  const fetchDemoStatus = async () => {
    try {
      const status = await getDemoStatus();
      setDemoActive(Boolean(status?.active));
    } catch {
      // Non-critical status check; ignore transient startup errors
    }
  };

  useEffect(() => {
    let mounted = true;
    getDemoStatus()
      .then((status) => {
        if (mounted) {
          setDemoActive(Boolean(status?.active));
        }
      })
      .catch(() => {
        // Non-critical status check; ignore transient startup errors
      });
    return () => {
      mounted = false;
    };
  }, []);

  useLiveEvent(["TRANSACTIONS_UPDATED", "EXPENSES_UPDATED", "INVOICES_UPDATED"], () => {
    fetchDemoStatus();
  });

  const handleSeedDemo = async () => {
    setDemoBusyAction("seed");
    try {
      const res = await seedDemoData();
      setDemoActive(Boolean(res?.demo?.active ?? true));
      await refreshData();
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : "Failed to seed demo data";
      await alert({ title: "Demo Seed Failed", message: msg, variant: "danger" });
    } finally {
      setDemoBusyAction(null);
    }
  };

  const handleResetDemo = async () => {
    const ok = await confirm({
      title: "Reset Demo Data?",
      message: "All seeded demo statements, transactions, synthetic receipts, and demo invoices will be reset to their clean starting state. Any non-demo records you imported or entered yourself remain untouched.",
      confirmText: "Reset Demo Data",
      variant: "primary",
    });
    if (!ok) return;
    setDemoBusyAction("reset");
    try {
      const res = await resetDemoData();
      setDemoActive(Boolean(res?.demo?.active ?? true));
      await refreshData();
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : "Failed to reset demo data";
      await alert({ title: "Demo Reset Failed", message: msg, variant: "danger" });
    } finally {
      setDemoBusyAction(null);
    }
  };

  const handleRemoveDemo = async () => {
    const ok = await confirm({
      title: "Remove Demo Data?",
      message: "This removes all demo statements, transactions, synthetic receipt PNGs, and demo invoices. Any real bank imports, receipts, or invoices you created separately are kept safe.",
      confirmText: "Remove Demo Data",
      variant: "danger",
    });
    if (!ok) return;
    setDemoBusyAction("remove");
    try {
      const res = await removeDemoData();
      setDemoActive(Boolean(res?.demo?.active ?? false));
      await refreshData();
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : "Failed to remove demo data";
      await alert({ title: "Demo Removal Failed", message: msg, variant: "danger" });
    } finally {
      setDemoBusyAction(null);
    }
  };

  useEffect(() => {
    function handleClickOutside(event: MouseEvent) {
      if (dropdownRef.current && !dropdownRef.current.contains(event.target as Node)) {
        setIsDropdownOpen(false);
      }
    }
    function handleEscape(event: KeyboardEvent) {
      if (event.key === "Escape") {
        setIsDropdownOpen(false);
      }
    }
    document.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("keydown", handleEscape);
    return () => {
      document.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("keydown", handleEscape);
    };
  }, []);

  const selectedAccount = activeAccountId ? accounts.find(a => a.id === activeAccountId) : null;
  const parentAccount = selectedAccount?.parentId ? accounts.find(p => p.id === selectedAccount.parentId) : null;
  const childCountForSelected = selectedAccount ? accounts.filter(a => a.parentId === selectedAccount.id).length : 0;
  const selectedText = selectedAccount 
    ? ((parentAccount ? `↳ ${selectedAccount.code} — ${selectedAccount.name}` : `${selectedAccount.code} — ${selectedAccount.name}`) + (!selectedAccount.active ? " (Archived)" : ""))
    : "All Accounts (Global View)";

  // Group accounts by type for the dropdown
  const groupedAccounts = accounts.reduce((acc, account) => {
    if (!acc[account.type]) acc[account.type] = [];
    acc[account.type].push(account);
    return acc;
  }, {} as Record<string, ChartAccount[]>);

  const accountTypes = ["ASSET", "LIABILITY", "EQUITY", "REVENUE", "EXPENSE"];

  // Build tree list for an account type
  const buildHierarchyList = (typeAccounts: ChartAccount[]) => {
    if (accountSearch.trim()) {
      const q = accountSearch.toLowerCase();
      return typeAccounts
        .filter(a => a.code.toLowerCase().includes(q) || a.name.toLowerCase().includes(q))
        .map(a => ({ account: a, depth: 0, childCount: 0 }));
    }

    const list: { account: ChartAccount; depth: number; childCount: number }[] = [];
    const topLevel = typeAccounts.filter(a => !a.parentId).sort((a, b) => a.code.localeCompare(b.code));

    const addAccountAndChildren = (parent: ChartAccount, depth: number) => {
      const directChildren = typeAccounts.filter(a => a.parentId === parent.id).sort((a, b) => a.code.localeCompare(b.code));
      list.push({ account: parent, depth, childCount: directChildren.length });
      for (const child of directChildren) {
        addAccountAndChildren(child, depth + 1);
      }
    };

    topLevel.forEach(a => addAccountAndChildren(a, 0));

    // Catch any accounts whose parentId is not in typeAccounts (orphans)
    const addedIds = new Set(list.map(i => i.account.id));
    typeAccounts.filter(a => !addedIds.has(a.id)).sort((a, b) => a.code.localeCompare(b.code)).forEach(a => {
      list.push({ account: a, depth: 1, childCount: 0 });
    });

    return list;
  };

  // Show tax season warning if it's past January and previous year isn't locked
  const currentYear = new Date().getFullYear();
  const booksClosedDateStr = settings["BooksClosedDate"];
  const isTaxWarning = (() => {
    // If settings haven't loaded yet, do not flash warning
    if (!settings || Object.keys(settings).length === 0) return false;

    const now = new Date();
    // Only show warning starting in Feb
    if (now.getMonth() < 1) return false; 
    
    if (!booksClosedDateStr) return true;
    
    const closedDate = new Date(booksClosedDateStr);
    const lastYearEnd = new Date(currentYear - 1, 11, 31);
    
    return closedDate < lastYearEnd;
  })();

  return (
    <>
      {isTaxWarning && (
        <div className="bg-gradient-to-r from-amber-500/20 to-amber-600/10 border-b border-amber-500/20 px-4 sm:px-6 py-3 flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 text-sm text-amber-200 shrink-0 shadow-inner">
          <div className="flex items-center gap-3">
            <svg className="w-5 h-5 text-amber-400 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"></path></svg>
            <p><strong>Reminder:</strong> You haven't locked your books for {currentYear - 1}. We recommend setting a Closing Date to prevent accidental changes to your past records.</p>
          </div>
          <Button variant="warning" size="sm" onClick={() => setShowSettingsModal(true)} className="self-end sm:self-auto shrink-0">
            Lock Books
          </Button>
        </div>
      )}
      <header className="px-4 sm:px-6 py-3 border-b border-white/10 surface-glass flex flex-wrap items-center justify-between gap-3 shrink-0 relative z-30">
        <div className="flex items-center gap-3 flex-wrap">
          {/* Mobile Top Bar (Hamburger Menu) */}
          <div className="flex items-center lg:hidden">
            <Button
              variant="ghost"
              size="sm"
              aria-label="Open navigation sidebar"
              onClick={() => setIsSidebarOpen(true)}
              className="p-1.5! -ml-1 mr-2 text-zinc-400 hover:text-white"
            >
              <svg className="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M4 6h16M4 12h16M4 18h16"></path></svg>
            </Button>
            <h1 className="text-sm font-bold text-white tracking-tight">Ledger</h1>
          </div>

          <div className="flex items-center gap-2">
            <div className="flex items-center gap-2">
              <div className="relative" ref={dropdownRef}>
                <button
                  type="button"
                  aria-label="Select active account"
                  aria-haspopup="listbox"
                  aria-expanded={isDropdownOpen}
                  onClick={() => setIsDropdownOpen(!isDropdownOpen)}
                  className={`h-9 bg-zinc-900 border ${isDropdownOpen ? 'border-emerald-500 glow-border-emerald' : 'border-white/10 hover:border-white/20'} touch-glow-emerald text-white rounded-lg px-3 text-xs font-semibold transition-all shadow-sm flex items-center justify-between w-full sm:w-auto sm:min-w-[220px] cursor-pointer`}
                >
                  <span className="min-w-0 flex items-center gap-2 overflow-hidden">
                    {isAccountsLoading && (
                      <LoadingSpinner size="xs" color="text-emerald-400" />
                    )}
                    <span className="truncate max-w-[170px] sm:max-w-[220px]">{selectedText}</span>
                    {childCountForSelected > 0 && (
                      <span className="text-[10px] text-emerald-400/80 bg-emerald-500/10 border border-emerald-500/20 px-1.5 py-0.2 rounded font-normal shrink-0">
                        +{childCountForSelected}
                      </span>
                    )}
                  </span>
                  <svg className={`w-3.5 h-3.5 text-zinc-400 shrink-0 ml-2 transition-transform duration-200 ${isDropdownOpen ? 'rotate-180' : ''}`} fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M19 9l-7 7-7-7"></path>
                  </svg>
                </button>

                {isDropdownOpen && (
                  <div className="absolute top-full left-0 mt-1.5 min-w-full w-max max-w-[calc(100vw-32px)] bg-zinc-900 border border-white/10 rounded-xl shadow-2xl z-50 py-1.5 animate-in fade-in zoom-in-95 duration-150 overflow-hidden backdrop-blur-xl bg-zinc-900/95 max-h-[420px] overflow-y-auto custom-scrollbar flex flex-col">
                    {/* Quick Search */}
                    <div className="p-2 border-b border-white/5 bg-zinc-900/95 sticky top-0 z-10 shrink-0">
                      <div className="relative">
                        <input
                          id="header-account-search"
                          name="accountSearch"
                          type="text"
                          placeholder="Filter accounts..."
                          value={accountSearch}
                          onChange={(e) => setAccountSearch(e.target.value)}
                          className="w-full bg-zinc-950 border border-zinc-800 rounded-md pl-7 pr-6 py-1 text-xs text-white placeholder-zinc-500 focus:outline-none focus:border-emerald-500 transition-colors"
                          autoFocus
                        />
                        <svg className="w-3.5 h-3.5 text-zinc-400 absolute left-2 top-2" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
                        </svg>
                        {accountSearch && (
                          <button
                            type="button"
                            aria-label="Clear account filter"
                            onClick={() => setAccountSearch("")}
                            className="text-zinc-400 hover:text-white absolute right-2.5 top-1.5 text-xs p-0.5 cursor-pointer"
                          >
                            ✕
                          </button>
                        )}
                      </div>
                    </div>

                    {isAccountsLoading && accounts.length === 0 ? (
                      <div className="py-6 flex flex-col items-center justify-center space-y-2 text-zinc-400">
                        <LoadingSpinner size="sm" color="text-emerald-500" />
                        <span className="text-xs">Loading accounts…</span>
                      </div>
                    ) : (
                      <>
                        {!accountSearch && (
                          <button
                            onClick={() => { setActiveAccountId(null); setIsDropdownOpen(false); setAccountSearch(""); }}
                            className={`w-full text-left px-3 py-2 text-xs transition-colors shrink-0 ${activeAccountId === null ? 'bg-emerald-500/10 text-emerald-400 font-bold' : 'text-zinc-300 hover:bg-white/5'}`}
                          >
                            All Accounts (Global View)
                          </button>
                        )}
                    
                    {accountTypes.map(type => {
                      const hierarchy = buildHierarchyList(groupedAccounts[type] || []);
                      if (hierarchy.length === 0) return null;

                      return (
                        <div key={type}>
                          <div className="px-3 py-1 text-[10px] font-bold text-zinc-400 uppercase tracking-widest mt-1.5 flex items-center justify-between">
                            <span>{type}</span>
                            <span className="text-[10px] text-zinc-400 font-normal">{hierarchy.length}</span>
                          </div>
                          {hierarchy.map(({ account: acc, depth, childCount }) => (
                            <button
                              key={acc.id}
                              onClick={() => { setActiveAccountId(acc.id); setIsDropdownOpen(false); setAccountSearch(""); }}
                              className={`w-full text-left py-1.5 text-xs transition-colors ${activeAccountId === acc.id ? 'bg-emerald-500/10 text-emerald-400 font-bold' : 'text-zinc-300 hover:bg-white/5 hover:text-white'} whitespace-nowrap flex items-center gap-2`}
                              style={{ paddingLeft: `${14 + depth * 12}px`, paddingRight: '14px' }}
                            >
                              {depth > 0 && <span className="text-zinc-400 select-none text-[11px] shrink-0">↳</span>}
                              <span className={`text-[11px] font-mono shrink-0 ${activeAccountId === acc.id ? 'text-emerald-500/70' : 'text-zinc-400'}`}>
                                 {acc.code}
                              </span>
                              <span className="truncate max-w-[160px] sm:max-w-xs pr-2">{acc.name}</span>
                              {childCount > 0 && depth === 0 && (
                                <span className="text-[9px] text-zinc-400 bg-white/5 border border-white/5 px-1 py-0.2 rounded ml-1 shrink-0 font-normal">
                                  {childCount} sub
                                </span>
                              )}
                              {!acc.active && (
                                <span className="text-[9px] bg-red-500/20 text-red-400 px-1.5 py-0.2 rounded uppercase font-semibold ml-auto shrink-0">
                                  Inactive
                                </span>
                              )}
                            </button>
                          ))}
                        </div>
                      );
                    })}
                      </>
                    )}
                  </div>
                )}
              </div>

              <Button
                variant="secondary"
                size="sm"
                onClick={() => {
                  setShowAccountManager(true);
                  nav.push("account_manager");
                }}
                title="Manage Chart of Accounts"
                className="h-9 text-xs px-3 shrink-0"
              >
                <svg className="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M19 11H5m14 0a2 2 0 012 2v6a2 2 0 01-2 2H5a2 2 0 01-2-2v-6a2 2 0 012-2m14 0V9a2 2 0 00-2-2M5 11V9a2 2 0 012-2m0 0V5a2 2 0 012-2h6a2 2 0 012 2v2M7 7h10"></path></svg>
                Manage
              </Button>
            </div>
          </div>
        </div>

        {/* Global Actions */}
        <div className="flex items-center gap-2 flex-wrap">
          {onOpenInvoices && (
            <Button
              variant="purple"
              size="sm"
              glow
              onClick={() => {
                nav.push("invoicing");
                onOpenInvoices();
              }}
              title="Invoices & Client Receivables"
              className="h-9 text-xs px-3 group shrink-0"
            >
              <svg className="w-3.5 h-3.5 text-purple-300" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
              </svg>
              <span>Invoices</span>
              <span className="text-purple-300 motion-safe:group-hover:translate-x-0.5 transition-transform text-xs">→</span>
            </Button>
          )}
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              setShowReportsModal(true);
              nav.push("reports");
            }}
            title="View Reports"
            className="h-9 text-xs px-3 shrink-0"
          >
            <svg className="w-3.5 h-3.5 text-indigo-400" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z"></path></svg>
            <span>Reports</span>
          </Button>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              setShowSettingsModal(true);
              nav.push("period_lock");
            }}
            title="Lock Books"
            className="h-9 text-xs px-3 shrink-0"
          >
            <svg className="w-3.5 h-3.5 text-zinc-400" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z"></path></svg>
            <span>Lock Books</span>
          </Button>
          <Button
            variant="primary"
            size="sm"
            glow
            onClick={() => {
              setShowUploadModal(true);
              nav.push("upload");
            }}
            title="Upload Files"
            className="h-9 text-xs px-3 shrink-0"
          >
            {(aiStatus?.extracting ?? 0) > 0 ? (
              <LoadingSpinner size="xs" color="text-black" />
            ) : (
              <svg className="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12"></path></svg>
            )}
            <span>Upload Files</span>
            {(aiStatus?.extracting ?? 0) > 0 && (
              <span className="ml-0.5 px-1.5 py-0.2 rounded-full bg-black/25 text-[10px] font-mono font-bold tabular-nums">
                {aiStatus?.extracting} extracting
              </span>
            )}
            {(aiStatus?.extracting ?? 0) === 0 && (aiStatus?.queued ?? 0) > 0 && (
              <span className="ml-0.5 px-1.5 py-0.2 rounded-full bg-black/25 text-[10px] font-mono font-bold tabular-nums">
                {aiStatus?.queued} queued
              </span>
            )}
          </Button>

          <div
            className="inline-flex items-center gap-1 p-0.5 rounded-lg bg-zinc-900/90 border border-white/10 shrink-0 h-9"
            title="Client Demo Sandbox Controls (safe alongside real data)"
          >
            <span className="hidden xl:inline-flex items-center gap-1 px-1.5 text-[10px] font-bold uppercase tracking-wider text-zinc-400">
              <span className={`w-1.5 h-1.5 rounded-full ${demoActive ? "bg-emerald-400" : "bg-zinc-600"}`} />
              Demo
            </span>
            <Button
              variant="primary"
              size="sm"
              onClick={handleSeedDemo}
              disabled={demoBusyAction !== null || demoActive}
              isLoading={demoBusyAction === "seed"}
              title={demoActive ? "Demo data is already active — use Reset Demo Data to refresh" : "Populate comprehensive 2026 demo bookkeeping dataset"}
              className="h-7.5 px-2 text-[11px]"
            >
              Seed Demo Data
            </Button>
            <Button
              variant="warning"
              size="sm"
              onClick={handleResetDemo}
              disabled={demoBusyAction !== null}
              isLoading={demoBusyAction === "reset"}
              title="Clear demo records and re-seed fresh initial demo state"
              className="h-7.5 px-2 text-[11px]"
            >
              Reset Demo Data
            </Button>
            <Button
              variant="danger"
              size="sm"
              onClick={handleRemoveDemo}
              disabled={demoBusyAction !== null || !demoActive}
              isLoading={demoBusyAction === "remove"}
              title={!demoActive ? "No demo data currently loaded" : "Remove all demo data without disturbing non-demo records"}
              className="h-7.5 px-2 text-[11px]"
            >
              Remove Demo Data
            </Button>
          </div>
        </div>
      </header>

      <UploadModal
        isOpen={showUploadModal || nav.isOpen("upload")}
        suspended={nav.isSuspended("upload")}
        onClose={() => {
          setShowUploadModal(false);
          if (nav.isOpen("upload")) nav.pop();
        }}
        onUploadSuccess={refreshData}
      />

      <AccountManager
        isOpen={showAccountManager || nav.isOpen("account_manager")}
        suspended={nav.isSuspended("account_manager")}
        onClose={() => {
          setShowAccountManager(false);
          if (nav.isOpen("account_manager")) nav.pop();
        }}
        accounts={accounts}
        refreshAccounts={refreshData}
      />

      <SettingsModal 
        isOpen={showSettingsModal || nav.isOpen("period_lock")}
        suspended={nav.isSuspended("period_lock")}
        onClose={() => {
          setShowSettingsModal(false);
          if (nav.isOpen("period_lock")) nav.pop();
        }}
        refreshData={refreshData}
        onViewItems={onViewItems}
      />

      {(showReportsModal || nav.isOpen("reports")) && (
        <ReportsModal 
          isOpen={showReportsModal || nav.isOpen("reports")}
          suspended={nav.isSuspended("reports")}
          onClose={() => {
            setShowReportsModal(false);
            if (nav.isOpen("reports")) nav.pop();
          }}
          initialStartDate={startDate}
          initialEndDate={endDate}
          onViewUncategorized={onViewUncategorized}
          onOpenInvoiceDetail={onOpenInvoiceDetail}
          companyName={settings?.["CompanyName"] || "Unnamed Company"}
          booksClosedDate={settings?.["BooksClosedDate"] || ""}
        />
      )}
    </>
  );
}
