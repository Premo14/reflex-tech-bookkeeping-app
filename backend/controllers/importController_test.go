package controllers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/stretchr/testify/require"
)

func buildImportMultipartRequest(t *testing.T, urlPath, fieldName, filename string, fileBytes []byte, fields map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile(fieldName, filename)
	require.NoError(t, err)
	_, err = part.Write(fileBytes)
	require.NoError(t, err)
	for k, v := range fields {
		require.NoError(t, mw.WriteField(k, v))
	}
	require.NoError(t, mw.Close())

	req := httptest.NewRequest(http.MethodPost, urlPath, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestImportController_CoA_TrialBalance_Counterparties_AndSavedBankProfile(t *testing.T) {
	setupUploadDirs()
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := newTestApp()
	app.Get("/api/imports/mapping-profiles", GetCsvMappingProfiles)
	app.Post("/api/imports/mapping-profiles", SaveCsvMappingProfile)
	app.Delete("/api/imports/mapping-profiles/:id", DeleteCsvMappingProfile)
	app.Post("/api/imports/bank-statement/preview", PreviewMappedBankImport)
	app.Post("/api/imports/bank-statement/commit", CommitMappedBankImport)
	app.Post("/api/imports/coa/preview", PreviewCoAImport)
	app.Post("/api/imports/coa/commit", CommitCoAImport)
	app.Post("/api/imports/trial-balance/preview", PreviewTrialBalanceImport)
	app.Post("/api/imports/trial-balance/commit", CommitTrialBalanceImport)
	app.Post("/api/imports/counterparties/preview", PreviewCounterpartiesImport)
	app.Post("/api/imports/counterparties/commit", CommitCounterpartiesImport)

	// 1. CoA CSV preview + commit (COGS -> EXPENSE/COGS + parent linking)
	coaCSV := []byte("Code,Name,Type,ParentCode,Description\n1010,Operating Checking,ASSET,,Primary cash\n5000,Cost of Goods Sold,COGS,,Direct product cost\n5010,Freight In,COST OF GOODS SOLD,5000,Inbound shipping\n")
	coaMappingJSON := `{"code":"Code","name":"Name","type":"Type","parentCode":"ParentCode","description":"Description"}`

	resp, err := app.Test(buildImportMultipartRequest(t, "/api/imports/coa/preview", "file", "coa.csv", coaCSV, map[string]string{
		"mappingJson": coaMappingJSON,
	}))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	var coaPreview struct {
		CreateCount int `json:"createCount"`
		ErrorCount  int `json:"errorCount"`
		Rows        []struct {
			Code    string `json:"code"`
			Type    string `json:"type"`
			SubType string `json:"subType"`
		} `json:"rows"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&coaPreview))
	resp.Body.Close()
	require.Equal(t, 0, coaPreview.ErrorCount)
	require.Equal(t, 3, coaPreview.CreateCount)
	require.Equal(t, "EXPENSE", coaPreview.Rows[1].Type)
	require.Equal(t, "COGS", coaPreview.Rows[1].SubType)

	resp, err = app.Test(buildImportMultipartRequest(t, "/api/imports/coa/commit", "file", "coa.csv", coaCSV, map[string]string{
		"mappingJson": coaMappingJSON,
	}))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	resp.Body.Close()

	var parentAcc, childAcc, checkingAcc models.ChartAccount
	require.NoError(t, testDB.Where("code = ?", "5000").First(&parentAcc).Error)
	require.NoError(t, testDB.Where("code = ?", "5010").First(&childAcc).Error)
	require.NoError(t, testDB.Where("code = ?", "1010").First(&checkingAcc).Error)
	require.Equal(t, "EXPENSE", parentAcc.Type)
	require.Equal(t, "COGS", parentAcc.SubType)
	require.NotNil(t, childAcc.ParentID)
	require.Equal(t, parentAcc.ID, *childAcc.ParentID)

	// Also seed 3000 Equity for Opening TB
	equityAcc := models.ChartAccount{Code: "3000", Name: "Owner Equity", Type: "EQUITY", NormalBalance: "CREDIT", Active: true}
	require.NoError(t, testDB.Create(&equityAcc).Error)

	// 2. Opening Trial Balance .xlsx preview + commit + closed-period 403
	tbBytes, err := utils.BuildWorkbookBytes([]utils.XLSXSheetSpec{{
		Name:    "OpeningTB",
		Headers: []string{"AccountCode", "AccountName", "Debit", "Credit"},
		Rows: [][]interface{}{
			{"1010", "Operating Checking", "1500.50", "0.00"},
			{"3000", "Owner Equity", "0.00", "1500.50"},
		},
	}})
	require.NoError(t, err)

	tbMappingJSON := `{"accountCode":"AccountCode","accountName":"AccountName","debit":"Debit","credit":"Credit"}`
	resp, err = app.Test(buildImportMultipartRequest(t, "/api/imports/trial-balance/preview", "file", "tb.xlsx", tbBytes, map[string]string{
		"mappingJson": tbMappingJSON,
	}))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	var tbPrev struct {
		IsBalanced  bool    `json:"isBalanced"`
		TotalDebit  float64 `json:"totalDebit"`
		TotalCredit float64 `json:"totalCredit"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&tbPrev))
	resp.Body.Close()
	require.True(t, tbPrev.IsBalanced)
	require.InDelta(t, 1500.50, tbPrev.TotalDebit, 0.001)
	require.InDelta(t, 1500.50, tbPrev.TotalCredit, 0.001)

	// Closed period check -> 403
	require.NoError(t, testDB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-01-31"}).Error)
	resp, err = app.Test(buildImportMultipartRequest(t, "/api/imports/trial-balance/commit", "file", "tb.xlsx", tbBytes, map[string]string{
		"mappingJson": tbMappingJSON,
		"asOfDate":    "2026-01-15",
	}))
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode)
	resp.Body.Close()

	// Open period commit -> 200 & balanced OPENING_BALANCE JE
	resp, err = app.Test(buildImportMultipartRequest(t, "/api/imports/trial-balance/commit", "file", "tb.xlsx", tbBytes, map[string]string{
		"mappingJson": tbMappingJSON,
		"asOfDate":    "2026-02-01",
	}))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	var tbCommit struct {
		JournalEntryID uint   `json:"journalEntryId"`
		EntryNumber    string `json:"entryNumber"`
		LineCount      int    `json:"lineCount"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&tbCommit))
	resp.Body.Close()
	require.NotZero(t, tbCommit.JournalEntryID)
	require.Equal(t, 2, tbCommit.LineCount)

	var je models.JournalEntry
	require.NoError(t, testDB.Preload("Lines").First(&je, tbCommit.JournalEntryID).Error)
	require.Equal(t, "OPENING_BALANCE", je.SourceType)
	var drSum, crSum int64
	for _, ln := range je.Lines {
		drSum += ln.Debit.Cents
		crSum += ln.Credit.Cents
	}
	require.Equal(t, int64(150050), drSum)
	require.Equal(t, drSum, crSum)

	// 3. Vendor & Customer CSV commit (1099 flag + TIN last 4 + customer tax exempt)
	vendorCSV := []byte("Name,Email,Is1099,TIN\nApex Design Studio,billing@apex.example,yes,12-3456789\n")
	resp, err = app.Test(buildImportMultipartRequest(t, "/api/imports/counterparties/commit", "file", "vendors.csv", vendorCSV, map[string]string{
		"kind":        "vendors",
		"mappingJson": `{"name":"Name","email":"Email","is1099Eligible":"Is1099","tinLast4":"TIN"}`,
	}))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	resp.Body.Close()

	var v models.Vendor
	require.NoError(t, testDB.Where("name = ?", "Apex Design Studio").First(&v).Error)
	require.True(t, v.Is1099Eligible)
	require.Equal(t, "6789", v.TINLast4)

	custCSV := []byte("Name,CompanyName,ShippingAddress,TaxExempt,TaxExemptionNotes\nGlobex Client,Globex Corp,99 Warehouse Way,true,Resale #NY-991\n")
	resp, err = app.Test(buildImportMultipartRequest(t, "/api/imports/counterparties/commit", "file", "customers.csv", custCSV, map[string]string{
		"kind":        "customers",
		"mappingJson": `{"name":"Name","companyName":"CompanyName","shippingAddress":"ShippingAddress","isTaxExempt":"TaxExempt","taxExemptionNotes":"TaxExemptionNotes"}`,
	}))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	resp.Body.Close()

	var cust models.Customer
	require.NoError(t, testDB.Where("name = ?", "Globex Client").First(&cust).Error)
	require.Equal(t, "Globex Corp", cust.CompanyName)
	require.Equal(t, "99 Warehouse Way", cust.ShippingAddress)
	require.True(t, cust.IsTaxExempt)
	require.Equal(t, "Resale #NY-991", cust.TaxExemptionNotes)

	// 4. Bank Statement mapped commit with custom headers + saveProfileName, then second upload auto-matched via ParseCsvStatement!
	customBankCSV1 := []byte("PostingDt,MerchantName,USDVal,ExtraMemo\n2026-06-10,Coffee Roasters,-8.75,Morning coffee\n")
	bankMapJSON := `{"dateColumn":"PostingDt","descriptionColumn":"MerchantName","amountColumn":"USDVal","memoColumn":"ExtraMemo","dateFormat":"YYYY-MM-DD"}`
	resp, err = app.Test(buildImportMultipartRequest(t, "/api/imports/bank-statement/commit", "file", "custom1.csv", customBankCSV1, map[string]string{
		"mappingJson":     bankMapJSON,
		"chartAccountId":  fmt.Sprintf("%d", checkingAcc.ID),
		"saveProfileName": "Custom Bank Format",
		"institution":     "First Custom Bank",
	}))
	require.NoError(t, err)
	rawBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode, string(rawBody))

	var profCount int64
	testDB.Model(&models.CsvMappingProfile{}).Count(&profCount)
	require.Equal(t, int64(1), profCount)

	// Verify profile list endpoint returns the saved profile
	listResp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/imports/mapping-profiles", nil))
	require.NoError(t, err)
	require.Equal(t, 200, listResp.StatusCode)
	listResp.Body.Close()

	// Second CSV with exact same non-heuristic headers uploaded via ParseCsvStatement auto-matches saved profile!
	secondPath := filepath.Join(t.TempDir(), "custom2.csv")
	customBankCSV2 := []byte("PostingDt,MerchantName,USDVal,ExtraMemo\n2026-06-12,Cloud Hosting,-49.00,Monthly droplet\n")
	require.NoError(t, os.WriteFile(secondPath, customBankCSV2, 0644))

	res2, err := utils.ParseCsvStatement(secondPath)
	require.NoError(t, err)
	require.False(t, res2.NeedsColumnMapping)
	require.Equal(t, 1, res2.Imported)
	require.Equal(t, checkingAcc.ID, res2.AccountID)

	var secondTx models.BankTransaction
	require.NoError(t, testDB.Where("description = ?", "Cloud Hosting").First(&secondTx).Error)
	require.Equal(t, int64(-4900), secondTx.Amount.Cents)
	require.Equal(t, "Monthly droplet", secondTx.Notes)
}
