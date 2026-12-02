package controllers

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/stretchr/testify/require"
)

func TestRecurringTemplates_GeneratesDueInvoiceBillAndJournalEntry(t *testing.T) {
	app, byCode := setupSubledgerTestApp(t)
	app.Get("/api/recurring", GetRecurringTemplates)
	app.Post("/api/recurring", CreateRecurringTemplate)
	app.Patch("/api/recurring/:id", UpdateRecurringTemplate)
	app.Delete("/api/recurring/:id", DeleteRecurringTemplate)
	app.Post("/api/recurring/run-due", RunDueRecurringTemplatesHandler)

	revAcc := byCode["4010"].ID
	expAcc := byCode["5120"].ID
	chkAcc := byCode["1010"].ID

	// 1. Recurring Invoice ($500)
	invSpec, _ := json.Marshal(map[string]interface{}{
		"clientName":        "Monthly Retainer Client",
		"categoryAccountId": revAcc,
		"dueDays":           15,
		"items": []map[string]interface{}{
			{
				"description":    "Monthly Support Retainer",
				"quantity":       1,
				"unitPrice":      500,
				"chartAccountId": revAcc,
			},
		},
	})
	st, resInv := doSubledgerJSONReq(t, app, http.MethodPost, "/api/recurring", map[string]interface{}{
		"name":         "Retainer Client Monthly",
		"entityType":   "INVOICE",
		"frequency":    "MONTHLY",
		"startDate":    "2026-03-01",
		"autoPost":     true,
		"templateJson": string(invSpec),
	})
	require.Equal(t, http.StatusCreated, st)
	invTmplID := uint(resInv["template"].(map[string]interface{})["id"].(float64))

	// 2. Recurring AP Bill ($200)
	billSpec, _ := json.Marshal(map[string]interface{}{
		"vendor":         "AWS Hosting",
		"description":    "Monthly Cloud Hosting",
		"amount":         200.00,
		"dueDays":        10,
		"chartAccountId": expAcc,
	})
	st, resBill := doSubledgerJSONReq(t, app, http.MethodPost, "/api/recurring", map[string]interface{}{
		"name":         "AWS Monthly Bill",
		"entityType":   "BILL",
		"frequency":    "MONTHLY",
		"startDate":    "2026-03-01",
		"autoPost":     true,
		"templateJson": string(billSpec),
	})
	require.Equal(t, http.StatusCreated, st)
	billTmplID := uint(resBill["template"].(map[string]interface{})["id"].(float64))

	// 3. Recurring Manual Journal Entry ($150 DR Expense / CR Checking)
	jeSpec, _ := json.Marshal(map[string]interface{}{
		"memo": "Monthly Bank Fee Accrual",
		"lines": []map[string]interface{}{
			{"chartAccountId": expAcc, "debit": 150.00, "credit": 0, "description": "Fee debit"},
			{"chartAccountId": chkAcc, "debit": 0, "credit": 150.00, "description": "Checking credit"},
		},
	})
	st, resJE := doSubledgerJSONReq(t, app, http.MethodPost, "/api/recurring", map[string]interface{}{
		"name":         "Bank Fee Entry",
		"entityType":   "JOURNAL_ENTRY",
		"frequency":    "MONTHLY",
		"startDate":    "2026-03-01",
		"autoPost":     true,
		"templateJson": string(jeSpec),
	})
	require.Equal(t, http.StatusCreated, st)
	jeTmplID := uint(resJE["template"].(map[string]interface{})["id"].(float64))

	// Run due asOf 2026-03-05 -> generates 3 entries cleanly
	st, run1 := doSubledgerJSONReq(t, app, http.MethodPost, "/api/recurring/run-due", map[string]interface{}{
		"asOfDate": "2026-03-05",
	})
	require.Equal(t, http.StatusOK, st)
	require.Equal(t, float64(3), run1["generated"])
	require.Equal(t, float64(0), run1["skippedClosed"])

	// Verify created Invoice, Bill, and Manual JournalEntry + GL balance
	var invCount, billCount, jeCount int64
	db.DB.Model(&models.Invoice{}).Where("invoice_number LIKE 'INV-REC-%' AND status = 'SENT'").Count(&invCount)
	db.DB.Model(&models.Expense{}).Where("bill_number LIKE 'BILL-REC-%' AND record_type = 'BILL'").Count(&billCount)
	db.DB.Model(&models.JournalEntry{}).Where("entry_number LIKE 'JE-REC-%' AND source_type = 'MANUAL'").Count(&jeCount)
	require.Equal(t, int64(1), invCount)
	require.Equal(t, int64(1), billCount)
	require.Equal(t, int64(1), jeCount)

	// Verify NextRunDate advanced to 2026-04-01
	for _, id := range []uint{invTmplID, billTmplID, jeTmplID} {
		var tRow models.RecurringTemplate
		require.NoError(t, db.DB.First(&tRow, id).Error)
		require.Equal(t, 1, tRow.GeneratedCount)
		require.Equal(t, time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), tRow.NextRunDate.UTC().Format("2006-01-02"))
	}

	// Second run on same date is idempotent (0 generated)
	st, run2 := doSubledgerJSONReq(t, app, http.MethodPost, "/api/recurring/run-due", map[string]interface{}{
		"asOfDate": "2026-03-05",
	})
	require.Equal(t, http.StatusOK, st)
	require.Equal(t, float64(0), run2["generated"])

	// Trial Balance balanced
	st, tbRes := doSubledgerJSONReq(t, app, http.MethodGet, "/api/reports/trial-balance?basis=ACCRUAL", nil)
	require.Equal(t, http.StatusOK, st)
	require.Equal(t, true, tbRes["report"].(map[string]interface{})["isBalanced"])
}
