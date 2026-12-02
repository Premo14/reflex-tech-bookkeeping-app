package models

import (
	"time"

	"gorm.io/gorm"
)

// BankStatement represents the raw OFX file and its metadata.
// Each statement is linked to a ChartAccount (typically an ASSET or LIABILITY type)
// so that all imported transactions are automatically categorized by account.
type BankStatement struct {
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`

	DocumentURI string `gorm:"not null" json:"documentUri"` // Path to the OFX file in processed/
	FileExt     string `gorm:"not null" json:"fileExt"`     // ".ofx" or ".qfx"

	// Metadata extracted from the OFX header
	AccountID      string    `json:"accountId"` // Raw account number string from OFX
	BankID         string    `json:"bankId"`    // Routing/institution ID (empty for credit cards)
	Institution    string    `gorm:"column:institution;default:''" json:"institution"`
	AccountSubType string    `gorm:"column:account_sub_type;default:''" json:"accountSubType"`
	StartDate      time.Time `json:"startDate"`
	EndDate   time.Time `json:"endDate"`

	// Authoritative statement ending balance and timestamp extracted from OFX LedgerBal
	EndingBalance *Money   `json:"endingBalance"`
	BalanceAsOf   *time.Time `json:"balanceAsOf"`

	// The Chart of Accounts entry this statement belongs to.
	// Set during OFX import by matching AccountID+BankID to an existing ChartAccount,
	// or auto-creating a new one (ASSET type) if no match is found.
	// Nullable so legacy statements without a linked account remain valid.
	ChartAccountID *uint         `json:"chartAccountId"`
	ChartAccount   *ChartAccount `gorm:"foreignKey:ChartAccountID" json:"chartAccount"`

	// A statement contains many transactions
	Transactions []BankTransaction `gorm:"foreignKey:BankStatementID" json:"transactions"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// BankTransaction represents each individual transaction line from a bank statement.
type BankTransaction struct {
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`

	IsManual bool `gorm:"default:false" json:"isManual"`

	// Nullable so manually created transactions don't need to belong to an imported statement.
	BankStatementID *uint `gorm:"index" json:"bankStatementId"`

	// The BANK/CREDIT-CARD account this transaction moved through (ASSET or LIABILITY).
	// Denormalized from the parent BankStatement's ChartAccountID for fast per-account
	// filtering without a JOIN to bank_statements. Set during OFX import alongside the statement.
	// Nullable for backward compatibility and manual transactions without an assigned account.
	ChartAccountID *uint         `gorm:"uniqueIndex:idx_bt_account_fitid_unique,priority:1" json:"chartAccountId"`
	ChartAccount   *ChartAccount `gorm:"foreignKey:ChartAccountID" json:"chartAccount"`

	// The CATEGORY this transaction is booked under (EXPENSE or REVENUE account).
	// Kept separate from ChartAccountID because a bank transaction has two sides:
	// where the money moved (above) and what it was for (this). Linked expenses must
	// agree with this category, except on split transactions (several linked expenses).
	CategoryAccountID *uint         `gorm:"index" json:"categoryAccountId"`
	Category          *ChartAccount `gorm:"foreignKey:CategoryAccountID" json:"category"`

	// The actual transaction data
	Date            time.Time `gorm:"not null;index" json:"date"`
	Description     string    `json:"description"`
	RawDescription  string    `gorm:"column:raw_description;default:''" json:"rawDescription,omitempty"`
	Amount          Money     `json:"amount"`
	TransactionType string    `json:"transactionType"` // e.g. "DEBIT" or "DEP"

	// Bank's unique ID for the transaction, scoped per ChartAccountID via composite unique index.
	FITID string `gorm:"column:fit_id;uniqueIndex:idx_bt_account_fitid_unique,priority:2;not null" json:"fitId"`

	// Optional paired transfer transaction (for 2-legged inter-account transfers & credit card bill payoffs)
	PairedTransactionID *uint `gorm:"column:paired_transaction_id;index" json:"pairedTransactionId,omitempty"`

	// Formal bank statement reconciliation tracking
	ClearedStatus         string `gorm:"column:cleared_status;default:'UNRECONCILED'" json:"clearedStatus,omitempty"` // UNRECONCILED, CLEARED, RECONCILED
	ReconciledStatementID *uint  `gorm:"column:reconciled_statement_id;index" json:"reconciledStatementId,omitempty"`

	// Direct splits when no receipt (Expense) is attached (e.g. loan principal + interest split)
	DirectSplits []BankTransactionSplit `gorm:"foreignKey:BankTransactionID;constraint:OnDelete:CASCADE" json:"directSplits,omitempty"`

	// Computed inherited line items from attached Expenses / Invoices (or DirectSplits when unlinked)
	InheritedLineItems []InheritedLineItem `gorm:"-" json:"inheritedLineItems,omitempty"`
	UnallocatedAmount  Money               `gorm:"-" json:"unallocatedAmount,omitempty"`
	JournalEntries     []JournalEntry      `gorm:"-" json:"journalEntries,omitempty"`

	Expenses []Expense `gorm:"many2many:expense_bank_transactions;" json:"expenses"`

	AllocationStatus     string     `gorm:"column:allocation_status" json:"allocationStatus"`
	LedgerStatus         string     `gorm:"column:ledger_status;default:'POSTED'" json:"ledgerStatus,omitempty"`
	ReconciliationStatus string     `gorm:"-" json:"reconciliationStatus,omitempty"`
	LinkStatus           string     `gorm:"-" json:"linkStatus,omitempty"`
	ReviewStatus         string     `json:"reviewStatus"`    // PENDING, APPROVED, IGNORED, WARNINGS_IGNORED, DELETED
	ExclusionReason      string     `json:"exclusionReason"` // DUPLICATE, PERSONAL, OTHER, CLOSED_PERIOD (set when excluded)
	ExclusionNote        string     `json:"exclusionNote"`
	HasSuggestions       bool       `json:"hasSuggestions"`
	Notes                string     `json:"notes"` // Free-text memo/annotation field
	DeletedAt            *time.Time `gorm:"column:deleted_at;index" json:"deletedAt,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// BankTransactionSplit represents a direct split line on a receipt-less BankTransaction
// (for example, splitting a -$1,200 loan payment into $1,000 Principal [2510] and $200 Interest [5710]).
type BankTransactionSplit struct {
	ID                uint          `gorm:"primaryKey;autoIncrement" json:"id"`
	BankTransactionID uint          `gorm:"column:bank_transaction_id;not null;index" json:"bankTransactionId"`
	LineOrder         int           `gorm:"column:line_order;default:0" json:"lineOrder"`
	Description       string        `json:"description"`
	Amount            Money         `gorm:"not null;default:0" json:"amount"`
	IsPersonal        bool          `gorm:"column:is_personal;default:false" json:"isPersonal"`
	ChartAccountID    *uint         `gorm:"column:chart_account_id;index" json:"chartAccountId"`
	ChartAccount      *ChartAccount `gorm:"foreignKey:ChartAccountID" json:"chartAccount,omitempty"`
	Notes             string        `json:"notes"`
	CreatedAt         time.Time     `json:"createdAt"`
	UpdatedAt         time.Time     `json:"updatedAt"`
}

// InheritedLineItem represents an effective categorized line item on a BankTransaction,
// inherited from attached ExpenseLineItems / InvoiceLineItems or from DirectSplits.
type InheritedLineItem struct {
	SourceType        string        `json:"sourceType"` // "EXPENSE_LINE", "INVOICE_LINE", "DIRECT_SPLIT", "UNALLOCATED", "TRANSFER"
	SourceParentID    *uint         `json:"sourceParentId,omitempty"`
	SourceLineID      *uint         `json:"sourceLineId,omitempty"`
	VendorOrClient    string        `json:"vendorOrClient,omitempty"`
	Description       string        `json:"description"`
	Quantity          float64       `json:"quantity,omitempty"`
	PreTaxAmount      Money         `json:"preTaxAmount,omitempty"`
	AllocatedTax      Money         `json:"allocatedTax,omitempty"`
	AllocatedTip      Money         `json:"allocatedTip,omitempty"`
	AllocatedDiscount Money         `json:"allocatedDiscount,omitempty"`
	Amount            Money         `json:"amount"`
	IsPersonal        bool          `json:"isPersonal,omitempty"`
	IsUnknownItem     bool          `json:"isUnknownItem,omitempty"`
	ChartAccountID    *uint         `json:"chartAccountId,omitempty"`
	ChartAccount      *ChartAccount `json:"chartAccount,omitempty"`
}

func (b *BankTransaction) AfterFind(tx *gorm.DB) (err error) {
	b.ReconciliationStatus = b.AllocationStatus
	b.LinkStatus = b.AllocationStatus
	return
}
