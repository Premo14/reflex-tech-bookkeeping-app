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
		&models.TaxRate{},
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
		&models.RecurringTemplate{},
		&models.CsvMappingProfile{},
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

func TestSnapshotRestore_PreservesManualJEsAndRemovesPostSnapshotRecords(t *testing.T) {
	testDB := setupSnapshotTestDB(t)
	chk := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", NormalBalance: "DEBIT", Active: true}
	capAcc := models.ChartAccount{Code: "3010", Name: "Owner Capital", Type: "EQUITY", NormalBalance: "CREDIT", Active: true}
	if err := testDB.Create(&chk).Error; err != nil {
		t.Fatalf("failed to create 1010: %v", err)
	}
	if err := testDB.Create(&capAcc).Error; err != nil {
		t.Fatalf("failed to create 3010: %v", err)
	}

	day := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	manualJE := models.JournalEntry{
		EntryNumber: "JE-MAN-001",
		EntryDate:   day,
		CashDate:    &day,
		Memo:        "Owner Capital Contribution",
		SourceType:  "MANUAL",
		Status:      "POSTED",
		BasisScope:  "BOTH",
		IsManual:    true,
		Lines: []models.JournalLine{
			{LineOrder: 0, ChartAccountID: chk.ID, Debit: models.NewMoney(500.00), Description: "Deposit"},
			{LineOrder: 1, ChartAccountID: capAcc.ID, Credit: models.NewMoney(500.00), Description: "Capital"},
		},
	}
	if err := testDB.Create(&manualJE).Error; err != nil {
		t.Fatalf("failed to create manual JE: %v", err)
	}
	if err := testDB.Create(&models.PeriodAuditLog{
		Action:       "LOCKED",
		PreviousDate: "",
		NewDate:      "2026-01-31",
		Reason:       "Month-end close",
	}).Error; err != nil {
		t.Fatalf("failed to create PeriodAuditLog: %v", err)
	}

	app := fiber.New()
	app.Post("/api/snapshots", CreateManualSnapshot)
	app.Post("/api/snapshots/:id/restore", RestoreDatabaseSnapshot)

	// 1. Capture Snapshot #1
	reqSnap := httptest.NewRequest("POST", "/api/snapshots", strings.NewReader(`{"label":"Baseline"}`))
	reqSnap.Header.Set("Content-Type", "application/json")
	respSnap, err := app.Test(reqSnap)
	if err != nil || respSnap.StatusCode != 201 {
		t.Fatalf("expected 201 snapshot create, got err=%v resp=%v", err, respSnap)
	}
	var snap models.DatabaseSnapshot
	_ = json.NewDecoder(respSnap.Body).Decode(&snap)
	respSnap.Body.Close()

	// 2. Create a post-snapshot expense and delete JE-MAN-001
	if err := testDB.Create(&models.Expense{
		Timestamp:    day.AddDate(0, 0, 5),
		Vendor:       "Post-Snapshot Mistake",
		Description:  "Should be wiped on restore",
		Amount:       models.NewMoney(99.00),
		ReviewStatus: "APPROVED",
	}).Error; err != nil {
		t.Fatalf("failed to create post-snapshot expense: %v", err)
	}
	testDB.Where("journal_entry_id = ?", manualJE.ID).Delete(&models.JournalLine{})
	testDB.Delete(&models.JournalEntry{}, manualJE.ID)

	// 3. Restore Snapshot #1
	reqRes := httptest.NewRequest("POST", "/api/snapshots/"+strconvItoa(snap.ID)+"/restore", nil)
	respRes, err := app.Test(reqRes)
	if err != nil || respRes.StatusCode != 200 {
		body, _ := io.ReadAll(respRes.Body)
		t.Fatalf("expected 200 snapshot restore, got err=%v code=%d body=%s", err, respRes.StatusCode, string(body))
	}
	respRes.Body.Close()

	// 4. Verify JE-MAN-001 and its 2 balanced lines are restored
	var restoredJE models.JournalEntry
	if err := testDB.Preload("Lines").Where("entry_number = ?", "JE-MAN-001").First(&restoredJE).Error; err != nil {
		t.Fatalf("expected JE-MAN-001 to be restored: %v", err)
	}
	if len(restoredJE.Lines) != 2 {
		t.Fatalf("expected 2 restored journal lines, got %d", len(restoredJE.Lines))
	}
	var sumDR, sumCR int64
	for _, l := range restoredJE.Lines {
		sumDR += l.Debit.Cents
		sumCR += l.Credit.Cents
	}
	if sumDR != 50000 || sumCR != 50000 {
		t.Fatalf("expected balanced 50000/50000 cents, got DR=%d CR=%d", sumDR, sumCR)
	}

	// 5. Verify PeriodAuditLog restored, post-snapshot expense removed, and PRE_RESTORE snapshot intact
	var palCount int64
	testDB.Model(&models.PeriodAuditLog{}).Count(&palCount)
	if palCount != 1 {
		t.Fatalf("expected 1 PeriodAuditLog restored, got %d", palCount)
	}
	var mistakeCount int64
	testDB.Model(&models.Expense{}).Where("vendor = ?", "Post-Snapshot Mistake").Count(&mistakeCount)
	if mistakeCount != 0 {
		t.Fatalf("expected post-snapshot expense removed, got %d", mistakeCount)
	}
	var safetyCount int64
	testDB.Model(&models.DatabaseSnapshot{}).Where("trigger_type = ?", "PRE_RESTORE").Count(&safetyCount)
	if safetyCount != 1 {
		t.Fatalf("expected 1 PRE_RESTORE safety snapshot preserved, got %d", safetyCount)
	}
}

func strconvItoa(v uint) string {
	b, _ := json.Marshal(v)
	return string(b)
}
