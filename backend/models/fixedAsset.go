package models

import "time"

// FixedAsset tracks capital equipment, vehicles, furniture, leasehold improvements, and intangibles
// across both Book (GAAP SL / DDB) and Tax (MACRS / §179 / Bonus) depreciation schedules.
type FixedAsset struct {
	ID                       uint                          `gorm:"primaryKey;autoIncrement" json:"id"`
	AssetCode                string                        `gorm:"column:asset_code;size:50;uniqueIndex" json:"assetCode"`
	Name                     string                        `gorm:"size:255;not null" json:"name"`
	AssetClass               string                        `gorm:"column:asset_class;size:40;default:'EQUIPMENT'" json:"assetClass"` // EQUIPMENT | VEHICLE | FURNITURE | LEASEHOLD | INTANGIBLE
	SourceExpenseID          *uint                         `gorm:"column:source_expense_id;index" json:"sourceExpenseId,omitempty"`
	PurchaseDate             time.Time                     `gorm:"column:purchase_date;not null" json:"purchaseDate"`
	PlacedInServiceDate      time.Time                     `gorm:"column:placed_in_service_date;not null" json:"placedInServiceDate"`
	CostBasis                Money                         `gorm:"column:cost_basis;not null;default:0" json:"costBasis"`
	SalvageValue             Money                         `gorm:"column:salvage_value;default:0" json:"salvageValue"`
	BookMethod               string                        `gorm:"column:book_method;size:30;default:'STRAIGHT_LINE'" json:"bookMethod"` // STRAIGHT_LINE | DOUBLE_DECLINING
	BookUsefulLifeMonths     int                           `gorm:"column:book_useful_life_months;default:60" json:"bookUsefulLifeMonths"`
	TaxMethod                string                        `gorm:"column:tax_method;size:30;default:'MACRS_5YR'" json:"taxMethod"` // MACRS_5YR | MACRS_7YR | MACRS_15YR | SECTION_179 | BONUS | STRAIGHT_LINE
	Section179Amount         Money                         `gorm:"column:section_179_amount;default:0" json:"section179Amount"`
	BonusDeprPct             float64                       `gorm:"column:bonus_depr_pct;default:0" json:"bonusDeprPct"`
	AccumulatedBookDepr      Money                         `gorm:"column:accumulated_book_depr;default:0" json:"accumulatedBookDepr"`
	AccumulatedTaxDepr       Money                         `gorm:"column:accumulated_tax_depr;default:0" json:"accumulatedTaxDepr"`
	AssetAccountID           uint                          `gorm:"column:asset_account_id;not null;index" json:"assetAccountId"`
	AssetAccount             *ChartAccount                 `gorm:"foreignKey:AssetAccountID" json:"assetAccount,omitempty"`
	AccumDeprAccountID       uint                          `gorm:"column:accum_depr_account_id;not null;index" json:"accumDeprAccountId"`
	AccumDeprAccount         *ChartAccount                 `gorm:"foreignKey:AccumDeprAccountID" json:"accumDeprAccount,omitempty"`
	DeprExpenseAccountID     uint                          `gorm:"column:depr_expense_account_id;not null;index" json:"deprExpenseAccountId"`
	DeprExpenseAccount       *ChartAccount                 `gorm:"foreignKey:DeprExpenseAccountID" json:"deprExpenseAccount,omitempty"`
	Status                   string                        `gorm:"size:30;not null;default:'ACTIVE'" json:"status"` // ACTIVE | FULLY_DEPRECIATED | DISPOSED
	DisposalDate             *time.Time                    `gorm:"column:disposal_date" json:"disposalDate,omitempty"`
	DisposalProceeds         Money                         `gorm:"column:disposal_proceeds;default:0" json:"disposalProceeds"`
	DisposalDepositAccountID *uint                         `gorm:"column:disposal_deposit_account_id" json:"disposalDepositAccountId,omitempty"`
	DisposalJournalEntryID   *uint                         `gorm:"column:disposal_journal_entry_id" json:"disposalJournalEntryId,omitempty"`
	Notes                    string                        `gorm:"type:text" json:"notes"`
	DepreciationEntries      []FixedAssetDepreciationEntry `gorm:"foreignKey:FixedAssetID;constraint:OnDelete:CASCADE" json:"depreciationEntries,omitempty"`
	CreatedAt                time.Time                     `json:"createdAt"`
	UpdatedAt                time.Time                     `json:"updatedAt"`
}

// FixedAssetDepreciationEntry logs a monthly posted book & tax depreciation run for a FixedAsset.
type FixedAssetDepreciationEntry struct {
	ID             uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	FixedAssetID   uint      `gorm:"column:fixed_asset_id;not null;index" json:"fixedAssetId"`
	PeriodEndDate  time.Time `gorm:"column:period_end_date;not null;index" json:"periodEndDate"`
	BookAmount     Money     `gorm:"column:book_amount;not null;default:0" json:"bookAmount"`
	TaxAmount      Money     `gorm:"column:tax_amount;not null;default:0" json:"taxAmount"`
	JournalEntryID *uint     `gorm:"column:journal_entry_id;index" json:"journalEntryId,omitempty"`
	Status         string    `gorm:"size:20;not null;default:'POSTED'" json:"status"` // POSTED | REVERSED
	CreatedAt      time.Time `json:"createdAt"`
}
