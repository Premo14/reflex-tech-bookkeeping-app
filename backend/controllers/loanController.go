package controllers

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// GetLoans lists all LoanAccounts with their amortization schedules.
func GetLoans(c fiber.Ctx) error {
	var loans []models.LoanAccount
	if err := db.DB.Preload("ChartAccount").Preload("InterestAccount").Preload("PaymentBankAccount").
		Preload("ScheduleLines", func(db *gorm.DB) *gorm.DB {
			return db.Order("payment_number ASC")
		}).
		Order("start_date DESC, id DESC").
		Find(&loans).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"loans": loans})
}

// CreateLoan creates a LoanAccount and generates its principal & interest amortization table.
func CreateLoan(c fiber.Ctx) error {
	var req struct {
		LoanNumber            string       `json:"loanNumber"`
		Name                  string       `json:"name"`
		LenderName            string       `json:"lenderName"`
		ChartAccountID        uint         `json:"chartAccountId"`
		InterestAccountID     uint         `json:"interestAccountId"`
		PaymentBankAccountID  *uint        `json:"paymentBankAccountId"`
		OriginalPrincipal     models.Money `json:"originalPrincipal"`
		AnnualInterestRateBps int          `json:"annualInterestRateBps"`
		AnnualInterestRatePct float64      `json:"annualInterestRatePct"`
		TermMonths            int          `json:"termMonths"`
		StartDate             string       `json:"startDate"`
		FirstPaymentDate      string       `json:"firstPaymentDate"`
		MonthlyPayment        models.Money `json:"monthlyPayment"`
		Notes                 string       `json:"notes"`
	}
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || req.OriginalPrincipal.Cents <= 0 || req.TermMonths <= 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "name, positive originalPrincipal, and termMonths are required"})
	}

	startDate := time.Now().UTC()
	if strings.TrimSpace(req.StartDate) != "" {
		p, err := parseDateFlexible(req.StartDate)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid startDate"})
		}
		startDate = p
	}
	firstDate := startDate.AddDate(0, 1, 0)
	if strings.TrimSpace(req.FirstPaymentDate) != "" {
		p, err := parseDateFlexible(req.FirstPaymentDate)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid firstPaymentDate"})
		}
		firstDate = p
	}
	if utils.IsDateInClosedPeriod(startDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot create loan starting in a closed accounting period"})
	}

	sys := utils.LoadSystemAccountIDs(db.DB)
	liabID := req.ChartAccountID
	if liabID == 0 {
		if acc, ok := sys.ByCode["2510"]; ok {
			liabID = acc.ID
		}
	}
	intID := req.InterestAccountID
	if intID == 0 {
		if acc, ok := sys.ByCode["5710"]; ok {
			intID = acc.ID
		}
	}
	if liabID == 0 || intID == 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Loan Liability (2510) and Interest Expense (5710) accounts are required"})
	}

	bps := req.AnnualInterestRateBps
	if bps == 0 && req.AnnualInterestRatePct > 0 {
		bps = int(req.AnnualInterestRatePct * 100)
	}
	pmtCents := req.MonthlyPayment.Cents
	if pmtCents <= 0 {
		pmtCents = utils.CalculateMonthlyLoanPaymentCents(req.OriginalPrincipal.Cents, bps, req.TermMonths)
	}
	loanNum := strings.TrimSpace(req.LoanNumber)
	if loanNum == "" {
		var count int64
		db.DB.Model(&models.LoanAccount{}).Count(&count)
		loanNum = fmt.Sprintf("LOAN-%04d", count+1)
	}

	loan := models.LoanAccount{
		LoanNumber:            loanNum,
		Name:                  req.Name,
		LenderName:            strings.TrimSpace(req.LenderName),
		ChartAccountID:        liabID,
		InterestAccountID:     intID,
		PaymentBankAccountID:  req.PaymentBankAccountID,
		OriginalPrincipal:     req.OriginalPrincipal.Abs(),
		RemainingPrincipal:    req.OriginalPrincipal.Abs(),
		AnnualInterestRateBps: bps,
		TermMonths:            req.TermMonths,
		StartDate:             startDate,
		FirstPaymentDate:      firstDate,
		MonthlyPayment:        models.Money{Cents: pmtCents},
		Status:                "ACTIVE",
		Notes:                 strings.TrimSpace(req.Notes),
	}
	loan.ScheduleLines = utils.GenerateLoanAmortizationSchedule(loan)

	if err := db.DB.Create(&loan).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	_ = db.DB.Preload("ChartAccount").Preload("InterestAccount").Preload("PaymentBankAccount").
		Preload("ScheduleLines", func(db *gorm.DB) *gorm.DB { return db.Order("payment_number ASC") }).
		First(&loan, loan.ID)
	return c.Status(http.StatusCreated).JSON(fiber.Map{"loan": loan})
}

// RecordLoanPayment records a scheduled loan payment split into Principal + Interest.
func RecordLoanPayment(c fiber.Ctx) error {
	lineID64, err := strconv.ParseUint(c.Params("lineId"), 10, 64)
	if err != nil || lineID64 == 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid loan schedule lineId"})
	}
	var req struct {
		PaymentBankAccountID uint   `json:"paymentBankAccountId"`
		BankTransactionID    *uint  `json:"bankTransactionId"`
		PaidDate             string `json:"paidDate"`
	}
	_ = c.Bind().Body(&req)
	paidDate := time.Now().UTC()
	if strings.TrimSpace(req.PaidDate) != "" {
		parsed, pErr := parseDateFlexible(req.PaidDate)
		if pErr != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid paidDate"})
		}
		paidDate = parsed
	}

	line, pErr := utils.PostLoanSchedulePayment(db.DB, uint(lineID64), req.PaymentBankAccountID, req.BankTransactionID, paidDate)
	if pErr != nil {
		status := http.StatusBadRequest
		if strings.Contains(pErr.Error(), "CLOSED_PERIOD") {
			status = http.StatusForbidden
		}
		return c.Status(status).JSON(fiber.Map{"error": pErr.Error()})
	}

	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "line": line})
}

// DeleteLoan removes an unused loan (rejects with 409 if any payment lines are already PAID).
func DeleteLoan(c fiber.Ctx) error {
	id := c.Params("id")
	var loan models.LoanAccount
	if err := db.DB.First(&loan, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Loan not found"})
	}
	var paidCount int64
	db.DB.Model(&models.LoanScheduleLine{}).Where("loan_id = ? AND status = 'PAID'", loan.ID).Count(&paidCount)
	if paidCount > 0 {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": "Cannot delete a loan with posted payment history"})
	}
	if err := db.DB.Delete(&loan).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"message": "Loan deleted"})
}
