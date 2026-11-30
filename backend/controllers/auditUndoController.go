package controllers

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/middleware"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

type undoExpenseSnap struct {
	Expense models.Expense                `json:"expense"`
	Links   []models.ExpenseBankTransaction `json:"links,omitempty"`
}

type undoTransactionSnap struct {
	Transaction models.BankTransaction          `json:"transaction"`
	Links       []models.ExpenseBankTransaction `json:"links,omitempty"`
}

type undoItemStatusSnap struct {
	Type            string     `json:"type"`
	ID              uint       `json:"id"`
	ReviewStatus    string     `json:"reviewStatus"`
	ExclusionReason string     `json:"exclusionReason"`
	ExclusionNote   string     `json:"exclusionNote"`
	DeletedAt       *time.Time `json:"deletedAt,omitempty"`
}

type undoSettingSnap struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Existed bool   `json:"existed"`
}

type undoPairSnap struct {
	ExpenseID       uint         `json:"expenseId"`
	TransactionID   uint         `json:"transactionId"`
	Status          string       `json:"status,omitempty"`
	AllocatedAmount models.Money `json:"allocatedAmount,omitempty"`
}

// UndoActivityAuditLog reverts an eligible ActivityAuditLog mutation atomically.
func UndoActivityAuditLog(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid audit log ID"})
	}

	var entry models.ActivityAuditLog
	if err := db.DB.First(&entry, uint(id)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Audit log entry not found"})
	}

	if !entry.Undoable || entry.Outcome != "SUCCESS" || entry.UndoStrategy == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "This audit log action is not eligible for undo"})
	}
	if entry.UndoneAt != nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "This action has already been undone"})
	}

	now := time.Now().UTC()

	txErr := db.DB.Transaction(func(tx *gorm.DB) error {
		switch entry.UndoStrategy {
		case "DELETE_CREATED":
			if err := undoDeleteCreated(tx, entry.EntityType, entry.EntityID); err != nil {
				return err
			}
		case "RESTORE_BEFORE_STATE":
			if err := undoRestoreBeforeState(tx, entry.EntityType, entry.BeforeSnapshotJSON); err != nil {
				return err
			}
		case "RESTORE_ITEM_STATUSES":
			if err := undoRestoreItemStatuses(tx, entry.BeforeSnapshotJSON); err != nil {
				return err
			}
		case "UNLINK_PAIR":
			if err := undoUnlinkPair(tx, entry.BeforeSnapshotJSON); err != nil {
				return err
			}
		case "RELINK_PAIR":
			if err := undoRelinkPair(tx, entry.BeforeSnapshotJSON); err != nil {
				return err
			}
		case "RESTORE_SETTINGS":
			if err := undoRestoreSettings(tx, entry.BeforeSnapshotJSON); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported undo strategy: %s", entry.UndoStrategy)
		}

		return tx.Model(&entry).Update("undone_at", &now).Error
	})

	if txErr != nil {
		status := fiber.StatusInternalServerError
		if strings.Contains(txErr.Error(), "no longer exists") || strings.Contains(txErr.Error(), "not found") {
			status = fiber.StatusNotFound
		} else if strings.Contains(txErr.Error(), "unsupported") || strings.Contains(txErr.Error(), "invalid") {
			status = fiber.StatusBadRequest
		}
		return c.Status(status).JSON(fiber.Map{"error": txErr.Error()})
	}

	middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
		ctx.Action = "UNDO"
		ctx.Category = entry.Category
		ctx.EntityType = entry.EntityType
		ctx.EntityID = entry.EntityID
		ctx.Summary = "Undid: " + entry.Summary
		ctx.Metadata["undoneAuditLogId"] = entry.ID
		ctx.Metadata["undoStrategy"] = entry.UndoStrategy
	})

	_ = utils.SyncAllJournalEntries(db.DB)
	utils.RunReconciliation()

	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("INVOICES_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)
	events.Broadcast("RULES_UPDATED", nil)
	events.Broadcast("SETTINGS_UPDATED", nil)
	events.Broadcast("RECONCILIATION_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)

	return c.JSON(fiber.Map{
		"status":     "undone",
		"auditLogId": entry.ID,
		"undoneAt":   now,
		"message":    "Reverted: " + entry.Summary,
	})
}

func undoDeleteCreated(tx *gorm.DB, entityType, entityID string) error {
	id64, err := strconv.ParseUint(strings.TrimSpace(entityID), 10, 64)
	if err != nil || id64 == 0 {
		return fmt.Errorf("invalid created entity ID: %s", entityID)
	}
	id := uint(id64)

	switch entityType {
	case "expense":
		if tx.Migrator().HasTable(&models.ExpenseBankTransaction{}) {
			if err := tx.Where("expense_id = ?", id).Delete(&models.ExpenseBankTransaction{}).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable(&models.ExpenseLineItem{}) {
			if err := tx.Where("expense_id = ?", id).Delete(&models.ExpenseLineItem{}).Error; err != nil {
				return err
			}
		}
		res := tx.Unscoped().Delete(&models.Expense{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("created expense #%d no longer exists", id)
		}
	case "transaction":
		if tx.Migrator().HasTable(&models.ExpenseBankTransaction{}) {
			if err := tx.Where("bank_transaction_id = ?", id).Delete(&models.ExpenseBankTransaction{}).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable(&models.BankTransactionSplit{}) {
			if err := tx.Where("bank_transaction_id = ?", id).Delete(&models.BankTransactionSplit{}).Error; err != nil {
				return err
			}
		}
		res := tx.Unscoped().Delete(&models.BankTransaction{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("created transaction #%d no longer exists", id)
		}
	case "invoice":
		if tx.Migrator().HasTable(&models.InvoiceLineItem{}) {
			if err := tx.Where("invoice_id = ?", id).Delete(&models.InvoiceLineItem{}).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable(&models.InvoicePayment{}) {
			if err := tx.Where("invoice_id = ?", id).Delete(&models.InvoicePayment{}).Error; err != nil {
				return err
			}
		}
		res := tx.Unscoped().Delete(&models.Invoice{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("created invoice #%d no longer exists", id)
		}
	case "account":
		res := tx.Unscoped().Delete(&models.ChartAccount{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("created account #%d no longer exists", id)
		}
	case "rule":
		res := tx.Unscoped().Delete(&models.BankRule{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("created rule #%d no longer exists", id)
		}
	case "vendor":
		res := tx.Unscoped().Delete(&models.Vendor{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("created vendor #%d no longer exists", id)
		}
	case "customer":
		res := tx.Unscoped().Delete(&models.Customer{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("created customer #%d no longer exists", id)
		}
	default:
		return fmt.Errorf("unsupported entity type for undo create: %s", entityType)
	}
	return nil
}

func undoRestoreBeforeState(tx *gorm.DB, entityType, beforeJSON string) error {
	if strings.TrimSpace(beforeJSON) == "" {
		return fmt.Errorf("missing before-snapshot payload")
	}

	switch entityType {
	case "expense":
		var snap undoExpenseSnap
		if err := json.Unmarshal([]byte(beforeJSON), &snap); err != nil {
			return fmt.Errorf("invalid expense snapshot: %w", err)
		}
		lineItems := snap.Expense.LineItems
		snap.Expense.LineItems = nil
		snap.Expense.ChartAccount = nil
		snap.Expense.PaymentAccount = nil
		snap.Expense.VendorRef = nil
		snap.Expense.Invoice = nil
		snap.Expense.Receipts = nil
		snap.Expense.BankTransactions = nil

		var existing models.Expense
		if tx.First(&existing, snap.Expense.ID).Error == nil {
			if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&snap.Expense).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Create(&snap.Expense).Error; err != nil {
				return err
			}
		}
		if len(lineItems) > 0 && tx.Migrator().HasTable(&models.ExpenseLineItem{}) {
			if err := tx.Where("expense_id = ?", snap.Expense.ID).Delete(&models.ExpenseLineItem{}).Error; err != nil {
				return err
			}
			for _, li := range lineItems {
				li.ChartAccount = nil
				li.ExpenseID = snap.Expense.ID
				if err := tx.Create(&li).Error; err != nil {
					return err
				}
			}
		}
		if len(snap.Links) > 0 && tx.Migrator().HasTable(&models.ExpenseBankTransaction{}) {
			for _, link := range snap.Links {
				var existingLink models.ExpenseBankTransaction
				if tx.Where("expense_id = ? AND bank_transaction_id = ?", link.ExpenseID, link.BankTransactionID).First(&existingLink).Error == nil {
					if err := tx.Model(&existingLink).Updates(map[string]interface{}{
						"status":           link.Status,
						"allocated_amount": link.AllocatedAmount,
					}).Error; err != nil {
						return err
					}
				} else if err := tx.Create(&link).Error; err != nil {
					return err
				}
			}
		}

	case "transaction":
		var snap undoTransactionSnap
		if err := json.Unmarshal([]byte(beforeJSON), &snap); err != nil {
			return fmt.Errorf("invalid transaction snapshot: %w", err)
		}
		splits := snap.Transaction.DirectSplits
		snap.Transaction.DirectSplits = nil
		snap.Transaction.ChartAccount = nil
		snap.Transaction.Category = nil
		snap.Transaction.Expenses = nil

		var existing models.BankTransaction
		if tx.First(&existing, snap.Transaction.ID).Error == nil {
			if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&snap.Transaction).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Create(&snap.Transaction).Error; err != nil {
				return err
			}
		}
		if len(splits) > 0 && tx.Migrator().HasTable(&models.BankTransactionSplit{}) {
			if err := tx.Where("bank_transaction_id = ?", snap.Transaction.ID).Delete(&models.BankTransactionSplit{}).Error; err != nil {
				return err
			}
			for _, sp := range splits {
				sp.ChartAccount = nil
				sp.BankTransactionID = snap.Transaction.ID
				if err := tx.Create(&sp).Error; err != nil {
					return err
				}
			}
		}
		if len(snap.Links) > 0 && tx.Migrator().HasTable(&models.ExpenseBankTransaction{}) {
			for _, link := range snap.Links {
				var existingLink models.ExpenseBankTransaction
				if tx.Where("expense_id = ? AND bank_transaction_id = ?", link.ExpenseID, link.BankTransactionID).First(&existingLink).Error == nil {
					if err := tx.Model(&existingLink).Updates(map[string]interface{}{
						"status":           link.Status,
						"allocated_amount": link.AllocatedAmount,
					}).Error; err != nil {
						return err
					}
				} else if err := tx.Create(&link).Error; err != nil {
					return err
				}
			}
		}

	case "invoice":
		var inv models.Invoice
		if err := json.Unmarshal([]byte(beforeJSON), &inv); err != nil {
			return fmt.Errorf("invalid invoice snapshot: %w", err)
		}
		lineItems := inv.LineItems
		inv.LineItems = nil
		inv.Payments = nil
		inv.CustomerRef = nil
		inv.BankTransaction = nil
		inv.CategoryAccount = nil
		inv.LinkedExpenses = nil

		var existing models.Invoice
		if tx.First(&existing, inv.ID).Error == nil {
			if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&inv).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Create(&inv).Error; err != nil {
				return err
			}
		}
		if len(lineItems) > 0 && tx.Migrator().HasTable(&models.InvoiceLineItem{}) {
			if err := tx.Where("invoice_id = ?", inv.ID).Delete(&models.InvoiceLineItem{}).Error; err != nil {
				return err
			}
			for _, li := range lineItems {
				li.ChartAccount = nil
				li.InvoiceID = inv.ID
				if err := tx.Create(&li).Error; err != nil {
					return err
				}
			}
		}

	case "account":
		var acc models.ChartAccount
		if err := json.Unmarshal([]byte(beforeJSON), &acc); err != nil {
			return fmt.Errorf("invalid account snapshot: %w", err)
		}
		var existing models.ChartAccount
		if tx.First(&existing, acc.ID).Error == nil {
			if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&acc).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&acc).Error; err != nil {
			return err
		}

	case "rule":
		var rule models.BankRule
		if err := json.Unmarshal([]byte(beforeJSON), &rule); err != nil {
			return fmt.Errorf("invalid rule snapshot: %w", err)
		}
		rule.CategoryAccount = nil
		var existing models.BankRule
		if tx.First(&existing, rule.ID).Error == nil {
			if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&rule).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&rule).Error; err != nil {
			return err
		}

	case "vendor":
		var vendor models.Vendor
		if err := json.Unmarshal([]byte(beforeJSON), &vendor); err != nil {
			return fmt.Errorf("invalid vendor snapshot: %w", err)
		}
		vendor.DefaultAccount = nil
		var existing models.Vendor
		if tx.First(&existing, vendor.ID).Error == nil {
			if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&vendor).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&vendor).Error; err != nil {
			return err
		}

	case "customer":
		var cust models.Customer
		if err := json.Unmarshal([]byte(beforeJSON), &cust); err != nil {
			return fmt.Errorf("invalid customer snapshot: %w", err)
		}
		cust.DefaultAccount = nil
		var existing models.Customer
		if tx.First(&existing, cust.ID).Error == nil {
			if err := tx.Model(&existing).Select("*").Omit("id", "created_at").Updates(&cust).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&cust).Error; err != nil {
			return err
		}

	default:
		return fmt.Errorf("unsupported entity type for undo restore: %s", entityType)
	}

	return nil
}

func undoRestoreItemStatuses(tx *gorm.DB, beforeJSON string) error {
	var snaps []undoItemStatusSnap
	if err := json.Unmarshal([]byte(beforeJSON), &snaps); err != nil {
		return fmt.Errorf("invalid item status snapshot: %w", err)
	}
	for _, s := range snaps {
		updates := map[string]interface{}{
			"review_status":    s.ReviewStatus,
			"exclusion_reason": s.ExclusionReason,
			"exclusion_note":   s.ExclusionNote,
			"deleted_at":       s.DeletedAt,
		}
		switch s.Type {
		case "transaction":
			if err := tx.Model(&models.BankTransaction{}).Where("id = ?", s.ID).Updates(updates).Error; err != nil {
				return err
			}
		case "expense":
			if err := tx.Model(&models.Expense{}).Where("id = ?", s.ID).Updates(updates).Error; err != nil {
				return err
			}
		case "invoice":
			if err := tx.Model(&models.Invoice{}).Where("id = ?", s.ID).Updates(updates).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func undoUnlinkPair(tx *gorm.DB, beforeJSON string) error {
	var snap undoPairSnap
	if err := json.Unmarshal([]byte(beforeJSON), &snap); err != nil {
		return fmt.Errorf("invalid link snapshot: %w", err)
	}
	if err := tx.Where("expense_id = ? AND bank_transaction_id = ?", snap.ExpenseID, snap.TransactionID).
		Delete(&models.ExpenseBankTransaction{}).Error; err != nil {
		return err
	}
	if err := tx.Model(&models.Expense{}).Where("id = ?", snap.ExpenseID).Update("allocation_status", "UNLINKED").Error; err != nil {
		return err
	}
	return tx.Model(&models.BankTransaction{}).Where("id = ?", snap.TransactionID).Update("allocation_status", "UNLINKED").Error
}

func undoRelinkPair(tx *gorm.DB, beforeJSON string) error {
	var snap undoPairSnap
	if err := json.Unmarshal([]byte(beforeJSON), &snap); err != nil {
		return fmt.Errorf("invalid unlink snapshot: %w", err)
	}
	status := snap.Status
	if status == "" {
		status = "confirmed"
	}
	var existing models.ExpenseBankTransaction
	if tx.Where("expense_id = ? AND bank_transaction_id = ?", snap.ExpenseID, snap.TransactionID).First(&existing).Error == nil {
		return tx.Model(&existing).Updates(map[string]interface{}{
			"status":           status,
			"allocated_amount": snap.AllocatedAmount,
		}).Error
	}
	return tx.Create(&models.ExpenseBankTransaction{
		ExpenseID:         snap.ExpenseID,
		BankTransactionID: snap.TransactionID,
		Status:            status,
		AllocatedAmount:   snap.AllocatedAmount,
	}).Error
}

func undoRestoreSettings(tx *gorm.DB, beforeJSON string) error {
	var snaps []undoSettingSnap
	if err := json.Unmarshal([]byte(beforeJSON), &snaps); err != nil {
		return fmt.Errorf("invalid settings snapshot: %w", err)
	}
	for _, s := range snaps {
		if !s.Existed {
			if err := tx.Where("key = ?", s.Key).Delete(&models.AppSetting{}).Error; err != nil {
				return err
			}
			continue
		}
		if err := tx.Where("key = ?", s.Key).
			Assign(models.AppSetting{Value: s.Value}).
			FirstOrCreate(&models.AppSetting{Key: s.Key}).Error; err != nil {
			return err
		}
	}
	return nil
}
