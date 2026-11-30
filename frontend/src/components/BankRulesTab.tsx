import { useEffect, useState, useMemo, useCallback } from "react";
import {
  getBankRules,
  getChartAccounts,
  getVendors,
  createBankRule,
  updateBankRule,
  deleteBankRule,
  reorderBankRules,
  applyAllBankRules,
  previewBankRule,
  getBankRuleSuggestions,
  type RuleSuggestion,
  type BankFeedRuleSuggestion,
  type LineItemRuleSuggestion,
  type CreateBankRulePayload,
  type UpdateBankRulePayload,
} from "../services/api";
import type {
  BankRule,
  ChartAccount,
  Vendor,
  RuleCondition,
  RulePreviewResult,
  RuleScope,
  RuleSplitSpec,
  RuleTargetRecordType,
} from "../types/models";
import { formatCurrency } from "../utils/formatCurrency";
import { useConfirm } from "./ui/confirmContext";
import { Button } from "./ui/Button";
import Pagination from "./ui/Pagination";
import { Select } from "./ui/Select";

export interface BankRulesTabProps {
  initialRuleData?: {
    name?: string;
    descriptionKeyword?: string;
    categoryAccountId?: number | null;
    ruleScope?: RuleScope;
    normalizedItemName?: string;
    vendorFilter?: string;
    ofxAccountId?: string;
  } | null;
  onRulesApplied?: () => void;
}

const inputCls =
  "w-full bg-zinc-950 border border-white/10 rounded-lg px-2.5 py-1.5 text-xs text-white placeholder-zinc-500 focus:outline-none focus:border-emerald-500 transition-colors";
const labelCls =
  "block text-[11px] font-semibold text-zinc-300 mb-1 uppercase tracking-wider";
const helpCls = "text-[11px] text-zinc-500 mt-1";

const SCOPE_TABS: Array<{
  scope: RuleScope;
  shortLabel: string;
  description: string;
  emptyHint: string;
}> = [
  {
    scope: "BANK_FEED",
    shortLabel: "Bank Accounts",
    description:
      "Tell the app which account an uploaded bank file (OFX, QFX, CSV) belongs to, and what to call it.",
    emptyHint:
      "Add a rule to assign uploaded OFX, QFX, or CSV bank files to the right account automatically.",
  },
  {
    scope: "TRANSACTION_EXPENSE",
    shortLabel: "Transactions & Expenses",
    description:
      "Clean up messy payee names (e.g. “WM SUPERCENTER #41” → “Walmart”) and choose how each item is booked.",
    emptyHint:
      "Add a rule to clean up messy payee names and categorize transactions automatically.",
  },
  {
    scope: "EXPENSE_LINE_ITEM",
    shortLabel: "Expense Line Items",
    description: "Clean up and categorize individual items on itemized receipts.",
    emptyHint:
      "Add a rule to rename or categorize specific items from itemized receipts.",
  },
];

const FIELD_LABELS: Record<string, string> = {
  // BANK_FEED
  ofx_account_id: "Account number",
  institution: "Bank name",
  bank_id: "Routing number",
  account_type: "Account type",
  filename: "File name",
  // TRANSACTION_EXPENSE
  description: "Description / payee",
  amount: "Amount",
  direction: "Money in or out",
  transaction_type: "Transaction type",
  chart_account_id: "Bank or card account",
  // EXPENSE_LINE_ITEM
  item_description: "Item description",
  vendor: "Store / vendor",
  is_unknown_item: "Unreadable item",
};

const FIELD_KEYS_BY_SCOPE: Record<RuleScope, string[]> = {
  BANK_FEED: ["ofx_account_id", "institution", "bank_id", "account_type", "filename"],
  TRANSACTION_EXPENSE: [
    "description",
    "amount",
    "direction",
    "transaction_type",
    "chart_account_id",
  ],
  EXPENSE_LINE_ITEM: ["item_description", "vendor", "amount", "is_unknown_item"],
};

const OPERATOR_LABELS: Record<string, string> = {
  contains: "contains",
  not_contains: "doesn't contain",
  equals: "is exactly",
  not_equals: "isn't",
  starts_with: "starts with",
  ends_with: "ends with",
  regex: "matches pattern",
  equals_amount: "is exactly",
  greater_than: "is more than",
  less_than: "is less than",
};

const TEXT_OPERATOR_KEYS = [
  "contains",
  "not_contains",
  "equals",
  "not_equals",
  "starts_with",
  "ends_with",
  "regex",
];
const NUMERIC_OPERATOR_KEYS = ["equals_amount", "greater_than", "less_than"];

const EXCLUSION_REASONS = [
  { value: "DUPLICATE", label: "Duplicate Item", shortLabel: "duplicate" },
  { value: "PERSONAL", label: "Personal Expense", shortLabel: "personal" },
  { value: "TRANSFER", label: "Internal Transfer / CC Payment", shortLabel: "transfer" },
  { value: "NON_DEDUCTIBLE", label: "Non-Deductible / Tax Payment", shortLabel: "non-deductible" },
  { value: "OTHER", label: "Other Exclusion", shortLabel: "other" },
];

type TxActionMode =
  | "CATEGORY"
  | "NORMALIZE_ONLY"
  | "SPLIT"
  | "TRANSFER"
  | "PERSONAL_DRAW"
  | "EXCLUDE";

const TREATMENT_OPTIONS: Array<{
  id: TxActionMode;
  title: string;
  description: string;
}> = [
  {
    id: "CATEGORY",
    title: "Categorize",
    description: "Book it to one account.",
  },
  {
    id: "SPLIT",
    title: "Split",
    description: "Divide it across accounts by percentage.",
  },
  {
    id: "TRANSFER",
    title: "Transfer",
    description: "Money moving between your own accounts, like paying a credit card.",
  },
  {
    id: "PERSONAL_DRAW",
    title: "Owner's draw",
    description: "Personal spending from a business account (3110).",
  },
  {
    id: "EXCLUDE",
    title: "Exclude",
    description: "Ignore it. It won't appear in your books.",
  },
  {
    id: "NORMALIZE_ONLY",
    title: "Rename only",
    description: "Just clean up the name and let other rules choose the category.",
  },
];

const DEFAULT_CONDITION_BY_SCOPE: Record<RuleScope, RuleCondition> = {
  BANK_FEED: { field: "ofx_account_id", operator: "contains", value: "" },
  TRANSACTION_EXPENSE: { field: "description", operator: "contains", value: "" },
  EXPENSE_LINE_ITEM: { field: "item_description", operator: "contains", value: "" },
};

function getRuleScope(rule: BankRule): RuleScope {
  if (
    rule.ruleScope === "BANK_FEED" ||
    rule.ruleScope === "EXPENSE_LINE_ITEM" ||
    rule.ruleScope === "TRANSACTION_EXPENSE"
  ) {
    return rule.ruleScope;
  }
  return "TRANSACTION_EXPENSE";
}

function parseConditions(rule: BankRule): RuleCondition[] {
  try {
    const parsed = JSON.parse(rule.conditions);
    return Array.isArray(parsed) && parsed.length > 0
      ? parsed
      : [{ ...DEFAULT_CONDITION_BY_SCOPE[getRuleScope(rule)] }];
  } catch {
    return [{ ...DEFAULT_CONDITION_BY_SCOPE[getRuleScope(rule)] }];
  }
}

function parseSplits(rule: BankRule): RuleSplitSpec[] {
  if (!rule.splits) return [];
  try {
    const parsed = JSON.parse(rule.splits);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

function getOperatorOptionsForField(field: string): Array<{ value: string; label: string }> {
  if (field === "amount") {
    return NUMERIC_OPERATOR_KEYS.map((k) => ({ value: k, label: OPERATOR_LABELS[k] }));
  }
  if (field === "direction" || field === "chart_account_id" || field === "is_unknown_item") {
    return [
      { value: "equals", label: "is" },
      { value: "not_equals", label: "isn't" },
    ];
  }
  return TEXT_OPERATOR_KEYS.map((k) => ({ value: k, label: OPERATOR_LABELS[k] }));
}

function formatAccountRef(
  account: ChartAccount | undefined,
  accountId: number | undefined,
  accounts: ChartAccount[]
): string {
  const found = account || (accountId ? accounts.find((a) => a.id === accountId) : undefined);
  if (found) return `${found.code} ${found.name}`;
  return accountId ? `#${accountId}` : "";
}

function describeRule(rule: BankRule, accounts: ChartAccount[]): string {
  const scope = getRuleScope(rule);
  const conds = parseConditions(rule);
  const splits = parseSplits(rule);
  const joinWord = rule.matchLogic === "OR" ? " or " : " and ";

  const condParts = conds.map((c) => {
    const fieldName =
      scope === "EXPENSE_LINE_ITEM" && c.field === "amount"
        ? "item amount"
        : (FIELD_LABELS[c.field] || c.field).toLowerCase();

    const isEnumField =
      c.field === "direction" || c.field === "chart_account_id" || c.field === "is_unknown_item";
    const opLabel = isEnumField
      ? c.operator === "not_equals"
        ? "isn't"
        : "is"
      : OPERATOR_LABELS[c.operator] || c.operator.replace("_", " ");

    let valText = `“${c.value}”`;
    if (c.field === "chart_account_id") {
      const ref = formatAccountRef(undefined, Number(c.value), accounts);
      valText = ref || `“${c.value}”`;
    } else if (c.field === "direction") {
      valText =
        c.value.toUpperCase() === "INFLOW"
          ? "money in"
          : c.value.toUpperCase() === "OUTFLOW"
          ? "money out"
          : `“${c.value}”`;
    } else if (c.field === "is_unknown_item") {
      valText = c.value === "true" ? "yes" : "no";
    }

    return `${fieldName} ${opLabel} ${valText}`;
  });

  const actions: string[] = [];

  if (scope === "BANK_FEED") {
    const acctRef = formatAccountRef(rule.targetChartAccount, rule.targetChartAccountId, accounts);
    if (acctRef) actions.push(`use ${acctRef}`);
    if (rule.normalizedAccountName) actions.push(`show as “${rule.normalizedAccountName}”`);
    if (rule.invertCsvSign) actions.push("flip amount signs");
  } else if (scope === "TRANSACTION_EXPENSE") {
    if (rule.renamedVendor) actions.push(`rename to “${rule.renamedVendor}”`);
    if (rule.autoExclude) {
      const reason = EXCLUSION_REASONS.find((r) => r.value === rule.exclusionReason);
      actions.push(`exclude (${reason ? reason.shortLabel : (rule.exclusionReason || "excluded").toLowerCase()})`);
    } else if (splits.length > 0) {
      actions.push(`split ${splits.map((s) => `${s.percentage}%`).join(" / ")}`);
    } else if (rule.isTransfer) {
      const xferRef = formatAccountRef(rule.transferAccount, rule.transferAccountId, accounts);
      actions.push(xferRef ? `transfer to ${xferRef}` : "transfer");
    } else if (rule.markPersonalDraw) {
      actions.push("owner's draw");
    } else {
      const catRef = formatAccountRef(rule.categoryAccount, rule.categoryAccountId, accounts);
      if (catRef) actions.push(`categorize as ${catRef}`);
    }
    if (rule.autoConfirm && !rule.autoExclude) {
      actions.push("approve automatically");
    }
    if (rule.continueMatching) {
      actions.push("then keep checking rules");
    }
  } else if (scope === "EXPENSE_LINE_ITEM") {
    if (rule.normalizedItemName) actions.push(`rename to “${rule.normalizedItemName}”`);
    const catRef = formatAccountRef(rule.categoryAccount, rule.categoryAccountId, accounts);
    if (catRef) actions.push(`categorize as ${catRef}`);
    if (rule.markLinePersonal) actions.push("personal");
    if (rule.markLineTaxExempt) actions.push("not taxable");
    if (rule.continueMatching) actions.push("then keep checking rules");
  }

  const prefix =
    scope === "EXPENSE_LINE_ITEM" && rule.vendorFilter ? `At ${rule.vendorFilter}: ` : "";
  const whenPart = `${prefix}When ${condParts.join(joinWord)}`;
  const thenPart = actions.length > 0 ? actions.join(", ") : "no action";

  return `${whenPart} → ${thenPart}`;
}

export default function BankRulesTab({ initialRuleData, onRulesApplied }: BankRulesTabProps) {
  const { confirm, alert } = useConfirm();

  const [rules, setRules] = useState<BankRule[]>([]);
  const [accounts, setAccounts] = useState<ChartAccount[]>([]);
  const [vendors, setVendors] = useState<Vendor[]>([]);
  const [suggestions, setSuggestions] = useState<RuleSuggestion[]>([]);
  const [bankFeedSuggestions, setBankFeedSuggestions] = useState<BankFeedRuleSuggestion[]>([]);
  const [lineItemSuggestions, setLineItemSuggestions] = useState<LineItemRuleSuggestion[]>([]);
  const [loading, setLoading] = useState(true);
  const [activeScopeTab, setActiveScopeTab] = useState<RuleScope>(
    initialRuleData?.ruleScope || "TRANSACTION_EXPENSE"
  );
  const [searchTerm, setSearchTerm] = useState("");
  const [currentPage, setCurrentPage] = useState(1);
  const [draggedRuleId, setDraggedRuleId] = useState<number | null>(null);
  const [dragOverRuleId, setDragOverRuleId] = useState<number | null>(null);
  const [applyingAll, setApplyingAll] = useState(false);
  const [overwriteExistingOnApply, setOverwriteExistingOnApply] = useState(false);
  const [statusMessage, setStatusMessage] = useState<string | null>(null);

  // Create / Edit Form State
  const [isEditing, setIsEditing] = useState(false);
  const [editingRule, setEditingRule] = useState<BankRule | null>(null);
  const [ruleScope, setRuleScope] = useState<RuleScope>("TRANSACTION_EXPENSE");
  const [name, setName] = useState("");
  const [priority, setPriority] = useState(1);
  const [matchLogic, setMatchLogic] = useState<"AND" | "OR">("AND");
  const [conditions, setConditions] = useState<RuleCondition[]>([
    { field: "description", operator: "contains", value: "" },
  ]);
  const [continueMatching, setContinueMatching] = useState(false);

  // Tier 1: BANK_FEED
  const [targetChartAccountId, setTargetChartAccountId] = useState<string>("");
  const [normalizedAccountName, setNormalizedAccountName] = useState("");
  const [invertCsvSign, setInvertCsvSign] = useState(false);

  // Tier 2: TRANSACTION_EXPENSE
  const [targetRecordType, setTargetRecordType] = useState<RuleTargetRecordType>("BOTH");
  const [txActionMode, setTxActionMode] = useState<TxActionMode>("CATEGORY");
  const [categoryAccountId, setCategoryAccountId] = useState<string>("");
  const [renamedVendor, setRenamedVendor] = useState("");
  const [vendorId, setVendorId] = useState<string>("");
  const [transferAccountId, setTransferAccountId] = useState<string>("");
  const [splits, setSplits] = useState<RuleSplitSpec[]>([]);

  // Tier 3: EXPENSE_LINE_ITEM
  const [vendorFilter, setVendorFilter] = useState("");
  const [normalizedItemName, setNormalizedItemName] = useState("");
  const [markLinePersonal, setMarkLinePersonal] = useState(false);
  const [markLineTaxExempt, setMarkLineTaxExempt] = useState(false);

  // Workflow & Audit Actions
  const [autoConfirm, setAutoConfirm] = useState(false);
  const [exclusionReason, setExclusionReason] = useState("PERSONAL");
  const [notes, setNotes] = useState("");
  const [applyImmediately, setApplyImmediately] = useState(true);
  const [showMoreOptions, setShowMoreOptions] = useState(false);
  const [saving, setSaving] = useState(false);

  // Live Preview State
  const [preview, setPreview] = useState<RulePreviewResult | null>(null);
  const [loadingPreview, setLoadingPreview] = useState(false);

  const loadData = useCallback(async (showSpinner = true) => {
    if (showSpinner) {
      setLoading(true);
    }
    try {
      const [rulesData, accountsData, suggestionsData, vendorsData] = await Promise.all([
        getBankRules(),
        getChartAccounts(),
        getBankRuleSuggestions().catch(() => ({
          suggestions: [],
          bankFeedSuggestions: [],
          lineItemSuggestions: [],
        })),
        getVendors({ activeOnly: true }).catch(() => ({ vendors: [] })),
      ]);
      setRules(rulesData);
      setAccounts(accountsData);
      setSuggestions(suggestionsData.suggestions || []);
      setBankFeedSuggestions(suggestionsData.bankFeedSuggestions || []);
      setLineItemSuggestions(suggestionsData.lineItemSuggestions || []);
      setVendors(vendorsData.vendors || []);
    } catch (e) {
      console.error("Failed to load rules data:", e);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadData(false);
    }, 0);
    return () => clearTimeout(timer);
  }, [loadData]);

  // Handle initialRuleData prefill (e.g. clicking "Create Rule" from Transactions / Expenses / Line Items)
  useEffect(() => {
    if (!initialRuleData) return;
    const scope = initialRuleData.ruleScope || "TRANSACTION_EXPENSE";
    const timer = setTimeout(() => {
      setActiveScopeTab(scope);
      setIsEditing(true);
      setEditingRule(null);
      setRuleScope(scope);
      setName(initialRuleData.name || "");
      setPriority(rules.filter((r) => getRuleScope(r) === scope).length + 1);
      setMatchLogic("AND");
      if (scope === "BANK_FEED") {
        setConditions([
          { field: "ofx_account_id", operator: "contains", value: initialRuleData.ofxAccountId || "" },
        ]);
      } else if (scope === "EXPENSE_LINE_ITEM") {
        setConditions([
          {
            field: "item_description",
            operator: "contains",
            value: initialRuleData.descriptionKeyword || "",
          },
        ]);
      } else {
        setConditions([
          {
            field: "description",
            operator: "contains",
            value: initialRuleData.descriptionKeyword || "",
          },
        ]);
      }
      setContinueMatching(false);
      setTargetChartAccountId("");
      setNormalizedAccountName("");
      setInvertCsvSign(false);
      setTargetRecordType("BOTH");
      setTxActionMode("CATEGORY");
      setCategoryAccountId(initialRuleData.categoryAccountId ? String(initialRuleData.categoryAccountId) : "");
      setRenamedVendor("");
      setVendorId("");
      setTransferAccountId("");
      setSplits([]);
      setVendorFilter(initialRuleData.vendorFilter || "");
      setNormalizedItemName(initialRuleData.normalizedItemName || "");
      setMarkLinePersonal(false);
      setMarkLineTaxExempt(false);
      setAutoConfirm(false);
      setExclusionReason("PERSONAL");
      setNotes("");
      setApplyImmediately(true);
      setShowMoreOptions(false);
    }, 0);
    return () => clearTimeout(timer);
    // Intentionally triggered only on initialRuleData changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialRuleData]);

  // Debounced Live Rule Preview when creating/editing
  useEffect(() => {
    if (!isEditing) {
      const clearTimer = setTimeout(() => setPreview(null), 0);
      return () => clearTimeout(clearTimer);
    }
    const validConditions = conditions.filter((c) => c.value.trim() !== "");
    if (validConditions.length === 0) {
      const clearTimer = setTimeout(() => setPreview(null), 0);
      return () => clearTimeout(clearTimer);
    }

    const timer = setTimeout(async () => {
      setLoadingPreview(true);
      try {
        const payload: Parameters<typeof previewBankRule>[0] = {
          matchLogic,
          conditions: validConditions,
        };
        if (ruleScope !== "TRANSACTION_EXPENSE") {
          payload.ruleScope = ruleScope;
        }
        if (ruleScope === "TRANSACTION_EXPENSE" && targetRecordType !== "BOTH") {
          payload.targetRecordType = targetRecordType;
        }
        if (ruleScope === "EXPENSE_LINE_ITEM" && vendorFilter.trim()) {
          payload.vendorFilter = vendorFilter.trim();
        }
        const res = await previewBankRule(payload);
        setPreview(res);
      } catch {
        setPreview(null);
      } finally {
        setLoadingPreview(false);
      }
    }, 350);

    return () => clearTimeout(timer);
  }, [isEditing, ruleScope, targetRecordType, vendorFilter, matchLogic, conditions]);

  // Non-control postable accounts (exclude A/R 1100 & A/P 2010 control accounts)
  const postableAccounts = useMemo(
    () => accounts.filter((a) => a.active && !a.isControlAccount && a.code !== "1100" && a.code !== "2010"),
    [accounts]
  );

  // Bank / Cash / Credit Card / Liability accounts
  const bankAndCardAccounts = useMemo(
    () => postableAccounts.filter((a) => a.type === "ASSET" || a.type === "LIABILITY"),
    [postableAccounts]
  );

  const groupedAccounts = useMemo(() => {
    const groups = ["EXPENSE", "INCOME", "ASSET", "LIABILITY", "EQUITY"] as const;
    return groups
      .map((grp) => ({
        group: grp,
        items: postableAccounts.filter((a) => a.type === grp),
      }))
      .filter((g) => g.items.length > 0);
  }, [postableAccounts]);

  const rulesByScope = useMemo(() => {
    const grouped: Record<RuleScope, BankRule[]> = {
      BANK_FEED: [],
      TRANSACTION_EXPENSE: [],
      EXPENSE_LINE_ITEM: [],
    };
    for (const r of rules) {
      grouped[getRuleScope(r)].push(r);
    }
    for (const scope of Object.keys(grouped) as RuleScope[]) {
      grouped[scope].sort((a, b) => a.priority - b.priority || a.id - b.id);
    }
    return grouped;
  }, [rules]);

  const filteredRules = useMemo(() => {
    const list = rulesByScope[activeScopeTab] || [];
    if (!searchTerm.trim()) return list;
    const q = searchTerm.toLowerCase();
    return list.filter(
      (r) =>
        r.name.toLowerCase().includes(q) ||
        r.conditions.toLowerCase().includes(q) ||
        (r.renamedVendor && r.renamedVendor.toLowerCase().includes(q)) ||
        (r.normalizedAccountName && r.normalizedAccountName.toLowerCase().includes(q)) ||
        (r.normalizedItemName && r.normalizedItemName.toLowerCase().includes(q)) ||
        (r.vendorFilter && r.vendorFilter.toLowerCase().includes(q)) ||
        (r.categoryAccount && r.categoryAccount.name.toLowerCase().includes(q)) ||
        (r.targetChartAccount && r.targetChartAccount.name.toLowerCase().includes(q))
    );
  }, [rulesByScope, activeScopeTab, searchTerm]);

  const RULES_PER_PAGE = 20;
  const totalPages = Math.max(1, Math.ceil(filteredRules.length / RULES_PER_PAGE));
  const safePage = Math.min(currentPage, totalPages);
  const paginatedRules = useMemo(() => {
    const start = (safePage - 1) * RULES_PER_PAGE;
    return filteredRules.slice(start, start + RULES_PER_PAGE);
  }, [filteredRules, safePage]);

  const splitTotalPct = useMemo(
    () => splits.reduce((sum, s) => sum + (Number(s.percentage) || 0), 0),
    [splits]
  );

  const resetForm = (scope: RuleScope) => {
    setEditingRule(null);
    setRuleScope(scope);
    setName("");
    setPriority((rulesByScope[scope]?.length || 0) + 1);
    setMatchLogic("AND");
    setConditions([{ ...DEFAULT_CONDITION_BY_SCOPE[scope] }]);
    setContinueMatching(false);
    setTargetChartAccountId("");
    setNormalizedAccountName("");
    setInvertCsvSign(false);
    setTargetRecordType("BOTH");
    setTxActionMode("CATEGORY");
    setCategoryAccountId("");
    setRenamedVendor("");
    setVendorId("");
    setTransferAccountId("");
    setSplits([]);
    setVendorFilter("");
    setNormalizedItemName("");
    setMarkLinePersonal(false);
    setMarkLineTaxExempt(false);
    setAutoConfirm(false);
    setExclusionReason("PERSONAL");
    setNotes("");
    setApplyImmediately(true);
    setShowMoreOptions(false);
    setPreview(null);
  };

  const handleStartNew = (scope: RuleScope = activeScopeTab) => {
    setActiveScopeTab(scope);
    resetForm(scope);
    setIsEditing(true);
  };

  const handleEdit = (rule: BankRule) => {
    const scope = getRuleScope(rule);
    setActiveScopeTab(scope);
    setEditingRule(rule);
    setRuleScope(scope);
    setName(rule.name);
    setPriority(rule.priority);
    setMatchLogic(rule.matchLogic === "OR" ? "OR" : "AND");
    setConditions(parseConditions(rule));
    setContinueMatching(Boolean(rule.continueMatching));

    // Tier 1
    setTargetChartAccountId(rule.targetChartAccountId ? String(rule.targetChartAccountId) : "");
    setNormalizedAccountName(rule.normalizedAccountName || "");
    setInvertCsvSign(Boolean(rule.invertCsvSign));

    // Tier 2
    setTargetRecordType(rule.targetRecordType || "BOTH");
    const parsedSplits = parseSplits(rule);
    setSplits(parsedSplits);
    if (rule.autoExclude) {
      setTxActionMode("EXCLUDE");
    } else if (parsedSplits.length > 0) {
      setTxActionMode("SPLIT");
    } else if (rule.isTransfer) {
      setTxActionMode("TRANSFER");
    } else if (rule.markPersonalDraw) {
      setTxActionMode("PERSONAL_DRAW");
    } else if (rule.continueMatching && !rule.categoryAccountId && rule.renamedVendor) {
      setTxActionMode("NORMALIZE_ONLY");
    } else {
      setTxActionMode("CATEGORY");
    }
    setCategoryAccountId(rule.categoryAccountId ? String(rule.categoryAccountId) : "");
    setRenamedVendor(rule.renamedVendor || "");
    setVendorId(rule.vendorId ? String(rule.vendorId) : "");
    setTransferAccountId(rule.transferAccountId ? String(rule.transferAccountId) : "");

    // Tier 3
    setVendorFilter(rule.vendorFilter || "");
    setNormalizedItemName(rule.normalizedItemName || "");
    setMarkLinePersonal(Boolean(rule.markLinePersonal));
    setMarkLineTaxExempt(Boolean(rule.markLineTaxExempt));

    setAutoConfirm(Boolean(rule.autoConfirm));
    setExclusionReason(rule.exclusionReason || "PERSONAL");
    setNotes(rule.notes || "");
    setApplyImmediately(true);

    const hasAdvancedValues = Boolean(
      (rule.notes && rule.notes.trim() !== "") ||
        rule.vendorId ||
        (rule.targetRecordType && rule.targetRecordType !== "BOTH") ||
        rule.autoConfirm ||
        rule.continueMatching ||
        rule.priority > 1
    );
    setShowMoreOptions(hasAdvancedValues);
    setIsEditing(true);
  };

  const handleAdoptSuggestion = (sug: RuleSuggestion) => {
    resetForm("TRANSACTION_EXPENSE");
    setActiveScopeTab("TRANSACTION_EXPENSE");
    setName(sug.suggestedName);
    setConditions([{ field: "description", operator: "contains", value: sug.payeeKeyword }]);
    setCategoryAccountId(String(sug.categoryAccountId));
    setTxActionMode("CATEGORY");
    setAutoConfirm(false);
    setIsEditing(true);
  };

  const handleAdoptBankFeedSuggestion = (sug: BankFeedRuleSuggestion) => {
    resetForm("BANK_FEED");
    setActiveScopeTab("BANK_FEED");
    setName(sug.suggestedName);
    setConditions([{ field: "ofx_account_id", operator: "equals", value: sug.accountId }]);
    if (sug.targetChartAccountId) {
      setTargetChartAccountId(String(sug.targetChartAccountId));
    }
    if (sug.currentAccountName) {
      setNormalizedAccountName(sug.currentAccountName);
    }
    setIsEditing(true);
  };

  const handleAdoptLineItemSuggestion = (sug: LineItemRuleSuggestion) => {
    resetForm("EXPENSE_LINE_ITEM");
    setActiveScopeTab("EXPENSE_LINE_ITEM");
    setName(sug.suggestedName);
    setConditions([{ field: "item_description", operator: "contains", value: sug.itemKeyword }]);
    setVendorFilter(sug.vendor || "");
    setCategoryAccountId(String(sug.categoryAccountId));
    setIsEditing(true);
  };

  const handleAddCondition = () => {
    setConditions((prev) => [...prev, { ...DEFAULT_CONDITION_BY_SCOPE[ruleScope] }]);
  };

  const handleRemoveCondition = (idx: number) => {
    if (conditions.length <= 1) return;
    setConditions((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleConditionChange = (idx: number, key: keyof RuleCondition, val: string) => {
    setConditions((prev) =>
      prev.map((cond, i) => {
        if (i !== idx) return cond;
        const next = { ...cond, [key]: val };
        if (key === "field") {
          if (val === "amount") {
            next.operator = "equals_amount";
          } else if (val === "direction" || val === "chart_account_id" || val === "is_unknown_item") {
            next.operator = "equals";
            if (val === "is_unknown_item" && !next.value) {
              next.value = "true";
            }
          } else if (
            cond.field === "amount" ||
            cond.field === "direction" ||
            cond.field === "chart_account_id" ||
            cond.field === "is_unknown_item"
          ) {
            next.operator = "contains";
            next.value = "";
          }
        }
        return next;
      })
    );
  };

  const handleAddSplit = () => {
    const remaining = Math.max(0, 100 - splitTotalPct);
    const defaultAccount = postableAccounts.find((a) => a.type === "EXPENSE")?.id || 0;
    setSplits((prev) => [
      ...prev,
      { chartAccountId: defaultAccount, percentage: remaining || 50, description: "", isPersonal: false },
    ]);
  };

  const handleUpdateSplit = (idx: number, patch: Partial<RuleSplitSpec>) => {
    setSplits((prev) => prev.map((s, i) => (i === idx ? { ...s, ...patch } : s)));
  };

  const handleRemoveSplit = (idx: number) => {
    setSplits((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleSelectTreatment = (mode: TxActionMode) => {
    setTxActionMode(mode);
    if (mode === "NORMALIZE_ONLY") {
      setContinueMatching(true);
    }
    if (mode === "SPLIT" && splits.length === 0) {
      handleAddSplit();
    }
  };

  const handleSave = async () => {
    if (!name.trim()) {
      await alert({
        title: "Rule Name Required",
        message: "Give this rule a short name so you can recognize it later.",
      });
      return;
    }

    const validConditions = conditions.filter((c) => c.value.trim() !== "");
    if (validConditions.length === 0) {
      await alert({
        title: "Condition Required",
        message: "Tell the rule what text, amount, or account to look for.",
      });
      return;
    }

    if (ruleScope === "BANK_FEED") {
      if (!targetChartAccountId && !normalizedAccountName.trim() && !invertCsvSign) {
        await alert({
          title: "Action Required",
          message: "Pick an account, enter a display name, or turn on Flip amount signs.",
        });
        return;
      }
    } else if (ruleScope === "TRANSACTION_EXPENSE") {
      if (txActionMode === "SPLIT") {
        if (splits.length === 0) {
          await alert({
            title: "Splits Required",
            message: "Add at least one split line.",
          });
          return;
        }
        if (Math.abs(splitTotalPct - 100) > 0.01) {
          await alert({
            title: "Invalid Split Total",
            message: `Split percentages must add up to 100% (currently ${splitTotalPct.toFixed(1)}%).`,
          });
          return;
        }
        if (splits.some((s) => !s.chartAccountId)) {
          await alert({
            title: "Split Account Required",
            message: "Choose an account for each split row.",
          });
          return;
        }
      } else if (txActionMode === "TRANSFER" && !transferAccountId) {
        await alert({
          title: "Transfer Account Required",
          message: "Pick the other account this money moved to or from.",
        });
        return;
      } else if (txActionMode === "CATEGORY") {
        const hasAction = Boolean(categoryAccountId || renamedVendor.trim() || vendorId || autoConfirm);
        if (!hasAction) {
          await alert({
            title: "Action Required",
            message: "Pick a category, or enter a name to rename to.",
          });
          return;
        }
      } else if (txActionMode === "NORMALIZE_ONLY" && !renamedVendor.trim() && !vendorId) {
        await alert({
          title: "Action Required",
          message: "Enter a clean name under Rename to.",
        });
        return;
      }
    } else if (ruleScope === "EXPENSE_LINE_ITEM") {
      const hasLineAction = Boolean(
        normalizedItemName.trim() || categoryAccountId || markLinePersonal || markLineTaxExempt
      );
      if (!hasLineAction) {
        await alert({
          title: "Action Required",
          message: "Enter a new item name, pick a category, or check Personal / Not taxable.",
        });
        return;
      }
    }

    setSaving(true);
    try {
      const parsedPriority = Number(priority) || 1;
      const isNormalizeOnly =
        ruleScope === "TRANSACTION_EXPENSE" && txActionMode === "NORMALIZE_ONLY";
      const isSplit = ruleScope === "TRANSACTION_EXPENSE" && txActionMode === "SPLIT";
      const isTransferMode = ruleScope === "TRANSACTION_EXPENSE" && txActionMode === "TRANSFER";
      const isPersonalDrawMode =
        ruleScope === "TRANSACTION_EXPENSE" && txActionMode === "PERSONAL_DRAW";
      const isExcludeMode = ruleScope === "TRANSACTION_EXPENSE" && txActionMode === "EXCLUDE";

      const basePayload: CreateBankRulePayload = {
        name: name.trim(),
        priority: parsedPriority,
        active: editingRule ? editingRule.active : true,
        ruleScope,
        continueMatching: isNormalizeOnly ? true : continueMatching,
        matchLogic,
        conditions: validConditions,
        notes: notes.trim(),
        applyImmediately,
      };

      if (ruleScope === "BANK_FEED") {
        basePayload.targetChartAccountId = targetChartAccountId
          ? Number(targetChartAccountId)
          : null;
        basePayload.normalizedAccountName = normalizedAccountName.trim();
        basePayload.invertCsvSign = invertCsvSign;
      } else if (ruleScope === "TRANSACTION_EXPENSE") {
        basePayload.targetRecordType = targetRecordType;
        basePayload.renamedVendor = renamedVendor.trim();
        basePayload.vendorId = vendorId ? Number(vendorId) : null;
        basePayload.categoryAccountId =
          txActionMode === "CATEGORY" && categoryAccountId && !isExcludeMode
            ? Number(categoryAccountId)
            : null;
        basePayload.isTransfer = isTransferMode;
        basePayload.transferAccountId =
          isTransferMode && transferAccountId ? Number(transferAccountId) : null;
        basePayload.splits = isSplit ? splits : [];
        basePayload.markPersonalDraw = isPersonalDrawMode;
        basePayload.autoConfirm = autoConfirm && !isExcludeMode;
        basePayload.autoExclude = isExcludeMode;
        basePayload.exclusionReason = isExcludeMode ? exclusionReason : "";
      } else if (ruleScope === "EXPENSE_LINE_ITEM") {
        basePayload.vendorFilter = vendorFilter.trim();
        basePayload.normalizedItemName = normalizedItemName.trim();
        basePayload.categoryAccountId = categoryAccountId ? Number(categoryAccountId) : null;
        basePayload.markLinePersonal = markLinePersonal;
        basePayload.markLineTaxExempt = markLineTaxExempt;
      }

      let savedResult: { rule: BankRule; appliedCount: number };
      if (editingRule) {
        const updatePayload: UpdateBankRulePayload = {
          ...basePayload,
          clearCategory:
            (ruleScope === "TRANSACTION_EXPENSE" || ruleScope === "EXPENSE_LINE_ITEM") &&
            (!categoryAccountId ||
              isExcludeMode ||
              isNormalizeOnly ||
              isSplit ||
              isTransferMode ||
              isPersonalDrawMode) &&
            Boolean(editingRule.categoryAccountId),
          clearTargetAccount:
            ruleScope === "BANK_FEED" &&
            !targetChartAccountId &&
            Boolean(editingRule.targetChartAccountId),
          clearTransferAccount:
            ruleScope === "TRANSACTION_EXPENSE" &&
            (!isTransferMode || !transferAccountId) &&
            Boolean(editingRule.transferAccountId),
          clearVendor:
            ruleScope === "TRANSACTION_EXPENSE" && !vendorId && Boolean(editingRule.vendorId),
        };
        savedResult = await updateBankRule(editingRule.id, updatePayload);
      } else {
        savedResult = await createBankRule(basePayload);
      }

      await loadData(false);
      setActiveScopeTab(ruleScope);
      setIsEditing(false);
      setEditingRule(null);

      if (savedResult.appliedCount > 0) {
        setStatusMessage(
          `Saved “${savedResult.rule.name}” and updated ${savedResult.appliedCount} matching item(s).`
        );
        onRulesApplied?.();
      } else {
        setStatusMessage(`Saved “${savedResult.rule.name}”.`);
      }
    } catch (e: unknown) {
      await alert({
        title: "Error Saving Rule",
        message: e instanceof Error ? e.message : "Failed to save rule",
      });
    } finally {
      setSaving(false);
    }
  };

  const handleToggleActive = async (rule: BankRule) => {
    const nextActive = !rule.active;
    try {
      await updateBankRule(rule.id, { active: nextActive });
      setRules((prev) =>
        prev.map((r) => (r.id === rule.id ? { ...r, active: nextActive } : r))
      );
    } catch (e: unknown) {
      await alert({
        title: "Update Failed",
        message: e instanceof Error ? e.message : "Failed to toggle rule",
      });
    }
  };

  const handleDelete = async (rule: BankRule) => {
    const ok = await confirm({
      title: `Delete “${rule.name}”?`,
      message:
        "Items already categorized stay as they are. New uploads won't match this rule anymore.",
      confirmText: "Delete",
      cancelText: "Cancel",
      variant: "danger",
    });
    if (!ok) return;
    try {
      await deleteBankRule(rule.id);
      if (editingRule?.id === rule.id) {
        setIsEditing(false);
        setEditingRule(null);
      }
      await loadData(false);
    } catch (e: unknown) {
      await alert({
        title: "Delete Failed",
        message: e instanceof Error ? e.message : "Failed to delete rule",
      });
    }
  };

  const handleReorderMove = async (fromIdx: number, toIdx: number) => {
    const list = rulesByScope[activeScopeTab] || [];
    if (
      fromIdx === toIdx ||
      fromIdx < 0 ||
      fromIdx >= list.length ||
      toIdx < 0 ||
      toIdx >= list.length
    ) {
      return;
    }

    const reorderedScope = [...list];
    const [moved] = reorderedScope.splice(fromIdx, 1);
    reorderedScope.splice(toIdx, 0, moved);

    const reorderedAllIds = [
      ...(activeScopeTab === "BANK_FEED" ? reorderedScope : rulesByScope.BANK_FEED),
      ...(activeScopeTab === "TRANSACTION_EXPENSE"
        ? reorderedScope
        : rulesByScope.TRANSACTION_EXPENSE),
      ...(activeScopeTab === "EXPENSE_LINE_ITEM"
        ? reorderedScope
        : rulesByScope.EXPENSE_LINE_ITEM),
    ].map((r) => r.id);

    const scopeOrderMap = new Map<number, number>();
    reorderedScope.forEach((r, i) => scopeOrderMap.set(r.id, i + 1));

    setRules((prev) =>
      prev.map((r) => {
        const nextP = scopeOrderMap.get(r.id);
        return nextP !== undefined ? { ...r, priority: nextP } : r;
      })
    );

    try {
      await reorderBankRules(reorderedAllIds);
      await loadData(false);
    } catch (e: unknown) {
      await alert({
        title: "Reorder Failed",
        message: e instanceof Error ? e.message : "Failed to reorder rules",
      });
      await loadData(false);
    }
  };

  const handleMove = async (idx: number, direction: -1 | 1) => {
    await handleReorderMove(idx, idx + direction);
  };

  const handleApplyAll = async () => {
    setApplyingAll(true);
    try {
      const res = overwriteExistingOnApply
        ? await applyAllBankRules({ overwriteExisting: true })
        : await applyAllBankRules();
      const parts: string[] = [];
      if (res.statementsUpdated) parts.push(`${res.statementsUpdated} bank file(s)`);
      if (res.transactionsUpdated) parts.push(`${res.transactionsUpdated} transaction(s)`);
      if (res.expensesUpdated) parts.push(`${res.expensesUpdated} expense(s)`);
      if (res.lineItemsUpdated) parts.push(`${res.lineItemsUpdated} line item(s)`);
      const detail = parts.length > 0 ? ` (${parts.join(", ")})` : "";
      const message =
        parts.length > 0
          ? `${res.message}${detail}`
          : res.appliedCount > 0 && (!res.message || res.message === "Applied")
          ? `Applied rules to ${res.appliedCount} open transactions.`
          : res.message;
      setStatusMessage(message);
      await loadData(false);
      onRulesApplied?.();
    } catch (e: unknown) {
      await alert({
        title: "Apply Rules Failed",
        message: e instanceof Error ? e.message : "Failed to run rules",
      });
    } finally {
      setApplyingAll(false);
    }
  };

  const renderAccountOptGroups = (placeholder = "Select an account...") => (
    <>
      <option value="">{placeholder}</option>
      {groupedAccounts.map((grp) => (
        <optgroup key={grp.group} label={grp.group}>
          {grp.items.map((a) => (
            <option key={a.id} value={String(a.id)}>
              {a.code} — {a.name} ({grp.group.toLowerCase()})
            </option>
          ))}
        </optgroup>
      ))}
    </>
  );

  const renderBankAndCardOptions = (placeholder = "Select a bank or card account...") => (
    <>
      <option value="">{placeholder}</option>
      {bankAndCardAccounts.map((a) => (
        <option key={a.id} value={String(a.id)}>
          {a.code} — {a.name} ({a.type.toLowerCase()})
        </option>
      ))}
    </>
  );

  const activeScopeMeta = SCOPE_TABS.find((t) => t.scope === activeScopeTab) || SCOPE_TABS[1];
  const editorScopeMeta = SCOPE_TABS.find((t) => t.scope === ruleScope) || SCOPE_TABS[1];
  const activeRuleCount = rules.filter((r) => r.active).length;

  const activeTabSuggestionsCount =
    activeScopeTab === "BANK_FEED"
      ? bankFeedSuggestions.length
      : activeScopeTab === "EXPENSE_LINE_ITEM"
      ? lineItemSuggestions.length
      : suggestions.length;

  return (
    <div className="space-y-4 text-xs">
      {/* 1. Rule-type tabs */}
      <div className="space-y-2">
        <div role="tablist" aria-label="Rule types" className="flex flex-wrap items-center gap-1.5">
          {SCOPE_TABS.map((tab) => {
            const isActive = activeScopeTab === tab.scope;
            const count = rulesByScope[tab.scope]?.length || 0;
            return (
              <button
                key={tab.scope}
                type="button"
                role="tab"
                aria-selected={isActive}
                onClick={() => {
                  setActiveScopeTab(tab.scope);
                  setSearchTerm("");
                  setCurrentPage(1);
                  setIsEditing(false);
                  setEditingRule(null);
                }}
                className={`px-3.5 py-1.5 rounded-lg text-xs border transition-colors cursor-pointer ${
                  isActive
                    ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                    : "text-zinc-300 hover:text-white hover:bg-white/[0.04] border-transparent font-medium"
                }`}
              >
                {tab.shortLabel} ({count})
              </button>
            );
          })}
        </div>
        <p className="text-xs text-zinc-400">{activeScopeMeta.description}</p>
      </div>

      {/* Run rules on existing items (top section) */}
      <div className="border-y border-white/[0.08] py-3.5">
        <div className="grid grid-cols-1 md:grid-cols-12 gap-4 items-center">
          <div className="md:col-span-5 space-y-0.5">
            <h3 className="text-xs font-semibold text-white">Run rules on existing items</h3>
            <p className="text-[11px] text-zinc-400 leading-relaxed">
              New uploads are checked automatically. Run this after adding or changing rules to
              update items already in your books.
            </p>
          </div>
          <div className="md:col-span-7 flex flex-wrap items-center gap-3 md:justify-end">
            <label className="flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
              <input
                type="checkbox"
                checked={overwriteExistingOnApply}
                onChange={(e) => setOverwriteExistingOnApply(e.target.checked)}
                className="rounded border-white/20 bg-zinc-950 text-emerald-500"
              />
              <span>Also replace categories that are already set</span>
            </label>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={handleApplyAll}
              disabled={applyingAll || activeRuleCount === 0}
              isLoading={applyingAll}
            >
              {applyingAll ? "Running…" : "Run All Rules"}
            </Button>
          </div>
        </div>
      </div>

      {/* 2. Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="relative flex-1 min-w-[200px] max-w-md">
          <svg
            className="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-2 pointer-events-none"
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
          <input
            type="text"
            value={searchTerm}
            onChange={(e) => {
              setSearchTerm(e.target.value);
              setCurrentPage(1);
            }}
            aria-label="Search bank rules"
            placeholder="Search rules..."
            className="w-full bg-zinc-950 border border-zinc-800 rounded-lg pl-8 pr-7 py-1.5 text-xs text-white placeholder-zinc-500 focus:outline-none focus:border-emerald-500 transition-colors"
          />
          {searchTerm && (
            <button
              type="button"
              onClick={() => {
                setSearchTerm("");
                setCurrentPage(1);
              }}
              aria-label="Clear rule search"
              className="text-zinc-500 hover:text-white absolute right-2.5 top-1.5 text-xs p-0.5 cursor-pointer"
            >
              ✕
            </button>
          )}
        </div>
        <Button type="button" variant="primary" size="sm" onClick={() => handleStartNew(activeScopeTab)}>
          <svg
            className="w-3.5 h-3.5"
            aria-hidden="true"
            fill="none"
            stroke="currentColor"
            viewBox="0 0 24 24"
          >
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M12 4v16m8-8H4" />
          </svg>
          New Rule
        </Button>
      </div>

      {/* 3. Status message */}
      {statusMessage && (
        <div
          role="status"
          className="px-3 py-2 rounded-lg bg-white/[0.03] border border-white/10 text-zinc-200 text-xs flex items-center justify-between gap-2"
        >
          <span className="flex items-center gap-2">
            <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 shrink-0" />
            <span>{statusMessage}</span>
          </span>
          <button
            type="button"
            onClick={() => setStatusMessage(null)}
            aria-label="Dismiss rule status"
            className="text-zinc-400 hover:text-white px-1.5 py-0.5 cursor-pointer"
          >
            ✕
          </button>
        </div>
      )}

      {/* 4. Main area: list + sticky editor */}
      <div className="flex flex-col lg:flex-row lg:items-start gap-5">
        {/* Left column */}
        <div className="flex-1 min-w-0 space-y-4">
          {/* Suggestions (hidden while editing) */}
          {!isEditing && activeTabSuggestionsCount > 0 && (
            <div className="rounded-xl border border-white/10 bg-white/[0.02] p-3 space-y-2.5">
              <div>
                <h4 className="text-xs font-semibold text-zinc-100">Suggested rules</h4>
                <p className="text-[11px] text-zinc-400 mt-0.5">
                  {activeScopeTab === "BANK_FEED"
                    ? "Based on bank files you've uploaded."
                    : "Based on how you've categorized past items."}
                </p>
              </div>
              <div className="divide-y divide-white/[0.06]">
                {activeScopeTab === "BANK_FEED" &&
                  bankFeedSuggestions.slice(0, 3).map((sug, idx) => (
                    <div
                      key={`${sug.accountId}-${idx}`}
                      className="py-2 first:pt-0 last:pb-0 flex items-center justify-between gap-3"
                    >
                      <div className="min-w-0">
                        <p className="text-xs font-semibold text-zinc-100 truncate">
                          {sug.suggestedName}
                        </p>
                        <p className="text-[11px] text-zinc-400 truncate">
                          Account {sug.accountId}
                          {sug.accountSubType ? ` · ${sug.accountSubType}` : ""}
                        </p>
                      </div>
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        aria-label={`Use suggestion ${sug.suggestedName}`}
                        onClick={() => handleAdoptBankFeedSuggestion(sug)}
                      >
                        Use
                      </Button>
                    </div>
                  ))}

                {activeScopeTab === "TRANSACTION_EXPENSE" &&
                  suggestions.slice(0, 3).map((sug, idx) => (
                    <div
                      key={`${sug.payeeKeyword}-${idx}`}
                      className="py-2 first:pt-0 last:pb-0 flex items-center justify-between gap-3"
                    >
                      <div className="min-w-0">
                        <p className="text-xs font-semibold text-zinc-100 truncate">
                          {sug.suggestedName}
                        </p>
                        <p className="text-[11px] text-zinc-400 truncate">
                          Contains “{sug.payeeKeyword}” → {sug.categoryCode} {sug.categoryName}
                        </p>
                      </div>
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        aria-label={`Use suggestion ${sug.suggestedName}`}
                        onClick={() => handleAdoptSuggestion(sug)}
                      >
                        Use
                      </Button>
                    </div>
                  ))}

                {activeScopeTab === "EXPENSE_LINE_ITEM" &&
                  lineItemSuggestions.slice(0, 3).map((sug, idx) => (
                    <div
                      key={`${sug.itemKeyword}-${idx}`}
                      className="py-2 first:pt-0 last:pb-0 flex items-center justify-between gap-3"
                    >
                      <div className="min-w-0">
                        <p className="text-xs font-semibold text-zinc-100 truncate">
                          {sug.suggestedName}
                        </p>
                        <p className="text-[11px] text-zinc-400 truncate">
                          Item contains “{sug.itemKeyword}” → {sug.categoryCode} {sug.categoryName}
                        </p>
                      </div>
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        aria-label={`Use suggestion ${sug.suggestedName}`}
                        onClick={() => handleAdoptLineItemSuggestion(sug)}
                      >
                        Use
                      </Button>
                    </div>
                  ))}
              </div>
            </div>
          )}

          {/* Rules List */}
          {loading ? (
            <div className="text-center py-10 text-zinc-400 text-xs">Loading rules...</div>
          ) : (rulesByScope[activeScopeTab]?.length || 0) === 0 ? (
            <div className="py-10 px-4 text-center rounded-xl border border-dashed border-zinc-800 bg-white/[0.02] space-y-2.5">
              <p className="text-xs font-semibold text-zinc-200">No rules yet</p>
              <p className="text-xs text-zinc-400 max-w-md mx-auto">{activeScopeMeta.emptyHint}</p>
              <div>
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => handleStartNew(activeScopeTab)}
                >
                  New Rule
                </Button>
              </div>
            </div>
          ) : filteredRules.length === 0 ? (
            <div className="py-8 px-4 text-center rounded-xl border border-dashed border-zinc-800 bg-white/[0.02] space-y-2.5">
              <p className="text-xs text-zinc-300">No rules match “{searchTerm}”.</p>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                onClick={() => setSearchTerm("")}
              >
                Clear Search
              </Button>
            </div>
          ) : (
            <div className="space-y-2">
              {filteredRules.length > RULES_PER_PAGE && (
                <div className="flex items-center justify-between text-[11px] text-zinc-400">
                  <span>
                    Showing {(safePage - 1) * RULES_PER_PAGE + 1}–
                    {Math.min(safePage * RULES_PER_PAGE, filteredRules.length)} of{" "}
                    {filteredRules.length} rules
                  </span>
                </div>
              )}
              <div className="space-y-1.5">
                {paginatedRules.map((rule, idx) => {
                  const globalIdx = (safePage - 1) * RULES_PER_PAGE + idx;
                  const isSelectedForEdit = editingRule?.id === rule.id;
                  const isDragging = draggedRuleId === rule.id;
                  const isDragOver = dragOverRuleId === rule.id && draggedRuleId !== rule.id;
                  const summary = describeRule(rule, accounts);
                  return (
                    <div
                      key={rule.id}
                      draggable={!searchTerm}
                      onDragStart={(e) => {
                        if (searchTerm) return;
                        setDraggedRuleId(rule.id);
                        e.dataTransfer.effectAllowed = "move";
                        e.dataTransfer.setData("text/plain", String(rule.id));
                      }}
                      onDragOver={(e) => {
                        if (searchTerm || draggedRuleId === null) return;
                        e.preventDefault();
                        e.dataTransfer.dropEffect = "move";
                        if (dragOverRuleId !== rule.id) {
                          setDragOverRuleId(rule.id);
                        }
                      }}
                      onDragLeave={() => {
                        if (dragOverRuleId === rule.id) {
                          setDragOverRuleId(null);
                        }
                      }}
                      onDrop={(e) => {
                        e.preventDefault();
                        const scopeList = rulesByScope[activeScopeTab] || [];
                        const sourceId = draggedRuleId ?? Number(e.dataTransfer.getData("text/plain"));
                        const fromIdx = scopeList.findIndex((r) => r.id === sourceId);
                        const toIdx = scopeList.findIndex((r) => r.id === rule.id);
                        setDraggedRuleId(null);
                        setDragOverRuleId(null);
                        if (fromIdx >= 0 && toIdx >= 0 && fromIdx !== toIdx) {
                          void handleReorderMove(fromIdx, toIdx);
                        }
                      }}
                      onDragEnd={() => {
                        setDraggedRuleId(null);
                        setDragOverRuleId(null);
                      }}
                      className={`flex items-center justify-between gap-3 p-2.5 rounded-lg border transition-colors ${
                        !rule.active ? "opacity-60" : ""
                      } ${isDragging ? "opacity-40" : ""} ${
                        !searchTerm ? "cursor-grab active:cursor-grabbing" : ""
                      } ${
                        isDragOver
                          ? "border-emerald-500 bg-emerald-500/[0.10]"
                          : isSelectedForEdit
                          ? "bg-emerald-500/[0.07] border-emerald-500/50"
                          : "bg-zinc-950 border-zinc-800/50 hover:border-zinc-700"
                      }`}
                    >
                      <div className="flex items-center gap-2.5 min-w-0 flex-1">
                        {!searchTerm && (
                          <div className="flex items-center gap-1 shrink-0">
                            <span
                              className="text-zinc-600 hover:text-zinc-400 select-none"
                              title="Drag to reorder"
                              aria-hidden="true"
                            >
                              <svg className="w-3 h-3" fill="currentColor" viewBox="0 0 16 16">
                                <circle cx="5" cy="3.5" r="1.2" />
                                <circle cx="11" cy="3.5" r="1.2" />
                                <circle cx="5" cy="8" r="1.2" />
                                <circle cx="11" cy="8" r="1.2" />
                                <circle cx="5" cy="12.5" r="1.2" />
                                <circle cx="11" cy="12.5" r="1.2" />
                              </svg>
                            </span>
                            <div className="flex flex-col gap-0.5 shrink-0">
                            <button
                              type="button"
                              disabled={globalIdx === 0}
                              onClick={() => handleMove(globalIdx, -1)}
                              aria-label={`Move rule ${rule.name} up`}
                              className="p-0.5 text-zinc-500 hover:text-white disabled:opacity-20 cursor-pointer"
                              title="Move up"
                            >
                            <svg
                              className="w-3 h-3"
                              aria-hidden="true"
                              fill="none"
                              stroke="currentColor"
                              viewBox="0 0 24 24"
                            >
                              <path
                                strokeLinecap="round"
                                strokeLinejoin="round"
                                strokeWidth="2"
                                d="M5 15l7-7 7 7"
                              />
                            </svg>
                          </button>
                          <button
                            type="button"
                            disabled={globalIdx === filteredRules.length - 1}
                            onClick={() => handleMove(globalIdx, 1)}
                            aria-label={`Move rule ${rule.name} down`}
                            className="p-0.5 text-zinc-500 hover:text-white disabled:opacity-20 cursor-pointer"
                            title="Move down"
                          >
                            <svg
                              className="w-3 h-3"
                              aria-hidden="true"
                              fill="none"
                              stroke="currentColor"
                              viewBox="0 0 24 24"
                            >
                              <path
                                strokeLinecap="round"
                                strokeLinejoin="round"
                                strokeWidth="2"
                                d="M19 9l-7 7-7-7"
                              />
                            </svg>
                          </button>
                          </div>
                        </div>
                      )}

                      <div className="min-w-0 flex-1 space-y-0.5">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="text-[11px] font-mono text-zinc-500">
                            #{rule.priority}
                          </span>
                          <span className="text-xs font-semibold text-zinc-100 truncate">
                            {rule.name}
                          </span>
                          {!rule.active && (
                            <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-zinc-800 text-zinc-400 border border-zinc-700">
                              Paused
                            </span>
                          )}
                          {rule.isDefault && (
                            <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-zinc-800 text-zinc-400 border border-zinc-700">
                              Starter
                            </span>
                          )}
                        </div>
                        <p className="text-[11px] text-zinc-400 truncate" title={summary}>
                          {summary}
                        </p>
                      </div>
                    </div>

                    <div className="flex items-center gap-2 shrink-0">
                      <span className="text-[10px] text-zinc-500 font-mono">
                        Used {rule.applyCount}×
                      </span>
                      <button
                        type="button"
                        onClick={() => handleToggleActive(rule)}
                        role="switch"
                        aria-checked={rule.active}
                        aria-label={
                          rule.active ? `Pause rule ${rule.name}` : `Activate rule ${rule.name}`
                        }
                        title={rule.active ? "Pause rule" : "Turn rule on"}
                        className={`w-8 h-4.5 rounded-full transition-colors p-0.5 flex items-center cursor-pointer ${
                          rule.active ? "bg-emerald-500 justify-end" : "bg-zinc-700 justify-start"
                        }`}
                      >
                        <span className="w-3.5 h-3.5 rounded-full bg-white shadow" />
                      </button>
                      <button
                        type="button"
                        onClick={() => handleEdit(rule)}
                        aria-label={`Edit rule ${rule.name}`}
                        className="text-zinc-400 hover:text-white p-1.5 rounded-lg transition-colors cursor-pointer"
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
                      <button
                        type="button"
                        onClick={() => handleDelete(rule)}
                        aria-label={`Delete rule ${rule.name}`}
                        className="text-zinc-400 hover:text-red-400 p-1.5 rounded-lg transition-colors cursor-pointer"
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
                    </div>
                  </div>
                );
              })}
              </div>
              <Pagination
                currentPage={safePage}
                totalPages={totalPages}
                onPageChange={setCurrentPage}
              />
            </div>
          )}
        </div>

        {/* Right column: sticky editor */}
        {isEditing && (
          <div className="w-full lg:w-[420px] shrink-0 lg:sticky lg:top-4 lg:self-start lg:max-h-[calc(100dvh-8.5rem)] flex flex-col">
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void handleSave();
              }}
              className="rounded-xl border border-white/10 bg-[#0a0c10] p-4 flex flex-col max-h-full overflow-hidden shadow-xl"
            >
              {/* Editor Header */}
              <div className="flex items-start justify-between pb-3 mb-3 border-b border-white/[0.08] shrink-0">
                <div>
                  <h3 className="text-sm font-semibold text-white">
                    {editingRule ? "Edit Rule" : "New Rule"}
                  </h3>
                  <p className="text-[11px] text-zinc-400 mt-0.5">{editorScopeMeta.shortLabel}</p>
                </div>
                <button
                  type="button"
                  aria-label="Close rule editor"
                  onClick={() => {
                    setIsEditing(false);
                    setEditingRule(null);
                  }}
                  className="text-zinc-400 hover:text-white p-1 rounded-md hover:bg-white/5 cursor-pointer"
                >
                  ✕
                </button>
              </div>

              {/* Scrollable Editor Body */}
              <div className="space-y-5 overflow-y-auto pr-1 custom-scrollbar flex-1 min-h-0">
                {/* Step 1: Name */}
                <div className="space-y-1.5">
                  <div className="flex items-center gap-2">
                    <span className="w-4 h-4 rounded-full bg-white/10 text-[10px] font-semibold text-zinc-200 flex items-center justify-center shrink-0">
                      1
                    </span>
                    <label htmlFor="rule-name" className={`${labelCls} mb-0`}>
                      Rule name
                    </label>
                  </div>
                  <input
                    id="rule-name"
                    type="text"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder={
                      ruleScope === "BANK_FEED"
                        ? "e.g. SeaComm checking"
                        : ruleScope === "EXPENSE_LINE_ITEM"
                        ? "e.g. Printer paper"
                        : "e.g. Walmart"
                    }
                    className={inputCls}
                  />
                </div>

                {/* Step 2: When... */}
                <div className="space-y-2.5 border-t border-white/[0.08] pt-4">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="w-4 h-4 rounded-full bg-white/10 text-[10px] font-semibold text-zinc-200 flex items-center justify-center shrink-0">
                        2
                      </span>
                      <span className={`${labelCls} mb-0`}>When…</span>
                    </div>
                    <p className={helpCls}>
                      Pick what to look for. All conditions must match unless you choose otherwise.
                    </p>
                  </div>

                  {ruleScope === "EXPENSE_LINE_ITEM" && (
                    <div>
                      <label htmlFor="rule-vendor-filter" className={labelCls}>
                        Only for receipts from (optional)
                      </label>
                      <input
                        id="rule-vendor-filter"
                        type="text"
                        value={vendorFilter}
                        onChange={(e) => setVendorFilter(e.target.value)}
                        placeholder="e.g. Walmart"
                        className={inputCls}
                      />
                    </div>
                  )}

                  <div className="space-y-2">
                    {conditions.map((cond, idx) => {
                      const ops = getOperatorOptionsForField(cond.field);
                      const fieldKeys = FIELD_KEYS_BY_SCOPE[ruleScope];
                      return (
                        <div
                          key={idx}
                          className="rounded-lg border border-zinc-800/70 bg-zinc-950 p-2 space-y-1.5"
                        >
                          <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5">
                            <Select
                              aria-label={`Condition ${idx + 1} field`}
                              value={cond.field}
                              onChange={(e) =>
                                handleConditionChange(idx, "field", e.target.value)
                              }
                            >
                              {fieldKeys.map((fk) => (
                                <option key={fk} value={fk}>
                                  {FIELD_LABELS[fk] || fk}
                                </option>
                              ))}
                            </Select>
                            <Select
                              aria-label={`Condition ${idx + 1} operator`}
                              value={cond.operator}
                              onChange={(e) =>
                                handleConditionChange(idx, "operator", e.target.value)
                              }
                            >
                              {ops.map((op) => (
                                <option key={op.value} value={op.value}>
                                  {op.label}
                                </option>
                              ))}
                            </Select>
                          </div>
                          <div className="flex items-center gap-1.5">
                            <div className="flex-1">
                              {cond.field === "chart_account_id" ? (
                                <Select
                                  aria-label={`Condition ${idx + 1} value`}
                                  value={cond.value}
                                  onChange={(e) =>
                                    handleConditionChange(idx, "value", e.target.value)
                                  }
                                >
                                  {renderBankAndCardOptions()}
                                </Select>
                              ) : cond.field === "direction" ? (
                                <Select
                                  aria-label={`Condition ${idx + 1} value`}
                                  value={cond.value}
                                  onChange={(e) =>
                                    handleConditionChange(idx, "value", e.target.value)
                                  }
                                >
                                  <option value="">Select…</option>
                                  <option value="OUTFLOW">Money out</option>
                                  <option value="INFLOW">Money in</option>
                                </Select>
                              ) : cond.field === "is_unknown_item" ? (
                                <Select
                                  aria-label={`Condition ${idx + 1} value`}
                                  value={cond.value || "true"}
                                  onChange={(e) =>
                                    handleConditionChange(idx, "value", e.target.value)
                                  }
                                >
                                  <option value="true">Yes</option>
                                  <option value="false">No</option>
                                </Select>
                              ) : (
                                <input
                                  type={cond.field === "amount" ? "number" : "text"}
                                  step="any"
                                  value={cond.value}
                                  onChange={(e) =>
                                    handleConditionChange(idx, "value", e.target.value)
                                  }
                                  aria-label={`Condition ${idx + 1} value`}
                                  placeholder={
                                    cond.field === "amount"
                                      ? "0.00"
                                      : ruleScope === "BANK_FEED"
                                      ? "e.g. 5090"
                                      : "e.g. WM or WAL-MART"
                                  }
                                  className={inputCls}
                                />
                              )}
                            </div>
                            {conditions.length > 1 && (
                              <button
                                type="button"
                                onClick={() => handleRemoveCondition(idx)}
                                aria-label={`Remove condition ${idx + 1}`}
                                className="p-1.5 text-zinc-500 hover:text-white cursor-pointer"
                                title="Remove condition"
                              >
                                ✕
                              </button>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>

                  <div className="flex items-center justify-between gap-2">
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={handleAddCondition}
                      className="text-emerald-400 hover:text-emerald-300 px-1"
                    >
                      + Add condition
                    </Button>
                  </div>

                  {conditions.length >= 2 && (
                    <div>
                      <Select
                        aria-label="Condition Logic"
                        value={matchLogic}
                        onChange={(e) => setMatchLogic(e.target.value as "AND" | "OR")}
                      >
                        <option value="AND">Match all conditions (AND)</option>
                        <option value="OR">Match any condition (OR)</option>
                      </Select>
                    </div>
                  )}

                  {/* Live Preview */}
                  {(loadingPreview || preview) && (
                    <div className="pt-1 space-y-1 text-[11px]">
                      {loadingPreview ? (
                        <span className="text-zinc-400">Checking…</span>
                      ) : preview ? (
                        <>
                          <div className="text-zinc-300">
                            <span className="text-emerald-400 font-semibold">
                              {preview.matchCount}
                            </span>{" "}
                            {ruleScope === "BANK_FEED"
                              ? "uploaded bank files match"
                              : ruleScope === "EXPENSE_LINE_ITEM"
                              ? "receipt items match"
                              : "existing transactions match"}
                            {ruleScope === "TRANSACTION_EXPENSE" &&
                            typeof preview.expenseMatchCount === "number" &&
                            preview.expenseMatchCount > 0
                              ? ` · ${preview.expenseMatchCount} receipts`
                              : ""}
                          </div>

                          {ruleScope === "BANK_FEED" &&
                            preview.sampleStatements &&
                            preview.sampleStatements.slice(0, 3).map((st) => (
                              <div
                                key={st.id}
                                className="flex justify-between gap-2 text-zinc-500 truncate"
                              >
                                <span className="truncate">
                                  {st.chartAccount?.name ||
                                    st.documentUri.split("/").pop() ||
                                    st.documentUri}
                                </span>
                                <span className="font-mono shrink-0">
                                  {st.accountId || st.institution || st.bankId}
                                </span>
                              </div>
                            ))}

                          {ruleScope === "TRANSACTION_EXPENSE" &&
                            preview.sampleMatches &&
                            preview.sampleMatches.slice(0, 3).map((tx) => (
                              <div
                                key={`tx-${tx.id}`}
                                className="flex justify-between gap-2 text-zinc-500 truncate"
                              >
                                <span className="truncate">{tx.description}</span>
                                <span className="font-mono shrink-0">
                                  {formatCurrency(tx.amount)}
                                </span>
                              </div>
                            ))}

                          {ruleScope === "TRANSACTION_EXPENSE" &&
                            preview.sampleExpenses &&
                            preview.sampleExpenses.slice(0, 3).map((exp) => (
                              <div
                                key={`exp-${exp.id}`}
                                className="flex justify-between gap-2 text-zinc-500 truncate"
                              >
                                <span className="truncate">
                                  {exp.vendor || exp.description}
                                </span>
                                <span className="font-mono shrink-0">
                                  {formatCurrency(exp.amount)}
                                </span>
                              </div>
                            ))}

                          {ruleScope === "EXPENSE_LINE_ITEM" &&
                            preview.sampleLineItems &&
                            preview.sampleLineItems.slice(0, 3).map((li) => (
                              <div
                                key={`li-${li.id}`}
                                className="flex justify-between gap-2 text-zinc-500 truncate"
                              >
                                <span className="truncate">
                                  {li.vendor}: {li.description}
                                </span>
                                <span className="font-mono shrink-0">
                                  {formatCurrency(li.amount)}
                                </span>
                              </div>
                            ))}
                        </>
                      ) : null}
                    </div>
                  )}
                </div>

                {/* Step 3: Then... */}
                <div className="space-y-3 border-t border-white/[0.08] pt-4">
                  <div className="flex items-center gap-2">
                    <span className="w-4 h-4 rounded-full bg-white/10 text-[10px] font-semibold text-zinc-200 flex items-center justify-center shrink-0">
                      3
                    </span>
                    <span className={`${labelCls} mb-0`}>Then…</span>
                  </div>

                  {/* BANK_FEED actions */}
                  {ruleScope === "BANK_FEED" && (
                    <div className="space-y-3">
                      <div>
                        <label className={labelCls}>Put transactions in this account</label>
                        <Select
                          aria-label="Target Bank Chart Account"
                          value={targetChartAccountId}
                          onChange={(e) => setTargetChartAccountId(e.target.value)}
                        >
                          {renderBankAndCardOptions()}
                        </Select>
                      </div>

                      <div>
                        <label htmlFor="rule-normalized-account-name" className={labelCls}>
                          Show account as
                        </label>
                        <input
                          id="rule-normalized-account-name"
                          type="text"
                          value={normalizedAccountName}
                          onChange={(e) => setNormalizedAccountName(e.target.value)}
                          placeholder="e.g. SeaComm FCU"
                          className={inputCls}
                        />
                        <p className={helpCls}>
                          Optional. Renames the account to something readable.
                        </p>
                      </div>

                      <div>
                        <label className="flex items-start gap-2 text-xs text-zinc-200 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={invertCsvSign}
                            onChange={(e) => setInvertCsvSign(e.target.checked)}
                            className="mt-0.5 rounded border-white/20 bg-zinc-950 text-emerald-500"
                          />
                          <span>Flip amount signs</span>
                        </label>
                        <p className={`${helpCls} pl-5`}>
                          For credit card CSVs where purchases show as positive numbers.
                        </p>
                      </div>
                    </div>
                  )}

                  {/* TRANSACTION_EXPENSE actions */}
                  {ruleScope === "TRANSACTION_EXPENSE" && (
                    <div className="space-y-3">
                      <div>
                        <label htmlFor="rule-rename-vendor" className={labelCls}>
                          Rename to
                        </label>
                        <input
                          id="rule-rename-vendor"
                          type="text"
                          value={renamedVendor}
                          onChange={(e) => setRenamedVendor(e.target.value)}
                          placeholder="e.g. Walmart"
                          className={inputCls}
                        />
                        <p className={helpCls}>
                          Replaces messy bank text with a clean name.
                        </p>
                      </div>

                      <div className="space-y-1.5">
                        <span className={labelCls}>What should happen?</span>
                        <div className="space-y-1.5">
                          {TREATMENT_OPTIONS.map((opt) => {
                            const selected = txActionMode === opt.id;
                            return (
                              <label
                                key={opt.id}
                                className={`rounded-lg border p-2.5 flex items-start gap-2.5 cursor-pointer transition-colors ${
                                  selected
                                    ? "border-emerald-500/50 bg-emerald-500/[0.06]"
                                    : "border-zinc-800/70 bg-zinc-950 hover:border-zinc-700"
                                }`}
                              >
                                <input
                                  type="radio"
                                  name="rule-treatment"
                                  value={opt.id}
                                  checked={selected}
                                  onChange={() => handleSelectTreatment(opt.id)}
                                  className="mt-0.5 text-emerald-500 bg-zinc-950 border-white/20"
                                />
                                <div className="min-w-0">
                                  <div className="text-xs font-semibold text-zinc-100">
                                    {opt.title}
                                  </div>
                                  <div className="text-[11px] text-zinc-400">
                                    {opt.description}
                                  </div>
                                </div>
                              </label>
                            );
                          })}
                        </div>
                      </div>

                      {txActionMode === "CATEGORY" && (
                        <div>
                          <label className={labelCls}>Category</label>
                          <Select
                            aria-label="Assign Category Account"
                            value={categoryAccountId}
                            onChange={(e) => setCategoryAccountId(e.target.value)}
                          >
                            {renderAccountOptGroups()}
                          </Select>
                        </div>
                      )}

                      {txActionMode === "SPLIT" && (
                        <div className="space-y-2 rounded-lg border border-zinc-800/70 bg-zinc-950 p-2.5">
                          <div className="flex items-center justify-between">
                            <span className="text-[11px] font-semibold text-zinc-300 uppercase tracking-wider">
                              Splits
                            </span>
                            <span
                              className={`text-[11px] font-mono ${
                                Math.abs(splitTotalPct - 100) <= 0.01
                                  ? "text-zinc-300"
                                  : "text-red-400"
                              }`}
                            >
                              Total {splitTotalPct.toFixed(0)}% of 100%
                            </span>
                          </div>
                          {splits.map((sp, sIdx) => (
                            <div key={sIdx} className="space-y-1.5 pt-1.5 border-t border-zinc-800/60 first:border-t-0 first:pt-0">
                              <div className="grid grid-cols-1 min-[440px]:grid-cols-12 gap-1.5 items-center">
                                <div className="min-[440px]:col-span-7">
                                  <Select
                                    aria-label={`Split ${sIdx + 1} account`}
                                    value={sp.chartAccountId ? String(sp.chartAccountId) : ""}
                                    onChange={(e) =>
                                      handleUpdateSplit(sIdx, {
                                        chartAccountId: Number(e.target.value),
                                      })
                                    }
                                  >
                                    {renderAccountOptGroups("Account...")}
                                  </Select>
                                </div>
                                <div className="min-[440px]:col-span-4">
                                  <input
                                    type="number"
                                    min={0}
                                    max={100}
                                    step="0.1"
                                    aria-label={`Split ${sIdx + 1} percentage`}
                                    value={sp.percentage}
                                    onChange={(e) =>
                                      handleUpdateSplit(sIdx, {
                                        percentage: Number(e.target.value),
                                      })
                                    }
                                    className={`${inputCls} font-mono`}
                                  />
                                </div>
                                <button
                                  type="button"
                                  onClick={() => handleRemoveSplit(sIdx)}
                                  aria-label={`Remove split ${sIdx + 1}`}
                                  className="min-[440px]:col-span-1 text-zinc-500 hover:text-white text-xs cursor-pointer justify-self-end min-[440px]:justify-self-auto"
                                >
                                  ✕
                                </button>
                              </div>
                              <label className="flex items-center gap-1.5 text-[11px] text-zinc-300 cursor-pointer">
                                <input
                                  type="checkbox"
                                  checked={Boolean(sp.isPersonal)}
                                  onChange={(e) =>
                                    handleUpdateSplit(sIdx, { isPersonal: e.target.checked })
                                  }
                                  className="rounded border-white/20 bg-zinc-950 text-emerald-500"
                                />
                                <span>Personal</span>
                              </label>
                            </div>
                          ))}
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={handleAddSplit}
                            className="text-emerald-400 hover:text-emerald-300 px-1"
                          >
                            + Add split
                          </Button>
                        </div>
                      )}

                      {txActionMode === "TRANSFER" && (
                        <div>
                          <label className={labelCls}>Other account</label>
                          <Select
                            aria-label="Destination Transfer Account"
                            value={transferAccountId}
                            onChange={(e) => setTransferAccountId(e.target.value)}
                          >
                            {renderBankAndCardOptions()}
                          </Select>
                        </div>
                      )}

                      {txActionMode === "EXCLUDE" && (
                        <div>
                          <label className={labelCls}>Reason</label>
                          <Select
                            aria-label="Exclusion Reason:"
                            value={exclusionReason}
                            onChange={(e) => setExclusionReason(e.target.value)}
                          >
                            {EXCLUSION_REASONS.map((er) => (
                              <option key={er.value} value={er.value}>
                                {er.label}
                              </option>
                            ))}
                          </Select>
                        </div>
                      )}
                    </div>
                  )}

                  {/* EXPENSE_LINE_ITEM actions */}
                  {ruleScope === "EXPENSE_LINE_ITEM" && (
                    <div className="space-y-3">
                      <div>
                        <label htmlFor="rule-normalized-item-name" className={labelCls}>
                          Rename item to
                        </label>
                        <input
                          id="rule-normalized-item-name"
                          type="text"
                          value={normalizedItemName}
                          onChange={(e) => setNormalizedItemName(e.target.value)}
                          placeholder="e.g. Printer paper"
                          className={inputCls}
                        />
                      </div>

                      <div>
                        <label className={labelCls}>Category</label>
                        <Select
                          aria-label="Line Item Category Account"
                          value={categoryAccountId}
                          onChange={(e) => setCategoryAccountId(e.target.value)}
                        >
                          {renderAccountOptGroups()}
                        </Select>
                      </div>

                      <div>
                        <label className="flex items-start gap-2 text-xs text-zinc-200 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={markLinePersonal}
                            onChange={(e) => setMarkLinePersonal(e.target.checked)}
                            className="mt-0.5 rounded border-white/20 bg-zinc-950 text-emerald-500"
                          />
                          <span>Personal item</span>
                        </label>
                        <p className={`${helpCls} pl-5`}>Books it to Owner's Draw (3110).</p>
                      </div>

                      <label className="flex items-center gap-2 text-xs text-zinc-200 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={markLineTaxExempt}
                          onChange={(e) => setMarkLineTaxExempt(e.target.checked)}
                          className="rounded border-white/20 bg-zinc-950 text-emerald-500"
                        />
                        <span>Not taxable</span>
                      </label>
                    </div>
                  )}
                </div>

                {/* More options disclosure */}
                <div className="border-t border-white/[0.08] pt-3 space-y-3">
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => setShowMoreOptions((prev) => !prev)}
                    aria-expanded={showMoreOptions}
                    className="px-1 text-zinc-300 hover:text-white"
                  >
                    {showMoreOptions ? "▾ Hide more options" : "▸ More options"}
                  </Button>

                  {showMoreOptions && (
                    <div className="space-y-3 pt-1">
                      {ruleScope === "TRANSACTION_EXPENSE" && (
                        <>
                          <div>
                            <label className={labelCls}>Applies to</label>
                            <Select
                              aria-label="Target Record Type"
                              value={targetRecordType}
                              onChange={(e) =>
                                setTargetRecordType(e.target.value as RuleTargetRecordType)
                              }
                            >
                              <option value="BOTH">Bank transactions and receipts</option>
                              <option value="TRANSACTION">Bank transactions only</option>
                              <option value="EXPENSE">Receipts only</option>
                            </Select>
                          </div>

                          <div>
                            <label className={labelCls}>Link to vendor</label>
                            <Select
                              aria-label="Link Vendor Directory"
                              value={vendorId}
                              onChange={(e) => setVendorId(e.target.value)}
                            >
                              <option value="">None</option>
                              {vendors.map((v) => (
                                <option key={v.id} value={String(v.id)}>
                                  {v.name}
                                </option>
                              ))}
                            </Select>
                          </div>

                          <div>
                            <label className="flex items-start gap-2 text-xs text-zinc-200 cursor-pointer">
                              <input
                                type="checkbox"
                                checked={autoConfirm}
                                disabled={txActionMode === "EXCLUDE"}
                                onChange={(e) => setAutoConfirm(e.target.checked)}
                                className="mt-0.5 rounded border-white/20 bg-zinc-950 text-emerald-500"
                              />
                              <span>Approve automatically</span>
                            </label>
                            <p className={`${helpCls} pl-5`}>
                              Posts matches straight to your books.
                            </p>
                          </div>
                        </>
                      )}

                      {!(
                        ruleScope === "TRANSACTION_EXPENSE" && txActionMode === "NORMALIZE_ONLY"
                      ) && (
                        <label className="flex items-center gap-2 text-xs text-zinc-200 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={continueMatching}
                            onChange={(e) => setContinueMatching(e.target.checked)}
                            className="rounded border-white/20 bg-zinc-950 text-emerald-500"
                          />
                          <span>Keep checking other rules after this one</span>
                        </label>
                      )}

                      <div>
                        <label htmlFor="rule-priority" className={labelCls}>
                          Order
                        </label>
                        <input
                          id="rule-priority"
                          type="number"
                          min={1}
                          max={
                            editingRule
                              ? Math.max(1, rulesByScope[ruleScope]?.length || 1)
                              : (rulesByScope[ruleScope]?.length || 0) + 1
                          }
                          value={priority}
                          onChange={(e) => setPriority(Number(e.target.value))}
                          className={inputCls}
                        />
                        <p className={helpCls}>
                          Sequential 1 to{" "}
                          {editingRule
                            ? Math.max(1, rulesByScope[ruleScope]?.length || 1)
                            : (rulesByScope[ruleScope]?.length || 0) + 1}
                          . Other rules shift automatically.
                        </p>
                      </div>

                      <div>
                        <label htmlFor="rule-notes" className={labelCls}>
                          Notes
                        </label>
                        <input
                          id="rule-notes"
                          type="text"
                          value={notes}
                          onChange={(e) => setNotes(e.target.value)}
                          placeholder="Optional note..."
                          className={inputCls}
                        />
                      </div>

                      <label className="flex items-center gap-2 text-xs text-zinc-200 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={applyImmediately}
                          onChange={(e) => setApplyImmediately(e.target.checked)}
                          className="rounded border-white/20 bg-zinc-950 text-emerald-500"
                        />
                        <span>Update existing matching items when saved</span>
                      </label>
                    </div>
                  )}
                </div>
              </div>

              {/* Pinned Footer */}
              <div className="mt-3 pt-3 border-t border-zinc-800 flex gap-2 shrink-0">
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => {
                    setIsEditing(false);
                    setEditingRule(null);
                  }}
                  className="flex-1"
                >
                  Cancel
                </Button>
                <Button
                  type="submit"
                  variant="primary"
                  size="sm"
                  glow
                  disabled={saving}
                  className="flex-1"
                >
                  {saving ? "Saving…" : editingRule ? "Update Rule" : "Create Rule"}
                </Button>
              </div>
            </form>
          </div>
        )}
      </div>
    </div>
  );
}
