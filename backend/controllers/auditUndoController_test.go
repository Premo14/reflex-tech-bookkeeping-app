package controllers

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/middleware"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupAuditUndoTestApp(t *testing.T) (*gorm.DB, *fiber.App) {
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
		&models.BankTransaction{},
		&models.BankTransactionSplit{},
		&models.Expense{},
		&models.ExpenseLineItem{},
		&models.ExpenseBankTransaction{},
		&models.Invoice{},
		&models.InvoiceLineItem{},
		&models.InvoicePayment{},
		&models.BankRule{},
		&models.JournalEntry{},
		&models.JournalLine{},
		&models.ItemAuditLog{},
		&models.PeriodAuditLog{},
		&models.ActivityAuditLog{},
	)
	if err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	prev := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = prev })

	app := fiber.New()
	api := app.Group("/api")
	api.Use(middleware.AuditGateway())
	api.Post("/accounts", CreateChartAccount)
	api.Delete("/expenses/:id", DeleteExpense)
	api.Patch("/transactions/:id", UpdateTransaction)
	api.Post("/items/exclude-bulk", ExcludeBulk)
	api.Post("/settings", UpdateSettings)
	api.Post("/audit-logs/:id/undo", UndoActivityAuditLog)

	return testDB, app
}

func TestAuditUndo_DeleteUpdateCreateExcludeSettingsAndGuards(t *testing.T) {
	testDB, app := setupAuditUndoTestApp(t)

	// Seed base data
	testDB.Create(&models.AppSetting{Key: "CompanyName", Value: "Original Co"})
	bank := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	expCat := models.ChartAccount{Code: "5010", Name: "Rent", Type: "EXPENSE", Active: true}
	testDB.Create(&bank)
	testDB.Create(&expCat)

	d := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	exp := models.Expense{
		Timestamp:        d,
		Vendor:           "Office Supply",
		Description:      "Paper",
		Amount:           models.NewMoney(45.50),
		Tender:           "card",
		ChartAccountID:   &expCat.ID,
		ReviewStatus:     "APPROVED",
		AllocationStatus: "UNLINKED",
	}
	testDB.Create(&exp)
	bt := models.BankTransaction{
		Date:             d,
		Description:      "Original Desc",
		Amount:           models.NewMoney(-45.50),
		TransactionType:  "DEBIT",
		FITID:            "UNDO-TX-1",
		ChartAccountID:   &bank.ID,
		ReviewStatus:     "APPROVED",
		AllocationStatus: "UNLINKED",
	}
	testDB.Create(&bt)

	// 1. Delete expense -> Undo restores ReviewStatus = APPROVED and DeletedAt = nil
	reqDel := httptest.NewRequest("DELETE", "/api/expenses/"+strconv.FormatUint(uint64(exp.ID), 10), nil)
	respDel, _ := app.Test(reqDel)
	if respDel.StatusCode != 200 {
		t.Fatalf("expected 200 delete expense, got %d", respDel.StatusCode)
	}
	respDel.Body.Close()

	var delLog models.ActivityAuditLog
	testDB.Order("id DESC").First(&delLog)
	if !delLog.Undoable || delLog.UndoStrategy != "RESTORE_BEFORE_STATE" {
		t.Fatalf("expected undoable RESTORE_BEFORE_STATE log, got %+v", delLog)
	}

	reqUndoDel := httptest.NewRequest("POST", "/api/audit-logs/"+strconv.FormatUint(uint64(delLog.ID), 10)+"/undo", nil)
	respUndoDel, _ := app.Test(reqUndoDel)
	if respUndoDel.StatusCode != 200 {
		t.Fatalf("expected 200 undo delete expense, got %d", respUndoDel.StatusCode)
	}
	respUndoDel.Body.Close()

	var restoredExp models.Expense
	testDB.First(&restoredExp, exp.ID)
	if restoredExp.ReviewStatus != "APPROVED" || restoredExp.DeletedAt != nil {
		t.Fatalf("expected expense restored to APPROVED with nil DeletedAt, got status=%s deletedAt=%v", restoredExp.ReviewStatus, restoredExp.DeletedAt)
	}

	// Double undo must return 409 Conflict
	reqDoubleUndo := httptest.NewRequest("POST", "/api/audit-logs/"+strconv.FormatUint(uint64(delLog.ID), 10)+"/undo", nil)
	respDoubleUndo, _ := app.Test(reqDoubleUndo)
	if respDoubleUndo.StatusCode != 409 {
		t.Fatalf("expected 409 on double undo, got %d", respDoubleUndo.StatusCode)
	}
	respDoubleUndo.Body.Close()

	// Verify UNDO log itself is not undoable (400 if attempted)
	var undoLog models.ActivityAuditLog
	testDB.Where("action = ?", "UNDO").Order("id DESC").First(&undoLog)
	if undoLog.Undoable {
		t.Fatalf("expected UNDO audit log not to be undoable")
	}
	reqUndoUndo := httptest.NewRequest("POST", "/api/audit-logs/"+strconv.FormatUint(uint64(undoLog.ID), 10)+"/undo", nil)
	respUndoUndo, _ := app.Test(reqUndoUndo)
	if respUndoUndo.StatusCode != 400 {
		t.Fatalf("expected 400 undoing non-undoable log, got %d", respUndoUndo.StatusCode)
	}
	respUndoUndo.Body.Close()

	// 2. Update transaction -> Undo restores original description
	reqPatch := httptest.NewRequest("PATCH", "/api/transactions/"+strconv.FormatUint(uint64(bt.ID), 10), strings.NewReader(`{"description":"Edited Desc"}`))
	reqPatch.Header.Set("Content-Type", "application/json")
	respPatch, _ := app.Test(reqPatch)
	if respPatch.StatusCode != 200 {
		t.Fatalf("expected 200 patch tx, got %d", respPatch.StatusCode)
	}
	respPatch.Body.Close()

	var patchLog models.ActivityAuditLog
	testDB.Where("action = ? AND entity_type = ?", "UPDATE", "transaction").Order("id DESC").First(&patchLog)
	reqUndoPatch := httptest.NewRequest("POST", "/api/audit-logs/"+strconv.FormatUint(uint64(patchLog.ID), 10)+"/undo", nil)
	respUndoPatch, _ := app.Test(reqUndoPatch)
	if respUndoPatch.StatusCode != 200 {
		t.Fatalf("expected 200 undo patch tx, got %d", respUndoPatch.StatusCode)
	}
	respUndoPatch.Body.Close()

	var revertedTx models.BankTransaction
	testDB.First(&revertedTx, bt.ID)
	if revertedTx.Description != "Original Desc" {
		t.Fatalf("expected transaction description reverted to 'Original Desc', got %q", revertedTx.Description)
	}

	// 3. Create account -> Undo deletes created account
	reqCreateAcc := httptest.NewRequest("POST", "/api/accounts", strings.NewReader(`{"code":"5999","name":"Temp Account","type":"EXPENSE"}`))
	reqCreateAcc.Header.Set("Content-Type", "application/json")
	respCreateAcc, _ := app.Test(reqCreateAcc)
	if respCreateAcc.StatusCode != 201 {
		t.Fatalf("expected 201 create account, got %d", respCreateAcc.StatusCode)
	}
	var createdAcc models.ChartAccount
	_ = json.NewDecoder(respCreateAcc.Body).Decode(&createdAcc)
	respCreateAcc.Body.Close()

	var createLog models.ActivityAuditLog
	testDB.Where("action = ? AND entity_type = ?", "CREATE", "account").Order("id DESC").First(&createLog)
	if !createLog.Undoable || createLog.UndoStrategy != "DELETE_CREATED" {
		t.Fatalf("expected undoable DELETE_CREATED log, got %+v", createLog)
	}
	reqUndoCreate := httptest.NewRequest("POST", "/api/audit-logs/"+strconv.FormatUint(uint64(createLog.ID), 10)+"/undo", nil)
	respUndoCreate, _ := app.Test(reqUndoCreate)
	if respUndoCreate.StatusCode != 200 {
		t.Fatalf("expected 200 undo create account, got %d", respUndoCreate.StatusCode)
	}
	respUndoCreate.Body.Close()

	var accCount int64
	testDB.Model(&models.ChartAccount{}).Where("id = ?", createdAcc.ID).Count(&accCount)
	if accCount != 0 {
		t.Fatalf("expected created account deleted on undo, count=%d", accCount)
	}

	// 4. Bulk exclude -> Undo restores APPROVED status
	reqExcl := httptest.NewRequest("POST", "/api/items/exclude-bulk", strings.NewReader(`{"items":[{"type":"expense","id":`+strconv.FormatUint(uint64(exp.ID), 10)+`}],"reason":"DUPLICATE"}`))
	reqExcl.Header.Set("Content-Type", "application/json")
	respExcl, _ := app.Test(reqExcl)
	if respExcl.StatusCode != 200 {
		t.Fatalf("expected 200 exclude bulk, got %d", respExcl.StatusCode)
	}
	respExcl.Body.Close()

	var exclLog models.ActivityAuditLog
	testDB.Where("action = ? AND entity_type = ?", "EXCLUDE", "item").Order("id DESC").First(&exclLog)
	reqUndoExcl := httptest.NewRequest("POST", "/api/audit-logs/"+strconv.FormatUint(uint64(exclLog.ID), 10)+"/undo", nil)
	respUndoExcl, _ := app.Test(reqUndoExcl)
	if respUndoExcl.StatusCode != 200 {
		t.Fatalf("expected 200 undo exclude bulk, got %d", respUndoExcl.StatusCode)
	}
	respUndoExcl.Body.Close()

	testDB.First(&restoredExp, exp.ID)
	if restoredExp.ReviewStatus != "APPROVED" || restoredExp.ExclusionReason != "" {
		t.Fatalf("expected expense status restored after undo exclude, got status=%s reason=%q", restoredExp.ReviewStatus, restoredExp.ExclusionReason)
	}

	// 5. Settings update -> Undo reverts CompanyName
	reqSet := httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"key":"CompanyName","value":"Renamed Co"}`))
	reqSet.Header.Set("Content-Type", "application/json")
	respSet, _ := app.Test(reqSet)
	if respSet.StatusCode != 200 {
		t.Fatalf("expected 200 update settings, got %d", respSet.StatusCode)
	}
	respSet.Body.Close()

	var setLog models.ActivityAuditLog
	testDB.Where("action = ? AND entity_type = ?", "SETTINGS", "settings").Order("id DESC").First(&setLog)
	reqUndoSet := httptest.NewRequest("POST", "/api/audit-logs/"+strconv.FormatUint(uint64(setLog.ID), 10)+"/undo", nil)
	respUndoSet, _ := app.Test(reqUndoSet)
	if respUndoSet.StatusCode != 200 {
		t.Fatalf("expected 200 undo settings, got %d", respUndoSet.StatusCode)
	}
	respUndoSet.Body.Close()

	var setting models.AppSetting
	testDB.Where("key = ?", "CompanyName").First(&setting)
	if setting.Value != "Original Co" {
		t.Fatalf("expected CompanyName reverted to 'Original Co', got %q", setting.Value)
	}
}
