import type {
  AccountRegisterResponse,
  AccrualSchedule,
  AccrualWaterfallSummary,
  ActivityAuditLog,
  ActivityAuditLogFilters,
  ActivityAuditLogsResponse,
  AIStatus,
  APAgingReport,
  ARAgingReport,
  BalanceSheetReport,
  BankRule,
  BankTransaction,
  BankTransactionSplit,
  BillPayment,
  CashFlowReport,
  ChartAccount,
  ClosePreflight,
  CreateChartAccountInput,
  CreateExpenseInput,
  CreateInvoiceInput,
  CreateTransactionInput,
  CsvMappingProfile,
  Customer,
  CustomerIncomeReport,
  CustomerRetainer,
  DatabaseSnapshot,
  DatabaseSnapshotsResponse,
  DocumentVaultItem,
  DrilldownResponse,
  EntityTaxSummaryReport,
  ExcludePreview,
  ExclusionReason,
  Expense,
  ExpenseDetailResponse,
  ExpenseFilters,
  ExpenseLineItem,
  FileUploadResponse,
  FixedAsset,
  FixedAssetSummary,
  FlaggedItems,
  FlaggedItemsFilters,
  GroupItem,
  Invoice,
  InvoicesResponse,
  JournalEntry,
  ManualJournalEntryInput,
  ManualJournalLineInput,
  LedgerSummary,
  LinkExpenseResponse,
  LoanAccount,
  LoanScheduleLine,
  MarkExpenseAsCashResponse,
  MigrationImportCommitResponse,
  MigrationImportKind,
  MigrationImportPreviewResponse,
  PeriodAuditLog,
  ProfitLossReport,
  Receipt,
  ReconciliationWorkspaceResponse,
  RecurringTemplate,
  RuleCondition,
  RulePreviewResult,
  RuleScope,
  RuleSplitSpec,
  RuleTargetRecordType,
  SalesTaxLiabilityReport,
  ScheduleCReport,
  ScoredDepositCandidate,
  SnapshotConfig,
  StatementReconciliation,
  TaxRate,
  TieOutDiagnostics,
  TransactionDetailResponse,
  TransactionFilters,
  TrialBalanceReport,
  UndoAuditLogResponse,
  UpdateChartAccountInput,
  Vendor,
  VendorSpendReport,
  RecordAuditHistoryResponse,
  RecordAuditEntityType,
} from "../types/models";

const API_BASE = "/api";
const DEFAULT_TIMEOUT_MS = 30_000;
const UPLOAD_TIMEOUT_MS = 600_000;

export class ApiError extends Error {
  readonly status: number;
  readonly data: Record<string, unknown>;

  constructor(message: string, status: number, data: Record<string, unknown> = {}) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.data = data;
  }
}

function buildUrl(path: string, query?: URLSearchParams): string {
  const qs = query?.toString();
  return qs ? `${API_BASE}${path}?${qs}` : `${API_BASE}${path}`;
}

async function fetchWithTimeout(
  url: string,
  init: RequestInit = {},
  timeoutMs: number = DEFAULT_TIMEOUT_MS
): Promise<Response> {
  if (init.signal || typeof AbortController === "undefined" || timeoutMs <= 0) {
    return fetch(url, init);
  }
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    return await fetch(url, { ...init, signal: controller.signal });
  } catch (err) {
    if (err instanceof Error && err.name === "AbortError") {
      throw new ApiError(`Request timed out after ${Math.round(timeoutMs / 1000)}s`, 408);
    }
    throw err;
  } finally {
    clearTimeout(timer);
  }
}

async function requestJSON<T>(
  path: string,
  init?: RequestInit,
  options?: { fallbackError?: string; timeoutMs?: number }
): Promise<T> {
  const res = await fetchWithTimeout(
    `${API_BASE}${path}`,
    init,
    options?.timeoutMs ?? DEFAULT_TIMEOUT_MS
  );
  if (!res.ok) {
    const errData = (await res.json().catch(() => ({}))) as Record<string, unknown>;
    const msg =
      (typeof errData.error === "string" && errData.error) ||
      (typeof errData.message === "string" && errData.message) ||
      options?.fallbackError ||
      `Response status: ${res.status}`;
    throw new ApiError(msg, res.status, errData);
  }
  if (res.status === 204) {
    return undefined as T;
  }
  const text = await res.text();
  if (!text) {
    return {} as T;
  }
  return JSON.parse(text) as T;
}

function getJSON<T>(path: string, fallbackError?: string): Promise<T> {
  return requestJSON<T>(path, undefined, fallbackError ? { fallbackError } : undefined);
}

function postJSON<T>(path: string, body: unknown, fallbackError?: string): Promise<T> {
  return requestJSON<T>(
    path,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    },
    fallbackError ? { fallbackError } : undefined
  );
}

function patchJSON<T>(path: string, body?: unknown, fallbackError?: string): Promise<T> {
  const init: RequestInit =
    body === undefined
      ? { method: "PATCH" }
      : {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        };
  return requestJSON<T>(path, init, fallbackError ? { fallbackError } : undefined);
}

function deleteJSON<T>(path: string, fallbackError?: string): Promise<T> {
  return requestJSON<T>(path, { method: "DELETE" }, fallbackError ? { fallbackError } : undefined);
}

// ---------------------------------------------------------
// Chart of Accounts
// ---------------------------------------------------------

export async function getChartAccounts(type?: string): Promise<ChartAccount[]> {
  const query = new URLSearchParams();
  if (type) query.append("type", type);
  const path = query.toString() ? `/accounts?${query.toString()}` : "/accounts";
  const data = await getJSON<{ accounts?: ChartAccount[] }>(path);
  return data.accounts || [];
}

export async function createChartAccount(input: CreateChartAccountInput): Promise<ChartAccount> {
  const data = await postJSON<{ account: ChartAccount }>("/accounts", input);
  return data.account;
}

export async function updateChartAccount(
  id: number,
  updates: UpdateChartAccountInput
): Promise<ChartAccount> {
  const data = await patchJSON<{ account: ChartAccount }>(`/accounts/${id}`, updates);
  return data.account;
}

export async function deleteChartAccount(id: number): Promise<void> {
  await deleteJSON<unknown>(`/accounts/${id}`);
}

// ---------------------------------------------------------
// Settings
// ---------------------------------------------------------

export function getSettings(): Promise<Record<string, string>> {
  return getJSON<Record<string, string>>("/settings");
}

export async function updateSettings(key: string, value: string): Promise<void> {
  await postJSON<unknown>("/settings", { key, value });
}

export interface BrowseDirectoriesResponse {
  currentPath: string;
  parentPath: string;
  directories: string[];
}

export function browseHostDirectories(path?: string): Promise<BrowseDirectoriesResponse> {
  const query = new URLSearchParams();
  if (path) query.append("path", path);
  const urlPath = query.toString() ? `/settings/directories?${query.toString()}` : "/settings/directories";
  return getJSON<BrowseDirectoriesResponse>(urlPath, "Failed to browse directory");
}

// ---------------------------------------------------------
// Transactions
// ---------------------------------------------------------

export async function getTransactions(
  filters: TransactionFilters = {}
): Promise<{ transactions: BankTransaction[]; total: number }> {
  const query = new URLSearchParams();
  if (filters.startDate) query.append("startDate", filters.startDate);
  if (filters.endDate) query.append("endDate", filters.endDate);
  if (filters.accountId) query.append("accountId", filters.accountId.toString());
  if (filters.search) query.append("search", filters.search);
  if (filters.status && filters.status !== "ALL") query.append("status", filters.status);
  if (filters.sortBy) query.append("sortBy", filters.sortBy);
  if (filters.sortOrder) query.append("sortOrder", filters.sortOrder);
  if (filters.page) query.append("page", filters.page.toString());
  if (filters.limit) query.append("limit", filters.limit.toString());

  const path = query.toString() ? `/transactions?${query.toString()}` : "/transactions";
  const data = await getJSON<{ transactions?: BankTransaction[]; total?: number }>(path);
  return { transactions: data.transactions || [], total: data.total || 0 };
}

// Returns confirmed and suggested expense links separately for the detail drawer, plus linked invoice for deposits.
export async function getTransactionDetail(id: number): Promise<TransactionDetailResponse> {
  const data = await getJSON<Partial<TransactionDetailResponse> & { transaction: BankTransaction }>(
    `/transactions/${id}`
  );
  return {
    transaction: data.transaction,
    confirmedExpenses: data.confirmedExpenses || [],
    suggestedExpenses: data.suggestedExpenses || [],
    suggestedExpenseCandidates: data.suggestedExpenseCandidates || [],
    inheritedLineItems: data.inheritedLineItems || [],
    unallocatedAmount: data.unallocatedAmount ?? 0,
    journalEntries: data.journalEntries || [],
    linkedInvoice: data.linkedInvoice || null,
    suggestedInvoices: data.suggestedInvoices || [],
  };
}

export async function createTransaction(input: CreateTransactionInput): Promise<BankTransaction> {
  const data = await postJSON<{ transaction: BankTransaction }>("/transactions", input);
  return data.transaction;
}

export async function updateTransaction(
  id: number,
  updates: Omit<Partial<BankTransaction>, "chartAccountId" | "categoryAccountId" | "pairedTransactionId"> & {
    chartAccountId?: number | null;
    categoryAccountId?: number | null;
    pairedTransactionId?: number | null;
    directSplits?: BankTransactionSplit[];
    overrideReason?: string;
    reason?: string;
  }
): Promise<BankTransaction> {
  const data = await patchJSON<{ transaction: BankTransaction }>(`/transactions/${id}`, updates);
  return data.transaction;
}

export async function deleteTransaction(id: number, overrideReason?: string): Promise<void> {
  const query = overrideReason ? `?overrideReason=${encodeURIComponent(overrideReason)}` : "";
  await deleteJSON<unknown>(`/transactions/${id}${query}`);
}

// ---------------------------------------------------------
// Expenses
// ---------------------------------------------------------

export async function getExpenses(
  filters: ExpenseFilters = {}
): Promise<{ expenses: Expense[]; total: number }> {
  const query = new URLSearchParams();
  if (filters.startDate) query.append("startDate", filters.startDate);
  if (filters.endDate) query.append("endDate", filters.endDate);
  if (filters.accountId) query.append("accountId", filters.accountId.toString());
  if (filters.search) query.append("search", filters.search);
  if (filters.status && filters.status !== "ALL") query.append("status", filters.status);
  if (filters.sortBy) query.append("sortBy", filters.sortBy);
  if (filters.sortOrder) query.append("sortOrder", filters.sortOrder);
  if (filters.page) query.append("page", filters.page.toString());
  if (filters.limit) query.append("limit", filters.limit.toString());

  const path = query.toString() ? `/expenses?${query.toString()}` : "/expenses";
  const data = await getJSON<{ expenses?: Expense[]; total?: number }>(path);
  return { expenses: data.expenses || [], total: data.total || 0 };
}

// Returns confirmed and suggested transaction links separately for the detail drawer.
export async function getExpenseDetail(id: number): Promise<ExpenseDetailResponse> {
  const data = await getJSON<Partial<ExpenseDetailResponse> & { expense: Expense }>(
    `/expenses/${id}`
  );
  return {
    expense: data.expense,
    confirmedTransactions: data.confirmedTransactions || [],
    suggestedTransactions: data.suggestedTransactions || [],
    suggestedTransactionCandidates: data.suggestedTransactionCandidates || [],
    journalEntries: data.journalEntries || [],
  };
}

export async function createExpense(input: CreateExpenseInput): Promise<Expense> {
  const data = await postJSON<{ expense: Expense }>("/expenses", input);
  return data.expense;
}

export async function updateExpense(
  id: number,
  updates: Omit<Partial<Expense>, "chartAccountId"> & {
    chartAccountId?: number | null;
    lineItems?: ExpenseLineItem[];
    reason?: string;
  }
): Promise<Expense> {
  const data = await patchJSON<{ expense: Expense }>(`/expenses/${id}`, updates);
  return data.expense;
}

export async function mergeExpenses(expenseIds: number[]): Promise<{ status: string; expense: Expense }> {
  return postJSON<{ status: string; expense: Expense }>("/expenses/merge", { expenseIds });
}

export async function deleteExpense(id: number): Promise<void> {
  await deleteJSON<unknown>(`/expenses/${id}`);
}

export interface SplitLineInput {
  amount: number;
  chartAccountId?: number | null;
  description: string;
  vendor?: string;
  isPersonal?: boolean;
}

export function splitExpense(
  id: number,
  splits: SplitLineInput[]
): Promise<{
  originalExpense: Expense;
  createdExpenses: Expense[];
  message: string;
}> {
  return postJSON(`/expenses/${id}/split`, { splits });
}

// ---------------------------------------------------------
// Reconciliation
// ---------------------------------------------------------

export function getFlaggedItems(filters: FlaggedItemsFilters = {}): Promise<FlaggedItems> {
  const params = new URLSearchParams();
  if (filters.startDate) params.set("startDate", filters.startDate);
  if (filters.endDate) params.set("endDate", filters.endDate);
  const path = params.toString() ? `/reconciliation/flagged?${params}` : "/reconciliation/flagged";
  return getJSON<FlaggedItems>(path);
}

export function linkExpenseToTransaction(
  expenseId: number,
  transactionId: number,
  overrideChartAccountId?: number,
  force?: boolean
): Promise<LinkExpenseResponse> {
  return postJSON<LinkExpenseResponse>("/reconciliation/link", {
    expenseId,
    transactionId,
    overrideChartAccountId,
    force,
  });
}

export interface CreateAndLinkInput {
  type: "transaction" | "receipt" | "expense";
  targetId: number;
  date?: string;
  amount?: number;
  description?: string;
  vendor?: string;
  notes?: string;
  chartAccountId?: number;
  categoryAccountId?: number;
  overrideChartAccountId?: number;
  force?: boolean;
  [key: string]: unknown;
}

export async function createAndLink(input: CreateAndLinkInput): Promise<void> {
  await postJSON<unknown>("/reconciliation/create-and-link", input);
}

export async function unlinkExpenseFromTransaction(
  expenseId: number,
  transactionId: number,
  overrideReason?: string
): Promise<void> {
  // transactionId is required — an expense can link to multiple transactions
  // (split payments), so the backend needs to know which specific link to remove.
  await postJSON<unknown>("/reconciliation/unlink", {
    expenseId,
    transactionId,
    ...(overrideReason ? { overrideReason } : {}),
  });
}

export function markExpenseAsCash(expenseId: number): Promise<MarkExpenseAsCashResponse> {
  return patchJSON<MarkExpenseAsCashResponse>(`/expenses/${expenseId}/cash`);
}

export interface UnlinkedItemsResponse {
  transactions: BankTransaction[];
  expenses: Expense[];
  totalTxs?: number;
  totalExpenses?: number;
}

export function getUnlinkedItems(params?: {
  search?: string;
  page?: number;
  limit?: number;
  targetAmount?: number;
  targetDate?: string;
  startDate?: string;
  endDate?: string;
}): Promise<UnlinkedItemsResponse> {
  const query = new URLSearchParams();
  if (params?.search) query.append("search", params.search);
  if (params?.page) query.append("page", params.page.toString());
  if (params?.limit) query.append("limit", params.limit.toString());
  if (params?.targetAmount !== undefined) {
    query.append("targetAmount", params.targetAmount.toString());
  }
  if (params?.targetDate) query.append("targetDate", params.targetDate);
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);

  const path = query.toString()
    ? `/reconciliation/unlinked?${query.toString()}`
    : "/reconciliation/unlinked";
  return getJSON<UnlinkedItemsResponse>(path);
}

// ---------------------------------------------------------
// File Uploads
// ---------------------------------------------------------

export function uploadFile(file: File, batchGroupId?: string): Promise<FileUploadResponse> {
  const formData = new FormData();
  formData.append("file", file);
  if (batchGroupId) {
    formData.append("batchGroupId", batchGroupId);
  }

  return requestJSON<FileUploadResponse>(
    "/upload",
    {
      method: "POST",
      body: formData,
    },
    { timeoutMs: UPLOAD_TIMEOUT_MS }
  );
}

export interface UploadReceiptResponse {
  status: string;
  receipt?: {
    id: number;
    filePath: string;
    fileName?: string;
  };
  [key: string]: unknown;
}

export function uploadReceiptToExpense(
  expenseId: number,
  file: File,
  allowDuplicate: boolean = false,
  extractLineItems: boolean = false
): Promise<UploadReceiptResponse> {
  const formData = new FormData();
  formData.append("file", file);
  if (allowDuplicate) {
    formData.append("allowDuplicate", "true");
  }
  const qs = extractLineItems ? "?extractLineItems=true" : "";

  return requestJSON<UploadReceiptResponse>(
    `/expenses/${expenseId}/receipt${qs}`,
    {
      method: "POST",
      body: formData,
    },
    { timeoutMs: UPLOAD_TIMEOUT_MS }
  );
}

export function deleteReceipt(receiptId: number): Promise<{ status: string; message?: string }> {
  return deleteJSON<{ status: string; message?: string }>(`/receipts/${receiptId}`);
}

// ---------------------------------------------------------
// Summary (Period Totals Bar)
// ---------------------------------------------------------

export function getSummary(
  filters: { startDate?: string; endDate?: string; accountId?: number; basis?: "ACCRUAL" | "CASH" } = {}
): Promise<LedgerSummary> {
  const query = new URLSearchParams();
  if (filters.startDate) query.append("startDate", filters.startDate);
  if (filters.endDate) query.append("endDate", filters.endDate);
  if (filters.accountId) query.append("accountId", filters.accountId.toString());
  if (filters.basis) query.append("basis", filters.basis);

  const path = query.toString() ? `/summary?${query.toString()}` : "/summary";
  return getJSON<LedgerSummary>(path);
}

// ---------------------------------------------------------
// Reports & Exports
// ---------------------------------------------------------

export function getProfitLoss(
  startDate: string,
  endDate: string,
  basis?: "ACCRUAL" | "CASH",
  compareStartDate?: string,
  compareEndDate?: string
): Promise<ProfitLossReport> {
  const query = new URLSearchParams();
  if (startDate) query.append("startDate", startDate);
  if (endDate) query.append("endDate", endDate);
  if (basis) query.append("basis", basis);
  if (compareStartDate) query.append("compareStartDate", compareStartDate);
  if (compareEndDate) query.append("compareEndDate", compareEndDate);

  const path = query.toString() ? `/reports/pl?${query.toString()}` : "/reports/pl";
  return getJSON<ProfitLossReport>(path);
}

export async function getBalanceSheet(params?: {
  asOfDate?: string;
  basis?: "ACCRUAL" | "CASH";
  compareAsOf?: string;
}): Promise<BalanceSheetReport> {
  const query = new URLSearchParams();
  if (params?.asOfDate) query.append("asOfDate", params.asOfDate);
  if (params?.basis) query.append("basis", params.basis);
  if (params?.compareAsOf) query.append("compareAsOf", params.compareAsOf);
  const path = query.toString() ? `/reports/balance-sheet?${query.toString()}` : "/reports/balance-sheet";
  const data = await getJSON<{ report: BalanceSheetReport }>(path);
  return data.report;
}

export async function getAPAgingReport(params?: {
  asOfDate?: string;
  basis?: "ACCRUAL" | "CASH";
}): Promise<APAgingReport> {
  const query = new URLSearchParams();
  if (params?.asOfDate) query.append("asOfDate", params.asOfDate);
  if (params?.basis) query.append("basis", params.basis);
  const path = query.toString() ? `/reports/ap-aging?${query.toString()}` : "/reports/ap-aging";
  const data = await getJSON<{ report: APAgingReport }>(path);
  return data.report;
}

export async function getGeneralLedgerReport(params?: {
  startDate?: string;
  endDate?: string;
  accountId?: number;
  basis?: "ACCRUAL" | "CASH";
}): Promise<JournalEntry[]> {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.accountId) query.append("accountId", String(params.accountId));
  if (params?.basis) query.append("basis", params.basis);
  const path = query.toString() ? `/reports/general-ledger?${query.toString()}` : "/reports/general-ledger";
  const data = await getJSON<{ entries: JournalEntry[] }>(path);
  return data.entries || [];
}

export function getAccountRegister(
  accountId: number,
  params?: { startDate?: string; endDate?: string }
): Promise<AccountRegisterResponse> {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  const path = query.toString()
    ? `/accounts/${accountId}/register?${query.toString()}`
    : `/accounts/${accountId}/register`;
  return getJSON<AccountRegisterResponse>(path);
}

export async function getJournalEntries(params?: {
  startDate?: string;
  endDate?: string;
  sourceType?: string;
  status?: string;
  accountId?: number;
  search?: string;
  page?: number;
  limit?: number;
}): Promise<JournalEntry[]> {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.sourceType && params.sourceType !== "ALL") query.append("sourceType", params.sourceType);
  if (params?.status) query.append("status", params.status);
  if (params?.accountId) query.append("accountId", String(params.accountId));
  if (params?.search) query.append("search", params.search);
  if (params?.page) query.append("page", String(params.page));
  if (params?.limit) query.append("limit", String(params.limit));
  const path = query.toString() ? `/journal-entries?${query.toString()}` : "/journal-entries";
  const data = await getJSON<{ journalEntries?: JournalEntry[]; entries?: JournalEntry[] }>(path);
  return data.journalEntries || data.entries || [];
}

export async function getJournalEntry(id: number): Promise<JournalEntry> {
  const data = await getJSON<{ journalEntry?: JournalEntry; entry?: JournalEntry }>(
    `/journal-entries/${id}`
  );
  return (data.journalEntry || data.entry)!;
}

export type { ManualJournalEntryInput, ManualJournalLineInput };

export async function executeYearEndClose(input: {
  fiscalYear: number;
  closeDate?: string;
}): Promise<{ status: string; journalEntry: JournalEntry; netClosedTotal: number }> {
  return postJSON("/journal-entries/year-end-close", input);
}

export async function getTieOutDiagnostics(params?: {
  asOfDate?: string;
  basis?: "ACCRUAL" | "CASH";
}): Promise<TieOutDiagnostics> {
  const query = new URLSearchParams();
  if (params?.asOfDate) query.append("asOfDate", params.asOfDate);
  if (params?.basis) query.append("basis", params.basis);
  const path = query.toString() ? `/reports/tie-out-health?${query.toString()}` : "/reports/tie-out-health";
  const data = await getJSON<{ diagnostics: TieOutDiagnostics }>(path);
  return data.diagnostics;
}

export function getReportDrilldown(params: {
  accountId?: number;
  accountCode?: string;
  startDate?: string;
  endDate?: string;
  basis?: "ACCRUAL" | "CASH";
}): Promise<DrilldownResponse> {
  const query = new URLSearchParams();
  if (params.accountId) query.append("accountId", String(params.accountId));
  if (params.accountCode) query.append("accountCode", params.accountCode);
  if (params.startDate) query.append("startDate", params.startDate);
  if (params.endDate) query.append("endDate", params.endDate);
  if (params.basis) query.append("basis", params.basis);
  return getJSON<DrilldownResponse>(`/reports/drilldown?${query.toString()}`);
}

export async function createManualJournalEntry(input: ManualJournalEntryInput): Promise<JournalEntry> {
  const payload = {
    entryDate: input.entryDate,
    memo: (input.memo ?? input.description ?? "").trim(),
    basisScope: input.basisScope,
    isAdjusting: Boolean(input.isAdjusting),
    autoReverseDate: input.autoReverseDate || undefined,
    sourceType: input.sourceType,
    lines: input.lines,
  };
  const data = await postJSON<{ journalEntry?: JournalEntry; entry?: JournalEntry }>(
    "/journal-entries",
    payload
  );
  return (data.journalEntry || data.entry)!;
}

export async function updateManualJournalEntry(
  id: number,
  input: ManualJournalEntryInput
): Promise<{ journalEntry: JournalEntry }> {
  const payload = {
    entryDate: input.entryDate,
    memo: (input.memo ?? input.description ?? "").trim(),
    basisScope: input.basisScope,
    isAdjusting: Boolean(input.isAdjusting),
    autoReverseDate: input.autoReverseDate || undefined,
    sourceType: input.sourceType,
    lines: input.lines,
  };
  const data = await patchJSON<{ status?: string; journalEntry?: JournalEntry; entry?: JournalEntry }>(
    `/journal-entries/${id}`,
    payload
  );
  return { journalEntry: (data.journalEntry || data.entry)! };
}

export function voidManualJournalEntry(
  id: number
): Promise<{ status: string; journalEntry?: JournalEntry; entry?: JournalEntry }> {
  return postJSON(`/journal-entries/${id}/void`, {});
}

export function reverseManualJournalEntry(
  id: number,
  reversalDate?: string
): Promise<{ status: string; journalEntry?: JournalEntry; entry?: JournalEntry }> {
  return postJSON(`/journal-entries/${id}/reverse`, reversalDate ? { reversalDate } : {});
}

export function pairInterAccountTransfer(
  outflowTransactionId: number,
  inflowTransactionId: number
): Promise<{ status: string }> {
  return postJSON("/reconciliation/pair-transfer", { outflowTransactionId, inflowTransactionId });
}

export async function getScheduleCReport(params?: {
  startDate?: string;
  endDate?: string;
  year?: number;
}): Promise<ScheduleCReport> {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.year) query.append("year", String(params.year));

  const path = query.toString() ? `/reports/schedule-c?${query.toString()}` : "/reports/schedule-c";
  const data = await getJSON<{ report: ScheduleCReport }>(path);
  return data.report;
}

export function getTaxPackDownloadUrl(params?: {
  startDate?: string;
  endDate?: string;
  year?: number;
  basis?: "ACCRUAL" | "CASH";
}): string {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.year) query.append("year", String(params.year));
  if (params?.basis) query.append("basis", params.basis);
  return buildUrl("/reports/tax-pack", query);
}

export async function getCashFlowReport(params?: {
  startDate?: string;
  endDate?: string;
  basis?: "ACCRUAL" | "CASH";
  compareStartDate?: string;
  compareEndDate?: string;
}): Promise<CashFlowReport> {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.basis) query.append("basis", params.basis);
  if (params?.compareStartDate) query.append("compareStartDate", params.compareStartDate);
  if (params?.compareEndDate) query.append("compareEndDate", params.compareEndDate);

  const path = query.toString() ? `/reports/cash-flow?${query.toString()}` : "/reports/cash-flow";
  const data = await getJSON<{ report: CashFlowReport }>(path);
  return data.report;
}

export async function getCustomerIncomeReport(params?: {
  startDate?: string;
  endDate?: string;
  basis?: "ACCRUAL" | "CASH";
}): Promise<CustomerIncomeReport> {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.basis) query.append("basis", params.basis);

  const path = query.toString()
    ? `/reports/customer-income?${query.toString()}`
    : "/reports/customer-income";
  const data = await getJSON<{ report: CustomerIncomeReport }>(path);
  return data.report;
}

export async function getVendorSpendReport(params?: {
  startDate?: string;
  endDate?: string;
}): Promise<VendorSpendReport> {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);

  const path = query.toString()
    ? `/reports/vendor-spend?${query.toString()}`
    : "/reports/vendor-spend";
  const data = await getJSON<{ report: VendorSpendReport }>(path);
  return data.report;
}

export async function getARAgingReport(params?: {
  asOfDate?: string;
  salesDays?: number;
  basis?: "ACCRUAL" | "CASH";
}): Promise<ARAgingReport> {
  const query = new URLSearchParams();
  if (params?.asOfDate) query.append("asOfDate", params.asOfDate);
  if (params?.salesDays) query.append("salesDays", String(params.salesDays));
  if (params?.basis) query.append("basis", params.basis);

  const path = query.toString() ? `/reports/ar-aging?${query.toString()}` : "/reports/ar-aging";
  const data = await getJSON<{ report: ARAgingReport }>(path);
  return data.report;
}

export async function getTrialBalance(params?: {
  startDate?: string;
  endDate?: string;
  basis?: "ACCRUAL" | "CASH";
}): Promise<TrialBalanceReport> {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.basis) query.append("basis", params.basis);

  const path = query.toString()
    ? `/reports/trial-balance?${query.toString()}`
    : "/reports/trial-balance";
  const data = await getJSON<{ report: TrialBalanceReport }>(path);
  return data.report;
}

export function getTrialBalanceExportUrl(params?: {
  startDate?: string;
  endDate?: string;
  basis?: "ACCRUAL" | "CASH";
}): string {
  const query = new URLSearchParams();
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.basis) query.append("basis", params.basis);
  return buildUrl("/reports/trial-balance/export", query);
}

export function getSystemBackupDownloadUrl(): string {
  return `${API_BASE}/system/backup/export`;
}

export interface SystemHealthData {
  status: string;
  company: string;
  timestamp: string;
  database: { status: string; error?: string };
  fileProcessor: { status: string; code?: number; error?: string };
  aiEngine: {
    status: string;
    ready: boolean;
    models?: string[];
    hasVision?: boolean;
    hasTextModel?: boolean;
  };
  storage: {
    inboxPath: string;
    processedPath: string;
    inboxWritable: boolean;
    processedWritable: boolean;
    status: string;
  };
}

export function getSystemHealth(): Promise<SystemHealthData> {
  return getJSON<SystemHealthData>("/health", "Failed to fetch system health");
}

export function getAIStatus(): Promise<AIStatus> {
  return getJSON<AIStatus>("/ai/status", "Failed to fetch AI status");
}

export function clearRecentExtractions(): Promise<{ status: string }> {
  return postJSON<{ status: string }>("/ai/clear-recent", {}, "Failed to clear recent extractions");
}

export function restoreSystemBackup(
  file: File
): Promise<{ status: string; message: string; restored: Record<string, number> }> {
  const formData = new FormData();
  formData.append("backup", file);
  return requestJSON<{ status: string; message: string; restored: Record<string, number> }>(
    "/system/backup/restore",
    {
      method: "POST",
      body: formData,
    },
    { fallbackError: "Failed to restore backup", timeoutMs: UPLOAD_TIMEOUT_MS }
  );
}

// ---------------------------------------------------------
// Review Queue API
// ---------------------------------------------------------

export type ReviewStatusType = "PENDING" | "IGNORED" | "WARNINGS_IGNORED" | "DELETED";

export interface ReviewQueueCounts {
  pending: number;
  excluded: number;
  warningsIgnored: number;
  deleted: number;
}

export const getReviewQueueCounts = (): Promise<ReviewQueueCounts> => {
  return getJSON<ReviewQueueCounts>("/review-queue/counts", "Failed to fetch review queue counts");
};

export const getReviewQueue = (
  status: ReviewStatusType = "PENDING"
): Promise<{
  status: string;
  transactions: BankTransaction[];
  expenses: Expense[];
  invoices?: Invoice[];
  booksClosedDate?: string;
}> => {
  return getJSON(
    `/review-queue?status=${encodeURIComponent(status)}`,
    "Failed to fetch review queue"
  );
};

export const resolveReviewItems = (
  action: "allow" | "pending" | "ignore_warnings" | "restore_warnings" | "delete",
  transactionIds: number[],
  expenseIds: number[],
  invoiceIds: number[] = []
): Promise<{
  status: string;
  rolledBack?: boolean;
  booksClosedDate?: string;
  autoApproved?: number;
  affected?: GroupItem[];
}> => {
  return postJSON(
    "/review-queue/resolve",
    { action, transactionIds, expenseIds, invoiceIds },
    "Failed to resolve items"
  );
};

export const batchCategorizeItems = (
  transactionIds: number[],
  expenseIds: number[],
  categoryId: number,
  invoiceIds: number[] = []
): Promise<{ status: string; message?: string; count: number }> => {
  return postJSON(
    "/review-queue/batch-categorize",
    { transactionIds, expenseIds, invoiceIds, categoryId },
    "Failed to batch categorize items"
  );
};

export const getAuditLogs = (): Promise<PeriodAuditLog[]> => {
  return getJSON<PeriodAuditLog[]>("/settings/audit-logs", "Failed to fetch audit logs");
};

function buildActivityAuditLogQuery(filters?: ActivityAuditLogFilters): URLSearchParams {
  const params = new URLSearchParams();
  if (!filters) return params;
  if (filters.page) params.set("page", String(filters.page));
  if (filters.limit) params.set("limit", String(filters.limit));
  if (filters.search?.trim()) params.set("search", filters.search.trim());
  if (filters.category && filters.category !== "ALL") params.set("category", filters.category);
  if (filters.action && filters.action !== "ALL") params.set("action", filters.action);
  if (filters.outcome && filters.outcome !== "ALL") params.set("outcome", filters.outcome);
  if (filters.entityType && filters.entityType !== "ALL") params.set("entityType", filters.entityType);
  if (filters.startDate) params.set("startDate", filters.startDate);
  if (filters.endDate) params.set("endDate", filters.endDate);
  return params;
}

export const getActivityAuditLogs = (
  filters?: ActivityAuditLogFilters
): Promise<ActivityAuditLogsResponse> => {
  const qs = buildActivityAuditLogQuery(filters).toString();
  const path = qs ? `/audit-logs?${qs}` : "/audit-logs";
  return getJSON<ActivityAuditLogsResponse>(path, "Failed to fetch activity audit logs");
};

export const getActivityAuditLogDetail = (id: number): Promise<ActivityAuditLog> => {
  return getJSON<ActivityAuditLog>(`/audit-logs/${id}`, "Failed to fetch audit log detail");
};

export const getRecordAuditHistory = (
  entityType: RecordAuditEntityType,
  entityId: number
): Promise<RecordAuditHistoryResponse> => {
  return getJSON<RecordAuditHistoryResponse>(
    `/audit-logs/record/${entityType}/${entityId}`,
    "Failed to fetch record audit history"
  );
};

export const getActivityAuditLogsExportUrl = (
  filters?: ActivityAuditLogFilters,
  format: "json" | "csv" = "json"
): string => {
  const params = buildActivityAuditLogQuery({ ...filters, page: undefined, limit: undefined });
  params.set("format", format);
  return buildUrl("/audit-logs/export", params);
};

export const getAvailableTaxYears = async (): Promise<number[]> => {
  const res = await getJSON<{ years: number[] }>("/reports/available-tax-years", "Failed to load available tax years");
  return res.years || [new Date().getFullYear()];
};

export const undoActivityAuditLog = (id: number): Promise<UndoAuditLogResponse> => {
  return postJSON<UndoAuditLogResponse>(`/audit-logs/${id}/undo`, {}, "Failed to undo action");
};

export const getDatabaseSnapshots = (): Promise<DatabaseSnapshotsResponse> => {
  return getJSON<DatabaseSnapshotsResponse>("/snapshots", "Failed to load database snapshots");
};

export const createDatabaseSnapshot = (label?: string): Promise<DatabaseSnapshot> => {
  return postJSON<DatabaseSnapshot>("/snapshots", { label }, "Failed to create database snapshot");
};

export const restoreDatabaseSnapshot = (
  id: number
): Promise<{ status: string; message?: string; restoredSnapshotId: number; safetySnapshotId?: number }> => {
  return postJSON(`/snapshots/${id}/restore`, {}, "Failed to restore database snapshot");
};

export const deleteDatabaseSnapshot = (id: number): Promise<{ status: string }> => {
  return deleteJSON<{ status: string }>(`/snapshots/${id}`, "Failed to delete snapshot");
};

export const updateSnapshotConfig = (config: SnapshotConfig): Promise<SnapshotConfig> => {
  return patchJSON<SnapshotConfig>("/snapshots/config", config, "Failed to update snapshot settings");
};

export const getDatabaseSnapshotDownloadUrl = (id: number): string => {
  return buildUrl(`/snapshots/${id}/download`);
};

// ---------------------------------------------------------
// Closing readiness & item exclusion
// ---------------------------------------------------------

export function getClosePreflight(date: string): Promise<ClosePreflight> {
  return getJSON<ClosePreflight>(`/settings/close-preflight?date=${encodeURIComponent(date)}`);
}

export function previewExclusion(
  type: "transaction" | "expense" | "invoice",
  id: number
): Promise<ExcludePreview> {
  return postJSON("/items/exclude-preview", { type, id });
}

export function excludeItem(
  type: "transaction" | "expense" | "invoice",
  id: number,
  reason: ExclusionReason,
  note: string,
  unlinkOnly?: boolean
): Promise<{ status: string; affected: GroupItem[] }> {
  return postJSON("/items/exclude", { type, id, reason, note, unlinkOnly });
}

export function restoreItem(
  type: "transaction" | "expense" | "invoice",
  id: number
): Promise<{ status: string; affected: GroupItem[] }> {
  return postJSON("/items/restore", { type, id });
}

export function restoreItems(
  items: Array<{ type: "transaction" | "expense" | "invoice"; id: number }>
): Promise<{ status: string; affected: GroupItem[] }> {
  return postJSON("/items/restore-bulk", { items });
}

export function previewBulkExclusion(
  items: Array<{ type: "transaction" | "expense" | "invoice"; id: number }>
): Promise<ExcludePreview> {
  return postJSON("/items/exclude-bulk-preview", { items });
}

export function excludeItems(
  items: Array<{ type: "transaction" | "expense" | "invoice"; id: number }>,
  reason: ExclusionReason,
  note: string,
  unlinkOnly?: boolean
): Promise<{ status: string; affected: GroupItem[] }> {
  return postJSON("/items/exclude-bulk", { items, reason, note, unlinkOnly });
}

export function deleteItemsBulk(
  items: Array<{ type: "transaction" | "expense" | "invoice"; id: number }>
): Promise<{ status: string; deletedCount: number; affected: GroupItem[] }> {
  return postJSON("/items/delete-bulk", { items });
}

export function restoreDeletedItems(
  items: Array<{ type: "transaction" | "expense" | "invoice"; id: number }>
): Promise<{ status: string; restoredCount: number; affected: GroupItem[] }> {
  return postJSON("/items/restore-deleted", { items });
}

export function moveDeletedToExcluded(
  items: Array<{ type: "transaction" | "expense" | "invoice"; id: number }>,
  reason: ExclusionReason,
  note: string
): Promise<{ status: string; movedCount: number; affected: GroupItem[] }> {
  return postJSON("/items/move-to-excluded", { items, reason, note });
}

export function deleteItemsPermanent(
  items: Array<{ type: "transaction" | "expense" | "invoice"; id: number }>
): Promise<{ status: string; deletedCount: number }> {
  return postJSON("/items/delete-permanent", { items });
}

// ---------------------------------------------------------
// Automated Bank Rules (3-Tier Engine)
// ---------------------------------------------------------

export function getBankRules(scope?: RuleScope): Promise<BankRule[]> {
  const path = scope ? `/rules?scope=${encodeURIComponent(scope)}` : "/rules";
  return getJSON(path);
}

export interface RuleSuggestion {
  ruleScope?: RuleScope;
  payeeKeyword: string;
  suggestedName: string;
  categoryAccountId: number;
  categoryName: string;
  categoryCode: string;
  matchingTxCount: number;
  sampleDescription: string;
}

export interface BankFeedRuleSuggestion {
  ruleScope: "BANK_FEED";
  accountId: string;
  institution?: string;
  accountSubType?: string;
  targetChartAccountId?: number;
  currentAccountName?: string;
  suggestedName: string;
}

export interface LineItemRuleSuggestion {
  ruleScope: "EXPENSE_LINE_ITEM";
  itemKeyword: string;
  vendor?: string;
  suggestedName: string;
  categoryAccountId: number;
  categoryName: string;
  categoryCode: string;
  matchingCount: number;
}

export function getBankRuleSuggestions(): Promise<{
  suggestions: RuleSuggestion[];
  bankFeedSuggestions?: BankFeedRuleSuggestion[];
  lineItemSuggestions?: LineItemRuleSuggestion[];
}> {
  return getJSON("/rules/suggestions");
}

export function getBankRule(id: number): Promise<BankRule> {
  return getJSON(`/rules/${id}`);
}

export interface CreateBankRulePayload {
  name: string;
  priority?: number;
  active?: boolean;
  ruleScope?: RuleScope;
  continueMatching?: boolean;
  matchLogic?: "AND" | "OR";
  conditions: RuleCondition[];
  targetChartAccountId?: number | null;
  normalizedAccountName?: string;
  invertCsvSign?: boolean;
  targetRecordType?: RuleTargetRecordType;
  categoryAccountId?: number | null;
  renamedVendor?: string;
  vendorId?: number | null;
  isTransfer?: boolean;
  transferAccountId?: number | null;
  splits?: RuleSplitSpec[];
  markPersonalDraw?: boolean;
  vendorFilter?: string;
  normalizedItemName?: string;
  markLinePersonal?: boolean;
  markLineTaxExempt?: boolean;
  autoConfirm?: boolean;
  autoExclude?: boolean;
  exclusionReason?: string;
  notes?: string;
  applyImmediately?: boolean;
}

export type UpdateBankRulePayload = Partial<CreateBankRulePayload> & {
  clearCategory?: boolean;
  clearTargetAccount?: boolean;
  clearTransferAccount?: boolean;
  clearVendor?: boolean;
};

export function createBankRule(data: CreateBankRulePayload): Promise<{ rule: BankRule; appliedCount: number }> {
  return postJSON("/rules", data);
}

export function updateBankRule(
  id: number,
  data: UpdateBankRulePayload
): Promise<{ rule: BankRule; appliedCount: number }> {
  return patchJSON(`/rules/${id}`, data);
}

export function deleteBankRule(id: number): Promise<{ status: string; message: string }> {
  return deleteJSON(`/rules/${id}`);
}

export function reorderBankRules(ruleIds: number[]): Promise<{ status: string; message: string }> {
  return postJSON("/rules/reorder", ruleIds);
}

export function applyAllBankRules(options?: {
  scope?: string;
  overwriteExisting?: boolean;
}): Promise<{
  status: string;
  appliedCount: number;
  statementsUpdated?: number;
  transactionsUpdated?: number;
  expensesUpdated?: number;
  lineItemsUpdated?: number;
  message: string;
}> {
  return postJSON("/rules/apply-all", options || {});
}

export function previewBankRule(data: {
  ruleScope?: RuleScope;
  targetRecordType?: RuleTargetRecordType;
  vendorFilter?: string;
  matchLogic: "AND" | "OR";
  conditions: RuleCondition[];
}): Promise<RulePreviewResult> {
  return postJSON("/rules/preview", data);
}

// ---------------------------------------------------------
// Invoicing & Receivable Matching
// ---------------------------------------------------------

export function getInvoices(params?: {
  status?: string;
  search?: string;
  year?: number;
  startDate?: string;
  endDate?: string;
}): Promise<InvoicesResponse> {
  const query = new URLSearchParams();
  if (params?.status) query.append("status", params.status);
  if (params?.search) query.append("search", params.search);
  if (params?.year) query.append("year", String(params.year));
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  const path = query.toString() ? `/invoices?${query.toString()}` : "/invoices";
  return getJSON<InvoicesResponse>(path);
}

export function getInvoice(id: number): Promise<{ status: string; invoice: Invoice }> {
  return getJSON(`/invoices/${id}`);
}

export function createInvoice(
  input: CreateInvoiceInput
): Promise<{ status: string; invoice: Invoice }> {
  return postJSON("/invoices", input);
}

export function updateInvoice(
  id: number,
  input: Partial<CreateInvoiceInput>
): Promise<{ status: string; invoice: Invoice }> {
  return patchJSON(`/invoices/${id}`, input);
}

export function deleteInvoice(id: number): Promise<{ status: string }> {
  return deleteJSON(`/invoices/${id}`);
}

export function matchInvoicePayment(
  invoiceId: number,
  bankTransactionId: number,
  options?: {
    depositAccountId?: number;
    feeAmount?: number;
    grossAmount?: number;
    paidDate?: string;
    paymentMethod?: string;
    notes?: string;
  }
): Promise<{ status: string; invoice: Invoice; message: string }> {
  return postJSON(`/invoices/${invoiceId}/match-payment`, {
    bankTransactionId,
    ...options,
  });
}

export function createInvoiceCreditMemo(
  invoiceId: number,
  payload: { amount: number; creditDate?: string; reason?: string }
): Promise<{ status: string; invoice: Invoice }> {
  return postJSON(`/invoices/${invoiceId}/credit-memo`, payload);
}

export function writeOffInvoiceBadDebt(
  invoiceId: number,
  payload?: { amount?: number; writeOffDate?: string; reason?: string }
): Promise<{ status: string; invoice: Invoice }> {
  return postJSON(`/invoices/${invoiceId}/write-off`, payload || {});
}

export function markInvoicePaidCash(
  invoiceId: number,
  payload?: { paidDate?: string; notes?: string }
): Promise<{ status: string; invoice: Invoice; message: string }> {
  return postJSON(`/invoices/${invoiceId}/pay-cash`, payload || {});
}

export function linkExpenseToInvoice(
  expenseId: number,
  invoiceId: number
): Promise<{ status: string; expenseId: number; invoiceId: number }> {
  return postJSON("/reconciliation/link-expense-invoice", { expenseId, invoiceId });
}

export function unlinkExpenseFromInvoice(
  expenseId: number
): Promise<{ status: string; expenseId: number }> {
  return postJSON("/reconciliation/unlink-expense-invoice", { expenseId });
}

export function unmatchInvoicePayment(
  invoiceId: number,
  opts?: { paymentId?: number; unmatchAll?: boolean }
): Promise<{ status: string; invoice: Invoice }> {
  return postJSON(`/invoices/${invoiceId}/unmatch-payment`, opts ?? {});
}

export function getInvoiceCandidates(
  invoiceId: number
): Promise<{ status: string; candidates: ScoredDepositCandidate[] }> {
  return getJSON(`/invoices/${invoiceId}/candidates`);
}

// ---------------------------------------------------------
// Client Demo Sandbox Controls
// ---------------------------------------------------------

export interface DemoDatasetStatus {
  active: boolean;
  counts: {
    statements: number;
    transactions: number;
    expenses: number;
    receipts: number;
    invoices: number;
  };
}

export function getDemoStatus(): Promise<DemoDatasetStatus> {
  return getJSON("/demo/status");
}

export function seedDemoData(): Promise<{ status: string; demo: DemoDatasetStatus }> {
  return postJSON("/demo/seed", {});
}

export function resetDemoData(): Promise<{ status: string; demo: DemoDatasetStatus }> {
  return postJSON("/demo/reset", {});
}

export function removeDemoData(): Promise<{ status: string; demo: DemoDatasetStatus }> {
  return postJSON("/demo/remove", {});
}

// ---------------------------------------------------------
// Phase 2: Vendors, Customers, Retainers, Bill Pay & Statement Reconciliation
// ---------------------------------------------------------

export function getVendors(params?: { activeOnly?: boolean; q?: string }): Promise<{ vendors: Vendor[] }> {
  const qs = new URLSearchParams();
  if (params?.activeOnly) qs.set("activeOnly", "true");
  if (params?.q) qs.set("q", params.q);
  const path = qs.toString() ? `/vendors?${qs.toString()}` : "/vendors";
  return getJSON(path, "Failed to load vendors");
}

export function createVendor(payload: Partial<Vendor>): Promise<{ vendor: Vendor }> {
  return postJSON("/vendors", payload, "Failed to create vendor");
}

export function updateVendor(id: number, payload: Partial<Vendor> & { clearDefaultAccount?: boolean }): Promise<{ vendor: Vendor }> {
  return patchJSON(`/vendors/${id}`, payload, "Failed to update vendor");
}

export async function uploadVendorW9(vendorId: number, file: File): Promise<{ vendor: Vendor }> {
  const formData = new FormData();
  formData.append("file", file);
  return requestJSON<{ vendor: Vendor }>(
    `/vendors/${vendorId}/w9`,
    { method: "POST", body: formData },
    { fallbackError: "Failed to upload vendor W-9", timeoutMs: UPLOAD_TIMEOUT_MS }
  );
}

export function deleteVendor(id: number): Promise<{ message: string }> {
  return deleteJSON(`/vendors/${id}`, "Failed to delete vendor");
}

export function getCustomers(params?: { activeOnly?: boolean; q?: string }): Promise<{ customers: Customer[] }> {
  const qs = new URLSearchParams();
  if (params?.activeOnly) qs.set("activeOnly", "true");
  if (params?.q) qs.set("q", params.q);
  const path = qs.toString() ? `/customers?${qs.toString()}` : "/customers";
  return getJSON(path, "Failed to load customers");
}

export function createCustomer(payload: Partial<Customer>): Promise<{ customer: Customer }> {
  return postJSON("/customers", payload, "Failed to create customer");
}

export function updateCustomer(id: number, payload: Partial<Customer> & { clearDefaultAccount?: boolean }): Promise<{ customer: Customer }> {
  return patchJSON(`/customers/${id}`, payload, "Failed to update customer");
}

export function deleteCustomer(id: number): Promise<{ message: string }> {
  return deleteJSON(`/customers/${id}`, "Failed to delete customer");
}

export function syncCounterpartiesFromHistory(): Promise<{
  createdVendors: number;
  linkedExpenses: number;
  createdCustomers: number;
  linkedInvoices: number;
}> {
  return postJSON("/counterparties/sync", {}, "Failed to sync counterparties");
}

export function getCustomerRetainers(params?: { customerId?: number; status?: string }): Promise<{ retainers: CustomerRetainer[] }> {
  const qs = new URLSearchParams();
  if (params?.customerId) qs.set("customerId", String(params.customerId));
  if (params?.status) qs.set("status", params.status);
  const path = qs.toString() ? `/retainers?${qs.toString()}` : "/retainers";
  return getJSON(path, "Failed to load customer retainers");
}

export function createCustomerRetainer(payload: {
  retainerNumber?: string;
  customerId: number;
  depositAccountId: number;
  bankTransactionId?: number;
  receivedDate: string;
  amount: number;
  paymentMethod?: string;
  notes?: string;
}): Promise<{ retainer: CustomerRetainer }> {
  return postJSON("/retainers", payload, "Failed to record customer retainer");
}

export function applyCustomerRetainerToInvoice(
  retainerId: number,
  payload: { invoiceId: number; appliedDate?: string; amount: number }
): Promise<{ retainer: CustomerRetainer; invoice: Invoice }> {
  return postJSON(`/retainers/${retainerId}/apply`, payload, "Failed to apply customer retainer");
}

export function voidCustomerRetainer(retainerId: number): Promise<{ retainer: CustomerRetainer }> {
  return postJSON(`/retainers/${retainerId}/void`, {}, "Failed to void customer retainer");
}

export function getUnpaidBills(params?: { vendorId?: number; vendorName?: string }): Promise<{ bills: Expense[] }> {
  const qs = new URLSearchParams();
  if (params?.vendorId) qs.set("vendorId", String(params.vendorId));
  if (params?.vendorName) qs.set("vendorName", params.vendorName);
  const path = qs.toString() ? `/bills/unpaid?${qs.toString()}` : "/bills/unpaid";
  return getJSON(path, "Failed to load unpaid bills");
}

export function getBillPayments(vendorId?: number): Promise<{ billPayments: BillPayment[] }> {
  const path = vendorId ? `/bill-payments?vendorId=${vendorId}` : "/bill-payments";
  return getJSON(path, "Failed to load bill payments");
}

export function createBillPayment(payload: {
  paymentNumber?: string;
  vendorId?: number;
  vendorName?: string;
  paymentAccountId: number;
  bankTransactionId?: number;
  paidDate: string;
  paymentMethod?: string;
  checkNumber?: string;
  notes?: string;
  allocations: Array<{ expenseId: number; amountApplied: number; discountApplied?: number }>;
}): Promise<{ billPayment: BillPayment }> {
  return postJSON("/bill-payments", payload, "Failed to create bill payment");
}

export function voidBillPayment(id: number): Promise<{ billPayment: BillPayment }> {
  return postJSON(`/bill-payments/${id}/void`, {}, "Failed to void bill payment");
}

export function getReconciliationWorkspace(
  chartAccountId: number,
  statementDate?: string
): Promise<ReconciliationWorkspaceResponse> {
  const qs = new URLSearchParams({ chartAccountId: String(chartAccountId) });
  if (statementDate) qs.set("statementDate", statementDate);
  return getJSON(`/reconciliations/workspace?${qs.toString()}`, "Failed to load reconciliation workspace");
}

export function listStatementReconciliations(chartAccountId?: number): Promise<{ reconciliations: StatementReconciliation[] }> {
  const path = chartAccountId ? `/reconciliations?chartAccountId=${chartAccountId}` : "/reconciliations";
  return getJSON(path, "Failed to list statement reconciliations");
}

export function saveStatementReconciliation(payload: {
  chartAccountId: number;
  bankStatementId?: number;
  statementDate: string;
  beginningBalance?: number;
  endingBalance: number;
  clearedTransactionIds: number[];
  status?: "IN_PROGRESS" | "COMPLETED";
  notes?: string;
}): Promise<{ reconciliation: StatementReconciliation }> {
  return postJSON("/reconciliations", payload, "Failed to save statement reconciliation");
}

export function reopenStatementReconciliation(id: number): Promise<{ reconciliation: StatementReconciliation }> {
  return postJSON(`/reconciliations/${id}/reopen`, {}, "Failed to reopen statement reconciliation");
}

export function settleProcessorClearing(payload: {
  sourceAccountId?: number;
  destinationAccountId?: number;
  bankTransactionId?: number;
  settlementDate?: string;
  netDepositAmount?: number;
  feeAmount?: number;
  feeAccountId?: number;
  description?: string;
}): Promise<{ status: string; bankTransaction: BankTransaction; feeExpense?: Expense }> {
  return postJSON("/reconciliation/settle-clearing", payload, "Failed to settle clearing funds");
}

// ---------------------------------------------------------
// Phase 3: Accrual Schedules, Fixed Assets & Loan Amortization
// ---------------------------------------------------------

export function getAccrualSchedules(type?: string): Promise<{
  schedules: AccrualSchedule[];
  waterfall: AccrualWaterfallSummary;
}> {
  const path = type ? `/accruals?type=${encodeURIComponent(type)}` : "/accruals";
  return getJSON(path, "Failed to load accrual schedules");
}

export function createAccrualSchedule(payload: {
  scheduleType: "PREPAID_EXPENSE" | "DEFERRED_REVENUE";
  name: string;
  sourceType?: string;
  sourceId?: number;
  totalAmount: number;
  startDate: string;
  endDate: string;
  method?: "STRAIGHT_LINE_MONTHLY" | "DAILY_PRO_RATA";
  balanceAccountId?: number;
  recognitionAccountId?: number;
  reclassifySource?: boolean;
  notes?: string;
}): Promise<{ schedule: AccrualSchedule }> {
  return postJSON("/accruals", payload, "Failed to create accrual schedule");
}

export function postDueAccruals(throughDate: string): Promise<{
  status: string;
  throughDate: string;
  postedPeriods: number;
  reversedEntries: number;
  totalPosted: number;
}> {
  return postJSON(`/accruals/post-due?throughDate=${encodeURIComponent(throughDate)}`, { throughDate }, "Failed to post due accruals");
}

export function cancelAccrualSchedule(id: number): Promise<{ schedule: AccrualSchedule }> {
  return postJSON(`/accruals/${id}/cancel`, {}, "Failed to cancel accrual schedule");
}

export function getFixedAssets(): Promise<{ assets: FixedAsset[]; summary: FixedAssetSummary }> {
  return getJSON("/fixed-assets", "Failed to load fixed assets");
}

export function createFixedAsset(payload: {
  name: string;
  assetClass?: string;
  sourceExpenseId?: number;
  purchaseDate: string;
  placedInServiceDate: string;
  costBasis: number;
  salvageValue?: number;
  bookMethod?: "STRAIGHT_LINE" | "DOUBLE_DECLINING";
  bookUsefulLifeMonths?: number;
  taxMethod?: string;
  section179Amount?: number;
  bonusDeprPct?: number;
  capitalizeFromExpense?: boolean;
  notes?: string;
}): Promise<{ asset: FixedAsset }> {
  return postJSON("/fixed-assets", payload, "Failed to register fixed asset");
}

export function postMonthlyAssetDepreciation(throughDate: string): Promise<{
  status: string;
  throughDate: string;
  entriesPosted: number;
  totalBookDepr: number;
  totalTaxDepr: number;
}> {
  return postJSON(`/fixed-assets/post-depreciation?throughDate=${encodeURIComponent(throughDate)}`, { throughDate }, "Failed to post depreciation");
}

export function disposeFixedAsset(
  id: number,
  payload: { disposalDate: string; proceeds: number; depositAccountId?: number }
): Promise<{ status: string; asset: FixedAsset }> {
  return postJSON(`/fixed-assets/${id}/dispose`, payload, "Failed to dispose fixed asset");
}

export function getLoans(): Promise<{ loans: LoanAccount[] }> {
  return getJSON("/loans", "Failed to load loans");
}

export function createLoan(payload: {
  name: string;
  lenderName?: string;
  chartAccountId?: number;
  interestAccountId?: number;
  paymentBankAccountId?: number;
  originalPrincipal: number;
  annualInterestRatePct?: number;
  annualInterestRateBps?: number;
  termMonths: number;
  startDate: string;
  firstPaymentDate?: string;
  monthlyPayment?: number;
  notes?: string;
}): Promise<{ loan: LoanAccount }> {
  return postJSON("/loans", payload, "Failed to create loan");
}

export function recordLoanPayment(
  lineId: number,
  payload?: { paymentBankAccountId?: number; bankTransactionId?: number; paidDate?: string }
): Promise<{ status: string; line: LoanScheduleLine }> {
  return postJSON(`/loans/lines/${lineId}/pay`, payload || {}, "Failed to record loan payment");
}

export function deleteLoan(id: number): Promise<{ message: string }> {
  return deleteJSON(`/loans/${id}`, "Failed to delete loan");
}

// ---------------------------------------------------------
// Phase 4: Multi-Entity Tax Helper (1065 / 1120-S / 1120 / Schedule C & M-1)
// ---------------------------------------------------------

export async function getEntityTaxSummary(params?: {
  year?: number;
  entityType?: string;
  taxMethod?: string;
}): Promise<EntityTaxSummaryReport> {
  const qs = new URLSearchParams();
  if (params?.year) qs.set("year", String(params.year));
  if (params?.entityType) qs.set("entityType", params.entityType);
  if (params?.taxMethod) qs.set("taxMethod", params.taxMethod);
  const path = qs.toString() ? `/reports/tax-summary?${qs.toString()}` : "/reports/tax-summary";
  const data = await getJSON<{ report: EntityTaxSummaryReport }>(path, "Failed to load tax summary");
  return data.report;
}

// ---------------------------------------------------------
// Sales Tax Rates & Sales Tax Liability Report
// ---------------------------------------------------------

export async function getTaxRates(params?: { activeOnly?: boolean }): Promise<TaxRate[]> {
  const qs = new URLSearchParams();
  if (params?.activeOnly) qs.set("activeOnly", "true");
  const path = qs.toString() ? `/tax-rates?${qs.toString()}` : "/tax-rates";
  const data = await getJSON<{ taxRates?: TaxRate[] }>(path, "Failed to load tax rates");
  return data.taxRates || [];
}

export async function createTaxRate(input: {
  name: string;
  code: string;
  jurisdiction: string;
  agency?: string;
  ratePercent: number;
  isCompound?: boolean;
  taxPayableAccountId?: number | null;
  isTaxExempt?: boolean;
  active?: boolean;
}): Promise<TaxRate> {
  const data = await postJSON<{ taxRate: TaxRate }>("/tax-rates", input);
  return data.taxRate;
}

export async function updateTaxRate(
  id: number,
  input: Partial<{
    name: string;
    code: string;
    jurisdiction: string;
    agency: string;
    ratePercent: number;
    isCompound: boolean;
    taxPayableAccountId: number | null;
    isTaxExempt: boolean;
    active: boolean;
  }>
): Promise<TaxRate> {
  const data = await patchJSON<{ taxRate: TaxRate }>(`/tax-rates/${id}`, input);
  return data.taxRate;
}

export async function deleteTaxRate(id: number): Promise<void> {
  await deleteJSON<unknown>(`/tax-rates/${id}`);
}

export async function getSalesTaxLiabilityReport(params?: {
  startDate?: string;
  endDate?: string;
  basis?: "ACCRUAL" | "CASH";
}): Promise<SalesTaxLiabilityReport> {
  const qs = new URLSearchParams();
  if (params?.startDate) qs.set("startDate", params.startDate);
  if (params?.endDate) qs.set("endDate", params.endDate);
  if (params?.basis) qs.set("basis", params.basis);
  const path = qs.toString() ? `/reports/sales-tax-liability?${qs.toString()}` : "/reports/sales-tax-liability";
  const data = await getJSON<{ report: SalesTaxLiabilityReport }>(
    path,
    "Failed to load sales tax liability report"
  );
  return data.report;
}

// ---------------------------------------------------------
// Unified Document Vault
// ---------------------------------------------------------

export async function getDocuments(filters?: {
  q?: string;
  documentType?: string;
  status?: string;
  tag?: string;
  startDate?: string;
  endDate?: string;
}): Promise<DocumentVaultItem[]> {
  const qs = new URLSearchParams();
  if (filters?.q) qs.set("q", filters.q);
  if (filters?.documentType && filters.documentType !== "ALL") {
    qs.set("documentType", filters.documentType);
  }
  if (filters?.status && filters.status !== "ALL") qs.set("status", filters.status);
  if (filters?.tag) qs.set("tag", filters.tag);
  if (filters?.startDate) qs.set("startDate", filters.startDate);
  if (filters?.endDate) qs.set("endDate", filters.endDate);
  const path = qs.toString() ? `/documents?${qs.toString()}` : "/documents";
  const data = await getJSON<{ documents?: DocumentVaultItem[] }>(path, "Failed to load documents");
  return data.documents || [];
}

export async function updateDocumentMeta(
  source: string,
  id: number,
  payload: { tags?: string; documentType?: string }
): Promise<Receipt> {
  const data = await patchJSON<{ receipt: Receipt }>(`/documents/${source}/${id}`, payload);
  return data.receipt;
}

// ---------------------------------------------------------
// Recurring Templates Scheduler
// ---------------------------------------------------------

export async function getRecurringTemplates(): Promise<RecurringTemplate[]> {
  const data = await getJSON<{ templates?: RecurringTemplate[] }>(
    "/recurring",
    "Failed to load recurring templates"
  );
  return data.templates || [];
}

export async function createRecurringTemplate(input: {
  name: string;
  entityType: "INVOICE" | "BILL" | "JOURNAL_ENTRY";
  frequency: "WEEKLY" | "BIWEEKLY" | "MONTHLY" | "QUARTERLY" | "ANNUALLY";
  intervalCount?: number;
  startDate: string;
  endDate?: string | null;
  autoPost: boolean;
  templateJson: string;
}): Promise<RecurringTemplate> {
  const data = await postJSON<{ template: RecurringTemplate }>("/recurring", input);
  return data.template;
}

export async function updateRecurringTemplate(
  id: number,
  input: Partial<{
    name: string;
    frequency: string;
    intervalCount: number;
    endDate: string | null;
    nextRunDate: string;
    autoPost: boolean;
    active: boolean;
    templateJson: string;
  }>
): Promise<RecurringTemplate> {
  const data = await patchJSON<{ template: RecurringTemplate }>(`/recurring/${id}`, input);
  return data.template;
}

export async function deleteRecurringTemplate(id: number): Promise<void> {
  await deleteJSON<unknown>(`/recurring/${id}`);
}

export async function runDueRecurringTemplates(asOfDate?: string): Promise<{
  generated: number;
  skippedClosed: number;
}> {
  return postJSON<{ generated: number; skippedClosed: number }>("/recurring/run-due", {
    ...(asOfDate ? { asOfDate } : {}),
  });
}

// ---------------------------------------------------------
// Phase 5 Extensions: Loan Payoff & Open-Period Reversals / Edits
// ---------------------------------------------------------

export async function payoffLoan(
  loanId: number,
  payload: {
    payoffDate: string;
    prepayInterest?: number;
    prepayPenalty?: number;
    penaltyAccountId?: number | null;
    paymentBankAccountId?: number;
    bankTransactionId?: number | null;
    notes?: string;
  }
): Promise<{ loan: LoanAccount; journalEntry?: JournalEntry }> {
  return postJSON<{ loan: LoanAccount; journalEntry?: JournalEntry }>(`/loans/${loanId}/payoff`, payload);
}

export async function reverseLoanPayment(lineId: number): Promise<LoanScheduleLine> {
  const data = await postJSON<{ line: LoanScheduleLine }>(`/loans/lines/${lineId}/reverse`, {});
  return data.line;
}

export async function updateLoan(
  loanId: number,
  updates: Partial<{ name: string; lenderName: string; notes: string; paymentBankAccountId: number }>
): Promise<LoanAccount> {
  const data = await patchJSON<{ loan: LoanAccount }>(`/loans/${loanId}`, updates);
  return data.loan;
}

export async function reverseAssetDepreciation(entryId: number): Promise<void> {
  await postJSON<unknown>(`/fixed-assets/depreciation/${entryId}/reverse`, {});
}

export async function updateFixedAsset(
  assetId: number,
  updates: Partial<{
    name: string;
    assetClass: string;
    notes: string;
    costBasis: number;
    salvageValue: number;
    bookMethod: string;
    taxMethod: string;
    placedInServiceDate: string;
  }>
): Promise<FixedAsset> {
  const data = await patchJSON<{ asset: FixedAsset }>(`/fixed-assets/${assetId}`, updates);
  return data.asset;
}

export async function deleteFixedAsset(assetId: number): Promise<void> {
  await deleteJSON<unknown>(`/fixed-assets/${assetId}`);
}

export async function reverseAccrualLine(lineId: number): Promise<void> {
  await postJSON<unknown>(`/accruals/lines/${lineId}/reverse`, {});
}

// ---------------------------------------------------------
// Phase C2: Migration & Saved Spreadsheet Mapping Profiles
// ---------------------------------------------------------

export async function getCsvMappingProfiles(): Promise<CsvMappingProfile[]> {
  const data = await requestJSON<{ profiles: CsvMappingProfile[] }>("/imports/mapping-profiles");
  return data.profiles || [];
}

export async function deleteCsvMappingProfile(id: number): Promise<void> {
  await deleteJSON<unknown>(`/imports/mapping-profiles/${id}`);
}

export async function previewImport(
  kind: MigrationImportKind,
  formData: FormData
): Promise<MigrationImportPreviewResponse> {
  return requestJSON<MigrationImportPreviewResponse>(
    `/imports/${kind}/preview`,
    {
      method: "POST",
      body: formData,
    },
    { timeoutMs: UPLOAD_TIMEOUT_MS }
  );
}

export async function commitImport(
  kind: MigrationImportKind,
  formData: FormData
): Promise<MigrationImportCommitResponse> {
  return requestJSON<MigrationImportCommitResponse>(
    `/imports/${kind}/commit`,
    {
      method: "POST",
      body: formData,
    },
    { timeoutMs: UPLOAD_TIMEOUT_MS }
  );
}

// ---------------------------------------------------------
// Phase C4: XLSX Report & Sub-Ledger Schedule Downloads
// ---------------------------------------------------------

export function getReportXLSXDownloadUrl(
  reportKey: string,
  params?: {
    startDate?: string;
    endDate?: string;
    asOf?: string;
    basis?: "ACCRUAL" | "CASH";
    year?: number;
  }
): string {
  const query = new URLSearchParams({ format: "xlsx" });
  if (params?.startDate) query.append("startDate", params.startDate);
  if (params?.endDate) query.append("endDate", params.endDate);
  if (params?.asOf) query.append("asOf", params.asOf);
  if (params?.basis) query.append("basis", params.basis);
  if (params?.year) query.append("year", String(params.year));
  return buildUrl(`/reports/${reportKey}/export`, query);
}

export function downloadReportXLSX(
  reportKey: string,
  params?: {
    startDate?: string;
    endDate?: string;
    asOf?: string;
    basis?: "ACCRUAL" | "CASH";
    year?: number;
  }
): void {
  const url = getReportXLSXDownloadUrl(reportKey, params);
  window.open(url, "_blank");
}

export function downloadFixedAssetsExport(format: "csv" | "xlsx"): void {
  const url = buildUrl("/fixed-assets/export", new URLSearchParams({ format }));
  window.open(url, "_blank");
}

export function downloadLoansExport(format: "csv" | "xlsx", loanId?: number): void {
  const q = new URLSearchParams({ format });
  if (loanId) q.append("loanId", String(loanId));
  const url = buildUrl("/loans/export", q);
  window.open(url, "_blank");
}
