package models

import "time"

// CsvMappingProfile stores a reusable bank/spreadsheet column mapping for .csv/.xlsx imports.
type CsvMappingProfile struct {
	ID                uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Name              string    `gorm:"size:120;not null" json:"name"`
	Institution       string    `gorm:"size:120;index" json:"institution"`
	ChartAccountID    *uint     `gorm:"column:chart_account_id;index" json:"chartAccountId,omitempty"`
	HeaderSignature   string    `gorm:"column:header_signature;size:64;index" json:"headerSignature"`
	DateColumn        string    `gorm:"column:date_column;size:80;not null" json:"dateColumn"`
	DescriptionColumn string    `gorm:"column:description_column;size:80;not null" json:"descriptionColumn"`
	AmountColumn      string    `gorm:"column:amount_column;size:80" json:"amountColumn"`
	DebitColumn       string    `gorm:"column:debit_column;size:80" json:"debitColumn"`
	CreditColumn      string    `gorm:"column:credit_column;size:80" json:"creditColumn"`
	MemoColumn        string    `gorm:"column:memo_column;size:80" json:"memoColumn"`
	FitIdColumn       string    `gorm:"column:fit_id_column;size:80" json:"fitIdColumn"`
	DateFormat        string    `gorm:"column:date_format;size:40" json:"dateFormat"`
	InvertSign        bool      `gorm:"column:invert_sign;default:false" json:"invertSign"`
	SkipHeaderRows    int       `gorm:"column:skip_header_rows;default:0" json:"skipHeaderRows"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}
