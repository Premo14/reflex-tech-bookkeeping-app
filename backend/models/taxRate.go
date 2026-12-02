package models

import "time"

// TaxRate defines a configurable sales/use tax jurisdiction rate that can be assigned
// to InvoiceLineItem or ExpenseLineItem rows and mapped to a specific TaxPayableAccountID.
type TaxRate struct {
	ID                  uint          `gorm:"primaryKey;autoIncrement" json:"id"`
	Name                string        `gorm:"size:120;not null" json:"name"`
	Code                string        `gorm:"size:40;uniqueIndex;not null" json:"code"`
	Jurisdiction        string        `gorm:"size:120;not null;index" json:"jurisdiction"`
	Agency              string        `gorm:"size:120" json:"agency"`
	RatePercent         float64       `gorm:"column:rate_percent;type:decimal(7,4);not null;default:0" json:"ratePercent"`
	IsCompound          bool          `gorm:"column:is_compound;default:false" json:"isCompound"`
	ComponentsJSON      string        `gorm:"column:components_json;type:text" json:"componentsJson,omitempty"`
	TaxPayableAccountID *uint         `gorm:"column:tax_payable_account_id;index" json:"taxPayableAccountId,omitempty"`
	TaxPayableAccount   *ChartAccount `gorm:"foreignKey:TaxPayableAccountID" json:"taxPayableAccount,omitempty"`
	TaxFormLine         string        `gorm:"column:tax_form_line;size:120" json:"taxFormLine,omitempty"`
	IsTaxExempt         bool          `gorm:"column:is_tax_exempt;default:false" json:"isTaxExempt"`
	Active              bool          `gorm:"default:true" json:"active"`
	CreatedAt           time.Time     `json:"createdAt"`
	UpdatedAt           time.Time     `json:"updatedAt"`
}
