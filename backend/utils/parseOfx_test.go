package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"
	"testing"
	"time"
)

func TestIsDefaultDescription(t *testing.T) {
	tests := []struct {
		name string
		desc string
		want bool
	}{
		{"Primary checking", "Primary business checking account", true},
		{"Business savings", "Business savings account", true},
		{"Credit card", "Business credit card balance", true},
		{"Loan", "Outstanding loan balances", true},
		{"Line of credit", "Revolving business line of credit", true},
		{"Custom name", "CHASE_CHK_1234", false},
		{"Custom descriptive name", "Chase Checking (...1234)", true},
		{"Has spaces", "My custom account", true},
		{"Single word", "Chase", false},
		{"Case mismatch", "primary business checking account", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isDefaultDescription(tt.desc)
			if got != tt.want {
				t.Errorf("isDefaultDescription(%q) = %v, want %v", tt.desc, got, tt.want)
			}
		})
	}
}

func TestBuildOfxDescription(t *testing.T) {
	tests := []struct {
		name     string
		n        string
		m        string
		expected string
	}{
		{"Only name", "Starbucks", "", "Starbucks"},
		{"Only memo", "", "Morning coffee", "Morning coffee"},
		{"Both different", "Starbucks", "Store #1234", "Starbucks Store #1234"},
		{"Memo subset of name", "Starbucks Store #1234", "Store", "Starbucks Store #1234"},
		{"Name subset of memo", "Store", "Starbucks Store #1234", "Starbucks Store #1234"},
		{"Identical", "Starbucks", "Starbucks", "Starbucks"},
		{"Extra whitespace", "  Starbucks  ", "  Store  ", "Starbucks Store"},
		{"Both empty", "", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildOfxDescription(tt.n, tt.m)
			if got != tt.expected {
				t.Errorf("buildOfxDescription(%q, %q) = %q, want %q", tt.n, tt.m, got, tt.expected)
			}
		})
	}
}

func TestNextAvailableCodeInRange(t *testing.T) {
	code := nextAvailableCodeInRange(1010, 1099)
	if len(code) != 4 || code[0] != '1' {
		t.Errorf("expected 4-digit code starting with '1', got %q", code)
	}

	code = nextAvailableCodeInRange(2020, 2099)
	if len(code) != 4 || code[0] != '2' {
		t.Errorf("expected 4-digit code starting with '2', got %q", code)
	}

	code = nextAvailableCodeInRange(1010, 1010)
	if len(code) != 4 {
		t.Errorf("expected 4-digit code, got %q", code)
	}
}

func TestResolveOrCreateChartAccount_NilDB(t *testing.T) {
	orig := db.DB
	defer func() { db.DB = orig }()

	db.DB = nil
	result := resolveOrCreateChartAccount("12345678", "9876", "ASSET", "Test Bank", "CHECKING")
	if result != nil {
		t.Error("expected nil when DB is nil")
	}
}

func TestResolveOrCreateChartAccount_EmptyAccountID(t *testing.T) {
	orig := db.DB
	defer func() { db.DB = orig }()

	result := resolveOrCreateChartAccount("", "9876", "ASSET", "Test Bank", "CHECKING")
	if result != nil {
		t.Error("expected nil for empty accountID")
	}
}

func TestIsDefaultDescription_BoundaryCases(t *testing.T) {
	tests := []struct {
		name string
		desc string
		want bool
	}{
		{"Empty string", "", false},
		{"Single word no space", "Chase", false},
		{"Single word with trailing space", "Chase ", true},
		{"Two words with space", "My Account", true},
		{"Template with spaces", "Primary business checking account", true},
		{"Custom with numbers", "Chase 1234", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isDefaultDescription(tt.desc)
			if got != tt.want {
				t.Errorf("isDefaultDescription(%q) = %v, want %v", tt.desc, got, tt.want)
			}
		})
	}
}

func TestNextAvailableCode_Basic(t *testing.T) {
	code := nextAvailableCode("1")
	// Code should start with '1' and be at least 4 chars
	// (fallback may produce longer codes when all slots are taken)
	if code == "" || code[0] != '1' {
		t.Errorf("expected code starting with '1', got %q", code)
	}
	if len(code) < 4 {
		t.Errorf("expected at least 4-char code, got %q (len=%d)", code, len(code))
	}
}

func TestBuildOfxDescription_EdgeCases(t *testing.T) {
	tests := []struct {
		name     string
		n        string
		m        string
		expected string
	}{
		{"Name with trailing space", "Starbucks ", "Morning coffee", "Starbucks Morning coffee"},
		{"Single char name", "A", "Memo B", "A Memo B"},
		{"Unicode name", "Starbucks ☕", "Morning coffee", "Starbucks ☕ Morning coffee"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildOfxDescription(tt.n, tt.m)
			if got != tt.expected {
				t.Errorf("buildOfxDescription(%q, %q) = %q, want %q", tt.n, tt.m, got, tt.expected)
			}
		})
	}
}

func TestParseOfx_AccountIDNil(t *testing.T) {
	result := resolveOrCreateChartAccount("", "", "ASSET", "Test", "CHECKING")
	if result != nil {
		t.Error("expected nil for empty accountID")
	}
}

func TestParseOfx_NoStatement(t *testing.T) {
	dir := t.TempDir()
	ofxFile := filepath.Join(dir, "garbage.ofx")
	os.WriteFile(ofxFile, []byte("not an ofx file"), 0644)
	ParseOfx(ofxFile)
}

func TestResolveOrCreateChartAccount_DirectMatch(t *testing.T) {
	db := setupTestDB(t)

	ca := models.ChartAccount{Code: "1010", Name: "My Checking", Type: "ASSET", Active: true, OfxAccountID: strPtr("acct-123")}
	db.Create(&ca)

	result := resolveOrCreateChartAccount("acct-123", "BANK", "ASSET", "Test Bank", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if *result != ca.ID {
		t.Errorf("expected ID %d, got %d", ca.ID, *result)
	}
}

func TestResolveOrCreateChartAccount_SmartAdoption(t *testing.T) {
	db := setupTestDB(t)

	db.Create(&models.ChartAccount{Code: "1010", Name: "Primary business checking", Type: "ASSET", Active: true, IsDefault: true})

	result := resolveOrCreateChartAccount("acct-456", "CHASE", "ASSET", "Chase", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result from smart adoption")
	}

	var ca models.ChartAccount
	db.First(&ca, *result)
	if ca.OfxAccountID == nil || *ca.OfxAccountID != "acct-456" {
		t.Errorf("expected OfxAccountID to be 'acct-456', got %v", ca.OfxAccountID)
	}
}

func TestResolveOrCreateChartAccount_NewAccountFallback(t *testing.T) {
	db := setupTestDB(t)

	db.Create(&models.ChartAccount{Code: "1010", Name: "Primary business checking", Type: "ASSET", Active: true, IsDefault: true})
	db.Create(&models.ChartAccount{Code: "1020", Name: "Business savings account", Type: "ASSET", Active: true, IsDefault: true})

	result := resolveOrCreateChartAccount("acct-789", "WELLS", "ASSET", "Wells Fargo", "SAVINGS")
	if result == nil {
		t.Fatal("expected non-nil result from new account creation")
	}

	var ca models.ChartAccount
	db.First(&ca, *result)
	if ca.Name == "" {
		t.Error("created account should have a name")
	}
}

func TestResolveOrCreateChartAccount_CreditCard(t *testing.T) {
	db := setupTestDB(t)

	result := resolveOrCreateChartAccount("cc-999", "VISA", "LIABILITY", "Visa", "CREDIT_CARD")
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	var ca models.ChartAccount
	db.First(&ca, *result)
	if ca.Type != "LIABILITY" {
		t.Errorf("expected LIABILITY type, got %s", ca.Type)
	}
}

func TestResolveOrCreateChartAccount_ByBankStatement(t *testing.T) {
	db := setupTestDB(t)

	ca := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	db.Create(&ca)

	stmt := models.BankStatement{
		AccountID:      "acct-match",
		ChartAccountID: &ca.ID,
	}
	db.Create(&stmt)

	result := resolveOrCreateChartAccount("acct-match", "", "ASSET", "Test", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result from bank statement match")
	}
	if *result != ca.ID {
		t.Errorf("expected ID %d, got %d", ca.ID, *result)
	}
}

func TestResolveOrCreateChartAccount_LegacyDescription(t *testing.T) {
	db := setupTestDB(t)

	ca := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true, Description: "legacy-id-123"}
	db.Create(&ca)

	result := resolveOrCreateChartAccount("legacy-id-123", "", "ASSET", "Test", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result from legacy description match")
	}
	if *result != ca.ID {
		t.Errorf("expected ID %d, got %d", ca.ID, *result)
	}
}

func TestResolveOrCreateChartAccount_ByBankStatement_NilChartAccount(t *testing.T) {
	db := setupTestDB(t)

	stmt := models.BankStatement{
		AccountID:      "acct-nil-ca",
		ChartAccountID: nil,
	}
	db.Create(&stmt)

	result := resolveOrCreateChartAccount("acct-nil-ca", "", "ASSET", "Test", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result")
	}
}

func TestResolveOrCreateChartAccount_ByBankStatement_WithChartAccount(t *testing.T) {
	db := setupTestDB(t)

	ca := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	db.Create(&ca)

	stmt := models.BankStatement{
		AccountID:      "acct-match-ca",
		ChartAccountID: &ca.ID,
	}
	db.Create(&stmt)

	result := resolveOrCreateChartAccount("acct-match-ca", "", "ASSET", "Test", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if *result != ca.ID {
		t.Errorf("expected ID %d, got %d", ca.ID, *result)
	}
}

func TestResolveOrCreateChartAccount_UpdatesOfxAccountID(t *testing.T) {
	db := setupTestDB(t)

	ca := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	db.Create(&ca)

	stmt := models.BankStatement{
		AccountID:      "acct-to-match",
		ChartAccountID: &ca.ID,
	}
	db.Create(&stmt)

	result := resolveOrCreateChartAccount("acct-to-match", "", "ASSET", "Test", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	var updatedCA models.ChartAccount
	db.First(&updatedCA, *result)
	if updatedCA.OfxAccountID == nil || *updatedCA.OfxAccountID != "acct-to-match" {
		t.Errorf("expected ofx_account_id updated to 'acct-to-match', got %v", updatedCA.OfxAccountID)
	}
}

func TestResolveOrCreateChartAccount_LineOfCredit(t *testing.T) {
	db := setupTestDB(t)

	result := resolveOrCreateChartAccount("loc-acct", "BANK", "LIABILITY", "Bank", "CREDITLINE")
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	var ca models.ChartAccount
	db.First(&ca, *result)
	if ca.Type != "LIABILITY" {
		t.Errorf("expected LIABILITY, got %s", ca.Type)
	}
}

func TestResolveOrCreateChartAccount_BankLoan(t *testing.T) {
	db := setupTestDB(t)

	result := resolveOrCreateChartAccount("loan-acct", "BANK", "LIABILITY", "Bank", "LOAN")
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	var ca models.ChartAccount
	db.First(&ca, *result)
	if ca.Type != "LIABILITY" {
		t.Errorf("expected LIABILITY, got %s", ca.Type)
	}
}

func TestResolveOrCreateChartAccount_AllDefaultFilled(t *testing.T) {
	db := setupTestDB(t)

	for i := 1010; i <= 1090; i += 10 {
		code := fmt.Sprintf("%04d", i)
		db.Create(&models.ChartAccount{Code: code, Name: code, Type: "ASSET", Active: true})
	}

	result := resolveOrCreateChartAccount("new-acct", "TEST", "ASSET", "Test Bank", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result")
	}
}

func TestNextAvailableCode_AllFilled(t *testing.T) {
	db := setupTestDB(t)

	for i := 1010; i <= 1090; i += 10 {
		code := fmt.Sprintf("%04d", i)
		db.Create(&models.ChartAccount{Code: code, Name: code, Type: "ASSET", Active: true})
	}

	code := nextAvailableCode("1")
	if code == "" {
		t.Error("expected non-empty code")
	}
	if len(code) < 4 {
		t.Errorf("expected at least 4-char code, got %q", code)
	}
}

func TestNextAvailableCodeInRange_AllFilled(t *testing.T) {
	db := setupTestDB(t)

	for i := 1010; i <= 1015; i += 5 {
		code := fmt.Sprintf("%04d", i)
		db.Create(&models.ChartAccount{Code: code, Name: code, Type: "ASSET", Active: true})
	}

	code := nextAvailableCodeInRange(1010, 1015)
	if code == "" {
		t.Error("expected non-empty code")
	}
}

func TestIsDefaultDescription_Empty(t *testing.T) {
	if isDefaultDescription("") {
		t.Error("empty string should not be default description")
	}
}

func TestBuildOfxDescription_Combined(t *testing.T) {
	tests := []struct {
		name     string
		n        string
		m        string
		expected string
	}{
		{"Empty name", "", "Memo", "Memo"},
		{"Empty memo", "Name", "", "Name"},
		{"Same name and memo", "Starbucks", "Starbucks", "Starbucks"},
		{"Name contains memo", "Starbucks Morning", "Morning", "Starbucks Morning"},
		{"Memo contains name", "Morning Coffee", "Coffee", "Morning Coffee"},
		{"Distinct", "Starbucks", "Morning coffee", "Starbucks Morning coffee"},
		{"Extra whitespace", "  Starbucks  ", "  Morning  ", "Starbucks Morning"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildOfxDescription(tt.n, tt.m)
			if got != tt.expected {
				t.Errorf("buildOfxDescription(%q, %q) = %q, want %q", tt.n, tt.m, got, tt.expected)
			}
		})
	}
}

func TestResolveOrCreateChartAccount_BroadcastOnCreate(t *testing.T) {
	db := setupTestDB(t)

	for i := 1010; i <= 1090; i += 10 {
		code := fmt.Sprintf("%04d", i)
		db.Create(&models.ChartAccount{Code: code, Name: code, Type: "ASSET", Active: true})
	}

	sub := events.Hub.Subscribe()
	defer events.Hub.Unsubscribe(sub)

	result := resolveOrCreateChartAccount("broadcast-acct", "TEST", "ASSET", "Test Bank", "CHECKING")
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	select {
	case data := <-sub:
		if !strings.Contains(string(data), "ACCOUNTS_UPDATED") {
			t.Errorf("expected ACCOUNTS_UPDATED in broadcast, got: %s", string(data))
		}
	case <-time.After(500 * time.Millisecond):
		t.Error("timeout waiting for ACCOUNTS_UPDATED broadcast")
	}
}
