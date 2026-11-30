package utils

import (
	"math"
	"os"
	"path/filepath"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"
	"testing"
	"time"
)

func TestParseCSVDate(t *testing.T) {
	tests := []struct {
		input    string
		expected string
		wantErr  bool
	}{
		{"2026-08-15", "2026-08-15", false},
		{"08/15/2026", "2026-08-15", false},
		{"8/15/2026", "2026-08-15", false},
		{"08-15-2026", "2026-08-15", false},
		{"2026/08/15", "2026-08-15", false},
		{"2026-08-15T14:30:00Z", "2026-08-15", false},
		{"invalid-date", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseCSVDate(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseCSVDate(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr {
				formatted := got.Format("2006-01-02")
				if formatted != tt.expected {
					t.Errorf("parseCSVDate(%q) = %s, expected %s", tt.input, formatted, tt.expected)
				}
			}
		})
	}
}

func TestCleanCSVAmount(t *testing.T) {
	tests := []struct {
		input    string
		expected float64
		wantErr  bool
	}{
		{"$1,234.56", 1234.56, false},
		{"-$50.25", -50.25, false},
		{"($75.00)", -75.00, false},
		{"100", 100.0, false},
		{"", 0, false},
		{"(12.34)", -12.34, false},
		{"  $ 99.99  ", 99.99, false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := cleanCSVAmount(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("cleanCSVAmount(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr {
				if math.Abs(got-tt.expected) > 0.001 {
					t.Errorf("cleanCSVAmount(%q) = %f, expected %f", tt.input, got, tt.expected)
				}
			}
		})
	}
}

func TestGenerateDeterministicFITID(t *testing.T) {
	d1 := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)

	// 1. Invariance across multiple runs
	id1 := GenerateCSVFitID(d1, "GITHUB INC", -20.00, 1, 1010)
	id2 := GenerateCSVFitID(d2, "github inc ", -20.00, 1, 1010)
	if id1 != id2 {
		t.Errorf("Expected identical FITID regardless of casing/trailing space, got %s vs %s", id1, id2)
	}

	// 2. Same-day occurrence disambiguation
	idFirstOccurrence := GenerateCSVFitID(d1, "UBER TRIP", -15.50, 1, 1010)
	idSecondOccurrence := GenerateCSVFitID(d1, "UBER TRIP", -15.50, 2, 1010)
	if idFirstOccurrence == idSecondOccurrence {
		t.Errorf("Expected distinct FITIDs for multiple occurrences on same day, got %s", idFirstOccurrence)
	}

	// 3. Account-scoping disambiguation
	idChecking := GenerateCSVFitID(d1, "AMAZON.COM", -49.99, 1, 1)   // Account 1 (Checking)
	idCreditCard := GenerateCSVFitID(d1, "AMAZON.COM", -49.99, 1, 8) // Account 8 (Credit Card)
	if idChecking == idCreditCard {
		t.Errorf("Expected distinct FITIDs across different accounts, got %s", idChecking)
	}

	// 4. Proper prefix format
	if len(id1) < 10 || id1[:4] != "CSV-" {
		t.Errorf("Expected FITID to have 'CSV-' prefix, got %s", id1)
	}
}

func TestParseCSVDate_AdditionalFormats(t *testing.T) {
	tests := []struct {
		input    string
		expected string
		wantErr  bool
	}{
		{"15/08/2026", "2026-08-15", false},
		{"8/15/2026", "2026-08-15", false},
		{"1-2-2006", "2006-01-02", false},
		{"2006-01-02 15:04:05", "2006-01-02", false},
		{"2026-08-15T14:30:00-05:00", "2026-08-15", false},
		{"01/15/24", "2024-01-15", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseCSVDate(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseCSVDate(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr {
				formatted := got.Format("2006-01-02")
				if formatted != tt.expected {
					t.Errorf("parseCSVDate(%q) = %s, expected %s", tt.input, formatted, tt.expected)
				}
			}
		})
	}
}

func TestCleanCSVAmount_AdditionalCases(t *testing.T) {
	tests := []struct {
		input    string
		expected float64
		wantErr  bool
	}{
		{"$1,000,000.00", 1000000.00, false},
		{"(999.99)", -999.99, false},
		{"€1,234.56", 1234.56, false},
		{"99.99", 99.99, false},
		{"-42.00", -42.00, false},
		{"$00123.45", 123.45, false},
		{"-", 0.0, true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := cleanCSVAmount(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("cleanCSVAmount(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.expected {
				t.Errorf("cleanCSVAmount(%q) = %f, expected %f", tt.input, got, tt.expected)
			}
		})
	}
}

func TestGenerateCSVFitID_Determinism(t *testing.T) {
	d := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)

	results := make(map[string]bool)
	for i := 0; i < 10; i++ {
		id := GenerateCSVFitID(d, "UBER TRIP", -20.00, 1, 1010)
		results[id] = true
	}
	if len(results) != 1 {
		t.Errorf("expected 1 unique FITID across 10 runs, got %d", len(results))
	}

	id1 := GenerateCSVFitID(d, "UBER TRIP", -20.00, 1, 1010)
	id3 := GenerateCSVFitID(d, "UBER TRIP", -20.00, 3, 1010)
	if id1 == id3 {
		t.Error("different occurrence indices should produce different FITIDs")
	}

	idA := GenerateCSVFitID(d, "UBER TRIP", -20.00, 1, 1010)
	idB := GenerateCSVFitID(d, "UBER TRIP", -25.00, 1, 1010)
	if idA == idB {
		t.Error("different amounts should produce different FITIDs")
	}
}

func TestGenerateCSVFitID_IntCentDeterminism(t *testing.T) {
	d := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)

	// Verify that amounts that look close in float64 produce the same FITID
	// because we now use integer cents.
	id1 := GenerateCSVFitID(d, "UBER TRIP", -20.00, 1, 1010)
	id2 := GenerateCSVFitID(d, "UBER TRIP", -20.0000001, 1, 1010)
	if id1 != id2 {
		t.Errorf("FITIDs should match for amounts within cent precision: %s vs %s", id1, id2)
	}

	// Different amounts at cent boundary should differ
	idA := GenerateCSVFitID(d, "UBER TRIP", -20.00, 1, 1010)
	idB := GenerateCSVFitID(d, "UBER TRIP", -20.01, 1, 1010)
	if idA == idB {
		t.Error("different cent amounts should produce different FITIDs")
	}
}

func TestParseCsvStatement_HeaderDetection(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount\n2026-01-15,Store A,100.00\n2026-01-16,Store B,50.25\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 2 {
		t.Errorf("expected 2 transactions, got %d", count)
	}
}

func TestParseCsvStatement_SplitDebitCredit(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Payee,Debit,Credit\n2026-03-01,Vendor X,75.50,\n2026-03-02,Refund,,200.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 2 {
		t.Errorf("expected 2 transactions, got %d", count)
	}
}

func TestParseCsvStatement_MinimalRows(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 0 {
		t.Errorf("expected 0 transactions for header-only CSV, got %d", count)
	}
}

func TestParseCsvStatement_CreditCardDetection(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	// Note: The regex matches the first alphanumeric token >=3 chars after optional card/account prefix + whitespace.
	// "Card ending ***1234" → regex matches "ending" (first 3+ char token). Use "Card Number: 1234" format.
	csvData := "Card Number: 1234\nDate,Description,Amount\n2026-01-15,Store A,100.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var stmt models.BankStatement
	err := db.First(&stmt).Error
	if err != nil {
		t.Fatalf("expected bank statement, got error: %v", err)
	}
	if !strings.Contains(stmt.AccountID, "1234") {
		t.Errorf("expected account ID to contain '1234', got %s", stmt.AccountID)
	}
}

func TestParseCsvStatement_ZeroAmountSkipped(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount\n2026-01-15,Zero Tx,0.00\n2026-01-16,Real Tx,25.50\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction (zero amount skipped), got %d", count)
	}
}

func TestParseCsvStatement_FITIDFromColumn(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount,Reference ID\n2026-01-15,Store A,100.00,REF-123\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var tx models.BankTransaction
	err := db.First(&tx).Error
	if err != nil {
		t.Fatalf("expected transaction, got error: %v", err)
	}
	if tx.FITID != "REF-123" {
		t.Errorf("expected FITID 'REF-123', got '%s'", tx.FITID)
	}
}

func TestParseCsvStatement_AccountMetadata(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Bank: Chase\nAccount Number: 9876543210\nDate,Description,Amount\n2026-01-15,Store,50.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var stmt models.BankStatement
	err := db.First(&stmt).Error
	if err != nil {
		t.Fatalf("expected bank statement, got error: %v", err)
	}
	if !strings.Contains(stmt.AccountID, "9876543210") {
		t.Errorf("expected account ID to contain '9876543210', got %s", stmt.AccountID)
	}
}

func TestParseCsvStatement_DuplicateFITID(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount,Reference ID\n2026-01-15,Store A,100.00,DUP-1\n2026-01-15,Store A,100.00,DUP-1\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)
	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction after duplicate skip, got %d", count)
	}
}

func TestParseCsvStatement_NegativeAmount(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount\n2026-01-15,Store,-25.50\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var tx models.BankTransaction
	err := db.First(&tx).Error
	if err != nil {
		t.Fatalf("expected transaction, got error: %v", err)
	}
	if tx.TransactionType != "DEBIT" {
		t.Errorf("expected DEBIT type for negative amount, got %s", tx.TransactionType)
	}
}

func TestParseCsvStatement_PositiveAmount(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount\n2026-01-15,Refund,100.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var tx models.BankTransaction
	err := db.First(&tx).Error
	if err != nil {
		t.Fatalf("expected transaction, got error: %v", err)
	}
	if tx.TransactionType != "DEP" {
		t.Errorf("expected DEP type for positive amount, got %s", tx.TransactionType)
	}
}

func TestParseCsvStatement_AmountVariants(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Total\n2026-01-15,Store,50.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction with 'Total' header, got %d", count)
	}
}

func TestParseCsvStatement_NarrativeHeader(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Narrative,Amount\n2026-01-15,Vendor,30.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction with 'Narrative' header, got %d", count)
	}
}

func TestParseCsvStatement_DetailsHeader(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Details,Amount\n2026-01-15,Vendor,30.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction with 'Details' header, got %d", count)
	}
}

func TestParseCsvStatement_MerchantHeader(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Merchant,Amount\n2026-01-15,Store,100.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction with 'Merchant' header, got %d", count)
	}
}

func TestParseCsvStatement_CheckNumberHeader(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount,Check Number\n2026-01-15,Vendor,20.00,1234\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var tx models.BankTransaction
	err := db.First(&tx).Error
	if err != nil {
		t.Fatalf("expected transaction, got error: %v", err)
	}
	if tx.FITID != "1234" {
		t.Errorf("expected FITID '1234', got '%s'", tx.FITID)
	}
}

func TestParseCsvStatement_RefColumn(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount,Ref\n2026-01-15,Vendor,20.00,REF-567\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var tx models.BankTransaction
	err := db.First(&tx).Error
	if err != nil {
		t.Fatalf("expected transaction, got error: %v", err)
	}
	if tx.FITID != "REF-567" {
		t.Errorf("expected FITID 'REF-567', got '%s'", tx.FITID)
	}
}

func TestParseCsvStatement_MemoHeader(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Memo,Amount\n2026-01-15,Vendor,20.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction with 'Memo' header, got %d", count)
	}
}

func TestParseCsvStatement_DebitCreditBothZero(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Payee,Debit,Credit\n2026-01-15,Empty Tx,,\n2026-01-15,Valid Tx,10.00,\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction (zero debit/credit skipped), got %d", count)
	}
}

func TestParseCsvStatement_DateOnlyHeader(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Transaction Date,Description,Amount\n2026-06-01,Vendor,10.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction with 'Transaction Date' header, got %d", count)
	}
}

func TestCleanCSVAmount_AccountingNegatives(t *testing.T) {
	tests := []struct {
		input    string
		expected float64
	}{
		{"(100.00)", -100.0},
		{"(1)", -1.0},
		{"($1,234.56)", -1234.56},
		{"-$0.01", -0.01},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := cleanCSVAmount(tt.input)
			if err != nil {
				t.Fatalf("cleanCSVAmount(%q) error: %v", tt.input, err)
			}
			if got != tt.expected {
				t.Errorf("cleanCSVAmount(%q) = %f, want %f", tt.input, got, tt.expected)
			}
		})
	}
}

func TestGenerateCSVFitID_SameDayMultiple(t *testing.T) {
	d := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)
	id1 := GenerateCSVFitID(d, "UBER", -20.00, 1, 1010)
	id2 := GenerateCSVFitID(d, "UBER", -20.00, 2, 1010)
	id3 := GenerateCSVFitID(d, "UBER", -20.00, 3, 1010)
	if id1 == id2 || id2 == id3 || id1 == id3 {
		t.Error("different occurrence indices should produce different FITIDs")
	}
}

func TestGenerateCSVFitID_NegativeAmount(t *testing.T) {
	d := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)
	id1 := GenerateCSVFitID(d, "UBER", -20.00, 1, 1010)
	id2 := GenerateCSVFitID(d, "UBER", 20.00, 1, 1010)
	_ = id1
	_ = id2
}

func TestParseCSVDate_RFC3339Prefix(t *testing.T) {
	got, err := parseCSVDate("2026-08-15T00:00:00")
	if err != nil {
		t.Fatalf("parseCSVDate error: %v", err)
	}
	if got.Format("2006-01-02") != "2026-08-15" {
		t.Errorf("parseCSVDate(%q) = %s, want 2026-08-15", "2026-08-15T00:00:00", got.Format("2006-01-02"))
	}
}

func TestParseCSVDate_SpaceTime(t *testing.T) {
	got, err := parseCSVDate("2026-08-15 14:30:00")
	if err != nil {
		t.Fatalf("parseCSVDate error: %v", err)
	}
	if got.Format("2006-01-02") != "2026-08-15" {
		t.Errorf("parseCSVDate(%q) = %s, want 2026-08-15", "2026-08-15 14:30:00", got.Format("2006-01-02"))
	}
}

func TestParseCSVDate_DDMMYYYY(t *testing.T) {
	got, err := parseCSVDate("15/08/2026")
	if err != nil {
		t.Fatalf("parseCSVDate error: %v", err)
	}
	if got.Format("2006-01-02") != "2026-08-15" {
		t.Errorf("parseCSVDate(%q) = %s, want 2026-08-15", "15/08/2026", got.Format("2006-01-02"))
	}
}

func TestParseCSVDate_TwoDigitYear(t *testing.T) {
	got, err := parseCSVDate("01/15/26")
	if err != nil {
		t.Fatalf("parseCSVDate error: %v", err)
	}
	if got.Format("2006-01-02") != "2026-01-15" {
		t.Errorf("parseCSVDate(%q) = %s, want 2026-01-15", "01/15/26", got.Format("2006-01-02"))
	}
}

func TestParseCsvStatement_NoHeader(t *testing.T) {
	db := setupWatcherTestDB(t)
	seedWatcherExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "line1\nline2\nline3\n" // No recognizable header
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 0 {
		t.Errorf("expected 0 transactions for CSV with no header, got %d", count)
	}
}

func TestParseCsvStatement_InvalidAmount(t *testing.T) {
	db := setupWatcherTestDB(t)
	seedWatcherExpenseAccounts(db)

	dir := t.TempDir()
	csvData := "Date,Description,Amount\n2026-01-15,Vendor,NOTANUMBER\n2026-01-15,Valid,10.00\n"
	csvFile := filepath.Join(dir, "test.csv")
	os.WriteFile(csvFile, []byte(csvData), 0644)

	ParseCsvStatement(csvFile)

	var count int64
	db.Model(&models.BankTransaction{}).Count(&count)
	if count != 1 {
		t.Errorf("expected 1 transaction (invalid amount skipped), got %d", count)
	}
}

func TestCleanCSVAmount_Empty(t *testing.T) {
	got, err := cleanCSVAmount("")
	if err != nil {
		t.Fatalf("cleanCSVAmount(\"\") error: %v", err)
	}
	if got != 0 {
		t.Errorf("cleanCSVAmount(\"\") = %f, want 0", got)
	}
}

func TestCleanCSVAmount_WhitespaceOnly(t *testing.T) {
	got, err := cleanCSVAmount("   ")
	if err != nil {
		t.Fatalf("cleanCSVAmount(\"   \") error: %v", err)
	}
	if got != 0 {
		t.Errorf("cleanCSVAmount(\"   \") = %f, want 0", got)
	}
}

func TestGenerateCSVFitID_DeterministicAcrossRuns(t *testing.T) {
	d := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC)

	// Same inputs should always produce same output
	runs := make(map[string]int)
	for i := 0; i < 100; i++ {
		id := GenerateCSVFitID(d, "UBER TRIP", -20.00, 1, 1010)
		runs[id]++
	}
	if len(runs) != 1 {
		t.Errorf("expected all 100 runs to produce same FITID, got %d unique", len(runs))
	}
}
