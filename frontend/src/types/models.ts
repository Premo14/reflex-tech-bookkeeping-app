// ChartAccount represents a single entry in the Chart of Accounts.
// Uses standard 5-type structure: ASSET, LIABILITY, EQUITY, REVENUE, EXPENSE
export interface ChartAccount {
  id: number;
  code: string;        // e.g. "1010" — unique identifier
  name: string;        // e.g. "Checking Account"
  type: 'ASSET' | 'LIABILITY' | 'EQUITY' | 'REVENUE' | 'EXPENSE';
  parentId?: number;   // optional: nil = top-level, set = sub-account
  description: string;
  ofxAccountId?: string;
  scheduleCLine?: string;
  active: boolean;
  isDefault?: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface AppSetting {
  key: string;
  value: string;
  updatedAt: string;
}

export interface Receipt {
  id: number;
  expenseId?: number;
  documentUri: string;
  fileExt: string;
  fileHash?: string;
  createdAt: string;
}

export interface ExpenseBankTransaction {
  expenseId: number;
  bankTransactionId: number;
  // "suggested" = scoring system's best guess, not yet accepted by the user
  // "confirmed" = manually linked or auto-linked with high confidence
  status: "suggested" | "confirmed";
  createdAt: string;
  updatedAt: string;
}

export interface Expense {
  id: number;
  isManual: boolean;
  timestamp: string;
  vendor: string;
  description: string;
  amount: number;
  taxAmount: number;
  currencyCode: string;
  tender: string;
  notes?: string;
  status?: string;
  chartAccountId?: number;
  chartAccount?: ChartAccount;
  invoiceId?: number;
  invoice?: Invoice;
  bankTransactions?: BankTransaction[];
  receipts?: Receipt[];
  reconciliationStatus?: string;
  allocationStatus?: string;
  linkStatus?: string;
  reviewStatus?: string;
  exclusionReason?: string;
  exclusionNote?: string;
  hasSuggestions?: boolean;
  deletedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface LinkExpenseResponse {
  status: string
}

export interface MarkExpenseAsCashResponse {
  status: string
}

export interface BankTransaction {
  id: number;
  isManual: boolean;
  bankStatementId?: number;
  chartAccountId?: number;
  chartAccount?: ChartAccount;
  categoryAccountId?: number;
  category?: ChartAccount;
  date: string;
  description: string;
  amount: number;
  transactionType: string;
  fitId: string;
  allocationStatus?: string;
  linkStatus?: string;
  reconciliationStatus?: string;
  reviewStatus: string;
  exclusionReason?: string;
  exclusionNote?: string;
  hasSuggestions?: boolean;
  suggestedExpenseId?: number;
  deletedAt?: string;
  notes?: string;
  expenses?: Expense[];
}

export interface BankStatement {
  id: number;
  documentUri: string;
  fileExt: string;
  accountId: string;
  bankId: string;
  startDate: string;
  endDate: string;
  endingBalance?: number;
  balanceAsOf?: string;
  chartAccountId?: number;
  chartAccount?: ChartAccount;
  createdAt: string;
  updatedAt: string;
}

export interface LedgerSummary {
  totalIncome: number;
  totalDeposits?: number;
  totalDebits: number;
  totalExpenses: number;
  netCashflow: number;
  netIncome?: number;
  totalTax?: number;
  transactionCount: number;
  expenseCount: number;
  unlinkedTxCount: number;
  unlinkedExpCount: number;
}

export interface PLLine {
  accountCode: string;
  accountName: string;
  total: number;
}

export interface ProfitLossReport {
  startDate: string;
  endDate: string;
  revenue: PLLine[];
  totalRevenue: number;
  expenses: PLLine[];
  totalExpenses: number;
  netIncome: number;
  netMarginPercent?: number;
  totalTax?: number;
  uncategorizedTxCount: number;
  uncategorizedExpCount: number;
  excludedTxCount: number;
  excludedTxTotal: number;
  excludedExpCount: number;
  excludedExpTotal: number;
}

// Input for creating a new expense manually (no file upload)
export interface CreateExpenseInput {
  timestamp: string;      // ISO datetime string
  vendor: string;
  description: string;
  amount: number;
  tender: string;
  chartAccountId?: number; // optional COA category
  notes?: string;          // optional notes
}

// Input for creating a new bank transaction manually (no OFX import)
export interface CreateTransactionInput {
  date: string;                // ISO datetime string
  description: string;
  amount: number;
  transactionType: string;
  chartAccountId: number;      // Required Bank/Card account (ASSET or LIABILITY)
  categoryAccountId?: number;  // Optional category (EXPENSE or REVENUE)
  notes?: string;              // optional notes
}

// Returned by GET /transactions/:id — separates confirmed from suggested expense links, plus linked invoice for deposits
export interface TransactionDetailResponse {
  transaction: BankTransaction;
  confirmedExpenses: Expense[];
  suggestedExpenses: Expense[];
  suggestedExpenseCandidates?: ScoredExpenseCandidate[];
  linkedInvoice?: Invoice | null;
  suggestedInvoices?: Invoice[];
}

// Returned by GET /expenses/:id — separates confirmed from suggested transaction links
export interface ExpenseDetailResponse {
  expense: Expense;
  confirmedTransactions: BankTransaction[];
  suggestedTransactions: BankTransaction[];
  suggestedTransactionCandidates?: ScoredTransactionCandidate[];
}

export interface TransactionFilters {
  startDate?: string;
  endDate?: string;
  accountId?: number;
  search?: string;
  status?: string;
  sortBy?: string;
  sortOrder?: "asc" | "desc";
  page?: number;
  limit?: number;
}

export interface ExpenseFilters {
  startDate?: string;
  endDate?: string;
  accountId?: number;
  search?: string;
  status?: string;
  sortBy?: string;
  sortOrder?: "asc" | "desc";
  page?: number;
  limit?: number;
}

export interface FlaggedItems {
  transactions: BankTransaction[]
  expenses: Expense[]
}

export interface FlaggedItemsFilters {
  startDate?: string;
  endDate?: string;
}

export interface FileUploadResponse {
  status: string;
  queued?: boolean;
}

export interface AIModelState {
  name: string;
  role: "vision" | "text" | string;
  installed: boolean;
  pulling: boolean;
  percent: number;
  status?: string;
  total: number;
  completed: number;
}

export interface AIQueuedFile {
  name: string;
  queuedAt: string;
}

export interface AIExtractingFile {
  name: string;
  startedAt: string;
}

export interface AIExtractionResult {
  id: string;
  name: string;
  status: "success" | "fallback" | "duplicate" | "error" | string;
  message: string;
  finishedAt: string;
}

export interface AIStatus {
  phase: "connecting" | "downloading" | "error" | "ready";
  ready: boolean;
  percent: number;
  currentModel?: string;
  error?: string;
  models: AIModelState[];
  queued: number;
  queuedFiles: AIQueuedFile[];
  extracting?: number;
  extractingFiles?: AIExtractingFile[];
  recentResults?: AIExtractionResult[];
  draining: boolean;
}

// Input for creating a new ChartAccount entry
export interface CreateChartAccountInput {
  code: string;
  name: string;
  type: 'ASSET' | 'LIABILITY' | 'EQUITY' | 'REVENUE' | 'EXPENSE';
  parentId?: number;
  description?: string;
  scheduleCLine?: string;
}

// Input for updating a ChartAccount entry (all fields optional)
export interface UpdateChartAccountInput {
  code?: string;
  name?: string;
  type?: 'ASSET' | 'LIABILITY' | 'EQUITY' | 'REVENUE' | 'EXPENSE';
  parentId?: number | null;
  description?: string;
  scheduleCLine?: string;
  active?: boolean;
}
export interface PeriodAuditLog {
  id: number;
  action: string;
  previousDate: string;
  newDate: string;
  reason: string;
  createdAt: string;
}

// One member of a link group (a bank transaction, expense, or invoice) affected by exclude/restore.
export interface GroupItem {
  type: "transaction" | "expense" | "invoice";
  id: number;
  label: string;
  date: string;
  amount: number;
  reviewStatus: string;
}

export interface ExcludePreview {
  items: GroupItem[];
  blocked: boolean;
  blockedReason: string;
}

export type ExclusionReason = "DUPLICATE" | "PERSONAL" | "CLOSED_PERIOD" | "OTHER";

export interface ClosePreflight {
  date: string;
  canClose: boolean;
  unlinkedTxCount: number;
  unlinkedExpCount: number;
  pendingCount: number;
  unlinkedTxSamples: GroupItem[];
  unlinkedExpSamples: GroupItem[];
  earliestBlockerDate: string;
  excludedTxCount: number;
  excludedExpCount: number;
  excludedTxTotal: number;
  excludedExpTotal: number;
  uncategorizedTxCount: number;
  uncategorizedExpCount: number;
}

export interface RuleCondition {
  field: 'description' | 'amount' | 'transaction_type' | 'chart_account_id';
  operator: 'contains' | 'not_contains' | 'equals' | 'not_equals' | 'starts_with' | 'ends_with' | 'regex' | 'greater_than' | 'less_than' | 'equals_amount';
  value: string;
}

export interface BankRule {
  id: number;
  name: string;
  priority: number;
  active: boolean;
  matchLogic: 'AND' | 'OR';
  conditions: string; // JSON string
  categoryAccountId?: number;
  categoryAccount?: ChartAccount;
  renamedVendor?: string;
  autoConfirm: boolean;
  autoExclude: boolean;
  exclusionReason?: string;
  notes?: string;
  applyCount: number;
  lastAppliedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface RulePreviewResult {
  matchCount: number;
  sampleMatches: BankTransaction[];
}

export interface ScheduleCAccountDetail {
  accountId: number;
  accountCode: string;
  accountName: string;
  total: number;
}

export interface ScheduleCExpenseLine {
  lineNumber: string;
  lineName: string;
  grossAmount: number;
  deductiblePercent: number;
  deductibleAmount: number;
  accounts: ScheduleCAccountDetail[];
}

export interface ScheduleCIncomeLine {
  lineNumber: string;
  lineName: string;
  amount: number;
  accounts: ScheduleCAccountDetail[];
}

export interface QuarterlyTaxDeadline {
  quarter: string;
  period: string;
  dueDate: string;
  amountDue: number;
  isPast: boolean;
}

export interface ScheduleCReport {
  startDate: string;
  endDate: string;
  year: number;
  grossReceipts: number;
  returnsAndAllowances: number;
  netReceipts: number;
  costOfGoodsSold: number;
  grossProfit: number;
  otherIncome: number;
  grossIncome: number;
  incomeLines: ScheduleCIncomeLine[];
  expenseLines: ScheduleCExpenseLine[];
  totalExpensesGross: number;
  totalExpensesDeductible: number;
  nondeductibleMeals: number;
  netProfitOrLoss: number;
  uncategorizedExpenseAmount: number;
  uncategorizedIncomeAmount: number;
  uncategorizedTxCount: number;
  uncategorizedExpCount: number;
  selfEmploymentTax?: number;
  deductibleSelfEmploymentTax?: number;
  estimatedIncomeTax?: number;
  totalEstimatedTax?: number;
  estimatedQuarterlyTax?: number;
  quarterlyDeadlines?: QuarterlyTaxDeadline[];
}

export interface InvoiceLineItem {
  description: string;
  quantity: number;
  unitPrice: number;
  amount: number;
}

export interface Invoice {
  id: number;
  invoiceNumber: string;
  clientName: string;
  clientEmail: string;
  clientAddress: string;
  issueDate: string;
  dueDate: string;
  items: string; // JSON string
  subtotal: number;
  taxRate: number;
  taxAmount: number;
  totalAmount: number;
  amountPaid?: number;
  balanceDue?: number;
  notes: string;
  paymentTerms: string;
  status: 'DRAFT' | 'SENT' | 'PAID' | 'PARTIALLY_PAID' | 'OVERDUE' | 'VOID';
  paidDate?: string;
  bankTransactionId?: number;
  bankTransaction?: BankTransaction;
  categoryAccountId?: number;
  categoryAccount?: ChartAccount;
  linkedExpenses?: Expense[];
  reviewStatus?: string;
  exclusionReason?: string;
  exclusionNote?: string;
  deletedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface InvoiceSummary {
  totalInvoiced: number;
  totalPaid: number;
  totalUnpaid: number;
  overdueCount: number;
  invoiceCount: number;
  statusCounts?: Record<string, number>;
}

export interface InvoicesResponse {
  status: string;
  invoices: Invoice[];
  summary: InvoiceSummary;
}

export interface CreateInvoiceInput {
  invoiceNumber?: string;
  clientName: string;
  clientEmail?: string;
  clientAddress?: string;
  issueDate?: string;
  dueDate?: string;
  items: InvoiceLineItem[];
  taxRate?: number;
  notes?: string;
  paymentTerms?: string;
  status?: string;
  categoryAccountId?: number;
}

export interface MatchScoreMeta {
  score: number;
  reason: string;
}

export interface ScoredTransactionCandidate extends MatchScoreMeta {
  transaction: BankTransaction;
}

export interface ScoredExpenseCandidate extends MatchScoreMeta {
  expense: Expense;
}

export type ScoredDepositCandidate = ScoredTransactionCandidate;

// -------------------------------------------------------------
// Extended Reports Types
// -------------------------------------------------------------

export interface CashFlowPeriod {
  period: string;
  periodLabel: string;
  cashIn: number;
  cashOut: number;
  netCashFlow: number;
  runningCashTotal: number;
  inflowCount: number;
  outflowCount: number;
}

export interface CashFlowReport {
  startDate: string;
  endDate: string;
  totalCashIn: number;
  totalCashOut: number;
  netCashFlow: number;
  avgMonthlyInflow: number;
  avgMonthlyOutflow: number;
  savingsRatePercent: number;
  periods: CashFlowPeriod[];
}

export interface VendorSpendItem {
  vendorName: string;
  totalSpend: number;
  transactionCount: number;
  averageSpend: number;
  percentOfTotal: number;
  primaryCategoryCode: string;
  primaryCategoryName: string;
  lastDate: string;
  requires1099?: boolean;
}

export interface VendorSpendReport {
  startDate: string;
  endDate: string;
  totalSpend: number;
  totalVendors: number;
  top5Percent: number;
  vendors: VendorSpendItem[];
  contractorsOver600?: number;
  total1099Spend?: number;
}

export interface ARAgingInvoiceItem {
  id: number;
  invoiceNumber: string;
  clientName: string;
  clientEmail: string;
  issueDate: string;
  dueDate: string;
  totalAmount: number;
  amountPaid: number;
  balanceDue: number;
  daysOverdue: number;
  status: string;
}

export interface ARAgingBucket {
  bucketName: string;
  totalAmount: number;
  count: number;
  invoices: ARAgingInvoiceItem[] | null;
}

export interface ARClientSummary {
  clientName: string;
  totalOutstanding: number;
  currentAmount: number;
  overdueAmount: number;
  oldestDueDate: string;
  invoiceCount: number;
}

export interface ARAgingReport {
  asOfDate: string;
  totalReceivables: number;
  totalCurrent: number;
  totalOverdue: number;
  invoiceCount: number;
  dsoDays: number;
  delinquencyRate: number;
  creditSales: number;
  salesDays: number;
  buckets: ARAgingBucket[];
  clients: ARClientSummary[] | null;
}

export interface TrialBalanceAccountLine {
  accountId: number;
  accountCode: string;
  accountName: string;
  accountType: 'ASSET' | 'LIABILITY' | 'EQUITY' | 'REVENUE' | 'EXPENSE';
  grossDebit: number;
  grossCredit: number;
  netDebit: number;
  netCredit: number;
}

export interface TrialBalanceReport {
  startDate: string;
  endDate: string;
  accounts: TrialBalanceAccountLine[];
  totalDebit: number;
  totalCredit: number;
  isBalanced: boolean;
  varianceCents: number;
}
