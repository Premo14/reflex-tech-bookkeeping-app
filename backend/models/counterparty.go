package models

import "time"

// Vendor represents a supplier or 1099 contractor master record.
type Vendor struct {
	ID                   uint          `gorm:"primaryKey;autoIncrement" json:"id"`
	Name                 string        `gorm:"size:255;uniqueIndex;not null" json:"name"`
	LegalName            string        `gorm:"size:255" json:"legalName"`
	Email                string        `gorm:"size:255" json:"email"`
	Phone                string        `gorm:"size:50" json:"phone"`
	Address              string        `gorm:"type:text" json:"address"`
	DefaultTerms         string        `gorm:"size:50;default:'Net 30'" json:"defaultTerms"`
	DefaultAccountID     *uint         `gorm:"column:default_account_id;index" json:"defaultAccountId,omitempty"`
	DefaultAccount       *ChartAccount `gorm:"foreignKey:DefaultAccountID" json:"defaultAccount,omitempty"`
	Is1099Eligible       bool          `gorm:"column:is_1099_eligible;default:false" json:"is1099Eligible"`
	EntityClassification string        `gorm:"column:entity_classification;size:40;default:'INDIVIDUAL'" json:"entityClassification"` // INDIVIDUAL, SOLE_PROP, LLC, S_CORP, C_CORP, PARTNERSHIP
	W9Status             string        `gorm:"column:w9_status;size:30;default:'MISSING'" json:"w9Status"`                          // MISSING, ON_FILE, EXEMPT
	TINLast4             string        `gorm:"column:tin_last4;size:10" json:"tinLast4"`
	W9DocumentURI        string        `gorm:"column:w9_document_uri;type:text" json:"w9DocumentUri"`
	Notes                string        `gorm:"type:text" json:"notes"`
	Active               bool          `gorm:"default:true" json:"active"`
	OpenBalance          Money         `gorm:"-" json:"openBalance"`
	CreatedAt            time.Time     `json:"createdAt"`
	UpdatedAt            time.Time     `json:"updatedAt"`
}

// Customer represents a client / customer master record for Accounts Receivable and Retainers.
type Customer struct {
	ID                  uint          `gorm:"primaryKey;autoIncrement" json:"id"`
	Name                string        `gorm:"size:255;uniqueIndex;not null" json:"name"`
	CompanyName         string        `gorm:"column:company_name;size:255" json:"companyName"`
	Email               string        `gorm:"size:255" json:"email"`
	Phone               string        `gorm:"size:50" json:"phone"`
	BillingAddress      string        `gorm:"type:text" json:"billingAddress"`
	ShippingAddress     string        `gorm:"column:shipping_address;type:text" json:"shippingAddress"`
	DefaultTerms        string        `gorm:"size:50;default:'Net 30'" json:"defaultTerms"`
	DefaultAccountID    *uint         `gorm:"column:default_account_id;index" json:"defaultAccountId,omitempty"`
	DefaultAccount      *ChartAccount `gorm:"foreignKey:DefaultAccountID" json:"defaultAccount,omitempty"`
	IsTaxExempt         bool          `gorm:"column:is_tax_exempt;default:false" json:"isTaxExempt"`
	TaxExemptionCertURI string        `gorm:"column:tax_exemption_cert_uri;type:text" json:"taxExemptionCertUri"`
	TaxExemptionNotes   string        `gorm:"column:tax_exemption_notes;type:text" json:"taxExemptionNotes"`
	Notes               string        `gorm:"type:text" json:"notes"`
	Active              bool          `gorm:"default:true" json:"active"`
	OpenBalance         Money         `gorm:"-" json:"openBalance"`
	RetainerBalance     Money         `gorm:"-" json:"retainerBalance"`
	CreatedAt           time.Time     `json:"createdAt"`
	UpdatedAt           time.Time     `json:"updatedAt"`
}

// CustomerRetainer records an advance deposit / retainer received before revenue is earned (CR 2200 Deferred Revenue).
type CustomerRetainer struct {
	ID                uint                          `gorm:"primaryKey;autoIncrement" json:"id"`
	RetainerNumber    string                        `gorm:"column:retainer_number;size:50;uniqueIndex" json:"retainerNumber"`
	CustomerID        uint                          `gorm:"column:customer_id;not null;index" json:"customerId"`
	Customer          *Customer                     `gorm:"foreignKey:CustomerID" json:"customer,omitempty"`
	DepositAccountID  uint                          `gorm:"column:deposit_account_id;not null;index" json:"depositAccountId"`
	DepositAccount    *ChartAccount                 `gorm:"foreignKey:DepositAccountID" json:"depositAccount,omitempty"`
	BankTransactionID *uint                         `gorm:"column:bank_transaction_id;index" json:"bankTransactionId,omitempty"`
	ReceivedDate      time.Time                     `gorm:"column:received_date;not null" json:"receivedDate"`
	OriginalAmount    Money                         `gorm:"column:original_amount;not null;default:0" json:"originalAmount"`
	RemainingAmount   Money                         `gorm:"column:remaining_amount;not null;default:0" json:"remainingAmount"`
	PaymentMethod     string                        `gorm:"column:payment_method;size:40;default:'BANK'" json:"paymentMethod"`
	Status            string                        `gorm:"size:30;not null;default:'OPEN'" json:"status"` // OPEN, PARTIALLY_APPLIED, APPLIED, VOIDED
	Notes             string                        `gorm:"type:text" json:"notes"`
	Applications      []CustomerRetainerApplication `gorm:"foreignKey:RetainerID;constraint:OnDelete:CASCADE" json:"applications,omitempty"`
	CreatedAt         time.Time                     `json:"createdAt"`
	UpdatedAt         time.Time                     `json:"updatedAt"`
}

// CustomerRetainerApplication applies part or all of a CustomerRetainer to settle an issued Invoice (DR 2200 / CR 1100).
type CustomerRetainerApplication struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	RetainerID  uint      `gorm:"column:retainer_id;not null;index" json:"retainerId"`
	InvoiceID   uint      `gorm:"column:invoice_id;not null;index" json:"invoiceId"`
	AppliedDate time.Time `gorm:"column:applied_date;not null" json:"appliedDate"`
	Amount      Money     `gorm:"not null;default:0" json:"amount"`
	CreatedAt   time.Time `json:"createdAt"`
}
