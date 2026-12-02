package controllers

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"github.com/gofiber/fiber/v3"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func setupExportRoutes(app *fiber.App) {
	api := app.Group("/api")
	api.Get("/transactions/export", ExportTransactionsCSV)
	api.Get("/expenses/export", ExportExpensesCSV)
	api.Get("/reports/tax-pack", ExportTaxPackZip)
	api.Get("/reports/trial-balance/export", ExportTrialBalanceCSV)
	api.Get("/system/backup/export", ExportSystemBackupJSON)
	api.Post("/system/backup/restore", RestoreSystemBackupJSON)
}

func TestExportSanitizersAndNilDBGuards(t *testing.T) {
	csvCases := map[string]string{
		"":               "",
		"Normal Text":    "Normal Text",
		"=CMD|'/C calc'": "'=CMD|'/C calc'",
		"  =SUM(A1:A2)":  "'  =SUM(A1:A2)",
		"+1+1":           "'+1+1",
		"-2+3":           "'-2+3",
		"@SUM(1,2)":      "'@SUM(1,2)",
		"\t=1+1":         "'\t=1+1",
		"\r=1+1":         "'\r=1+1",
	}
	for in, want := range csvCases {
		if got := sanitizeCSVCell(in); got != want {
			t.Errorf("sanitizeCSVCell(%q) = %q, want %q", in, got, want)
		}
	}

	if got := sanitizePathSegment("  "); got != "uncategorized" {
		t.Fatalf("expected uncategorized for blank segment, got %q", got)
	}
	if got := sanitizePathSegment("../../etc/passwd"); strings.Contains(got, "/") || got == ".." {
		t.Fatalf("expected path traversal characters neutralized, got %q", got)
	}

	origDB := db.DB
	db.DB = nil
	defer func() { db.DB = origDB }()

	app := fiber.New()
	setupExportRoutes(app)

	for _, ep := range [][2]string{
		{"GET", "/api/transactions/export"},
		{"GET", "/api/expenses/export"},
		{"GET", "/api/reports/tax-pack"},
	} {
		code, _ := doJSONMap(t, app, ep[0], ep[1], nil)
		if code != http.StatusInternalServerError {
			t.Errorf("%s %s with nil DB: expected 500, got %d", ep[0], ep[1], code)
		}
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/system/backup/restore", map[string]interface{}{"format": "reflex_tech_bookkeeping_full_backup"}); code != http.StatusInternalServerError {
		t.Errorf("POST /api/system/backup/restore valid format with nil DB: expected 500, got %d", code)
	}

	// Trial balance & System backup export degrade gracefully without panicking on nil DB
	if code, _ := doJSONMap(t, app, "GET", "/api/reports/trial-balance/export", nil); code != 200 {
		t.Fatalf("expected 200 trial balance export on nil DB, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "GET", "/api/system/backup/export", nil); code != 200 {
		t.Fatalf("expected 200 backup export on nil DB, got %d", code)
	}
}

func TestCSVExportsTransactionsExpensesAndTrialBalance(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := fiber.New()
	setupExportRoutes(app)

	testDB.Create(&models.AppSetting{Key: "CompanyName", Value: "=HYPERLINK(\"http://evil\",\"Co\")"})
	bank := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	rev := models.ChartAccount{Code: "4010", Name: "Revenue", Type: "REVENUE", Active: true}
	expCat := models.ChartAccount{Code: "5050", Name: "Office Supplies", Type: "EXPENSE", Active: true}
	testDB.Create(&bank)
	testDB.Create(&rev)
	testDB.Create(&expCat)

	d := time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)
	txIn := models.BankTransaction{
		Date: d, Description: "+Acme Client Payment", Amount: models.NewMoney(500.00),
		TransactionType: "DEP", FITID: "EXP-TX-1", ChartAccountID: &bank.ID, CategoryAccountID: &rev.ID,
		ReviewStatus: "APPROVED", Notes: "=1+1",
	}
	txOut := models.BankTransaction{
		Date: d, Description: "-Evil Formula Vendor", Amount: models.NewMoney(-42.50),
		TransactionType: "DEBIT", FITID: "EXP-TX-2", ChartAccountID: &bank.ID, CategoryAccountID: &expCat.ID,
		ReviewStatus: "APPROVED", Notes: "@danger",
	}
	testDB.Create(&txIn)
	testDB.Create(&txOut)

	expCash := models.Expense{
		Timestamp: d, Vendor: "=BadVendor", Description: "Paper", Amount: models.NewMoney(42.50),
		TaxAmount: models.NewMoney(3.40), Tender: "cash", ChartAccountID: &expCat.ID,
		ReviewStatus: "APPROVED", Notes: "+cash",
	}
	testDB.Create(&expCash)

	// Invalid accountId -> 400 on both CSV routes
	if code, _ := doJSONMap(t, app, "GET", "/api/transactions/export?accountId=notanint", nil); code != 400 {
		t.Fatalf("expected 400 invalid accountId on tx CSV, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "GET", "/api/expenses/export?accountId=notanint", nil); code != 400 {
		t.Fatalf("expected 400 invalid accountId on exp CSV, got %d", code)
	}

	// Transactions CSV with numeric amount search & account filter
	req := httptest.NewRequest("GET", "/api/transactions/export?accountId="+itoa(bank.ID)+"&search=$42.50", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 tx CSV numeric search, got err=%v code=%v", err, resp)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.HasPrefix(bodyBytes, []byte("\xEF\xBB\xBF")) {
		t.Fatal("expected UTF-8 BOM prefix on CSV")
	}
	bodyStr := string(bytes.TrimPrefix(bodyBytes, []byte("\xEF\xBB\xBF")))
	records, _ := csv.NewReader(strings.NewReader(bodyStr)).ReadAll()
	if len(records) != 2 || records[1][1] != "'-Evil Formula Vendor" || records[1][10] != "'@danger" {
		t.Fatalf("unexpected tx CSV records (formula neutralization failed): %v", records)
	}

	// Transactions CSV with text search (case-insensitive fit_id)
	reqTxt := httptest.NewRequest("GET", "/api/transactions/export?search=exp-tx-1", nil)
	respTxt, _ := app.Test(reqTxt)
	txtBytes, _ := io.ReadAll(respTxt.Body)
	respTxt.Body.Close()
	if !strings.Contains(string(txtBytes), "'+Acme Client Payment") {
		t.Fatalf("expected tx CSV text search to find +Acme Client Payment sanitized, got %s", string(txtBytes))
	}

	// Expenses CSV with account filter & search + formula escaping
	reqExp := httptest.NewRequest("GET", "/api/expenses/export?accountId="+itoa(expCat.ID)+"&search=badvendor", nil)
	respExp, _ := app.Test(reqExp)
	expBytes, _ := io.ReadAll(respExp.Body)
	respExp.Body.Close()
	if respExp.StatusCode != 200 || !strings.Contains(string(expBytes), "'=BadVendor") || !strings.Contains(string(expBytes), "'+cash") {
		t.Fatalf("unexpected expenses CSV output: code=%d body=%s", respExp.StatusCode, string(expBytes))
	}

	// Trial Balance CSV with CompanyName formula escaping & balanced verification
	reqTB := httptest.NewRequest("GET", "/api/reports/trial-balance/export?startDate=2026-01-01&endDate=2026-12-31", nil)
	respTB, _ := app.Test(reqTB)
	tbBytes, _ := io.ReadAll(respTB.Body)
	respTB.Body.Close()
	tbStr := string(tbBytes)
	if respTB.StatusCode != 200 || !strings.Contains(tbStr, "'=HYPERLINK") || !strings.Contains(tbStr, "BALANCED: Debits = Credits") {
		t.Fatalf("unexpected Trial Balance CSV: code=%d body=%s", respTB.StatusCode, tbStr)
	}
}

func TestExportTaxPackZipWithReceiptsManifestAndTraversalGuard(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	origHost := constants.GetCurrentHostPath()
	_, _ = constants.SetDropboxLocation(t.TempDir())
	t.Cleanup(func() { _, _ = constants.SetDropboxLocation(origHost) })
	processedDir := constants.GetProcessedPath()
	if err := os.MkdirAll(processedDir, 0o755); err != nil {
		t.Fatalf("mkdir processed: %v", err)
	}

	app := fiber.New()
	setupExportRoutes(app)

	checking := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	rev := models.ChartAccount{Code: "4010", Name: "Consulting", Type: "REVENUE", Active: true}
	expMeals := models.ChartAccount{Code: "5090", Name: "Meals", Type: "EXPENSE", ScheduleCLine: "=Line 24b - Meals 50%", Active: true}
	testDB.Create(&checking)
	testDB.Create(&rev)
	testDB.Create(&expMeals)

	d := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	testDB.Create(&models.BankTransaction{
		Date: d, Description: "BIG CLIENT RETAINER", Amount: models.NewMoney(5000.00),
		FITID: "TP-1", ChartAccountID: &checking.ID, CategoryAccountID: &rev.ID, ReviewStatus: "APPROVED",
	})
	testDB.Create(&models.BankTransaction{
		Date: d, Description: "UNCAT DEP", Amount: models.NewMoney(50.00),
		FITID: "TP-2", ChartAccountID: &checking.ID, ReviewStatus: "APPROVED",
	})
	testDB.Create(&models.BankTransaction{
		Date: d, Description: "UNCAT EXP", Amount: models.NewMoney(-25.00),
		FITID: "TP-3", ChartAccountID: &checking.ID, ReviewStatus: "APPROVED",
	})

	expMulti := models.Expense{
		Timestamp: d, Vendor: "Bistro / Utica", Description: "Lunch", Amount: models.NewMoney(120.00),
		Tender: "cash", ChartAccountID: &expMeals.ID, ReviewStatus: "APPROVED",
	}
	testDB.Create(&expMulti)

	safeContent := []byte("fake-pdf-receipt-bytes-12345")
	safePath := filepath.Join(processedDir, "lunch_part1.pdf")
	if err := os.WriteFile(safePath, safeContent, 0o644); err != nil {
		t.Fatalf("write safe receipt: %v", err)
	}
	missingSafePath := filepath.Join(processedDir, "missing.png")

	testDB.Create(&models.Receipt{ExpenseID: &expMulti.ID, DocumentURI: safePath, FileExt: ".pdf"})
	testDB.Create(&models.Receipt{ExpenseID: &expMulti.ID, DocumentURI: missingSafePath, FileExt: ".png"})
	testDB.Create(&models.Receipt{ExpenseID: &expMulti.ID, DocumentURI: "/etc/passwd", FileExt: ".txt"})

	req := httptest.NewRequest("GET", "/api/reports/tax-pack?startDate=2026-01-01&endDate=2026-12-31", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 ExportTaxPackZip, got err=%v code=%v", err, resp)
	}
	zipBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid zip returned: %v", err)
	}

	expectedSum := sha256.Sum256(safeContent)
	expectedHex := hex.EncodeToString(expectedSum[:])

	var foundSummary, foundTxCSV, foundTBCSV, foundManifest, foundReceipt bool
	for _, f := range zr.File {
		rc, _ := f.Open()
		content, _ := io.ReadAll(rc)
		rc.Close()
		s := string(content)

		switch {
		case strings.HasPrefix(f.Name, "Schedule_C_Tax_Summary_"):
			foundSummary = true
			if !strings.Contains(s, "Schedule SE") || !strings.Contains(s, "Suspense 9999") || !strings.Contains(s, "'=Line 24b") {
				t.Fatalf("unexpected Schedule C CSV in tax pack: %s", s)
			}
		case strings.HasPrefix(f.Name, "All_Transactions_"):
			foundTxCSV = true
		case strings.HasPrefix(f.Name, "Trial_Balance_"):
			foundTBCSV = true
			if !strings.Contains(s, "BALANCED: Debits = Credits") {
				t.Fatalf("expected balanced Trial Balance CSV in tax pack: %s", s)
			}
		case f.Name == "Receipts/README_MANIFEST.txt":
			foundManifest = true
			if !strings.Contains(s, "sha256: "+expectedHex) || !strings.Contains(s, "[SKIPPED - INVALID PATH]") || !strings.Contains(s, "[MISSING]") {
				t.Fatalf("expected manifest with sha256 hash, [SKIPPED - INVALID PATH], and [MISSING]; got:\n%s", s)
			}
		case strings.HasPrefix(f.Name, "Receipts/") && strings.HasSuffix(f.Name, ".pdf"):
			foundReceipt = true
			if !bytes.Equal(content, safeContent) {
				t.Fatalf("archived receipt bytes mismatch")
			}
		}
		if strings.Contains(s, "root:x:0:0") {
			t.Fatal("path traversal leaked /etc/passwd into tax pack zip")
		}
	}

	if !foundSummary || !foundTxCSV || !foundTBCSV || !foundManifest || !foundReceipt {
		t.Fatalf("missing expected zip entries: summary=%v tx=%v tb=%v manifest=%v receipt=%v", foundSummary, foundTxCSV, foundTBCSV, foundManifest, foundReceipt)
	}
}

func TestSystemBackupExportAndAtomicRestore(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := fiber.New()
	setupExportRoutes(app)

	testDB.Create(&models.AppSetting{Key: "CompanyName", Value: "Reflex Tech LLC"})
	bank := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	expCat := models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE", Active: true}
	testDB.Create(&bank)
	testDB.Create(&expCat)

	d := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	testDB.Create(&models.BankRule{Name: "Rent Rule", Active: true, ConditionsJSON: "[]", CategoryAccountID: &expCat.ID})
	testDB.Create(&models.Invoice{InvoiceNumber: "INV-BKP-1", ClientName: "Acme", IssueDate: d, DueDate: d.AddDate(0, 0, 30), TotalAmount: models.NewMoney(300), BalanceDue: models.NewMoney(300), Status: "SENT"})
	testDB.Create(&models.BankStatement{ChartAccountID: &bank.ID, DocumentURI: "/tmp/may.ofx", FileExt: ".ofx", StartDate: d, EndDate: d})
	bt := models.BankTransaction{Date: d, Description: "RENT CHECK", Amount: models.NewMoney(-1500), FITID: "BKP-TX-1", ChartAccountID: &bank.ID, CategoryAccountID: &expCat.ID, ReviewStatus: "APPROVED", AllocationStatus: "BALANCED"}
	testDB.Create(&bt)
	exp := models.Expense{Timestamp: d, Vendor: "Landlord", Description: "May Rent", Amount: models.NewMoney(1500), Tender: "card", ChartAccountID: &expCat.ID, ReviewStatus: "APPROVED", AllocationStatus: "BALANCED"}
	testDB.Create(&exp)
	testDB.Create(&models.Receipt{ExpenseID: &exp.ID, DocumentURI: "/tmp/nonexistent.png", FileExt: ".png"})
	testDB.Create(&models.ExpenseBankTransaction{ExpenseID: exp.ID, BankTransactionID: bt.ID, Status: "confirmed"})
	testDB.Create(&models.ItemAuditLog{ItemType: "expense", ItemID: exp.ID, Action: "EXCLUDED", Reason: "DUPLICATE"})

	// Export backup JSON
	req := httptest.NewRequest("GET", "/api/system/backup/export", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 backup export, got err=%v code=%v", err, resp)
	}
	backupBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	// Bad restore inputs
	if code, _ := doJSONMap(t, app, "POST", "/api/system/backup/restore", ""); code != 400 {
		t.Fatalf("expected 400 empty backup, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/system/backup/restore", "{bad"); code != 400 {
		t.Fatalf("expected 400 invalid JSON, got %d", code)
	}
	if code, _ := doJSONMap(t, app, "POST", "/api/system/backup/restore", map[string]interface{}{"format": "wrong"}); code != 400 {
		t.Fatalf("expected 400 wrong format, got %d", code)
	}

	// Modify data & verify raw JSON restore overwrites + preserves counts including auditLogs
	testDB.Model(&models.AppSetting{}).Where("key = ?", "CompanyName").Update("value", "Tampered Name")
	code, restoreResp := doJSONMap(t, app, "POST", "/api/system/backup/restore", string(backupBytes))
	if code != 200 {
		t.Fatalf("expected 200 raw restore, got %d %v", code, restoreResp)
	}
	restoredCounts := restoreResp["restored"].(map[string]interface{})
	if int(restoredCounts["auditLogs"].(float64)) != 1 || int(restoredCounts["transactions"].(float64)) != 1 {
		t.Fatalf("expected restored counts with 1 auditLog & 1 transaction, got %v", restoredCounts)
	}
	var setting models.AppSetting
	testDB.Where("key = ?", "CompanyName").First(&setting)
	if setting.Value != "Reflex Tech LLC" {
		t.Fatalf("expected setting restored to 'Reflex Tech LLC', got %q", setting.Value)
	}

	// Test multipart upload restore on empty/re-seeded rows
	testDB.Unscoped().Delete(&models.ItemAuditLog{}, "1 = 1")
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("backup", "backup.json")
	_, _ = fw.Write(backupBytes)
	mw.Close()

	mpReq := httptest.NewRequest("POST", "/api/system/backup/restore", &mpBuf)
	mpReq.Header.Set("Content-Type", mw.FormDataContentType())
	mpResp, err := app.Test(mpReq)
	if err != nil || mpResp.StatusCode != 200 {
		t.Fatalf("expected 200 multipart backup restore, got err=%v code=%d", err, mpResp.StatusCode)
	}
	mpResp.Body.Close()
	var alCount int64
	testDB.Model(&models.ItemAuditLog{}).Count(&alCount)
	if alCount != 1 {
		t.Fatalf("expected 1 audit log recreated via multipart restore, got %d", alCount)
	}

	// Test atomic rollback when an item write in the transaction fails mid-flight
	var badPayload SystemBackupRestorePayload
	_ = json.Unmarshal(backupBytes, &badPayload)
	badPayload.Data.Settings = []models.AppSetting{{Key: "RollbackCheck", Value: "ShouldNotPersist"}}
	badPayload.Data.AuditLogs = append(badPayload.Data.AuditLogs, models.ItemAuditLog{
		ItemType: "expense", ItemID: 1, Action: "EXCLUDED",
	})
	testDB.Exec(`CREATE TEMP TRIGGER fail_restore_audit BEFORE INSERT ON item_audit_logs BEGIN SELECT RAISE(ABORT, 'simulated failure'); END;`)
	badBytes, _ := json.Marshal(badPayload)
	if code, _ = doJSONMap(t, app, "POST", "/api/system/backup/restore", string(badBytes)); code != 500 {
		t.Fatalf("expected 500 on simulated DB write failure atomic rollback, got %d", code)
	}
	testDB.Exec(`DROP TRIGGER IF EXISTS fail_restore_audit;`)
	var rbSettingCount int64
	testDB.Model(&models.AppSetting{}).Where("key = ?", "RollbackCheck").Count(&rbSettingCount)
	if rbSettingCount != 0 {
		t.Fatalf("expected atomic transaction rollback to prevent RollbackCheck setting from persisting, count=%d", rbSettingCount)
	}
}

func TestExportTrialBalanceAndTaxPackBasisAndVoidExclusion(t *testing.T) {
	testDB := setupTestDB(t)
	defer teardownTestDB()

	app := fiber.New()
	setupExportRoutes(app)

	checking := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	ar := models.ChartAccount{Code: "1100", Name: "Accounts Receivable", Type: "ASSET", Active: true}
	rev := models.ChartAccount{Code: "4010", Name: "Consulting", Type: "REVENUE", Active: true}
	testDB.Create(&checking)
	testDB.Create(&ar)
	testDB.Create(&rev)

	d := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	testDB.Create(&models.JournalEntry{
		EntryNumber: "JE-EXP-CASH",
		EntryDate:   d,
		SourceType:  "MANUAL",
		Status:      "POSTED",
		BasisScope:  "BOTH",
		Memo:        "Cash sale",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: checking.ID, Debit: models.NewMoney(400), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: rev.ID, Debit: models.NewMoney(0), Credit: models.NewMoney(400)},
		},
	})
	testDB.Create(&models.JournalEntry{
		EntryNumber: "JE-EXP-ACCR",
		EntryDate:   d,
		SourceType:  "INVOICE",
		Status:      "POSTED",
		BasisScope:  "ACCRUAL_ONLY",
		Memo:        "Unpaid AR invoice",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: ar.ID, Debit: models.NewMoney(750), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: rev.ID, Debit: models.NewMoney(0), Credit: models.NewMoney(750)},
		},
	})
	testDB.Create(&models.JournalEntry{
		EntryNumber: "JE-EXP-VOIDED",
		EntryDate:   d,
		SourceType:  "MANUAL",
		Status:      "VOIDED",
		BasisScope:  "BOTH",
		Memo:        "Voided noise",
		Lines: []models.JournalLine{
			{LineOrder: 1, ChartAccountID: checking.ID, Debit: models.NewMoney(999), Credit: models.NewMoney(0)},
			{LineOrder: 2, ChartAccountID: rev.ID, Debit: models.NewMoney(0), Credit: models.NewMoney(999)},
		},
	})

	// 1. Trial Balance CSV respects ?basis=CASH vs ?basis=ACCRUAL and labels Accounting Basis
	reqCash := httptest.NewRequest("GET", "/api/reports/trial-balance/export?startDate=2026-01-01&endDate=2026-12-31&basis=CASH", nil)
	respCash, err := app.Test(reqCash)
	if err != nil || respCash.StatusCode != 200 {
		t.Fatalf("expected 200 TB cash export, got err=%v resp=%v", err, respCash)
	}
	cashBody, _ := io.ReadAll(respCash.Body)
	respCash.Body.Close()
	cashStr := string(cashBody)
	if !strings.Contains(cashStr, "Accounting Basis: Cash Basis") {
		t.Fatalf("expected Cash Basis header in Trial Balance CSV, got:\n%s", cashStr)
	}
	if strings.Contains(cashStr, "Accounts Receivable") {
		t.Fatalf("expected ACCRUAL_ONLY Accounts Receivable excluded in CASH Trial Balance CSV, got:\n%s", cashStr)
	}

	reqAccr := httptest.NewRequest("GET", "/api/reports/trial-balance/export?startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL", nil)
	respAccr, err := app.Test(reqAccr)
	if err != nil || respAccr.StatusCode != 200 {
		t.Fatalf("expected 200 TB accrual export, got err=%v resp=%v", err, respAccr)
	}
	accrBody, _ := io.ReadAll(respAccr.Body)
	respAccr.Body.Close()
	accrStr := string(accrBody)
	if !strings.Contains(accrStr, "Accounting Basis: Accrual Basis") || !strings.Contains(accrStr, "Accounts Receivable") {
		t.Fatalf("expected Accrual Basis header and Accounts Receivable in ACCRUAL Trial Balance CSV, got:\n%s", accrStr)
	}

	// 2. Tax Pack ZIP excludes VOIDED JEs from Full_General_Ledger and labels Accounting Basis
	reqPack := httptest.NewRequest("GET", "/api/reports/tax-pack?year=2026&basis=CASH", nil)
	respPack, err := app.Test(reqPack)
	if err != nil || respPack.StatusCode != 200 {
		t.Fatalf("expected 200 tax pack export, got err=%v", err)
	}
	packBytes, _ := io.ReadAll(respPack.Body)
	respPack.Body.Close()
	zr, err := zip.NewReader(bytes.NewReader(packBytes), int64(len(packBytes)))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	var checkedFullGL, checkedSchedC, checkedTB bool
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		s := string(b)
		if f.Name == "04_General_Ledger_And_Receipts/Full_General_Ledger_2026.csv" {
			checkedFullGL = true
			if strings.Contains(s, "JE-EXP-VOIDED") {
				t.Fatalf("expected VOIDED JE excluded from Full_General_Ledger_2026.csv")
			}
			if !strings.Contains(s, "JE-EXP-CASH") {
				t.Fatalf("expected JE-EXP-CASH present in Full_General_Ledger_2026.csv")
			}
		}
		if strings.HasPrefix(f.Name, "Schedule_C_Tax_Summary_") {
			checkedSchedC = true
			if !strings.Contains(s, "Accounting Basis: Cash Basis") {
				t.Fatalf("expected Accounting Basis label in Schedule C CSV")
			}
		}
		if f.Name == "Trial_Balance_2026.csv" {
			checkedTB = true
			if !strings.Contains(s, "Accounting Basis: Cash Basis") {
				t.Fatalf("expected Accounting Basis label in Tax Pack Trial Balance CSV")
			}
		}
	}
	if !checkedFullGL || !checkedSchedC || !checkedTB {
		t.Fatalf("expected FullGL=%v SchedC=%v TB=%v in tax pack zip", checkedFullGL, checkedSchedC, checkedTB)
	}
}

func TestExportSystemBackupJSON(t *testing.T) {
	app := fiber.New()
	app.Get("/api/system/backup", ExportSystemBackupJSON)

	req := httptest.NewRequest("GET", "/api/system/backup", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Failed to execute test request: %v", err)
	}

	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d", resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType != "application/json; charset=utf-8" {
		t.Errorf("Expected Content-Type application/json; charset=utf-8, got %s", contentType)
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("Failed to decode response JSON: %v", err)
	}

	if result["company"] != "Reflex Technologies LLC (Utica, NY)" {
		t.Errorf("Expected company 'Reflex Technologies LLC (Utica, NY)', got %v", result["company"])
	}

	if result["version"] == nil {
		t.Errorf("Expected backup version to be set")
	}

	if result["data"] == nil {
		t.Errorf("Expected backup data map to be present")
	}

	if result["counts"] == nil {
		t.Errorf("Expected backup counts map to be present")
	}
}

func TestRestoreSystemBackupJSON_InvalidFormat(t *testing.T) {
	app := fiber.New()
	app.Post("/api/system/backup/restore", RestoreSystemBackupJSON)

	// Test with invalid format
	invalidPayload := map[string]interface{}{
		"format":  "invalid_format",
		"version": "1.0",
		"data":    map[string]interface{}{},
	}
	body, _ := json.Marshal(invalidPayload)

	req := httptest.NewRequest("POST", "/api/system/backup/restore", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Failed to execute test request: %v", err)
	}

	if resp.StatusCode != fiber.StatusBadRequest {
		t.Errorf("Expected status 400 Bad Request for invalid format, got %d", resp.StatusCode)
	}
}

func TestExports_FixedAssets_Loans_ReportsXLSX_AndExpandedTaxPack(t *testing.T) {
	database := setupTestDB(t)
	t.Cleanup(teardownTestDB)
	db.InitSchemaAndSeed(database)

	var equipAcc, accumDeprAcc, deprExpAcc, loanLiabAcc, intExpAcc, chkAcc, revAcc models.ChartAccount
	if err := database.Where("code = ?", "1300").First(&equipAcc).Error; err != nil {
		t.Fatalf("missing 1300: %v", err)
	}
	if err := database.Where("code = ?", "1350").First(&accumDeprAcc).Error; err != nil {
		t.Fatalf("missing 1350: %v", err)
	}
	if err := database.Where("code = ?", "5750").First(&deprExpAcc).Error; err != nil {
		database.Where("type = ?", "EXPENSE").First(&deprExpAcc)
	}
	if err := database.Where("code = ?", "2510").First(&loanLiabAcc).Error; err != nil {
		database.Where("type = ?", "LIABILITY").First(&loanLiabAcc)
	}
	if err := database.Where("code = ?", "5710").First(&intExpAcc).Error; err != nil {
		intExpAcc = deprExpAcc
	}
	if err := database.Where("code = ?", "1010").First(&chkAcc).Error; err != nil {
		t.Fatalf("missing 1010: %v", err)
	}
	if err := database.Where("code = ?", "4010").First(&revAcc).Error; err != nil {
		t.Fatalf("missing 4010: %v", err)
	}

	d := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	fa := models.FixedAsset{
		AssetCode:            "FA-EXP-1",
		Name:                 "CNC Milling Unit",
		AssetClass:           "EQUIPMENT",
		PurchaseDate:         d,
		PlacedInServiceDate:  d,
		CostBasis:            models.NewMoney(12000),
		SalvageValue:         models.NewMoney(1000),
		BookMethod:           "STRAIGHT_LINE",
		BookUsefulLifeMonths: 60,
		TaxMethod:            "MACRS_5YR",
		AssetAccountID:       equipAcc.ID,
		AccumDeprAccountID:   accumDeprAcc.ID,
		DeprExpenseAccountID: deprExpAcc.ID,
		Status:               "ACTIVE",
	}
	if err := database.Create(&fa).Error; err != nil {
		t.Fatalf("failed creating fixed asset: %v", err)
	}

	loan := models.LoanAccount{
		LoanNumber:            "LOAN-EXP-1",
		Name:                  "Equipment Note",
		LenderName:            "First Credit Union",
		ChartAccountID:        loanLiabAcc.ID,
		InterestAccountID:     intExpAcc.ID,
		PaymentBankAccountID:  &chkAcc.ID,
		OriginalPrincipal:     models.NewMoney(10000),
		RemainingPrincipal:    models.NewMoney(9000),
		AnnualInterestRateBps: 650,
		TermMonths:            24,
		StartDate:             d,
		FirstPaymentDate:      d.AddDate(0, 1, 0),
		MonthlyPayment:        models.NewMoney(445.46),
		Status:                "ACTIVE",
		ScheduleLines: []models.LoanScheduleLine{
			{
				PaymentNumber:    1,
				DueDate:          d.AddDate(0, 1, 0),
				BeginningBalance: models.NewMoney(10000),
				PaymentAmount:    models.NewMoney(445.46),
				PrincipalAmount:  models.NewMoney(391.29),
				InterestAmount:   models.NewMoney(54.17),
				EndingBalance:    models.NewMoney(9608.71),
				Status:           "PAID",
				PaidDate:         &d,
			},
		},
	}
	if err := database.Create(&loan).Error; err != nil {
		t.Fatalf("failed creating loan: %v", err)
	}

	if err := database.Create(&models.Invoice{
		InvoiceNumber:     "INV-EXP-1",
		ClientName:        "Customer Export Corp",
		IssueDate:         d,
		DueDate:           d.AddDate(0, 1, 0),
		Subtotal:          models.NewMoney(2500),
		TaxAmount:         models.NewMoney(200),
		TaxRate:           8.0,
		TotalAmount:       models.NewMoney(2700),
		BalanceDue:        models.NewMoney(2700),
		Status:            "SENT",
		CategoryAccountID: &revAcc.ID,
	}).Error; err != nil {
		t.Fatalf("failed creating invoice: %v", err)
	}

	app := newTestApp()
	setupExportRoutes(app)
	api := app.Group("/api")
	api.Get("/fixed-assets/export", ExportFixedAssetRegister)
	api.Get("/loans/export", ExportLoansSchedule)
	api.Get("/reports/:reportKey/export", ExportReportXLSX)

	// 1. Fixed Assets XLSX
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/fixed-assets/export?format=xlsx", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("fixed-assets xlsx failed: status=%v err=%v", resp.StatusCode, err)
	}
	faRaw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	faWb, err := excelize.OpenReader(bytes.NewReader(faRaw))
	if err != nil {
		t.Fatalf("invalid fixed-assets xlsx: %v", err)
	}
	faRows, _ := faWb.GetRows("Fixed Asset Register")
	faWb.Close()
	if len(faRows) < 2 || faRows[1][0] != "FA-EXP-1" {
		t.Fatalf("unexpected fixed asset xlsx rows: %+v", faRows)
	}

	// 2. Loans XLSX
	resp, err = app.Test(httptest.NewRequest(http.MethodGet, "/api/loans/export?format=xlsx", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("loans xlsx failed: status=%v err=%v", resp.StatusCode, err)
	}
	lnRaw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	lnWb, err := excelize.OpenReader(bytes.NewReader(lnRaw))
	if err != nil {
		t.Fatalf("invalid loans xlsx: %v", err)
	}
	if len(lnWb.GetSheetList()) < 2 {
		t.Fatalf("expected 2 loan worksheets, got %v", lnWb.GetSheetList())
	}
	lnWb.Close()

	// 3. Report XLSX (/api/reports/pl/export & trial-balance/export)
	for _, urlPath := range []string{
		"/api/reports/pl/export?format=xlsx&startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL",
		"/api/reports/trial-balance/export?format=xlsx&startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL",
	} {
		resp, err = app.Test(httptest.NewRequest(http.MethodGet, urlPath, nil))
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s failed: status=%v err=%v", urlPath, resp.StatusCode, err)
		}
		rb, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		wb, oErr := excelize.OpenReader(bytes.NewReader(rb))
		if oErr != nil {
			t.Fatalf("invalid xlsx from %s: %v", urlPath, oErr)
		}
		wb.Close()
	}

	// 4. Expanded CPA Tax Pack ZIP
	resp, err = app.Test(httptest.NewRequest(http.MethodGet, "/api/reports/tax-pack?year=2026&startDate=2026-01-01&endDate=2026-12-31&basis=ACCRUAL", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("tax-pack failed: status=%v err=%v", resp.StatusCode, err)
	}
	zipBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid tax pack zip: %v", err)
	}

	found := map[string][]byte{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		found[f.Name] = b
	}
	for _, reqName := range []string{
		"01_Executive_Financials/Chart_Of_Accounts_2026.csv",
		"01_Executive_Financials/Income_By_Customer_2026.csv",
		"02_Tax_Workpapers/Sales_Tax_Liability_2026.csv",
		"03_Subledger_Schedules/Loan_Schedules_And_Rollforward_2026.csv",
		"00_Accountant_Master_Workbook_2026.xlsx",
	} {
		if _, ok := found[reqName]; !ok {
			t.Fatalf("expected tax-pack entry %q missing", reqName)
		}
	}
	masterWb, err := excelize.OpenReader(bytes.NewReader(found["00_Accountant_Master_Workbook_2026.xlsx"]))
	if err != nil {
		t.Fatalf("invalid 00_Accountant_Master_Workbook_2026.xlsx: %v", err)
	}
	if len(masterWb.GetSheetList()) < 8 {
		t.Fatalf("expected 8+ sheets in master workbook, got %v", masterWb.GetSheetList())
	}
	masterWb.Close()
}
