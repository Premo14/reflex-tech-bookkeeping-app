package models

import "time"

// RecurringTemplate defines a scheduled recurring Invoice, AP Bill, or Manual Journal Entry.
type RecurringTemplate struct {
	ID             uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	Name           string     `gorm:"size:200;not null" json:"name"`
	EntityType     string     `gorm:"column:entity_type;size:30;not null;index" json:"entityType"` // INVOICE | BILL | JOURNAL_ENTRY
	Frequency      string     `gorm:"size:20;not null" json:"frequency"`                           // WEEKLY | BIWEEKLY | MONTHLY | QUARTERLY | ANNUALLY
	IntervalCount  int        `gorm:"column:interval_count;default:1" json:"intervalCount"`
	StartDate      time.Time  `gorm:"column:start_date;not null" json:"startDate"`
	EndDate        *time.Time `gorm:"column:end_date" json:"endDate,omitempty"`
	NextRunDate    time.Time  `gorm:"column:next_run_date;not null;index" json:"nextRunDate"`
	AutoPost       bool       `gorm:"column:auto_post;default:false" json:"autoPost"`
	TemplateJSON   string     `gorm:"column:template_json;type:text;not null" json:"templateJson"`
	GeneratedCount int        `gorm:"column:generated_count;default:0" json:"generatedCount"`
	LastRunAt      *time.Time `gorm:"column:last_run_at" json:"lastRunAt,omitempty"`
	Active         bool       `gorm:"default:true" json:"active"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}
