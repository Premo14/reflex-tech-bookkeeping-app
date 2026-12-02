import { useCallback, useEffect, useMemo, useState } from "react";
import { Modal } from "./ui/Modal";
import { Button } from "./ui/Button";
import { Select } from "./ui/Select";
import { AccountRegisterModal } from "./AccountRegisterModal";
import { Badge } from "./ui/Badge";
import type { ChartAccount, CreateChartAccountInput, UpdateChartAccountInput } from "../types/models";
import { createChartAccount, updateChartAccount, deleteChartAccount } from "../services/api";
import { formatCurrency } from "../utils/formatCurrency";
import { toLocalISODate } from "../utils/dateUtils";
import { useConfirm } from "./ui/confirmContext";
import {
  ACCOUNT_SUBCLASSES,
  SCHEDULE_C_OPTIONS,
  getAccountDepth,
  getDescendantIds,
  getNextAvailableCodeInRange,
  getScheduleCSearchText,
  getSubClassForAccount,
} from "../utils/accountHierarchy";

interface AccountManagerProps {
  isOpen: boolean;
  suspended?: boolean;
  inline?: boolean;
  onClose: () => void;
  accounts: ChartAccount[];
  refreshAccounts: () => void;
  openCreateTrigger?: number;
  onReconcileAccount?: (accountId: number) => void;
}

interface AccountFormData {
  code?: string;
  subClassId?: string;
  name?: string;
  type?: ChartAccount["type"];
  parentId?: number;
  description?: string;
  scheduleCLine?: string;
  active?: boolean;
  isDefault?: boolean;
  isContra?: boolean;
  openingBalanceInput?: string;
  openingBalanceDate?: string;
  openingBalanceDirty?: boolean;
  isContraDirty?: boolean;
}

interface DisplayAccountRow {
  account: ChartAccount;
  depth: number;
}

type TypeFilter = "ALL" | ChartAccount["type"];
type StatusFilter = "ALL" | "ACTIVE" | "INACTIVE" | "SCHEDULE_C";

const ACCOUNT_TYPES: ChartAccount["type"][] = ["ASSET", "LIABILITY", "EQUITY", "REVENUE", "EXPENSE"];

const TYPE_METADATA: Record<ChartAccount["type"], { label: string; shortLabel: string; desc: string }> = {
  ASSET: { label: "Assets", shortLabel: "Assets", desc: "Bank accounts, cash on hand, receivables, inventory" },
  LIABILITY: { label: "Liabilities", shortLabel: "Liabilities", desc: "Credit cards, bank loans, payables" },
  EQUITY: { label: "Equity", shortLabel: "Equity", desc: "Owner's capital, draws, retained earnings" },
  REVENUE: { label: "Revenue", shortLabel: "Revenue", desc: "Product sales, service fees, interest" },
  EXPENSE: { label: "Expenses", shortLabel: "Expenses", desc: "Operating expenses & business costs" },
};

const CORE_PROTECTED_CODES = new Set(["3020", "3090", "9998", "9999"]);
const BALANCE_SHEET_TYPES = new Set<ChartAccount["type"]>(["ASSET", "LIABILITY", "EQUITY"]);

function getEffectiveNormalBalance(
  type: ChartAccount["type"] | undefined,
  isContra: boolean | undefined,
  explicit?: "DEBIT" | "CREDIT"
): "DEBIT" | "CREDIT" {
  if (explicit) return explicit;
  let isDebit = type === "ASSET" || type === "EXPENSE";
  if (isContra) isDebit = !isDebit;
  return isDebit ? "DEBIT" : "CREDIT";
}

function buildDisplayRows(filteredTypeAccounts: ChartAccount[]): DisplayAccountRow[] {
  const presentIds = new Set(filteredTypeAccounts.map((a) => a.id));
  const childrenByParent = new Map<number, ChartAccount[]>();

  for (const acc of filteredTypeAccounts) {
    if (acc.parentId && presentIds.has(acc.parentId)) {
      const list = childrenByParent.get(acc.parentId) || [];
      list.push(acc);
      childrenByParent.set(acc.parentId, list);
    }
  }
  for (const list of childrenByParent.values()) {
    list.sort((a, b) => a.code.localeCompare(b.code));
  }

  const roots = filteredTypeAccounts
    .filter((a) => !a.parentId || !presentIds.has(a.parentId))
    .sort((a, b) => a.code.localeCompare(b.code));

  const rows: DisplayAccountRow[] = [];
  const visited = new Set<number>();

  const walk = (acc: ChartAccount, depth: number) => {
    if (visited.has(acc.id)) return;
    visited.add(acc.id);
    rows.push({ account: acc, depth: Math.min(depth, 3) });
    const kids = childrenByParent.get(acc.id) || [];
    for (const child of kids) {
      walk(child, depth + 1);
    }
  };

  for (const root of roots) {
    walk(root, 0);
  }
  for (const acc of filteredTypeAccounts.sort((a, b) => a.code.localeCompare(b.code))) {
    if (!visited.has(acc.id)) {
      walk(acc, 0);
    }
  }

  return rows;
}

export default function AccountManager({
  isOpen,
  suspended = false,
  inline = false,
  onClose,
  accounts,
  refreshAccounts,
  openCreateTrigger,
  onReconcileAccount,
}: AccountManagerProps) {
  const { confirm } = useConfirm();
  const [isCreating, setIsCreating] = useState(false);
  const [editingId, setEditingId] = useState<number | null>(null);
  const [formData, setFormData] = useState<AccountFormData>({});
  const [searchQuery, setSearchQuery] = useState("");
  const [typeFilter, setTypeFilter] = useState<TypeFilter>("ALL");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("ALL");
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState("");
  const [registerAccount, setRegisterAccount] = useState<ChartAccount | null>(null);

  const handleCreateNew = useCallback(() => {
    setIsCreating(true);
    setEditingId(null);
    const defaultSubClass = ACCOUNT_SUBCLASSES["EXPENSE"][0];
    const suggestedCode = getNextAvailableCodeInRange(defaultSubClass.min, defaultSubClass.max, accounts);
    setFormData({
      code: suggestedCode,
      subClassId: defaultSubClass.id,
      name: "",
      type: "EXPENSE",
      description: "",
      scheduleCLine: "",
      active: true,
      parentId: undefined,
      isContra: false,
      openingBalanceInput: "",
      openingBalanceDate: toLocalISODate(new Date()),
      openingBalanceDirty: false,
      isContraDirty: false,
    });
    setError("");
  }, [accounts]);

  const handleCancel = useCallback(() => {
    setIsCreating(false);
    setEditingId(null);
    setError("");
  }, []);

  useEffect(() => {
    if (!openCreateTrigger || openCreateTrigger <= 0) return;
    const t = setTimeout(() => {
      handleCreateNew();
    }, 0);
    return () => clearTimeout(t);
  }, [openCreateTrigger, handleCreateNew]);

  useEffect(() => {
    if (!isOpen || !inline || (!isCreating && !editingId)) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        handleCancel();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isOpen, inline, isCreating, editingId, handleCancel]);

  const summaryStats = useMemo(() => {
    const total = accounts.length;
    const activeCount = accounts.filter((a) => a.active).length;
    const inactiveCount = total - activeCount;
    const scheduleCCount = accounts.filter((a) => Boolean(a.scheduleCLine && a.scheduleCLine.trim())).length;
    const byType: Record<ChartAccount["type"], number> = {
      ASSET: 0,
      LIABILITY: 0,
      EQUITY: 0,
      REVENUE: 0,
      EXPENSE: 0,
    };
    for (const a of accounts) {
      byType[a.type] = (byType[a.type] || 0) + 1;
    }
    return { total, activeCount, inactiveCount, scheduleCCount, byType };
  }, [accounts]);

  const groupedAccounts = useMemo(() => {
    return accounts.reduce((acc, account) => {
      if (!acc[account.type]) acc[account.type] = [];
      acc[account.type].push(account);
      return acc;
    }, {} as Record<string, ChartAccount[]>);
  }, [accounts]);

  const filteredByType = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const out: Record<string, ChartAccount[]> = {};
    for (const type of ACCOUNT_TYPES) {
      if (typeFilter !== "ALL" && typeFilter !== type) {
        out[type] = [];
        continue;
      }
      out[type] = (groupedAccounts[type] || []).filter((acc) => {
        if (statusFilter === "ACTIVE" && !acc.active) return false;
        if (statusFilter === "INACTIVE" && acc.active) return false;
        if (statusFilter === "SCHEDULE_C" && !(acc.scheduleCLine && acc.scheduleCLine.trim())) return false;
        if (!q) return true;
        const subClass = getSubClassForAccount(acc.type, acc.code);
        const scheduleCText = getScheduleCSearchText(acc.scheduleCLine);
        return (
          acc.code.toLowerCase().includes(q) ||
          acc.name.toLowerCase().includes(q) ||
          (acc.description || "").toLowerCase().includes(q) ||
          scheduleCText.includes(q) ||
          (subClass?.name.toLowerCase().includes(q) ?? false)
        );
      });
    }
    return out;
  }, [groupedAccounts, searchQuery, typeFilter, statusFilter]);

  const totalMatchingCount = useMemo(
    () => ACCOUNT_TYPES.reduce((sum, type) => sum + (filteredByType[type]?.length || 0), 0),
    [filteredByType]
  );

  if (!isOpen) return null;

  const selectedAccount = accounts.find((a) => a.id === editingId);
  const isEditingDefault = Boolean(selectedAccount?.isDefault);
  const isEditingCoreProtected = Boolean(
    selectedAccount &&
      (CORE_PROTECTED_CODES.has(selectedAccount.code) || selectedAccount.subType === "SUSPENSE")
  );
  const isEditingControl = Boolean(
    selectedAccount &&
      (selectedAccount.isControlAccount || selectedAccount.code === "1100" || selectedAccount.code === "2010")
  );

  const effectiveType = formData.type || "EXPENSE";
  const currentSubClass =
    getSubClassForAccount(effectiveType, formData.code || "", formData.subClassId) ||
    (ACCOUNT_SUBCLASSES[effectiveType] || [])[0];
  const currentPrefix = currentSubClass?.prefix || "10";
  const rawCode = (formData.code || "").trim();
  const suffixCode = rawCode.startsWith(currentPrefix)
    ? rawCode.slice(currentPrefix.length)
    : rawCode.length > 2
      ? rawCode.slice(2)
      : rawCode;

  const isSuspenseCodeUnchanged = Boolean(
    selectedAccount &&
      (selectedAccount.subType === "SUSPENSE" ||
        selectedAccount.code === "9998" ||
        selectedAccount.code === "9999") &&
      rawCode === selectedAccount.code
  );

  const canShowOpeningBalance =
    BALANCE_SHEET_TYPES.has(effectiveType) &&
    selectedAccount?.code !== "3090" &&
    rawCode !== "3090" &&
    !isEditingControl;

  const liveNormalBalance = getEffectiveNormalBalance(
    effectiveType,
    formData.isContra,
    isEditingDefault ? selectedAccount?.normalBalance : undefined
  );

  const handleEdit = (acc: ChartAccount) => {
    setIsCreating(false);
    setEditingId(acc.id);
    const sc = getSubClassForAccount(acc.type, acc.code);
    const existingOB = acc.openingBalance ?? 0;
    setFormData({
      code: acc.code,
      subClassId: sc?.id,
      name: acc.name,
      type: acc.type,
      parentId: acc.parentId,
      description: acc.description,
      scheduleCLine: acc.scheduleCLine || "",
      active: acc.active,
      isDefault: acc.isDefault,
      isContra: Boolean(acc.isContra),
      openingBalanceInput: existingOB !== 0 ? String(existingOB) : "",
      openingBalanceDate: acc.openingBalanceDate
        ? acc.openingBalanceDate.split("T")[0]
        : toLocalISODate(new Date()),
      openingBalanceDirty: false,
      isContraDirty: false,
    });
    setError("");
  };

  const handleTypeChange = (newType: ChartAccount["type"]) => {
    const subClasses = ACCOUNT_SUBCLASSES[newType] || [];
    const defaultSubClass = subClasses[0];
    const suggestedCode = defaultSubClass
      ? getNextAvailableCodeInRange(defaultSubClass.min, defaultSubClass.max, accounts)
      : "1010";

    setFormData({
      ...formData,
      type: newType,
      subClassId: defaultSubClass?.id,
      code: suggestedCode,
      parentId: undefined,
    });
  };

  const handleSubCategoryChange = (subClassId: string) => {
    const list = ACCOUNT_SUBCLASSES[effectiveType] || [];
    const chosen = list.find((sc) => sc.id === subClassId);
    if (!chosen) return;
    const suggestedCode = getNextAvailableCodeInRange(chosen.min, chosen.max, accounts);
    setFormData({
      ...formData,
      subClassId: chosen.id,
      code: suggestedCode,
    });
  };

  const handleSuffixChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    let raw = e.target.value.replace(/\D/g, "");
    if (raw.length === 4 && raw.startsWith(currentPrefix)) {
      raw = raw.slice(2);
    }
    raw = raw.slice(0, 2);
    setFormData({
      ...formData,
      code: currentPrefix + raw,
    });
  };

  const handleSave = async () => {
    setError("");
    const cleanCode = (formData.code || "").trim();
    const cleanName = (formData.name || "").trim();

    if (!cleanCode || !cleanName || !formData.type) {
      setError("Code, Name, and Type are required.");
      return;
    }

    if (!/^\d+$/.test(cleanCode)) {
      setError("Account Code must contain numbers only.");
      return;
    }

    if (!isSuspenseCodeUnchanged) {
      if (cleanCode.length !== 4) {
        setError(
          `Account code must be exactly 4 digits (prefix ${currentPrefix} + 2 digits, e.g. ${currentPrefix}10).`
        );
        return;
      }

      if (currentSubClass && !cleanCode.startsWith(currentPrefix)) {
        setError(
          `Account code for ${currentSubClass.name} must start with ${currentPrefix} (${currentPrefix}00-${currentPrefix}99).`
        );
        return;
      }
    }

    const duplicateCode = accounts.find((a) => a.code === cleanCode && a.id !== editingId);
    if (duplicateCode) {
      setError(`An account with code ${cleanCode} already exists (${duplicateCode.name}).`);
      return;
    }

    const duplicateName = accounts.find(
      (a) => a.name.trim().toLowerCase() === cleanName.toLowerCase() && a.id !== editingId
    );
    if (duplicateName) {
      setError(`An account with name '${cleanName}' already exists (code ${duplicateName.code}).`);
      return;
    }

    let parsedOpeningBalance: number | undefined;
    const rawOB = (formData.openingBalanceInput ?? "").trim();
    if (canShowOpeningBalance && formData.openingBalanceDirty) {
      if (rawOB === "") {
        parsedOpeningBalance = 0;
      } else {
        const num = Number(rawOB);
        if (Number.isNaN(num)) {
          setError("Opening Balance must be a valid number.");
          return;
        }
        parsedOpeningBalance = num;
      }
    }

    // Smart Soft Guardrails: Hierarchy and Category validation
    if (formData.parentId) {
      const parentAcc = accounts.find((a) => a.id === formData.parentId);
      if (parentAcc) {
        const childSubClass = getSubClassForAccount(effectiveType, cleanCode);
        const parentSubClass = getSubClassForAccount(parentAcc.type, parentAcc.code);
        const warnings: string[] = [];

        if (childSubClass && parentSubClass && childSubClass.id !== parentSubClass.id) {
          warnings.push(
            `• Category Mismatch: "${cleanName}" (${cleanCode}) belongs to ${childSubClass.name}, but parent "${parentAcc.name}" (${parentAcc.code}) is in ${parentSubClass.name}. In standard accounting, nesting liquid funds under physical inventory or equipment distorts Balance Sheet reporting.`
          );
        }

        if (selectedAccount?.isDefault) {
          warnings.push(
            `• Default Anchor Account: "${cleanName}" (${cleanCode}) is a core system default account. Nesting default accounts under another account can alter standard financial rollups.`
          );
        }

        const parentDepth = getAccountDepth(parentAcc, accounts);
        if (parentDepth >= 2) {
          warnings.push(
            `• Deep Hierarchy (${parentDepth + 1} levels deep): Nesting under "${parentAcc.name}" will make this account ${parentDepth + 1} levels deep. Hierarchies deeper than 3 levels (Top → Sub → Sub-sub) can make dropdowns and financial reports hard to navigate.`
          );
        }

        if (warnings.length > 0) {
          const warningMessage = `The following hierarchy warnings were detected:\n\n${warnings.join("\n\n")}\n\nYou have full control over your Chart of Accounts. Would you like to proceed anyway or change the parent?`;

          const proceed = await confirm({
            title: "Unusual Account Hierarchy Detected",
            message: warningMessage,
            confirmText: "Proceed Anyway",
            cancelText: "Change Parent",
            variant: "secondary",
          });

          if (!proceed) {
            return;
          }
        }
      }
    }

    setIsSaving(true);
    try {
      const basePayload = {
        code: cleanCode,
        name: cleanName,
        type: effectiveType,
        parentId: formData.parentId,
        description: (formData.description || "").trim(),
        scheduleCLine: (formData.scheduleCLine || "").trim(),
        active: formData.active ?? true,
      };
      if (isCreating) {
        const createPayload: CreateChartAccountInput & { active?: boolean } = {
          ...basePayload,
        };
        if (formData.isContra) {
          createPayload.isContra = true;
        }
        if (parsedOpeningBalance !== undefined && parsedOpeningBalance !== 0) {
          createPayload.openingBalance = parsedOpeningBalance;
          if (formData.openingBalanceDate) {
            createPayload.openingBalanceDate = formData.openingBalanceDate;
          }
        }
        await createChartAccount(createPayload);
      } else if (editingId) {
        const updatePayload: UpdateChartAccountInput = {
          ...basePayload,
          parentId: formData.parentId ? Number(formData.parentId) : null,
        };
        if (!isEditingDefault && formData.isContraDirty) {
          updatePayload.isContra = Boolean(formData.isContra);
        }
        if (parsedOpeningBalance !== undefined) {
          updatePayload.openingBalance = parsedOpeningBalance;
          if (formData.openingBalanceDate) {
            updatePayload.openingBalanceDate = formData.openingBalanceDate;
          }
        }
        await updateChartAccount(editingId, updatePayload);
      }
      refreshAccounts();
      handleCancel();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to save account");
    } finally {
      setIsSaving(false);
    }
  };

  const handleDelete = async (id: number, code: string) => {
    const ok = await confirm({
      title: "Delete Account",
      message: `Are you sure you want to delete account ${code}? This cannot be undone.`,
      confirmText: "Delete",
      variant: "danger",
    });
    if (!ok) return;
    try {
      await deleteChartAccount(id);
      if (editingId === id) {
        handleCancel();
      }
      refreshAccounts();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to delete account (it may have associated transactions).");
    }
  };

  const clearFilters = () => {
    setSearchQuery("");
    setTypeFilter("ALL");
    setStatusFilter("ALL");
  };

  const hasActiveFilters = Boolean(searchQuery.trim() || typeFilter !== "ALL" || statusFilter !== "ALL");

  const inputCls =
    "w-full bg-zinc-950 border border-white/10 rounded-lg px-2.5 py-1.5 text-xs text-white focus:outline-none focus:border-emerald-500 transition-colors";
  const labelCls = "block text-[11px] font-semibold text-zinc-300 mb-1 uppercase tracking-wider";

  const invalidParentIds = editingId ? getDescendantIds(editingId, accounts) : new Set<number>();
  if (editingId) invalidParentIds.add(editingId);

  return (
    <>
    <Modal
      isOpen={isOpen}
      inline={inline}
      suspended={suspended}
      onClose={onClose}
      title={
        <div className="flex items-center gap-2">
          <svg className="w-5 h-5 text-emerald-500" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path
              strokeLinecap="round"
              strokeLinejoin="round"
              strokeWidth="2"
              d="M19 11H5m14 0a2 2 0 012 2v6a2 2 0 01-2 2H5a2 2 0 01-2-2v-6a2 2 0 012-2m14 0V9a2 2 0 00-2-2M5 11V9a2 2 0 012-2m0 0V5a2 2 0 012-2h6a2 2 0 012 2v2M7 7h10"
            />
          </svg>
          Chart of Accounts
        </div>
      }
      maxWidth="4xl"
      bodyClassName={
        inline
          ? "overflow-x-clip flex-1 min-h-0 flex flex-col"
          : "p-3.5 sm:p-4 md:p-5 overflow-y-auto md:overflow-hidden flex-1 min-h-0 flex flex-col"
      }
    >
      <div
        className={
          inline
            ? "flex flex-col lg:flex-row lg:items-start gap-5 overflow-visible"
            : "flex-1 min-h-0 flex flex-col lg:flex-row gap-5 overflow-hidden"
        }
      >
        {/* LEFT: List of Accounts */}
        <div
          className={`${
            inline
              ? "flex-1 min-w-0 space-y-4"
              : "flex-1 overflow-y-auto pr-2 space-y-4 custom-scrollbar min-h-0 max-h-[calc(90dvh-140px)]"
          } ${isCreating || editingId ? "hidden lg:block" : "block"}`}
        >
          {/* Header + Summary Strip */}
          <div className="flex flex-wrap justify-between items-center gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <h3 className="text-xs font-semibold text-zinc-300 uppercase tracking-wider">Existing Accounts</h3>
              <div className="flex flex-wrap items-center gap-1.5 text-[10px] font-mono">
                <span className="px-1.5 py-0.5 rounded bg-white/5 border border-white/10 text-zinc-300">
                  {summaryStats.total} Total
                </span>
                <span className="px-1.5 py-0.5 rounded bg-emerald-500/10 border border-emerald-500/20 text-emerald-300">
                  {summaryStats.activeCount} Active
                </span>
                <span className="px-1.5 py-0.5 rounded bg-amber-500/10 border border-amber-500/20 text-amber-300">
                  {summaryStats.scheduleCCount} Sched C
                </span>
                {summaryStats.inactiveCount > 0 && (
                  <span className="px-1.5 py-0.5 rounded bg-zinc-800 border border-zinc-700 text-zinc-400">
                    {summaryStats.inactiveCount} Inactive
                  </span>
                )}
              </div>
            </div>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={handleCreateNew}
              className="text-xs font-semibold text-emerald-400 hover:text-emerald-300 bg-emerald-500/10 border-emerald-500/20 touch-glow-emerald"
            >
              <svg className="w-3.5 h-3.5" aria-hidden="true" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M12 4v16m8-8H4" />
              </svg>
              New Account
            </Button>
          </div>

          {/* Search Bar (Name, Code, Description, Schedule C) */}
          <div className="space-y-2">
            <div className="relative">
              <label htmlFor="coa-search" className="sr-only">
                Search accounts by name, code, description, or Schedule C line
              </label>
              <input
                id="coa-search"
                type="text"
                placeholder="Search accounts by name, code, description, or Schedule C line..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                className="w-full bg-zinc-950 border border-zinc-800 rounded-lg pl-8 pr-7 py-1.5 text-xs text-white placeholder-zinc-500 focus:outline-none focus:border-emerald-500 transition-colors"
              />
              <svg
                className="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-2"
                aria-hidden="true"
                fill="none"
                stroke="currentColor"
                viewBox="0 0 24 24"
              >
                <path
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  strokeWidth="2"
                  d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z"
                />
              </svg>
              {searchQuery && (
                <button
                  type="button"
                  aria-label="Clear account search"
                  onClick={() => setSearchQuery("")}
                  className="text-zinc-500 hover:text-white absolute right-2.5 top-1.5 text-xs p-0.5 cursor-pointer"
                >
                  ✕
                </button>
              )}
            </div>

            {/* Type & Status Filter Pills */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1" role="group" aria-label="Filter by account type">
                <button
                  type="button"
                  onClick={() => setTypeFilter("ALL")}
                  className={`px-2 py-0.5 rounded-md text-[11px] border transition-colors cursor-pointer ${
                    typeFilter === "ALL"
                      ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                      : "bg-white/[0.03] text-zinc-400 hover:text-zinc-200 border-white/10"
                  }`}
                >
                  All ({summaryStats.total})
                </button>
                {ACCOUNT_TYPES.map((type) => (
                  <button
                    key={type}
                    type="button"
                    onClick={() => setTypeFilter(type)}
                    className={`px-2 py-0.5 rounded-md text-[11px] border transition-colors cursor-pointer ${
                      typeFilter === type
                        ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                        : "bg-white/[0.03] text-zinc-400 hover:text-zinc-200 border-white/10"
                    }`}
                  >
                    {TYPE_METADATA[type].shortLabel} ({summaryStats.byType[type] || 0})
                  </button>
                ))}
              </div>

              <div className="flex flex-wrap items-center gap-1" role="group" aria-label="Filter by account status or tax mapping">
                {(
                  [
                    { id: "ALL", label: "All Status" },
                    { id: "ACTIVE", label: "Active" },
                    { id: "INACTIVE", label: "Inactive" },
                    { id: "SCHEDULE_C", label: "Schedule C Mapped" },
                  ] as const
                ).map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setStatusFilter(item.id)}
                    className={`px-2 py-0.5 rounded-md text-[11px] border transition-colors cursor-pointer ${
                      statusFilter === item.id
                        ? "bg-amber-500/15 text-amber-300 border-amber-500/30 font-semibold"
                        : "bg-white/[0.03] text-zinc-400 hover:text-zinc-200 border-white/10"
                    }`}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {error && !isCreating && !editingId && (
            <div role="alert" className="p-2.5 bg-red-500/10 border border-red-500/20 text-red-400 rounded-lg text-xs">
              {error}
            </div>
          )}

          {totalMatchingCount === 0 ? (
            <div className="py-10 px-4 text-center rounded-xl border border-dashed border-zinc-800 bg-white/[0.02] space-y-2.5">
              <p className="text-xs text-zinc-300 font-medium">No accounts match your search or filters.</p>
              {hasActiveFilters && (
                <Button type="button" variant="secondary" size="sm" onClick={clearFilters}>
                  Clear Filters
                </Button>
              )}
            </div>
          ) : (
            ACCOUNT_TYPES.map((type) => {
              const typeAccounts = filteredByType[type] || [];
              if (typeAccounts.length === 0) return null;
              const meta = TYPE_METADATA[type];
              const displayRows = buildDisplayRows(typeAccounts);
              const filteredIdSet = new Set(typeAccounts.map((a) => a.id));

              return (
                <div key={type} className="space-y-1.5">
                  <div className="border-b border-zinc-800 pb-1 flex items-baseline justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <h4 className="text-[11px] font-bold text-zinc-300 uppercase tracking-wider">{meta.label}</h4>
                      <span className="text-[10px] text-zinc-400 bg-white/5 border border-white/5 px-1.5 py-0.2 rounded font-mono font-normal">
                        {typeAccounts.length}
                      </span>
                    </div>
                    <span className="text-[10px] text-zinc-500 font-normal truncate">{meta.desc}</span>
                  </div>
                  <div className="space-y-1">
                    {displayRows.map(({ account: acc, depth }) => {
                      const accSubClass = getSubClassForAccount(acc.type, acc.code);
                      const normBal = getEffectiveNormalBalance(acc.type, acc.isContra, acc.normalBalance);
                      const isEditingRow = editingId === acc.id;
                      const isSuspense = acc.subType === "SUSPENSE" || acc.code === "9998" || acc.code === "9999";
                      const hasRollupDiff =
                        acc.rollupBalance !== undefined &&
                        acc.balance !== undefined &&
                        acc.rollupBalance !== acc.balance;
                      const parentAcc = acc.parentId ? accounts.find((p) => p.id === acc.parentId) : undefined;
                      const showParentTag = Boolean(acc.parentId && (depth === 0 || !filteredIdSet.has(acc.parentId)));

                      return (
                        <div
                          key={acc.id}
                          style={depth > 0 ? { marginLeft: `${depth * 14}px` } : undefined}
                          className={`flex items-center justify-between p-2 sm:p-2.5 rounded-lg border transition-colors ${
                            depth > 0 ? "border-l-2 border-l-zinc-700/80" : ""
                          } ${!acc.active ? "opacity-65" : ""} ${
                            isEditingRow
                              ? "bg-emerald-500/[0.07] border-emerald-500/50 ring-1 ring-emerald-500/20"
                              : "bg-zinc-950 border-zinc-800/50 hover:border-zinc-700"
                          }`}
                        >
                          <div className="min-w-0">
                            <div className="flex items-center gap-1.5 flex-wrap">
                              <span className="text-xs font-mono text-emerald-400 font-semibold">{acc.code}</span>
                              <span className="text-xs font-semibold text-zinc-200 truncate">{acc.name}</span>
                              <span
                                className={`text-[9px] font-mono font-semibold px-1 py-0.2 rounded border ${
                                  normBal === "DEBIT"
                                    ? "bg-emerald-500/10 text-emerald-300 border-emerald-500/20"
                                    : "bg-sky-500/10 text-sky-300 border-sky-500/20"
                                }`}
                                title={normBal === "DEBIT" ? "Normal Debit Balance" : "Normal Credit Balance"}
                              >
                                {normBal === "DEBIT" ? "DR" : "CR"}
                              </span>
                              {accSubClass && (
                                <span
                                  className="text-[10px] bg-zinc-800/90 text-zinc-300 border border-zinc-700/60 px-1.5 py-0.2 rounded font-medium truncate max-w-36"
                                  title={accSubClass.description}
                                >
                                  {accSubClass.name}
                                </span>
                              )}
                              {showParentTag && (
                                <span
                                  className="text-[10px] bg-zinc-800 text-zinc-400 border border-zinc-700/60 px-1.5 py-0.2 rounded font-medium truncate max-w-37.5"
                                  title={`Sub-account of ${parentAcc?.code || ""} ${parentAcc?.name || ""}`}
                                >
                                  ↳ {parentAcc?.code || "Sub"}
                                </span>
                              )}
                              {acc.isContra && (
                                <span
                                  className="text-[9px] bg-violet-500/15 text-violet-300 border border-violet-500/25 px-1.5 py-0.2 rounded font-medium"
                                  title="Contra account (reverses normal balance of its type)"
                                >
                                  Contra
                                </span>
                              )}
                              {acc.isControlAccount && (
                                <span
                                  className="text-[9px] bg-sky-500/15 text-sky-300 border border-sky-500/25 px-1.5 py-0.2 rounded font-medium"
                                  title="Managed by sub-ledger (A/R or A/P)"
                                >
                                  Control
                                </span>
                              )}
                              {isSuspense && (
                                <span
                                  className="text-[9px] bg-amber-500/15 text-amber-300 border border-amber-500/25 px-1.5 py-0.2 rounded font-medium"
                                  title="System suspense holding account"
                                >
                                  Suspense
                                </span>
                              )}
                              {acc.isDefault && (
                                <Badge variant="success" className="py-0! px-1.5! text-[9px]">
                                  Default
                                </Badge>
                              )}
                              {acc.scheduleCLine && (
                                <span
                                  className="text-[10px] bg-amber-500/10 text-amber-300 border border-amber-500/20 px-1.5 py-0.2 rounded font-medium truncate max-w-52"
                                  title={`IRS Schedule C: ${acc.scheduleCLine}`}
                                >
                                  {acc.scheduleCLine}
                                </span>
                              )}
                              {!acc.active && (
                                <Badge variant="danger" className="py-0! px-1.5! text-[9px]">
                                  Inactive
                                </Badge>
                              )}
                            </div>
                            <div className="text-[11px] text-zinc-400 truncate mt-0.5">
                              {acc.description ? (
                                <span>{acc.description}</span>
                              ) : (
                                <span className="text-zinc-500 italic text-[10px]">No description</span>
                              )}
                            </div>
                          </div>
                          <div className="flex items-center gap-1 ml-3 shrink-0">
                            {(acc.balance !== undefined || acc.rollupBalance !== undefined) && (
                              <div
                                className="text-right mr-1.5"
                                title={
                                  hasRollupDiff
                                    ? `Rollup: ${formatCurrency(acc.rollupBalance ?? 0)} (Direct: ${formatCurrency(acc.balance ?? 0)})`
                                    : undefined
                                }
                              >
                                <div className="text-[11px] font-mono tabular-nums text-zinc-200">
                                  {formatCurrency(acc.rollupBalance ?? acc.balance ?? 0)}
                                </div>
                                {hasRollupDiff && (
                                  <div className="text-[9px] font-mono text-zinc-500 leading-none">rollup</div>
                                )}
                              </div>
                            )}
                            <Button
                              type="button"
                              variant="ghost"
                              size="sm"
                              aria-label={`View register for ${acc.code}`}
                              onClick={() => setRegisterAccount(acc)}
                            >
                              Register
                            </Button>
                            {onReconcileAccount &&
                              acc.active &&
                              (["BANK", "SAVINGS", "CASH", "CREDIT_CARD", "LINE_OF_CREDIT", "CLEARING"].includes(acc.subType || "") ||
                                ["1010", "1020", "1030", "1040", "1090", "2020"].includes(acc.code)) && (
                                <Button
                                  type="button"
                                  variant="secondary"
                                  size="sm"
                                  onClick={() => onReconcileAccount(acc.id)}
                                >
                                  Reconcile
                                </Button>
                              )}
                            <button
                              type="button"
                              aria-label={`Edit account ${acc.code}`}
                              onClick={() => handleEdit(acc)}
                              className="text-zinc-400 hover:text-white p-1.5 rounded-lg touch-glow-emerald transition-colors cursor-pointer"
                              title="Edit"
                            >
                              <svg
                                className="w-3.5 h-3.5"
                                aria-hidden="true"
                                fill="none"
                                stroke="currentColor"
                                viewBox="0 0 24 24"
                              >
                                <path
                                  strokeLinecap="round"
                                  strokeLinejoin="round"
                                  strokeWidth="2"
                                  d="M11 5H6a2 2 0 00-2 2v11a2 2 0 002 2h11a2 2 0 002-2v-5m-1.414-9.414a2 2 0 112.828 2.828L11.828 15H9v-2.828l8.586-8.586z"
                                />
                              </svg>
                            </button>
                            {acc.isDefault || acc.isControlAccount ? (
                              <span
                                className="text-zinc-600 p-1.5 cursor-not-allowed"
                                title="Default/control accounts cannot be deleted (toggle Active to hide)"
                              >
                                <svg
                                  className="w-3.5 h-3.5 opacity-40"
                                  aria-hidden="true"
                                  fill="none"
                                  stroke="currentColor"
                                  viewBox="0 0 24 24"
                                >
                                  <path
                                    strokeLinecap="round"
                                    strokeLinejoin="round"
                                    strokeWidth="2"
                                    d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                                  />
                                </svg>
                              </span>
                            ) : (
                              <button
                                type="button"
                                aria-label={`Delete account ${acc.code}`}
                                onClick={() => handleDelete(acc.id, acc.code)}
                                className="text-zinc-400 hover:text-red-400 p-1.5 rounded-lg touch-glow-red transition-colors cursor-pointer"
                                title="Delete"
                              >
                                <svg
                                  className="w-3.5 h-3.5"
                                  aria-hidden="true"
                                  fill="none"
                                  stroke="currentColor"
                                  viewBox="0 0 24 24"
                                >
                                  <path
                                    strokeLinecap="round"
                                    strokeLinejoin="round"
                                    strokeWidth="2"
                                    d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                                  />
                                </svg>
                              </button>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>
              );
            })
          )}
        </div>

        {/* RIGHT: Sticky Edit/Create Form */}
        <div
          className={
            inline
              ? `w-full lg:w-[400px] shrink-0 lg:sticky lg:top-4 lg:self-start lg:max-h-[calc(100dvh-8.5rem)] flex flex-col min-w-0 max-w-full ${
                  isCreating || editingId ? "flex" : "hidden lg:flex"
                }`
              : `lg:w-84 shrink-0 flex flex-col justify-start min-w-0 max-w-full my-auto max-h-[calc(90dvh-140px)] ${
                  isCreating || editingId ? "block flex-1" : "hidden lg:flex"
                }`
          }
        >
          {isCreating || editingId ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void handleSave();
              }}
              className="rounded-xl border border-white/10 bg-[#0a0c10] p-4 flex flex-col max-h-full overflow-hidden min-w-0 shadow-xl"
            >
              <div className="flex items-center justify-between pb-2 mb-2 border-b border-zinc-800/80 shrink-0">
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={handleCancel}
                    className="lg:hidden text-zinc-400 hover:text-white mr-1 text-xs px-1.5 py-0.5 rounded bg-zinc-800"
                  >
                    ← Back
                  </button>
                  <h3 className="text-xs font-semibold text-white flex items-center gap-1.5 uppercase tracking-wider">
                    <svg
                      className="w-3.5 h-3.5 text-emerald-500"
                      aria-hidden="true"
                      fill="none"
                      stroke="currentColor"
                      viewBox="0 0 24 24"
                    >
                      <path
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        strokeWidth="2"
                        d="M11 5H6a2 2 0 00-2 2v11a2 2 0 002 2h11a2 2 0 002-2v-5m-1.414-9.414a2 2 0 112.828 2.828L11.828 15H9v-2.828l8.586-8.586z"
                      />
                    </svg>
                    {isCreating ? "Create Account" : isEditingDefault ? "Edit Default Account" : "Edit Custom Account"}
                  </h3>
                </div>
                <span
                  className={`text-[10px] font-mono font-semibold px-1.5 py-0.5 rounded border ${
                    liveNormalBalance === "DEBIT"
                      ? "bg-emerald-500/10 text-emerald-300 border-emerald-500/20"
                      : "bg-sky-500/10 text-sky-300 border-sky-500/20"
                  }`}
                >
                  {liveNormalBalance}
                </span>
              </div>

              {error && (isCreating || editingId) && (
                <div role="alert" className="mb-2 p-2 bg-red-500/10 border border-red-500/20 text-red-400 rounded-lg text-xs shrink-0">
                  {error}
                </div>
              )}

              <div className="space-y-2.5 overflow-y-auto overflow-x-hidden pr-1 custom-scrollbar flex-1 min-h-0 min-w-0">
                <div>
                  <div className="flex items-center justify-between mb-0.5">
                    <label htmlFor="coa-type" className={labelCls}>
                      Type
                    </label>
                    {isEditingDefault && <span className="text-[10px] text-zinc-500">Locked on default accounts</span>}
                  </div>
                  <Select
                    id="coa-type"
                    disabled={isEditingDefault}
                    className={`${inputCls} ${isEditingDefault ? "opacity-60 cursor-not-allowed bg-zinc-900/80" : ""}`}
                    value={effectiveType}
                    onChange={(e) => handleTypeChange(e.target.value as ChartAccount["type"])}
                  >
                    {ACCOUNT_TYPES.map((t) => (
                      <option key={t} value={t}>
                        {t}
                      </option>
                    ))}
                  </Select>
                </div>

                <div>
                  <div className="flex items-center justify-between mb-0.5">
                    <label htmlFor="coa-subclass" className={labelCls}>
                      Sub-Category
                    </label>
                    {currentSubClass && (
                      <span className="text-[10px] text-zinc-500 font-mono">
                        {currentSubClass.min}–{currentSubClass.max}
                      </span>
                    )}
                  </div>
                  <Select
                    id="coa-subclass"
                    disabled={isEditingDefault}
                    className={`${inputCls} ${isEditingDefault ? "opacity-60 cursor-not-allowed bg-zinc-900/80" : ""}`}
                    value={currentSubClass?.id || ""}
                    onChange={(e) => handleSubCategoryChange(e.target.value)}
                  >
                    {(ACCOUNT_SUBCLASSES[effectiveType] || []).map((sc) => (
                      <option key={sc.id} value={sc.id}>
                        {sc.min}–{sc.max}: {sc.name}
                      </option>
                    ))}
                  </Select>
                </div>

                <div>
                  <div className="flex items-center justify-between mb-0.5">
                    <label htmlFor="coa-code-suffix" className={labelCls}>
                      Account Code (4 Digits)
                    </label>
                    <span className="text-[10px] text-emerald-400/90 font-mono font-medium">
                      {isEditingDefault ? `Locked: ${rawCode}` : `Prefix: ${currentPrefix}`}
                    </span>
                  </div>
                  <div
                    className={`flex items-center rounded-lg border border-zinc-800 bg-zinc-950 overflow-hidden focus-within:border-emerald-500 transition-colors ${
                      isEditingDefault ? "opacity-60 cursor-not-allowed" : ""
                    }`}
                  >
                    <div
                      className="bg-zinc-900 px-2.5 py-1 text-xs font-mono font-bold text-emerald-400 border-r border-zinc-800 select-none flex items-center gap-1 shrink-0"
                      title={
                        isEditingDefault
                          ? "System default account code is locked"
                          : `Fixed 2-digit prefix for ${currentSubClass?.name || ""}`
                      }
                    >
                      <span>{isSuspenseCodeUnchanged ? rawCode.slice(0, 2) : currentPrefix}</span>
                    </div>
                    <input
                      id="coa-code-suffix"
                      type="text"
                      inputMode="numeric"
                      pattern="[0-9]*"
                      maxLength={2}
                      disabled={isEditingDefault}
                      className={`w-full bg-transparent px-2.5 py-1 text-xs font-mono text-white placeholder-zinc-600 focus:outline-none ${
                        isEditingDefault ? "cursor-not-allowed" : ""
                      }`}
                      placeholder="e.g. 10"
                      value={isSuspenseCodeUnchanged ? rawCode.slice(2) : suffixCode}
                      onChange={handleSuffixChange}
                    />
                  </div>
                </div>

                <div>
                  <label htmlFor="coa-name" className={labelCls}>
                    Account Name
                  </label>
                  <input
                    id="coa-name"
                    type="text"
                    placeholder="e.g. Checking Account"
                    value={formData.name || ""}
                    onChange={(e) => setFormData({ ...formData, name: e.target.value })}
                    className={inputCls}
                  />
                </div>

                <div>
                  <label htmlFor="coa-parent" className={labelCls}>
                    Parent Account (Optional)
                  </label>
                  <Select
                    id="coa-parent"
                    className={inputCls}
                    value={formData.parentId ? String(formData.parentId) : ""}
                    onChange={(e) =>
                      setFormData({ ...formData, parentId: e.target.value ? Number(e.target.value) : undefined })
                    }
                  >
                    <option value="">None (Top-Level Account)</option>
                    {accounts
                      .filter((a) => a.type === effectiveType && !invalidParentIds.has(a.id) && a.active)
                      .map((a) => {
                        const pSubClass = getSubClassForAccount(a.type, a.code);
                        const depth = getAccountDepth(a, accounts);
                        const prefixGlyph = depth > 0 ? "↳ ".repeat(depth) : "";
                        return (
                          <option key={a.id} value={a.id}>
                            {prefixGlyph}
                            {a.code} — {a.name}
                            {pSubClass ? ` (${pSubClass.name})` : ""}
                          </option>
                        );
                      })}
                  </Select>
                </div>

                <div>
                  <label htmlFor="coa-schedule-c" className={labelCls}>
                    IRS Schedule C Line (Tax Mapping)
                  </label>
                  <Select
                    id="coa-schedule-c"
                    className={inputCls}
                    value={formData.scheduleCLine || ""}
                    onChange={(e) => setFormData({ ...formData, scheduleCLine: e.target.value })}
                  >
                    {SCHEDULE_C_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {opt.label}
                      </option>
                    ))}
                    {formData.scheduleCLine && !SCHEDULE_C_OPTIONS.some((opt) => opt.value === formData.scheduleCLine) && (
                      <option value={formData.scheduleCLine}>{formData.scheduleCLine}</option>
                    )}
                  </Select>
                  <p className="text-[10px] text-zinc-500 mt-0.5">
                    Links this account directly to Form 1040 Schedule C for 1-click tax prep & export.
                  </p>
                </div>

                {/* Contra Account Switch */}
                <div className="pt-0.5">
                  <div className="flex items-center justify-between gap-2">
                    <button
                      type="button"
                      role="switch"
                      aria-checked={Boolean(formData.isContra)}
                      aria-label="Contra Account"
                      disabled={isEditingDefault}
                      onClick={() =>
                        setFormData({
                          ...formData,
                          isContra: !formData.isContra,
                          isContraDirty: true,
                        })
                      }
                      className={`flex items-center gap-2 group focus:outline-none focus-visible:ring-1 focus-visible:ring-emerald-400 rounded px-0.5 ${
                        isEditingDefault ? "opacity-60 cursor-not-allowed" : "cursor-pointer"
                      }`}
                    >
                      <div
                        className={`w-7 h-4 rounded-full p-0.5 transition-colors flex items-center ${
                          formData.isContra ? "bg-violet-500 justify-end" : "bg-zinc-800 border border-white/10 justify-start"
                        }`}
                      >
                        <div className="w-3 h-3 rounded-full bg-white shadow-sm" />
                      </div>
                      <span className="text-xs font-medium text-zinc-300 group-hover:text-white transition-colors select-none">
                        Contra Account
                      </span>
                    </button>
                    <span className="text-[10px] text-zinc-500">
                      Normal: <span className="font-mono text-zinc-300">{liveNormalBalance}</span>
                    </span>
                  </div>
                  <p className="text-[10px] text-zinc-500 mt-0.5">
                    Reverses the normal balance (e.g., Accumulated Depreciation or Sales Returns).
                  </p>
                </div>

                {/* Opening Balance Bootstrap for Balance Sheet Accounts */}
                {canShowOpeningBalance && (
                  <div className="p-2.5 rounded-lg bg-zinc-900/50 border border-white/10 space-y-2">
                    <div className="flex items-center justify-between">
                      <span className="text-[11px] font-semibold text-zinc-300 uppercase tracking-wider">
                        Opening Balance (Optional)
                      </span>
                      <span className="text-[10px] font-mono text-zinc-500">vs 3090</span>
                    </div>
                    <div className="grid grid-cols-1 min-[360px]:grid-cols-2 gap-2">
                      <div>
                        <label htmlFor="coa-opening-balance" className="block text-[10px] text-zinc-400 mb-0.5">
                          Amount ($)
                        </label>
                        <input
                          id="coa-opening-balance"
                          type="number"
                          step="0.01"
                          placeholder="0.00"
                          value={formData.openingBalanceInput ?? ""}
                          onChange={(e) =>
                            setFormData({
                              ...formData,
                              openingBalanceInput: e.target.value,
                              openingBalanceDirty: true,
                            })
                          }
                          className={inputCls}
                        />
                      </div>
                      <div>
                        <label htmlFor="coa-opening-date" className="block text-[10px] text-zinc-400 mb-0.5">
                          As-of Date
                        </label>
                        <input
                          id="coa-opening-date"
                          type="date"
                          value={formData.openingBalanceDate || ""}
                          onChange={(e) =>
                            setFormData({
                              ...formData,
                              openingBalanceDate: e.target.value,
                              openingBalanceDirty: true,
                            })
                          }
                          className={inputCls}
                        />
                      </div>
                    </div>
                    <p className="text-[10px] text-zinc-500">
                      Posts a balanced journal entry offset to 3090 Opening Balance Equity.
                    </p>
                  </div>
                )}

                <div>
                  <label htmlFor="coa-description" className={labelCls}>
                    Description (Optional)
                  </label>
                  <textarea
                    id="coa-description"
                    className={`${inputCls} resize-none h-12`}
                    placeholder="e.g. Operating checking account or notes"
                    value={formData.description || ""}
                    onChange={(e) => setFormData({ ...formData, description: e.target.value })}
                  />
                </div>

                {!isCreating && (
                  <div>
                    <button
                      type="button"
                      role="checkbox"
                      aria-checked={Boolean(formData.active)}
                      disabled={isEditingCoreProtected}
                      className={`flex items-center gap-2 pt-0.5 group w-fit focus:outline-none focus-visible:ring-1 focus-visible:ring-emerald-400 rounded px-0.5 ${
                        isEditingCoreProtected ? "opacity-60 cursor-not-allowed" : "cursor-pointer"
                      }`}
                      onClick={() => setFormData({ ...formData, active: !formData.active })}
                    >
                      <div
                        className={`w-3.5 h-3.5 rounded flex items-center justify-center border transition-all duration-200 ${
                          formData.active
                            ? "bg-emerald-500 border-emerald-500 text-black shadow-[0_0_10px_rgba(16,185,129,0.3)]"
                            : "bg-white/5 border-white/10 text-transparent group-hover:border-white/20"
                        }`}
                      >
                        <svg className="w-2.5 h-2.5" aria-hidden="true" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="3" d="M5 13l4 4L19 7" />
                        </svg>
                      </div>
                      <span className="text-xs font-medium text-zinc-300 group-hover:text-white transition-colors select-none">
                        Account is Active
                      </span>
                    </button>
                    {isEditingCoreProtected && (
                      <p className="text-[10px] text-zinc-500 mt-0.5">
                        Core system equity and suspense accounts remain active.
                      </p>
                    )}
                  </div>
                )}
              </div>

              {/* Sticky Pinned Buttons */}
              <div className="mt-2.5 pt-2.5 border-t border-zinc-800 flex gap-2 shrink-0 bg-zinc-950/60">
                <Button type="button" variant="secondary" size="sm" onClick={handleCancel} className="flex-1">
                  Cancel
                </Button>
                <Button
                  type="submit"
                  variant="primary"
                  size="sm"
                  glow
                  disabled={isSaving}
                  isLoading={isSaving}
                  className="flex-1"
                >
                  Save
                </Button>
              </div>
            </form>
          ) : (
            <div className="py-12 flex flex-col items-center justify-center text-center px-6 border-2 border-dashed border-zinc-800/50 rounded-xl bg-white/2">
              <svg className="w-10 h-10 text-zinc-400 mb-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  strokeWidth="1.5"
                  d="M8 14v3m4-3v3m4-3v3M3 21h18M3 10h18M3 7l9-4 9 4M4 10h16v11H4V10z"
                />
              </svg>
              <p className="text-zinc-400 text-sm">Select an account to edit, or create a new one.</p>
            </div>
          )}
        </div>
      </div>
    </Modal>
    <AccountRegisterModal
      isOpen={Boolean(registerAccount)}
      onClose={() => setRegisterAccount(null)}
      account={registerAccount}
    />
  </>
  );
}
