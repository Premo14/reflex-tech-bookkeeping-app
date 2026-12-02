package utils

import (
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/models"
)

func TestGenerateLoanAmortizationSchedule(t *testing.T) {
	// 1. Standard 6.5% / 12mo on odd principal ($10,000.01)
	loan := models.LoanAccount{
		OriginalPrincipal:     models.NewMoneyFromCents(1000001),
		AnnualInterestRateBps: 650,
		TermMonths:            12,
		FirstPaymentDate:      time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}
	pmt := CalculateMonthlyLoanPaymentCents(loan.OriginalPrincipal.Cents, loan.AnnualInterestRateBps, loan.TermMonths)
	if pmt <= 0 {
		t.Fatalf("expected positive monthly payment, got %d", pmt)
	}
	lines := GenerateLoanAmortizationSchedule(loan)
	if len(lines) != 12 {
		t.Fatalf("expected 12 lines, got %d", len(lines))
	}
	var princSum int64
	for _, l := range lines {
		princSum += l.PrincipalAmount.Cents
		if l.PaymentAmount.Cents != l.PrincipalAmount.Cents+l.InterestAmount.Cents {
			t.Fatalf("line %d payment != principal + interest", l.PaymentNumber)
		}
	}
	if princSum != loan.OriginalPrincipal.Cents {
		t.Fatalf("expected exact principal sum %d, got %d", loan.OriginalPrincipal.Cents, princSum)
	}
	if lines[len(lines)-1].EndingBalance.Cents != 0 {
		t.Fatalf("expected final ending balance 0, got %d", lines[len(lines)-1].EndingBalance.Cents)
	}

	// 2. 0% / 12mo must not NaN or fail
	zeroLoan := models.LoanAccount{
		OriginalPrincipal:     models.NewMoneyFromCents(1000001),
		AnnualInterestRateBps: 0,
		TermMonths:            12,
		FirstPaymentDate:      time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}
	zeroPmt := CalculateMonthlyLoanPaymentCents(zeroLoan.OriginalPrincipal.Cents, 0, 12)
	if zeroPmt <= 0 {
		t.Fatalf("expected positive zero-rate payment, got %d", zeroPmt)
	}
	zeroLines := GenerateLoanAmortizationSchedule(zeroLoan)
	if len(zeroLines) != 12 {
		t.Fatalf("expected 12 zero-rate lines, got %d", len(zeroLines))
	}
	var zeroPrincSum int64
	for _, l := range zeroLines {
		if l.InterestAmount.Cents != 0 {
			t.Fatalf("expected 0 interest on 0%% loan, got %d", l.InterestAmount.Cents)
		}
		zeroPrincSum += l.PrincipalAmount.Cents
	}
	if zeroPrincSum != zeroLoan.OriginalPrincipal.Cents {
		t.Fatalf("expected zero-rate principal sum %d, got %d", zeroLoan.OriginalPrincipal.Cents, zeroPrincSum)
	}
	if zeroLines[len(zeroLines)-1].EndingBalance.Cents != 0 {
		t.Fatalf("expected zero-rate ending balance 0, got %d", zeroLines[len(zeroLines)-1].EndingBalance.Cents)
	}
}
