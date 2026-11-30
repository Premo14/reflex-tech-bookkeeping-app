package models

import "time"

// BillPayment records an Accounts Payable settlement against one or more UNPAID/PARTIALLY_PAID Vendor Bills.
type BillPayment struct {
	ID                uint                    `gorm:"primaryKey;autoIncrement" json:"id"`
	PaymentNumber     string                  `gorm:"column:payment_number;size:50;uniqueIndex" json:"paymentNumber"`
	VendorID          *uint                   `gorm:"column:vendor_id;index" json:"vendorId,omitempty"`
	Vendor            *Vendor                 `gorm:"foreignKey:VendorID" json:"vendor,omitempty"`
	VendorName        string                  `gorm:"column:vendor_name;size:255" json:"vendorName"`
	PaymentAccountID  uint                    `gorm:"column:payment_account_id;not null;index" json:"paymentAccountId"`
	PaymentAccount    *ChartAccount           `gorm:"foreignKey:PaymentAccountID" json:"paymentAccount,omitempty"`
	BankTransactionID *uint                   `gorm:"column:bank_transaction_id;index" json:"bankTransactionId,omitempty"`
	PaidDate          time.Time               `gorm:"column:paid_date;not null" json:"paidDate"`
	TotalPaid         Money                   `gorm:"column:total_paid;not null;default:0" json:"totalPaid"`
	DiscountTaken     Money                   `gorm:"column:discount_taken;default:0" json:"discountTaken"`
	PaymentMethod     string                  `gorm:"column:payment_method;size:40;default:'ACH'" json:"paymentMethod"` // ACH, CHECK, CARD, CASH, WIRE
	CheckNumber       string                  `gorm:"column:check_number;size:50" json:"checkNumber,omitempty"`
	Notes             string                  `gorm:"type:text" json:"notes"`
	Status            string                  `gorm:"size:30;not null;default:'POSTED'" json:"status"` // POSTED, VOIDED
	Allocations       []BillPaymentAllocation `gorm:"foreignKey:BillPaymentID;constraint:OnDelete:CASCADE" json:"allocations"`
	CreatedAt         time.Time               `json:"createdAt"`
	UpdatedAt         time.Time               `json:"updatedAt"`
}

// BillPaymentAllocation links a BillPayment to an individual Expense (Vendor Bill) with exact integer-cent allocation.
type BillPaymentAllocation struct {
	ID              uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	BillPaymentID   uint      `gorm:"column:bill_payment_id;not null;index" json:"billPaymentId"`
	ExpenseID       uint      `gorm:"column:expense_id;not null;index" json:"expenseId"`
	Expense         *Expense  `gorm:"foreignKey:ExpenseID" json:"expense,omitempty"`
	AmountApplied   Money     `gorm:"column:amount_applied;not null;default:0" json:"amountApplied"`
	DiscountApplied Money     `gorm:"column:discount_applied;default:0" json:"discountApplied"`
	CreatedAt       time.Time `json:"createdAt"`
}
