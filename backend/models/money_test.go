package models_test

import (
	"encoding/json"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"reflex-tech-bookkeeping-app-api/models"
	"testing"
)

func TestMoney_Arithmetic(t *testing.T) {
	m1 := models.NewMoney(12.50)
	m2 := models.NewMoney(2.50)

	// Add
	sum := m1.Add(m2)
	if sum.Dollars() != 15.00 {
		t.Fatalf("Add: expected 15.00, got %.2f", sum.Dollars())
	}

	// Sub
	diff := m1.Sub(m2)
	if diff.Dollars() != 10.00 {
		t.Fatalf("Sub: expected 10.00, got %.2f", diff.Dollars())
	}

	// MulByInt
	mul := m2.MulByInt(3)
	if mul.Dollars() != 7.50 {
		t.Fatalf("MulByInt: expected 7.50, got %.2f", mul.Dollars())
	}

	// MulByInt with 0
	mulZero := m2.MulByInt(0)
	if mulZero.Dollars() != 0.00 {
		t.Fatalf("MulByInt(0): expected 0.00, got %.2f", mulZero.Dollars())
	}

	// Abs and Neg
	neg := m2.Neg()
	if neg.Dollars() != -2.50 {
		t.Fatalf("Neg: expected -2.50, got %.2f", neg.Dollars())
	}
	if !neg.IsNegative() {
		t.Fatalf("IsNegative: expected true for -2.50")
	}
	abs := neg.Abs()
	if abs.Dollars() != 2.50 {
		t.Fatalf("Abs: expected 2.50, got %.2f", abs.Dollars())
	}
	if !abs.IsPositive() {
		t.Fatalf("IsPositive: expected true for 2.50")
	}

	// GreaterThan / LessThan
	if !m1.GreaterThan(m2) {
		t.Fatalf("GreaterThan: expected 12.50 > 2.50")
	}
	if !m2.LessThan(m1) {
		t.Fatalf("LessThan: expected 2.50 < 12.50")
	}
}

func TestMoney_JSON(t *testing.T) {
	// Marshal
	m := models.NewMoney(4876.10)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("MarshalJSON error: %v", err)
	}
	if string(b) != "4876.10" {
		t.Fatalf("MarshalJSON expected '4876.10', got %s", string(b))
	}

	// Unmarshal number
	var unmarshaled models.Money
	if err := json.Unmarshal([]byte("4876.10"), &unmarshaled); err != nil {
		t.Fatalf("UnmarshalJSON number error: %v", err)
	}
	if unmarshaled.Dollars() != 4876.10 {
		t.Fatalf("UnmarshalJSON expected 4876.10, got %.2f", unmarshaled.Dollars())
	}

	// Unmarshal quoted string
	var fromString models.Money
	if err := json.Unmarshal([]byte(`"123.45"`), &fromString); err != nil {
		t.Fatalf("UnmarshalJSON string error: %v", err)
	}
	if fromString.Dollars() != 123.45 {
		t.Fatalf("UnmarshalJSON expected 123.45, got %.2f", fromString.Dollars())
	}
}

func TestAllocateCentsProportionally(t *testing.T) {
	// $10.00 (1000 cents) distributed equally across 3 items -> 334, 333, 333 (sums to 1000)
	got := models.AllocateCentsProportionally(1000, []int64{100, 100, 100})
	if len(got) != 3 || got[0]+got[1]+got[2] != 1000 {
		t.Fatalf("expected sum 1000 across 3 items, got %v", got)
	}
	if got[0] != 334 || got[1] != 333 || got[2] != 333 {
		t.Fatalf("expected [334, 333, 333], got %v", got)
	}

	// Proportional tax allocation: $8.00 (800 cents) across items [$40.00, $20.00, $20.00] -> [400, 200, 200]
	taxAlloc := models.AllocateCentsProportionally(800, []int64{4000, 2000, 2000})
	if taxAlloc[0] != 400 || taxAlloc[1] != 200 || taxAlloc[2] != 200 {
		t.Fatalf("expected [400, 200, 200], got %v", taxAlloc)
	}

	// Zero weights fallback
	zeroWeights := models.AllocateCentsProportionally(5, []int64{0, 0})
	if zeroWeights[0]+zeroWeights[1] != 5 {
		t.Fatalf("expected sum 5 on zero weights, got %v", zeroWeights)
	}
}

func TestMustParseMoney(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want int64
	}{
		{"positive", "1234.56", 123456},
		{"negative", "-99.99", -9999},
		{"zero", "0.00", 0},
		{"zero_str", "0", 0},
		{"whole", "50", 5000},
		{"rounds_half_up", "0.005", 1},
		{"rounds_half_down", "0.015", 2},
		{"empty", "", 0},
		{"invalid", "abc", 0},
		{"whitespace", "  42.00  ", 4200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := models.MustParseMoney(tt.in)
			if got.CentsValue() != tt.want {
				t.Errorf("MustParseMoney(%q) = %d cents, want %d", tt.in, got.CentsValue(), tt.want)
			}
		})
	}
}

func TestMoney_CentsValue(t *testing.T) {
	m := models.NewMoney(12.34)
	if got := m.CentsValue(); got != 1234 {
		t.Errorf("CentsValue() = %d, want 1234", got)
	}
}

func TestSumMoney(t *testing.T) {
	tests := []struct {
		name string
		in   []models.Money
		want int64
	}{
		{"empty", []models.Money{}, 0},
		{"single", []models.Money{models.NewMoney(10.00)}, 1000},
		{"positive", []models.Money{models.NewMoney(5.00), models.NewMoney(3.00), models.NewMoney(2.00)}, 1000},
		{"mixed", []models.Money{models.NewMoney(100.00), models.NewMoney(-30.00)}, 7000},
		{"overflow_check", []models.Money{models.NewMoney(1e8), models.NewMoney(1e8)}, 20000000000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := models.SumMoney(tt.in)
			if got.CentsValue() != tt.want {
				t.Errorf("SumMoney() = %d cents, want %d", got.CentsValue(), tt.want)
			}
		})
	}
}

func TestMoney_Scan(t *testing.T) {
	tests := []struct {
		name string
		in   interface{}
		want int64
	}{
		{"int64", int64(1234), 1234},
		{"int", int(1234), 1234},
		{"int32", int32(1234), 1234},
		{"uint", uint(1234), 1234},
		{"uint32", uint32(1234), 1234},
		{"uint64", uint64(1234), 1234},
		{"float64", float64(12.34), 1234},
		{"float32", float32(12.34), 1234},
		{"[]byte", []byte("1234.56"), 123456},
		{"string", "1234.56", 123456},
		{"quoted_string", `"1234.56"`, 123456},
		{"nil", nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var m models.Money
			if err := m.Scan(tt.in); err != nil {
				t.Fatalf("Scan(%T) error: %v", tt.in, err)
			}
			if got := m.CentsValue(); got != tt.want {
				t.Errorf("Scan(%T) = %d cents, want %d", tt.in, got, tt.want)
			}
		})
	}
	// Unsupported type
	var m2 models.Money
	if err := m2.Scan(true); err == nil {
		t.Error("Scan(bool) should error")
	}
}

func TestMoney_Value(t *testing.T) {
	m := models.NewMoney(12.34)
	v, err := m.Value()
	if err != nil {
		t.Fatalf("Value() error: %v", err)
	}
	fv, ok := v.(float64)
	if !ok {
		t.Fatalf("Value() = %T, want float64", v)
	}
	if fv != 12.34 {
		t.Errorf("Value() = %v, want 12.34", fv)
	}
}

func TestMoney_PercentOf(t *testing.T) {
	tests := []struct {
		name  string
		in    float64
		cents int64
		want  int64
	}{
		{"10pct_of_100", 10, 10000, 1000},     // 10% of $100 = $10
		{"29pct_of_970_70", 2.9, 97070, 2815}, // ~2.9% of $970.70 = $28.15 (floor)
		{"zero_rate", 0, 10000, 0},
		{"round_up", 33.33, 1000000, 333300}, // 33.33% of $10,000
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := models.Money{Cents: tt.cents}
			got := m.PercentOf(tt.in)
			if got.CentsValue() != tt.want {
				t.Errorf("PercentOf(%v) = %d cents, want %d", tt.in, got.CentsValue(), tt.want)
			}
		})
	}
}

func TestMoney_JSON_RoundTrip(t *testing.T) {
	original := models.NewMoney(99.99)
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal error: %v", err)
	}
	var result models.Money
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}
	if result.Dollars() != original.Dollars() {
		t.Errorf("round-trip: %.2f -> %.2f", original.Dollars(), result.Dollars())
	}
}

func TestMoney_MarshalSpecialValues(t *testing.T) {
	tests := []struct {
		name string
		doll float64
		want string
	}{
		{"zero", 0, "0.00"},
		{"negative", -10.50, "-10.50"},
		{"large", 1234567.89, "1234567.89"},
		{"trailing_zero", 100.10, "100.10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := models.NewMoney(tt.doll)
			data, err := json.Marshal(m)
			if err != nil {
				t.Fatalf("Marshal error: %v", err)
			}
			if string(data) != tt.want {
				t.Errorf("Marshal(%v) = %s, want %s", tt.doll, string(data), tt.want)
			}
		})
	}
}

func TestMoney_UnmarshalJSON_EdgeCases(t *testing.T) {
	tests := []struct {
		name string
		data string
		want int64
	}{
		{"null", "null", 0},
		{"empty_str", `""`, 0},
		{"quoted_number", `"42.50"`, 4250},
		{"leading_zeros", `"0042.50"`, 4250},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var m models.Money
			if err := json.Unmarshal([]byte(tt.data), &m); err != nil {
				t.Fatalf("UnmarshalJSON(%s) error: %v", tt.data, err)
			}
			if m.CentsValue() != tt.want {
				t.Errorf("UnmarshalJSON(%s) = %d cents, want %d", tt.data, m.CentsValue(), tt.want)
			}
		})
	}
}

func TestMoney_FullMethodCoverage(t *testing.T) {
	zero := models.Money{Cents: 0}
	pos := models.NewMoney(15.25)
	neg := models.NewMoney(-15.25)

	if !zero.IsZero() || pos.IsZero() {
		t.Errorf("IsZero failed: zero=%v pos=%v", zero.IsZero(), pos.IsZero())
	}
	if pos.Abs().Cents != 1525 || neg.Abs().Cents != 1525 {
		t.Errorf("Abs failed: pos=%d neg=%d", pos.Abs().Cents, neg.Abs().Cents)
	}

	// Scan error branches & integer variants
	var scanned models.Money
	if err := scanned.Scan(int(100)); err != nil || scanned.Cents != 100 {
		t.Errorf("Scan(int) = %v, %d", err, scanned.Cents)
	}
	if err := scanned.Scan(int32(200)); err != nil || scanned.Cents != 200 {
		t.Errorf("Scan(int32) = %v, %d", err, scanned.Cents)
	}
	if err := scanned.Scan(uint(300)); err != nil || scanned.Cents != 300 {
		t.Errorf("Scan(uint) = %v, %d", err, scanned.Cents)
	}
	if err := scanned.Scan(uint32(400)); err != nil || scanned.Cents != 400 {
		t.Errorf("Scan(uint32) = %v, %d", err, scanned.Cents)
	}
	if err := scanned.Scan(uint64(500)); err != nil || scanned.Cents != 500 {
		t.Errorf("Scan(uint64) = %v, %d", err, scanned.Cents)
	}
	if err := scanned.Scan(float32(1.50)); err != nil || scanned.Cents != 150 {
		t.Errorf("Scan(float32) = %v, %d", err, scanned.Cents)
	}
	if err := scanned.Scan([]byte("not-a-number")); err == nil {
		t.Error("expected Scan([]byte invalid) error")
	}
	if err := scanned.Scan("not-a-number"); err == nil {
		t.Error("expected Scan(string invalid) error")
	}
	if err := scanned.Scan(struct{}{}); err == nil {
		t.Error("expected Scan(struct) unsupported type error")
	}

	// UnmarshalJSON error branch
	if err := scanned.UnmarshalJSON([]byte(`"invalid"`)); err == nil {
		t.Error("expected UnmarshalJSON error on invalid input")
	}

	// GormDBDataType for sqlite ("real") and postgres ("decimal(12,2)")
	sqliteDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	if got := zero.GormDBDataType(sqliteDB, nil); got != "real" {
		t.Errorf("GormDBDataType(sqlite) = %q, want real", got)
	}
	pgDB := &gorm.DB{Config: &gorm.Config{Dialector: postgres.New(postgres.Config{})}}
	if got := zero.GormDBDataType(pgDB, nil); got != "decimal(12,2)" {
		t.Errorf("GormDBDataType(postgres) = %q, want decimal(12,2)", got)
	}
}
