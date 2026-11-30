import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, act, fireEvent, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import '@testing-library/jest-dom/vitest'
import type { ChartAccount, Invoice } from '@/types/models'

vi.mock('@/components/UploadModal', () => ({ default: () => null }))
vi.mock('@/components/DetailDrawer', () => ({ default: () => null }))
vi.mock('@/components/LedgerGrid', () => ({ default: () => <div data-testid="ledger-mock" /> }))
vi.mock('@/components/BillPaymentModal', () => ({ default: () => null }))
vi.mock('@/components/VendorsCustomersModal', () => ({ default: () => null }))
vi.mock('@/components/StatementReconcileModal', () => ({ default: () => null }))
vi.mock('@/components/AccountManager', () => ({ default: () => null }))
vi.mock('@/components/AccrualHubModal', () => ({ default: () => null }))
vi.mock('@/components/BankRulesTab', () => ({ default: () => null }))
vi.mock('@/components/PeriodLockTab', () => ({ default: () => null }))
vi.mock('@/components/AppSettingsModal', () => ({ default: () => null }))
vi.mock('@/utils/useLiveSync', () => ({
  useLiveEvent: () => {},
}))

import App from '@/App'
import InvoicingModal from '@/components/InvoicingModal'
import ReportsModal from '@/components/ReportsModal'
import { ConfirmationProvider } from '@/components/ui/ConfirmDialog'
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
    getInvoices: vi.fn(),
    getCustomers: vi.fn(),
    getAvailableTaxYears: vi.fn(),
  }
})

function setViewportWidth(width: number) {
  act(() => {
    Object.defineProperty(window, 'innerWidth', {
      configurable: true,
      writable: true,
      value: width,
    })
    window.dispatchEvent(new Event('resize'))
  })
}

const sampleAccounts: ChartAccount[] = [
  { id: 1, code: '1010', name: 'Operating Checking', type: 'ASSET', description: '', active: true, createdAt: '', updatedAt: '' },
  { id: 2, code: '4010', name: 'Advisory Revenue', type: 'REVENUE', description: '', active: true, createdAt: '', updatedAt: '' },
  { id: 3, code: '6120', name: 'Cloud & Software', type: 'EXPENSE', description: '', active: true, createdAt: '', updatedAt: '' },
]

const sampleInvoices: Invoice[] = [
  {
    id: 1,
    invoiceNumber: 'INV-DEMO-009',
    clientName: 'Oneida Tech Partners',
    clientEmail: 'ops@oneidatech.example',
    clientAddress: '',
    issueDate: '2026-11-01',
    dueDate: '2026-12-01',
    items: '[]',
    subtotal: 16730,
    taxRate: 0,
    taxAmount: 0,
    totalAmount: 16730,
    amountPaid: 7750,
    balanceDue: 8980,
    notes: '',
    paymentTerms: 'Net 30',
    status: 'OVERDUE',
    createdAt: '',
    updatedAt: '',
  },
]

describe('Responsive Layout & Viewport Tier Adaptation', () => {
  const originalInnerWidth = window.innerWidth

  beforeEach(() => {
    vi.clearAllMocks()
    setViewportWidth(1280)
    window.history.pushState({}, '', '/option-3')

    vi.mocked(api.getChartAccounts).mockResolvedValue(sampleAccounts)
    vi.mocked(api.getSettings).mockResolvedValue({ CompanyName: 'UpNCoding', BooksClosedDate: '2026-03-31' })
    vi.mocked(api.getReviewQueueCounts).mockResolvedValue({ pending: 2, excluded: 0, warningsIgnored: 0, deleted: 0 })
    vi.mocked(api.getReviewQueue).mockResolvedValue({ status: 'ok', transactions: [], expenses: [], invoices: [], booksClosedDate: '2026-03-31' })
    vi.mocked(api.getFlaggedItems).mockResolvedValue({ transactions: [], expenses: [] })
    vi.mocked(api.getSummary).mockResolvedValue({
      totalIncome: 40709.15,
      totalDebits: 19103.34,
      totalExpenses: 19103.34,
      netIncome: 21605.81,
      netCashflow: 12048.05,
      transactionCount: 72,
      expenseCount: 49,
      unlinkedTxCount: 2,
      unlinkedExpCount: 3,
    })
    vi.mocked(api.getCashFlowReport).mockResolvedValue({
      startDate: '2026-04-01',
      endDate: '2026-11-30',
      totalCashIn: 40709.15,
      totalCashOut: 28661.1,
      netCashFlow: 12048.05,
      avgMonthlyInflow: 10000,
      avgMonthlyOutflow: 7000,
      savingsRatePercent: 28.3,
      periods: [
        { period: '2026-10', periodLabel: 'Oct 2026', cashIn: 8000, cashOut: 4000, netCashFlow: 4000, runningCashTotal: 5000, inflowCount: 3, outflowCount: 4 },
        { period: '2026-11', periodLabel: 'Nov 2026', cashIn: 9990, cashOut: 3190.54, netCashFlow: 6799.46, runningCashTotal: 11799.46, inflowCount: 4, outflowCount: 5 },
      ],
    })
    vi.mocked(api.getProfitLoss).mockResolvedValue({
      startDate: '2026-04-01',
      endDate: '2026-11-30',
      basis: 'ACCRUAL',
      revenue: [{ accountId: 2, accountCode: '4010', accountName: 'Advisory Revenue', total: 40709.15 }],
      totalRevenue: 40709.15,
      expenses: [{ accountId: 3, accountCode: '6120', accountName: 'Rent', total: 19103.34 }],
      totalExpenses: 19103.34,
      netIncome: 21605.81,
      uncategorizedTxCount: 1,
      uncategorizedExpCount: 1,
      excludedTxCount: 0,
      excludedTxTotal: 0,
      excludedExpCount: 0,
      excludedExpTotal: 0,
    })
    vi.mocked(api.getBalanceSheet).mockResolvedValue({
      asOfDate: '2026-11-30',
      basis: 'ACCRUAL',
      assets: [{ accountId: 1, accountCode: '1010', accountName: 'Checking', subType: 'BANK', isContra: false, balance: 26202.7 }],
      totalAssets: 26202.7,
      liabilities: [],
      totalLiabilities: 0,
      equity: [],
      netIncome: 21605.81,
      totalEquity: 26202.7,
      liabilitiesPlusEquity: 26202.7,
      isBalanced: true,
      varianceCents: 0,
    })
    vi.mocked(api.getARAgingReport).mockResolvedValue({
      asOfDate: '2026-11-30',
      basis: 'ACCRUAL',
      totalReceivables: 7380,
      totalCurrent: 850,
      totalOverdue: 6530,
      invoiceCount: 4,
      dsoDays: 30,
      delinquencyRate: 88.5,
      creditSales: 40709.15,
      salesDays: 30,
      buckets: [],
      clients: null,
    })
    vi.mocked(api.getAPAgingReport).mockResolvedValue({
      asOfDate: '2026-11-30',
      basis: 'ACCRUAL',
      totalPayables: 100,
      totalCurrent: 100,
      totalOverdue: 0,
      billCount: 1,
      buckets: [],
    })
    vi.mocked(api.getVendorSpendReport).mockResolvedValue({
      startDate: '2026-01-01',
      endDate: '2026-11-30',
      totalSpend: 19103.34,
      totalVendors: 3,
      top5Percent: 100,
      contractorsOver600: 2,
      contractorsOver600Nec: 1,
      vendors: [
        {
          vendorName: 'Cloudflare',
          totalSpend: 2400,
          transactionCount: 12,
          averageSpend: 200,
          percentOfTotal: 12.6,
          primaryCategoryCode: '6120',
          primaryCategoryName: 'Cloud & Software',
          lastDate: '2026-11-20',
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
      active: true,
      counts: { statements: 1, transactions: 10, expenses: 5, receipts: 5, invoices: 1 },
    })
    vi.mocked(api.getAvailableTaxYears).mockResolvedValue([2026, 2025])
    vi.mocked(api.getInvoices).mockResolvedValue({
      status: 'ok',
      invoices: sampleInvoices,
      summary: {
        invoiceCount: 1,
        totalInvoiced: 16730,
        totalUnpaid: 8980,
        totalPaid: 7750,
        overdueCount: 1,
      },
    })
    vi.mocked(api.getCustomers).mockResolvedValue({ customers: [] })
  })

  afterEach(() => {
    setViewportWidth(originalInnerWidth)
  })

  it('dynamically adapts sidebar tiers across desktop (1280), tablet (800), mobile (375), and super-small mobile (320)', async () => {
    const user = userEvent.setup()
    render(<App />)

    await waitFor(() => expect(screen.getByText('$40,709.15')).toBeInTheDocument())

    // Desktop (>=1024px): sidebar open by default, Collapse sidebar present, no mobile hamburger, zero horizontal overflow on <aside>
    const aside = screen.getByRole('navigation', { name: 'Primary Navigation' }).closest('aside')!
    expect(aside).toHaveClass('overflow-x-hidden')
    expect(screen.getByRole('button', { name: 'Collapse sidebar' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Open navigation menu' })).not.toBeInTheDocument()

    // Revenue KPI value never uses CSS truncate
    const revValue = screen.getByText('$40,709.15')
    expect(revValue).not.toHaveClass('truncate')
    expect(revValue).toHaveClass('fluid-kpi-xl')

    // Resize -> Tablet (800px): sidebar collapses automatically, no duplicate drawer menu button
    setViewportWidth(800)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Expand sidebar' })).toBeInTheDocument())
    expect(screen.queryByRole('button', { name: 'Open navigation menu' })).not.toBeInTheDocument()

    // Resize -> Mobile (375px): sidebar hidden off-canvas behind compact hamburger button
    setViewportWidth(375)
    const openMenuBtn = await screen.findByRole('button', { name: 'Open navigation menu' })
    expect(aside).toHaveClass('-translate-x-full')

    await user.click(openMenuBtn)
    expect(aside).toHaveClass('translate-x-0')
    expect(screen.getAllByRole('navigation', { name: 'Primary Navigation' })).toHaveLength(1)
    const closeMenuBtn = screen.getByRole('button', { name: 'Close navigation menu' })
    await user.click(closeMenuBtn)
    expect(aside).toHaveClass('-translate-x-full')

    // Resize -> Super-small mobile (320px): remains usable with single hamburger button
    setViewportWidth(320)
    expect(screen.getByRole('button', { name: 'Open navigation menu' })).toBeInTheDocument()
    expect(screen.getByText('$40,709.15')).toBeVisible()

    // Resize back -> Desktop (1280px): desktop controls restored seamlessly
    setViewportWidth(1280)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Collapse sidebar' })).toBeInTheDocument())
    expect(screen.queryByRole('button', { name: 'Open navigation menu' })).not.toBeInTheDocument()
  })

  it('never truncates currency totals in InvoicingModal and renders mobile cards on narrow screens', async () => {
    setViewportWidth(375)
    render(
      <ConfirmationProvider>
        <InvoicingModal isOpen onClose={() => {}} />
      </ConfirmationProvider>
    )

    await waitFor(() => expect(screen.getAllByText('$16,730.00').length).toBeGreaterThan(0))
    const totalInvoicedEl = screen.getAllByText('$16,730.00')[0]
    expect(totalInvoicedEl).not.toHaveClass('truncate')
    expect(totalInvoicedEl).toHaveClass('fluid-kpi-base')

    // DataTable swaps from HTML <table> to mobile cards at 375px while preserving invoice details
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
    expect(screen.getByText('Oneida Tech Partners')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Record Payment' })).toBeInTheDocument()
  })

  it('collapses Reports secondary controls and Vendor Spend warnings on narrow viewports (< 1024px)', async () => {
    const user = userEvent.setup()
    setViewportWidth(375)

    render(
      <ConfirmationProvider>
        <ReportsModal isOpen initialTab="vendor_spend" onClose={() => {}} />
      </ConfirmationProvider>
    )

    await waitFor(() => expect(screen.getAllByText('Cloudflare').length).toBeGreaterThan(0))

    // Compact controls toggle replaces stacked filter rows until expanded
    const filtersToggle = screen.getByRole('button', { name: /All Dates/i })
    expect(filtersToggle).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(filtersToggle)
    expect(filtersToggle).toHaveAttribute('aria-expanded', 'true')

    // Warning banner collapses verbose details behind "Details" toggle on narrow screens
    const detailsToggle = screen.getByRole('button', { name: /Details/i })
    expect(detailsToggle).toHaveAttribute('aria-expanded', 'false')
    await user.click(detailsToggle)
    expect(detailsToggle).toHaveAttribute('aria-expanded', 'true')

    // Vendor Spend switches to card layout instead of wide horizontal table on mobile
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
    const totalSpendEl = screen.getByText('$19,103.34')
    expect(totalSpendEl).not.toHaveClass('truncate')
    expect(totalSpendEl).toHaveClass('fluid-kpi-xl')
  })
})
