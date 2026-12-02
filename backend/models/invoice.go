package models

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
)

// Invoice represents a client invoice (parent container for InvoiceLineItem rows and InvoicePayment records).
type Invoice struct {
	ID                uint              `gorm:"primaryKey;autoIncrement" json:"id"`
	InvoiceNumber     string            `gorm:"size:50;not null;uniqueIndex" json:"invoiceNumber"`
	CustomerID        *uint             `gorm:"column:customer_id;index" json:"customerId,omitempty"`
	CustomerRef       *Customer         `gorm:"foreignKey:CustomerID" json:"customerRef,omitempty"`
	ClientName        string            `gorm:"size:255;not null" json:"clientName"`
	ClientEmail       string            `gorm:"size:255" json:"clientEmail"`
	ClientAddress     string            `gorm:"type:text" json:"clientAddress"`
	InvoiceType       string            `gorm:"column:invoice_type;size:30;default:'INVOICE'" json:"invoiceType,omitempty"` // INVOICE, CREDIT_MEMO
	RelatedInvoiceID  *uint             `gorm:"column:related_invoice_id;index" json:"relatedInvoiceId,omitempty"`
	CreditMemoAmount  Money             `gorm:"column:credit_memo_amount;default:0" json:"creditMemoAmount,omitempty"`
	WrittenOffAmount  Money             `gorm:"column:written_off_amount;default:0" json:"writtenOffAmount,omitempty"`
	WrittenOffDate    *time.Time        `gorm:"column:written_off_date" json:"writtenOffDate,omitempty"`
	IssueDate         time.Time         `gorm:"not null" json:"issueDate"`
	DueDate           time.Time         `gorm:"not null" json:"dueDate"`
	Items             string            `gorm:"type:text" json:"items"` // JSON-encoded mirror of LineItems for backwards compatibility
	LineItems         []InvoiceLineItem `gorm:"foreignKey:InvoiceID;constraint:OnDelete:CASCADE" json:"lineItems"`
	Payments          []InvoicePayment  `gorm:"foreignKey:InvoiceID;constraint:OnDelete:CASCADE" json:"payments,omitempty"`
	Subtotal          Money             `gorm:"not null;default:0" json:"subtotal"`
	TaxRate           float64           `gorm:"type:decimal(5,2);default:0" json:"taxRate"`
	TaxAmount         Money             `gorm:"default:0" json:"taxAmount"`
	TotalAmount       Money             `gorm:"not null;default:0" json:"totalAmount"`
	AmountPaid        Money             `gorm:"not null;default:0" json:"amountPaid"`
	BalanceDue        Money             `gorm:"not null;default:0" json:"balanceDue"`
	Notes             string            `gorm:"type:text" json:"notes"`
	PaymentTerms      string            `gorm:"size:100;default:'Net 30'" json:"paymentTerms"`
	Status            string            `gorm:"size:30;not null;default:'DRAFT'" json:"status"` // DRAFT, SENT, PARTIALLY_PAID, PAID, OVERDUE, VOID
	PaidDate          *time.Time        `json:"paidDate"`
	BankTransactionID *uint             `gorm:"index" json:"bankTransactionId"`
	BankTransaction   *BankTransaction  `gorm:"foreignKey:BankTransactionID" json:"bankTransaction"`
	CategoryAccountID *uint             `gorm:"index" json:"categoryAccountId,omitempty"`
	CategoryAccount   *ChartAccount     `gorm:"foreignKey:CategoryAccountID" json:"categoryAccount,omitempty"`
	DeclinedTxIDs     string            `gorm:"type:text" json:"-"` // Comma-wrapped bank tx IDs manually unmatched from this invoice
	LinkedExpenses    []Expense         `gorm:"foreignKey:InvoiceID" json:"linkedExpenses,omitempty"`
	LedgerStatus      string            `gorm:"column:ledger_status;default:'POSTED'" json:"ledgerStatus,omitempty"`
	ReviewStatus      string            `gorm:"size:30;default:'APPROVED'" json:"reviewStatus"` // PENDING, APPROVED, IGNORED, WARNINGS_IGNORED, DELETED
	ExclusionReason   string            `gorm:"size:50" json:"exclusionReason"`                 // DUPLICATE, PERSONAL, OTHER, CLOSED_PERIOD
	ExclusionNote     string            `gorm:"type:text" json:"exclusionNote"`
	DeletedAt         *time.Time        `gorm:"column:deleted_at;index" json:"deletedAt,omitempty"`
	JournalEntries    []JournalEntry    `gorm:"-" json:"journalEntries,omitempty"`
	CreatedAt         time.Time         `json:"createdAt"`
	UpdatedAt         time.Time         `json:"updatedAt"`
}

// InvoiceLineItem represents an individual billable line on a client Invoice.
// Each line item carries its own ChartAccountID (typically a 4xxx REVENUE account).
type InvoiceLineItem struct {
	ID                      uint          `gorm:"primaryKey;autoIncrement" json:"id,omitempty"`
	InvoiceID               uint          `gorm:"column:invoice_id;index" json:"invoiceId,omitempty"`
	LineOrder               int           `gorm:"column:line_order;default:0" json:"lineOrder"`
	Description             string        `json:"description"`
	Quantity                float64       `json:"quantity"`
	UnitPrice               float64       `json:"unitPrice"`
	DiscountPercent         float64       `gorm:"column:discount_percent;default:0" json:"discountPercent"`
	DiscountAmount          Money         `gorm:"column:discount_amount;default:0" json:"discountAmount"`
	Amount                  Money         `json:"amount"`
	IsTaxable               bool          `gorm:"column:is_taxable;default:true" json:"isTaxable"`
	TaxRateID               *uint         `gorm:"column:tax_rate_id;index" json:"taxRateId,omitempty"`
	TaxRate                 *TaxRate      `gorm:"foreignKey:TaxRateID" json:"taxRate,omitempty"`
	TaxAmount               Money         `gorm:"column:tax_amount;default:0" json:"taxAmount"`
	ChartAccountID          *uint         `gorm:"column:chart_account_id;index" json:"chartAccountId,omitempty"`
	ChartAccount            *ChartAccount `gorm:"foreignKey:ChartAccountID" json:"chartAccount,omitempty"`
	SourceExpenseLineItemID *uint         `gorm:"column:source_expense_line_item_id;index" json:"sourceExpenseLineItemId,omitempty"`
	CreatedAt               time.Time     `json:"createdAt,omitempty"`
	UpdatedAt               time.Time     `json:"updatedAt,omitempty"`
}

// InvoicePayment records an individual full or partial payment against an Invoice,
// supporting merchant processing fees (5810) and multiple installments.
type InvoicePayment struct {
	ID                uint             `gorm:"primaryKey;autoIncrement" json:"id"`
	InvoiceID         uint             `gorm:"column:invoice_id;not null;index" json:"invoiceId"`
	BankTransactionID *uint            `gorm:"column:bank_transaction_id;index" json:"bankTransactionId,omitempty"`
	BankTransaction   *BankTransaction `gorm:"foreignKey:BankTransactionID" json:"bankTransaction,omitempty"`
	DepositAccountID  *uint            `gorm:"column:deposit_account_id;index" json:"depositAccountId,omitempty"`
	DepositAccount    *ChartAccount    `gorm:"foreignKey:DepositAccountID" json:"depositAccount,omitempty"`
	JournalEntryID    *uint            `gorm:"column:journal_entry_id;index" json:"journalEntryId,omitempty"`
	PaidDate          time.Time        `gorm:"column:paid_date;not null" json:"paidDate"`
	GrossAmount       Money            `gorm:"column:gross_amount;not null;default:0" json:"grossAmount"`             // Amount credited to 1100 A/R
	FeeAmount         Money            `gorm:"column:fee_amount;default:0" json:"feeAmount"`                          // Amount debited to 5810 Merchant Fees
	NetDepositAmount  Money            `gorm:"column:net_deposit_amount;not null;default:0" json:"netDepositAmount"`  // Amount debited to DepositAccountID (1010/1030)
	PaymentMethod     string           `gorm:"column:payment_method;size:50;default:'BANK'" json:"paymentMethod"`
	Notes             string           `gorm:"type:text" json:"notes"`
	CreatedAt         time.Time        `json:"createdAt"`
	UpdatedAt         time.Time        `json:"updatedAt"`
}

func (inv *Invoice) AfterFind(tx *gorm.DB) (err error) {
	if len(inv.LineItems) > 0 && inv.Items == "" {
		if b, mErr := json.Marshal(inv.LineItems); mErr == nil {
			inv.Items = string(b)
		}
	} else if len(inv.LineItems) == 0 && inv.Items != "" {
		var parsed []InvoiceLineItem
		if uErr := json.Unmarshal([]byte(inv.Items), &parsed); uErr == nil && len(parsed) > 0 {
			for i := range parsed {
				if parsed[i].ChartAccountID == nil && inv.CategoryAccountID != nil {
					parsed[i].ChartAccountID = inv.CategoryAccountID
					parsed[i].ChartAccount = inv.CategoryAccount
				}
			}
			inv.LineItems = parsed
		}
	}
	if len(inv.LineItems) > 0 {
		var sharedID *uint
		var sharedAcc *ChartAccount
		allSame := true
		for i := range inv.LineItems {
			li := &inv.LineItems[i]
			if li.ChartAccountID == nil {
				allSame = false
				break
			}
			if sharedID == nil {
				sharedID = li.ChartAccountID
				sharedAcc = li.ChartAccount
			} else if *sharedID != *li.ChartAccountID {
				allSame = false
				break
			}
		}
		if allSame && sharedID != nil {
			inv.CategoryAccountID = sharedID
			if sharedAcc != nil {
				inv.CategoryAccount = sharedAcc
			}
		}
	}
	return
}
