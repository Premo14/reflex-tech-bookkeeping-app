package models

import "time"

/*
ChartAccount represents a single entry in the Chart of Accounts.

The COA uses a standard five-type structure:
  - ASSET     (1000–1999): Things the business owns — bank accounts, cash, receivables
  - LIABILITY (2000–2999): Things the business owes — payables, loans, credit cards
  - EQUITY    (3000–3999): Owner's stake — capital, retained earnings
  - REVENUE   (4000–4999): Money brought in — sales, service fees, interest
  - EXPENSE   (5000–5999): Costs to run the business — rent, payroll, utilities

Accounts can be nested via ParentID for grouping (e.g. a parent "5000 Operating Expenses"
with children "5010 Rent", "5020 Payroll"). Leaf accounts are where transactions are posted.

This is intentionally a single-entry COA. Each BankTransaction and Expense links to
one ChartAccount. Full double-entry journal entries (debit + credit pairs) can be layered
on top in a future phase without structural changes to this model.
*/
type ChartAccount struct {
	ID   uint   `gorm:"primaryKey;autoIncrement" json:"id"`
	Code string `gorm:"unique;not null" json:"code"` // e.g. "1010" — unique, user-editable

	Name string `gorm:"not null" json:"name"` // e.g. "Checking Account"

	// Type must be one of: ASSET, LIABILITY, EQUITY, REVENUE, EXPENSE
	Type string `gorm:"not null" json:"type"`

	// NormalBalance is "DEBIT" (for ASSET, EXPENSE, and contra-Liability/Equity/Revenue)
	// or "CREDIT" (for LIABILITY, EQUITY, REVENUE, and contra-Asset/Expense).
	NormalBalance string `gorm:"column:normal_balance;default:'DEBIT'" json:"normalBalance"`

	// IsContra indicates an account whose normal balance is opposite its parent Type
	// (e.g. 1350 Accumulated Depreciation, 3110 Owner's Draw, 4090 Returns & Allowances).
	IsContra bool `gorm:"column:is_contra;default:false" json:"isContra"`

	// SubType classifies the account's accounting role:
	// BANK, SAVINGS, CASH, CREDIT_CARD, LINE_OF_CREDIT, AR, AP, INVENTORY, FIXED_ASSET,
	// ACCUMULATED_DEPRECIATION, SALES_TAX_PAYABLE, ACCRUED_LIABILITY, LOAN, OWNER_CAPITAL,
	// OWNER_DRAW, RETAINED_EARNINGS, OPERATING_REVENUE, CONTRA_REVENUE, OTHER_INCOME,
	// COGS, OPERATING_EXPENSE, SUSPENSE.
	SubType string `gorm:"column:sub_type;default:''" json:"subType"`

	// Optional opening balance and as-of date for bootstrapping historical account balances.
	OpeningBalance     Money      `gorm:"column:opening_balance;default:0" json:"openingBalance"`
	OpeningBalanceDate *time.Time `gorm:"column:opening_balance_date" json:"openingBalanceDate,omitempty"`

	// Computed live General Ledger balance (populated by GET /api/accounts)
	Balance       Money `gorm:"-" json:"balance"`
	RollupBalance Money `gorm:"-" json:"rollupBalance"`

	// Optional parent for sub-account grouping.
	// nil = top-level account. Set = child of another ChartAccount.
	ParentID *uint         `json:"parentId"`
	Parent   *ChartAccount `gorm:"foreignKey:ParentID" json:"-"`

	Description  string  `json:"description"`                                               // free-text notes
	OfxAccountID *string `gorm:"column:ofx_account_id;index" json:"ofxAccountId,omitempty"` // background OFX account number for statement matching

	// Tax line mapping for Schedule C (Form 1040) / T2125
	// e.g. "Line 8 - Advertising", "Line 18 - Office expense", "Line 24b - Deductible meals (50%)"
	ScheduleCLine string `gorm:"column:schedule_c_line;default:''" json:"scheduleCLine"`

	// Soft-disable: inactive accounts can no longer receive new transactions
	// but their history is preserved.
	Active bool `json:"active"`

	// System/default accounts cannot be deleted, and their Type cannot be changed.
	IsDefault bool `gorm:"default:false" json:"isDefault"`

	// Control accounts (e.g. 1100 A/R, 2010 A/P) are managed by sub-ledgers and block
	// direct manual journal entries unless an explicit CPA override is supplied.
	IsControlAccount bool `gorm:"column:is_control_account;default:false" json:"isControlAccount"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// InferNormalBalance returns "DEBIT" or "CREDIT" based on the account Type and IsContra flag.
func InferNormalBalance(accountType string, isContra bool) string {
	isDebitType := accountType == "ASSET" || accountType == "EXPENSE"
	if isContra {
		isDebitType = !isDebitType
	}
	if isDebitType {
		return "DEBIT"
	}
	return "CREDIT"
}

// InferIsContra returns true for standard contra-account codes (1150, 1350, 3110, 4090).
func InferIsContra(code string) bool {
	switch code {
	case "1150", "1350", "3110", "4090":
		return true
	default:
		return false
	}
}

// InferIsControlAccount returns true for GL control accounts backed by sub-ledgers (1100 A/R, 2010 A/P).
func InferIsControlAccount(code string) bool {
	return code == "1100" || code == "2010"
}

// InferAccountSubType determines the canonical SubType for a ChartAccount by its code and type.
func InferAccountSubType(code, accountType string) string {
	switch code {
	case "1010":
		return "BANK"
	case "1020":
		return "SAVINGS"
	case "1030":
		return "CASH"
	case "1040", "1090":
		return "CLEARING"
	case "1100":
		return "AR"
	case "1150":
		return "ALLOWANCE_AR"
	case "1200":
		return "INVENTORY"
	case "1300":
		return "FIXED_ASSET"
	case "1350":
		return "ACCUMULATED_DEPRECIATION"
	case "1400":
		return "PREPAID_EXPENSE"
	case "1450":
		return "ACCRUED_REVENUE"
	case "2010":
		return "AP"
	case "2020":
		return "CREDIT_CARD"
	case "2030":
		return "LINE_OF_CREDIT"
	case "2050":
		return "ACCRUED_LIABILITY"
	case "2090":
		return "CLEARING"
	case "2100":
		return "ACCRUED_LIABILITY"
	case "2150":
		return "SALES_TAX_PAYABLE"
	case "2200":
		return "DEFERRED_REVENUE"
	case "2300":
		return "PAYROLL_LIABILITY"
	case "2510":
		return "LOAN"
	case "3010":
		return "OWNER_CAPITAL"
	case "3020":
		return "RETAINED_EARNINGS"
	case "3090":
		return "OPENING_EQUITY"
	case "3110":
		return "OWNER_DRAW"
	case "4090":
		return "CONTRA_REVENUE"
	case "4210", "4290":
		return "OTHER_INCOME"
	case "5000":
		return "COGS"
	case "5990":
		return "OPERATING_EXPENSE"
	case "9998", "9999":
		return "SUSPENSE"
	}
	if len(code) >= 2 {
		switch code[:2] {
		case "10":
			return "BANK"
		case "11":
			return "AR"
		case "12":
			return "INVENTORY"
		case "13":
			return "FIXED_ASSET"
		case "20":
			return "CREDIT_CARD"
		case "21":
			return "ACCRUED_LIABILITY"
		case "23":
			return "PAYROLL_LIABILITY"
		case "25":
			return "LOAN"
		case "30":
			return "OWNER_CAPITAL"
		case "31":
			return "OWNER_DRAW"
		case "40", "41":
			return "OPERATING_REVENUE"
		case "42":
			return "OTHER_INCOME"
		}
	}
	switch accountType {
	case "ASSET":
		return "OTHER_ASSET"
	case "LIABILITY":
		return "ACCRUED_LIABILITY"
	case "EQUITY":
		return "OWNER_CAPITAL"
	case "REVENUE":
		return "OPERATING_REVENUE"
	case "EXPENSE":
		return "OPERATING_EXPENSE"
	default:
		return "OPERATING_EXPENSE"
	}
}

// IsDepositoryOrCardSubType returns true if the account can hold a BankStatement or BankTransaction.
func (a *ChartAccount) IsDepositoryOrCardSubType() bool {
	if a == nil {
		return false
	}
	st := a.SubType
	if st == "" {
		st = InferAccountSubType(a.Code, a.Type)
	}
	switch st {
	case "BANK", "SAVINGS", "CASH", "CREDIT_CARD", "LINE_OF_CREDIT":
		return true
	default:
		return false
	}
}
