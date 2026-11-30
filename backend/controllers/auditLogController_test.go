package controllers

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupAuditLogControllerTestDB(t *testing.T) *gorm.DB {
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

func TestActivityAuditLogController_ListFilterDetailExport(t *testing.T) {
	testDB := setupAuditLogControllerTestDB(t)

	day1 := time.Date(2026, 11, 20, 14, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 11, 25, 16, 30, 0, 0, time.UTC)

	entries := []models.ActivityAuditLog{
		{
			Action:       "CREATE",
			Category:     "EXPENSES",
			EntityType:   "expense",
			EntityID:     "10",
			Summary:      "Created expense #10",
			Method:       "POST",
			Path:         "/api/expenses",
			RoutePattern: "/api/expenses",
			StatusCode:   201,
			Outcome:      "SUCCESS",
			DurationMs:   15,
			Actor:        "User",
			IPAddress:    "127.0.0.1",
			RequestBody:  `{"vendor":"Office Depot"}`,
			ResponseBody: `{"id":10}`,
			CreatedAt:    day1,
		},
		{
			Action:       "DELETE",
			Category:     "TRANSACTIONS",
			EntityType:   "transaction",
			EntityID:     "22",
			Summary:      "Deleted bank transaction #22 — failed (403: period locked)",
			Method:       "DELETE",
			Path:         "/api/transactions/22",
			RoutePattern: "/api/transactions/:id",
			StatusCode:   403,
			Outcome:      "FAILED",
			DurationMs:   8,
			Actor:        "User",
			IPAddress:    "127.0.0.1",
			CreatedAt:    day2,
		},
		{
			Action:       "EXCLUDE",
			Category:     "REVIEW_QUEUE",
			EntityType:   "item",
			EntityID:     "bulk:2",
			Summary:      "Excluded items in bulk (2 item(s)) [DUPLICATE]",
			Method:       "POST",
			Path:         "/api/items/exclude-bulk",
			RoutePattern: "/api/items/exclude-bulk",
			StatusCode:   200,
			Outcome:      "SUCCESS",
			DurationMs:   21,
			Actor:        "User",
			IPAddress:    "127.0.0.1",
			CreatedAt:    day2.Add(time.Minute),
		},
	}
	for i := range entries {
		if err := testDB.Create(&entries[i]).Error; err != nil {
			t.Fatalf("failed to seed audit entry %d: %v", i, err)
		}
	}

	app := fiber.New()
	app.Get("/api/audit-logs", GetActivityAuditLogs)
	app.Get("/api/audit-logs/export", ExportActivityAuditLogsCSV)
	app.Get("/api/audit-logs/:id", GetActivityAuditLogDetail)

	// 1. Default list ordered newest-first + pagination
	req := httptest.NewRequest("GET", "/api/audit-logs?limit=2&page=1", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /api/audit-logs failed: err=%v code=%v", err, resp)
	}
	var listRes struct {
		Items      []models.ActivityAuditLog `json:"items"`
		Total      int64                     `json:"total"`
		Page       int                       `json:"page"`
		TotalPages int                       `json:"totalPages"`
		Categories []string                  `json:"categories"`
		Actions    []string                  `json:"actions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listRes)
	resp.Body.Close()

	if listRes.Total != 3 || len(listRes.Items) != 2 || listRes.TotalPages != 2 {
		t.Fatalf("unexpected pagination result: total=%d len=%d totalPages=%d", listRes.Total, len(listRes.Items), listRes.TotalPages)
	}
	if listRes.Items[0].Action != "EXCLUDE" || listRes.Items[1].Action != "DELETE" {
		t.Fatalf("expected reverse-chronological order, got %s then %s", listRes.Items[0].Action, listRes.Items[1].Action)
	}
	if len(listRes.Categories) != 3 || len(listRes.Actions) != 3 {
		t.Fatalf("expected 3 distinct categories and actions, got cats=%v actions=%v", listRes.Categories, listRes.Actions)
	}

	// 2. Filter by outcome=FAILED & search
	reqFail := httptest.NewRequest("GET", "/api/audit-logs?outcome=FAILED&search=locked", nil)
	respFail, _ := app.Test(reqFail)
	var failRes struct {
		Items []models.ActivityAuditLog `json:"items"`
		Total int64                     `json:"total"`
	}
	_ = json.NewDecoder(respFail.Body).Decode(&failRes)
	respFail.Body.Close()
	if failRes.Total != 1 || failRes.Items[0].EntityID != "22" {
		t.Fatalf("expected 1 failed match for entity 22, got %+v", failRes)
	}

	// 3. Date filter
	reqDate := httptest.NewRequest("GET", "/api/audit-logs?startDate=2026-11-24&endDate=2026-11-25", nil)
	respDate, _ := app.Test(reqDate)
	var dateRes struct {
		Total int64 `json:"total"`
	}
	_ = json.NewDecoder(respDate.Body).Decode(&dateRes)
	respDate.Body.Close()
	if dateRes.Total != 2 {
		t.Fatalf("expected 2 entries in Nov 24-25 range, got %d", dateRes.Total)
	}

	// 4. Detail endpoint (200 + 404)
	reqDetail := httptest.NewRequest("GET", "/api/audit-logs/1", nil)
	respDetail, _ := app.Test(reqDetail)
	if respDetail.StatusCode != 200 {
		t.Fatalf("expected 200 detail, got %d", respDetail.StatusCode)
	}
	var detail models.ActivityAuditLog
	_ = json.NewDecoder(respDetail.Body).Decode(&detail)
	respDetail.Body.Close()
	if detail.RequestBody != `{"vendor":"Office Depot"}` || detail.ResponseBody != `{"id":10}` {
		t.Fatalf("expected detail payloads, got req=%q resp=%q", detail.RequestBody, detail.ResponseBody)
	}

	reqMissing := httptest.NewRequest("GET", "/api/audit-logs/9999", nil)
	respMissing, _ := app.Test(reqMissing)
	if respMissing.StatusCode != 404 {
		t.Fatalf("expected 404 for missing audit log, got %d", respMissing.StatusCode)
	}
	respMissing.Body.Close()

	// 5. CSV export
	reqCSV := httptest.NewRequest("GET", "/api/audit-logs/export?category=EXPENSES", nil)
	respCSV, _ := app.Test(reqCSV)
	if respCSV.StatusCode != 200 {
		t.Fatalf("expected 200 CSV export, got %d", respCSV.StatusCode)
	}
	csvBytes, _ := io.ReadAll(respCSV.Body)
	respCSV.Body.Close()
	csvText := string(csvBytes)
	if !strings.Contains(csvText, "ID,Timestamp,Actor,Action,Category") || !strings.Contains(csvText, "Created expense #10") {
		t.Fatalf("unexpected CSV export content: %s", csvText)
	}
	if strings.Contains(csvText, "Deleted bank transaction #22") {
		t.Fatalf("CSV export should respect category filter: %s", csvText)
	}

	// 6. JSON export
	reqJSON := httptest.NewRequest("GET", "/api/audit-logs/export?format=json&category=EXPENSES", nil)
	respJSON, _ := app.Test(reqJSON)
	if respJSON.StatusCode != 200 {
		t.Fatalf("expected 200 JSON export, got %d", respJSON.StatusCode)
	}
	var exported []models.ActivityAuditLog
	if err := json.NewDecoder(respJSON.Body).Decode(&exported); err != nil {
		t.Fatalf("failed to decode JSON export: %v", err)
	}
	respJSON.Body.Close()
	if len(exported) != 1 || exported[0].Summary != "Created expense #10" {
		t.Fatalf("unexpected JSON export items: %+v", exported)
	}
}
