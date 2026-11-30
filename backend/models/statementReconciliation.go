package models

import "time"

// StatementReconciliation persists a formal Bank or Credit Card statement reconciliation snapshot.
type StatementReconciliation struct {
	ID               uint          `gorm:"primaryKey;autoIncrement" json:"id"`
	ChartAccountID   uint          `gorm:"column:chart_account_id;not null;index" json:"chartAccountId"`
	ChartAccount     *ChartAccount `gorm:"foreignKey:ChartAccountID" json:"chartAccount,omitempty"`
	BankStatementID  *uint         `gorm:"column:bank_statement_id;index" json:"bankStatementId,omitempty"`
	StatementDate    time.Time     `gorm:"column:statement_date;not null;index" json:"statementDate"`
	BeginningBalance Money         `gorm:"column:beginning_balance;not null;default:0" json:"beginningBalance"`
	EndingBalance    Money         `gorm:"column:ending_balance;not null;default:0" json:"endingBalance"`
	ClearedDeposits  Money         `gorm:"column:cleared_deposits;not null;default:0" json:"clearedDeposits"`
	ClearedPayments  Money         `gorm:"column:cleared_payments;not null;default:0" json:"clearedPayments"`
	ComputedEnding   Money         `gorm:"column:computed_ending;not null;default:0" json:"computedEnding"`
	Difference       Money         `gorm:"column:difference;not null;default:0" json:"difference"`
	ReconciledCount  int           `gorm:"column:reconciled_count;default:0" json:"reconciledCount"`
	UnclearedCount   int           `gorm:"column:uncleared_count;default:0" json:"unclearedCount"`
	Status           string        `gorm:"size:30;not null;default:'COMPLETED'" json:"status"` // IN_PROGRESS, COMPLETED, REOPENED
	Notes            string        `gorm:"type:text" json:"notes"`
	CompletedAt      *time.Time    `gorm:"column:completed_at" json:"completedAt,omitempty"`
	CreatedAt        time.Time     `json:"createdAt"`
	UpdatedAt        time.Time     `json:"updatedAt"`
}
