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
  isControlAccount?: boolean;
  normalBalance?: 'DEBIT' | 'CREDIT';
  isContra?: boolean;
  subType?: string;
  openingBalance?: number;
  openingBalanceDate?: string;
  balance?: number;
  rollupBalance?: number;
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
  originalFilename?: string;
  documentType?: "RECEIPT" | "VENDOR_BILL" | "STATEMENT" | "W9" | "OTHER" | string;
  extractionStatus?: "PENDING" | "EXTRACTING" | "NEEDS_REVIEW" | "APPROVED" | "LINKED" | "FAILED" | string;
  rawExtractedJson?: string;
  confidenceScore?: number;
  tags?: string;
  uploadedBy?: string;
  fileSizeBytes?: number;
  createdAt: string;
}

export interface DocumentVaultItem {
  source: "receipt" | "statement" | "w9" | string;
  id: number;
  filename: string;
  documentUri: string;
  fileExt: string;
  fileSizeBytes: number;
  documentType: "RECEIPT" | "VENDOR_BILL" | "STATEMENT" | "W9" | "OTHER" | string;
  status: string;
  confidenceScore: number;
  rawExtractedJson?: string;
  tags?: string;
  uploadedBy: string;
  linkedEntityType: "expense" | "account" | "vendor" | string;
  linkedEntityId: number;
  linkedLabel: string;
  createdAt: string;
}

export interface ExpenseBankTransaction {
  expenseId: number;
  bankTransactionId: number;
  // "suggested" = scoring system's best guess, not yet accepted by the user
  // "confirmed" = manually linked or auto-linked with high confidence
  status: "suggested" | "confirmed";
  allocatedAmount?: number;
  journalEntryId?: number;
  createdAt: string;
  updatedAt: string;
}

export interface ExpenseLineItem {
  id?: number;
  expenseId?: number;
  lineOrder: number;
  description: string;
  quantity: number;
  unitPrice: number;
  amount: number;
  isTaxExempt?: boolean;
  isPersonal?: boolean;
  isUnknownItem?: boolean;
  allocatedDiscount?: number;
  allocatedTax?: number;
  allocatedTip?: number;
  totalLineAmount?: number;
  taxRateId?: number | null;
  taxRate?: TaxRate;
  chartAccountId?: number | null;
  chartAccount?: ChartAccount;
  invoiceId?: number | null;
  createdAt?: string;
  updatedAt?: string;
}

export interface JournalLine {
  id?: number;
  journalEntryId?: number;
  lineOrder: number;
  chartAccountId?: number | null;
  chartAccount?: ChartAccount;
  debit: number;
  credit: number;
  description?: string;
  vendorOrClient?: string;
  departmentOrClass?: string;
  memo?: string;
}

export interface ManualJournalLineInput {
  chartAccountId: number;
  debit: number;
  credit: number;
  description?: string;
  vendorOrClient?: string;
  departmentOrClass?: string;
}

export interface ManualJournalEntryInput {
  entryDate: string;
  memo?: string;
  description?: string;
  basisScope?: 'BOTH' | 'ACCRUAL_ONLY' | 'CASH_ONLY' | string;
  isAdjusting?: boolean;
  autoReverseDate?: string;
  sourceType?: 'MANUAL' | 'OPENING_BALANCE' | string;
  lines: ManualJournalLineInput[];
}

export interface JournalEntry {
  id: number;
  entryNumber?: string;
  entryDate: string;
  cashDate?: string;
  sourceType: string;
  sourceId?: number;
  memo?: string;
  description?: string;
  status: 'POSTED' | 'UNCATEGORIZED' | 'VOIDED' | 'VOID' | 'REVERSED' | string;
  basisScope?: 'BOTH' | 'CASH_ONLY' | 'ACCRUAL_ONLY' | string;
  isAdjusting?: boolean;
  isManual?: boolean;
  reversedEntryId?: number;
  autoReverseDate?: string;
  lines: JournalLine[];
  createdAt?: string;
  updatedAt?: string;
}

export interface Expense {
  id: number;
  isManual: boolean;
  timestamp: string;
  vendor: string;
  vendorId?: number;
  description: string;
  subtotal?: number;
  amount: number;
  taxAmount: number;
  tipAmount?: number;
  discountAmount?: number;
  amountPaid?: number;
  balanceDue?: number;
  paymentStatus?: 'PAID' | 'UNPAID' | 'PARTIALLY_PAID' | string;
  recordType?: 'EXPENSE' | 'BILL' | string;
  billNumber?: string;
  referenceNumber?: string;
  isOverdue?: boolean;
  dueDate?: string;
  paidDate?: string;
  paymentAccountId?: number;
  isRefund?: boolean;
  batchGroupId?: string;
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
  lineItems?: ExpenseLineItem[];
  // Computed General Ledger postings
  journalEntries?: JournalEntry[];
  accrualHint?: string;
  capexHint?: string;
  reconciliationStatus?: string;
  allocationStatus?: string;
  ledgerStatus?: string;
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

export interface BankTransactionSplit {
  id?: number;
  bankTransactionId?: number;
  lineOrder: number;
  description: string;
  amount: number;
  isPersonal?: boolean;
  notes?: string;
  chartAccountId?: number | null;
  chartAccount?: ChartAccount;
}

export interface InheritedLineItem {
  sourceType: 'EXPENSE_LINE' | 'INVOICE_LINE' | 'DIRECT_SPLIT' | 'UNALLOCATED_REMAINDER' | string;
  sourceExpenseId?: number;
  sourceExpenseVendor?: string;
  sourceInvoiceId?: number;
  sourceInvoiceNumber?: string;
  lineItemId?: number;
  description: string;
  amount: number;
  allocatedTax?: number;
  allocatedTip?: number;
  allocatedDiscount?: number;
  totalAmount: number;
  chartAccountId?: number | null;
  chartAccount?: ChartAccount;
  isPersonal?: boolean;
  isUnknownItem?: boolean;
}

export interface BankTransaction {
  id: number;
  isManual: boolean;
  bankStatementId?: number;
  chartAccountId?: number;
  chartAccount?: ChartAccount;
  categoryAccountId?: number;
  category?: ChartAccount;
  pairedTransactionId?: number;
  clearedStatus?: 'UNRECONCILED' | 'CLEARED' | 'RECONCILED' | string;
  reconciledStatementId?: number;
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
  directSplits?: BankTransactionSplit[];
  inheritedLineItems?: InheritedLineItem[];
  unallocatedAmount?: number;
  // Computed General Ledger postings
  journalEntries?: JournalEntry[];
  accrualHint?: string;
  capexHint?: string;
}

export interface BankStatement {
  id: number;
  documentUri: string;
  fileExt: string;
  accountId: string;
  bankId: string;
  institution?: string;
  accountSubType?: string;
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
  accountId?: number;
  accountCode: string;
  accountName: string;
  subType?: string;
  total: number;
}

export interface ProfitLossReport {
  startDate: string;
  endDate: string;
  basis?: string;
  revenue: PLLine[];
  totalRevenue: number;
  cogs?: PLLine[];
  totalCogs?: number;
  grossProfit?: number;
  grossMarginPercent?: number;
  operatingExpenses?: PLLine[];
  totalOperatingExpenses?: number;
  expenses: PLLine[];
  totalExpenses: number;
  netIncome: number;
  netMarginPercent?: number;
  priorNetIncome?: number;
  netIncomeChange?: number;
  netIncomeChangePercent?: number;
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
  vendorId?: number;
  description: string;
  subtotal?: number;
  amount: number;
  taxAmount?: number;
  tipAmount?: number;
  discountAmount?: number;
  paymentStatus?: string;
  recordType?: 'EXPENSE' | 'BILL' | string;
  billNumber?: string;
  referenceNumber?: string;
  ledgerStatus?: 'POSTED' | 'DRAFT' | string;
  currencyCode?: string;
  dueDate?: string;
  isRefund?: boolean;
  tender: string;
  chartAccountId?: number; // optional COA category
  lineItems?: ExpenseLineItem[];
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
  inheritedLineItems?: InheritedLineItem[];
  unallocatedAmount?: number;
  // Computed General Ledger postings
  journalEntries?: JournalEntry[];
  accrualHint?: string;
  capexHint?: string;
  linkedInvoice?: Invoice | null;
  suggestedInvoices?: Invoice[];
}

// Returned by GET /expenses/:id — separates confirmed from suggested transaction links
export interface ExpenseDetailResponse {
  expense: Expense;
  confirmedTransactions: BankTransaction[];
  suggestedTransactions: BankTransaction[];
  suggestedTransactionCandidates?: ScoredTransactionCandidate[];
  // Computed General Ledger postings
  journalEntries?: JournalEntry[];
  accrualHint?: string;
  capexHint?: string;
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
  imported?: number;
  skippedDuplicates?: number;
  statementId?: number;
  accountId?: number;
  accountName?: string;
  needsColumnMapping?: boolean;
  previewHeaders?: string[];
  sampleRows?: string[][];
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
  isContra?: boolean;
  openingBalance?: number;
  openingBalanceDate?: string;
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
  isContra?: boolean;
  openingBalance?: number;
  openingBalanceDate?: string;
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
  tieOutErrorCount?: number;
  tieOutWarningCount?: number;
  tieOutChecks?: TieOutCheck[];
  dueAccrualPeriodsCount?: number;
  dueAutoReversalsCount?: number;
  unpostedDepreciationAssetsCount?: number;
}

export type RuleScope = 'BANK_FEED' | 'TRANSACTION_EXPENSE' | 'EXPENSE_LINE_ITEM';
export type RuleTargetRecordType = 'BOTH' | 'TRANSACTION' | 'EXPENSE';

export interface RuleSplitSpec {
  chartAccountId: number;
  percentage: number;
  description?: string;
  isPersonal?: boolean;
}

export interface RuleCondition {
  field:
    | 'description'
    | 'amount'
    | 'direction'
    | 'transaction_type'
    | 'chart_account_id'
    | 'ofx_account_id'
    | 'bank_id'
    | 'institution'
    | 'account_type'
    | 'filename'
    | 'item_description'
    | 'vendor'
    | 'is_unknown_item'
    | string;
  operator:
    | 'contains'
    | 'not_contains'
    | 'equals'
    | 'not_equals'
    | 'starts_with'
    | 'ends_with'
    | 'regex'
    | 'greater_than'
    | 'less_than'
    | 'equals_amount'
    | string;
  value: string;
}

export interface BankRule {
  id: number;
  name: string;
  priority: number;
  active: boolean;
  ruleScope?: RuleScope;
  isDefault?: boolean;
  continueMatching?: boolean;
  matchLogic: 'AND' | 'OR';
  conditions: string; // JSON string
  // Tier 1: BANK_FEED
  targetChartAccountId?: number;
  targetChartAccount?: ChartAccount;
  normalizedAccountName?: string;
  invertCsvSign?: boolean;
  // Tier 2: TRANSACTION_EXPENSE
  targetRecordType?: RuleTargetRecordType;
  categoryAccountId?: number;
  categoryAccount?: ChartAccount;
  renamedVendor?: string;
  vendorId?: number;
  vendorRef?: Vendor;
  isTransfer?: boolean;
  transferAccountId?: number;
  transferAccount?: ChartAccount;
  splits?: string; // JSON string
  markPersonalDraw?: boolean;
  // Tier 3: EXPENSE_LINE_ITEM
  vendorFilter?: string;
  normalizedItemName?: string;
  markLinePersonal?: boolean;
  markLineTaxExempt?: boolean;
  // Actions & metrics
  autoConfirm: boolean;
  autoExclude: boolean;
  exclusionReason?: string;
  notes?: string;
  applyCount: number;
  lastAppliedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface LineItemPreviewSample {
  id: number;
  expenseId: number;
  vendor: string;
  description: string;
  rawDescription?: string;
  amount: number;
  isPersonal: boolean;
  isTaxExempt: boolean;
  chartAccountId?: number;
}

export interface RulePreviewResult {
  matchCount: number;
  transactionMatchCount?: number;
  expenseMatchCount?: number;
  sampleMatches: BankTransaction[];
  sampleStatements?: BankStatement[];
  sampleExpenses?: Expense[];
  sampleLineItems?: LineItemPreviewSample[];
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
  basis?: string;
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

export interface TaxRate {
  id: number;
  name: string;
  code: string;
  jurisdiction: string;
  agency?: string;
  ratePercent: number;
  isCompound: boolean;
  componentsJson?: string;
  taxPayableAccountId?: number | null;
  taxPayableAccount?: ChartAccount;
  taxFormLine?: string;
  isTaxExempt: boolean;
  active: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface SalesTaxJurisdictionRow {
  taxRateId?: number | null;
  code: string;
  name: string;
  jurisdiction: string;
  agency: string;
  ratePercent: number;
  isTaxExempt: boolean;
  invoiceCount: number;
  taxableSales: number;
  exemptSales: number;
  taxCollected: number;
}

export interface SalesTaxLiabilityReport {
  startDate: string;
  endDate: string;
  basis: "ACCRUAL" | "CASH" | string;
  totalTaxableSales: number;
  totalExemptSales: number;
  totalTaxCollected: number;
  jurisdictions: SalesTaxJurisdictionRow[];
}

export interface InvoiceLineItem {
  id?: number;
  invoiceId?: number;
  lineOrder?: number;
  description: string;
  quantity: number;
  unitPrice: number;
  discountPercent?: number;
  discountAmount?: number;
  amount: number;
  isTaxable?: boolean;
  taxRateId?: number | null;
  taxRate?: TaxRate;
  taxAmount?: number;
  chartAccountId?: number | null;
  chartAccount?: ChartAccount;
}

export interface InvoicePayment {
  id: number;
  invoiceId: number;
  bankTransactionId?: number;
  depositAccountId?: number;
  paidDate: string;
  grossAmount: number;
  feeAmount: number;
  netDepositAmount: number;
  paymentMethod: string;
  notes?: string;
}

export interface Invoice {
  id: number;
  invoiceNumber: string;
  clientName: string;
  customerId?: number;
  clientEmail: string;
  clientAddress: string;
  issueDate: string;
  dueDate: string;
  items: string; // JSON string
  lineItems?: InvoiceLineItem[];
  payments?: InvoicePayment[];
  // Computed General Ledger postings
  journalEntries?: JournalEntry[];
  accrualHint?: string;
  capexHint?: string;
  subtotal: number;
  taxRate: number;
  taxAmount: number;
  totalAmount: number;
  amountPaid?: number;
  balanceDue?: number;
  creditMemoAmount?: number;
  writtenOffAmount?: number;
  writtenOffDate?: string;
  notes: string;
  paymentTerms: string;
  status: 'DRAFT' | 'SENT' | 'PAID' | 'PARTIALLY_PAID' | 'OVERDUE' | 'VOID' | 'WRITTEN_OFF';
  paidDate?: string;
  bankTransactionId?: number;
  bankTransaction?: BankTransaction;
  categoryAccountId?: number;
  categoryAccount?: ChartAccount;
  linkedExpenses?: Expense[];
  ledgerStatus?: string;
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
  customerId?: number;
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

export interface IndirectCashFlowLine {
  accountCode?: string;
  label: string;
  amount: number;
}

export interface IndirectCashFlowStatement {
  startDate: string;
  endDate: string;
  basis: string;
  netIncome: number;
  nonCashAdjustments: IndirectCashFlowLine[];
  workingCapitalChanges: IndirectCashFlowLine[];
  operatingCashFlow: number;
  investingActivities: IndirectCashFlowLine[];
  investingCashFlow: number;
  financingActivities: IndirectCashFlowLine[];
  financingCashFlow: number;
  netChangeInCash: number;
  beginningCash: number;
  endingCash: number;
  varianceCents: number;
  isReconciled: boolean;
}

export interface CashFlowReport {
  startDate: string;
  endDate: string;
  basis?: string;
  beginningCash?: number;
  endingCash?: number;
  operatingCashFlow?: number;
  investingCashFlow?: number;
  financingCashFlow?: number;
  totalCashIn: number;
  totalCashOut: number;
  netCashFlow: number;
  avgMonthlyInflow: number;
  avgMonthlyOutflow: number;
  savingsRatePercent: number;
  periods: CashFlowPeriod[];
  indirectCashFlow?: IndirectCashFlowStatement;
  comparison?: {
    startDate: string;
    endDate: string;
    operatingCashFlow: number;
    investingCashFlow: number;
    financingCashFlow: number;
    netCashChange: number;
    endingCash: number;
  };
}

export interface TieOutCheck {
  key: string;
  title: string;
  description: string;
  expected: number;
  actual: number;
  variance: number;
  passed: boolean;
  severity: 'ERROR' | 'WARNING' | string;
}

export interface TieOutDiagnostics {
  asOfDate: string;
  basis: string;
  allHealthy: boolean;
  errorCount: number;
  warningCount: number;
  checks: TieOutCheck[];
}

export interface DrilldownLineItem {
  journalLineId: number;
  journalEntryId: number;
  entryNumber: string;
  entryDate: string;
  sourceType: string;
  sourceId?: number;
  memo: string;
  description: string;
  vendorOrClient: string;
  debit: number;
  credit: number;
  netEffect: number;
}

export interface DrilldownResponse {
  status: string;
  account: ChartAccount;
  basis: string;
  startDate: string;
  endDate: string;
  totalNet: number;
  lines: DrilldownLineItem[];
}

export interface VendorSpendItem {
  vendorName: string;
  totalSpend: number;
  nonCardSpend?: number;
  cardSpend?: number;
  transactionCount: number;
  averageSpend: number;
  percentOfTotal: number;
  primaryCategoryCode: string;
  primaryCategoryName: string;
  lastDate: string;
  requires1099?: boolean;
  requires1099Nec?: boolean;
  vendorId?: number;
  w9Status?: string;
  tinLast4?: string;
  entityClassification?: string;
  isCorpExempt?: boolean;
  reportable1099Nec?: boolean;
}

export interface VendorSpendReport {
  startDate: string;
  endDate: string;
  basis?: string;
  totalSpend: number;
  totalVendors: number;
  top5Percent: number;
  vendors: VendorSpendItem[];
  contractorsOver600?: number;
  contractorsOver600Nec?: number;
  total1099Spend?: number;
  total1099NecSpend?: number;
  total1099KSpend?: number;
}

export interface ARAgingInvoiceItem {
  id: number;
  invoiceNumber: string;
  clientName: string;
  customerId?: number;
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
  basis?: string;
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
  unadjustedDebit?: number;
  unadjustedCredit?: number;
  adjustmentDebit?: number;
  adjustmentCredit?: number;
  grossDebit: number;
  grossCredit: number;
  netDebit: number;
  netCredit: number;
}

export interface TrialBalanceReport {
  startDate: string;
  endDate: string;
  basis?: string;
  accounts: TrialBalanceAccountLine[];
  totalDebit: number;
  totalCredit: number;
  isBalanced: boolean;
  varianceCents: number;
  comparison?: {
    asOfDate: string;
    totalAssets: number;
    totalLiabilities: number;
    totalEquity: number;
    netIncome: number;
    accountsByCode: Record<string, number>;
  };
}

export interface CustomerIncomeItem {
  customerId?: number;
  customerName: string;
  invoiceCount: number;
  grossInvoiced: number;
  creditMemos: number;
  netIncome: number;
  percentOfTotal: number;
  openBalance: number;
}

export interface CustomerIncomeReport {
  startDate: string;
  endDate: string;
  basis: string;
  totalRevenue: number;
  customerCount: number;
  customers: CustomerIncomeItem[];
}

export interface BalanceSheetLine {
  accountId: number;
  accountCode: string;
  accountName: string;
  subType: string;
  isContra: boolean;
  balance: number;
}

export interface BalanceSheetReport {
  asOfDate: string;
  basis: string;
  assets: BalanceSheetLine[];
  totalAssets: number;
  liabilities: BalanceSheetLine[];
  totalLiabilities: number;
  equity: BalanceSheetLine[];
  netIncome: number;
  totalEquity: number;
  liabilitiesPlusEquity: number;
  isBalanced: boolean;
  varianceCents: number;
  comparison?: {
    asOfDate: string;
    totalAssets: number;
    totalLiabilities: number;
    totalEquity: number;
    netIncome: number;
    accountsByCode: Record<string, number>;
  };
}

export interface CustomerIncomeItem {
  customerId?: number;
  customerName: string;
  invoiceCount: number;
  grossInvoiced: number;
  creditMemos: number;
  netIncome: number;
  percentOfTotal: number;
  openBalance: number;
}

export interface CustomerIncomeReport {
  startDate: string;
  endDate: string;
  basis: string;
  totalRevenue: number;
  customerCount: number;
  customers: CustomerIncomeItem[];
}

export interface APAgingExpenseItem {
  id: number;
  vendor: string;
  vendorId?: number;
  description: string;
  billDate: string;
  dueDate: string;
  totalAmount: number;
  amountPaid: number;
  balanceDue: number;
  daysOverdue: number;
  paymentStatus: string;
}

export interface APAgingBucket {
  bucketName: string;
  totalAmount: number;
  count: number;
  expenses: APAgingExpenseItem[];
}

export interface APAgingReport {
  asOfDate: string;
  basis?: string;
  totalPayables: number;
  totalCurrent: number;
  totalOverdue: number;
  billCount: number;
  buckets: APAgingBucket[];
}

export interface AccountRegisterLine {
  journalLineId?: number;
  journalEntryId: number;
  entryNumber?: string;
  date: string;
  sourceType: string;
  sourceId?: number;
  vendorOrClient?: string;
  description: string;
  memo?: string;
  offsetAccountLabel?: string;
  debit: number;
  credit: number;
  runningBalance: number;
  clearedStatus?: string;
}

export interface AccountRegisterResponse {
  status: string;
  account: ChartAccount;
  openingBalance: number;
  closingBalance: number;
  lines: AccountRegisterLine[];
}

export interface Vendor {
  id: number;
  name: string;
  legalName: string;
  email: string;
  phone: string;
  address: string;
  defaultTerms: string;
  defaultAccountId?: number;
  defaultAccount?: ChartAccount;
  is1099Eligible: boolean;
  entityClassification: string;
  w9Status: 'MISSING' | 'ON_FILE' | 'EXEMPT' | string;
  tinLast4: string;
  w9DocumentUri?: string;
  notes: string;
  active: boolean;
  openBalance: number;
  createdAt: string;
  updatedAt: string;
}

export interface Customer {
  id: number;
  name: string;
  companyName?: string;
  email: string;
  phone: string;
  billingAddress: string;
  shippingAddress?: string;
  defaultTerms: string;
  defaultAccountId?: number;
  defaultAccount?: ChartAccount;
  isTaxExempt: boolean;
  taxExemptionCertUri?: string;
  taxExemptionNotes?: string;
  notes: string;
  active: boolean;
  openBalance: number;
  retainerBalance: number;
  createdAt: string;
  updatedAt: string;
}

export interface CustomerRetainerApplication {
  id: number;
  retainerId: number;
  invoiceId: number;
  appliedDate: string;
  amount: number;
  createdAt: string;
}

export interface CustomerRetainer {
  id: number;
  retainerNumber: string;
  customerId: number;
  customer?: Customer;
  depositAccountId: number;
  depositAccount?: ChartAccount;
  bankTransactionId?: number;
  receivedDate: string;
  originalAmount: number;
  remainingAmount: number;
  paymentMethod: string;
  status: 'OPEN' | 'PARTIALLY_APPLIED' | 'APPLIED' | 'VOIDED' | string;
  notes: string;
  applications?: CustomerRetainerApplication[];
  createdAt: string;
  updatedAt: string;
}

export interface BillPaymentAllocation {
  id: number;
  billPaymentId: number;
  expenseId: number;
  expense?: Expense;
  amountApplied: number;
  discountApplied: number;
}

export interface BillPayment {
  id: number;
  paymentNumber: string;
  vendorId?: number;
  vendor?: Vendor;
  vendorName: string;
  paymentAccountId: number;
  paymentAccount?: ChartAccount;
  bankTransactionId?: number;
  paidDate: string;
  totalPaid: number;
  discountTaken: number;
  paymentMethod: string;
  checkNumber?: string;
  notes: string;
  status: 'POSTED' | 'VOIDED' | string;
  allocations: BillPaymentAllocation[];
  createdAt: string;
  updatedAt: string;
}

export interface StatementReconciliation {
  id: number;
  chartAccountId: number;
  chartAccount?: ChartAccount;
  bankStatementId?: number;
  statementDate: string;
  beginningBalance: number;
  endingBalance: number;
  clearedDeposits: number;
  clearedPayments: number;
  computedEnding: number;
  difference: number;
  reconciledCount: number;
  unclearedCount: number;
  status: 'IN_PROGRESS' | 'COMPLETED' | 'REOPENED' | string;
  notes: string;
  completedAt?: string;
  createdAt: string;
}

export interface ReconciliationWorkspaceResponse {
  account: ChartAccount;
  beginningBalance: number;
  lastCompleted?: StatementReconciliation;
  transactions: BankTransaction[];
  history: StatementReconciliation[];
}

export interface AccrualPeriodLine {
  id: number;
  scheduleId: number;
  periodIndex: number;
  periodEndDate: string;
  amount: number;
  status: 'PENDING' | 'POSTED' | 'SKIPPED' | string;
  journalEntryId?: number;
  postedAt?: string;
}

export interface AccrualSchedule {
  id: number;
  scheduleNumber: string;
  scheduleType: 'PREPAID_EXPENSE' | 'DEFERRED_REVENUE' | string;
  name: string;
  sourceType: string;
  sourceId?: number;
  totalAmount: number;
  recognizedAmount: number;
  remainingAmount: number;
  startDate: string;
  endDate: string;
  method: string;
  balanceAccountId: number;
  balanceAccount?: ChartAccount;
  recognitionAccountId: number;
  recognitionAccount?: ChartAccount;
  status: 'ACTIVE' | 'COMPLETED' | 'CANCELLED' | string;
  notes: string;
  periodLines?: AccrualPeriodLine[];
  createdAt: string;
}

export interface AccrualWaterfallSummary {
  prepaidRemaining: number;
  prepaidRecognized: number;
  deferredRemaining: number;
  deferredRecognized: number;
}

export interface FixedAssetDepreciationEntry {
  id: number;
  fixedAssetId: number;
  periodEndDate: string;
  bookAmount: number;
  taxAmount: number;
  journalEntryId?: number;
  status: string;
}

export interface FixedAsset {
  id: number;
  assetCode: string;
  name: string;
  assetClass: string;
  sourceExpenseId?: number;
  purchaseDate: string;
  placedInServiceDate: string;
  costBasis: number;
  salvageValue: number;
  bookMethod: string;
  bookUsefulLifeMonths: number;
  taxMethod: string;
  section179Amount: number;
  bonusDeprPct: number;
  accumulatedBookDepr: number;
  accumulatedTaxDepr: number;
  assetAccountId: number;
  assetAccount?: ChartAccount;
  accumDeprAccountId: number;
  accumDeprAccount?: ChartAccount;
  deprExpenseAccountId: number;
  deprExpenseAccount?: ChartAccount;
  status: 'ACTIVE' | 'FULLY_DEPRECIATED' | 'DISPOSED' | string;
  disposalDate?: string;
  disposalProceeds: number;
  notes: string;
  depreciationEntries?: FixedAssetDepreciationEntry[];
  createdAt: string;
}

export interface FixedAssetSummary {
  totalCostBasis: number;
  accumulatedBookDepr: number;
  accumulatedTaxDepr: number;
  netBookValue: number;
}

export interface LoanScheduleLine {
  id: number;
  loanId: number;
  paymentNumber: number;
  dueDate: string;
  beginningBalance: number;
  paymentAmount: number;
  principalAmount: number;
  interestAmount: number;
  endingBalance: number;
  status: 'SCHEDULED' | 'PAID' | 'SKIPPED' | string;
  bankTransactionId?: number;
  journalEntryId?: number;
  paidDate?: string;
}

export interface LoanAccount {
  id: number;
  loanNumber: string;
  name: string;
  lenderName: string;
  chartAccountId: number;
  chartAccount?: ChartAccount;
  interestAccountId: number;
  interestAccount?: ChartAccount;
  paymentBankAccountId?: number;
  originalPrincipal: number;
  remainingPrincipal: number;
  annualInterestRateBps: number;
  termMonths: number;
  startDate: string;
  firstPaymentDate: string;
  monthlyPayment: number;
  status: 'ACTIVE' | 'PAID_OFF' | string;
  notes: string;
  scheduleLines?: LoanScheduleLine[];
  createdAt: string;
}

export interface EntityTaxLine {
  formLine: string;
  lineTitle: string;
  accountCodes: string[];
  grossAmount: number;
  deductiblePercent: number;
  allowableDeduction: number;
  section: string;
}

export interface ScheduleM1Adjustment {
  key: string;
  label: string;
  category: string;
  amount: number;
  description: string;
}

export interface ScheduleM1Bridge {
  bookNetIncomeGaap: number;
  taxBasisGlNetIncome: number;
  bookDepreciation: number;
  taxDepreciation: number;
  nondeductibleMeals: number;
  depreciationTiming: number;
  cashVsAccrualDelta: number;
  totalM1Adjustments: number;
  estimatedTaxableIncome: number;
  reconciliationVariance: number;
  adjustments: ScheduleM1Adjustment[];
}

export interface ScheduleLSummary {
  basis: string;
  asOfDate: string;
  totalAssets: number;
  totalLiabilities: number;
  totalEquity: number;
  isBalanced: boolean;
}

export interface EntityTaxSummaryReport {
  year: number;
  startDate: string;
  endDate: string;
  companyName: string;
  entityType: 'SOLE_PROP' | 'PARTNERSHIP' | 'S_CORP' | 'C_CORP' | string;
  taxAccountingMethod: 'CASH' | 'ACCRUAL' | string;
  formCode: string;
  formTitle: string;
  grossReceipts: number;
  returnsAndAllowances: number;
  netReceipts: number;
  costOfGoodsSold: number;
  grossProfit: number;
  otherIncome: number;
  totalIncome: number;
  totalDeductionsGross: number;
  totalDeductionsTax: number;
  taxBasisOrdinaryNet: number;
  estimatedQbiDeduction: number;
  estimatedTaxLiability: number;
  incomeLines: EntityTaxLine[];
  deductionLines: EntityTaxLine[];
  scheduleM1: ScheduleM1Bridge;
  scheduleL: ScheduleLSummary;
}

export interface ActivityAuditLog {
  id: number;
  action: string;
  category: string;
  entityType: string;
  entityId: string;
  summary: string;
  method: string;
  path: string;
  routePattern: string;
  statusCode: number;
  outcome: "SUCCESS" | "FAILED" | string;
  durationMs: number;
  actor: string;
  ipAddress: string;
  requestBody?: string;
  responseBody?: string;
  metadataJson?: string;
  undoable?: boolean;
  undoStrategy?: string;
  beforeSnapshotJson?: string;
  undoneAt?: string | null;
  undoAuditLogId?: number | null;
  createdAt: string;
}

export interface UndoAuditLogResponse {
  status: string;
  auditLogId: number;
  undoneAt: string;
  message: string;
}

export interface DatabaseSnapshot {
  id: number;
  label: string;
  triggerType: "SCHEDULED" | "MANUAL" | "PRE_RESTORE" | string;
  version: string;
  sizeBytes: number;
  uncompressedBytes: number;
  recordCount: number;
  countsJson: string;
  createdAt: string;
}

export interface SnapshotConfig {
  intervalHours: number;
  retentionCount: number;
}

export interface DatabaseSnapshotsResponse {
  items: DatabaseSnapshot[];
  config: SnapshotConfig;
  nextScheduledAt?: string;
}

export interface ActivityAuditLogFilters {
  page?: number;
  limit?: number;
  search?: string;
  category?: string;
  action?: string;
  outcome?: "ALL" | "SUCCESS" | "FAILED" | string;
  entityType?: string;
  startDate?: string;
  endDate?: string;
}

export interface ActivityAuditLogsResponse {
  items: ActivityAuditLog[];
  total: number;
  page: number;
  limit: number;
  totalPages: number;
  categories: string[];
  actions: string[];
}

export type RecordAuditEntityType = "transaction" | "expense" | "invoice" | "journal_entry";

export interface ItemAuditLog {
  id: number;
  itemType: string;
  itemId: number;
  action: string;
  reason?: string;
  note?: string;
  groupId?: string;
  snapshotJson?: string;
  createdAt: string;
}

export interface RecordAuditHistoryResponse {
  entityType: RecordAuditEntityType;
  entityId: number;
  activityLogs: ActivityAuditLog[];
  itemLogs: ItemAuditLog[];
}

export interface RecurringTemplate {
  id: number;
  name: string;
  entityType: "INVOICE" | "BILL" | "JOURNAL_ENTRY" | string;
  frequency: "WEEKLY" | "BIWEEKLY" | "MONTHLY" | "QUARTERLY" | "ANNUALLY" | string;
  intervalCount: number;
  startDate: string;
  endDate?: string | null;
  nextRunDate: string;
  autoPost: boolean;
  templateJson: string;
  generatedCount: number;
  lastRunAt?: string | null;
  active: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface CsvMappingProfile {
  id: number;
  name: string;
  institution: string;
  chartAccountId?: number | null;
  headerSignature: string;
  dateColumn: string;
  descriptionColumn: string;
  amountColumn: string;
  debitColumn: string;
  creditColumn: string;
  memoColumn: string;
  fitIdColumn: string;
  dateFormat: string;
  invertSign: boolean;
  skipHeaderRows: number;
  createdAt?: string;
  updatedAt?: string;
}

export type MigrationImportKind = "bank-statement" | "coa" | "trial-balance" | "counterparties";

export interface MigrationImportPreviewResponse {
  headers: string[];
  sampleRows: string[][];
  autoMapping?: Record<string, unknown>;
  mappedRows?: Array<{
    rowNumber: number;
    date: string;
    description: string;
    amount: number;
    amountCents: number;
    memo?: string;
    fitId?: string;
    valid: boolean;
    error?: string;
  }>;
  rows?: Array<Record<string, unknown>>;
  validCount?: number;
  errorCount?: number;
  createCount?: number;
  updateCount?: number;
  errors?: string[];
  matchedProfile?: CsvMappingProfile | null;
  totalDebit?: number;
  totalCredit?: number;
  difference?: number;
  isBalanced?: boolean;
  unknownCodes?: string[];
}

export interface MigrationImportCommitResponse {
  status: string;
  imported?: number;
  skippedDuplicates?: number;
  accountId?: number;
  statementId?: number;
  profileId?: number | null;
  created?: number;
  updated?: number;
  skipped?: number;
  journalEntryId?: number;
  entryNumber?: string;
  lineCount?: number;
  totalDebit?: number;
  totalCredit?: number;
  pluggedTo3090?: boolean;
}
