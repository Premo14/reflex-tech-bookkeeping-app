package utils

import (
	"fmt"
	"math"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"gorm.io/gorm"
)

// CalculateMonthlyLoanPaymentCents computes fixed monthly payment in cents for principal,
// annual interest rate in basis points (e.g. 600 = 6.00%), and term in months.
func CalculateMonthlyLoanPaymentCents(principalCents int64, annualRateBps int, termMonths int) int64 {
	if principalCents <= 0 || termMonths <= 0 {
		return 0
	}
	if annualRateBps <= 0 {
		return int64(math.Round(float64(principalCents) / float64(termMonths)))
	}
	r := (float64(annualRateBps) / 10000.0) / 12.0
	factor := math.Pow(1+r, float64(termMonths))
	pmt := float64(principalCents) * (r * factor) / (factor - 1)
	return int64(math.Round(pmt))
}

// GenerateLoanAmortizationSchedule builds 1..TermMonths amortization schedule lines closing EndingBalance to $0.00.
func GenerateLoanAmortizationSchedule(loan models.LoanAccount) []models.LoanScheduleLine {
	principal := loan.OriginalPrincipal.Cents
	if principal <= 0 || loan.TermMonths <= 0 {
		return nil
	}
	pmtCents := loan.MonthlyPayment.Cents
	if pmtCents <= 0 {
		pmtCents = CalculateMonthlyLoanPaymentCents(principal, loan.AnnualInterestRateBps, loan.TermMonths)
	}
	monthlyRate := (float64(loan.AnnualInterestRateBps) / 10000.0) / 12.0

	lines := make([]models.LoanScheduleLine, 0, loan.TermMonths)
	balance := principal
	for m := 1; m <= loan.TermMonths && balance > 0; m++ {
		due := loan.FirstPaymentDate.AddDate(0, m-1, 0)
		interest := int64(math.Round(float64(balance) * monthlyRate))
		var princ, pay int64
		if m == loan.TermMonths || (pmtCents-interest) >= balance {
			princ = balance
			pay = princ + interest
		} else {
			pay = pmtCents
			princ = pay - interest
			if princ < 0 {
				princ = 0
			}
		}
		endBal := balance - princ
		lines = append(lines, models.LoanScheduleLine{
			PaymentNumber:    m,
			DueDate:          due,
			BeginningBalance: models.Money{Cents: balance},
			PaymentAmount:    models.Money{Cents: pay},
			PrincipalAmount:  models.Money{Cents: princ},
			InterestAmount:   models.Money{Cents: interest},
			EndingBalance:    models.Money{Cents: endBal},
			Status:           "SCHEDULED",
		})
		balance = endBal
	}
	return lines
}

// PostLoanSchedulePayment records a loan payment split cleanly into Principal (DR Loan Liability)
// and Interest (DR Interest Expense 5710), either linking an existing BankTransaction via splits
// or posting a direct balanced LOAN_PAYMENT JournalEntry.
func PostLoanSchedulePayment(database *gorm.DB, lineID uint, paymentBankAccountID uint, bankTxID *uint, paidDate time.Time) (*models.LoanScheduleLine, error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if IsDateInClosedPeriod(paidDate) {
		return nil, fmt.Errorf("CLOSED_PERIOD: cannot record loan payment in a closed accounting period")
	}

	sys := LoadSystemAccountIDs(database)
	var line models.LoanScheduleLine
	err := database.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&line, lineID).Error; err != nil {
			return fmt.Errorf("loan schedule line not found")
		}
		if line.Status == "PAID" {
			return fmt.Errorf("loan payment #%d is already marked PAID", line.PaymentNumber)
		}
		var loan models.LoanAccount
		if err := tx.First(&loan, line.LoanID).Error; err != nil {
			return fmt.Errorf("loan account not found")
		}

		if paymentBankAccountID == 0 && loan.PaymentBankAccountID != nil {
			paymentBankAccountID = *loan.PaymentBankAccountID
		}
		if paymentBankAccountID == 0 {
			paymentBankAccountID = sys.CheckingID
		}

		pd := paidDate
		if bankTxID != nil && *bankTxID > 0 {
			var bt models.BankTransaction
			if err := tx.First(&bt, *bankTxID).Error; err != nil {
				return fmt.Errorf("bank transaction not found")
			}
			if IsDateInClosedPeriod(bt.Date) {
				return fmt.Errorf("bank transaction falls in a closed period")
			}
			tx.Where("bank_transaction_id = ?", bt.ID).Delete(&models.BankTransactionSplit{})
			splits := []models.BankTransactionSplit{
				{
					BankTransactionID: bt.ID,
					ChartAccountID:    &loan.ChartAccountID,
					Description:       fmt.Sprintf("%s Payment #%d — Principal", loan.Name, line.PaymentNumber),
					Amount:            models.Money{Cents: -line.PrincipalAmount.Cents},
				},
			}
			if line.InterestAmount.Cents > 0 {
				splits = append(splits, models.BankTransactionSplit{
					BankTransactionID: bt.ID,
					ChartAccountID:    &loan.InterestAccountID,
					Description:       fmt.Sprintf("%s Payment #%d — Interest", loan.Name, line.PaymentNumber),
					Amount:            models.Money{Cents: -line.InterestAmount.Cents},
				})
			}
			for _, sp := range splits {
				if err := tx.Create(&sp).Error; err != nil {
					return err
				}
			}
			if err := tx.Model(&bt).Updates(map[string]interface{}{
				"category_account_id": nil,
				"allocation_status":   "BALANCED",
				"review_status":       "APPROVED",
			}).Error; err != nil {
				return err
			}
			if err := SyncBankTransactionJournalEntry(tx, bt.ID); err != nil {
				return err
			}
			line.BankTransactionID = &bt.ID
			pd = bt.Date
		} else {
			lid := line.ID
			jeLines := []models.JournalLine{
				{
					LineOrder:      0,
					ChartAccountID: loan.ChartAccountID,
					Debit:          line.PrincipalAmount,
					Description:    fmt.Sprintf("%s Payment #%d — Principal", loan.Name, line.PaymentNumber),
					VendorOrClient: loan.LenderName,
				},
			}
			if line.InterestAmount.Cents > 0 {
				jeLines = append(jeLines, models.JournalLine{
					LineOrder:      1,
					ChartAccountID: loan.InterestAccountID,
					Debit:          line.InterestAmount,
					Description:    fmt.Sprintf("%s Payment #%d — Interest", loan.Name, line.PaymentNumber),
					VendorOrClient: loan.LenderName,
				})
			}
			jeLines = append(jeLines, models.JournalLine{
				LineOrder:      len(jeLines),
				ChartAccountID: paymentBankAccountID,
				Credit:         line.PaymentAmount,
				Description:    fmt.Sprintf("%s Payment #%d", loan.Name, line.PaymentNumber),
				VendorOrClient: loan.LenderName,
			})
			je := models.JournalEntry{
				EntryNumber: fmt.Sprintf("JE-LOAN-%d-%d", loan.ID, line.PaymentNumber),
				EntryDate:   pd,
				CashDate:    &pd,
				Memo:        fmt.Sprintf("Loan Payment #%d — %s", line.PaymentNumber, loan.Name),
				SourceType:  "LOAN_PAYMENT",
				SourceID:    &lid,
				BasisScope:  "BOTH",
				Status:      "POSTED",
				Lines:       jeLines,
			}
			if err := tx.Create(&je).Error; err != nil {
				return err
			}
			line.JournalEntryID = &je.ID
		}

		line.Status = "PAID"
		line.PaidDate = &pd
		if err := tx.Save(&line).Error; err != nil {
			return err
		}

		newRem := loan.RemainingPrincipal.Cents - line.PrincipalAmount.Cents
		if newRem < 0 {
			newRem = 0
		}
		loan.RemainingPrincipal = models.Money{Cents: newRem}
		if newRem == 0 {
			loan.Status = "PAID_OFF"
		}
		return tx.Save(&loan).Error
	})
	if err != nil {
		return nil, err
	}
	return &line, nil
}

// PayoffLoan settles the entire remaining principal of a loan along with optional prepayment
// interest and penalty fees, marking all remaining SCHEDULED amortization lines SKIPPED.
func PayoffLoan(database *gorm.DB, loanID uint, payoffDate time.Time, prepayInterest, prepayPenalty models.Money, penaltyAccountID *uint, paymentBankAccountID uint, bankTxID *uint, notes string) (*models.LoanAccount, *models.JournalEntry, error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return nil, nil, fmt.Errorf("database not initialized")
	}
	if IsDateInClosedPeriod(payoffDate) {
		return nil, nil, fmt.Errorf("CLOSED_PERIOD: cannot record loan payoff in a closed accounting period")
	}

	sys := LoadSystemAccountIDs(database)
	var loan models.LoanAccount
	var createdJE *models.JournalEntry

	err := database.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&loan, loanID).Error; err != nil {
			return fmt.Errorf("NOT_FOUND: loan account not found")
		}
		if loan.Status != "ACTIVE" || loan.RemainingPrincipal.Cents <= 0 {
			return fmt.Errorf("CONFLICT: loan is already paid off or inactive")
		}

		if paymentBankAccountID == 0 && loan.PaymentBankAccountID != nil {
			paymentBankAccountID = *loan.PaymentBankAccountID
		}
		if paymentBankAccountID == 0 {
			paymentBankAccountID = sys.CheckingID
		}

		penAcctID := loan.InterestAccountID
		if penaltyAccountID != nil && *penaltyAccountID > 0 {
			penAcctID = *penaltyAccountID
		}

		princCents := loan.RemainingPrincipal.Cents
		intCents := prepayInterest.Abs().Cents
		penCents := prepayPenalty.Abs().Cents
		totalPayoutCents := princCents + intCents + penCents

		pd := payoffDate
		if bankTxID != nil && *bankTxID > 0 {
			var bt models.BankTransaction
			if err := tx.First(&bt, *bankTxID).Error; err != nil {
				return fmt.Errorf("NOT_FOUND: bank transaction not found")
			}
			if IsDateInClosedPeriod(bt.Date) {
				return fmt.Errorf("CLOSED_PERIOD: bank transaction falls in a closed accounting period")
			}
			if bt.Amount.Cents >= 0 {
				return fmt.Errorf("linked bank transaction must be a negative outflow")
			}
			tx.Where("bank_transaction_id = ?", bt.ID).Delete(&models.BankTransactionSplit{})
			splits := []models.BankTransactionSplit{
				{
					BankTransactionID: bt.ID,
					ChartAccountID:    &loan.ChartAccountID,
					Description:       fmt.Sprintf("%s Early Payoff — Principal", loan.Name),
					Amount:            models.Money{Cents: -princCents},
				},
			}
			if intCents > 0 {
				splits = append(splits, models.BankTransactionSplit{
					BankTransactionID: bt.ID,
					ChartAccountID:    &loan.InterestAccountID,
					Description:       fmt.Sprintf("%s Early Payoff — Interest", loan.Name),
					Amount:            models.Money{Cents: -intCents},
				})
			}
			if penCents > 0 {
				splits = append(splits, models.BankTransactionSplit{
					BankTransactionID: bt.ID,
					ChartAccountID:    &penAcctID,
					Description:       fmt.Sprintf("%s Early Payoff — Penalty", loan.Name),
					Amount:            models.Money{Cents: -penCents},
				})
			}
			for _, sp := range splits {
				if err := tx.Create(&sp).Error; err != nil {
					return err
				}
			}
			if err := tx.Model(&bt).Updates(map[string]interface{}{
				"category_account_id": nil,
				"allocation_status":   "BALANCED",
				"review_status":       "APPROVED",
			}).Error; err != nil {
				return err
			}
			if err := SyncBankTransactionJournalEntry(tx, bt.ID); err != nil {
				return err
			}
		} else {
			lid := loan.ID
			jeLines := []models.JournalLine{
				{
					LineOrder:      0,
					ChartAccountID: loan.ChartAccountID,
					Debit:          models.Money{Cents: princCents},
					Description:    fmt.Sprintf("%s Early Payoff — Principal", loan.Name),
					VendorOrClient: loan.LenderName,
				},
			}
			if intCents > 0 {
				jeLines = append(jeLines, models.JournalLine{
					LineOrder:      len(jeLines),
					ChartAccountID: loan.InterestAccountID,
					Debit:          models.Money{Cents: intCents},
					Description:    fmt.Sprintf("%s Early Payoff — Prepayment Interest", loan.Name),
					VendorOrClient: loan.LenderName,
				})
			}
			if penCents > 0 {
				jeLines = append(jeLines, models.JournalLine{
					LineOrder:      len(jeLines),
					ChartAccountID: penAcctID,
					Debit:          models.Money{Cents: penCents},
					Description:    fmt.Sprintf("%s Early Payoff — Prepayment Penalty", loan.Name),
					VendorOrClient: loan.LenderName,
				})
			}
			jeLines = append(jeLines, models.JournalLine{
				LineOrder:      len(jeLines),
				ChartAccountID: paymentBankAccountID,
				Credit:         models.Money{Cents: totalPayoutCents},
				Description:    fmt.Sprintf("%s Early Payoff", loan.Name),
				VendorOrClient: loan.LenderName,
			})
			je := models.JournalEntry{
				EntryNumber: fmt.Sprintf("JE-LOAN-PAYOFF-%d-%d", loan.ID, pd.Unix()),
				EntryDate:   pd,
				CashDate:    &pd,
				Memo:        fmt.Sprintf("Loan Early Payoff — %s", loan.Name),
				SourceType:  "LOAN_PAYMENT",
				SourceID:    &lid,
				BasisScope:  "BOTH",
				Status:      "POSTED",
				Lines:       jeLines,
			}
			if err := tx.Create(&je).Error; err != nil {
				return err
			}
			createdJE = &je
		}

		if err := tx.Model(&models.LoanScheduleLine{}).
			Where("loan_id = ? AND status = 'SCHEDULED'", loan.ID).
			Update("status", "SKIPPED").Error; err != nil {
			return err
		}

		loan.RemainingPrincipal = models.NewMoneyFromCents(0)
		loan.Status = "PAID_OFF"
		if trimmed := strings.TrimSpace(notes); trimmed != "" {
			if loan.Notes != "" {
				loan.Notes = loan.Notes + "\n" + trimmed
			} else {
				loan.Notes = trimmed
			}
		}
		return tx.Save(&loan).Error
	})
	if err != nil {
		return nil, nil, err
	}
	return &loan, createdJE, nil
}

// ReverseLoanSchedulePayment reverses a PAID loan schedule payment inside an open period.
func ReverseLoanSchedulePayment(database *gorm.DB, lineID uint) (*models.LoanScheduleLine, error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	var line models.LoanScheduleLine
	err := database.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&line, lineID).Error; err != nil {
			return fmt.Errorf("NOT_FOUND: loan schedule line not found")
		}
		if line.Status != "PAID" {
			return fmt.Errorf("CONFLICT: loan schedule line is not PAID")
		}
		if line.PaidDate != nil && IsDateInClosedPeriod(*line.PaidDate) {
			return fmt.Errorf("CLOSED_PERIOD: cannot reverse loan payment in a closed accounting period")
		}
		var loan models.LoanAccount
		if err := tx.First(&loan, line.LoanID).Error; err != nil {
			return fmt.Errorf("NOT_FOUND: loan account not found")
		}

		if line.JournalEntryID != nil && *line.JournalEntryID > 0 {
			if err := tx.Model(&models.JournalEntry{}).Where("id = ?", *line.JournalEntryID).Update("status", "VOIDED").Error; err != nil {
				return err
			}
		}
		if line.BankTransactionID != nil && *line.BankTransactionID > 0 {
			var bt models.BankTransaction
			if err := tx.First(&bt, *line.BankTransactionID).Error; err == nil {
				if IsDateInClosedPeriod(bt.Date) {
					return fmt.Errorf("CLOSED_PERIOD: linked bank transaction falls in a closed accounting period")
				}
				tx.Where("bank_transaction_id = ?", bt.ID).Delete(&models.BankTransactionSplit{})
				if err := tx.Model(&bt).Update("allocation_status", "UNLINKED").Error; err != nil {
					return err
				}
				if err := SyncBankTransactionJournalEntry(tx, bt.ID); err != nil {
					return err
				}
			}
		}

		loan.RemainingPrincipal = models.NewMoneyFromCents(loan.RemainingPrincipal.Cents + line.PrincipalAmount.Cents)
		loan.Status = "ACTIVE"
		if err := tx.Save(&loan).Error; err != nil {
			return err
		}

		line.Status = "SCHEDULED"
		line.PaidDate = nil
		line.JournalEntryID = nil
		line.BankTransactionID = nil
		return tx.Save(&line).Error
	})
	if err != nil {
		return nil, err
	}
	return &line, nil
}
