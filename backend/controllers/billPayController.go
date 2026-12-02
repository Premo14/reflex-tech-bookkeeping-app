package controllers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// GetUnpaidBills returns open A/P vendor bills and open vendor credits (IsRefund = true).
func GetUnpaidBills(c fiber.Ctx) error {
	filter := strings.ToLower(strings.TrimSpace(c.Query("filter", "all")))
	applyVendorScope := func(q *gorm.DB) *gorm.DB {
		if vid := c.Query("vendorId"); vid != "" {
			q = q.Where("vendor_id = ?", vid)
		}
		if vname := strings.TrimSpace(c.Query("vendorName")); vname != "" {
			q = q.Where("LOWER(vendor) = ?", strings.ToLower(vname))
		}
		return q
	}

	var openBills []models.Expense
	openQ := applyVendorScope(
		db.DB.Preload("VendorRef").Preload("ChartAccount").Preload("LineItems").
			Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED') AND COALESCE(ledger_status, 'POSTED') != 'DRAFT' AND COALESCE(payment_status, 'PAID') IN ('UNPAID', 'PARTIALLY_PAID') AND balance_due > 0").
			Order("due_date ASC, timestamp ASC, id ASC"),
	)
	if err := openQ.Find(&openBills).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	var draftBills []models.Expense
	draftQ := applyVendorScope(
		db.DB.Preload("VendorRef").Preload("ChartAccount").Preload("LineItems").
			Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED') AND COALESCE(record_type, '') = 'BILL' AND COALESCE(ledger_status, 'POSTED') = 'DRAFT'").
			Order("due_date ASC, timestamp ASC, id ASC"),
	)
	if err := draftQ.Find(&draftBills).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	var overdueCount, upcomingCount int
	var overdueTotalCents, upcomingTotalCents int64
	var overdueList, upcomingList, credits []models.Expense

	for _, b := range openBills {
		if b.IsRefund {
			credits = append(credits, b)
			continue
		}
		if b.IsOverdue {
			overdueCount++
			overdueTotalCents += b.BalanceDue.Cents
			overdueList = append(overdueList, b)
		} else {
			upcomingCount++
			upcomingTotalCents += b.BalanceDue.Cents
			upcomingList = append(upcomingList, b)
		}
	}

	resultBills := openBills
	switch filter {
	case "overdue":
		resultBills = overdueList
	case "upcoming":
		resultBills = upcomingList
	case "draft":
		resultBills = draftBills
	}
	if resultBills == nil {
		resultBills = []models.Expense{}
	}
	if credits == nil {
		credits = []models.Expense{}
	}

	return c.JSON(fiber.Map{
		"bills":         resultBills,
		"credits":       credits,
		"overdueCount":  overdueCount,
		"overdueTotal":  models.NewMoneyFromCents(overdueTotalCents),
		"upcomingCount": upcomingCount,
		"upcomingTotal": models.NewMoneyFromCents(upcomingTotalCents),
		"draftCount":    len(draftBills),
	})
}

// GetBillPayments lists posted and voided A/P Bill Payment runs.
func GetBillPayments(c fiber.Ctx) error {
	var payments []models.BillPayment
	query := db.DB.Preload("Vendor").Preload("PaymentAccount").Preload("Allocations.Expense").
		Order("paid_date DESC, id DESC")
	if vid := c.Query("vendorId"); vid != "" {
		query = query.Where("vendor_id = ?", vid)
	}
	if err := query.Find(&payments).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"billPayments": payments})
}

// CreateBillPayment atomically pays one or more open vendor bills (optionally applying open vendor credits or early-pay discounts).
func CreateBillPayment(c fiber.Ctx) error {
	var req struct {
		PaymentNumber     string `json:"paymentNumber"`
		VendorID          *uint  `json:"vendorId"`
		VendorName        string `json:"vendorName"`
		PaymentAccountID  uint   `json:"paymentAccountId"`
		BankTransactionID *uint  `json:"bankTransactionId"`
		PaidDate          string `json:"paidDate"`
		PaymentMethod     string `json:"paymentMethod"`
		CheckNumber       string `json:"checkNumber"`
		Notes             string `json:"notes"`
		Allocations       []struct {
			ExpenseID       uint         `json:"expenseId"`
			AmountApplied   models.Money `json:"amountApplied"`
			DiscountApplied models.Money `json:"discountApplied"`
		} `json:"allocations"`
	}
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	if req.PaymentAccountID == 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "paymentAccountId is required"})
	}
	if len(req.Allocations) == 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "At least one bill allocation is required"})
	}

	paidDate := time.Now()
	if strings.TrimSpace(req.PaidDate) != "" {
		parsed, err := parseDateFlexible(req.PaidDate)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid paidDate"})
		}
		paidDate = parsed
	}
	if utils.IsDateInClosedPeriod(paidDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot record a bill payment in a closed accounting period"})
	}

	var payAcc models.ChartAccount
	if err := db.DB.First(&payAcc, req.PaymentAccountID).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Payment account not found"})
	}

	pm := strings.ToUpper(strings.TrimSpace(req.PaymentMethod))
	if pm == "" {
		pm = "ACH"
	}
	payNum := strings.TrimSpace(req.PaymentNumber)
	if payNum == "" {
		var count int64
		db.DB.Model(&models.BillPayment{}).Count(&count)
		payNum = fmt.Sprintf("BP-%04d", count+1)
	}

	var created models.BillPayment
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if req.BankTransactionID != nil && *req.BankTransactionID > 0 {
			var bt models.BankTransaction
			if err := tx.First(&bt, *req.BankTransactionID).Error; err != nil {
				return fmt.Errorf("linked bank transaction not found")
			}
			if utils.IsDateInClosedPeriod(bt.Date) {
				return fmt.Errorf("linked bank transaction is in a closed accounting period")
			}
			if bt.Amount.Cents >= 0 {
				return fmt.Errorf("linked bank transaction for bill payment must be an outflow (negative amount)")
			}
			if err := tx.Model(&bt).Updates(map[string]interface{}{
				"review_status":       "APPROVED",
				"allocation_status":   "BALANCED",
				"category_account_id": nil,
			}).Error; err != nil {
				return err
			}
		}

		var totalPaidCents, totalDiscountCents int64
		hasVendorCredit := false
		var resolvedVendorID *uint = req.VendorID
		resolvedVendorName := strings.TrimSpace(req.VendorName)
		allocRows := make([]models.BillPaymentAllocation, 0, len(req.Allocations))

		for _, item := range req.Allocations {
			var exp models.Expense
			if err := tx.First(&exp, item.ExpenseID).Error; err != nil {
				return fmt.Errorf("expense/bill %d not found", item.ExpenseID)
			}
			if exp.PaymentStatus != "UNPAID" && exp.PaymentStatus != "PARTIALLY_PAID" {
				return fmt.Errorf("bill %d is not open for payment (status: %s)", exp.ID, exp.PaymentStatus)
			}

			amtAbs := item.AmountApplied.Abs().Cents
			discCents := item.DiscountApplied.Cents
			if discCents < 0 {
				return fmt.Errorf("discountApplied cannot be negative")
			}

			var signedApplied int64
			var settlementReduction int64
			if exp.IsRefund {
				hasVendorCredit = true
				// Vendor credit offset reduces net cash outlay
				if item.AmountApplied.Cents == 0 {
					return fmt.Errorf("vendor credit allocation must be non-zero")
				}
				if amtAbs > exp.BalanceDue.Cents {
					return fmt.Errorf("credit applied exceeds open vendor credit balance on #%d", exp.ID)
				}
				signedApplied = -amtAbs
				settlementReduction = amtAbs
				totalPaidCents -= amtAbs
			} else {
				if item.AmountApplied.Cents < 0 {
					return fmt.Errorf("amountApplied on vendor bill #%d cannot be negative", exp.ID)
				}
				settlementReduction = item.AmountApplied.Cents + discCents
				if settlementReduction <= 0 {
					return fmt.Errorf("allocation on bill #%d must have positive amount or discount", exp.ID)
				}
				if settlementReduction > exp.BalanceDue.Cents {
					return fmt.Errorf("settlement (%d cents) exceeds balance due (%d cents) on bill #%d", settlementReduction, exp.BalanceDue.Cents, exp.ID)
				}
				signedApplied = item.AmountApplied.Cents
				totalPaidCents += signedApplied
				totalDiscountCents += discCents
			}

			if resolvedVendorID == nil && exp.VendorID != nil {
				vCopy := *exp.VendorID
				resolvedVendorID = &vCopy
			}
			if resolvedVendorName == "" && strings.TrimSpace(exp.Vendor) != "" {
				resolvedVendorName = strings.TrimSpace(exp.Vendor)
			}

			newPaid := exp.AmountPaid.Cents + amtAbs
			newBal := exp.BalanceDue.Cents - settlementReduction
			newStatus := "PARTIALLY_PAID"
			var paidDatePtr *time.Time
			if newBal <= 0 {
				newBal = 0
				newStatus = "PAID"
				pd := paidDate
				paidDatePtr = &pd
			}
			updates := map[string]interface{}{
				"amount_paid":    models.Money{Cents: newPaid},
				"balance_due":    models.Money{Cents: newBal},
				"payment_status": newStatus,
			}
			if paidDatePtr != nil {
				updates["paid_date"] = paidDatePtr
			}
			if err := tx.Model(&models.Expense{}).Where("id = ?", exp.ID).Updates(updates).Error; err != nil {
				return err
			}

			allocRows = append(allocRows, models.BillPaymentAllocation{
				ExpenseID:       exp.ID,
				AmountApplied:   models.Money{Cents: signedApplied},
				DiscountApplied: models.Money{Cents: discCents},
			})
		}

		if totalPaidCents < 0 {
			return fmt.Errorf("net cash payment amount cannot be negative")
		}
		if totalPaidCents == 0 && !hasVendorCredit && totalDiscountCents <= 0 {
			return fmt.Errorf("net cash payment amount must be positive")
		}
		if resolvedVendorID != nil && resolvedVendorName == "" {
			var v models.Vendor
			if err := tx.First(&v, *resolvedVendorID).Error; err == nil {
				resolvedVendorName = v.Name
			}
		}

		created = models.BillPayment{
			PaymentNumber:     payNum,
			VendorID:          resolvedVendorID,
			VendorName:        resolvedVendorName,
			PaymentAccountID:  req.PaymentAccountID,
			BankTransactionID: req.BankTransactionID,
			PaidDate:          paidDate,
			TotalPaid:         models.Money{Cents: totalPaidCents},
			DiscountTaken:     models.Money{Cents: totalDiscountCents},
			PaymentMethod:     pm,
			CheckNumber:       strings.TrimSpace(req.CheckNumber),
			Notes:             strings.TrimSpace(req.Notes),
			Status:            "POSTED",
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}
		for i := range allocRows {
			allocRows[i].BillPaymentID = created.ID
			if err := tx.Create(&allocRows[i]).Error; err != nil {
				return err
			}
		}

		if req.BankTransactionID != nil && *req.BankTransactionID > 0 {
			_ = utils.SyncBankTransactionJournalEntry(tx, *req.BankTransactionID)
		}
		return utils.SyncBillPaymentJournalEntries(tx, created.ID)
	})
	if err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("Vendor").Preload("PaymentAccount").Preload("Allocations.Expense").First(&created, created.ID)
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.Status(http.StatusCreated).JSON(fiber.Map{"billPayment": created})
}

// VoidBillPayment voids a BillPayment run, restores unpaid balances on affected bills, and removes its GL entries.
func VoidBillPayment(c fiber.Ctx) error {
	id := c.Params("id")
	var bp models.BillPayment
	if err := db.DB.Preload("Allocations").First(&bp, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Bill payment not found"})
	}
	if bp.Status == "VOIDED" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Bill payment is already voided"})
	}
	if utils.IsDateInClosedPeriod(bp.PaidDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot void a bill payment in a closed accounting period"})
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		for _, alloc := range bp.Allocations {
			var exp models.Expense
			if err := tx.First(&exp, alloc.ExpenseID).Error; err != nil {
				continue
			}
			settled := alloc.AmountApplied.Abs().Cents + alloc.DiscountApplied.Cents
			newPaid := exp.AmountPaid.Cents - alloc.AmountApplied.Abs().Cents
			if newPaid < 0 {
				newPaid = 0
			}
			newBal := exp.BalanceDue.Cents + settled
			if newBal > exp.Amount.Abs().Cents {
				newBal = exp.Amount.Abs().Cents
			}
			newStatus := "PARTIALLY_PAID"
			var paidDateVal interface{} = exp.PaidDate
			if newBal >= exp.Amount.Abs().Cents {
				newStatus = "UNPAID"
				paidDateVal = nil
			}
			if err := tx.Model(&models.Expense{}).Where("id = ?", exp.ID).Updates(map[string]interface{}{
				"amount_paid":    models.Money{Cents: newPaid},
				"balance_due":    models.Money{Cents: newBal},
				"payment_status": newStatus,
				"paid_date":      paidDateVal,
			}).Error; err != nil {
				return err
			}
		}

		bp.Status = "VOIDED"
		if err := tx.Save(&bp).Error; err != nil {
			return err
		}
		if err := utils.SyncBillPaymentJournalEntries(tx, bp.ID); err != nil {
			return err
		}
		if bp.BankTransactionID != nil && *bp.BankTransactionID > 0 {
			var confirmedLinks int64
			tx.Model(&models.ExpenseBankTransaction{}).
				Where("bank_transaction_id = ? AND status = 'confirmed'", *bp.BankTransactionID).
				Count(&confirmedLinks)
			allocStatus := "UNLINKED"
			if confirmedLinks > 0 {
				allocStatus = "BALANCED"
			}
			if err := tx.Model(&models.BankTransaction{}).Where("id = ?", *bp.BankTransactionID).Updates(map[string]interface{}{
				"review_status":     "APPROVED",
				"allocation_status": allocStatus,
			}).Error; err != nil {
				return err
			}
			_ = utils.SyncBankTransactionJournalEntry(tx, *bp.BankTransactionID)
		}
		return nil
	})
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("Vendor").Preload("PaymentAccount").Preload("Allocations.Expense").First(&bp, bp.ID)
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.JSON(fiber.Map{"billPayment": bp})
}
