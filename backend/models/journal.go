package models

import "time"

// JournalEntry represents a balanced double-entry accounting event in the General Ledger.
// Every posted JournalEntry must contain >= 2 JournalLines where Sum(Debit.Cents) == Sum(Credit.Cents).
type JournalEntry struct {
	ID          uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	EntryNumber string     `gorm:"column:entry_number;size:50;uniqueIndex" json:"entryNumber"`
	EntryDate   time.Time  `gorm:"column:entry_date;not null;index" json:"entryDate"` // Accrual recognition date
	CashDate    *time.Time `gorm:"column:cash_date;index" json:"cashDate,omitempty"`  // Cash settlement date (nil while unpaid A/R or A/P)
	Memo        string     `gorm:"type:text" json:"memo"`

	// SourceType identifies the origin:
	// EXPENSE, BILL_PAYMENT, INVOICE, INVOICE_PAYMENT, BANK_TRANSACTION, TRANSFER, MANUAL, OPENING_BALANCE, YEAR_END_CLOSE
	SourceType string `gorm:"column:source_type;size:40;not null;index" json:"sourceType"`
	SourceID   *uint  `gorm:"column:source_id;index" json:"sourceId,omitempty"`

	// Status: POSTED (all lines categorized to non-suspense accounts), UNCATEGORIZED (contains 9998/9999 suspense line), VOIDED
	Status          string     `gorm:"column:status;size:30;not null;default:'POSTED';index" json:"status"`
	BasisScope      string     `gorm:"column:basis_scope;size:20;not null;default:'BOTH';index" json:"basisScope"` // BOTH, ACCRUAL_ONLY, CASH_ONLY
	IsAdjusting     bool       `gorm:"column:is_adjusting;default:false" json:"isAdjusting"`
	IsManual        bool       `gorm:"column:is_manual;default:false" json:"isManual"`
	ReversedEntryID *uint      `gorm:"column:reversed_entry_id;index" json:"reversedEntryId,omitempty"`
	AutoReverseDate *time.Time `gorm:"column:auto_reverse_date;index" json:"autoReverseDate,omitempty"`

	Lines []JournalLine `gorm:"foreignKey:JournalEntryID;constraint:OnDelete:CASCADE" json:"lines"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// JournalLine represents one Debit or Credit leg of a JournalEntry.
type JournalLine struct {
	ID                uint          `gorm:"primaryKey;autoIncrement" json:"id"`
	JournalEntryID    uint          `gorm:"column:journal_entry_id;not null;index" json:"journalEntryId"`
	LineOrder         int           `gorm:"column:line_order;default:0" json:"lineOrder"`
	ChartAccountID    uint          `gorm:"column:chart_account_id;not null;index" json:"chartAccountId"`
	ChartAccount      *ChartAccount `gorm:"foreignKey:ChartAccountID" json:"chartAccount,omitempty"`
	Debit             Money         `gorm:"column:debit;not null;default:0" json:"debit"`
	Credit            Money         `gorm:"column:credit;not null;default:0" json:"credit"`
	Description       string        `gorm:"type:text" json:"description"`
	VendorOrClient    string        `gorm:"column:vendor_or_client;size:255;index" json:"vendorOrClient,omitempty"`
	DepartmentOrClass string        `gorm:"column:department_or_class;size:100;index" json:"departmentOrClass,omitempty"`
	SourceLineType    string        `gorm:"column:source_line_type;size:40" json:"sourceLineType,omitempty"`
	SourceLineID      *uint         `gorm:"column:source_line_id;index" json:"sourceLineId,omitempty"`

	// Formal bank statement reconciliation tracking on depository/card journal lines
	ClearedStatus         string `gorm:"column:cleared_status;size:30;default:'UNRECONCILED'" json:"clearedStatus,omitempty"`
	ReconciledStatementID *uint  `gorm:"column:reconciled_statement_id;index" json:"reconciledStatementId,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
