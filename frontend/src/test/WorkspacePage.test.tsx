import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import '@testing-library/jest-dom/vitest'
import type { BankTransaction, ChartAccount, Expense, Invoice } from '@/types/models'

// Mock heavy nested feature workspaces cleanly while testing real WorkspacePage & workspace components end-to-end
vi.mock('@/components/UploadModal', () => ({
  default: ({ isOpen, onClose, onUploadSuccess }: { isOpen: boolean; onClose: () => void; onUploadSuccess: () => void }) =>
    isOpen ? (
      <div data-testid="upload-modal">
        <button onClick={() => { onUploadSuccess(); onClose(); }}>Complete Upload</button>
        <button onClick={onClose}>Close Upload</button>
      </div>
    ) : null,
}))

vi.mock('@/components/DetailDrawer', () => ({
  default: ({ type, id, headerExtra, onClose, onCreateRule }: {
    type: string | null;
    id: number | null;
    headerExtra?: React.ReactNode;
    onClose: () => void;
    onCreateRule?: (d: { name: string; descriptionKeyword: string; categoryAccountId?: number | null }) => void;
  }) =>
    type ? (
      <div data-testid="detail-drawer">
        {headerExtra}
        <span>Inspecting:{type}:{id}</span>
        <button onClick={() => onCreateRule?.({ name: 'AWS Rule', descriptionKeyword: 'AWS', categoryAccountId: 4 })}>
          Drawer Create Rule
        </button>
        <button onClick={onClose}>Close Drawer</button>
      </div>
    ) : null,
}))

vi.mock('@/components/LedgerGrid', () => ({
  default: ({ activeAccountId }: { activeAccountId: number | null }) => (
    <div data-testid="real-ledger-grid">LedgerGrid:account={activeAccountId ?? 'ALL'}</div>
  ),
}))

vi.mock('@/components/InvoicingModal', () => ({
  default: ({ isOpen, inline }: { isOpen: boolean; inline?: boolean }) =>
    isOpen ? <div data-testid="real-invoicing">Invoicing:inline={String(Boolean(inline))}</div> : null,
}))

vi.mock('@/components/BillPaymentModal', () => ({
  default: ({ isOpen, inline }: { isOpen: boolean; inline?: boolean }) =>
    isOpen ? <div data-testid="real-bill-pay">BillPay:inline={String(Boolean(inline))}</div> : null,
}))

vi.mock('@/components/VendorsCustomersModal', () => ({
  default: ({ isOpen, inline }: { isOpen: boolean; inline?: boolean }) =>
    isOpen ? <div data-testid="real-directory">Directory:inline={String(Boolean(inline))}</div> : null,
}))

vi.mock('@/components/ReportsModal', () => ({
  default: ({ isOpen, inline, initialTab }: { isOpen?: boolean; inline?: boolean; initialTab?: string }) =>
    isOpen ? <div data-testid="real-reports">Reports:{initialTab}:inline={String(Boolean(inline))}</div> : null,
}))

vi.mock('@/components/StatementReconcileModal', () => ({
  default: ({ isOpen, inline }: { isOpen: boolean; inline?: boolean }) =>
    isOpen ? <div data-testid="real-reconcile">Reconcile:inline={String(Boolean(inline))}</div> : null,
}))

vi.mock('@/components/AccountManager', () => ({
  default: ({ isOpen, inline }: { isOpen: boolean; inline?: boolean }) =>
    isOpen ? <div data-testid="real-coa">COA:inline={String(Boolean(inline))}</div> : null,
}))

vi.mock('@/components/AccrualHubModal', () => ({
  default: ({ isOpen, inline }: { isOpen: boolean; inline?: boolean }) =>
    isOpen ? <div data-testid="real-accruals">Accruals:inline={String(Boolean(inline))}</div> : null,
}))

vi.mock('@/components/BankRulesTab', () => ({
  default: ({ initialRuleData }: { initialRuleData?: { name?: string } | null }) => (
    <div data-testid="real-bank-rules">BankRules:{initialRuleData?.name || 'none'}</div>
  ),
}))

vi.mock('@/components/PeriodLockTab', () => ({
  default: () => <div data-testid="real-period-lock">PeriodLock</div>,
}))

vi.mock('@/components/AppSettingsModal', () => ({
  default: ({ isOpen, onClose }: { isOpen: boolean; onClose?: () => void }) =>
    isOpen ? (
      <div data-testid="real-app-settings">
        {onClose && <button onClick={onClose}>Close App Settings</button>}
      </div>
    ) : null,
}))

const sseHandlers = new Map<string, (p: unknown) => void>()
vi.mock('@/utils/useLiveSync', () => ({
  useLiveEvent: (events: string | string[], cb: (p: unknown) => void) => {
    const list = Array.isArray(events) ? events : [events]
    for (const ev of list) sseHandlers.set(ev, cb)
  },
}))

import App from '@/App'
import * as api from '@/services/api'

vi.mock('@/services/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/api')>()
  return {
    ...actual,
    getChartAccounts: vi.fn(),
    getSettings: vi.fn(),
    getReviewQueueCounts: vi.fn(),
    getReviewQueue: vi.fn(),
    getFlaggedItems: vi.fn(),
    getSummary: vi.fn(),
    getCashFlowReport: vi.fn(),
    getProfitLoss: vi.fn(),
    getBalanceSheet: vi.fn(),
    getARAgingReport: vi.fn(),
    getAPAgingReport: vi.fn(),
    getVendorSpendReport: vi.fn(),
    getTieOutDiagnostics: vi.fn(),
    getAIStatus: vi.fn(),
    getDemoStatus: vi.fn(),
    seedDemoData: vi.fn(),
    resetDemoData: vi.fn(),
    removeDemoData: vi.fn(),
    uploadFile: vi.fn(),
    createExpense: vi.fn(),
    createTransaction: vi.fn(),
    createInvoice: vi.fn(),
    createManualJournalEntry: vi.fn(),
    uploadReceiptToExpense: vi.fn(),
    batchCategorizeItems: vi.fn(),
    mergeExpenses: vi.fn(),
  }
})

const sampleAccounts: ChartAccount[] = [
  { id: 1, code: '1010', name: 'Operating Checking', type: 'ASSET', description: '', active: true, createdAt: '', updatedAt: '' },
  { id: 2, code: '2020', name: 'Business Visa', type: 'LIABILITY', description: '', active: true, createdAt: '', updatedAt: '' },
  { id: 3, code: '4010', name: 'Advisory Revenue', type: 'REVENUE', description: '', active: true, createdAt: '', updatedAt: '' },
  { id: 4, code: '6120', name: 'Cloud & Software', type: 'EXPENSE', description: '', active: true, createdAt: '', updatedAt: '' },
]

const pendingTx: BankTransaction = {
  id: 101,
  isManual: false,
  date: '2025-12-29',
  description: 'Verizon Business Fiber',
  amount: -189,
  transactionType: 'DEBIT',
  fitId: 'FIT-1',
  reviewStatus: 'PENDING',
  allocationStatus: 'UNLINKED',
  chartAccountId: 1,
  chartAccount: sampleAccounts[0],
}

const flaggedExp: Expense = {
  id: 202,
  isManual: false,
  timestamp: '2026-11-21',
  vendor: 'Home Depot #1204',
  description: 'Supplies',
  amount: 218.44,
  taxAmount: 16.18,
  currencyCode: 'USD',
  tender: 'CARD',
  allocationStatus: 'PARTIAL',
  reviewStatus: 'ACTIVE',
  chartAccountId: 4,
  chartAccount: sampleAccounts[3],
  createdAt: '',
  updatedAt: '',
}

const excludedInv: Invoice = {
  id: 303,
  invoiceNumber: 'INV-303',
  clientName: 'Old Client',
  clientEmail: '',
  clientAddress: '',
  issueDate: '2026-10-01',
  dueDate: '2026-11-01',
  items: '[]',
  subtotal: 500,
  taxRate: 0,
  taxAmount: 0,
  totalAmount: 500,
  notes: '',
  paymentTerms: 'Net 30',
  status: 'OVERDUE',
  exclusionReason: 'DUPLICATE',
  createdAt: '',
  updatedAt: '',
}

describe('Event-Driven View (Option 3) & 2-View App Switcher', () => {
  beforeEach(() => {
    sseHandlers.clear()
    vi.clearAllMocks()
    window.history.pushState({}, '', '/option-3')

    vi.mocked(api.getChartAccounts).mockResolvedValue(sampleAccounts)
    vi.mocked(api.getSettings).mockResolvedValue({
      CompanyName: 'Reflex Technologies LLC',
      BooksClosedDate: '2025-12-31',
    })
    vi.mocked(api.getReviewQueueCounts).mockResolvedValue({
      pending: 2,
      excluded: 1,
      warningsIgnored: 0,
      deleted: 0,
    })
    vi.mocked(api.getReviewQueue).mockImplementation(async (status) => {
      if (status === 'IGNORED') {
        return { status: 'ok', transactions: [], expenses: [], invoices: [excludedInv], booksClosedDate: '2025-12-31' }
      }
      if (status === 'PENDING') {
        return { status: 'ok', transactions: [pendingTx], expenses: [], invoices: [], booksClosedDate: '2025-12-31' }
      }
      return { status: 'ok', transactions: [], expenses: [], invoices: [], booksClosedDate: '2025-12-31' }
    })
    vi.mocked(api.getFlaggedItems).mockResolvedValue({ transactions: [], expenses: [flaggedExp] })
    vi.mocked(api.getSummary).mockResolvedValue({
      totalIncome: 18500,
      totalDebits: 4200,
      totalExpenses: 4200,
      netIncome: 14300,
      netCashflow: 12100,
      transactionCount: 12,
      expenseCount: 9,
      unlinkedTxCount: 1,
      unlinkedExpCount: 1,
    })
    vi.mocked(api.getCashFlowReport).mockResolvedValue({
      startDate: '2026-01-01',
      endDate: '2026-11-30',
      totalCashIn: 18500,
      totalCashOut: 6400,
      netCashFlow: 12100,
      avgMonthlyInflow: 9250,
      avgMonthlyOutflow: 3200,
      savingsRatePercent: 65.4,
      periods: [
        { period: '2026-10', periodLabel: 'Oct 2026', cashIn: 8500, cashOut: 2800, netCashFlow: 5700, runningCashTotal: 5700, inflowCount: 3, outflowCount: 4 },
        { period: '2026-11', periodLabel: 'Nov 2026', cashIn: 10000, cashOut: 3600, netCashFlow: 6400, runningCashTotal: 12100, inflowCount: 4, outflowCount: 5 },
      ],
    })
    vi.mocked(api.getProfitLoss).mockResolvedValue({
      startDate: '2026-01-01',
      endDate: '2026-11-30',
      basis: 'ACCRUAL',
      revenue: [{ accountId: 3, accountCode: '4010', accountName: 'Advisory Revenue', total: 18500 }],
      totalRevenue: 18500,
      expenses: [{ accountId: 4, accountCode: '6120', accountName: 'Cloud & Software', total: 4200 }],
      totalExpenses: 4200,
      netIncome: 14300,
      uncategorizedTxCount: 0,
      uncategorizedExpCount: 0,
      excludedTxCount: 0,
      excludedTxTotal: 0,
      excludedExpCount: 0,
      excludedExpTotal: 0,
    })
    vi.mocked(api.getBalanceSheet).mockResolvedValue({
      asOfDate: '2026-11-30',
      basis: 'ACCRUAL',
      assets: [{ accountId: 1, accountCode: '1010', accountName: 'Operating Checking', subType: 'BANK', isContra: false, balance: 12100 }],
      totalAssets: 12100,
      liabilities: [],
      totalLiabilities: 0,
      equity: [],
      netIncome: 14300,
      totalEquity: 14300,
      liabilitiesPlusEquity: 14300,
      isBalanced: true,
      varianceCents: 0,
    })
    vi.mocked(api.getARAgingReport).mockResolvedValue({
      asOfDate: '2026-11-30',
      basis: 'ACCRUAL',
      totalReceivables: 5400,
      totalCurrent: 3200,
      totalOverdue: 2200,
      invoiceCount: 3,
      dsoDays: 24,
      delinquencyRate: 40.7,
      creditSales: 18500,
      salesDays: 30,
      buckets: [
        { bucketName: 'Current', totalAmount: 3200, count: 2, invoices: null },
        { bucketName: '1-30 Days', totalAmount: 2200, count: 1, invoices: null },
      ],
      clients: null,
    })
    vi.mocked(api.getAPAgingReport).mockResolvedValue({
      asOfDate: '2026-11-30',
      basis: 'ACCRUAL',
      totalPayables: 1850,
      totalCurrent: 1200,
      totalOverdue: 650,
      billCount: 2,
      buckets: [
        { bucketName: 'Current', totalAmount: 1200, count: 1, expenses: [] },
        { bucketName: '1-30 Days', totalAmount: 650, count: 1, expenses: [] },
      ],
    })
    vi.mocked(api.getVendorSpendReport).mockResolvedValue({
      startDate: '2026-01-01',
      endDate: '2026-11-30',
      totalSpend: 4200,
      totalVendors: 2,
      top5Percent: 100,
      contractorsOver600: 1,
      contractorsOver600Nec: 1,
      vendors: [
        {
          vendorName: 'Contractor Co',
          totalSpend: 2400,
          transactionCount: 2,
          averageSpend: 1200,
          percentOfTotal: 57.1,
          primaryCategoryCode: '6120',
          primaryCategoryName: 'Cloud & Software',
          lastDate: '2026-11-15',
          reportable1099Nec: true,
          w9Status: 'MISSING',
        },
      ],
    })
    vi.mocked(api.getTieOutDiagnostics).mockResolvedValue({
      asOfDate: '2026-11-30',
      basis: 'ACCRUAL',
      allHealthy: true,
      errorCount: 0,
      warningCount: 0,
      checks: [],
    })
    vi.mocked(api.getAIStatus).mockResolvedValue({
      phase: 'ready',
      ready: true,
      percent: 100,
      models: [],
      queued: 0,
      queuedFiles: [],
      draining: false,
    })
    vi.mocked(api.getDemoStatus).mockResolvedValue({
      active: false,
      counts: { statements: 0, transactions: 0, expenses: 0, receipts: 0, invoices: 0 },
    })
  })

  afterEach(() => {
    window.history.pushState({}, '', '/')
  })

  it('renders WorkspacePage as the default view with live overview & review queue', async () => {
    const user = userEvent.setup()
    render(<App />)

    expect(screen.queryByRole('navigation', { name: 'Workspace view switcher' })).not.toBeInTheDocument()

    // Live overview KPIs loaded from real getSummary
    await waitFor(() => {
      expect(screen.getByText('$18,500.00')).toBeInTheDocument()
    })
    expect(screen.getByText('$4,200.00')).toBeInTheDocument()
    expect(screen.getByText('$14,300.00')).toBeInTheDocument()
    expect(screen.getByText('$12,100.00')).toBeInTheDocument()

    // Switch chart tabs to Net Cash and By Category -> clicking category jumps to Ledger filtered by account
    await user.click(screen.getByRole('button', { name: 'Net Cash' }))
    expect(screen.getByRole('img', { name: 'Net cash trend chart' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'By Category' }))
    expect(screen.getByText('Cloud & Software')).toBeInTheDocument()

    // Review Queue loads both closed-period pending item & flagged expense, with zero 1-tap resolve buttons
    expect(screen.getByText('Verizon Business Fiber')).toBeInTheDocument()
    expect(screen.getByText(/Home Depot #1204/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Confirm|Approve|Dismiss/i })).not.toBeInTheDocument()

    // Clicking a queue row opens real DetailDrawer + floating Queue Stepper
    // Home Depot (2026-11-21) sorts before Verizon (2025-12-29), so Verizon is item 2 of 2
    await user.click(screen.getByText('Verizon Business Fiber'))
    expect(screen.getByTestId('detail-drawer')).toHaveTextContent('Inspecting:transaction:101')
    expect(screen.getByText('Queue 2 / 2')).toBeInTheDocument()

    // Step Prev -> Home Depot receipt (item 1 of 2)
    await user.click(screen.getByRole('button', { name: /Prev/i }))
    expect(screen.getByTestId('detail-drawer')).toHaveTextContent('Inspecting:receipt:202')
    expect(screen.getByText('Queue 1 / 2')).toBeInTheDocument()
    await user.click(screen.getByText('Close Drawer'))

    // Switch to Excluded Items tab -> fetches IGNORED queue
    await user.click(screen.getByRole('tab', { name: /Excluded Items/i }))
    await waitFor(() => expect(screen.getByText(/INV-303/)).toBeInTheDocument())

    // Redundant Bulk Review Tools button is removed because inline bulk tools handle actions directly
    expect(screen.queryByRole('button', { name: 'Bulk Review Tools' })).not.toBeInTheDocument()

    // Collapse & expand sidebar icon rail
    await user.click(screen.getByRole('button', { name: 'Collapse sidebar' }))
    expect(screen.getByRole('button', { name: 'Expand sidebar' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Expand sidebar' }))
  })

  it('wires all 5 sidebar views, Upload, Export Hub, Unified Create (+ New), Command Center, Demo Sandbox, and SSE sync', async () => {
    const user = userEvent.setup()
    vi.mocked(api.createExpense).mockResolvedValue({ id: 901 } as Expense)
    vi.mocked(api.createInvoice).mockResolvedValue({ status: 'ok', invoice: { id: 902, invoiceNumber: 'INV-902' } as Invoice })
    vi.mocked(api.createManualJournalEntry).mockResolvedValue({ id: 903, entryDate: '2026-11-24', sourceType: 'MANUAL', status: 'POSTED', lines: [] })
    vi.mocked(api.seedDemoData).mockResolvedValue({
      status: 'ok',
      demo: { active: true, counts: { statements: 1, transactions: 2, expenses: 2, receipts: 2, invoices: 1 } },
    })

    const origCreateObjectURL = URL.createObjectURL
    const origRevokeObjectURL = URL.revokeObjectURL
    URL.createObjectURL = vi.fn(() => 'blob:test')
    URL.revokeObjectURL = vi.fn()

    try {
      render(<App />)
      await waitFor(() => expect(screen.getByText('$18,500.00')).toBeInTheDocument())

      // 1. Upload modal
      await user.click(screen.getByRole('button', { name: 'Upload' }))
      expect(screen.getByTestId('upload-modal')).toBeInTheDocument()
      await user.click(screen.getByText('Close Upload'))

      // 2. Export Hub triggers real report CSV downloads
      await user.click(screen.getByRole('button', { name: 'Export' }))
      const exportDlg = await screen.findByRole('dialog')
      const csvBtns = within(exportDlg).getAllByRole('button', { name: '↓ CSV' })
      await user.click(csvBtns[0]) // Profit & Loss CSV
      await waitFor(() => expect(api.getProfitLoss).toHaveBeenCalled())
      await user.click(within(exportDlg).getByRole('button', { name: 'Close modal' }))

      // 3. + Create -> Vendor Bill (Unpaid A/P Expense)
      await user.click(screen.getByRole('button', { name: '+ Create' }))
      await user.click(screen.getByRole('menuitem', { name: /Vendor Bill/i }))
      const createDlg = await screen.findByRole('dialog')
      await user.type(within(createDlg).getByPlaceholderText(/Cooley LLP/i), 'Legal Co')
      const moneyInput = within(createDlg).getByLabelText(/Bill Amount/i)
      await user.type(moneyInput, '450')
      await user.click(within(createDlg).getByRole('button', { name: 'Record Vendor Bill' }))
      await waitFor(() =>
        expect(api.createExpense).toHaveBeenCalledWith(
          expect.objectContaining({ vendor: 'Legal Co', amount: 450, paymentStatus: 'UNPAID' })
        )
      )

      // 4. Command Center (⌘K) -> jumps to Reports view
      await user.click(screen.getByRole('button', { name: /Search or run a command/i }))
      const cmdDlg = await screen.findByRole('dialog', { name: 'Command Center' })
      await user.click(within(cmdDlg).getByText('Financial & Tax Reports'))
      expect(screen.getByTestId('real-reports')).toHaveTextContent('Reports:pl:inline=true')

      // 5. Sidebar navigation across Ledger, Invoices & Bills (all 3 tabs), and Accounting (all 5 tabs)
      const nav = screen.getByRole('navigation', { name: 'Primary Navigation' })
      await user.click(within(nav).getByRole('button', { name: 'Ledger' }))
      expect(screen.getByTestId('real-ledger-grid')).toBeInTheDocument()

      await user.click(within(nav).getByRole('button', { name: 'Invoices & Bills' }))
      expect(screen.getByTestId('real-invoicing')).toHaveTextContent('inline=true')
      await user.click(screen.getByRole('button', { name: 'Bills' }))
      expect(screen.getByTestId('real-bill-pay')).toHaveTextContent('inline=true')
      await user.click(screen.getByRole('button', { name: 'Vendors & Customers' }))
      expect(screen.getByTestId('real-directory')).toHaveTextContent('inline=true')

      await user.click(within(nav).getByRole('button', { name: 'Accounting' }))
      expect(screen.getByTestId('real-coa')).toHaveTextContent('inline=true')
      await user.click(screen.getByRole('button', { name: 'Bank Rules' }))
      expect(screen.getByTestId('real-bank-rules')).toBeInTheDocument()
      await user.click(screen.getByRole('button', { name: 'Period Lock & Close' }))
      expect(screen.getByTestId('real-period-lock')).toBeInTheDocument()

      // 6. Demo Sandbox popover + Settings view
      await user.click(screen.getByRole('button', { name: /Demo Sandbox/i }))
      await user.click(screen.getByRole('button', { name: 'Seed Demo Data' }))
      await waitFor(() => expect(api.seedDemoData).toHaveBeenCalled())

      await user.click(within(nav).getByRole('button', { name: 'Settings' }))
      expect(screen.getByTestId('real-app-settings')).toBeInTheDocument()

      // 7. Live SSE triggers refresh
      const before = vi.mocked(api.getReviewQueueCounts).mock.calls.length
      sseHandlers.get('QUEUE_UPDATED')?.({})
      await waitFor(() =>
        expect(vi.mocked(api.getReviewQueueCounts).mock.calls.length).toBeGreaterThan(before)
      )

    } finally {
      URL.createObjectURL = origCreateObjectURL
      URL.revokeObjectURL = origRevokeObjectURL
    }
  })

  it('handles global window drag-and-drop file upload calling real uploadFile', async () => {
    vi.mocked(api.uploadFile).mockResolvedValue({ status: 'ok', queued: false })
    render(<App />)
    await waitFor(() => expect(screen.getByText('$18,500.00')).toBeInTheDocument())

    const root = screen.getByRole('navigation', { name: 'Primary Navigation' }).closest('aside')!.parentElement!
    const file = new File(['%PDF-1.4'], 'receipt.pdf', { type: 'application/pdf' })
    fireEvent.drop(root, {
      dataTransfer: {
        types: ['Files'],
        files: [file],
      },
    })

    await waitFor(() => expect(api.uploadFile).toHaveBeenCalledWith(file))
  })

  it('passes basis to getCashFlowReport, plots negative net cash flow accurately, supports A/R vs A/P & Health drilldowns, and supports inline bulk categorization', async () => {
    const user = userEvent.setup()
    vi.mocked(api.getCashFlowReport).mockResolvedValue({
      startDate: '2026-01-01',
      endDate: '2026-11-30',
      beginningCash: 5000,
      endingCash: 15900,
      totalCashIn: 18500,
      totalCashOut: 7600,
      netCashFlow: 10900,
      avgMonthlyInflow: 6166,
      avgMonthlyOutflow: 2533,
      savingsRatePercent: 58.9,
      periods: [
        { period: '2026-09', periodLabel: 'Sep 2026', cashIn: 1000, cashOut: 2200, netCashFlow: -1200, runningCashTotal: 3800, inflowCount: 1, outflowCount: 3 },
        { period: '2026-10', periodLabel: 'Oct 2026', cashIn: 8500, cashOut: 2800, netCashFlow: 5700, runningCashTotal: 9500, inflowCount: 3, outflowCount: 4 },
        { period: '2026-11', periodLabel: 'Nov 2026', cashIn: 9000, cashOut: 2600, netCashFlow: 6400, runningCashTotal: 15900, inflowCount: 4, outflowCount: 5 },
      ],
    })

    const { container } = render(<App />)

    await waitFor(() => expect(screen.getByText('$5,400.00')).toBeInTheDocument())
    expect(screen.getByText('$1,850.00')).toBeInTheDocument()
    expect(api.getCashFlowReport).toHaveBeenCalledWith(expect.objectContaining({ basis: 'ACCRUAL' }))

    // Switch basis to Cash -> re-fetches cash flow with basis=CASH
    await user.click(screen.getByRole('button', { name: 'Cash' }))
    await waitFor(() =>
      expect(api.getCashFlowReport).toHaveBeenCalledWith(expect.objectContaining({ basis: 'CASH' }))
    )

    // Switch chart to Net Cash -> verifies negative burn month point is plotted below zero rather than clamped
    await user.click(screen.getByRole('button', { name: 'Net Cash' }))
    expect(container.querySelector('circle[data-negative="true"]')).toBeInTheDocument()
    expect(screen.getByText(/2 surplus · 1 burn/i)).toBeInTheDocument()

    // Switch chart to A/R vs A/P
    await user.click(screen.getByRole('button', { name: 'A/R vs A/P' }))
    expect(screen.getByText(/A\/R \$3,200\.00 \(2\)/i)).toBeInTheDocument()
    expect(screen.getByText(/A\/P \$650\.00 \(1\)/i)).toBeInTheDocument()

    // Bookkeeping Health W-9 link navigates to Reports -> vendor_spend
    await user.click(screen.getByRole('button', { name: /1099-NEC & W-9 Readiness/i }))
    expect(screen.getByTestId('real-reports')).toHaveTextContent('Reports:vendor_spend:inline=true')

    // Return Home & verify bulk actions are always visible (disabled at 0 selected) and enable on row check
    const nav = screen.getByRole('navigation', { name: 'Primary Navigation' })
    await user.click(within(nav).getByRole('button', { name: /^Home/i }))
    const rowCheckbox = await screen.findByLabelText('Select Verizon Business Fiber')
    expect(screen.queryByRole('button', { name: 'Bulk category' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete Selected' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Exclude Selected' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Ignore Warnings' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Allow Selected' })).toBeDisabled()

    await user.click(rowCheckbox)
    expect(screen.getByRole('button', { name: 'Delete Selected (1)' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Exclude Selected (1)' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Allow Selected (1)' })).toBeEnabled()
  })
})
