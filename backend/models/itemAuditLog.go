package models

import "time"

// ItemAuditLog records exclusions, restorations, and General Ledger journal mutations.
// Items excluded together as one link group share a GroupID.
type ItemAuditLog struct {
	ID           uint   `gorm:"primaryKey;autoIncrement" json:"id"`
	ItemType     string `gorm:"index" json:"itemType"` // "transaction", "expense", "invoice", "journal_entry"
	ItemID       uint   `gorm:"index" json:"itemId"`
	Action       string `json:"action"` // EXCLUDED, RESTORED, CREATED, UPDATED, VOIDED, REVERSED, RECONCILED
	Reason       string `json:"reason"`
	Note         string `json:"note"`
	GroupID      string `json:"groupId"`
	SnapshotJSON string `gorm:"column:snapshot_json;type:text" json:"snapshotJson,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
}
