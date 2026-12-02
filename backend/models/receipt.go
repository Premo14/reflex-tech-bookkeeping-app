package models

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

// Expense represents the parent header for a purchase/receipt or vendor bill.
// In double-entry accounting, Expense is a parent container in a 1-to-many relationship
// with ExpenseLineItem rows (where each line item carries its own ChartAccountID category).
type Expense struct {
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`

	// AI-extracted (or manually entered) header fields
	IsManual               bool       `gorm:"default:false" json:"isManual"`
	Timestamp              time.Time  `json:"timestamp"`
	VendorID               *uint      `gorm:"column:vendor_id;index" json:"vendorId,omitempty"`
	VendorRef              *Vendor    `gorm:"foreignKey:VendorID" json:"vendorRef,omitempty"`
	Vendor                 string     `json:"vendor"`
	RawVendor              string     `gorm:"column:raw_vendor;default:''" json:"rawVendor,omitempty"`
	Description            string     `json:"description"`
	Subtotal               Money      `gorm:"column:subtotal;default:0" json:"subtotal"`
	Amount                 Money      `json:"amount"`
	TaxAmount              Money      `json:"taxAmount"`
	TipAmount              Money      `gorm:"column:tip_amount;default:0" json:"tipAmount"`
	DiscountAmount         Money      `gorm:"column:discount_amount;default:0" json:"discountAmount"`
	AmountPaid             Money      `gorm:"column:amount_paid;default:0" json:"amountPaid"`
	BalanceDue             Money      `gorm:"column:balance_due;default:0" json:"balanceDue"`
	PaymentStatus          string     `gorm:"column:payment_status;default:'PAID'" json:"paymentStatus"` // "PAID", "UNPAID", "PARTIALLY_PAID"
	RecordType             string     `gorm:"column:record_type;size:20;default:'EXPENSE';index" json:"recordType"` // EXPENSE | BILL
	BillNumber             string     `gorm:"column:bill_number;size:60;index" json:"billNumber,omitempty"`
	ReferenceNumber        string     `gorm:"column:reference_number;size:80" json:"referenceNumber,omitempty"`
	IsOverdue              bool       `gorm:"-" json:"isOverdue"`
	DueDate                *time.Time `gorm:"column:due_date" json:"dueDate,omitempty"`
	PaidDate               *time.Time `gorm:"column:paid_date" json:"paidDate,omitempty"`
	CurrencyCode           string     `json:"currencyCode"`
	ExchangeRate           float64    `gorm:"column:exchange_rate;default:1" json:"exchangeRate,omitempty"`
	OriginalCurrencyAmount Money      `gorm:"column:original_currency_amount;default:0" json:"originalCurrencyAmount,omitempty"`
	Tender                 string     `json:"tender"` // "card", "cash", "check", "other"
	IsRefund               bool       `gorm:"column:is_refund;default:false" json:"isRefund"`
	BatchGroupID           string     `gorm:"column:batch_group_id;index" json:"batchGroupId,omitempty"`

	// Optional payment / settlement account when not yet linked to a bank transaction
	// (e.g. 1030 Cash on Hand, 2010 Accounts Payable, 2020 Credit Card, 3010 Owner's Capital).
	PaymentAccountID *uint         `gorm:"column:payment_account_id;index" json:"paymentAccountId,omitempty"`
	PaymentAccount   *ChartAccount `gorm:"foreignKey:PaymentAccountID" json:"paymentAccount,omitempty"`

	// Legacy header category column preserved for zero-data-loss migration into ExpenseLineItem rows.
	// In double-entry, all categories live on LineItems[].
	ChartAccountID *uint         `json:"chartAccountId,omitempty"`
	ChartAccount   *ChartAccount `gorm:"foreignKey:ChartAccountID" json:"chartAccount,omitempty"`

	// Child line items (1-to-many). Every Expense has 1..N ExpenseLineItems, and each line item has its own ChartAccountID.
	LineItems []ExpenseLineItem `gorm:"foreignKey:ExpenseID;constraint:OnDelete:CASCADE" json:"lineItems"`

	// Optional relational link to a Client Invoice (e.g. billable expenses / client receipts)
	InvoiceID *uint    `gorm:"index" json:"invoiceId"`
	Invoice   *Invoice `gorm:"foreignKey:InvoiceID;constraint:OnDelete:SET NULL" json:"invoice,omitempty"`

	// One expense can have multiple receipts (e.g. a multi-photo long receipt or photo + PDF)
	Receipts []Receipt `json:"receipts"`

	BankTransactions []BankTransaction `gorm:"many2many:expense_bank_transactions;" json:"bankTransactions"`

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

	// Computed General Ledger postings for DetailDrawer inspector
	JournalEntries []JournalEntry `gorm:"-" json:"journalEntries,omitempty"`
	AccrualHint    string         `gorm:"-" json:"accrualHint,omitempty"`
	CapexHint      string         `gorm:"-" json:"capexHint,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ExpenseLineItem represents a single purchased line item on an Expense receipt or vendor bill.
// In double-entry accounting, categories live on ExpenseLineItem rather than the parent Expense.
type ExpenseLineItem struct {
	ID                uint          `gorm:"primaryKey;autoIncrement" json:"id"`
	ExpenseID         uint          `gorm:"column:expense_id;not null;index" json:"expenseId"`
	LineOrder         int           `gorm:"column:line_order;default:0" json:"lineOrder"`
	Description       string        `gorm:"not null" json:"description"`
	RawDescription    string        `gorm:"column:raw_description;default:''" json:"rawDescription,omitempty"`
	Quantity          float64       `gorm:"default:1" json:"quantity"`
	UnitPrice         Money         `gorm:"column:unit_price;default:0" json:"unitPrice"`
	Amount            Money         `gorm:"not null;default:0" json:"amount"` // Pre-tax printed line amount
	IsTaxExempt       bool          `gorm:"column:is_tax_exempt;default:false" json:"isTaxExempt"`
	IsPersonal        bool          `gorm:"column:is_personal;default:false" json:"isPersonal"`
	IsUnknownItem     bool          `gorm:"column:is_unknown_item;default:false" json:"isUnknownItem"`
	AllocatedDiscount Money         `gorm:"column:allocated_discount;default:0" json:"allocatedDiscount"`
	AllocatedTax      Money         `gorm:"column:allocated_tax;default:0" json:"allocatedTax"`
	AllocatedTip      Money         `gorm:"column:allocated_tip;default:0" json:"allocatedTip"`
	TotalLineAmount   Money         `gorm:"column:total_line_amount;not null;default:0" json:"totalLineAmount"` // Amount - AllocatedDiscount + AllocatedTax + AllocatedTip
	TaxRateID         *uint         `gorm:"column:tax_rate_id;index" json:"taxRateId,omitempty"`
	TaxRate           *TaxRate      `gorm:"foreignKey:TaxRateID" json:"taxRate,omitempty"`
	ChartAccountID    *uint         `gorm:"column:chart_account_id;index" json:"chartAccountId"`
	ChartAccount      *ChartAccount `gorm:"foreignKey:ChartAccountID" json:"chartAccount,omitempty"`
	InvoiceID         *uint         `gorm:"column:invoice_id;index" json:"invoiceId,omitempty"`
	CreatedAt         time.Time     `json:"createdAt"`
	UpdatedAt         time.Time     `json:"updatedAt"`
}

func (e *Expense) AfterFind(tx *gorm.DB) (err error) {
	e.ReconciliationStatus = e.AllocationStatus
	e.LinkStatus = e.AllocationStatus
	if e.RecordType == "" {
		if e.PaymentStatus == "UNPAID" || e.PaymentStatus == "PARTIALLY_PAID" {
			e.RecordType = "BILL"
		} else {
			e.RecordType = "EXPENSE"
		}
	}
	todayUTC := time.Now().UTC().Truncate(24 * time.Hour)
	e.IsOverdue = (e.PaymentStatus == "UNPAID" || e.PaymentStatus == "PARTIALLY_PAID") &&
		e.DueDate != nil && e.DueDate.UTC().Truncate(24*time.Hour).Before(todayUTC) &&
		e.BalanceDue.Cents > 0
	if len(e.LineItems) > 0 {
		var sharedCatID *uint
		var sharedCat *ChartAccount
		allSame := true
		for i := range e.LineItems {
			li := &e.LineItems[i]
			if li.ChartAccountID == nil {
				allSame = false
				break
			}
			if sharedCatID == nil {
				sharedCatID = li.ChartAccountID
				sharedCat = li.ChartAccount
			} else if *sharedCatID != *li.ChartAccountID {
				allSame = false
				break
			}
		}
		if allSame && sharedCatID != nil {
			e.ChartAccountID = sharedCatID
			if sharedCat != nil {
				e.ChartAccount = sharedCat
			}
		}
	}
	// Phase 3 Accrual & IRS $2,500 CapEx Hints (computed non-destructively)
	descLower := strings.ToLower(e.Description + " " + e.Notes)
	for _, kw := range []string{"12 month", "12-month", "annual", "yearly", "policy term", "prepaid", "1 year", "one year"} {
		if strings.Contains(descLower, kw) && e.Amount.Abs().Cents >= 20000 {
			e.AccrualHint = "Multi-period term detected — consider amortizing over the service term via Prepaid Schedule (1400)."
			break
		}
	}
	isAlreadyCapex := e.ChartAccount != nil && (e.ChartAccount.Code == "1300" || e.ChartAccount.Code == "1400")
	if !isAlreadyCapex && !e.IsRefund && e.Amount.Abs().Cents >= 250000 {
		e.CapexHint = "Amount meets or exceeds the $2,500 IRS De Minimis Safe Harbor — consider capitalizing as a Fixed Asset (1300)?"
	}
	return
}

// Receipt represents a physical file on disk (image, pdf, etc).
type Receipt struct {
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`

	// Pointer because new uploads don't have an expense yet — the file processor
	// creates the Receipt record first, then links it to the Expense after AI extraction.
	ExpenseID *uint `gorm:"index" json:"expenseId"`
	Expense   *Expense `json:"expense,omitempty"`

	// File metadata
	DocumentURI      string  `gorm:"not null" json:"documentUri"`
	FileExt          string  `gorm:"not null" json:"fileExt"`
	FileHash         string  `gorm:"index" json:"fileHash"` // SHA256, indexed for duplicate detection while allowing shared receipts & re-upload after soft-delete
	OriginalFilename string  `gorm:"column:original_filename;size:255" json:"originalFilename,omitempty"`
	DocumentType     string  `gorm:"column:document_type;size:30;default:'RECEIPT';index" json:"documentType"` // RECEIPT | VENDOR_BILL | STATEMENT | W9 | OTHER
	ExtractionStatus string  `gorm:"column:extraction_status;size:30;default:'NEEDS_REVIEW';index" json:"extractionStatus"` // PENDING | EXTRACTING | NEEDS_REVIEW | APPROVED | LINKED | FAILED
	RawExtractedJSON string  `gorm:"column:raw_extracted_json;type:text" json:"rawExtractedJson,omitempty"`
	ConfidenceScore  float64 `gorm:"column:confidence_score;default:0" json:"confidenceScore"`
	Tags             string  `gorm:"column:tags;type:text" json:"tags,omitempty"`
	UploadedBy       string  `gorm:"column:uploaded_by;size:80;default:'Owner'" json:"uploadedBy"`
	FileSizeBytes    int64   `gorm:"column:file_size_bytes;default:0" json:"fileSizeBytes"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
