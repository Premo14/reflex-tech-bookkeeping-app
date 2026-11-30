package utils

import (
	"fmt"
	"math"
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
