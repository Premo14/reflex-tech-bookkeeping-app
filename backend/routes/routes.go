package routes

import (
	"reflex-tech-bookkeeping-app-api/controllers"
	"reflex-tech-bookkeeping-app-api/middleware"

	"github.com/gofiber/fiber/v3"
)

func SetupRoutes(app *fiber.App) {
	// Container & Reverse-Proxy Health Checks
	app.Get("/health", controllers.GetSystemHealth)

	api := app.Group("/api")
	api.Use(middleware.AuditGateway())

	// Health Check
	api.Get("/health", controllers.GetSystemHealth)

	// Local AI readiness, model download progress & receipt queue
	api.Get("/ai/status", controllers.GetAIStatus)
	api.Post("/ai/clear-recent", controllers.ClearAIRecent)

	// Frontend File Upload
	api.Post("/upload", controllers.UploadFile)

	// Chart of Accounts
	api.Get("/accounts", controllers.GetChartAccounts)
	api.Post("/accounts", controllers.CreateChartAccount)
	api.Get("/accounts/:id/register", controllers.GetAccountRegister)
	api.Patch("/accounts/:id", controllers.UpdateChartAccount)
	api.Delete("/accounts/:id", controllers.DeleteChartAccount)

	// General Ledger & Manual Journal Entries
	api.Get("/journal-entries", controllers.GetJournalEntries)
	api.Post("/journal-entries", controllers.CreateManualJournalEntry)
	api.Post("/journal-entries/year-end-close", controllers.ExecuteYearEndClose)
	api.Post("/journal-entries/post-auto-reversals", controllers.PostDueAccruals)
	api.Get("/journal-entries/:id", controllers.GetJournalEntry)
	api.Patch("/journal-entries/:id", controllers.UpdateManualJournalEntry)
	api.Post("/journal-entries/:id/void", controllers.VoidManualJournalEntry)
	api.Post("/journal-entries/:id/reverse", controllers.ReverseManualJournalEntry)

	// Automated Bank Rules
	api.Get("/rules", controllers.GetRules)
	api.Get("/rules/suggestions", controllers.GetRuleSuggestions)
	api.Post("/rules", controllers.CreateRule)
	api.Get("/rules/:id", controllers.GetRule)
	api.Patch("/rules/:id", controllers.UpdateRule)
	api.Delete("/rules/:id", controllers.DeleteRule)
	api.Post("/rules/reorder", controllers.ReorderRules)
	api.Post("/rules/apply-all", controllers.ApplyAllRules)
	api.Post("/rules/preview", controllers.TestRulePreview)

	// Invoicing & Receivable Matching
	api.Get("/invoices", controllers.GetInvoices)
	api.Post("/invoices", controllers.CreateInvoice)
	api.Get("/invoices/:id", controllers.GetInvoice)
	api.Patch("/invoices/:id", controllers.UpdateInvoice)
	api.Delete("/invoices/:id", controllers.DeleteInvoice)
	api.Post("/invoices/:id/match-payment", controllers.MatchInvoicePayment)
	api.Post("/invoices/:id/pay-cash", controllers.MarkInvoicePaidCash)
	api.Post("/invoices/:id/unmatch-payment", controllers.UnmatchInvoicePayment)
	api.Post("/invoices/:id/credit-memo", controllers.CreateInvoiceCreditMemo)
	api.Post("/invoices/:id/write-off", controllers.WriteOffInvoiceBadDebt)
	api.Get("/invoices/:id/candidates", controllers.GetMatchingDeposits)

	// Counterparties (Vendors & Customers) & Customer Retainers
	api.Get("/vendors", controllers.GetVendors)
	api.Post("/vendors", controllers.CreateVendor)
	api.Put("/vendors/:id", controllers.UpdateVendor)
	api.Patch("/vendors/:id", controllers.UpdateVendor)
	api.Post("/vendors/:id/w9", controllers.UploadVendorW9)
	api.Delete("/vendors/:id", controllers.DeleteVendor)
	api.Get("/customers", controllers.GetCustomers)
	api.Post("/customers", controllers.CreateCustomer)
	api.Put("/customers/:id", controllers.UpdateCustomer)
	api.Patch("/customers/:id", controllers.UpdateCustomer)
	api.Delete("/customers/:id", controllers.DeleteCustomer)
	api.Post("/counterparties/sync", controllers.SyncCounterpartiesFromHistory)

	api.Get("/retainers", controllers.GetCustomerRetainers)
	api.Post("/retainers", controllers.CreateCustomerRetainer)
	api.Post("/retainers/:id/apply", controllers.ApplyCustomerRetainerToInvoice)
	api.Post("/retainers/:id/void", controllers.VoidCustomerRetainer)

	// A/P Bill Pay Runs
	api.Get("/bills/unpaid", controllers.GetUnpaidBills)
	api.Get("/bill-payments", controllers.GetBillPayments)
	api.Post("/bill-payments", controllers.CreateBillPayment)
	api.Post("/bill-payments/:id/void", controllers.VoidBillPayment)

	// Accrual Schedules, Fixed Assets & Loan Amortization
	api.Get("/accruals", controllers.GetAccrualSchedules)
	api.Post("/accruals", controllers.CreateAccrualSchedule)
	api.Post("/accruals/post-due", controllers.PostDueAccruals)
	api.Post("/accruals/:id/cancel", controllers.CancelAccrualSchedule)
	api.Post("/accruals/lines/:lineId/reverse", controllers.ReverseAccrualLineHandler)

	api.Get("/fixed-assets", controllers.GetFixedAssets)
	api.Get("/fixed-assets/export", controllers.ExportFixedAssetRegister)
	api.Post("/fixed-assets", controllers.CreateFixedAsset)
	api.Patch("/fixed-assets/:id", controllers.UpdateFixedAsset)
	api.Delete("/fixed-assets/:id", controllers.DeleteFixedAsset)
	api.Post("/fixed-assets/post-depreciation", controllers.PostMonthlyAssetDepreciation)
	api.Post("/fixed-assets/depreciation/:entryId/reverse", controllers.ReverseAssetDepreciationHandler)
	api.Post("/fixed-assets/:id/dispose", controllers.DisposeFixedAssetHandler)

	api.Get("/loans", controllers.GetLoans)
	api.Get("/loans/export", controllers.ExportLoansSchedule)
	api.Post("/loans", controllers.CreateLoan)
	api.Patch("/loans/:id", controllers.UpdateLoan)
	api.Post("/loans/:id/payoff", controllers.PayoffLoanHandler)
	api.Post("/loans/lines/:lineId/pay", controllers.RecordLoanPayment)
	api.Post("/loans/lines/:lineId/reverse", controllers.ReverseLoanPaymentHandler)
	api.Delete("/loans/:id", controllers.DeleteLoan)

	// Recurring Templates Scheduler
	api.Get("/recurring", controllers.GetRecurringTemplates)
	api.Post("/recurring", controllers.CreateRecurringTemplate)
	api.Patch("/recurring/:id", controllers.UpdateRecurringTemplate)
	api.Delete("/recurring/:id", controllers.DeleteRecurringTemplate)
	api.Post("/recurring/run-due", controllers.RunDueRecurringTemplatesHandler)

	// Global Settings (Books Closed Date)
	api.Get("/settings", controllers.GetSettings)
	api.Post("/settings", controllers.UpdateSettings)
	api.Get("/settings/audit-logs", controllers.GetAuditLogs)
	api.Get("/settings/close-preflight", controllers.GetClosePreflight)
	api.Get("/settings/directories", controllers.BrowseDirectories)

	// Application-wide Activity Audit Logs
	api.Get("/audit-logs", controllers.GetActivityAuditLogs)
	api.Get("/audit-logs/export", controllers.ExportActivityAuditLogsCSV)
	// Per-record history MUST be registered ABOVE /audit-logs/:id so
	// :entityType never collides with the :id wildcard.
	api.Get("/audit-logs/record/:entityType/:entityId", controllers.GetRecordAuditHistory)
	api.Get("/audit-logs/:id", controllers.GetActivityAuditLogDetail)
	api.Post("/audit-logs/:id/undo", controllers.UndoActivityAuditLog)

	// Database Snapshots
	api.Get("/snapshots", controllers.ListDatabaseSnapshots)
	api.Post("/snapshots", controllers.CreateManualSnapshot)
	api.Patch("/snapshots/config", controllers.UpdateSnapshotConfig)
	api.Get("/snapshots/:id/download", controllers.DownloadDatabaseSnapshot)
	api.Post("/snapshots/:id/restore", controllers.RestoreDatabaseSnapshot)
	api.Delete("/snapshots/:id", controllers.DeleteDatabaseSnapshot)
	// Review Queue
	api.Get("/review-queue", controllers.GetReviewQueue)
	api.Get("/review-queue/counts", controllers.GetReviewQueueCounts)
	api.Post("/review-queue/resolve", controllers.ResolveQueueItems)
	api.Post("/review-queue/batch-categorize", controllers.BatchCategorizeItems)

	// Real-Time Events (Server-Sent Events)
	api.Get("/events", controllers.HandleSSEStream)

	// Excluding items from the books (cascades through link groups)
	api.Post("/items/exclude-preview", controllers.ExcludePreview)
	api.Post("/items/exclude-bulk-preview", controllers.ExcludeBulkPreview)
	api.Post("/items/exclude", controllers.ExcludeItem)
	api.Post("/items/exclude-bulk", controllers.ExcludeBulk)
	api.Post("/items/restore", controllers.RestoreItem)
	api.Post("/items/restore-bulk", controllers.RestoreBulk)
	api.Post("/items/delete-bulk", controllers.DeleteBulk)
	api.Post("/items/restore-deleted", controllers.RestoreDeletedBulk)
	api.Post("/items/move-to-excluded", controllers.MoveDeletedToExcludedBulk)
	api.Post("/items/delete-permanent", controllers.DeletePermanentBulk)

	// Bank Transactions
	api.Get("/transactions/export", controllers.ExportTransactionsCSV)
	api.Get("/transactions", controllers.GetTransactions)
	api.Post("/transactions", controllers.CreateTransaction) // manual entry
	api.Get("/transactions/:id", controllers.GetTransaction)
	api.Patch("/transactions/:id", controllers.UpdateTransaction)
	api.Delete("/transactions/:id", controllers.DeleteTransaction)

	// Expenses & Receipts
	api.Get("/expenses/export", controllers.ExportExpensesCSV)
	api.Get("/expenses", controllers.GetExpenses)
	api.Post("/expenses", controllers.CreateExpense) // manual entry
	api.Post("/expenses/merge", controllers.MergeExpenses)
	api.Get("/expenses/:id", controllers.GetExpense)
	api.Patch("/expenses/:id", controllers.UpdateExpense)
	api.Delete("/expenses/:id", controllers.DeleteExpense)
	api.Post("/expenses/:id/split", controllers.SplitExpense)
	api.Post("/expenses/:id/receipt", controllers.UploadReceiptToExpense) // manual receipt upload
	api.Delete("/receipts/:id", controllers.DeleteReceipt)

	// Unified Document Vault
	api.Get("/documents", controllers.GetDocuments)
	api.Patch("/documents/:source/:id", controllers.UpdateDocumentMeta)

	// Mark Expense as Cash (bypasses reconciliation requirement)
	api.Patch("/expenses/:id/cash", controllers.MarkExpenseAsCash)
	api.Patch("/reconciliation/cash/:id", controllers.MarkExpenseAsCash)

	// Reconciliation
	api.Get("/reconciliation/flagged", controllers.GetFlaggedItems)
	api.Post("/reconciliation/run", controllers.TriggerReconciliation)
	api.Post("/reconciliation/link", controllers.LinkExpenseToTransaction)
	api.Post("/reconciliation/link-expense-invoice", controllers.LinkExpenseToInvoice)
	api.Post("/reconciliation/unlink-expense-invoice", controllers.UnlinkExpenseFromInvoice)
	api.Post("/reconciliation/create-and-link", controllers.CreateAndLink)
	api.Post("/reconciliation/unlink", controllers.UnlinkExpense)
	api.Get("/reconciliation/unlinked", controllers.GetUnlinkedItems)
	api.Post("/reconciliation/pair-transfer", controllers.PairInterAccountTransfer)
	api.Get("/statements/:id/reconcile", controllers.GetStatementReconciliation)
	api.Post("/statements/:id/reconcile", controllers.FinishStatementReconciliation)
	api.Get("/reconciliations/workspace", controllers.GetReconciliationWorkspace)
	api.Get("/reconciliations", controllers.ListStatementReconciliations)
	api.Post("/reconciliations", controllers.SaveStatementReconciliation)
	api.Post("/reconciliations/:id/reopen", controllers.ReopenStatementReconciliation)
	api.Post("/reconciliation/settle-clearing", controllers.SettleProcessorClearing)

	// Period Summary (totals bar)
	api.Get("/summary", controllers.GetSummary)

	// Tax Rates
	api.Get("/tax-rates", controllers.GetTaxRates)
	api.Post("/tax-rates", controllers.CreateTaxRate)
	api.Patch("/tax-rates/:id", controllers.UpdateTaxRate)
	api.Delete("/tax-rates/:id", controllers.DeleteTaxRate)

	// Reports
	api.Get("/reports/available-tax-years", controllers.GetAvailableTaxYears)
	api.Get("/reports/pl", controllers.GetProfitLoss)
	api.Get("/reports/balance-sheet", controllers.GetBalanceSheet)
	api.Get("/reports/schedule-c", controllers.GetScheduleCReport)
	api.Get("/reports/tax-summary", controllers.GetEntityTaxSummary)
	api.Get("/reports/sales-tax-liability", controllers.GetSalesTaxLiabilityReport)
	api.Get("/reports/tax-pack", controllers.ExportTaxPackZip)
	api.Get("/reports/cash-flow", controllers.GetCashFlowSummary)
	api.Get("/reports/vendor-spend", controllers.GetVendorSpendReport)
	api.Get("/reports/customer-income", controllers.GetCustomerIncomeReport)
	api.Get("/reports/ar-aging", controllers.GetARAgingReport)
	api.Get("/reports/ap-aging", controllers.GetAPAgingReport)
	api.Get("/reports/trial-balance", controllers.GetTrialBalance)
	api.Get("/reports/trial-balance/export", controllers.ExportTrialBalanceCSV)
	api.Get("/reports/general-ledger", controllers.GetGeneralLedgerReport)
	api.Get("/reports/tie-out-health", controllers.GetTieOutDiagnostics)
	api.Get("/reports/drilldown", controllers.GetReportDrilldown)
	api.Get("/reports/:reportKey/export", controllers.ExportReportXLSX)

	// System Snapshot & Full JSON Backup
	api.Get("/system/backup/export", controllers.ExportSystemBackupJSON)
	api.Post("/system/backup/restore", controllers.RestoreSystemBackupJSON)

	// Guided Migration & Saved Spreadsheet Mapping Profiles
	api.Get("/imports/mapping-profiles", controllers.GetCsvMappingProfiles)
	api.Post("/imports/mapping-profiles", controllers.SaveCsvMappingProfile)
	api.Delete("/imports/mapping-profiles/:id", controllers.DeleteCsvMappingProfile)
	api.Post("/imports/bank-statement/preview", controllers.PreviewMappedBankImport)
	api.Post("/imports/bank-statement/commit", controllers.CommitMappedBankImport)
	api.Post("/imports/coa/preview", controllers.PreviewCoAImport)
	api.Post("/imports/coa/commit", controllers.CommitCoAImport)
	api.Post("/imports/trial-balance/preview", controllers.PreviewTrialBalanceImport)
	api.Post("/imports/trial-balance/commit", controllers.CommitTrialBalanceImport)
	api.Post("/imports/counterparties/preview", controllers.PreviewCounterpartiesImport)
	api.Post("/imports/counterparties/commit", controllers.CommitCounterpartiesImport)

	// Client Demo Sandbox Controls
	api.Get("/demo/status", controllers.GetDemoStatus)
	api.Post("/demo/seed", controllers.SeedDemoData)
	api.Post("/demo/reset", controllers.ResetDemoData)
	api.Post("/demo/remove", controllers.RemoveDemoData)
}
