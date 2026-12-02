package controllers

import (
	"bytes"
	"encoding/json"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"testing"
)

func doJSONMap(t *testing.T, app *fiber.App, method, path string, body interface{}) (int, map[string]interface{}) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if raw, ok := body.(string); ok {
			buf.WriteString(raw)
		} else if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer resp.Body.Close()

	var out map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func seedPhase1Accounts(t *testing.T, gdb interface{}) map[string]models.ChartAccount {
	t.Helper()
	db.InitSchemaAndSeed(db.DB)
	var list []models.ChartAccount
	if err := db.DB.Find(&list).Error; err != nil {
		t.Fatalf("failed to load seeded accounts: %v", err)
	}
	byCode := make(map[string]models.ChartAccount, len(list))
	for _, a := range list {
		byCode[a.Code] = a
	}
	return byCode
}

func setupSubledgerTestApp(t *testing.T) (*fiber.App, map[string]models.ChartAccount) {
	t.Helper()
	database := setupTestDB(t)
	t.Cleanup(teardownTestDB)
	db.InitSchemaAndSeed(database)

	var accounts []models.ChartAccount
	require.NoError(t, database.Find(&accounts).Error)
	byCode := make(map[string]models.ChartAccount, len(accounts))
	for _, a := range accounts {
		byCode[a.Code] = a
	}

	app := newTestApp()
	api := app.Group("/api")
	api.Get("/vendors", GetVendors)
	api.Post("/vendors", CreateVendor)
	api.Put("/vendors/:id", UpdateVendor)
	api.Delete("/vendors/:id", DeleteVendor)
	api.Get("/customers", GetCustomers)
	api.Post("/customers", CreateCustomer)
	api.Put("/customers/:id", UpdateCustomer)
	api.Delete("/customers/:id", DeleteCustomer)
	api.Post("/counterparties/sync", SyncCounterpartiesFromHistory)

	api.Get("/retainers", GetCustomerRetainers)
	api.Post("/retainers", CreateCustomerRetainer)
	api.Post("/retainers/:id/apply", ApplyCustomerRetainerToInvoice)
	api.Post("/retainers/:id/void", VoidCustomerRetainer)

	api.Get("/bills/unpaid", GetUnpaidBills)
	api.Get("/bill-payments", GetBillPayments)
	api.Post("/bill-payments", CreateBillPayment)
	api.Post("/bill-payments/:id/void", VoidBillPayment)

	api.Post("/invoices/:id/match-payment", MatchInvoicePayment)
	api.Post("/invoices/:id/credit-memo", CreateInvoiceCreditMemo)
	api.Post("/invoices/:id/write-off", WriteOffInvoiceBadDebt)

	api.Patch("/transactions/:id", UpdateTransaction)
	api.Delete("/transactions/:id", DeleteTransaction)
	api.Get("/reconciliations/workspace", GetReconciliationWorkspace)
	api.Get("/reconciliations", ListStatementReconciliations)
	api.Post("/reconciliations", SaveStatementReconciliation)
	api.Post("/reconciliations/:id/reopen", ReopenStatementReconciliation)
	api.Post("/reconciliation/settle-clearing", SettleProcessorClearing)

	api.Get("/reports/tie-out-health", GetTieOutDiagnostics)
	api.Get("/reports/trial-balance", GetTrialBalance)
	api.Get("/reports/pl", GetProfitLoss)
	api.Get("/system/backup/export", ExportSystemBackupJSON)
	api.Post("/system/backup/restore", RestoreSystemBackupJSON)

	return app, byCode
}

func doSubledgerJSONReq(t *testing.T, app *fiber.App, method, path string, body interface{}) (int, map[string]interface{}) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var out map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func getGLNetCents(t *testing.T, code, basis string) int64 {
	t.Helper()
	var acc models.ChartAccount
	require.NoError(t, db.DB.Where("code = ?", code).First(&acc).Error)
	var sums struct {
		DR models.Money `gorm:"column:dr"`
		CR models.Money `gorm:"column:cr"`
	}
	err := db.DB.Table("journal_lines jl").
		Select("COALESCE(SUM(jl.debit), 0) as dr, COALESCE(SUM(jl.credit), 0) as cr").
		Joins("JOIN journal_entries je ON je.id = jl.journal_entry_id").
		Where("jl.chart_account_id = ? AND COALESCE(je.status, 'POSTED') NOT IN ('DRAFT', 'VOIDED')", acc.ID).
		Where("je.basis_scope IN ?", glBasisFilter(basis)).
		Scan(&sums).Error
	require.NoError(t, err)
	if acc.Type == "ASSET" || acc.Type == "EXPENSE" || acc.Type == "COGS" {
		return sums.DR.Cents - sums.CR.Cents
	}
	return sums.CR.Cents - sums.DR.Cents
}

func itoa(v uint) string {
	b, _ := json.Marshal(v)
	return string(b)
}
