package controllers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

func TestGetDemoStatus(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	app := newTestApp()
	app.Get("/demo/status", GetDemoStatus)

	req := httptest.NewRequest(http.MethodGet, "/demo/status", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestSeedDemoData(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	origHost := constants.GetCurrentHostPath()
	_, _ = constants.SetDropboxLocation(t.TempDir())
	t.Cleanup(func() { _, _ = constants.SetDropboxLocation(origHost) })

	app := newTestApp()
	app.Post("/demo/seed", SeedDemoData)

	req := httptest.NewRequest(http.MethodPost, "/demo/seed", nil)
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 60 * time.Second})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestResetDemoData(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	origHost := constants.GetCurrentHostPath()
	_, _ = constants.SetDropboxLocation(t.TempDir())
	t.Cleanup(func() { _, _ = constants.SetDropboxLocation(origHost) })

	app := newTestApp()
	app.Post("/demo/reset", ResetDemoData)

	req := httptest.NewRequest(http.MethodPost, "/demo/reset", nil)
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 60 * time.Second})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestRemoveDemoData(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()
	origHost := constants.GetCurrentHostPath()
	_, _ = constants.SetDropboxLocation(t.TempDir())
	t.Cleanup(func() { _, _ = constants.SetDropboxLocation(origHost) })

	app := newTestApp()
	app.Post("/demo/remove", RemoveDemoData)

	req := httptest.NewRequest(http.MethodPost, "/demo/remove", nil)
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 60 * time.Second})
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
}

func TestGetDemoStatus_NilDB(t *testing.T) {
	teardownTestDB() // ensure nil
	app := newTestApp()
	app.Get("/demo/status", GetDemoStatus)

	req := httptest.NewRequest(http.MethodGet, "/demo/status", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	// GetDemoDatasetStatus returns (DemoDatasetStatus{}, nil) on nil DB,
	// so the controller returns 200 with an empty status object.
	require.Equal(t, 200, resp.StatusCode)
}

func TestSeedDemoData_NilDB(t *testing.T) {
	teardownTestDB() // ensure nil
	app := newTestApp()
	app.Post("/demo/seed", SeedDemoData)

	req := httptest.NewRequest(http.MethodPost, "/demo/seed", nil)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 500, resp.StatusCode)
}

func TestHealthSettingsAndDemoFullBranches(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	tmpDir := t.TempDir()
	docDir := filepath.Join(tmpDir, "document-data")
	_, err := constants.SetDropboxLocation(docDir)
	require.NoError(t, err)

	db.DB.Create(&models.AppSetting{Key: "CompanyName", Value: "Reflex Technologies LLC"})

	app := newTestApp()
	app.Get("/health", GetSystemHealth)
	app.Post("/settings", UpdateSettings)
	app.Get("/settings/browse", BrowseDirectories)
	app.Get("/demo/status", GetDemoStatus)
	app.Post("/demo/reset", ResetDemoData)
	app.Delete("/demo", RemoveDemoData)

	// 1. GetSystemHealth with active DB + CompanyName setting
	reqHealth := httptest.NewRequest(http.MethodGet, "/health", nil)
	respHealth, err := app.Test(reqHealth)
	require.NoError(t, err)
	require.Equal(t, 200, respHealth.StatusCode)

	// 2. UpdateSettings: BooksClosedDate lifecycle (LOCKED -> LOCKED (Advanced) -> UNLOCKED (Rolled Back) -> UNLOCKED)
	for _, d := range []string{"2026-01-31", "2026-02-28", "2026-01-15", ""} {
		body := `{"key":"BooksClosedDate","value":"` + d + `"}`
		req := httptest.NewRequest(http.MethodPost, "/settings", bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		require.NoError(t, err)
		require.Equal(t, 200, resp.StatusCode)
	}

	// 3. UpdateSettings: DocumentDropboxPath empty -> 400, valid -> 200
	reqEmptyDrop := httptest.NewRequest(http.MethodPost, "/settings", bytes.NewReader([]byte(`{"key":"DocumentDropboxPath","value":"   "}`)))
	reqEmptyDrop.Header.Set("Content-Type", "application/json")
	respEmptyDrop, err := app.Test(reqEmptyDrop)
	require.NoError(t, err)
	require.Equal(t, 400, respEmptyDrop.StatusCode)

	nextParent := filepath.Join(tmpDir, "moved-parent")
	require.NoError(t, os.MkdirAll(nextParent, 0755))
	bodyMove, _ := json.Marshal(map[string]string{
		"key":   "DocumentDropboxPath",
		"value": filepath.Join(nextParent, "document-data"),
	})
	reqMoveDrop := httptest.NewRequest(http.MethodPost, "/settings", bytes.NewReader(bodyMove))
	reqMoveDrop.Header.Set("Content-Type", "application/json")
	respMoveDrop, err := app.Test(reqMoveDrop)
	require.NoError(t, err)
	require.Equal(t, 200, respMoveDrop.StatusCode)

	// 4. BrowseDirectories: unrestricted navigation including parent directory and root
	subBrowseDir := filepath.Join(tmpDir, "docs", "sub")
	require.NoError(t, os.MkdirAll(subBrowseDir, 0755))
	reqSub := httptest.NewRequest(http.MethodGet, "/settings/browse?path="+subBrowseDir, nil)
	respSub, err := app.Test(reqSub)
	require.NoError(t, err)
	require.Equal(t, 200, respSub.StatusCode)
	var subResult struct {
		CurrentPath string   `json:"currentPath"`
		ParentPath  string   `json:"parentPath"`
		Directories []string `json:"directories"`
	}
	require.NoError(t, json.NewDecoder(respSub.Body).Decode(&subResult))
	require.Equal(t, filepath.Clean(subBrowseDir), subResult.CurrentPath)
	require.Equal(t, filepath.Dir(filepath.Clean(subBrowseDir)), subResult.ParentPath)

	reqRoot := httptest.NewRequest(http.MethodGet, "/settings/browse?path=/", nil)
	respRoot, err := app.Test(reqRoot)
	require.NoError(t, err)
	require.Equal(t, 200, respRoot.StatusCode)
	var rootResult struct {
		CurrentPath string `json:"currentPath"`
		ParentPath  string `json:"parentPath"`
	}
	require.NoError(t, json.NewDecoder(respRoot.Body).Decode(&rootResult))
	require.Equal(t, "/", rootResult.CurrentPath)
	require.Equal(t, "", rootResult.ParentPath)

	// 4b. UpdateSettings: theme, brand palette, company icon, contact & accounting defaults
	for _, tc := range []struct {
		key    string
		val    string
		expect int
	}{
		{"AppTheme", "slate", 200},
		{"AppTheme", "neon", 400},
		{"BrandPalette", "cobalt", 200},
		{"BrandPalette", "invalid", 400},
		{"BrandCustomHex", "#3b82f6", 200},
		{"BrandCustomHex", "not-hex", 400},
		{"CompanyIcon", "data:image/png;base64,iVBORw0KGgo=", 200},
		{"CompanyIcon", "javascript:alert(1)", 400},
		{"FiscalYearStart", "07", 200},
		{"FiscalYearStart", "13", 400},
		{"DefaultAccountingBasis", "CASH", 200},
		{"DefaultAccountingBasis", "BAD", 400},
		{"CompanyEmail", "billing@reflex.tech", 200},
		{"CompanyPhone", "555-0100", 200},
		{"CompanyAddress", "100 Main St", 200},
	} {
		body, _ := json.Marshal(map[string]string{"key": tc.key, "value": tc.val})
		req := httptest.NewRequest(http.MethodPost, "/settings", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		require.NoError(t, err)
		require.Equal(t, tc.expect, resp.StatusCode, "key=%s val=%s", tc.key, tc.val)
	}

	// 5. Demo endpoints with active DB (GetDemoStatus + RemoveDemoData)
	reqDemoSt := httptest.NewRequest(http.MethodGet, "/demo/status", nil)
	respDemoSt, err := app.Test(reqDemoSt)
	require.NoError(t, err)
	require.Equal(t, 200, respDemoSt.StatusCode)

	reqDemoRm := httptest.NewRequest(http.MethodDelete, "/demo", nil)
	respDemoRm, err := app.Test(reqDemoRm)
	require.NoError(t, err)
	require.Equal(t, 200, respDemoRm.StatusCode)
}
