package utils

import (
	"testing"

	"reflex-tech-bookkeeping-app-api/models"
)

func TestCalculateMonthlyBookDepreciationCents(t *testing.T) {
	// Salvage == Cost -> 0
	noDepr := models.FixedAsset{
		CostBasis:            models.NewMoneyFromCents(500000),
		SalvageValue:         models.NewMoneyFromCents(500000),
		BookMethod:           "STRAIGHT_LINE",
		BookUsefulLifeMonths: 60,
	}
	if got := CalculateMonthlyBookDepreciationCents(noDepr, 0); got != 0 {
		t.Fatalf("expected 0 when salvage == cost, got %d", got)
	}

	// Straight-Line exact cap on final month (100004 / 12 = 8333.67 -> rounds to 8334; month 12 caps cleanly at 8330)
	sl := models.FixedAsset{
		CostBasis:            models.NewMoneyFromCents(100004),
		SalvageValue:         models.NewMoneyFromCents(0),
		BookMethod:           "STRAIGHT_LINE",
		BookUsefulLifeMonths: 12,
	}
	var accum int64
	for m := 1; m <= 12; m++ {
		d := CalculateMonthlyBookDepreciationCents(sl, accum)
		if d <= 0 {
			t.Fatalf("expected positive SL depreciation at month %d, got %d", m, d)
		}
		accum += d
	}
	if accum != 100004 {
		t.Fatalf("expected total SL depreciation capped cleanly at 100004, got %d", accum)
	}
	if extra := CalculateMonthlyBookDepreciationCents(sl, accum); extra != 0 {
		t.Fatalf("expected 0 after fully depreciated, got %d", extra)
	}

	// Double-Declining capped at depreciable base ($10,000 cost, $1,000 salvage, 24m)
	ddb := models.FixedAsset{
		CostBasis:            models.NewMoneyFromCents(1000000),
		SalvageValue:         models.NewMoneyFromCents(100000),
		BookMethod:           "DOUBLE_DECLINING",
		BookUsefulLifeMonths: 24,
	}
	var ddbAccum int64
	for m := 1; m <= 60; m++ {
		d := CalculateMonthlyBookDepreciationCents(ddb, ddbAccum)
		ddbAccum += d
	}
	if ddbAccum != 900000 {
		t.Fatalf("expected DDB capped at depreciable base 900000, got %d", ddbAccum)
	}
}

func TestCalculateMonthlyTaxDepreciationCents(t *testing.T) {
	// Section 179 takes full cost in month 1, 0 thereafter
	s179 := models.FixedAsset{
		CostBasis:        models.NewMoneyFromCents(450000),
		TaxMethod:        "SECTION_179",
		Section179Amount: models.NewMoneyFromCents(450000),
	}
	if m1 := CalculateMonthlyTaxDepreciationCents(s179, 1, 0); m1 != 450000 {
		t.Fatalf("expected full 450000 Section 179 in month 1, got %d", m1)
	}
	if m2 := CalculateMonthlyTaxDepreciationCents(s179, 2, 450000); m2 != 0 {
		t.Fatalf("expected 0 Section 179 in month 2, got %d", m2)
	}

	// MACRS 5yr cumulative across recovery years equals 100% of cost ($12,000.00)
	macrs5 := models.FixedAsset{
		CostBasis: models.NewMoneyFromCents(1200000),
		TaxMethod: "MACRS_5YR",
	}
	var accum5 int64
	for m := 1; m <= 72; m++ {
		accum5 += CalculateMonthlyTaxDepreciationCents(macrs5, m, accum5)
	}
	if accum5 != 1200000 {
		t.Fatalf("expected MACRS_5YR total 1200000 cents, got %d", accum5)
	}

	// MACRS 7yr & 15yr non-zero and bounded by cost
	for _, method := range []string{"MACRS_7YR", "MACRS_15YR"} {
		a := models.FixedAsset{
			CostBasis: models.NewMoneyFromCents(2400000),
			TaxMethod: method,
		}
		var tot int64
		for m := 1; m <= 192; m++ {
			tot += CalculateMonthlyTaxDepreciationCents(a, m, tot)
		}
		if tot <= 2390000 || tot > 2400000 {
			t.Fatalf("expected %s cumulative near/bounded by 2400000, got %d", method, tot)
		}
	}

	// Bonus 60% + MACRS 5yr remainder on $10,000.00
	bonus := models.FixedAsset{
		CostBasis:    models.NewMoneyFromCents(1000000),
		TaxMethod:    "BONUS",
		BonusDeprPct: 60,
	}
	m1Bonus := CalculateMonthlyTaxDepreciationCents(bonus, 1, 0)
	if m1Bonus < 600000 {
		t.Fatalf("expected month 1 bonus >= 600000, got %d", m1Bonus)
	}
	accumBonus := m1Bonus
	for m := 2; m <= 72; m++ {
		accumBonus += CalculateMonthlyTaxDepreciationCents(bonus, m, accumBonus)
	}
	if accumBonus <= 999000 || accumBonus > 1000000 {
		t.Fatalf("expected bonus cumulative bounded cleanly by 1000000, got %d", accumBonus)
	}
}
