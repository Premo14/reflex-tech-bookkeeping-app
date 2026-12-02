package utils

import (
	"testing"
	"time"
)

func TestGenerateAccrualPeriodLines(t *testing.T) {
	start := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)
	const totalCents int64 = 100000 // $1,000.00 across 4 calendar months with partial first/last

	for _, method := range []string{"STRAIGHT_LINE_MONTHLY", "DAILY_PRO_RATA"} {
		lines := GenerateAccrualPeriodLines(start, end, totalCents, method)
		if len(lines) != 4 {
			t.Fatalf("%s: expected 4 period lines, got %d", method, len(lines))
		}
		var sum int64
		for _, l := range lines {
			if l.Amount.Cents <= 0 {
				t.Fatalf("%s: expected positive period amount on period %d, got %d", method, l.PeriodIndex, l.Amount.Cents)
			}
			sum += l.Amount.Cents
		}
		if sum != totalCents {
			t.Fatalf("%s: expected exact sum %d cents with zero drift, got %d", method, totalCents, sum)
		}
	}

	// Daily pro-rata must weight full middle month (March 31 days) strictly higher than partial April (10 days)
	daily := GenerateAccrualPeriodLines(start, end, totalCents, "DAILY_PRO_RATA")
	if daily[2].Amount.Cents <= daily[3].Amount.Cents {
		t.Fatalf("expected March (%d) > partial April (%d) under DAILY_PRO_RATA", daily[2].Amount.Cents, daily[3].Amount.Cents)
	}
}
