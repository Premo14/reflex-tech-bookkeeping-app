package models

import "time"

// DatabaseSnapshot stores a gzip-compressed full system JSON snapshot
// for periodic point-in-time recovery and manual backups.
type DatabaseSnapshot struct {
	ID                uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Label             string    `gorm:"size:255" json:"label"`
	TriggerType       string    `gorm:"index;size:32" json:"triggerType"` // SCHEDULED, MANUAL, PRE_RESTORE
	Version           string    `gorm:"size:32" json:"version"`
	SizeBytes         int64     `json:"sizeBytes"`
	UncompressedBytes int64     `json:"uncompressedBytes"`
	RecordCount       int       `json:"recordCount"`
	CountsJSON        string    `gorm:"column:counts_json;type:text" json:"countsJson"`
	PayloadGzip       []byte    `gorm:"column:payload_gzip" json:"-"`
	CreatedAt         time.Time `gorm:"index" json:"createdAt"`
}
