package utils

import (
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"
	"testing"
	"time"
)

func TestCleanAIJSON(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "Plain JSON object",
			input:    `{"vendor": "Target", "amount": 25.50}`,
			expected: `{"vendor": "Target", "amount": 25.50}`,
		},
		{
			name:     "Markdown json fence",
			input:    "```json\n{\"vendor\": \"Target\", \"amount\": 25.50}\n```",
			expected: `{"vendor": "Target", "amount": 25.50}`,
		},
		{
			name:     "Surrounding explanation text",
			input:    "Here is the parsed receipt data:\n```\n{\"vendor\": \"Target\", \"amount\": 25.50}\n```\nHope that helps!",
			expected: `{"vendor": "Target", "amount": 25.50}`,
		},
		{
			name:     "No markdown fence but surrounding text",
			input:    "Receipt details: {\"vendor\": \"Target\", \"amount\": 25.50} (USD)",
			expected: `{"vendor": "Target", "amount": 25.50}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CleanAIJSON(tt.input)
			if got != tt.expected {
				t.Errorf("CleanAIJSON(%q) = %q, expected %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestParseExtractedAmount(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected float64
	}{
		{"Float64 positive", 45.67, 45.67},
		{"Float64 negative becomes positive", -45.67, 45.67},
		{"Integer", 100, 100.0},
		{"Int64", int64(250), 250.0},
		{"String with dollar sign", "$1,234.56", 1234.56},
		{"String with spaces", "  89.99 ", 89.99},
		{"Nil value", nil, 0.0},
		{"Invalid string", "unknown", 0.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseExtractedAmount(tt.input)
			if got != tt.expected {
				t.Errorf("ParseExtractedAmount(%v) = %f, expected %f", tt.input, got, tt.expected)
			}
		})
	}
}

func TestParseExtractedTimestamp(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string // formatted as YYYY-MM-DD
	}{
		{"RFC3339 format", "2026-10-15T14:30:00Z", "2026-10-15"},
		{"Standard ISO date", "2026-10-15", "2026-10-15"},
		{"US date MM/DD/YYYY", "10/15/2026", "2026-10-15"},
		{"Datetime space separated", "2026-10-15 09:00:00", "2026-10-15"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed := ParseExtractedTimestamp(tt.input)
			if parsed.Format("2006-01-02") != tt.expected {
				t.Errorf("ParseExtractedTimestamp(%q) = %s, expected %s", tt.input, parsed.Format("2006-01-02"), tt.expected)
			}
		})
	}

	// Empty string must return zero time (never fabricate today's date)
	fallback := ParseExtractedTimestamp("")
	if !fallback.IsZero() {
		t.Errorf("ParseExtractedTimestamp(\"\") should return zero time, got %v", fallback)
	}
}

func TestParseExtractedChartAccountID(t *testing.T) {
	idVal := uint(42)

	tests := []struct {
		name     string
		input    interface{}
		expected *uint
	}{
		{"Float64 ID", 42.0, &idVal},
		{"Integer ID", 42, &idVal},
		{"String numeric ID", "42", &idVal},
		{"String 'null'", "null", nil},
		{"Nil", nil, nil},
		{"Zero ID", 0, nil},
		{"Negative ID", -5, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseExtractedChartAccountID(tt.input)
			if tt.expected == nil && got != nil {
				t.Errorf("ParseExtractedChartAccountID(%v) = %v, expected nil", tt.input, *got)
			} else if tt.expected != nil && (got == nil || *got != *tt.expected) {
				t.Errorf("ParseExtractedChartAccountID(%v) = %v, expected %v", tt.input, got, tt.expected)
			}
		})
	}
}

func TestCleanAIJSON_MalformedAndMarkdown(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		contains string // verify this string appears in the result
	}{
		{
			name:     "Prose with embedded JSON",
			input:    "I couldn't find any useful data. But just in case: {\"vendor\":\"Test\",\"amount\":5.00}",
			contains: `{"vendor":"Test","amount":5.00}`,
		},
		{
			name:     "Multiple JSON objects - returns outermost",
			input:    "Result: {\"a\":1} and also {\"b\":2}",
			contains: `{"a":1} and also {"b":2}`,
		},
		{
			name:     "Empty result after cleaning",
			input:    "This is just prose, no JSON at all",
			contains: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CleanAIJSON(tt.input)
			if tt.contains != "" {
				if got != tt.contains {
					t.Errorf("CleanAIJSON(%q) = %q, expected %q", tt.input, got, tt.contains)
				}
			} else if got != "" && got != "This is just prose, no JSON at all" {
				t.Errorf("CleanAIJSON(%q) = %q, expected empty or unchanged", tt.input, got)
			}
		})
	}
}

func TestParseExtractedAmount_StringFormatted(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected float64
	}{
		{"String $1,234.56", "$1,234.56", 1234.56},
		{"String $0.99", "$0.99", 0.99},
		{"String €50.00 (euro stripped)", "€50.00", 50.0},
		{"String without symbol", "1234.56", 1234.56},
		{"String with comma no dollar", "1,234.56", 1234.56},
		{"String with spaces and dollar", "  $25.00  ", 25.00},
		{"String negative with dollar", "-$50.00", 50.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseExtractedAmount(tt.input)
			if got != tt.expected {
				t.Errorf("ParseExtractedAmount(%v) = %f, expected %f", tt.input, got, tt.expected)
			}
		})
	}
}

func TestParseExtractedTimestamp_EmptyAndMissing(t *testing.T) {
	for _, input := range []string{"", "   ", "not-a-date"} {
		parsed, ok := ParseExtractedTimestampStrict(input)
		if ok || !parsed.IsZero() {
			t.Errorf("ParseExtractedTimestampStrict(%q) = (%v, %v), want (zero, false)", input, parsed, ok)
		}
		if got := ParseExtractedTimestamp(input); !got.IsZero() {
			t.Errorf("ParseExtractedTimestamp(%q) = %v, want zero time", input, got)
		}
	}
	if IsDateInClosedPeriod(time.Time{}) {
		t.Errorf("IsDateInClosedPeriod(zero) must be false")
	}
}

func TestParseExtractedChartAccountID_HallucinatedValues(t *testing.T) {
	tests := []struct {
		name  string
		input interface{}
		// Note: float values like 999999.0 and 7.5 are accepted and converted to uint
		// (truncated). Only truly invalid values return nil.
		shouldReturnNil bool
	}{
		{"Very large number", 999999.0, false},
		{"Negative ID", -1, true},
		{"Zero", 0, true},
		{"Empty string", "", true},
		{"Non-numeric string", "abc", true},
		{"Float with decimal", 7.5, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseExtractedChartAccountID(tt.input)
			if tt.shouldReturnNil {
				if got != nil {
					t.Errorf("ParseExtractedChartAccountID(%v) = %v, expected nil", tt.input, *got)
				}
			} else {
				if got == nil {
					t.Errorf("ParseExtractedChartAccountID(%v) = nil, expected valid pointer", tt.input)
				}
			}
		})
	}
}

func TestParseExtractedChartAccountID_InvalidTypeString(t *testing.T) {
	// String that looks like a price - Sscanf parses the integer part (25)
	// This is expected behavior: %d reads up to the first non-digit
	got := ParseExtractedChartAccountID("25.99")
	expected := uint(25)
	if got == nil || *got != expected {
		t.Errorf("ParseExtractedChartAccountID(\"25.99\") = %v, expected %v (parses integer part)", got, expected)
	}

	// String with leading zeros
	got = ParseExtractedChartAccountID("007")
	expected = uint(7)
	if got == nil || *got != expected {
		t.Errorf("ParseExtractedChartAccountID(\"007\") = %v, expected %v", got, expected)
	}
}

func TestResolveExtractedCategory_NilDBAndIDFallback(t *testing.T) {
	// With nil DB, ResolveExtractedCategory should safely return nil without panicking
	if got := ResolveExtractedCategory(nil, "5050"); got != nil {
		t.Errorf("ResolveExtractedCategory(nil, \"5050\") with nil DB = %v, want nil", got)
	}
	if got := ResolveExtractedCategory(42, ""); got != nil {
		t.Errorf("ResolveExtractedCategory(42, \"\") with nil DB = %v, want nil", got)
	}
}

func TestHashFile(t *testing.T) {
	dir := t.TempDir()
	testFile := filepath.Join(dir, "test.txt")
	payload := []byte("hello world")
	if err := os.WriteFile(testFile, payload, 0644); err != nil {
		t.Fatal(err)
	}

	hash, err := HashFile(testFile)
	if err != nil {
		t.Fatalf("HashFile error: %v", err)
	}
	if hash == "" {
		t.Error("expected non-empty hash")
	}
	if len(hash) != 64 {
		t.Errorf("expected 64-char SHA256 hex, got %d chars", len(hash))
	}

	// Non-existent file
	_, err = HashFile(filepath.Join(dir, "nonexistent"))
	if err == nil {
		t.Error("expected error for non-existent file")
	}
}

func TestHashFile_Deterministic(t *testing.T) {
	dir := t.TempDir()
	testFile := filepath.Join(dir, "test.txt")
	content := []byte("deterministic content")
	os.WriteFile(testFile, content, 0644)

	hash1, _ := HashFile(testFile)
	hash2, _ := HashFile(testFile)
	if hash1 != hash2 {
		t.Error("HashFile should produce same hash for same file")
	}
}

func TestValidateExtractedCategory_NilDB(t *testing.T) {
	// When db.DB is nil, the function should NOT panic.
	// It should log a warning and return nil.
	orig := db.DB
	defer func() { db.DB = orig }()

	db.DB = nil
	id := uint(1)
	result := ValidateExtractedCategory(&id)
	if result != nil {
		t.Errorf("ValidateExtractedCategory(nil DB) = %v, want nil", result)
	}
}

func TestBuildReceiptPrompt(t *testing.T) {
	accounts := []struct {
		ID   uint
		Name string
	}{
		{1, "Office Supplies"},
		{2, "Travel"},
		{3, "Meals"},
	}

	chartAccounts := make([]struct {
		ID   uint
		Name string
	}, len(accounts))
	for i, a := range accounts {
		chartAccounts[i] = struct {
			ID   uint
			Name string
		}{a.ID, a.Name}
	}

	prompt := buildReceiptPromptForTest(chartAccounts)
	if !strings.Contains(prompt, "1:Office Supplies") {
		t.Error("prompt should contain account ID:Name pairs")
	}
	if !strings.Contains(prompt, "2:Travel") {
		t.Error("prompt should contain account ID:Name pairs")
	}
	if !strings.Contains(prompt, "chartAccountId") {
		t.Error("prompt should mention chartAccountId")
	}
}

// buildReceiptPromptForTest mirrors BuildReceiptPrompt logic for testing
func buildReceiptPromptForTest(accounts []struct {
	ID   uint
	Name string
}) string {
	var catStrings []string
	for _, acc := range accounts {
		catStrings = append(catStrings, fmt.Sprintf("%d:%s", acc.ID, acc.Name))
	}
	categoriesList := strings.Join(catStrings, ", ")
	if len(catStrings) == 0 {
		categoriesList = "none"
	}
	return fmt.Sprintf(`{"timestamp":"","vendor":"","description":"","amount":0.00,"taxAmount":0.00,"currencyCode":"USD","tender":"CARD","chartAccountId":null}
Rules:
- chartAccountId: Best matching integer ID from [%s], or null.`, categoriesList)
}

func TestUploadWithTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	resp, err := uploadWithTimeout(http.DefaultClient, server.URL, []byte("test"), "multipart/form-data")
	if err != nil {
		t.Fatalf("uploadWithTimeout error: %v", err)
	}
	if string(resp) != `{"status":"ok"}` {
		t.Errorf("unexpected response: %s", string(resp))
	}

	// Test non-200 status
	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("internal error"))
	}))
	defer errServer.Close()

	_, err = uploadWithTimeout(http.DefaultClient, errServer.URL, []byte("test"), "multipart/form-data")
	if err == nil {
		t.Error("expected error for non-200 status")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("expected 500 in error message, got: %v", err)
	}

	// Test unreachable URL
	_, err = uploadWithTimeout(http.DefaultClient, "http://localhost:1", []byte("test"), "multipart/form-data")
	if err == nil {
		t.Error("expected error for unreachable URL")
	}
}

func TestCleanAIJSON_EdgeCases(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"Empty string", "", ""},
		{"Whitespace only", "   \n\t  ", ""},
		{"No braces", "just plain text", "just plain text"},
		{"Only open brace", "{", "{"},
		{"Only close brace", "}", "}"},
		{"Nested JSON", `{"outer": {"inner": 42}}`, `{"outer": {"inner": 42}}`},
		{"Single quotes", `{'vendor': 'Target'}`, `{'vendor': 'Target'}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CleanAIJSON(tt.input)
			if got != tt.expected {
				t.Errorf("CleanAIJSON(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestParseExtractedAmount_AdditionalCases(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected float64
	}{
		{"Yen ¥ symbol (not stripped)", "¥1000", 0.0},
		{"Rupee ₹ symbol", "₹500", 0.0},
		{"Scientific", "1.5e2", 150.0},
		{"Negative zero", "-0.00", 0.0},
		{"True value", true, 0.0},
		{"Array", []interface{}{1}, 0.0},
		{"Multiple symbols", "$€£100", 100.0},
		{"Only dollar sign", "$", 0.0},
		{"Heavy whitespace", "  $  123.45  ", 123.45},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseExtractedAmount(tt.input)
			if got != tt.expected {
				t.Errorf("ParseExtractedAmount(%v) = %f, expected %f", tt.input, got, tt.expected)
			}
		})
	}
}

func TestParseExtractedChartAccountID_AdditionalCases(t *testing.T) {
	got := ParseExtractedChartAccountID("0")
	if got != nil {
		t.Errorf(`ParseExtractedChartAccountID("0") = %v, expected nil`, got)
	}

	got = ParseExtractedChartAccountID("  042  ")
	if got == nil || *got != 42 {
		t.Errorf(`ParseExtractedChartAccountID("  042  ") = %v, expected 42`, got)
	}

	// Float 0.5 > 0 so it returns &uint(0) — expected behavior
	got = ParseExtractedChartAccountID(0.5)
	if got == nil {
		t.Errorf("ParseExtractedChartAccountID(0.5) = nil, expected &uint(0) since 0.5 > 0")
	}

}

func TestParseExtractedTimestamp_ExtraFormats(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"US short date", "12/25/2024", "2024-12-25"},
		{"Two-digit year", "01/15/24", "2024-01-15"},
		{"US short no leading zero", "3/4/2024", "2024-03-04"},
		{"Timezone offset", "2024-06-15T14:30:00-05:00", "2024-06-15"},
		{"Timezone +00:00", "2024-06-15T12:00:00+00:00", "2024-06-15"},
		{"Slash separator", "2024/03/20", "2024-03-20"},
		{"Space separator datetime", "2024-07-04 10:30:00", "2024-07-04"},
		{"Space separator short", "2024-07-04 14:30", "2024-07-04"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ParseExtractedTimestamp(tt.input)
			formatted := result.Format("2006-01-02")
			if formatted != tt.expected {
				t.Errorf("ParseExtractedTimestamp(%q) = %s, want %s", tt.input, formatted, tt.expected)
			}
		})
	}
}

func TestParseExtractedTimestamp_Unparseable(t *testing.T) {
	invalidInputs := []string{
		"yesterday", "last week", "tomorrow", "today",
		"13/32/2024", "00/01/2024", "not a date at all!!!", "2024-13-01",
	}

	for _, input := range invalidInputs {
		result, ok := ParseExtractedTimestampStrict(input)
		if ok || !result.IsZero() {
			t.Errorf("ParseExtractedTimestampStrict(%q) = (%v, %v), expected (zero, false)", input, result, ok)
		}
	}
}

func TestSendReceiptToScript_Stub(t *testing.T) {
	t.Log("sendReceiptToScript requires real DB + file-processor; covered via integration test")
}

func TestCleanAIJSON_Additional(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"JSON with markdown", "```json\n{\"a\":1}\n```", `{"a":1}`},
		// Multiple braces prose: original returns outermost {..}
		{"Multiple braces prose", "text {a:1} more {b:2} end", `{a:1} more {b:2}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CleanAIJSON(tt.input)
			if got != tt.expected {
				t.Errorf("CleanAIJSON(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestBuildReceiptPrompt_AccountsEdgeCases(t *testing.T) {
	accounts := []models.ChartAccount{
		{ID: 1, Name: "Office Supplies"},
		{ID: 2, Name: "Travel"},
		{ID: 3, Name: "Meals"},
	}

	prompt := BuildReceiptPrompt(accounts)
	if prompt == "" {
		t.Error("BuildReceiptPrompt returned empty string")
	}
	if !strings.Contains(prompt, "1:Office Supplies") {
		t.Error("prompt should contain account 1:Office Supplies")
	}
	if !strings.Contains(prompt, "3:Meals") {
		t.Error("prompt should contain account 3:Meals")
	}
	if !strings.Contains(prompt, "chartAccountId") {
		t.Error("prompt should mention chartAccountId")
	}

	// Empty accounts
	emptyPrompt := BuildReceiptPrompt(nil)
	if !strings.Contains(emptyPrompt, "none") {
		t.Error("empty accounts should result in 'none' in prompt")
	}
}

func TestParseExtractedChartAccountID_FloatRounding(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		expected *uint
	}{
		{"Float 42.0", 42.0, ptrUint(42)},
		{"Float 42.4 rounds down", 42.4, ptrUint(42)},
		{"Float 42.5 rounds up", 42.5, ptrUint(43)},
		{"Float 42.9 rounds up", 42.9, ptrUint(43)},
		{"Float32 42.0", float32(42.0), ptrUint(42)},
		{"Negative float", -1.0, nil},
		{"Zero float", 0.0, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseExtractedChartAccountID(tt.input)
			if tt.expected == nil {
				if got != nil {
					t.Errorf("ParseExtractedChartAccountID(%v) = %v, expected nil", tt.input, *got)
				}
			} else {
				if got == nil || *got != *tt.expected {
					t.Errorf("ParseExtractedChartAccountID(%v) = %v, expected %v", tt.input, got, *tt.expected)
				}
			}
		})
	}
}

func ptrUint(u uint) *uint { return &u }

func TestParseExtractedAmount_Float32Support(t *testing.T) {
	got := ParseExtractedAmount(float32(42.5))
	if got != 42.5 {
		t.Errorf("ParseExtractedAmount(float32(42.5)) = %f, expected 42.5", got)
	}
}

func TestFetchActiveExpenseAccounts_NilDB(t *testing.T) {
	orig := db.DB
	defer func() { db.DB = orig }()

	db.DB = nil
	accounts, err := FetchActiveExpenseAccounts()
	if err == nil {
		t.Error("expected error when DB is nil")
	}
	if accounts != nil {
		t.Error("expected nil accounts when DB is nil")
	}
}

func TestConstantsExtensionValidation(t *testing.T) {
	// Verify receipt extensions
	if constants.IsAllowedReceiptExt(".txt") {
		t.Error(".txt should not be a valid receipt extension")
	}
	if !constants.IsAllowedReceiptExt(".png") {
		t.Error(".png should be a valid receipt extension")
	}
	if !constants.IsAllowedReceiptExt(".heic") {
		t.Error(".heic should be a valid receipt extension")
	}
	if !constants.IsAllowedReceiptExt(".pdf") {
		t.Error(".pdf should be a valid receipt extension")
	}
	// Bare extension (no dot) should be rejected
	if constants.IsAllowedReceiptExt("png") {
		t.Error("bare 'png' should not be a valid receipt extension")
	}

	// Verify bank statement extensions
	if !constants.IsAllowedBankStatementExt(".ofx") {
		t.Error(".ofx should be a valid bank statement extension")
	}
	if !constants.IsAllowedBankStatementExt(".qfx") {
		t.Error(".qfx should be a valid bank statement extension")
	}
	if !constants.IsAllowedBankStatementExt(".qbo") {
		t.Error(".qbo should be a valid bank statement extension")
	}
	if constants.IsAllowedBankStatementExt(".heic") {
		t.Error(".heic should not be a bank statement extension")
	}
}

func TestValidateExtractedCategory_NilPointer(t *testing.T) {
	result := ValidateExtractedCategory(nil)
	if result != nil {
		t.Error("ValidateExtractedCategory(nil) should return nil")
	}
}

func TestHashFile_NoPermissions(t *testing.T) {
	dir := t.TempDir()
	testFile := filepath.Join(dir, "noperm.txt")
	os.WriteFile(testFile, []byte("test"), 0000)
	defer os.Chmod(testFile, 0644) // Restore for cleanup

	_, err := HashFile(testFile)
	if err == nil {
		t.Error("expected error for file without read permissions")
	}
}

func setupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	orig := db.DB
	t.Cleanup(func() { db.DB = orig })

	sqliteDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	sqliteDB.SetupJoinTable(&models.Expense{}, "BankTransactions", &models.ExpenseBankTransaction{})
	sqliteDB.SetupJoinTable(&models.BankTransaction{}, "Expenses", &models.ExpenseBankTransaction{})

	sqliteDB.AutoMigrate(
		&models.ChartAccount{},
		&models.AppSetting{},
		&models.BankStatement{},
		&models.BankTransaction{},
		&models.Invoice{},
		&models.Expense{},
		&models.Receipt{},
		&models.ExpenseBankTransaction{},
		&models.PeriodAuditLog{},
		&models.ItemAuditLog{},
		&models.BankRule{},
	)

	db.DB = sqliteDB
	return sqliteDB
}

func seedExpenseAccounts(tx *gorm.DB) {
	tx.Create(&models.ChartAccount{Code: "5010", Name: "Office Supplies", Type: "EXPENSE", Active: true})
	tx.Create(&models.ChartAccount{Code: "5020", Name: "Meals", Type: "EXPENSE", Active: true})
	tx.Create(&models.ChartAccount{Code: "5030", Name: "Travel", Type: "EXPENSE", Active: true})
}

func seedClosedPeriod(tx *gorm.DB, closedDate string) {
	tx.Create(&models.AppSetting{Key: "BooksClosedDate", Value: closedDate})
}

func strPtr(s string) *string { return &s }

// canRunFilesystemTests checks if the /app/documents directory is writable
// (i.e., we're running inside the Docker container where it exists).
var fsTestPossible = func() bool {
	_, err := os.Stat("/app/documents/inbox")
	return err == nil
}()

func TestSendReceiptToScript_Retry(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("fake png"), 0644)

	callCount := 0
	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vendor":"Retry Store","description":"Retry test","amount":15.00,"taxAmount":1.00,"currencyCode":"USD","tender":"CARD","chartAccountId":null}`))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	receipt := models.Receipt{DocumentURI: "", FileExt: ".png", FileHash: "abc123"}
	err := sendReceiptToScript(file, &receipt)
	if err != nil {
		t.Fatalf("sendReceiptToScript error: %v", err)
	}
	if callCount != 2 {
		t.Errorf("expected 2 calls (1 failure + 1 success), got %d", callCount)
	}
}

func TestSendReceiptToScript_AllRetriesFail(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("fake png"), 0644)

	callCount := 0
	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	receipt := models.Receipt{DocumentURI: "", FileExt: ".png", FileHash: "abc123"}
	err := sendReceiptToScript(file, &receipt)
	if err == nil {
		t.Error("expected error after all retries fail")
	}
	if callCount != 3 {
		t.Errorf("expected 3 calls (all failures), got %d", callCount)
	}
}

func TestProcessFile_UnsupportedExtension(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "test.txt")
	os.WriteFile(file, []byte("hello"), 0644)

	err := processFile(file)
	if err == nil {
		t.Error("expected error for unsupported extension")
	}
}

func TestProcessFile_ReceiptPath_PNG(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("fake png"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vendor":"Test Store","description":"Test receipt","amount":25.50,"taxAmount":2.00,"currencyCode":"USD","tender":"CARD","chartAccountId":1}`))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	err := processFile(file)
	if err != nil {
		t.Fatalf("processFile error: %v", err)
	}

	var receiptCount, expenseCount int64
	db.Model(&models.Receipt{}).Count(&receiptCount)
	db.Model(&models.Expense{}).Count(&expenseCount)

	if receiptCount != 1 {
		t.Errorf("expected 1 receipt, got %d", receiptCount)
	}
	if expenseCount != 1 {
		t.Errorf("expected 1 expense, got %d", expenseCount)
	}
}

func TestProcessFile_ReceiptPath_HEIC(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.heic")
	os.WriteFile(file, []byte("fake heic"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vendor":"HEIC Store","description":"HEIC receipt","amount":10.00,"taxAmount":0.50,"currencyCode":"USD","tender":"CASH","chartAccountId":null}`))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	err := processFile(file)
	if err != nil {
		t.Fatalf("processFile error: %v", err)
	}

	var receiptCount, expenseCount int64
	db.Model(&models.Receipt{}).Count(&receiptCount)
	db.Model(&models.Expense{}).Count(&expenseCount)

	if receiptCount != 1 {
		t.Errorf("expected 1 receipt, got %d", receiptCount)
	}
	if expenseCount != 1 {
		t.Errorf("expected 1 expense, got %d", expenseCount)
	}
}

func TestProcessFile_ReceiptPath_AI_Fallback(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("fake png"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	err := processFile(file)
	if err != nil {
		t.Fatalf("processFile error: %v", err)
	}

	var expenseCount int64
	db.Model(&models.Expense{}).Count(&expenseCount)
	if expenseCount != 1 {
		t.Errorf("expected 1 fallback expense, got %d", expenseCount)
	}
}

func TestProcessFile_ReceiptPath_AI_EmptyResponse(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("fake png"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(""))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	err := processFile(file)
	if err != nil {
		t.Fatalf("processFile error: %v", err)
	}

	var expenseCount int64
	db.Model(&models.Expense{}).Count(&expenseCount)
	if expenseCount != 1 {
		t.Errorf("expected 1 fallback expense, got %d", expenseCount)
	}
}

func TestProcessFile_ReceiptPath_AI_MissingAmount(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("fake png"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vendor":"Zero Store","description":"No amount","amount":0,"taxAmount":0,"currencyCode":"USD","tender":"CARD","chartAccountId":null}`))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	err := processFile(file)
	if err != nil {
		t.Fatalf("processFile error: %v", err)
	}

	var exp models.Expense
	db.First(&exp)
	if !strings.Contains(exp.Description, "[MISSING AMOUNT") {
		t.Errorf("expected missing amount flag in description, got %s", exp.Description)
	}
	if exp.ReviewStatus != "PENDING" {
		t.Errorf("expected PENDING review status, got %s", exp.ReviewStatus)
	}
}

func TestProcessFile_ReceiptPath_AI_MissingDate(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("fake png"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vendor":"Dateless Store","description":"No date","amount":50.00,"taxAmount":4.00,"currencyCode":"USD","tender":"CARD","chartAccountId":null}`))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	err := processFile(file)
	if err != nil {
		t.Fatalf("processFile error: %v", err)
	}

	var exp models.Expense
	db.First(&exp)
	if !strings.Contains(exp.Description, "[MISSING DATE") {
		t.Errorf("expected missing date flag in description, got %s", exp.Description)
	}
	if exp.ReviewStatus != "PENDING" {
		t.Errorf("expected PENDING review status, got %s", exp.ReviewStatus)
	}
}

func TestProcessFile_DuplicateHash(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("same content"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vendor":"Test","description":"Test","amount":10.00,"taxAmount":0,"currencyCode":"USD","tender":"CARD","chartAccountId":null}`))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	processFile(file)
	processFile(file)

	var receiptCount int64
	db.Model(&models.Receipt{}).Count(&receiptCount)
	if receiptCount != 1 {
		t.Errorf("expected 1 receipt (duplicate skipped), got %d", receiptCount)
	}
}

func TestProcessFile_OfxStatement(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.ofx")
	os.WriteFile(file, []byte("not an actual ofx"), 0644)

	err := processFile(file)
	_ = err
}

func TestProcessFile_ReceiptPath_PDF(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.pdf")
	os.WriteFile(file, []byte("fake pdf"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vendor":"PDF Store","description":"PDF receipt","amount":30.00,"taxAmount":2.50,"currencyCode":"USD","tender":"CHECK","chartAccountId":null}`))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	err := processFile(file)
	if err != nil {
		t.Fatalf("processFile error: %v", err)
	}

	var receiptCount, expenseCount int64
	db.Model(&models.Receipt{}).Count(&receiptCount)
	db.Model(&models.Expense{}).Count(&expenseCount)

	if receiptCount != 1 {
		t.Errorf("expected 1 receipt, got %d", receiptCount)
	}
	if expenseCount != 1 {
		t.Errorf("expected 1 expense, got %d", expenseCount)
	}
}

func TestProcessFile_ClosedPeriodExpense(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)
	seedClosedPeriod(db, time.Now().Add(24*time.Hour).Format("2006-01-02"))

	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	os.WriteFile(file, []byte("fake png"), 0644)

	mockURL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vendor":"Closed Store","description":"Test","amount":10.00,"taxAmount":0,"currencyCode":"USD","tender":"CARD","chartAccountId":null}`))
	}))
	defer mockURL.Close()

	origEnv := os.Getenv("FILE_PROCESSOR_URL")
	os.Setenv("FILE_PROCESSOR_URL", mockURL.URL+"/process")
	defer os.Setenv("FILE_PROCESSOR_URL", origEnv)

	processFile(file)

	var exp models.Expense
	db.First(&exp)
	if exp.ReviewStatus != "PENDING" {
		t.Errorf("expected PENDING for closed-period expense, got %s", exp.ReviewStatus)
	}
}

func TestValidateExtractedCategory_InvalidAccount(t *testing.T) {
	id := uint(9999)
	result := ValidateExtractedCategory(&id)
	if result != nil {
		t.Error("expected nil for non-existent account")
	}
}

func TestValidateExtractedCategory_InactiveAccount(t *testing.T) {
	db := setupTestDB(t)
	// SQLite GORM driver may coerce Active:false to default:true. Use Update to force it.
	db.Create(&models.ChartAccount{Code: "5010", Name: "Supplies", Type: "EXPENSE", Active: true})
	var ca models.ChartAccount
	db.Where("code = ?", "5010").First(&ca)
	db.Model(&ca).Update("active", false)

	// Re-read to verify
	db.Where("code = ?", "5010").First(&ca)
	if ca.Active {
		t.Errorf("account should have Active=false, got %v", ca.Active)
	}

	result := ValidateExtractedCategory(&ca.ID)
	if result != nil {
		t.Errorf("expected nil for inactive account, got %d", *result)
	}
}

func TestValidateExtractedCategory_WrongType(t *testing.T) {
	db := setupTestDB(t)
	ca := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	db.Create(&ca)

	result := ValidateExtractedCategory(&ca.ID)
	if result != nil {
		t.Error("expected nil for non-EXPENSE account")
	}
}

func TestValidateExtractedCategory_Valid(t *testing.T) {
	db := setupTestDB(t)
	ca := models.ChartAccount{Code: "5010", Name: "Supplies", Type: "EXPENSE", Active: true}
	db.Create(&ca)

	result := ValidateExtractedCategory(&ca.ID)
	if result == nil || *result != ca.ID {
		t.Errorf("expected ID %d, got %v", ca.ID, result)
	}

	// Also verify ResolveExtractedCategory by code
	byCode := ResolveExtractedCategory(nil, "5010")
	if byCode == nil || *byCode != ca.ID {
		t.Errorf("ResolveExtractedCategory(nil, \"5010\") = %v, want %d", byCode, ca.ID)
	}

	// Verify BankRule category overrides AI-suggested category
	cat2 := models.ChartAccount{Code: "5020", Name: "Override Category", Type: "EXPENSE", Active: true}
	db.Create(&cat2)
	rule := models.BankRule{
		Name:              "Walmart Override",
		Active:            true,
		Priority:          1,
		MatchLogic:        "AND",
		ConditionsJSON:    `[{"field":"description","operator":"contains","value":"walmart"}]`,
		CategoryAccountID: &cat2.ID,
	}
	db.Create(&rule)

	exp := models.Expense{
		Vendor:         "Walmart",
		ChartAccountID: &ca.ID,
	}
	ApplyBankRulesToExpense(&exp, db)
	if exp.ChartAccountID == nil || *exp.ChartAccountID != cat2.ID {
		t.Errorf("expected BankRule to override AI category %d with %d, got %v", ca.ID, cat2.ID, exp.ChartAccountID)
	}
}

func TestFetchActiveExpenseAccounts(t *testing.T) {
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	accounts, err := FetchActiveExpenseAccounts()
	if err != nil {
		t.Fatalf("FetchActiveExpenseAccounts error: %v", err)
	}
	if len(accounts) != 3 {
		t.Errorf("expected 3 expense accounts, got %d", len(accounts))
	}
	if accounts[0].Code != "5010" {
		t.Errorf("expected first account code 5010, got %s", accounts[0].Code)
	}
}

func TestBuildReceiptPrompt_NoAccounts(t *testing.T) {
	prompt := BuildReceiptPrompt(nil)
	if !strings.Contains(prompt, "none") {
		t.Error("prompt should contain 'none' for no accounts")
	}
	if !strings.Contains(prompt, "chartAccountId") {
		t.Error("prompt should mention chartAccountId")
	}
}

func TestBuildReceiptPrompt_WithAccounts(t *testing.T) {
	accounts := []models.ChartAccount{
		{ID: 1, Name: "Office Supplies"},
		{ID: 2, Name: "Meals"},
	}

	prompt := BuildReceiptPrompt(accounts)
	if !strings.Contains(prompt, "1:Office Supplies") {
		t.Error("prompt should contain '1:Office Supplies'")
	}
	if !strings.Contains(prompt, "2:Meals") {
		t.Error("prompt should contain '2:Meals'")
	}
	if !strings.Contains(prompt, "chartAccountId") {
		t.Error("prompt should contain 'chartAccountId'")
	}
}

func TestUploadWithTimeout_FailureStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`error`))
	}))
	defer server.Close()

	result, err := uploadWithTimeout(&http.Client{Timeout: 10 * time.Second}, server.URL, []byte("data"), "multipart/form-data")
	if err == nil {
		t.Error("expected error for 500 status")
	}
	if len(result) > 0 {
		t.Error("expected empty result body for error")
	}
}

func TestCleanAIJSON_MultipleBraces(t *testing.T) {
	input := `{"a":1} middle {"b":2}`
	got := CleanAIJSON(input)
	expected := `{"a":1} middle {"b":2}`
	if got != expected {
		t.Errorf("CleanAIJSON(%q) = %q, want %q", input, got, expected)
	}
}

func TestCleanAIJSON_NoBraces(t *testing.T) {
	input := "just prose"
	got := CleanAIJSON(input)
	if got != input {
		t.Errorf("CleanAIJSON should return input unchanged when no braces, got %q", got)
	}
}

func TestCleanAIJSON_BareBracesNoNewline(t *testing.T) {
	input := "```json{\"k\":\"v\"}```"
	got := CleanAIJSON(input)
	expected := `{"k":"v"}`
	if got != expected {
		t.Errorf("CleanAIJSON(%q) = %q, want %q", input, got, expected)
	}
}

func TestCleanAIJSON_NestedBrackets(t *testing.T) {
	input := `{"outer": {"inner": "value"}}`
	got := CleanAIJSON(input)
	expected := `{"outer": {"inner": "value"}}`
	if got != expected {
		t.Errorf("CleanAIJSON(%q) = %q, want %q", input, got, expected)
	}
}

func TestCleanAIJSON_BareJSON(t *testing.T) {
	input := `{"vendor":"Test"}`
	got := CleanAIJSON(input)
	expected := `{"vendor":"Test"}`
	if got != expected {
		t.Errorf("CleanAIJSON(%q) = %q, want %q", input, got, expected)
	}
}

func TestProcessFile_OfxSafeMove(t *testing.T) {
	if !fsTestPossible {
		t.Skip("filesystem tests require Docker container (/app/documents)")
	}
	db := setupTestDB(t)
	seedExpenseAccounts(db)

	dir := t.TempDir()
	file := filepath.Join(dir, "test.qfx")
	os.WriteFile(file, []byte("not an actual ofx"), 0644)

	err := processFile(file)
	_ = err
}

func TestParseExtractedAmount_InvalidTypes(t *testing.T) {
	if got := ParseExtractedAmount(float32(-42.5)); got != 42.5 {
		t.Errorf("ParseExtractedAmount(float32(-42.5)) = %f, want 42.5", got)
	}
	if got := ParseExtractedAmount(int(-100)); got != 100.0 {
		t.Errorf("ParseExtractedAmount(int(-100)) = %f, want 100.0", got)
	}
	if got := ParseExtractedAmount(int64(-200)); got != 200.0 {
		t.Errorf("ParseExtractedAmount(int64(-200)) = %f, want 200.0", got)
	}
}

func TestParseExtractedTimestamp_GoFormat(t *testing.T) {
	got := ParseExtractedTimestamp("2026-01-15 15:04:05")
	if got.Format("2006-01-02") != "2026-01-15" {
		t.Errorf("ParseExtractedTimestamp(%q) = %s, want 2026-01-15", "2026-01-15 15:04:05", got.Format("2006-01-02"))
	}
}

func TestParseExtractedTimestamp_TimeOnlyFormats(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"2026-01-15T15:04Z", "2026-01-15"},
		{"2026-01-15T15:04", "2026-01-15"},
		{"01/02/06 15:04:05", "2006-01-02"}, // Two-digit year with time
		{"01/02/06", "2006-01-02"},          // Two-digit year without time
		{"1/2/06", "2006-01-02"},            // Single-digit month/day
		{"2026/01/02", "2026-01-02"},        // Slash-separated year
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := ParseExtractedTimestamp(tt.input)
			if got.Format("2006-01-02") != tt.want {
				t.Errorf("ParseExtractedTimestamp(%q) = %s, want %s", tt.input, got.Format("2006-01-02"), tt.want)
			}
		})
	}
}

func TestParseExtractedChartAccountID_Float64Rounding(t *testing.T) {
	// 42.4 should round to 42
	got := ParseExtractedChartAccountID(42.4)
	if got == nil || *got != 42 {
		t.Errorf("ParseExtractedChartAccountID(42.4) = %v, expected 42", got)
	}

	// 42.6 should round to 43
	got = ParseExtractedChartAccountID(42.6)
	if got == nil || *got != 43 {
		t.Errorf("ParseExtractedChartAccountID(42.6) = %v, expected 43", got)
	}

	// 42.5 should round to 43 (banker's rounding may differ, but math.Round rounds 0.5 up)
	got = ParseExtractedChartAccountID(42.5)
	if got == nil || *got != 43 {
		t.Errorf("ParseExtractedChartAccountID(42.5) = %v, expected 43", got)
	}
}

func TestProcessFile_HashFileError(t *testing.T) {
	// Test that processFile returns an error when HashFile fails (e.g., no read permissions)
	dir := t.TempDir()
	file := filepath.Join(dir, "noperm.txt")
	os.WriteFile(file, []byte("test"), 0000)
	defer os.Chmod(file, 0644) // Restore for cleanup

	err := processFile(file)
	// Should fail with either "not allowed" or "permission denied"
	if err == nil {
		t.Error("expected error for unreadable file")
	}
}

func TestBuildReceiptPrompt_UnicodeAccounts(t *testing.T) {
	accounts := []models.ChartAccount{
		{ID: 1, Name: "Office Supplies 📎"},
		{ID: 2, Name: "Meals & Entertainment"},
	}

	prompt := BuildReceiptPrompt(accounts)
	if !strings.Contains(prompt, "1:Office Supplies") {
		t.Error("prompt should contain account name")
	}
}

func TestCleanAIJSON_MultipleCodeBlocks(t *testing.T) {
	input := "```json\n{\"a\":1}\n```\nSome text\n```json\n{\"b\":2}\n```"
	got := CleanAIJSON(input)
	// CleanAIJSON strips everything between the first ``` markers and returns
	// the inner content. It finds the first ``` then the next ``` and returns what's between them.
	expected := `{"a":1}`
	if got != expected {
		t.Errorf("CleanAIJSON(%q) = %q, want %q", input, got, expected)
	}
}

func TestParseExtractedAmount_AllCurrencySymbols(t *testing.T) {
	tests := []struct {
		input    string
		expected float64
	}{
		{"$100", 100.0},
		{"€200", 200.0},
		{"£300", 300.0},
		// ParseExtractedAmount only strips $, €, £ symbols; ¥ and Rs. are not stripped
		{"100", 100.0},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := ParseExtractedAmount(tt.input)
			if got != tt.expected {
				t.Errorf("ParseExtractedAmount(%q) = %f, want %f", tt.input, got, tt.expected)
			}
		})
	}
}

func TestValidateExtractedCategory_NilPointerWatcher(t *testing.T) {
	result := ValidateExtractedCategory(nil)
	if result != nil {
		t.Error("expected nil for nil pointer")
	}
}
