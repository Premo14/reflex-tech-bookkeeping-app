package models

import "time"

// ActivityAuditLog records every user-initiated mutating API request
// captured by the Audit Gateway middleware.
type ActivityAuditLog struct {
	ID           uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Action       string    `gorm:"index;size:64" json:"action"`
	Category     string    `gorm:"index;size:64" json:"category"`
	EntityType   string    `gorm:"index;size:64" json:"entityType"`
	EntityID     string    `gorm:"index;size:128" json:"entityId"`
	Summary      string    `gorm:"size:512" json:"summary"`
	Method       string    `gorm:"size:16" json:"method"`
	Path         string    `gorm:"size:255" json:"path"`
	RoutePattern string    `gorm:"size:255" json:"routePattern"`
	StatusCode   int       `json:"statusCode"`
	Outcome      string    `gorm:"index;size:16" json:"outcome"`
	DurationMs   int64     `json:"durationMs"`
	Actor        string    `gorm:"size:128" json:"actor"`
	IPAddress    string    `gorm:"size:64" json:"ipAddress"`
	RequestBody        string     `gorm:"type:text" json:"requestBody,omitempty"`
	ResponseBody       string     `gorm:"type:text" json:"responseBody,omitempty"`
	MetadataJSON       string     `gorm:"column:metadata_json;type:text" json:"metadataJson,omitempty"`
	Undoable           bool       `gorm:"index;default:false" json:"undoable"`
	UndoStrategy       string     `gorm:"size:64" json:"undoStrategy,omitempty"`
	BeforeSnapshotJSON string     `gorm:"column:before_snapshot_json;type:text" json:"beforeSnapshotJson,omitempty"`
	UndoneAt           *time.Time `json:"undoneAt,omitempty"`
	UndoAuditLogID     *uint      `json:"undoAuditLogId,omitempty"`
	CreatedAt          time.Time  `gorm:"index" json:"createdAt"`
}
