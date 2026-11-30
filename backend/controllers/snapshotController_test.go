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
	"gorm.io/gorm/logger"
)

func setupSnapshotTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	err = testDB.AutoMigrate(
		&models.ChartAccount{},
		&models.AppSetting{},
		&models.Vendor{},
		&models.Customer{},
		&models.CustomerRetainer{},
		&models.CustomerRetainerApplication{},
		&models.BankStatement{},
		&models.StatementReconciliation{},
		&models.BankTransaction{},
		&models.BankTransactionSplit{},
		&models.Invoice{},
		&models.InvoiceLineItem{},
		&models.InvoicePayment{},
		&models.Expense{},
		&models.ExpenseLineItem{},
		&models.BillPayment{},
		&models.BillPaymentAllocation{},
		&models.Receipt{},
		&models.ExpenseBankTransaction{},
		&models.JournalEntry{},
		&models.JournalLine{},
		&models.PeriodAuditLog{},
		&models.ItemAuditLog{},
		&models.ActivityAuditLog{},
		&models.DatabaseSnapshot{},
		&models.BankRule{},
		&models.AccrualSchedule{},
		&models.AccrualPeriodLine{},
		&models.FixedAsset{},
		&models.FixedAssetDepreciationEntry{},
		&models.LoanAccount{},
		&models.LoanScheduleLine{},
	)
	if err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	prev := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = prev })
	return testDB
}

func TestSnapshotController_LifecycleRestoreAndRetention(t *testing.T) {
	testDB := setupSnapshotTestDB(t)
	testDB.Create(&models.AppSetting{Key: "CompanyName", Value: "Snapshot Co"})
	testDB.Create(&models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true})

	app := fiber.New()
	app.Get("/api/snapshots", ListDatabaseSnapshots)
	app.Post("/api/snapshots", CreateManualSnapshot)
	app.Patch("/api/snapshots/config", UpdateSnapshotConfig)
	app.Get("/api/snapshots/:id/download", DownloadDatabaseSnapshot)
	app.Post("/api/snapshots/:id/restore", RestoreDatabaseSnapshot)
	app.Delete("/api/snapshots/:id", DeleteDatabaseSnapshot)

	// 1. Create manual snapshot
	reqCreate := httptest.NewRequest("POST", "/api/snapshots", strings.NewReader(`{"label":"Before Changes"}`))
	reqCreate.Header.Set("Content-Type", "application/json")
	respCreate, err := app.Test(reqCreate)
	if err != nil || respCreate.StatusCode != 201 {
		t.Fatalf("POST /api/snapshots failed: err=%v code=%v", err, respCreate)
	}
	var created models.DatabaseSnapshot
	_ = json.NewDecoder(respCreate.Body).Decode(&created)
	respCreate.Body.Close()

	if created.ID == 0 || created.Label != "Before Changes" || created.TriggerType != "MANUAL" || created.SizeBytes <= 0 {
		t.Fatalf("unexpected created snapshot: %+v", created)
	}

	// 2. List snapshots
	reqList := httptest.NewRequest("GET", "/api/snapshots", nil)
	respList, _ := app.Test(reqList)
	var listRes struct {
		Items  []models.DatabaseSnapshot `json:"items"`
		Config SnapshotConfig            `json:"config"`
	}
	_ = json.NewDecoder(respList.Body).Decode(&listRes)
	respList.Body.Close()
	if len(listRes.Items) != 1 || listRes.Config.IntervalHours != DefaultSnapshotIntervalHours {
		t.Fatalf("unexpected list response: %+v", listRes)
	}

	// 3. Download snapshot and confirm valid backup JSON
	reqDL := httptest.NewRequest("GET", "/api/snapshots/1/download", nil)
	respDL, _ := app.Test(reqDL)
	if respDL.StatusCode != 200 {
		t.Fatalf("expected 200 download, got %d", respDL.StatusCode)
	}
	dlBytes, _ := io.ReadAll(respDL.Body)
	respDL.Body.Close()
	if !strings.Contains(string(dlBytes), "reflex_tech_bookkeeping_full_backup") || !strings.Contains(string(dlBytes), "Snapshot Co") {
		t.Fatalf("downloaded snapshot missing expected backup JSON: %s", string(dlBytes))
	}

	// 4. Tamper setting, then restore snapshot and confirm PRE_RESTORE safety snapshot is created
	testDB.Model(&models.AppSetting{}).Where("key = ?", "CompanyName").Update("value", "Tampered Co")
	reqRestore := httptest.NewRequest("POST", "/api/snapshots/1/restore", nil)
	respRestore, _ := app.Test(reqRestore)
	if respRestore.StatusCode != 200 {
		body, _ := io.ReadAll(respRestore.Body)
		t.Fatalf("expected 200 restore, got %d: %s", respRestore.StatusCode, string(body))
	}
	var restoreRes map[string]interface{}
	_ = json.NewDecoder(respRestore.Body).Decode(&restoreRes)
	respRestore.Body.Close()
	if restoreRes["safetySnapshotId"] == nil {
		t.Fatalf("expected safetySnapshotId in restore response: %v", restoreRes)
	}

	var restoredSetting models.AppSetting
	testDB.Where("key = ?", "CompanyName").First(&restoredSetting)
	if restoredSetting.Value != "Snapshot Co" {
		t.Fatalf("expected CompanyName restored to 'Snapshot Co', got %q", restoredSetting.Value)
	}

	var safetyCount int64
	testDB.Model(&models.DatabaseSnapshot{}).Where("trigger_type = ?", "PRE_RESTORE").Count(&safetyCount)
	if safetyCount != 1 {
		t.Fatalf("expected 1 PRE_RESTORE safety snapshot, got %d", safetyCount)
	}

	// 5. Update snapshot config (interval=1, retention=2) and verify RunScheduledSnapshotIfDue + retention pruning
	reqCfg := httptest.NewRequest("PATCH", "/api/snapshots/config", strings.NewReader(`{"intervalHours":1,"retentionCount":2}`))
	reqCfg.Header.Set("Content-Type", "application/json")
	respCfg, _ := app.Test(reqCfg)
	if respCfg.StatusCode != 200 {
		t.Fatalf("expected 200 config update, got %d", respCfg.StatusCode)
	}
	respCfg.Body.Close()

	// Seed 2 older scheduled snapshots so RunScheduledSnapshotIfDue creates a 3rd and prunes back to 2
	old1 := time.Now().Add(-4 * time.Hour)
	old2 := time.Now().Add(-2 * time.Hour)
	testDB.Create(&models.DatabaseSnapshot{Label: "Old 1", TriggerType: "SCHEDULED", CreatedAt: old1})
	testDB.Create(&models.DatabaseSnapshot{Label: "Old 2", TriggerType: "SCHEDULED", CreatedAt: old2})
	RunScheduledSnapshotIfDue()

	var scheduledCount int64
	testDB.Model(&models.DatabaseSnapshot{}).Where("trigger_type = ?", "SCHEDULED").Count(&scheduledCount)
	if scheduledCount != 2 {
		t.Fatalf("expected scheduled snapshots pruned to retention=2, got %d", scheduledCount)
	}
	// Running immediately again should be a no-op since interval hasn't elapsed
	RunScheduledSnapshotIfDue()
	var latestScheduled []models.DatabaseSnapshot
	testDB.Where("trigger_type = ?", "SCHEDULED").Order("id ASC").Find(&latestScheduled)
	if len(latestScheduled) != 2 || latestScheduled[0].Label != "Old 2" {
		t.Fatalf("expected Old 1 pruned and Old 2 + new snapshot retained, got %+v", latestScheduled)
	}

	// 6. Delete manual snapshot
	reqDel := httptest.NewRequest("DELETE", "/api/snapshots/1", nil)
	respDel, _ := app.Test(reqDel)
	if respDel.StatusCode != 200 {
		t.Fatalf("expected 200 delete snapshot, got %d", respDel.StatusCode)
	}
	respDel.Body.Close()
}
