package controllers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
)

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

func TestGetSystemHealth(t *testing.T) {
	app := fiber.New()
	app.Get("/api/health", GetSystemHealth)

	req := httptest.NewRequest("GET", "/api/health", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Failed to execute test request: %v", err)
	}

	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d", resp.StatusCode)
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("Failed to decode health response: %v", err)
	}

	if result["status"] == nil {
		t.Errorf("Expected health status field")
	}
	if result["company"] == nil {
		t.Errorf("Expected company name in health response")
	}
	if result["database"] == nil {
		t.Errorf("Expected database status in health response")
	}
	if result["storage"] == nil {
		t.Errorf("Expected storage status in health response")
	}
}
