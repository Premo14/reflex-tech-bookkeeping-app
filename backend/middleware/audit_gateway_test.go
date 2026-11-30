package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupAuditTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	if err := testDB.AutoMigrate(&models.ActivityAuditLog{}); err != nil {
		t.Fatalf("failed to migrate ActivityAuditLog: %v", err)
	}
	prevDB := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = prevDB })
	return testDB
}

func TestAuditGateway_SkipsReadAndPreviewRoutes(t *testing.T) {
	testDB := setupAuditTestDB(t)

	app := fiber.New()
	api := app.Group("/api")
	api.Use(AuditGateway())
	api.Get("/expenses", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"ok": true})
	})
	api.Post("/rules/preview", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"matches": 3})
	})
	api.Post("/items/exclude-preview", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"affected": 1})
	})
	api.Post("/items/exclude-bulk-preview", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"affected": 2})
	})

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{"GET", "/api/expenses", ""},
		{"POST", "/api/rules/preview", `{"name":"test"}`},
		{"POST", "/api/items/exclude-preview", `{"type":"expense","id":1}`},
		{"POST", "/api/items/exclude-bulk-preview", `{"items":[]}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", tc.method, tc.path, err)
		}
		resp.Body.Close()
	}

	var count int64
	testDB.Model(&models.ActivityAuditLog{}).Count(&count)
	if count != 0 {
		t.Fatalf("expected 0 audit logs for GET and preview routes, got %d", count)
	}
}

func TestAuditGateway_LogsMutatingActionsAndRedactsSecrets(t *testing.T) {
	testDB := setupAuditTestDB(t)

	app := fiber.New()
	api := app.Group("/api")
	api.Use(AuditGateway())
	api.Post("/expenses", func(c fiber.Ctx) error {
		return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": 42, "vendor": "Acme"})
	})
	api.Patch("/accounts/:id", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"updated": true})
	})
	api.Delete("/transactions/:id", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"deleted": true})
	})
	api.Post("/items/exclude-bulk", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	})

	// 1. POST create with secret field
	req1 := httptest.NewRequest("POST", "/api/expenses", strings.NewReader(`{"vendor":"Acme","password":"super-secret","token":"tok-123"}`))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("X-Actor", "Alice")
	resp1, err := app.Test(req1)
	if err != nil || resp1.StatusCode != 201 {
		t.Fatalf("expected 201, got err=%v code=%v", err, resp1)
	}
	resp1.Body.Close()

	// 2. PATCH update
	req2 := httptest.NewRequest("PATCH", "/api/accounts/12", strings.NewReader(`{"name":"Operating Checking"}`))
	req2.Header.Set("Content-Type", "application/json")
	resp2, _ := app.Test(req2)
	resp2.Body.Close()

	// 3. DELETE
	req3 := httptest.NewRequest("DELETE", "/api/transactions/99", nil)
	resp3, _ := app.Test(req3)
	resp3.Body.Close()

	// 4. Bulk exclude
	req4 := httptest.NewRequest("POST", "/api/items/exclude-bulk", strings.NewReader(`{"items":[{"type":"expense","id":1},{"type":"expense","id":2}],"reason":"DUPLICATE"}`))
	req4.Header.Set("Content-Type", "application/json")
	resp4, _ := app.Test(req4)
	resp4.Body.Close()

	var logs []models.ActivityAuditLog
	testDB.Order("id ASC").Find(&logs)
	if len(logs) != 4 {
		t.Fatalf("expected 4 audit logs, got %d", len(logs))
	}

	// Verify POST /api/expenses
	if logs[0].Action != "CREATE" || logs[0].Category != "EXPENSES" || logs[0].EntityID != "42" || logs[0].Actor != "Alice" || logs[0].Outcome != "SUCCESS" {
		t.Fatalf("unexpected log[0]: %+v", logs[0])
	}
	if strings.Contains(logs[0].RequestBody, "super-secret") || strings.Contains(logs[0].RequestBody, "tok-123") {
		t.Fatalf("expected secrets redacted from request body, got %s", logs[0].RequestBody)
	}
	if !strings.Contains(logs[0].RequestBody, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] marker in request body, got %s", logs[0].RequestBody)
	}

	// Verify PATCH /api/accounts/:id
	if logs[1].Action != "UPDATE" || logs[1].Category != "ACCOUNTS" || logs[1].EntityID != "12" || logs[1].Actor != "User" {
		t.Fatalf("unexpected log[1]: %+v", logs[1])
	}

	// Verify DELETE /api/transactions/:id
	if logs[2].Action != "DELETE" || logs[2].Category != "TRANSACTIONS" || logs[2].EntityID != "99" {
		t.Fatalf("unexpected log[2]: %+v", logs[2])
	}

	// Verify bulk exclude
	if logs[3].Action != "EXCLUDE" || logs[3].EntityID != "bulk:2" || !strings.Contains(logs[3].Summary, "DUPLICATE") {
		t.Fatalf("unexpected log[3]: %+v", logs[3])
	}
}

func TestAuditGateway_MultipartPreservesFileForController(t *testing.T) {
	testDB := setupAuditTestDB(t)

	app := fiber.New()
	api := app.Group("/api")
	api.Use(AuditGateway())
	api.Post("/upload", func(c fiber.Ctx) error {
		fh, err := c.FormFile("file")
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		f, err := fh.Open()
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		defer f.Close()
		content, _ := io.ReadAll(f)
		return c.JSON(fiber.Map{"filename": fh.Filename, "bytes": len(content), "body": string(content)})
	})

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("note", "receipt upload")
	fw, err := mw.CreateFormFile("file", "receipt-nov.png")
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	_, _ = fw.Write([]byte("PNGDATA123"))
	mw.Close()

	req := httptest.NewRequest("POST", "/api/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("app.Test failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200 from upload handler, got %d: %s", resp.StatusCode, string(body))
	}

	var respJSON map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&respJSON)
	if respJSON["body"] != "PNGDATA123" || respJSON["filename"] != "receipt-nov.png" {
		t.Fatalf("expected downstream controller to read intact multipart file, got %v", respJSON)
	}

	var entry models.ActivityAuditLog
	if err := testDB.First(&entry).Error; err != nil {
		t.Fatalf("expected audit log entry: %v", err)
	}
	if entry.Action != "UPLOAD" || entry.Category != "UPLOADS" || !strings.Contains(entry.Summary, "receipt-nov.png") {
		t.Fatalf("unexpected upload audit entry: %+v", entry)
	}
	if strings.Contains(entry.RequestBody, "PNGDATA123") {
		t.Fatalf("multipart binary payload should not be stored in RequestBody: %s", entry.RequestBody)
	}
}

func TestAuditGateway_LogsFailedRequestsFallbackAndEnrichAudit(t *testing.T) {
	testDB := setupAuditTestDB(t)

	app := fiber.New()
	api := app.Group("/api")
	api.Use(AuditGateway())
	api.Delete("/invoices/:id", func(c fiber.Ctx) error {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "period is locked"})
	})
	api.Post("/custom-widgets", func(c fiber.Ctx) error {
		EnrichAudit(c, func(ctx *AuditContext) {
			ctx.EntityID = "777"
			ctx.Summary = "Created custom widget #777"
			ctx.Metadata["source"] = "test"
		})
		return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": 777})
	})

	reqFail := httptest.NewRequest("DELETE", "/api/invoices/55", nil)
	respFail, err := app.Test(reqFail)
	if err != nil || respFail.StatusCode != 403 {
		t.Fatalf("expected 403, got err=%v code=%v", err, respFail)
	}
	respFail.Body.Close()

	reqCustom := httptest.NewRequest("POST", "/api/custom-widgets", strings.NewReader(`{"name":"w1"}`))
	reqCustom.Header.Set("Content-Type", "application/json")
	respCustom, err := app.Test(reqCustom)
	if err != nil || respCustom.StatusCode != 201 {
		t.Fatalf("expected 201, got err=%v code=%v", err, respCustom)
	}
	respCustom.Body.Close()

	var logs []models.ActivityAuditLog
	testDB.Order("id ASC").Find(&logs)
	if len(logs) != 2 {
		t.Fatalf("expected 2 logs, got %d", len(logs))
	}

	if logs[0].Outcome != "FAILED" || logs[0].StatusCode != 403 || !strings.Contains(logs[0].Summary, "period is locked") {
		t.Fatalf("unexpected failed log: %+v", logs[0])
	}
	if logs[1].Action != "CREATE" || logs[1].Category != "CUSTOM_WIDGETS" || logs[1].EntityID != "777" || logs[1].Summary != "Created custom widget #777" || !strings.Contains(logs[1].MetadataJSON, `"source":"test"`) {
		t.Fatalf("unexpected fallback/enriched log: %+v", logs[1])
	}
}
