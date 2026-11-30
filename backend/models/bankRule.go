package models

import "time"

const (
	RuleScopeBankFeed           = "BANK_FEED"
	RuleScopeTransactionExpense = "TRANSACTION_EXPENSE"
	RuleScopeExpenseLineItem    = "EXPENSE_LINE_ITEM"
)

// RuleSplitSpec defines one percentage allocation line for a Tier 2 split rule.
type RuleSplitSpec struct {
	ChartAccountID uint    `json:"chartAccountId"`
	Percentage     float64 `json:"percentage"`
	Description    string  `json:"description,omitempty"`
	IsPersonal     bool    `json:"isPersonal,omitempty"`
}

/*
BankRule defines an automated 3-tier rule evaluated across:
  1. BANK_FEED (OFX/QFX/QBO/CSV statement account resolution & normalization)
  2. TRANSACTION_EXPENSE (BankTransaction & Expense merchant normalization, categorization, splits, transfers, personal draw)
  3. EXPENSE_LINE_ITEM (Per-line item cleanup, categorization, personal/tax-exempt flags on ExpenseLineItems)

Rules are evaluated in order of Priority ASC (lower numbers run first).
*/
type BankRule struct {
	ID        uint   `gorm:"primaryKey;autoIncrement" json:"id"`
	Name      string `gorm:"not null" json:"name"`
	Priority  int    `gorm:"default:0;index" json:"priority"`
	Active    bool   `gorm:"default:true" json:"active"`

	// 3-tier scope & chaining behavior
	RuleScope        string `gorm:"column:rule_scope;default:'TRANSACTION_EXPENSE';index" json:"ruleScope"`
	IsDefault        bool   `gorm:"column:is_default;default:false" json:"isDefault"`
	ContinueMatching bool   `gorm:"column:continue_matching;default:false" json:"continueMatching"`

	// Match logic: "AND" (all conditions must match) or "OR" (at least one matches)
	MatchLogic string `gorm:"default:'AND'" json:"matchLogic"`

	// JSON-serialized array of RuleCondition structs
	ConditionsJSON string `gorm:"type:text;not null" json:"conditions"`

	// Tier 1: BANK_FEED actions
	TargetChartAccountID  *uint         `gorm:"column:target_chart_account_id;index" json:"targetChartAccountId,omitempty"`
	TargetChartAccount    *ChartAccount `gorm:"foreignKey:TargetChartAccountID" json:"targetChartAccount,omitempty"`
	NormalizedAccountName string        `gorm:"column:normalized_account_name;default:''" json:"normalizedAccountName,omitempty"`
	InvertCSVSign         bool          `gorm:"column:invert_csv_sign;default:false" json:"invertCsvSign"`

	// Tier 2: TRANSACTION_EXPENSE target & actions
	TargetRecordType  string        `gorm:"column:target_record_type;default:'BOTH'" json:"targetRecordType"` // BOTH | TRANSACTION | EXPENSE
	CategoryAccountID *uint         `gorm:"index" json:"categoryAccountId"`
	CategoryAccount   *ChartAccount `gorm:"foreignKey:CategoryAccountID" json:"categoryAccount,omitempty"`
	RenamedVendor     string        `json:"renamedVendor"`
	VendorID          *uint         `gorm:"column:vendor_id;index" json:"vendorId,omitempty"`
	VendorRef         *Vendor       `gorm:"foreignKey:VendorID" json:"vendorRef,omitempty"`
	IsTransfer        bool          `gorm:"column:is_transfer;default:false" json:"isTransfer"`
	TransferAccountID *uint         `gorm:"column:transfer_account_id;index" json:"transferAccountId,omitempty"`
	TransferAccount   *ChartAccount `gorm:"foreignKey:TransferAccountID" json:"transferAccount,omitempty"`
	SplitsJSON        string        `gorm:"column:splits_json;type:text;default:''" json:"splits,omitempty"`
	MarkPersonalDraw  bool          `gorm:"column:mark_personal_draw;default:false" json:"markPersonalDraw"`

	// Tier 3: EXPENSE_LINE_ITEM target & actions
	VendorFilter       string `gorm:"column:vendor_filter;default:''" json:"vendorFilter,omitempty"`
	NormalizedItemName string `gorm:"column:normalized_item_name;default:''" json:"normalizedItemName,omitempty"`
	MarkLinePersonal   bool   `gorm:"column:mark_line_personal;default:false" json:"markLinePersonal"`
	MarkLineTaxExempt  bool   `gorm:"column:mark_line_tax_exempt;default:false" json:"markLineTaxExempt"`

	// Action flags
	AutoConfirm     bool   `gorm:"default:false" json:"autoConfirm"` // Mark review status as APPROVED
	AutoExclude     bool   `gorm:"default:false" json:"autoExclude"` // Mark review status as IGNORED
	ExclusionReason string `json:"exclusionReason"`                  // PERSONAL, DUPLICATE, OTHER
	Notes           string `json:"notes"`                            // Append note/memo

	// Usage tracking
	ApplyCount    int        `gorm:"default:0" json:"applyCount"`
	LastAppliedAt *time.Time `json:"lastAppliedAt"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// EffectiveScope returns the canonical rule scope, defaulting legacy empty values to TRANSACTION_EXPENSE.
func (r BankRule) EffectiveScope() string {
	switch r.RuleScope {
	case RuleScopeBankFeed, RuleScopeTransactionExpense, RuleScopeExpenseLineItem:
		return r.RuleScope
	default:
		return RuleScopeTransactionExpense
	}
}

type RuleCondition struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
}
