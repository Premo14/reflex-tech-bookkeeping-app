package controllers

import (
	"net/http"
	"testing"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/middleware"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
)

func setupTaxRateTestApp() *fiber.App {
	app := fiber.New()
	app.Use(middleware.AuditGateway())
	api := app.Group("/api")
	api.Get("/tax-rates", GetTaxRates)
	api.Post("/tax-rates", CreateTaxRate)
	api.Patch("/tax-rates/:id", UpdateTaxRate)
	api.Delete("/tax-rates/:id", DeleteTaxRate)
	api.Post("/invoices", CreateInvoice)
	api.Get("/invoices/:id", GetInvoice)
	api.Post("/invoices/:id/pay-cash", MarkInvoicePaidCash)
	api.Get("/reports/sales-tax-liability", GetSalesTaxLiabilityReport)
	return app
}

func TestTaxRate_CRUD_LineLevelInvoiceGLAndJurisdictionReport(t *testing.T) {
	_, byCode := setupSubledgerTestApp(t)
	app := setupTaxRateTestApp()

	salesTaxAcc := byCode["2150"]
	revAcc := byCode["4010"]
	if salesTaxAcc.ID == 0 || revAcc.ID == 0 {
		t.Fatalf("expected seeded 2150 and 4010 accounts")
	}

	// 1. Create NY State 4%, Oneida County 4.75%, Exempt 0%, and an unused deletable rate
	code, resNY := doJSONMap(t, app, http.MethodPost, "/api/tax-rates", map[string]interface{}{
		"name":         "NY State Sales Tax",
		"code":         "NY-STATE-4",
		"jurisdiction": "New York State",
		"agency":       "NY DTF",
		"ratePercent":  4.0,
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 for NY tax rate, got %d %v", code, resNY)
	}
	nyID := uint(resNY["taxRate"].(map[string]interface{})["id"].(float64))

	code, resCounty := doJSONMap(t, app, http.MethodPost, "/api/tax-rates", map[string]interface{}{
		"name":                "Oneida County Sales Tax",
		"code":                "ONEIDA-475",
		"jurisdiction":        "Oneida County",
		"agency":              "Oneida County Treasurer",
		"ratePercent":         4.75,
		"taxPayableAccountId": salesTaxAcc.ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 for County tax rate, got %d %v", code, resCounty)
	}
	countyID := uint(resCounty["taxRate"].(map[string]interface{})["id"].(float64))

	code, resExempt := doJSONMap(t, app, http.MethodPost, "/api/tax-rates", map[string]interface{}{
		"name":         "Resale Exempt",
		"code":         "EXEMPT-0",
		"jurisdiction": "Exempt",
		"agency":       "—",
		"ratePercent":  0,
		"isTaxExempt":  true,
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 for Exempt tax rate, got %d %v", code, resExempt)
	}
	exemptID := uint(resExempt["taxRate"].(map[string]interface{})["id"].(float64))

	code, resUnused := doJSONMap(t, app, http.MethodPost, "/api/tax-rates", map[string]interface{}{
		"name":         "Unused Local Tax",
		"code":         "UNUSED-1",
		"jurisdiction": "Test",
		"ratePercent":  1.5,
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 for Unused tax rate, got %d %v", code, resUnused)
	}
	unusedID := uint(resUnused["taxRate"].(map[string]interface{})["id"].(float64))

	// PATCH & DELETE unused rate
	code, patchRes := doJSONMap(t, app, http.MethodPatch, "/api/tax-rates/"+itoa(unusedID), map[string]interface{}{
		"agency": "Local Tax Collector",
	})
	if code != http.StatusOK || patchRes["taxRate"].(map[string]interface{})["agency"] != "Local Tax Collector" {
		t.Fatalf("expected 200 PATCH taxRate, got %d %v", code, patchRes)
	}
	if code, _ = doJSONMap(t, app, http.MethodDelete, "/api/tax-rates/"+itoa(unusedID), nil); code != http.StatusOK {
		t.Fatalf("expected 200 deleting unused taxRate, got %d", code)
	}

	// 2. Create invoice with 2 taxable lines (NY 4% on $1000, Oneida 4.75% on $200 after 10% discount on $200 = $180? No: $1000 + $200 + $500 exempt)
	// Line 1: qty 1 * $1000, NY 4.0% -> $40.00 tax
	// Line 2: qty 2 * $100, Oneida 4.75% -> $9.50 tax
	// Line 3: qty 1 * $500, Exempt 0% -> $0.00 tax
	code, invRes := doJSONMap(t, app, http.MethodPost, "/api/invoices", map[string]interface{}{
		"invoiceNumber":     "INV-TAX-001",
		"clientName":        "Utica Manufacturing Co",
		"issueDate":         "2026-04-10",
		"dueDate":           "2026-05-10",
		"status":            "SENT",
		"categoryAccountId": revAcc.ID,
		"items": []map[string]interface{}{
			{
				"description":    "Taxable Equipment",
				"quantity":       1,
				"unitPrice":      1000,
				"chartAccountId": revAcc.ID,
				"taxRateId":      nyID,
			},
			{
				"description":    "Local Hardware Supplies",
				"quantity":       2,
				"unitPrice":      100,
				"chartAccountId": revAcc.ID,
				"taxRateId":      countyID,
			},
			{
				"description":    "Wholesale Resale Service",
				"quantity":       1,
				"unitPrice":      500,
				"chartAccountId": revAcc.ID,
				"taxRateId":      exemptID,
			},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 invoice create, got %d %v", code, invRes)
	}
	invID := uint(invRes["invoice"].(map[string]interface{})["id"].(float64))

	var inv models.Invoice
	if err := db.DB.Preload("LineItems").First(&inv, invID).Error; err != nil {
		t.Fatalf("failed loading invoice: %v", err)
	}
	if inv.Subtotal.Cents != 170000 {
		t.Fatalf("expected subtotal 170000 cents, got %d", inv.Subtotal.Cents)
	}
	if inv.TaxAmount.Cents != 4950 {
		t.Fatalf("expected line-summed taxAmount 4950 cents ($40.00 + $9.50), got %d", inv.TaxAmount.Cents)
	}
	if inv.TotalAmount.Cents != 174950 {
		t.Fatalf("expected totalAmount 174950 cents, got %d", inv.TotalAmount.Cents)
	}

	// Referenced rate cannot be deleted -> 409
	if code, _ = doJSONMap(t, app, http.MethodDelete, "/api/tax-rates/"+itoa(nyID), nil); code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict deleting referenced taxRate, got %d", code)
	}

	// Verify GL JournalEntry balanced & credits 2150 for $49.50
	var je models.JournalEntry
	if err := db.DB.Preload("Lines").Where("source_type = ? AND source_id = ?", "INVOICE", inv.ID).First(&je).Error; err != nil {
		t.Fatalf("expected INVOICE journal entry: %v", err)
	}
	var drSum, crSum, cr2150 int64
	for _, l := range je.Lines {
		drSum += l.Debit.Cents
		crSum += l.Credit.Cents
		if l.ChartAccountID == salesTaxAcc.ID {
			cr2150 += l.Credit.Cents
		}
	}
	if drSum != crSum || drSum != 174950 {
		t.Fatalf("expected balanced GL 174950 cents, got DR=%d CR=%d", drSum, crSum)
	}
	if cr2150 != 4950 {
		t.Fatalf("expected 2150 credit 4950 cents, got %d", cr2150)
	}

	// 3. Accrual Sales Tax Liability Report breaks out both jurisdictions + exempt
	code, repAccrual := doJSONMap(t, app, http.MethodGet, "/api/reports/sales-tax-liability?startDate=2026-04-01&endDate=2026-04-30&basis=ACCRUAL", nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 accrual sales tax report, got %d %v", code, repAccrual)
	}
	reportMap := repAccrual["report"].(map[string]interface{})
	if reportMap["totalTaxCollected"].(float64) != 49.5 {
		t.Fatalf("expected accrual totalTaxCollected 49.5, got %v", reportMap["totalTaxCollected"])
	}
	if reportMap["totalTaxableSales"].(float64) != 1200 {
		t.Fatalf("expected accrual totalTaxableSales 1200, got %v", reportMap["totalTaxableSales"])
	}
	if reportMap["totalExemptSales"].(float64) != 500 {
		t.Fatalf("expected accrual totalExemptSales 500, got %v", reportMap["totalExemptSales"])
	}
	jurisdictions := reportMap["jurisdictions"].([]interface{})
	if len(jurisdictions) != 3 {
		t.Fatalf("expected 3 jurisdiction rows (NY, Oneida, Exempt), got %d", len(jurisdictions))
	}

	// 4. CASH basis before payment should show 0 tax collected
	code, repCashEmpty := doJSONMap(t, app, http.MethodGet, "/api/reports/sales-tax-liability?startDate=2026-04-01&endDate=2026-04-30&basis=CASH", nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 cash sales tax report, got %d", code)
	}
	if repCashEmpty["report"].(map[string]interface{})["totalTaxCollected"].(float64) != 0 {
		t.Fatalf("expected 0 cash tax before payment, got %v", repCashEmpty["report"])
	}

	// Record full cash payment in May -> May CASH report reflects $49.50
	if code, payRes := doJSONMap(t, app, http.MethodPost, "/api/invoices/"+itoa(inv.ID)+"/pay-cash", map[string]interface{}{
		"paidDate": "2026-05-05",
		"notes":    "Cash settled",
	}); code != http.StatusOK {
		t.Fatalf("expected 200 pay-cash, got %d %v", code, payRes)
	}

	code, repCashPaid := doJSONMap(t, app, http.MethodGet, "/api/reports/sales-tax-liability?startDate=2026-05-01&endDate=2026-05-31&basis=CASH", nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 cash paid report, got %d", code)
	}
	paidReportMap := repCashPaid["report"].(map[string]interface{})
	if paidReportMap["totalTaxCollected"].(float64) != 49.5 {
		t.Fatalf("expected 49.5 cash tax after full May payment, got %v", paidReportMap["totalTaxCollected"])
	}
}
