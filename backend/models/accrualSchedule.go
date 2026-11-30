package models

import "time"

// AccrualSchedule models a straight-line or daily pro-rata amortization schedule for
// Prepaid Expenses (1400 -> 5xxx) or Deferred Revenue (2200 -> 4xxx).
type AccrualSchedule struct {
	ID                   uint                `gorm:"primaryKey;autoIncrement" json:"id"`
	ScheduleNumber       string              `gorm:"column:schedule_number;size:50;uniqueIndex" json:"scheduleNumber"`
	ScheduleType         string              `gorm:"column:schedule_type;size:30;not null;index" json:"scheduleType"` // PREPAID_EXPENSE | DEFERRED_REVENUE
	Name                 string              `gorm:"size:255;not null" json:"name"`
	SourceType           string              `gorm:"column:source_type;size:30;default:'MANUAL'" json:"sourceType"` // EXPENSE | INVOICE | MANUAL
	SourceID             *uint               `gorm:"column:source_id;index" json:"sourceId,omitempty"`
	TotalAmount          Money               `gorm:"column:total_amount;not null;default:0" json:"totalAmount"`
	RecognizedAmount     Money               `gorm:"column:recognized_amount;not null;default:0" json:"recognizedAmount"`
	RemainingAmount      Money               `gorm:"column:remaining_amount;not null;default:0" json:"remainingAmount"`
	StartDate            time.Time           `gorm:"column:start_date;not null" json:"startDate"`
	EndDate              time.Time           `gorm:"column:end_date;not null" json:"endDate"`
	Method               string              `gorm:"size:30;not null;default:'STRAIGHT_LINE_MONTHLY'" json:"method"` // STRAIGHT_LINE_MONTHLY | DAILY_PRO_RATA
	BalanceAccountID     uint                `gorm:"column:balance_account_id;not null;index" json:"balanceAccountId"`
	BalanceAccount       *ChartAccount       `gorm:"foreignKey:BalanceAccountID" json:"balanceAccount,omitempty"`
	RecognitionAccountID uint                `gorm:"column:recognition_account_id;not null;index" json:"recognitionAccountId"`
	RecognitionAccount   *ChartAccount       `gorm:"foreignKey:RecognitionAccountID" json:"recognitionAccount,omitempty"`
	Status               string              `gorm:"size:30;not null;default:'ACTIVE'" json:"status"` // ACTIVE | COMPLETED | CANCELLED
	Notes                string              `gorm:"type:text" json:"notes"`
	PeriodLines          []AccrualPeriodLine `gorm:"foreignKey:ScheduleID;constraint:OnDelete:CASCADE" json:"periodLines,omitempty"`
	CreatedAt            time.Time           `json:"createdAt"`
	UpdatedAt            time.Time           `json:"updatedAt"`
}

// AccrualPeriodLine is one scheduled monthly recognition slice of an AccrualSchedule.
type AccrualPeriodLine struct {
	ID             uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	ScheduleID     uint       `gorm:"column:schedule_id;not null;index" json:"scheduleId"`
	PeriodIndex    int        `gorm:"column:period_index;not null" json:"periodIndex"`
	PeriodEndDate  time.Time  `gorm:"column:period_end_date;not null;index" json:"periodEndDate"`
	Amount         Money      `gorm:"not null;default:0" json:"amount"`
	Status         string     `gorm:"size:20;not null;default:'PENDING'" json:"status"` // PENDING | POSTED | SKIPPED
	JournalEntryID *uint      `gorm:"column:journal_entry_id;index" json:"journalEntryId,omitempty"`
	PostedAt       *time.Time `gorm:"column:posted_at" json:"postedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}
