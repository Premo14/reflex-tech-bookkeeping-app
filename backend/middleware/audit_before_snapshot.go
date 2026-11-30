package middleware

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
)

type undoCapturePlan struct {
	UndoStrategy       string
	BeforeSnapshotJSON string
}

type expenseBeforeSnapshot struct {
	Expense models.Expense                `json:"expense"`
	Links   []models.ExpenseBankTransaction `json:"links,omitempty"`
}

type transactionBeforeSnapshot struct {
	Transaction models.BankTransaction          `json:"transaction"`
	Links       []models.ExpenseBankTransaction `json:"links,omitempty"`
}

type itemStatusSnapshot struct {
	Type            string     `json:"type"`
	ID              uint       `json:"id"`
	ReviewStatus    string     `json:"reviewStatus"`
	ExclusionReason string     `json:"exclusionReason"`
	ExclusionNote   string     `json:"exclusionNote"`
	DeletedAt       *time.Time `json:"deletedAt,omitempty"`
}

type settingBeforeSnapshot struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Existed bool   `json:"existed"`
}

type pairUndoSnapshot struct {
	ExpenseID       uint         `json:"expenseId"`
	TransactionID   uint         `json:"transactionId"`
	Status          string       `json:"status,omitempty"`
	AllocatedAmount models.Money `json:"allocatedAmount,omitempty"`
}

func captureBeforeSnapshot(method, reqPath string, parsedReq map[string]interface{}) undoCapturePlan {
	if db.DB == nil {
		return undoCapturePlan{}
	}

	// Normalize path without trailing slash
	cleanPath := strings.TrimSuffix(reqPath, "/")
	parts := strings.Split(strings.TrimPrefix(cleanPath, "/api/"), "/")

	// 1. Single-record CREATE (POST /api/<resource>)
	if method == "POST" && len(parts) == 1 {
		switch parts[0] {
		case "expenses", "transactions", "invoices", "accounts", "rules", "vendors", "customers":
			return undoCapturePlan{UndoStrategy: "DELETE_CREATED"}
		}
	}

	// 2. Settings update (POST /api/settings)
	if method == "POST" && cleanPath == "/api/settings" && parsedReq != nil {
		if !db.DB.Migrator().HasTable(&models.AppSetting{}) {
			return undoCapturePlan{}
		}
		var keysToCapture []string
		if keyName, ok := parsedReq["key"].(string); ok && strings.TrimSpace(keyName) != "" {
			cleanKey := strings.TrimSpace(keyName)
			if cleanKey != "DocumentDropboxPath" {
				keysToCapture = append(keysToCapture, cleanKey)
			}
		}
		var snapshots []settingBeforeSnapshot
		for _, k := range keysToCapture {
			var existing models.AppSetting
			err := db.DB.Where("key = ?", k).First(&existing).Error
			if err == nil {
				snapshots = append(snapshots, settingBeforeSnapshot{Key: k, Value: existing.Value, Existed: true})
			} else {
				snapshots = append(snapshots, settingBeforeSnapshot{Key: k, Value: "", Existed: false})
			}
		}
		if len(snapshots) > 0 {
			if raw, err := json.Marshal(snapshots); err == nil {
				return undoCapturePlan{UndoStrategy: "RESTORE_SETTINGS", BeforeSnapshotJSON: string(raw)}
			}
		}
		return undoCapturePlan{}
	}

	// 3. Item exclusion / restore / bulk-delete (POST /api/items/...)
	if method == "POST" && strings.HasPrefix(cleanPath, "/api/items/") && parsedReq != nil {
		switch cleanPath {
		case "/api/items/exclude", "/api/items/exclude-bulk",
			"/api/items/restore", "/api/items/restore-bulk",
			"/api/items/delete-bulk", "/api/items/restore-deleted",
			"/api/items/move-to-excluded":
			if snaps := captureItemStatusSnapshots(parsedReq); len(snaps) > 0 {
				if raw, err := json.Marshal(snaps); err == nil {
					return undoCapturePlan{UndoStrategy: "RESTORE_ITEM_STATUSES", BeforeSnapshotJSON: string(raw)}
				}
			}
		}
		return undoCapturePlan{}
	}

	// 4. Reconciliation link / unlink
	if method == "POST" && cleanPath == "/api/reconciliation/link" && parsedReq != nil {
		expID := parseUintFromMap(parsedReq, "expenseId")
		txID := parseUintFromMap(parsedReq, "transactionId")
		if expID > 0 && txID > 0 {
			if raw, err := json.Marshal(pairUndoSnapshot{ExpenseID: expID, TransactionID: txID}); err == nil {
				return undoCapturePlan{UndoStrategy: "UNLINK_PAIR", BeforeSnapshotJSON: string(raw)}
			}
		}
		return undoCapturePlan{}
	}

	if method == "POST" && cleanPath == "/api/reconciliation/unlink" && parsedReq != nil {
		expID := parseUintFromMap(parsedReq, "expenseId")
		txID := parseUintFromMap(parsedReq, "transactionId")
		if expID > 0 && txID > 0 && db.DB.Migrator().HasTable(&models.ExpenseBankTransaction{}) {
			var link models.ExpenseBankTransaction
			if err := db.DB.Where("expense_id = ? AND bank_transaction_id = ?", expID, txID).First(&link).Error; err == nil {
				snap := pairUndoSnapshot{
					ExpenseID:       expID,
					TransactionID:   txID,
					Status:          link.Status,
					AllocatedAmount: link.AllocatedAmount,
				}
				if raw, err := json.Marshal(snap); err == nil {
					return undoCapturePlan{UndoStrategy: "RELINK_PAIR", BeforeSnapshotJSON: string(raw)}
				}
			}
		}
		return undoCapturePlan{}
	}

	// 5. Single-record UPDATE / DELETE / CASH
	if (method == "PATCH" || method == "PUT" || method == "DELETE") && len(parts) >= 2 {
		resource := parts[0]
		idStr := parts[1]
		isCashShortcut := false
		if resource == "reconciliation" && len(parts) == 3 && parts[1] == "cash" && method == "PATCH" {
			resource = "expenses"
			idStr = parts[2]
			isCashShortcut = true
		} else if len(parts) == 3 && resource == "expenses" && parts[2] == "cash" && method == "PATCH" {
			isCashShortcut = true
		} else if len(parts) != 2 && !isCashShortcut {
			return undoCapturePlan{}
		}

		idVal, err := strconv.ParseUint(idStr, 10, 64)
		if err != nil || idVal == 0 {
			return undoCapturePlan{}
		}
		id := uint(idVal)

		switch resource {
		case "expenses":
			if !db.DB.Migrator().HasTable(&models.Expense{}) {
				return undoCapturePlan{}
			}
			var exp models.Expense
			q := db.DB
			if db.DB.Migrator().HasTable(&models.ExpenseLineItem{}) {
				q = q.Preload("LineItems")
			}
			if q.First(&exp, id).Error == nil {
				var links []models.ExpenseBankTransaction
				if db.DB.Migrator().HasTable(&models.ExpenseBankTransaction{}) {
					db.DB.Where("expense_id = ?", id).Find(&links)
				}
				if raw, err := json.Marshal(expenseBeforeSnapshot{Expense: exp, Links: links}); err == nil {
					return undoCapturePlan{UndoStrategy: "RESTORE_BEFORE_STATE", BeforeSnapshotJSON: string(raw)}
				}
			}
		case "transactions":
			if !db.DB.Migrator().HasTable(&models.BankTransaction{}) {
				return undoCapturePlan{}
			}
			var bt models.BankTransaction
			q := db.DB
			if db.DB.Migrator().HasTable(&models.BankTransactionSplit{}) {
				q = q.Preload("DirectSplits")
			}
			if q.First(&bt, id).Error == nil {
				var links []models.ExpenseBankTransaction
				if db.DB.Migrator().HasTable(&models.ExpenseBankTransaction{}) {
					db.DB.Where("bank_transaction_id = ?", id).Find(&links)
				}
				if raw, err := json.Marshal(transactionBeforeSnapshot{Transaction: bt, Links: links}); err == nil {
					return undoCapturePlan{UndoStrategy: "RESTORE_BEFORE_STATE", BeforeSnapshotJSON: string(raw)}
				}
			}
		case "invoices":
			if !db.DB.Migrator().HasTable(&models.Invoice{}) {
				return undoCapturePlan{}
			}
			var inv models.Invoice
			q := db.DB
			if db.DB.Migrator().HasTable(&models.InvoiceLineItem{}) {
				q = q.Preload("LineItems")
			}
			if q.First(&inv, id).Error == nil {
				if raw, err := json.Marshal(inv); err == nil {
					return undoCapturePlan{UndoStrategy: "RESTORE_BEFORE_STATE", BeforeSnapshotJSON: string(raw)}
				}
			}
		case "accounts":
			if !db.DB.Migrator().HasTable(&models.ChartAccount{}) {
				return undoCapturePlan{}
			}
			var acc models.ChartAccount
			if db.DB.First(&acc, id).Error == nil {
				if raw, err := json.Marshal(acc); err == nil {
					return undoCapturePlan{UndoStrategy: "RESTORE_BEFORE_STATE", BeforeSnapshotJSON: string(raw)}
				}
			}
		case "rules":
			if !db.DB.Migrator().HasTable(&models.BankRule{}) {
				return undoCapturePlan{}
			}
			var rule models.BankRule
			if db.DB.First(&rule, id).Error == nil {
				if raw, err := json.Marshal(rule); err == nil {
					return undoCapturePlan{UndoStrategy: "RESTORE_BEFORE_STATE", BeforeSnapshotJSON: string(raw)}
				}
			}
		case "vendors":
			if !db.DB.Migrator().HasTable(&models.Vendor{}) {
				return undoCapturePlan{}
			}
			var vendor models.Vendor
			if db.DB.First(&vendor, id).Error == nil {
				if raw, err := json.Marshal(vendor); err == nil {
					return undoCapturePlan{UndoStrategy: "RESTORE_BEFORE_STATE", BeforeSnapshotJSON: string(raw)}
				}
			}
		case "customers":
			if !db.DB.Migrator().HasTable(&models.Customer{}) {
				return undoCapturePlan{}
			}
			var cust models.Customer
			if db.DB.First(&cust, id).Error == nil {
				if raw, err := json.Marshal(cust); err == nil {
					return undoCapturePlan{UndoStrategy: "RESTORE_BEFORE_STATE", BeforeSnapshotJSON: string(raw)}
				}
			}
		}
	}

	return undoCapturePlan{}
}

func captureItemStatusSnapshots(parsedReq map[string]interface{}) []itemStatusSnapshot {
	type ref struct {
		kind string
		id   uint
	}
	var refs []ref

	if rawItems, ok := parsedReq["items"].([]interface{}); ok {
		for _, item := range rawItems {
			if m, ok := item.(map[string]interface{}); ok {
				kind, _ := m["type"].(string)
				id := parseUintFromMap(m, "id")
				if kind != "" && id > 0 {
					refs = append(refs, ref{kind: kind, id: id})
				}
			}
		}
	} else {
		kind, _ := parsedReq["type"].(string)
		id := parseUintFromMap(parsedReq, "id")
		if kind != "" && id > 0 {
			refs = append(refs, ref{kind: kind, id: id})
		}
	}

	var snaps []itemStatusSnapshot
	for _, r := range refs {
		switch r.kind {
		case "transaction":
			if db.DB.Migrator().HasTable(&models.BankTransaction{}) {
				var bt models.BankTransaction
				if db.DB.Select("id, review_status, exclusion_reason, exclusion_note, deleted_at").First(&bt, r.id).Error == nil {
					snaps = append(snaps, itemStatusSnapshot{
						Type:            "transaction",
						ID:              bt.ID,
						ReviewStatus:    bt.ReviewStatus,
						ExclusionReason: bt.ExclusionReason,
						ExclusionNote:   bt.ExclusionNote,
						DeletedAt:       bt.DeletedAt,
					})
				}
			}
		case "expense":
			if db.DB.Migrator().HasTable(&models.Expense{}) {
				var exp models.Expense
				if db.DB.Select("id, review_status, exclusion_reason, exclusion_note, deleted_at").First(&exp, r.id).Error == nil {
					snaps = append(snaps, itemStatusSnapshot{
						Type:            "expense",
						ID:              exp.ID,
						ReviewStatus:    exp.ReviewStatus,
						ExclusionReason: exp.ExclusionReason,
						ExclusionNote:   exp.ExclusionNote,
						DeletedAt:       exp.DeletedAt,
					})
				}
			}
		case "invoice":
			if db.DB.Migrator().HasTable(&models.Invoice{}) {
				var inv models.Invoice
				if db.DB.Select("id, review_status, exclusion_reason, exclusion_note, deleted_at").First(&inv, r.id).Error == nil {
					snaps = append(snaps, itemStatusSnapshot{
						Type:            "invoice",
						ID:              inv.ID,
						ReviewStatus:    inv.ReviewStatus,
						ExclusionReason: inv.ExclusionReason,
						ExclusionNote:   inv.ExclusionNote,
						DeletedAt:       inv.DeletedAt,
					})
				}
			}
		}
	}
	return snaps
}

func parseUintFromMap(m map[string]interface{}, key string) uint {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		if v > 0 {
			return uint(v)
		}
	case int:
		if v > 0 {
			return uint(v)
		}
	case string:
		if n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil {
			return uint(n)
		}
	}
	return 0
}
