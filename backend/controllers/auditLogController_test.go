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
	if err := testDB.AutoMigrate(&models.ActivityAuditLog{}, &models.ItemAuditLog{}); err != nil {
		t.Fatalf("failed to migrate audit log tables: %v", err)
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

func TestGetRecordAuditHistory_ReturnsActivityAndItemLogs(t *testing.T) {
	testDB := setupAuditLogControllerTestDB(t)

	day1 := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 11, 22, 15, 30, 0, 0, time.UTC)
	day3 := time.Date(2026, 11, 25, 11, 15, 0, 0, time.UTC)

	activityEntries := []models.ActivityAuditLog{
		{
			Action:       "CREATE",
			Category:     "EXPENSES",
			EntityType:   "expense",
			EntityID:     "7",
			Summary:      "Created expense #7",
			Method:       "POST",
			Path:         "/api/expenses",
			StatusCode:   201,
			Outcome:      "SUCCESS",
			DurationMs:   12,
			Actor:        "User",
			IPAddress:    "127.0.0.1",
			RequestBody:  `{"vendor":"Office Depot","amount":119.99}`,
			CreatedAt:    day1,
		},
		{
			Action:       "UPDATE",
			Category:     "EXPENSES",
			EntityType:   "expense",
			EntityID:     "7",
			Summary:      "Updated expense #7",
			Method:       "PATCH",
			Path:         "/api/expenses/7",
			StatusCode:   200,
			Outcome:      "SUCCESS",
			DurationMs:   9,
			Actor:        "Owner",
			IPAddress:    "127.0.0.1",
			RequestBody:  `{"vendor":"Office Supply Co","amount":129.99,"reason":"Vendor corrected per phone call"}`,
			MetadataJSON: `{"reason":"Vendor corrected per phone call"}`,
			BeforeSnapshotJSON: `{"vendor":"Office Depot","amount":119.99,"taxAmount":8.4}`,
			CreatedAt:    day2,
		},
		{
			Action:       "DELETE",
			Category:     "TRANSACTIONS",
			EntityType:   "transaction",
			EntityID:     "22",
			Summary:      "Deleted bank transaction #22",
			Method:       "DELETE",
			Path:         "/api/transactions/22",
			StatusCode:   200,
			Outcome:      "SUCCESS",
			DurationMs:   8,
			Actor:        "User",
			IPAddress:    "127.0.0.1",
			CreatedAt:    day3,
		},
	}
	for i := range activityEntries {
		if err := testDB.Create(&activityEntries[i]).Error; err != nil {
			t.Fatalf("failed to seed activity audit entry %d: %v", i, err)
		}
	}

	itemEntries := []models.ItemAuditLog{
		{
			ItemType: "expense",
			ItemID:   7,
			Action:   "CREATED",
			Note:     "Expense created from receipt",
			CreatedAt: day1.Add(time.Second),
		},
		{
			ItemType: "expense",
			ItemID:   7,
			Action:   "OVERRIDE",
			Reason:   "Vendor corrected per phone call",
			Note:     "Manual override recorded by user",
			CreatedAt: day2.Add(time.Second),
		},
		{
			ItemType: "invoice",
			ItemID:   4,
			Action:   "OVERRIDE",
			Reason:   "Belongs to a different invoice",
			CreatedAt: day3.Add(time.Second),
		},
	}
	for i := range itemEntries {
		if err := testDB.Create(&itemEntries[i]).Error; err != nil {
			t.Fatalf("failed to seed item audit entry %d: %v", i, err)
		}
	}

	app := fiber.New()
	// Register the per-record route ABOVE the :id wildcard, mirroring routes.go.
	app.Get("/api/audit-logs/record/:entityType/:entityId", GetRecordAuditHistory)
	app.Get("/api/audit-logs/:id", GetActivityAuditLogDetail)

	// 1. Happy path: returns only the matching activity + item logs, newest-first.
	req := httptest.NewRequest("GET", "/api/audit-logs/record/expense/7", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /api/audit-logs/record/expense/7 failed: err=%v code=%v", err, resp)
	}
	var recordRes struct {
		EntityType   string                `json:"entityType"`
		EntityID     uint                  `json:"entityId"`
		ActivityLogs []models.ActivityAuditLog `json:"activityLogs"`
		ItemLogs     []models.ItemAuditLog     `json:"itemLogs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&recordRes); err != nil {
		t.Fatalf("failed to decode record audit history: %v", err)
	}
	resp.Body.Close()

	if recordRes.EntityType != "expense" || recordRes.EntityID != 7 {
		t.Fatalf("unexpected entity echo: %+v", recordRes)
	}
	if len(recordRes.ActivityLogs) != 2 {
		t.Fatalf("expected 2 activity logs for expense 7, got %d", len(recordRes.ActivityLogs))
	}
	if recordRes.ActivityLogs[0].Action != "UPDATE" || recordRes.ActivityLogs[1].Action != "CREATE" {
		t.Fatalf("expected newest-first activity order, got %s then %s",
			recordRes.ActivityLogs[0].Action, recordRes.ActivityLogs[1].Action)
	}
	if len(recordRes.ItemLogs) != 2 {
		t.Fatalf("expected 2 item logs for expense 7, got %d", len(recordRes.ItemLogs))
	}
	if recordRes.ItemLogs[0].Action != "OVERRIDE" || recordRes.ItemLogs[0].Reason != "Vendor corrected per phone call" {
		t.Fatalf("expected latest item log to be the OVERRIDE with reason, got %+v", recordRes.ItemLogs[0])
	}

	// 2. Other entities never leak into the response.
	reqOther := httptest.NewRequest("GET", "/api/audit-logs/record/invoice/4", nil)
	respOther, err := app.Test(reqOther)
	if err != nil || respOther.StatusCode != 200 {
		t.Fatalf("GET /api/audit-logs/record/invoice/4 failed: err=%v code=%v", err, respOther)
	}
	var otherRes struct {
		ActivityLogs []models.ActivityAuditLog `json:"activityLogs"`
		ItemLogs     []models.ItemAuditLog     `json:"itemLogs"`
	}
	_ = json.NewDecoder(respOther.Body).Decode(&otherRes)
	respOther.Body.Close()
	if len(otherRes.ActivityLogs) != 0 {
		t.Fatalf("expected 0 activity logs for invoice 4, got %d", len(otherRes.ActivityLogs))
	}
	if len(otherRes.ItemLogs) != 1 || otherRes.ItemLogs[0].Reason != "Belongs to a different invoice" {
		t.Fatalf("expected 1 invoice item log, got %+v", otherRes.ItemLogs)
	}

	// 3. Invalid entity type -> 400.
	reqBadType := httptest.NewRequest("GET", "/api/audit-logs/record/bank/7", nil)
	respBadType, _ := app.Test(reqBadType)
	if respBadType.StatusCode != 400 {
		t.Fatalf("expected 400 for invalid entity type, got %d", respBadType.StatusCode)
	}
	respBadType.Body.Close()

	// 4. Non-numeric entity id -> 400.
	reqBadID := httptest.NewRequest("GET", "/api/audit-logs/record/expense/not-a-number", nil)
	respBadID, _ := app.Test(reqBadID)
	if respBadID.StatusCode != 400 {
		t.Fatalf("expected 400 for non-numeric entity id, got %d", respBadID.StatusCode)
	}
	respBadID.Body.Close()

	// 5. The per-record route must not be shadowed by the :id wildcard route.
	reqShadow := httptest.NewRequest("GET", "/api/audit-logs/record/expense/7", nil)
	respShadow, _ := app.Test(reqShadow)
	if respShadow.StatusCode != 200 {
		t.Fatalf("expected record route to win over :id wildcard, got %d", respShadow.StatusCode)
	}
	respShadow.Body.Close()
}
