package models

import "time"

// LoanAccount tracks a term loan or line of credit (2510/2030) and its principal/interest amortization schedule.
type LoanAccount struct {
	ID                    uint               `gorm:"primaryKey;autoIncrement" json:"id"`
	LoanNumber            string             `gorm:"column:loan_number;size:50;uniqueIndex" json:"loanNumber"`
	Name                  string             `gorm:"size:255;not null" json:"name"`
	LenderName            string             `gorm:"column:lender_name;size:255" json:"lenderName"`
	ChartAccountID        uint               `gorm:"column:chart_account_id;not null;index" json:"chartAccountId"` // Liability account (e.g. 2510 Bank Loan)
	ChartAccount          *ChartAccount      `gorm:"foreignKey:ChartAccountID" json:"chartAccount,omitempty"`
	InterestAccountID     uint               `gorm:"column:interest_account_id;not null;index" json:"interestAccountId"` // Expense account (e.g. 5710 Interest Expense)
	InterestAccount       *ChartAccount      `gorm:"foreignKey:InterestAccountID" json:"interestAccount,omitempty"`
	PaymentBankAccountID  *uint              `gorm:"column:payment_bank_account_id;index" json:"paymentBankAccountId,omitempty"`
	PaymentBankAccount    *ChartAccount      `gorm:"foreignKey:PaymentBankAccountID" json:"paymentBankAccount,omitempty"`
	OriginalPrincipal     Money              `gorm:"column:original_principal;not null;default:0" json:"originalPrincipal"`
	RemainingPrincipal    Money              `gorm:"column:remaining_principal;not null;default:0" json:"remainingPrincipal"`
	AnnualInterestRateBps int                `gorm:"column:annual_interest_rate_bps;default:0" json:"annualInterestRateBps"` // 650 = 6.50%
	TermMonths            int                `gorm:"column:term_months;not null;default:12" json:"termMonths"`
	StartDate             time.Time          `gorm:"column:start_date;not null" json:"startDate"`
	FirstPaymentDate      time.Time          `gorm:"column:first_payment_date;not null" json:"firstPaymentDate"`
	MonthlyPayment        Money              `gorm:"column:monthly_payment;not null;default:0" json:"monthlyPayment"`
	Status                string             `gorm:"size:30;not null;default:'ACTIVE'" json:"status"` // ACTIVE | PAID_OFF
	Notes                 string             `gorm:"type:text" json:"notes"`
	ScheduleLines         []LoanScheduleLine `gorm:"foreignKey:LoanID;constraint:OnDelete:CASCADE" json:"scheduleLines,omitempty"`
	CreatedAt             time.Time          `json:"createdAt"`
	UpdatedAt             time.Time          `json:"updatedAt"`
}

// LoanScheduleLine represents one scheduled monthly loan payment split between Principal and Interest.
type LoanScheduleLine struct {
	ID                uint       `gorm:"primaryKey;autoIncrement" json:"id"`
	LoanID            uint       `gorm:"column:loan_id;not null;index" json:"loanId"`
	PaymentNumber     int        `gorm:"column:payment_number;not null" json:"paymentNumber"`
	DueDate           time.Time  `gorm:"column:due_date;not null;index" json:"dueDate"`
	BeginningBalance  Money      `gorm:"column:beginning_balance;not null;default:0" json:"beginningBalance"`
	PaymentAmount     Money      `gorm:"column:payment_amount;not null;default:0" json:"paymentAmount"`
	PrincipalAmount   Money      `gorm:"column:principal_amount;not null;default:0" json:"principalAmount"`
	InterestAmount    Money      `gorm:"column:interest_amount;not null;default:0" json:"interestAmount"`
	EndingBalance     Money      `gorm:"column:ending_balance;not null;default:0" json:"endingBalance"`
	Status            string     `gorm:"size:20;not null;default:'SCHEDULED'" json:"status"` // SCHEDULED | PAID | SKIPPED
	BankTransactionID *uint      `gorm:"column:bank_transaction_id;index" json:"bankTransactionId,omitempty"`
	JournalEntryID    *uint      `gorm:"column:journal_entry_id;index" json:"journalEntryId,omitempty"`
	PaidDate          *time.Time `gorm:"column:paid_date" json:"paidDate,omitempty"`
}
