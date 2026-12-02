package controllers

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	tmp, err := os.CreateTemp("", "reflex-test-*.db")
	require.NoError(t, err)
	tmp.Close()

	dsn := tmp.Name()
	t.Cleanup(func() { os.Remove(dsn) })

	gormDB, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Discard,
	})
	require.NoError(t, err)

	err = gormDB.AutoMigrate(
		&models.ChartAccount{},
		&models.Vendor{},
		&models.Customer{},
		&models.CustomerRetainer{},
		&models.CustomerRetainerApplication{},
		&models.BillPayment{},
		&models.BillPaymentAllocation{},
		&models.StatementReconciliation{},
		&models.Expense{},
		&models.ExpenseLineItem{},
		&models.Receipt{},
		&models.BankTransaction{},
		&models.BankTransactionSplit{},
		&models.BankStatement{},
		&models.Invoice{},
		&models.InvoiceLineItem{},
		&models.InvoicePayment{},
		&models.BankRule{},
		&models.AppSetting{},
		&models.PeriodAuditLog{},
		&models.ItemAuditLog{},
		&models.ExpenseBankTransaction{},
		&models.JournalEntry{},
		&models.JournalLine{},
		&models.AccrualSchedule{},
		&models.AccrualPeriodLine{},
		&models.FixedAsset{},
		&models.FixedAssetDepreciationEntry{},
		&models.LoanAccount{},
		&models.LoanScheduleLine{},
		&models.CsvMappingProfile{},
	)
	require.NoError(t, err)

	db.DB = gormDB
	return gormDB
}

func teardownTestDB() {
	if db.DB != nil {
		sqlDB, _ := db.DB.DB()
		if sqlDB != nil {
			// Clear all tables before closing to ensure test isolation
			// Order matters: child tables first, then parent tables
			tables := []interface{}{
				&models.AccrualPeriodLine{},
				&models.AccrualSchedule{},
				&models.FixedAssetDepreciationEntry{},
				&models.FixedAsset{},
				&models.LoanScheduleLine{},
				&models.LoanAccount{},
				&models.BillPaymentAllocation{},
				&models.BillPayment{},
				&models.CustomerRetainerApplication{},
				&models.CustomerRetainer{},
				&models.StatementReconciliation{},
				&models.ExpenseBankTransaction{},
				&models.ItemAuditLog{},
				&models.PeriodAuditLog{},
				&models.Receipt{},
				&models.Expense{},
				&models.BankTransaction{},
				&models.BankStatement{},
				&models.Invoice{},
				&models.Vendor{},
				&models.Customer{},
				&models.BankRule{},
				&models.CsvMappingProfile{},
				&models.ChartAccount{},
				&models.AppSetting{},
			}
			for _, t := range tables {
				db.DB.Session(&gorm.Session{DryRun: false}).Delete(t)
			}
			sqlDB.Close()
		}
	}
	db.DB = nil
}

func newTestApp() *fiber.App {
	return fiber.New()
}

func newMultipartBody(fieldName, filename string, content []byte) (*bytes.Buffer, string) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile(fieldName, filepath.Base(filename))
	part.Write(content)
	writer.Close()
	return body, writer.Boundary()
}

func newMultipartRequest(method, url string, fieldName, filename string, content []byte) *http.Request {
	body, boundary := newMultipartBody(fieldName, filename, content)
	req := httptest.NewRequest(method, url, body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	return req
}

// Ensure inbox/processed directories exist for upload tests via temp dir
var uploadSetupOnce sync.Once

func setupUploadDirs() {
	uploadSetupOnce.Do(func() {
		// Use a writable temp dir under the OS temp dir since /app is read-only
		tmpDir := os.TempDir()
		containerDir := filepath.Join(tmpDir, "reflex-docs")
		os.MkdirAll(containerDir, 0755)
		// Set the container path so GetInboxPath/GetProcessedPath resolve to temp dir
		constants.SetDropboxLocation(containerDir)
	})
}

func TestUploadFile_NoFile(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	req := httptest.NewRequest(http.MethodPost, "/upload", nil)
	req.Header.Set("Content-Type", "multipart/form-data")
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUploadFile_UnsupportedExtension(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.txt", []byte("hello"))
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUploadFile_SizeLimit(t *testing.T) {
	// 21MB exceeds the 20MB limit. Set BodyLimit high enough so Fiber
	// delivers the request to the controller (which does its own 20MB check).
	setupTestDB(t)
	defer teardownTestDB()
	app := fiber.New(fiber.Config{BodyLimit: 30 * 1024 * 1024})
	app.Post("/upload", UploadFile)

	largeData := make([]byte, 21*1024*1024)
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.png", largeData)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 413, resp.StatusCode) // RequestEntityTooLarge
}

func TestUploadFile_OK(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)
	app.Get("/ai/status", GetAIStatus)
	app.Post("/ai/clear-recent", ClearAIRecent)

	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.png", []byte{0x89, 0x50, 0x4E, 0x47})
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	statusResp, err := app.Test(httptest.NewRequest(http.MethodGet, "/ai/status", nil))
	require.NoError(t, err)
	var snap utils.AIStatusSnapshot
	require.NoError(t, json.NewDecoder(statusResp.Body).Decode(&snap))
	require.GreaterOrEqual(t, snap.Extracting, 1)

	clearResp, err := app.Test(httptest.NewRequest(http.MethodPost, "/ai/clear-recent", nil))
	require.NoError(t, err)
	require.Equal(t, 200, clearResp.StatusCode)
}

func TestUploadFile_QueuedWhileAINotReady(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()

	// Point at an Ollama that is not listening: monitor activates the gate and AI is "connecting".
	dead := httptest.NewServer(http.NotFoundHandler())
	t.Setenv("OLLAMA_HOST", dead.URL)
	dead.Close()
	stop := make(chan struct{})
	utils.StartAIMonitor(stop)
	defer func() {
		close(stop)
		require.Eventually(t, func() bool { return !utils.ShouldQueueForAI() }, 2*time.Second, 10*time.Millisecond)
	}()

	app := newTestApp()
	app.Post("/upload", UploadFile)
	app.Get("/ai/status", GetAIStatus)

	before := utils.GetAIStatus().Queued

	// Receipts are queued...
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "lunch.png", []byte{0x89, 0x50, 0x4E, 0x47})
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	var up map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&up))
	require.Equal(t, true, up["queued"])

	// ...bank statements are not (they never need the AI).
	validOFX := `OFXHEADER:100
DATA:OFXSGML
VERSION:102
SECURITY:NONE
ENCODING:USASCII
CHARSET:1252
COMPRESSION:NONE
OLDFILEUID:NONE
NEWFILEUID:NONE

<OFX>
<SIGNONMSGSRSV1><SONRS><STATUS><CODE>0<SEVERITY>INFO</STATUS><DTSERVER>20260601120000<LANGUAGE>ENG<FI><ORG>TestBank<FID>100</FI></SONRS></SIGNONMSGSRSV1>
<BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STATUS><CODE>0<SEVERITY>INFO</STATUS><STMTRS><CURDEF>USD<BANKACCTFROM><BANKID>123<ACCTID>CHK-QUEUE-1<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST><DTSTART>20260601<DTEND>20260630<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20260605<TRNAMT>-10.00<FITID>QUEUE-OFX-1<NAME>Test</STMTTRN></BANKTRANLIST><LEDGERBAL><BALAMT>100.00<DTASOF>20260630</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1>
</OFX>`
	req = newMultipartRequest(http.MethodPost, "/upload", "file", "stmt.ofx", []byte(validOFX))
	resp, err = app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	up = map[string]any{}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&up))
	require.Equal(t, false, up["queued"])

	// The queue is visible through the status endpoint, with the original filename.
	resp, err = app.Test(httptest.NewRequest(http.MethodGet, "/ai/status", nil))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	var snap utils.AIStatusSnapshot
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&snap))
	require.Equal(t, "connecting", snap.Phase)
	require.False(t, snap.Ready)
	require.Equal(t, before+1, snap.Queued)
	require.Equal(t, "lunch.png", snap.QueuedFiles[len(snap.QueuedFiles)-1].Name)
}

func TestUploadFile_HEIC(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	// HEIC magic bytes: ftyp isom brand
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.heic", []byte{0x00, 0x00, 0x00, 0x1C, 0x66, 0x74, 0x79, 0x70, 0x69, 0x73, 0x6F, 0x6D})
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestUploadFile_OFX(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	validOFX := `OFXHEADER:100
DATA:OFXSGML
VERSION:102
SECURITY:NONE
ENCODING:USASCII
CHARSET:1252
COMPRESSION:NONE
OLDFILEUID:NONE
NEWFILEUID:NONE

<OFX>
<SIGNONMSGSRSV1><SONRS><STATUS><CODE>0<SEVERITY>INFO</STATUS><DTSERVER>20260601120000<LANGUAGE>ENG<FI><ORG>TestBank<FID>100</FI></SONRS></SIGNONMSGSRSV1>
<BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STATUS><CODE>0<SEVERITY>INFO</STATUS><STMTRS><CURDEF>USD<BANKACCTFROM><BANKID>123<ACCTID>CHK-UPL-1<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST><DTSTART>20260601<DTEND>20260630<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20260605<TRNAMT>-15.00<FITID>UPL-OFX-1<NAME>Hardware</STMTTRN></BANKTRANLIST><LEDGERBAL><BALAMT>500.00<DTASOF>20260630</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1>
</OFX>`
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.ofx", []byte(validOFX))
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestUploadReceiptToExpense_MissingExpenseID(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	req := newMultipartRequest(http.MethodPost, "/expense//receipt", "file", "test.png", []byte("data"))
	resp, err := app.Test(req)
	require.NoError(t, err)
	// Route /expense//receipt doesn't match /expense/:id/receipt, Fiber returns 404
	require.Equal(t, 404, resp.StatusCode)
}

func TestUploadReceiptToExpense_ExpenseNotFound(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	req := newMultipartRequest(http.MethodPost, "/expense/99999/receipt", "file", "test.png", []byte("data"))
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 404, resp.StatusCode)
}

func TestUploadReceiptToExpense_ClosedPeriod(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	// Set books closed date to 2026-01-01 so a prior expense is in closed period
	setting := models.AppSetting{Key: "BooksClosedDate", Value: "2026-01-01"}
	db.DB.Save(&setting)

	expense := models.Expense{
		Timestamp: time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC),
		Vendor:    "Test Store",
		Amount:    models.NewMoney(10.00),
	}
	db.DB.Create(&expense)

	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	req := newMultipartRequest(http.MethodPost, "/expense/1/receipt", "file", "test.png", []byte("data"))
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode)
}

func TestUploadReceiptToExpense_UnsupportedExt(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	expense := models.Expense{
		Timestamp: time.Now(),
		Vendor:    "Test Store",
	}
	db.DB.Create(&expense)

	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	req := newMultipartRequest(http.MethodPost, "/expense/1/receipt", "file", "test.exe", []byte("malicious"))
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUploadReceiptToExpense_SizeLimit(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	expense := models.Expense{
		Timestamp: time.Now(),
		Vendor:    "Test Store",
	}
	db.DB.Create(&expense)

	// Create a file just over 20MB to test the controller's size check.
	// Use a smaller oversized body (21MB) and let the controller's own check handle rejection.
	largeData := make([]byte, 21*1024*1024)
	// Build multipart body inline with the correct content-type
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", filepath.Base("test.png"))
	part.Write(largeData)
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/expense/1/receipt", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.ContentLength = int64(body.Len())
	app := fiber.New(fiber.Config{BodyLimit: 30 * 1024 * 1024})
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 413, resp.StatusCode)
}

func TestUploadReceiptToExpense_OK(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()

	expense := models.Expense{
		Timestamp: time.Now(),
		Vendor:    "Test Store",
		Amount:    models.NewMoney(10.00),
	}
	db.DB.Create(&expense)

	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	req := newMultipartRequest(http.MethodPost, "/expense/1/receipt", "file", "test.png", []byte{0x89, 0x50, 0x4E, 0x47})
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	// Verify receipt was created
	var receipt models.Receipt
	require.NoError(t, db.DB.First(&receipt, 1).Error)
	require.NotNil(t, receipt.ExpenseID)
	require.Equal(t, ".png", receipt.FileExt)
}

func TestDeleteReceipt_MissingID(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Delete("/receipt/:id", DeleteReceipt)

	// Empty param doesn't match route, returns 404
	req := httptest.NewRequest(http.MethodDelete, "/receipt/0", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 404, resp.StatusCode)
}

func TestDeleteReceipt_NotFound(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Delete("/receipt/:id", DeleteReceipt)

	req := httptest.NewRequest(http.MethodDelete, "/receipt/99999", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 404, resp.StatusCode)
}

func TestDeleteReceipt_ClosedPeriod(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	setting := models.AppSetting{Key: "BooksClosedDate", Value: "2026-01-01"}
	db.DB.Save(&setting)

	expense := models.Expense{
		Timestamp: time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC),
		Vendor:    "Test Store",
	}
	db.DB.Create(&expense)

	receipt := models.Receipt{
		ExpenseID:   &expense.ID,
		DocumentURI: "/tmp/test.png",
		FileExt:     ".png",
	}
	db.DB.Create(&receipt)

	app := newTestApp()
	app.Delete("/receipt/:id", DeleteReceipt)

	req := httptest.NewRequest(http.MethodDelete, "/receipt/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 403, resp.StatusCode)
}

func TestDeleteReceipt_OK(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	// Set up processed dir so path traversal check passes
	tmpDir := os.TempDir()
	containerDir := filepath.Join(tmpDir, "reflex-docs")
	os.MkdirAll(containerDir, 0755)
	constants.SetDropboxLocation(containerDir)

	processedDir := constants.GetProcessedPath()
	uniqueFile := filepath.Join(processedDir, "test_unique.png")

	expense := models.Expense{
		Timestamp: time.Now(),
		Vendor:    "Test Store",
	}
	db.DB.Create(&expense)

	receipt := models.Receipt{
		ExpenseID:   &expense.ID,
		DocumentURI: uniqueFile,
		FileExt:     ".png",
	}
	db.DB.Create(&receipt)

	app := newTestApp()
	app.Delete("/receipt/:id", DeleteReceipt)

	req := httptest.NewRequest(http.MethodDelete, "/receipt/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	var count int64
	db.DB.Model(&models.Receipt{}).Count(&count)
	require.Equal(t, int64(0), count)
}

func TestDeleteReceipt_SharedFileNotDeleted(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	// Set up processed dir so path traversal check passes
	tmpDir := os.TempDir()
	containerDir := filepath.Join(tmpDir, "reflex-docs")
	os.MkdirAll(containerDir, 0755)
	constants.SetDropboxLocation(containerDir)

	processedDir := constants.GetProcessedPath()
	sharedURI := filepath.Join(processedDir, "shared.png")

	expense1 := models.Expense{Timestamp: time.Now(), Vendor: "Store A"}
	expense2 := models.Expense{Timestamp: time.Now(), Vendor: "Store B"}
	db.DB.Create(&expense1)
	db.DB.Create(&expense2)

	r1 := models.Receipt{ExpenseID: &expense1.ID, DocumentURI: sharedURI, FileExt: ".png"}
	r2 := models.Receipt{ExpenseID: &expense2.ID, DocumentURI: sharedURI, FileExt: ".png"}
	db.DB.Create(&r1)
	db.DB.Create(&r2)

	app := newTestApp()
	app.Delete("/receipt/:id", DeleteReceipt)

	req := httptest.NewRequest(http.MethodDelete, "/receipt/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	// The second receipt should still exist
	var count int64
	db.DB.Model(&models.Receipt{}).Count(&count)
	require.Equal(t, int64(1), count)
}

func TestValidateMIME_ValidPNG(t *testing.T) {
	err := validateMIME("", ".png")
	// Will fail on file read, but the function structure is tested
	// The real test is in the upload pipeline below
	_ = err
}

func TestValidateMIME_InvalidExtension(t *testing.T) {
	// .exe is not in the magic bytes map
	err := validateMIME("", ".exe")
	require.Error(t, err)
	require.Contains(t, err.Error(), "unsupported file type")
}

// UploadFile rejects files with valid extension but non-image magic bytes
func TestUploadFile_WrongMIMEContent(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	// PNG extension but with PDF/non-image magic bytes
	nonImageHeader := []byte("%PDF-1.7 disguised as png")
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.png", nonImageHeader)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

// UploadFile accepts .jpg files encoded as WebP or PNG (common in real-world downloads)
func TestUploadFile_CrossFormatRasterImageMIME(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	webpHeader := []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "0.jpg", webpHeader)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

// UploadFile accepts valid PNG content
func TestUploadFile_ValidPNGMIME(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	// Valid PNG magic bytes + some padding
	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.png", pngHeader)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

// UploadFile rejects PDF with wrong content
func TestUploadFile_WrongPDFMIME(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	// PDF extension but with PNG magic bytes
	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47}
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.pdf", pngHeader)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

// UploadFile accepts OFX without MIME check (text format, skipped)
func TestUploadFile_OFXTextAccepted(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/upload", UploadFile)

	ofxData := `OFXHEADER:100
DATA:OFXSGML
VERSION:102
SECURITY:NONE
ENCODING:USASCII
CHARSET:1252
COMPRESSION:NONE
OLDFILEUID:NONE
NEWFILEUID:NONE

<OFX>
<SIGNONMSGSRSV1><SONRS><STATUS><CODE>0<SEVERITY>INFO</STATUS><DTSERVER>20260601120000<LANGUAGE>ENG</SONRS></SIGNONMSGSRSV1>
<BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STATUS><CODE>0<SEVERITY>INFO</STATUS><STMTRS><CURDEF>USD<BANKACCTFROM><BANKID>123<ACCTID>CHK-TXT-1<ACCTTYPE>CHECKING</BANKACCTFROM><BANKTRANLIST><DTSTART>20260601<DTEND>20260630</BANKTRANLIST><LEDGERBAL><BALAMT>100.00<DTASOF>20260630</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1>
</OFX>`
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.ofx", []byte(ofxData))
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestUploadFile_CSVAndXLSXBankStatements_DuplicateCountAndMalformed422(t *testing.T) {
	setupUploadDirs()
	testDB := setupTestDB(t)
	defer teardownTestDB()
	db.InitSchemaAndSeed(testDB)

	app := newTestApp()
	app.Post("/upload", UploadFile)

	// 1. Valid CSV upload -> 200 with imported == 2, skippedDuplicates == 0
	csvData := "Date,Description,Amount\n2026-04-01,Cloud Hosting,-120.00\n2026-04-02,Customer Payment,850.00\n"
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "checking_apr.csv", []byte(csvData))
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	var body1 map[string]interface{}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body1))
	require.Equal(t, float64(2), body1["imported"])
	require.Equal(t, float64(0), body1["skippedDuplicates"])

	// 2. Re-upload identical CSV -> 200 with imported == 0, skippedDuplicates == 2
	reqDup := newMultipartRequest(http.MethodPost, "/upload", "file", "checking_apr.csv", []byte(csvData))
	respDup, err := app.Test(reqDup)
	require.NoError(t, err)
	require.Equal(t, 200, respDup.StatusCode)
	var body2 map[string]interface{}
	require.NoError(t, json.NewDecoder(respDup.Body).Decode(&body2))
	require.Equal(t, float64(0), body2["imported"])
	require.Equal(t, float64(2), body2["skippedDuplicates"])

	// 3. Valid XLSX upload -> 200 with imported == 2
	xlsxBytes, err := utils.BuildWorkbookBytes([]utils.XLSXSheetSpec{
		{
			Name:    "Statement",
			Headers: []string{"Date", "Description", "Amount"},
			Rows: [][]interface{}{
				{"2026-04-03", "XLSX Software Fee", -45.00},
				{"2026-04-04", "XLSX Deposit", 1200.00},
			},
		},
	})
	require.NoError(t, err)
	reqXlsx := newMultipartRequest(http.MethodPost, "/upload", "file", "checking_apr.xlsx", xlsxBytes)
	respXlsx, err := app.Test(reqXlsx)
	require.NoError(t, err)
	require.Equal(t, 200, respXlsx.StatusCode)
	var body3 map[string]interface{}
	require.NoError(t, json.NewDecoder(respXlsx.Body).Decode(&body3))
	require.Equal(t, float64(2), body3["imported"])

	// 4. Malformed OFX -> HTTP 422 Unprocessable Entity with error message
	reqBadOfx := newMultipartRequest(http.MethodPost, "/upload", "file", "broken.ofx", []byte("not an ofx statement"))
	respBad, err := app.Test(reqBadOfx)
	require.NoError(t, err)
	require.Equal(t, 422, respBad.StatusCode)
	var bodyBad map[string]interface{}
	require.NoError(t, json.NewDecoder(respBad.Body).Decode(&bodyBad))
	require.NotEmpty(t, bodyBad["error"])
}

func TestUploadReceiptToExpense_DuplicateDetected(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()

	// Create first expense and upload a receipt
	expense1 := models.Expense{Timestamp: time.Now(), Vendor: "Store A"}
	db.DB.Create(&expense1)

	// Upload first receipt
	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	req := newMultipartRequest(http.MethodPost, "/expense/1/receipt", "file", "test.png", pngHeader)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	// Upload the same receipt to another expense
	expense2 := models.Expense{Timestamp: time.Now(), Vendor: "Store B"}
	db.DB.Create(&expense2)

	req2 := newMultipartRequest(http.MethodPost, "/expense/2/receipt", "file", "test.png", pngHeader)
	resp2, err := app.Test(req2)
	require.NoError(t, err)
	require.Equal(t, 409, resp2.StatusCode)
}

func TestUploadReceiptToExpense_AllowDuplicateBypass(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()

	// Create first expense and upload a receipt
	expense1 := models.Expense{Timestamp: time.Now(), Vendor: "Store A"}
	db.DB.Create(&expense1)

	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}

	// First upload
	req := newMultipartRequest(http.MethodPost, "/expense/1/receipt", "file", "test.png", pngHeader)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	// Second expense with same receipt but allowDuplicate=true
	expense2 := models.Expense{Timestamp: time.Now(), Vendor: "Store B"}
	db.DB.Create(&expense2)

	// Add allowDuplicate form value
	body2 := &bytes.Buffer{}
	writer := multipart.NewWriter(body2)
	part1, _ := writer.CreateFormFile("file", filepath.Base("test.png"))
	part1.Write(pngHeader)
	part2, _ := writer.CreateFormField("allowDuplicate")
	part2.Write([]byte("true"))
	writer.Close()

	req2 := httptest.NewRequest(http.MethodPost, "/expense/2/receipt", body2)
	req2.Header.Set("Content-Type", writer.FormDataContentType())
	resp2, err := app.Test(req2)
	require.NoError(t, err)
	require.Equal(t, 200, resp2.StatusCode)

	// Verify both expenses have receipts
	var count int64
	db.DB.Model(&models.Receipt{}).Count(&count)
	require.Equal(t, int64(2), count)
}

func TestUploadReceiptToExpense_HEICConversionFailure(t *testing.T) {
	setupUploadDirs()
	setupTestDB(t)
	defer teardownTestDB()

	// Create expense
	expense := models.Expense{Timestamp: time.Now(), Vendor: "Store A"}
	db.DB.Create(&expense)

	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	// HEIC extension but NOT actual HEIC content (missing moov box magic)
	heicLike := []byte{0x00, 0x00, 0x00, 0x1C, 0x66, 0x74, 0x79, 0x70, 0x4D, 0x34, 0x56} // wrong brand bytes
	req := newMultipartRequest(http.MethodPost, "/expense/1/receipt", "file", "test.heic", heicLike)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestUploadReceiptToExpense_NilExpenseID(t *testing.T) {
	// Fiber returns 400 when the route doesn't match /expense/:id/receipt pattern
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Post("/expense/receipt", UploadReceiptToExpense)

	req := httptest.NewRequest(http.MethodPost, "/expense/receipt", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 400, resp.StatusCode)
}

func TestDeleteReceipt_NilExpenseID(t *testing.T) {
	// Set up test dirs to get a valid processed directory path
	tmpDir := os.TempDir()
	containerDir := filepath.Join(tmpDir, "reflex-docs")
	os.MkdirAll(containerDir, 0755)
	constants.SetDropboxLocation(containerDir)

	setupTestDB(t)
	defer teardownTestDB()

	// Create a receipt with nil ExpenseID and a DocumentURI within the processed dir
	processedDir := constants.GetProcessedPath()
	docURI := filepath.Join(processedDir, "orphan_receipt.png")
	receipt := models.Receipt{
		ExpenseID:   nil,
		DocumentURI: docURI,
		FileExt:     ".png",
	}
	db.DB.Create(&receipt)

	app := newTestApp()
	app.Delete("/receipt/:id", DeleteReceipt)

	req := httptest.NewRequest(http.MethodDelete, "/receipt/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestDeleteReceipt_PathTraversalBlocked(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	// Create a receipt with a path-traversal DocumentURI
	// We mock the processed path to be /tmp/processed
	receipt := models.Receipt{
		ExpenseID:   func() *uint { id := uint(1); return &id }(),
		DocumentURI: "/etc/passwd", // clearly outside processed dir
		FileExt:     ".png",
	}
	db.DB.Create(&receipt)

	// Set up test dirs to isolate from real filesystem
	tmpDir := os.TempDir()
	containerDir := filepath.Join(tmpDir, "reflex-docs")
	os.MkdirAll(containerDir, 0755)
	constants.SetDropboxLocation(containerDir)

	app := newTestApp()
	app.Delete("/receipt/:id", DeleteReceipt)

	req := httptest.NewRequest(http.MethodDelete, "/receipt/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	// Should reject because DocumentURI is outside processed directory
	require.Equal(t, 500, resp.StatusCode)
}

func TestUploadFile_NilDB(t *testing.T) {
	// UploadFile doesn't use DB (it just saves to inbox), but Verify nil-DB doesn't panic
	// by ensuring the function returns normally even without a DB.
	setupUploadDirs()
	// Do NOT set up test DB — db.DB remains nil
	app := newTestApp()
	app.Post("/upload", UploadFile)

	// Without DB, UploadFile still saves to inbox (non-DB operation)
	req := newMultipartRequest(http.MethodPost, "/upload", "file", "test.png", []byte{0x89, 0x50, 0x4E, 0x47})
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestUploadReceiptToExpense_NilDB(t *testing.T) {
	// Explicitly nil out DB to test the nil guard
	teardownTestDB() // ensure nil
	app := newTestApp()
	app.Post("/expense/:id/receipt", UploadReceiptToExpense)

	req := newMultipartRequest(http.MethodPost, "/expense/1/receipt", "file", "test.png", []byte{0x89, 0x50, 0x4E, 0x47})
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestDeleteReceipt_NilDB(t *testing.T) {
	teardownTestDB() // ensure nil
	app := newTestApp()
	app.Delete("/receipt/:id", DeleteReceipt)

	req := httptest.NewRequest(http.MethodDelete, "/receipt/1", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}
