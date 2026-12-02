package utils

import (
	"fmt"
	"log"
	"math"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// SystemAccountIDs caches key system Chart of Accounts IDs used during General Ledger posting.
type SystemAccountIDs struct {
	CheckingID             uint // 1010
	CashOnHandID           uint // 1030
	UndepositedFundsID     uint // 1040
	ProcessorClearingID    uint // 1090
	AccountsReceivableID   uint // 1100
	AllowanceARID          uint // 1150
	AccountsPayableID      uint // 2010
	CreditCardID           uint // 2020
	SalesTaxPayableID      uint // 2150
	DeferredRevenueID      uint // 2200
	OwnerCapitalID         uint // 3010
	RetainedEarningsID     uint // 3020
	OwnerDrawID            uint // 3110
	SalesRevenueID         uint // 4010
	ReturnsAllowancesID    uint // 4090
	MerchantFeesID         uint // 5810
	LossOnDisposalID       uint // 5990
	UncategorizedIncomeID  uint // 9998 (virtual or seeded fallback)
	UncategorizedExpenseID uint // 9999 (virtual or seeded fallback)
	ByID                   map[uint]models.ChartAccount
	ByCode                 map[string]models.ChartAccount
}

// LoadSystemAccountIDs loads all ChartAccounts and resolves standard system account IDs.
func LoadSystemAccountIDs(database *gorm.DB) SystemAccountIDs {
	sys := SystemAccountIDs{
		ByID:   make(map[uint]models.ChartAccount),
		ByCode: make(map[string]models.ChartAccount),
	}
	if database == nil {
		return sys
	}
	var accounts []models.ChartAccount
	_ = database.Find(&accounts).Error
	for _, a := range accounts {
		sys.ByID[a.ID] = a
		sys.ByCode[a.Code] = a
		switch a.Code {
		case "1010":
			sys.CheckingID = a.ID
		case "1030":
			sys.CashOnHandID = a.ID
		case "1040":
			sys.UndepositedFundsID = a.ID
		case "1090":
			sys.ProcessorClearingID = a.ID
		case "1100":
			sys.AccountsReceivableID = a.ID
		case "1150":
			sys.AllowanceARID = a.ID
		case "2010":
			sys.AccountsPayableID = a.ID
		case "2020":
			sys.CreditCardID = a.ID
		case "2150":
			sys.SalesTaxPayableID = a.ID
		case "2200":
			sys.DeferredRevenueID = a.ID
		case "3010":
			sys.OwnerCapitalID = a.ID
		case "3020":
			sys.RetainedEarningsID = a.ID
		case "3110":
			sys.OwnerDrawID = a.ID
		case "4010":
			sys.SalesRevenueID = a.ID
		case "4090":
			sys.ReturnsAllowancesID = a.ID
		case "5810":
			sys.MerchantFeesID = a.ID
		case "5990":
			sys.LossOnDisposalID = a.ID
		case "9998":
			sys.UncategorizedIncomeID = a.ID
		case "9999":
			sys.UncategorizedExpenseID = a.ID
		}
	}
	return sys
}

// ensureSuspenseAccountID returns the ChartAccount ID for 9998 (Uncategorized Income) or 9999 (Uncategorized Expense),
// creating the system suspense account idempotently if it does not yet exist.
func ensureSuspenseAccountID(database *gorm.DB, sys *SystemAccountIDs, isIncome bool) uint {
	if isIncome {
		if sys.UncategorizedIncomeID > 0 {
			return sys.UncategorizedIncomeID
		}
		if database != nil {
			var acc models.ChartAccount
			if err := database.Where("code = ?", "9998").First(&acc).Error; err != nil {
				acc = models.ChartAccount{
					Code:          "9998",
					Name:          "Uncategorized Income (Suspense)",
					Type:          "REVENUE",
					NormalBalance: "CREDIT",
					SubType:       "SUSPENSE",
					Description:   "Temporary suspense holding account for uncategorized deposits",
					Active:        true,
					IsDefault:     true,
				}
				if cErr := database.Create(&acc).Error; cErr == nil && acc.ID > 0 {
					sys.UncategorizedIncomeID = acc.ID
					sys.ByID[acc.ID] = acc
					sys.ByCode[acc.Code] = acc
				}
			} else {
				sys.UncategorizedIncomeID = acc.ID
				sys.ByID[acc.ID] = acc
				sys.ByCode[acc.Code] = acc
			}
		}
		return sys.UncategorizedIncomeID
	}

	if sys.UncategorizedExpenseID > 0 {
		return sys.UncategorizedExpenseID
	}
	if database != nil {
		var acc models.ChartAccount
		if err := database.Where("code = ?", "9999").First(&acc).Error; err != nil {
			acc = models.ChartAccount{
				Code:          "9999",
				Name:          "Uncategorized Expense (Suspense)",
				Type:          "EXPENSE",
				NormalBalance: "DEBIT",
				SubType:       "SUSPENSE",
				Description:   "Temporary suspense holding account for uncategorized charges or unallocated receipt gaps",
				Active:        true,
				IsDefault:     true,
			}
			if cErr := database.Create(&acc).Error; cErr == nil && acc.ID > 0 {
				sys.UncategorizedExpenseID = acc.ID
				sys.ByID[acc.ID] = acc
				sys.ByCode[acc.Code] = acc
			}
		} else {
			sys.UncategorizedExpenseID = acc.ID
			sys.ByID[acc.ID] = acc
			sys.ByCode[acc.Code] = acc
		}
	}
	return sys.UncategorizedExpenseID
}

// IsUnknownItemDescription reports whether a line item description indicates an unidentifiable item.
func IsUnknownItemDescription(desc string) bool {
	d := strings.ToLower(strings.TrimSpace(desc))
	return d == "unknown" || d == "unknown item" || strings.HasPrefix(d, "unknown item")
}

// RecalculateExpenseLineAllocations normalizes an Expense's child ExpenseLineItems so that:
//  1. Every Expense has >= 1 ExpenseLineItem.
//  2. DiscountAmount, TaxAmount (across non-exempt lines), and TipAmount are distributed proportionally
//     in exact integer cents using Largest Remainder allocation.
//  3. Sum(LineItems[i].TotalLineAmount) == Expense.Amount (appending an "Unknown Item" balance line if under-itemized).
//  4. Personal lines (IsPersonal == true) route to 3110 Owner's Draw when ownerDrawID > 0.
func RecalculateExpenseLineAllocations(exp *models.Expense, ownerDrawID uint) {
	if exp == nil {
		return
	}
	totalCents := exp.Amount.Abs().Cents
	taxCents := exp.TaxAmount.Abs().Cents
	tipCents := exp.TipAmount.Abs().Cents
	discountCents := exp.DiscountAmount.Abs().Cents

	if taxCents+tipCents > totalCents && totalCents > 0 {
		taxCents = 0
		tipCents = 0
	}

	expectedPreTaxNetCents := totalCents - taxCents - tipCents
	if expectedPreTaxNetCents < 0 {
		expectedPreTaxNetCents = 0
	}

	if len(exp.LineItems) == 0 {
		desc := strings.TrimSpace(exp.Description)
		if desc == "" {
			desc = strings.TrimSpace(exp.Vendor)
		}
		if desc == "" {
			desc = "Expense Item"
		}
		isUnk := IsUnknownItemDescription(desc)
		catID := exp.ChartAccountID
		if isUnk {
			catID = nil
		}
		isPersonal := exp.ExclusionReason == "PERSONAL"
		if isPersonal && ownerDrawID > 0 {
			catID = &ownerDrawID
		}
		grossPreTax := expectedPreTaxNetCents + discountCents
		exp.LineItems = []models.ExpenseLineItem{
			{
				ExpenseID:         exp.ID,
				LineOrder:         0,
				Description:       desc,
				Quantity:          1,
				UnitPrice:         models.Money{Cents: grossPreTax},
				Amount:            models.Money{Cents: grossPreTax},
				IsPersonal:        isPersonal,
				IsUnknownItem:     isUnk,
				AllocatedDiscount: models.Money{Cents: discountCents},
				AllocatedTax:      models.Money{Cents: taxCents},
				AllocatedTip:      models.Money{Cents: tipCents},
				TotalLineAmount:   models.Money{Cents: totalCents},
				ChartAccountID:    catID,
				InvoiceID:         exp.InvoiceID,
			},
		}
	} else {
		// Check if sum of pre-tax line items falls short of expectedPreTaxNetCents + discountCents
		var sumLinePreTax int64
		for i := range exp.LineItems {
			li := &exp.LineItems[i]
			li.LineOrder = i
			li.Amount = li.Amount.Abs()
			if li.Quantity <= 0 {
				li.Quantity = 1
			}
			if li.UnitPrice.Cents == 0 && li.Quantity == 1 {
				li.UnitPrice = li.Amount
			}
			if IsUnknownItemDescription(li.Description) {
				li.IsUnknownItem = true
			}
			if li.IsPersonal && ownerDrawID > 0 {
				drawCopy := ownerDrawID
				li.ChartAccountID = &drawCopy
			}
			sumLinePreTax += li.Amount.Cents
		}

		// If the caller provided TotalLineAmount directly on a single line or lines sum to totalCents when tax > 0
		if len(exp.LineItems) == 1 && sumLinePreTax == totalCents && (taxCents > 0 || tipCents > 0 || discountCents > 0) {
			exp.LineItems[0].Amount = models.Money{Cents: expectedPreTaxNetCents + discountCents}
			sumLinePreTax = exp.LineItems[0].Amount.Cents
		} else if sumLinePreTax == totalCents && (taxCents > 0 || tipCents > 0) && expectedPreTaxNetCents > 0 {
			// Scale pre-tax amounts down proportionally if user entered tax-inclusive line amounts
			scaled := models.AllocateCentsProportionally(expectedPreTaxNetCents+discountCents, extractLineWeights(exp.LineItems, false))
			sumLinePreTax = 0
			for i := range exp.LineItems {
				exp.LineItems[i].Amount = models.Money{Cents: scaled[i]}
				sumLinePreTax += scaled[i]
			}
		}

		targetGrossPreTax := expectedPreTaxNetCents + discountCents
		if targetGrossPreTax > 0 && sumLinePreTax < targetGrossPreTax {
			// Append an explicit "Unknown Item (Unitemized Receipt Balance)" line so lines never lose cents
			gapCents := targetGrossPreTax - sumLinePreTax
			exp.LineItems = append(exp.LineItems, models.ExpenseLineItem{
				ExpenseID:      exp.ID,
				LineOrder:      len(exp.LineItems),
				Description:    "Unknown Item (Unitemized Receipt Balance)",
				Quantity:       1,
				UnitPrice:      models.Money{Cents: gapCents},
				Amount:         models.Money{Cents: gapCents},
				IsUnknownItem:  true,
				ChartAccountID: nil,
			})
			sumLinePreTax = targetGrossPreTax
		}

		allWeights := extractLineWeights(exp.LineItems, false)
		discShares := models.AllocateCentsProportionally(discountCents, allWeights)

		taxWeights := extractLineWeights(exp.LineItems, true)
		var taxWeightSum int64
		for _, w := range taxWeights {
			taxWeightSum += w
		}
		if taxWeightSum == 0 {
			taxWeights = allWeights
		}
		taxShares := models.AllocateCentsProportionally(taxCents, taxWeights)
		tipShares := models.AllocateCentsProportionally(tipCents, allWeights)

		var runningTotal int64
		for i := range exp.LineItems {
			li := &exp.LineItems[i]
			li.AllocatedDiscount = models.Money{Cents: discShares[i]}
			li.AllocatedTax = models.Money{Cents: taxShares[i]}
			li.AllocatedTip = models.Money{Cents: tipShares[i]}
			netLine := li.Amount.Cents - discShares[i] + taxShares[i] + tipShares[i]
			if netLine < 0 {
				netLine = 0
			}
			li.TotalLineAmount = models.Money{Cents: netLine}
			runningTotal += netLine
		}

		// Final exact-cent guard if line pre-tax sum exceeded totalCents
		if totalCents > 0 && runningTotal != totalCents && len(exp.LineItems) > 0 {
			totals := models.AllocateCentsProportionally(totalCents, allWeights)
			for i := range exp.LineItems {
				exp.LineItems[i].TotalLineAmount = models.Money{Cents: totals[i]}
			}
		}
	}

	exp.Subtotal = models.Money{Cents: expectedPreTaxNetCents}

	// Sync legacy header ChartAccountID when all lines share 1 category; nil when mixed or uncategorized.
	var sharedCatID *uint
	allSame := true
	hasUncategorized := false
	for i := range exp.LineItems {
		li := &exp.LineItems[i]
		if li.ChartAccountID == nil || li.IsUnknownItem {
			allSame = false
			hasUncategorized = true
			continue
		}
		if sharedCatID == nil {
			sharedCatID = li.ChartAccountID
		} else if *sharedCatID != *li.ChartAccountID {
			allSame = false
		}
	}
	if exp.LedgerStatus != "DRAFT" {
		if allSame && sharedCatID != nil && !hasUncategorized {
			exp.ChartAccountID = sharedCatID
			exp.LedgerStatus = "POSTED"
		} else {
			if !allSame {
				exp.ChartAccountID = nil
			}
			if hasUncategorized {
				exp.LedgerStatus = "UNCATEGORIZED"
			} else {
				exp.LedgerStatus = "POSTED"
			}
		}
	} else if !allSame {
		exp.ChartAccountID = nil
	}
}

func extractLineWeights(lines []models.ExpenseLineItem, respectTaxExempt bool) []int64 {
	weights := make([]int64, len(lines))
	for i, l := range lines {
		if respectTaxExempt && l.IsTaxExempt {
			weights[i] = 0
			continue
		}
		w := l.Amount.Abs().Cents
		if w < 0 {
			w = 0
		}
		weights[i] = w
	}
	return weights
}

// ResolveInheritedLineItemsForTransaction computes the effective line items inherited by a BankTransaction
// from its attached Expenses (across 1:1, 1:N, Partial, and N:1 topologies), attached InvoicePayments,
// or its own DirectSplits when unlinked.
func ResolveInheritedLineItemsForTransaction(
	database *gorm.DB,
	tx *models.BankTransaction,
	confirmedExpenses []models.Expense,
	sys SystemAccountIDs,
) ([]models.InheritedLineItem, models.Money) {
	if tx == nil {
		return nil, models.Money{}
	}
	absTxCents := tx.Amount.Abs().Cents
	if absTxCents == 0 {
		return nil, models.Money{}
	}

	var inherited []models.InheritedLineItem

	// 1. Check if this transaction is linked to one or more confirmed Expenses
	if len(confirmedExpenses) > 0 {
		// Load confirmed link rows for this transaction to inspect AllocatedAmount
		linkMap := make(map[uint]int64)
		if database != nil && tx.ID > 0 {
			var links []models.ExpenseBankTransaction
			_ = database.Where("bank_transaction_id = ? AND status = 'confirmed'", tx.ID).Find(&links).Error
			for _, l := range links {
				linkMap[l.ExpenseID] = l.AllocatedAmount.Abs().Cents
			}
		}

		var totalAllocatedToTx int64
		for idx := range confirmedExpenses {
			exp := &confirmedExpenses[idx]
			if len(exp.LineItems) == 0 {
				RecalculateExpenseLineAllocations(exp, sys.OwnerDrawID)
			}
			expTotalCents := exp.Amount.Abs().Cents
			if expTotalCents <= 0 {
				continue
			}

			allocCents := linkMap[exp.ID]
			if allocCents <= 0 {
				// Determine whether this expense is linked to multiple bank transactions (N:1)
				if len(confirmedExpenses) == 1 && absTxCents < expTotalCents {
					allocCents = absTxCents
				} else {
					allocCents = expTotalCents
				}
			}
			if totalAllocatedToTx+allocCents > absTxCents && len(confirmedExpenses) == 1 {
				allocCents = absTxCents
			}
			totalAllocatedToTx += allocCents

			// Slice the expense's LineItems proportionally to allocCents / expTotalCents
			lineWeights := make([]int64, len(exp.LineItems))
			preTaxWeights := make([]int64, len(exp.LineItems))
			taxWeights := make([]int64, len(exp.LineItems))
			tipWeights := make([]int64, len(exp.LineItems))
			discWeights := make([]int64, len(exp.LineItems))
			for i, li := range exp.LineItems {
				w := li.TotalLineAmount.Abs().Cents
				if w == 0 {
					w = li.Amount.Abs().Cents
				}
				lineWeights[i] = w
				preTaxWeights[i] = li.Amount.Abs().Cents
				taxWeights[i] = li.AllocatedTax.Abs().Cents
				tipWeights[i] = li.AllocatedTip.Abs().Cents
				discWeights[i] = li.AllocatedDiscount.Abs().Cents
			}

			var lineAmounts, linePreTax, lineTax, lineTip, lineDisc []int64
			if allocCents == expTotalCents {
				lineAmounts = lineWeights
				linePreTax = preTaxWeights
				lineTax = taxWeights
				lineTip = tipWeights
				lineDisc = discWeights
			} else {
				lineAmounts = models.AllocateCentsProportionally(allocCents, lineWeights)
				ratio := float64(allocCents) / float64(expTotalCents)
				linePreTax = models.AllocateCentsProportionally(int64(math.Round(float64(exp.Subtotal.Cents)*ratio)), preTaxWeights)
				lineTax = models.AllocateCentsProportionally(int64(math.Round(float64(exp.TaxAmount.Cents)*ratio)), taxWeights)
				lineTip = models.AllocateCentsProportionally(int64(math.Round(float64(exp.TipAmount.Cents)*ratio)), tipWeights)
				lineDisc = models.AllocateCentsProportionally(int64(math.Round(float64(exp.DiscountAmount.Cents)*ratio)), discWeights)
			}

			for i := range exp.LineItems {
				li := &exp.LineItems[i]
				catID := li.ChartAccountID
				catPtr := li.ChartAccount
				if li.IsPersonal && sys.OwnerDrawID > 0 {
					drawID := sys.OwnerDrawID
					catID = &drawID
					if acc, ok := sys.ByID[drawID]; ok {
						accCopy := acc
						catPtr = &accCopy
					}
				} else if catID != nil && catPtr == nil {
					if acc, ok := sys.ByID[*catID]; ok {
						accCopy := acc
						catPtr = &accCopy
					}
				}
				expIDCopy := exp.ID
				lineIDCopy := li.ID
				inherited = append(inherited, models.InheritedLineItem{
					SourceType:        "EXPENSE_LINE",
					SourceParentID:    &expIDCopy,
					SourceLineID:      &lineIDCopy,
					VendorOrClient:    exp.Vendor,
					Description:       li.Description,
					Quantity:          li.Quantity,
					PreTaxAmount:      models.Money{Cents: linePreTax[i]},
					AllocatedTax:      models.Money{Cents: lineTax[i]},
					AllocatedTip:      models.Money{Cents: lineTip[i]},
					AllocatedDiscount: models.Money{Cents: lineDisc[i]},
					Amount:            models.Money{Cents: lineAmounts[i]},
					IsPersonal:        li.IsPersonal,
					IsUnknownItem:     li.IsUnknownItem,
					ChartAccountID:    catID,
					ChartAccount:      catPtr,
				})
			}
		}

		var unallocatedCents int64
		if absTxCents > totalAllocatedToTx {
			unallocatedCents = absTxCents - totalAllocatedToTx
			// Add a visible Unallocated Remainder line item
			inherited = append(inherited, models.InheritedLineItem{
				SourceType:    "UNALLOCATED",
				Description:   "Unallocated Remainder (Missing Receipt or Tip)",
				Amount:        models.Money{Cents: unallocatedCents},
				IsUnknownItem: true,
			})
		}
		return inherited, models.Money{Cents: unallocatedCents}
	}

	// 2. Check if this transaction is linked to an Invoice via InvoicePayment or Invoice.BankTransactionID
	if database != nil && tx.ID > 0 {
		var payments []models.InvoicePayment
		_ = database.Where("bank_transaction_id = ?", tx.ID).Find(&payments).Error
		if len(payments) == 0 {
			var inv models.Invoice
			if err := database.Preload("LineItems").Where("bank_transaction_id = ?", tx.ID).First(&inv).Error; err == nil {
				gross := inv.TotalAmount
				net := tx.Amount.Abs()
				var fee models.Money
				if net.Cents < gross.Cents {
					fee = models.Money{Cents: gross.Cents - net.Cents}
				}
				payments = append(payments, models.InvoicePayment{
					InvoiceID:         inv.ID,
					BankTransactionID: &tx.ID,
					PaidDate:          tx.Date,
					GrossAmount:       gross,
					FeeAmount:         fee,
					NetDepositAmount:  net,
				})
			}
		}
		if len(payments) > 0 {
			for _, p := range payments {
				var inv models.Invoice
				if err := database.Preload("LineItems.ChartAccount").Preload("CategoryAccount").First(&inv, p.InvoiceID).Error; err == nil {
					invIDCopy := inv.ID
					if len(inv.LineItems) > 0 && inv.TotalAmount.Cents > 0 {
						weights := make([]int64, len(inv.LineItems))
						for i, ili := range inv.LineItems {
							weights[i] = ili.Amount.Abs().Cents
						}
						// Portion of payment attributable to pre-tax revenue lines vs sales tax
						taxPortionCents := int64(0)
						if inv.TaxAmount.Cents > 0 && inv.TotalAmount.Cents > 0 {
							taxPortionCents = (p.GrossAmount.Cents * inv.TaxAmount.Cents) / inv.TotalAmount.Cents
						}
						revPortionCents := p.GrossAmount.Cents - taxPortionCents
						revShares := models.AllocateCentsProportionally(revPortionCents, weights)
						for i, ili := range inv.LineItems {
							catID := ili.ChartAccountID
							catPtr := ili.ChartAccount
							if catID == nil {
								catID = inv.CategoryAccountID
								catPtr = inv.CategoryAccount
							}
							if catID != nil && catPtr == nil {
								if acc, ok := sys.ByID[*catID]; ok {
									accCopy := acc
									catPtr = &accCopy
								}
							}
							lineIDCopy := ili.ID
							inherited = append(inherited, models.InheritedLineItem{
								SourceType:     "INVOICE_LINE",
								SourceParentID: &invIDCopy,
								SourceLineID:   &lineIDCopy,
								VendorOrClient: inv.ClientName,
								Description:    fmt.Sprintf("Invoice %s — %s", inv.InvoiceNumber, ili.Description),
								Quantity:       ili.Quantity,
								Amount:         models.Money{Cents: revShares[i]},
								ChartAccountID: catID,
								ChartAccount:   catPtr,
							})
						}
						if taxPortionCents > 0 && sys.SalesTaxPayableID > 0 {
							taxID := sys.SalesTaxPayableID
							var taxPtr *models.ChartAccount
							if acc, ok := sys.ByID[taxID]; ok {
								accCopy := acc
								taxPtr = &accCopy
							}
							inherited = append(inherited, models.InheritedLineItem{
								SourceType:     "INVOICE_LINE",
								SourceParentID: &invIDCopy,
								VendorOrClient: inv.ClientName,
								Description:    fmt.Sprintf("Invoice %s — Sales Tax Collected", inv.InvoiceNumber),
								Amount:         models.Money{Cents: taxPortionCents},
								ChartAccountID: &taxID,
								ChartAccount:   taxPtr,
							})
						}
					}
					if p.FeeAmount.Cents > 0 && sys.MerchantFeesID > 0 {
						feeID := sys.MerchantFeesID
						var feePtr *models.ChartAccount
						if acc, ok := sys.ByID[feeID]; ok {
							accCopy := acc
							feePtr = &accCopy
						}
						inherited = append(inherited, models.InheritedLineItem{
							SourceType:     "INVOICE_LINE",
							SourceParentID: &invIDCopy,
							VendorOrClient: inv.ClientName,
							Description:    fmt.Sprintf("Invoice %s — Merchant Processing Fee", inv.InvoiceNumber),
							Amount:         models.Money{Cents: -p.FeeAmount.Cents},
							ChartAccountID: &feeID,
							ChartAccount:   feePtr,
						})
					}
				}
			}
			return inherited, models.Money{}
		}
	}

	// 3. Unlinked transaction with DirectSplits
	var splits []models.BankTransactionSplit
	if len(tx.DirectSplits) > 0 {
		splits = tx.DirectSplits
	} else if database != nil && tx.ID > 0 {
		_ = database.Preload("ChartAccount").Where("bank_transaction_id = ?", tx.ID).Order("line_order ASC, id ASC").Find(&splits).Error
	}
	if len(splits) > 0 {
		var splitSum int64
		for i := range splits {
			sp := &splits[i]
			catID := sp.ChartAccountID
			catPtr := sp.ChartAccount
			if sp.IsPersonal && sys.OwnerDrawID > 0 {
				drawID := sys.OwnerDrawID
				catID = &drawID
			}
			if catID != nil && catPtr == nil {
				if acc, ok := sys.ByID[*catID]; ok {
					accCopy := acc
					catPtr = &accCopy
				}
			}
			spID := sp.ID
			amt := sp.Amount.Abs()
			splitSum += amt.Cents
			inherited = append(inherited, models.InheritedLineItem{
				SourceType:     "DIRECT_SPLIT",
				SourceLineID:   &spID,
				Description:    sp.Description,
				Amount:         amt,
				IsPersonal:     sp.IsPersonal,
				ChartAccountID: catID,
				ChartAccount:   catPtr,
			})
		}
		var unalloc int64
		if absTxCents > splitSum {
			unalloc = absTxCents - splitSum
			inherited = append(inherited, models.InheritedLineItem{
				SourceType:    "UNALLOCATED",
				Description:   "Unallocated Split Remainder",
				Amount:        models.Money{Cents: unalloc},
				IsUnknownItem: true,
			})
		}
		return inherited, models.Money{Cents: unalloc}
	}

	// 4. Unlinked single-line transaction
	catID := tx.CategoryAccountID
	catPtr := tx.Category
	isPersonal := tx.ExclusionReason == "PERSONAL"
	if isPersonal && sys.OwnerDrawID > 0 {
		drawID := sys.OwnerDrawID
		catID = &drawID
		if acc, ok := sys.ByID[drawID]; ok {
			accCopy := acc
			catPtr = &accCopy
		}
	} else if catID != nil && catPtr == nil {
		if acc, ok := sys.ByID[*catID]; ok {
			accCopy := acc
			catPtr = &accCopy
		}
	}
	inherited = append(inherited, models.InheritedLineItem{
		SourceType:     "DIRECT_SPLIT",
		Description:    tx.Description,
		Amount:         models.Money{Cents: absTxCents},
		IsPersonal:     isPersonal,
		ChartAccountID: catID,
		ChartAccount:   catPtr,
	})
	return inherited, models.Money{}
}

// SyncAllJournalEntries rebuilds or synchronizes General Ledger JournalEntries across all
// Expenses, BankTransactions, and Invoices in the database.
func SyncAllJournalEntries(database *gorm.DB) error {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return nil
	}

	// Remove non-manual journal entries and regenerate cleanly from sub-ledger source of truth
	database.Exec(`DELETE FROM journal_lines WHERE journal_entry_id IN (SELECT id FROM journal_entries WHERE source_type NOT IN ('MANUAL', 'OPENING_BALANCE', 'YEAR_END_CLOSE', 'ACCRUAL_SCHEDULE', 'AUTO_REVERSE', 'DEPRECIATION', 'ASSET_DISPOSAL', 'LOAN_PAYMENT'))`)
	database.Exec(`DELETE FROM journal_entries WHERE source_type NOT IN ('MANUAL', 'OPENING_BALANCE', 'YEAR_END_CLOSE', 'ACCRUAL_SCHEDULE', 'AUTO_REVERSE', 'DEPRECIATION', 'ASSET_DISPOSAL', 'LOAN_PAYMENT')`)

	var syncErrors int
	var invCount, expCount, txCount, bpCount, retCount int

	var invoices []models.Invoice
	if err := database.Find(&invoices).Error; err == nil {
		for _, inv := range invoices {
			invCount++
			if sErr := SyncInvoiceJournalEntries(database, inv.ID); sErr != nil {
				syncErrors++
			}
		}
	}

	var expenses []models.Expense
	if err := database.Find(&expenses).Error; err == nil {
		for _, exp := range expenses {
			expCount++
			if sErr := SyncExpenseJournalEntry(database, exp.ID); sErr != nil {
				syncErrors++
			}
		}
	}

	var txs []models.BankTransaction
	if err := database.Find(&txs).Error; err == nil {
		for _, bt := range txs {
			txCount++
			if sErr := SyncBankTransactionJournalEntry(database, bt.ID); sErr != nil {
				syncErrors++
			}
		}
	}

	if database.Migrator().HasTable(&models.BillPayment{}) {
		var bps []models.BillPayment
		if err := database.Find(&bps).Error; err == nil {
			for _, bp := range bps {
				bpCount++
				if sErr := SyncBillPaymentJournalEntries(database, bp.ID); sErr != nil {
					syncErrors++
				}
			}
		}
	}
	if database.Migrator().HasTable(&models.CustomerRetainer{}) {
		var rets []models.CustomerRetainer
		if err := database.Find(&rets).Error; err == nil {
			for _, r := range rets {
				retCount++
				if sErr := SyncRetainerJournalEntries(database, r.ID); sErr != nil {
					syncErrors++
				}
			}
		}
	}
	if database.Migrator().HasTable(&models.ActivityAuditLog{}) {
		_ = database.Create(&models.ActivityAuditLog{
			Actor:      "System",
			Action:     "GL_RESYNC",
			Category:   "GENERAL_LEDGER",
			EntityType: "general_ledger",
			Summary:    fmt.Sprintf("Automated GL resync: invoices=%d expenses=%d txs=%d billPayments=%d retainers=%d errors=%d", invCount, expCount, txCount, bpCount, retCount, syncErrors),
			Outcome:    "SUCCESS",
			Method:     "INTERNAL",
			Path:       "SyncAllJournalEntries",
			StatusCode: 200,
		}).Error
	}
	if syncErrors > 0 {
		return fmt.Errorf("SyncAllJournalEntries encountered %d journal posting error(s)", syncErrors)
	}
	return nil
}

// SyncExpenseJournalEntry synchronizes the General Ledger JournalEntry for an Expense.
// If the Expense is linked to one or more BankTransactions, it also synchronizes those transactions.
func SyncExpenseJournalEntry(database *gorm.DB, expenseID uint) error {
	if database == nil {
		database = db.DB
	}
	if database == nil || expenseID == 0 {
		return nil
	}

	sys := LoadSystemAccountIDs(database)

	var exp models.Expense
	if err := database.Preload("LineItems").First(&exp, expenseID).Error; err != nil {
		// Expense was deleted — remove any EXPENSE journal entry
		deleteJournalEntriesBySource(database, "EXPENSE", expenseID)
		return nil
	}

	// Ensure LineItems exist and allocations are up to date
	RecalculateExpenseLineAllocations(&exp, sys.OwnerDrawID)

	// Load confirmed bank transaction links for this expense
	var confirmedLinks []models.ExpenseBankTransaction
	_ = database.Where("expense_id = ? AND status = 'confirmed'", exp.ID).Find(&confirmedLinks).Error

	// If excluded (DUPLICATE / OTHER) or DELETED or PENDING:
	// Note: if ExclusionReason == "PERSONAL" and linked to a business bank tx, it is an Owner's Draw (3110) and stays posted via the bank tx!
	isExcludedOrDeleted := exp.ReviewStatus == "DELETED" || exp.ReviewStatus == "PENDING" ||
		exp.LedgerStatus == "DRAFT" ||
		(exp.ReviewStatus == "IGNORED" && (exp.ExclusionReason != "PERSONAL" || len(confirmedLinks) == 0))

	if isExcludedOrDeleted || exp.Amount.Abs().Cents == 0 {
		deleteJournalEntriesBySource(database, "EXPENSE", exp.ID)
		for _, l := range confirmedLinks {
			_ = SyncBankTransactionJournalEntry(database, l.BankTransactionID)
		}
		return nil
	}

	var bpAllocCount int64
	if database.Migrator().HasTable(&models.BillPaymentAllocation{}) {
		database.Model(&models.BillPaymentAllocation{}).
			Joins("JOIN bill_payments bp ON bp.id = bill_payment_allocations.bill_payment_id").
			Where("bill_payment_allocations.expense_id = ? AND COALESCE(bp.status, 'POSTED') != 'VOIDED'", exp.ID).
			Count(&bpAllocCount)
	}
	isAPVendorBill := exp.PaymentStatus == "UNPAID" || exp.PaymentStatus == "PARTIALLY_PAID" || bpAllocCount > 0

	// Case A: Expense is linked to 1 or more confirmed BankTransactions and is a direct purchase (not an earlier UNPAID/paid-by-BillPay A/P bill)
	if len(confirmedLinks) > 0 && !isAPVendorBill {
		// If 1:1 or 1:N (where each expense is linked to 1 bank transaction), the BankTransaction's sync posts the unified entry!
		deleteJournalEntriesBySource(database, "EXPENSE", exp.ID)
		for _, l := range confirmedLinks {
			_ = SyncBankTransactionJournalEntry(database, l.BankTransactionID)
		}
		return nil
	}

	// Case B: Vendor Bill (UNPAID / PARTIALLY_PAID / settled via BillPayment) -> Posts Accrual entry to 2010 Accounts Payable
	if isAPVendorBill {
		if sys.AccountsPayableID == 0 {
			return nil
		}
		lines, hasSuspense := buildExpenseDebitOrCreditLines(database, exp, &sys, !exp.IsRefund)
		offsetEntry := models.JournalLine{
			LineOrder:      len(lines),
			ChartAccountID: sys.AccountsPayableID,
			Description:    fmt.Sprintf("Vendor Bill — %s", exp.Vendor),
			VendorOrClient: exp.Vendor,
		}
		if !exp.IsRefund {
			offsetEntry.Credit = exp.Amount.Abs()
		} else {
			offsetEntry.Debit = exp.Amount.Abs()
		}
		lines = append(lines, offsetEntry)
		status := "POSTED"
		if hasSuspense {
			status = "UNCATEGORIZED"
		}
		if err := upsertJournalEntry(database, "EXPENSE", exp.ID, fmt.Sprintf("JE-EXP-%d", exp.ID), exp.Timestamp, nil, fmt.Sprintf("%s — %s", exp.Vendor, exp.Description), status, "ACCRUAL_ONLY", lines); err != nil {
			return err
		}
		for _, l := range confirmedLinks {
			if sErr := SyncBankTransactionJournalEntry(database, l.BankTransactionID); sErr != nil {
				return sErr
			}
		}
		return nil
	}

	// Case C: Unlinked Expense (Cash 1030, PaymentAccountID, or WARNINGS_IGNORED Owner Out-of-Pocket 3010)
	var creditAccID uint
	if exp.PaymentAccountID != nil && *exp.PaymentAccountID > 0 {
		creditAccID = *exp.PaymentAccountID
	} else if IsCashTender(exp.Tender) {
		creditAccID = sys.CashOnHandID
		if creditAccID == 0 {
			creditAccID = sys.CheckingID
		}
	} else if exp.ReviewStatus == "WARNINGS_IGNORED" {
		creditAccID = sys.OwnerCapitalID
		if creditAccID == 0 {
			creditAccID = sys.OwnerDrawID
		}
		if creditAccID == 0 {
			creditAccID = sys.CheckingID
		}
	}

	if creditAccID == 0 {
		// Unlinked non-cash receipt awaiting bank feed match does not post until linked or assigned a PaymentAccountID
		deleteJournalEntriesBySource(database, "EXPENSE", exp.ID)
		return nil
	}

	lines, hasSuspense := buildExpenseDebitOrCreditLines(database, exp, &sys, !exp.IsRefund)
	offsetLine := models.JournalLine{
		LineOrder:      len(lines),
		ChartAccountID: creditAccID,
		Description:    fmt.Sprintf("%s — %s", exp.Vendor, exp.Description),
		VendorOrClient: exp.Vendor,
	}
	if !exp.IsRefund {
		offsetLine.Credit = exp.Amount.Abs()
	} else {
		offsetLine.Debit = exp.Amount.Abs()
	}
	lines = append(lines, offsetLine)
	status := "POSTED"
	if hasSuspense {
		status = "UNCATEGORIZED"
	}
	cashDate := exp.Timestamp
	return upsertJournalEntry(database, "EXPENSE", exp.ID, fmt.Sprintf("JE-EXP-%d", exp.ID), exp.Timestamp, &cashDate, fmt.Sprintf("%s — %s", exp.Vendor, exp.Description), status, "BOTH", lines)
}

func buildExpenseDebitOrCreditLines(database *gorm.DB, exp models.Expense, sys *SystemAccountIDs, isDebit bool) ([]models.JournalLine, bool) {
	var lines []models.JournalLine
	hasSuspense := false
	fallbackAccID := ensureSuspenseAccountID(database, sys, false)
	if fallbackAccID == 0 {
		fallbackAccID = sys.OwnerDrawID
	}
	if fallbackAccID == 0 {
		fallbackAccID = sys.CheckingID
	}

	for i, li := range exp.LineItems {
		amt := li.TotalLineAmount.Abs()
		if amt.Cents == 0 {
			amt = li.Amount.Abs()
		}
		if amt.Cents == 0 {
			continue
		}
		var targetAccID uint
		if li.IsPersonal && sys.OwnerDrawID > 0 {
			targetAccID = sys.OwnerDrawID
		} else if li.ChartAccountID != nil && *li.ChartAccountID > 0 && !li.IsUnknownItem {
			targetAccID = *li.ChartAccountID
		} else {
			hasSuspense = true
			targetAccID = fallbackAccID
		}
		lineIDCopy := li.ID
		jl := models.JournalLine{
			LineOrder:      i,
			ChartAccountID: targetAccID,
			Description:    li.Description,
			VendorOrClient: exp.Vendor,
			SourceLineType: "EXPENSE_LINE",
			SourceLineID:   &lineIDCopy,
		}
		if isDebit {
			jl.Debit = amt
		} else {
			jl.Credit = amt
		}
		lines = append(lines, jl)
	}
	return lines, hasSuspense
}

// SyncBankTransactionJournalEntry synchronizes the General Ledger JournalEntry for a BankTransaction,
// inheriting all line items from attached Expenses / Invoices or DirectSplits.
func SyncBankTransactionJournalEntry(database *gorm.DB, bankTxID uint) error {
	if database == nil {
		database = db.DB
	}
	if database == nil || bankTxID == 0 {
		return nil
	}

	sys := LoadSystemAccountIDs(database)

	var bt models.BankTransaction
	if err := database.Preload("DirectSplits").First(&bt, bankTxID).Error; err != nil {
		deleteJournalEntriesBySource(database, "BANK_TRANSACTION", bankTxID)
		deleteJournalEntriesBySource(database, "TRANSFER", bankTxID)
		deleteJournalEntriesBySource(database, "BILL_PAYMENT", bankTxID)
		return nil
	}

	// Exclude DUPLICATE / DELETED / PENDING transactions (note: PERSONAL on a business bank account posts to 3110 Owner's Draw!)
	isExcluded := bt.ReviewStatus == "DELETED" || bt.ReviewStatus == "PENDING" ||
		(bt.ReviewStatus == "IGNORED" && bt.ExclusionReason != "PERSONAL")
	if isExcluded || bt.Amount.Cents == 0 {
		deleteJournalEntriesBySource(database, "BANK_TRANSACTION", bankTxID)
		deleteJournalEntriesBySource(database, "TRANSFER", bankTxID)
		deleteJournalEntriesBySource(database, "BILL_PAYMENT", bankTxID)
		return nil
	}

	// If this transaction is linked to an InvoicePayment, BillPayment, or CustomerRetainer, those engines own its GL entries
	var invPaymentCount int64
	database.Model(&models.InvoicePayment{}).Where("bank_transaction_id = ?", bt.ID).Count(&invPaymentCount)
	var legacyInvCount int64
	database.Model(&models.Invoice{}).Where("bank_transaction_id = ?", bt.ID).Count(&legacyInvCount)
	var billPayCount int64
	if database.Migrator().HasTable(&models.BillPayment{}) {
		database.Model(&models.BillPayment{}).Where("bank_transaction_id = ? AND status != 'VOIDED'", bt.ID).Count(&billPayCount)
	}
	var retCount int64
	if database.Migrator().HasTable(&models.CustomerRetainer{}) {
		database.Model(&models.CustomerRetainer{}).Where("bank_transaction_id = ? AND status != 'VOIDED'", bt.ID).Count(&retCount)
	}
	if invPaymentCount > 0 || legacyInvCount > 0 || billPayCount > 0 || retCount > 0 {
		deleteJournalEntriesBySource(database, "BANK_TRANSACTION", bankTxID)
		return nil
	}

	// If this transaction is the secondary leg of an explicitly paired transfer (bt.ID > *bt.PairedTransactionID),
	// the primary leg (*bt.PairedTransactionID) owns the single shared TRANSFER JournalEntry.
	if bt.PairedTransactionID != nil && *bt.PairedTransactionID > 0 && bt.ID > *bt.PairedTransactionID {
		deleteJournalEntriesBySource(database, "BANK_TRANSACTION", bankTxID)
		deleteJournalEntriesBySource(database, "TRANSFER", bankTxID)
		return nil
	}

	// Deduplicate unpaired mirror-leg transfers: if this is an inflow (+X) categorized back to another
	// ASSET/LIABILITY account that already has a matching outflow (-X) categorized to this account within ±72h,
	// the outflow leg owns the canonical transfer JournalEntry.
	if bt.PairedTransactionID == nil && bt.Amount.Cents > 0 && bt.ChartAccountID != nil && bt.CategoryAccountID != nil && *bt.ChartAccountID != *bt.CategoryAccountID {
		if dstAcc, ok := sys.ByID[*bt.CategoryAccountID]; ok && (dstAcc.Type == "ASSET" || dstAcc.Type == "LIABILITY") {
			winStart := bt.Date.Add(-72 * time.Hour)
			winEnd := bt.Date.Add(72 * time.Hour)
			var mirrorCount int64
			database.Model(&models.BankTransaction{}).
				Where("id != ? AND chart_account_id = ? AND category_account_id = ? AND amount = ? AND date >= ? AND date <= ?",
					bt.ID, *bt.CategoryAccountID, *bt.ChartAccountID, -bt.Amount.Cents, winStart, winEnd).
				Where("deleted_at IS NULL AND (review_status IS NULL OR review_status = '' OR review_status = 'APPROVED' OR review_status = 'WARNINGS_IGNORED')").
				Count(&mirrorCount)
			if mirrorCount > 0 {
				deleteJournalEntriesBySource(database, "BANK_TRANSACTION", bankTxID)
				deleteJournalEntriesBySource(database, "TRANSFER", bankTxID)
				return nil
			}
		}
	}

	bankAccID := sys.CheckingID
	if bt.ChartAccountID != nil && *bt.ChartAccountID > 0 {
		bankAccID = *bt.ChartAccountID
	}
	if bankAccID == 0 {
		return nil
	}
	bankAcc := sys.ByID[bankAccID]

	// Load confirmed Expenses linked to this BankTransaction
	var confirmedExpenses []models.Expense
	database.Joins("JOIN expense_bank_transactions ebt ON ebt.expense_id = expenses.id").
		Where("ebt.bank_transaction_id = ? AND ebt.status = 'confirmed' AND COALESCE(expenses.review_status, '') NOT IN ('DELETED', 'PENDING')", bt.ID).
		Preload("LineItems").
		Order("expenses.timestamp ASC, expenses.id ASC").
		Find(&confirmedExpenses)

	inherited, unalloc := ResolveInheritedLineItemsForTransaction(database, &bt, confirmedExpenses, sys)
	absCents := bt.Amount.Abs().Cents
	isOutflow := bt.Amount.Cents < 0

	var lines []models.JournalLine
	hasSuspense := unalloc.Cents > 0

	// Bank/Card leg
	bankLine := models.JournalLine{
		LineOrder:             0,
		ChartAccountID:        bankAccID,
		Description:           bt.Description,
		VendorOrClient:        bt.Description,
		ClearedStatus:         bt.ClearedStatus,
		ReconciledStatementID: bt.ReconciledStatementID,
	}
	if isOutflow {
		bankLine.Credit = models.Money{Cents: absCents}
	} else {
		bankLine.Debit = models.Money{Cents: absCents}
	}
	lines = append(lines, bankLine)

	for i, il := range inherited {
		if il.Amount.Cents == 0 {
			continue
		}
		var targetAccID uint
		if il.IsPersonal && sys.OwnerDrawID > 0 {
			targetAccID = sys.OwnerDrawID
		} else if il.ChartAccountID != nil && *il.ChartAccountID > 0 && !il.IsUnknownItem {
			targetAccID = *il.ChartAccountID
		} else if !isOutflow && bankAcc.Type == "LIABILITY" {
			// Positive uncategorized entry on a LIABILITY (credit card) account is a card payment/credit, not 9998 Revenue
			if sys.OwnerCapitalID > 0 {
				targetAccID = sys.OwnerCapitalID
			} else if sys.OwnerDrawID > 0 {
				targetAccID = sys.OwnerDrawID
			} else if sys.CheckingID > 0 {
				targetAccID = sys.CheckingID
			} else {
				targetAccID = bankAccID
			}
		} else {
			hasSuspense = true
			targetAccID = ensureSuspenseAccountID(database, &sys, !isOutflow)
			if targetAccID == 0 {
				targetAccID = sys.OwnerDrawID
			}
			if targetAccID == 0 {
				targetAccID = bankAccID
			}
		}
		vendor := il.VendorOrClient
		if vendor == "" {
			vendor = bt.Description
		}
		jl := models.JournalLine{
			LineOrder:      i + 1,
			ChartAccountID: targetAccID,
			Description:    il.Description,
			VendorOrClient: vendor,
			SourceLineType: il.SourceType,
			SourceLineID:   il.SourceLineID,
		}
		if isOutflow {
			jl.Debit = il.Amount.Abs()
		} else {
			jl.Credit = il.Amount.Abs()
		}
		lines = append(lines, jl)
	}

	status := "POSTED"
	if hasSuspense {
		status = "UNCATEGORIZED"
	}
	sourceType := "BANK_TRANSACTION"
	if bt.PairedTransactionID != nil && *bt.PairedTransactionID > 0 {
		sourceType = "TRANSFER"
	}
	entryDate := bt.Date
	if len(confirmedExpenses) == 1 && !confirmedExpenses[0].Timestamp.IsZero() {
		entryDate = confirmedExpenses[0].Timestamp
	}
	cashDate := bt.Date
	return upsertJournalEntry(database, sourceType, bt.ID, fmt.Sprintf("JE-BT-%d", bt.ID), entryDate, &cashDate, bt.Description, status, "BOTH", lines)
}

// SyncInvoiceJournalEntries synchronizes the Accrual Invoice JournalEntry and any InvoicePayment JournalEntries.
func SyncInvoiceJournalEntries(database *gorm.DB, invoiceID uint) error {
	if database == nil {
		database = db.DB
	}
	if database == nil || invoiceID == 0 {
		return nil
	}

	sys := LoadSystemAccountIDs(database)

	var inv models.Invoice
	if err := database.Preload("LineItems").Preload("LineItems.TaxRate").Preload("Payments").First(&inv, invoiceID).Error; err != nil {
		deleteJournalEntriesBySource(database, "INVOICE", invoiceID)
		return nil
	}

	isExcludedOrDraft := inv.Status == "DRAFT" || inv.Status == "VOID" ||
		inv.ReviewStatus == "IGNORED" || inv.ReviewStatus == "DELETED" || inv.ReviewStatus == "PENDING"
	if isExcludedOrDraft || inv.TotalAmount.Cents <= 0 || sys.AccountsReceivableID == 0 {
		deleteJournalEntriesBySource(database, "INVOICE", inv.ID)
		for _, p := range inv.Payments {
			deleteJournalEntriesBySource(database, "INVOICE_PAYMENT", p.ID)
			deleteJournalEntriesBySource(database, "INVOICE_PAYMENT_CASH", p.ID)
		}
		return nil
	}

	// 1. Accrual Entry on IssueDate (ACCRUAL_ONLY): DR 1100 Accounts Receivable / CR 4xxx Revenue LineItems / CR 2150 Sales Tax Payable
	var accrualLines []models.JournalLine
	accrualLines = append(accrualLines, models.JournalLine{
		LineOrder:      0,
		ChartAccountID: sys.AccountsReceivableID,
		Debit:          inv.TotalAmount.Abs(),
		Description:    fmt.Sprintf("Invoice %s — %s", inv.InvoiceNumber, inv.ClientName),
		VendorOrClient: inv.ClientName,
	})

	hasSuspense := false
	var lineSumCents int64
	for i, ili := range inv.LineItems {
		amt := ili.Amount.Abs()
		if amt.Cents == 0 {
			continue
		}
		catID := ili.ChartAccountID
		if catID == nil {
			catID = inv.CategoryAccountID
		}
		var targetID uint
		if catID != nil && *catID > 0 {
			targetID = *catID
		} else {
			hasSuspense = true
			targetID = sys.SalesRevenueID
		}
		lineIDCopy := ili.ID
		accrualLines = append(accrualLines, models.JournalLine{
			LineOrder:      i + 1,
			ChartAccountID: targetID,
			Credit:         amt,
			Description:    ili.Description,
			VendorOrClient: inv.ClientName,
			SourceLineType: "INVOICE_LINE",
			SourceLineID:   &lineIDCopy,
		})
		lineSumCents += amt.Cents
	}

	if len(inv.LineItems) == 0 {
		preTaxCents := inv.Subtotal.Abs().Cents
		if preTaxCents == 0 && inv.TotalAmount.Abs().Cents > inv.TaxAmount.Abs().Cents {
			preTaxCents = inv.TotalAmount.Abs().Cents - inv.TaxAmount.Abs().Cents
		}
		if preTaxCents > 0 {
			targetID := sys.SalesRevenueID
			if inv.CategoryAccountID != nil && *inv.CategoryAccountID > 0 {
				targetID = *inv.CategoryAccountID
			} else {
				hasSuspense = true
			}
			accrualLines = append(accrualLines, models.JournalLine{
				LineOrder:      1,
				ChartAccountID: targetID,
				Credit:         models.Money{Cents: preTaxCents},
				Description:    fmt.Sprintf("Invoice %s Revenue", inv.InvoiceNumber),
				VendorOrClient: inv.ClientName,
			})
			lineSumCents = preTaxCents
		}
	}

	taxCents := inv.TotalAmount.Abs().Cents - lineSumCents
	if taxCents > 0 {
		defaultTaxAccID := sys.SalesTaxPayableID
		if defaultTaxAccID == 0 {
			defaultTaxAccID = sys.SalesRevenueID
		}
		taxByAcc := make(map[uint]int64)
		taxLabelByAcc := make(map[uint]string)
		var lineTaxSum int64
		for _, ili := range inv.LineItems {
			tCents := ili.TaxAmount.Abs().Cents
			if tCents <= 0 {
				continue
			}
			accID := defaultTaxAccID
			if ili.TaxRate != nil && ili.TaxRate.TaxPayableAccountID != nil && *ili.TaxRate.TaxPayableAccountID > 0 {
				accID = *ili.TaxRate.TaxPayableAccountID
			}
			taxByAcc[accID] += tCents
			if ili.TaxRate != nil && ili.TaxRate.Jurisdiction != "" {
				taxLabelByAcc[accID] = ili.TaxRate.Jurisdiction
			}
			lineTaxSum += tCents
		}
		if remainder := taxCents - lineTaxSum; remainder != 0 {
			if remainder > 0 || taxByAcc[defaultTaxAccID] >= -remainder {
				taxByAcc[defaultTaxAccID] += remainder
			}
		}

		accIDs := make([]uint, 0, len(taxByAcc))
		for id, amtCents := range taxByAcc {
			if amtCents > 0 {
				accIDs = append(accIDs, id)
			}
		}
		sort.Slice(accIDs, func(i, j int) bool { return accIDs[i] < accIDs[j] })

		for _, taxAccID := range accIDs {
			desc := fmt.Sprintf("Invoice %s — Sales Tax Payable", inv.InvoiceNumber)
			if jur := taxLabelByAcc[taxAccID]; jur != "" {
				desc = fmt.Sprintf("Invoice %s — Sales Tax (%s)", inv.InvoiceNumber, jur)
			}
			accrualLines = append(accrualLines, models.JournalLine{
				LineOrder:      len(accrualLines),
				ChartAccountID: taxAccID,
				Credit:         models.Money{Cents: taxByAcc[taxAccID]},
				Description:    desc,
				VendorOrClient: inv.ClientName,
			})
		}
	}

	status := "POSTED"
	if hasSuspense {
		status = "UNCATEGORIZED"
	}
	var cashDatePtr *time.Time
	if inv.PaidDate != nil {
		cashDatePtr = inv.PaidDate
	}
	if err := upsertJournalEntry(database, "INVOICE", inv.ID, fmt.Sprintf("JE-INV-%d", inv.ID), inv.IssueDate, cashDatePtr, fmt.Sprintf("Invoice %s — %s", inv.InvoiceNumber, inv.ClientName), status, "ACCRUAL_ONLY", accrualLines); err != nil {
		return err
	}

	// 2. Payment Entries (INVOICE_PAYMENT for ACCRUAL_ONLY + INVOICE_PAYMENT_CASH for CASH_ONLY)
	for _, p := range inv.Payments {
		if p.GrossAmount.Cents <= 0 {
			continue
		}
		depAccID := sys.CheckingID
		if p.DepositAccountID != nil && *p.DepositAccountID > 0 {
			depAccID = *p.DepositAccountID
		} else if p.BankTransactionID != nil {
			var bt models.BankTransaction
			if err := database.First(&bt, *p.BankTransactionID).Error; err == nil && bt.ChartAccountID != nil {
				depAccID = *bt.ChartAccountID
			}
		} else if p.PaymentMethod == "CASH" && sys.CashOnHandID > 0 {
			depAccID = sys.CashOnHandID
		}

		var payLines []models.JournalLine
		payLines = append(payLines, models.JournalLine{
			LineOrder:      0,
			ChartAccountID: depAccID,
			Debit:          p.NetDepositAmount.Abs(),
			Description:    fmt.Sprintf("Payment for Invoice %s — %s", inv.InvoiceNumber, inv.ClientName),
			VendorOrClient: inv.ClientName,
		})
		if p.FeeAmount.Cents > 0 && sys.MerchantFeesID > 0 {
			payLines = append(payLines, models.JournalLine{
				LineOrder:      1,
				ChartAccountID: sys.MerchantFeesID,
				Debit:          p.FeeAmount.Abs(),
				Description:    fmt.Sprintf("Merchant Processing Fee — Invoice %s", inv.InvoiceNumber),
				VendorOrClient: "Payment Processor",
			})
		}
		payLines = append(payLines, models.JournalLine{
			LineOrder:      len(payLines),
			ChartAccountID: sys.AccountsReceivableID,
			Credit:         p.GrossAmount.Abs(),
			Description:    fmt.Sprintf("Settlement of Invoice %s", inv.InvoiceNumber),
			VendorOrClient: inv.ClientName,
		})
		pDate := p.PaidDate
		if err := upsertJournalEntry(database, "INVOICE_PAYMENT", p.ID, fmt.Sprintf("JE-INVPAY-%d", p.ID), pDate, &pDate, fmt.Sprintf("Payment Received — Invoice %s (%s)", inv.InvoiceNumber, inv.ClientName), "POSTED", "ACCRUAL_ONLY", payLines); err != nil {
			return err
		}

		// Cash-Basis equivalent entry: DR Bank/Cash (Net) + DR 5810 Fees / CR 4xxx Revenue + CR 2150 Sales Tax
		var cashPayLines []models.JournalLine
		cashPayLines = append(cashPayLines, models.JournalLine{
			LineOrder:      0,
			ChartAccountID: depAccID,
			Debit:          p.NetDepositAmount.Abs(),
			Description:    fmt.Sprintf("Cash Receipt for Invoice %s — %s", inv.InvoiceNumber, inv.ClientName),
			VendorOrClient: inv.ClientName,
		})
		if p.FeeAmount.Cents > 0 && sys.MerchantFeesID > 0 {
			cashPayLines = append(cashPayLines, models.JournalLine{
				LineOrder:      1,
				ChartAccountID: sys.MerchantFeesID,
				Debit:          p.FeeAmount.Abs(),
				Description:    fmt.Sprintf("Merchant Processing Fee — Invoice %s", inv.InvoiceNumber),
				VendorOrClient: "Payment Processor",
			})
		}
		taxPortionCents := int64(0)
		if inv.TaxAmount.Cents > 0 && inv.TotalAmount.Cents > 0 {
			taxPortionCents = (p.GrossAmount.Abs().Cents * inv.TaxAmount.Abs().Cents) / inv.TotalAmount.Abs().Cents
		}
		revPortionCents := p.GrossAmount.Abs().Cents - taxPortionCents
		if revPortionCents > 0 {
			if len(inv.LineItems) > 0 {
				weights := make([]int64, len(inv.LineItems))
				for i, ili := range inv.LineItems {
					weights[i] = ili.Amount.Abs().Cents
				}
				shares := models.AllocateCentsProportionally(revPortionCents, weights)
				for i, ili := range inv.LineItems {
					if shares[i] == 0 {
						continue
					}
					catID := ili.ChartAccountID
					if catID == nil {
						catID = inv.CategoryAccountID
					}
					targetID := sys.SalesRevenueID
					if catID != nil && *catID > 0 {
						targetID = *catID
					}
					lineIDCopy := ili.ID
					cashPayLines = append(cashPayLines, models.JournalLine{
						LineOrder:      len(cashPayLines),
						ChartAccountID: targetID,
						Credit:         models.Money{Cents: shares[i]},
						Description:    ili.Description,
						VendorOrClient: inv.ClientName,
						SourceLineType: "INVOICE_LINE",
						SourceLineID:   &lineIDCopy,
					})
				}
			} else {
				targetID := sys.SalesRevenueID
				if inv.CategoryAccountID != nil && *inv.CategoryAccountID > 0 {
					targetID = *inv.CategoryAccountID
				}
				cashPayLines = append(cashPayLines, models.JournalLine{
					LineOrder:      len(cashPayLines),
					ChartAccountID: targetID,
					Credit:         models.Money{Cents: revPortionCents},
					Description:    fmt.Sprintf("Invoice %s Cash Revenue", inv.InvoiceNumber),
					VendorOrClient: inv.ClientName,
				})
			}
		}
		if taxPortionCents > 0 {
			taxAccID := sys.SalesTaxPayableID
			if taxAccID == 0 {
				taxAccID = sys.SalesRevenueID
			}
			cashPayLines = append(cashPayLines, models.JournalLine{
				LineOrder:      len(cashPayLines),
				ChartAccountID: taxAccID,
				Credit:         models.Money{Cents: taxPortionCents},
				Description:    fmt.Sprintf("Invoice %s — Sales Tax Collected", inv.InvoiceNumber),
				VendorOrClient: inv.ClientName,
			})
		}
		if err := upsertJournalEntry(database, "INVOICE_PAYMENT_CASH", p.ID, fmt.Sprintf("JE-INVPAYC-%d", p.ID), pDate, &pDate, fmt.Sprintf("Cash Basis Receipt — Invoice %s (%s)", inv.InvoiceNumber, inv.ClientName), "POSTED", "CASH_ONLY", cashPayLines); err != nil {
			return err
		}
	}

	// 3. Credit Memo Entry (INVOICE_CREDIT_MEMO): DR 4090 Returns & Allowances (+ 2150 Sales Tax) / CR 1100 A/R
	if inv.CreditMemoAmount.Cents > 0 {
		cmCents := inv.CreditMemoAmount.Abs().Cents
		cmTax := int64(0)
		if inv.TaxAmount.Cents > 0 && inv.TotalAmount.Cents > 0 {
			cmTax = (cmCents * inv.TaxAmount.Abs().Cents) / inv.TotalAmount.Abs().Cents
		}
		cmRev := cmCents - cmTax
		retAccID := sys.ReturnsAllowancesID
		if retAccID == 0 {
			retAccID = sys.SalesRevenueID
		}
		var cmLines []models.JournalLine
		if cmRev > 0 {
			cmLines = append(cmLines, models.JournalLine{
				LineOrder:      len(cmLines),
				ChartAccountID: retAccID,
				Debit:          models.Money{Cents: cmRev},
				Description:    fmt.Sprintf("Credit Memo — Invoice %s", inv.InvoiceNumber),
				VendorOrClient: inv.ClientName,
			})
		}
		if cmTax > 0 && sys.SalesTaxPayableID > 0 {
			cmLines = append(cmLines, models.JournalLine{
				LineOrder:      len(cmLines),
				ChartAccountID: sys.SalesTaxPayableID,
				Debit:          models.Money{Cents: cmTax},
				Description:    fmt.Sprintf("Sales Tax Credit — Invoice %s", inv.InvoiceNumber),
				VendorOrClient: inv.ClientName,
			})
		}
		cmLines = append(cmLines, models.JournalLine{
			LineOrder:      len(cmLines),
			ChartAccountID: sys.AccountsReceivableID,
			Credit:         models.Money{Cents: cmCents},
			Description:    fmt.Sprintf("A/R Credit Memo Reduction — Invoice %s", inv.InvoiceNumber),
			VendorOrClient: inv.ClientName,
		})
		if err := upsertJournalEntry(database, "INVOICE_CREDIT_MEMO", inv.ID, fmt.Sprintf("JE-INVCM-%d", inv.ID), inv.IssueDate, nil, fmt.Sprintf("Credit Memo — Invoice %s (%s)", inv.InvoiceNumber, inv.ClientName), "POSTED", "ACCRUAL_ONLY", cmLines); err != nil {
			return err
		}
	} else {
		deleteJournalEntriesBySource(database, "INVOICE_CREDIT_MEMO", inv.ID)
	}

	// 4. Bad Debt Write-Off Entry (INVOICE_WRITEOFF): DR 1150 Allowance for Doubtful Accounts / CR 1100 A/R
	if inv.WrittenOffAmount.Cents > 0 {
		woCents := inv.WrittenOffAmount.Abs().Cents
		woDate := inv.IssueDate
		if inv.WrittenOffDate != nil {
			woDate = *inv.WrittenOffDate
		}
		allowanceID := sys.AllowanceARID
		if allowanceID == 0 {
			allowanceID = sys.LossOnDisposalID
		}
		if allowanceID == 0 {
			allowanceID = sys.ReturnsAllowancesID
		}
		if allowanceID > 0 {
			woLines := []models.JournalLine{
				{
					LineOrder:      0,
					ChartAccountID: allowanceID,
					Debit:          models.Money{Cents: woCents},
					Description:    fmt.Sprintf("Bad Debt Write-Off — Invoice %s", inv.InvoiceNumber),
					VendorOrClient: inv.ClientName,
				},
				{
					LineOrder:      1,
					ChartAccountID: sys.AccountsReceivableID,
					Credit:         models.Money{Cents: woCents},
					Description:    fmt.Sprintf("Write-Off Uncollectible A/R — Invoice %s", inv.InvoiceNumber),
					VendorOrClient: inv.ClientName,
				},
			}
			if err := upsertJournalEntry(database, "INVOICE_WRITEOFF", inv.ID, fmt.Sprintf("JE-INVWO-%d", inv.ID), woDate, nil, fmt.Sprintf("Bad Debt Write-Off — Invoice %s (%s)", inv.InvoiceNumber, inv.ClientName), "POSTED", "ACCRUAL_ONLY", woLines); err != nil {
				return err
			}
		}
	} else {
		deleteJournalEntriesBySource(database, "INVOICE_WRITEOFF", inv.ID)
	}
	return nil
}

// SyncBillPaymentJournalEntries posts balanced Accrual (DR 2010 A/P / CR Bank) and Cash-Basis (DR Expense / CR Bank)
// entries for a Vendor BillPayment.
func SyncBillPaymentJournalEntries(database *gorm.DB, billPaymentID uint) error {
	if database == nil {
		database = db.DB
	}
	if database == nil || billPaymentID == 0 || !database.Migrator().HasTable(&models.BillPayment{}) {
		return nil
	}

	sys := LoadSystemAccountIDs(database)
	var bp models.BillPayment
	if err := database.Preload("Allocations.Expense.LineItems").First(&bp, billPaymentID).Error; err != nil {
		deleteJournalEntriesBySource(database, "BILL_PAYMENT", billPaymentID)
		deleteJournalEntriesBySource(database, "BILL_PAYMENT_CASH", billPaymentID)
		return nil
	}

	if bp.Status == "VOIDED" || (bp.TotalPaid.Cents <= 0 && bp.DiscountTaken.Cents <= 0) || sys.AccountsPayableID == 0 {
		deleteJournalEntriesBySource(database, "BILL_PAYMENT", bp.ID)
		deleteJournalEntriesBySource(database, "BILL_PAYMENT_CASH", bp.ID)
		return nil
	}

	payAccID := bp.PaymentAccountID
	if payAccID == 0 {
		payAccID = sys.CheckingID
	}

	// 1. Accrual settlement: DR 2010 A/P (TotalPaid + DiscountTaken) / CR PaymentAccount (TotalPaid) + CR OtherIncome/Expense (DiscountTaken)
	totalSettled := bp.TotalPaid.Abs().Cents + bp.DiscountTaken.Abs().Cents
	accrualLines := []models.JournalLine{
		{
			LineOrder:      0,
			ChartAccountID: sys.AccountsPayableID,
			Debit:          models.Money{Cents: totalSettled},
			Description:    fmt.Sprintf("A/P Bill Payment %s — %s", bp.PaymentNumber, bp.VendorName),
			VendorOrClient: bp.VendorName,
		},
	}
	if bp.TotalPaid.Abs().Cents > 0 {
		accrualLines = append(accrualLines, models.JournalLine{
			LineOrder:      1,
			ChartAccountID: payAccID,
			Credit:         bp.TotalPaid.Abs(),
			Description:    fmt.Sprintf("Payment %s (%s)", bp.PaymentNumber, bp.PaymentMethod),
			VendorOrClient: bp.VendorName,
		})
	}
	if bp.DiscountTaken.Abs().Cents > 0 {
		discAccID := sys.SalesRevenueID
		if acc, ok := sys.ByCode["4210"]; ok {
			discAccID = acc.ID
		}
		accrualLines = append(accrualLines, models.JournalLine{
			LineOrder:      2,
			ChartAccountID: discAccID,
			Credit:         bp.DiscountTaken.Abs(),
			Description:    fmt.Sprintf("Early Payment Discount — %s", bp.PaymentNumber),
			VendorOrClient: bp.VendorName,
		})
	}
	pDate := bp.PaidDate
	if err := upsertJournalEntry(database, "BILL_PAYMENT", bp.ID, fmt.Sprintf("JE-BP-%d", bp.ID), pDate, &pDate, fmt.Sprintf("Bill Payment %s — %s", bp.PaymentNumber, bp.VendorName), "POSTED", "ACCRUAL_ONLY", accrualLines); err != nil {
		return err
	}

	// 2. Cash-Basis expense recognition: DR Expense LineItems proportionally / CR PaymentAccount
	var cashLines []models.JournalLine
	cashLines = append(cashLines, models.JournalLine{
		LineOrder:      0,
		ChartAccountID: payAccID,
		Credit:         bp.TotalPaid.Abs(),
		Description:    fmt.Sprintf("Cash Bill Payment %s — %s", bp.PaymentNumber, bp.VendorName),
		VendorOrClient: bp.VendorName,
	})
	fallbackExpID := ensureSuspenseAccountID(database, &sys, false)
	for _, alloc := range bp.Allocations {
		amtCents := alloc.AmountApplied.Cents
		if amtCents == 0 {
			continue
		}
		isCreditOffset := amtCents < 0
		absAmt := alloc.AmountApplied.Abs()
		if alloc.Expense != nil && len(alloc.Expense.LineItems) > 0 {
			weights := make([]int64, len(alloc.Expense.LineItems))
			for i, li := range alloc.Expense.LineItems {
				w := li.TotalLineAmount.Abs().Cents
				if w == 0 {
					w = li.Amount.Abs().Cents
				}
				weights[i] = w
			}
			shares := models.AllocateCentsProportionally(absAmt.Cents, weights)
			for i, li := range alloc.Expense.LineItems {
				if shares[i] == 0 {
					continue
				}
				catID := fallbackExpID
				if li.ChartAccountID != nil && *li.ChartAccountID > 0 {
					catID = *li.ChartAccountID
				}
				jl := models.JournalLine{
					LineOrder:      len(cashLines),
					ChartAccountID: catID,
					Description:    li.Description,
					VendorOrClient: bp.VendorName,
				}
				if isCreditOffset {
					jl.Credit = models.Money{Cents: shares[i]}
				} else {
					jl.Debit = models.Money{Cents: shares[i]}
				}
				cashLines = append(cashLines, jl)
			}
		} else {
			catID := fallbackExpID
			if alloc.Expense != nil && alloc.Expense.ChartAccountID != nil && *alloc.Expense.ChartAccountID > 0 {
				catID = *alloc.Expense.ChartAccountID
			}
			jl := models.JournalLine{
				LineOrder:      len(cashLines),
				ChartAccountID: catID,
				Description:    fmt.Sprintf("Bill Payment %s", bp.PaymentNumber),
				VendorOrClient: bp.VendorName,
			}
			if isCreditOffset {
				jl.Credit = absAmt
			} else {
				jl.Debit = absAmt
			}
			cashLines = append(cashLines, jl)
		}
	}
	if len(cashLines) >= 2 {
		return upsertJournalEntry(database, "BILL_PAYMENT_CASH", bp.ID, fmt.Sprintf("JE-BPC-%d", bp.ID), pDate, &pDate, fmt.Sprintf("Cash Basis Bill Payment %s — %s", bp.PaymentNumber, bp.VendorName), "POSTED", "CASH_ONLY", cashLines)
	}
	return nil
}

// SyncRetainerJournalEntries posts customer deposit receipts (DR Cash / CR 2200 Deferred Revenue)
// and invoice applications (Accrual: DR 2200 / CR 1100 A/R; Cash: DR 2200 / CR 4xxx Revenue).
func SyncRetainerJournalEntries(database *gorm.DB, retainerID uint) error {
	if database == nil {
		database = db.DB
	}
	if database == nil || retainerID == 0 || !database.Migrator().HasTable(&models.CustomerRetainer{}) {
		return nil
	}
	sys := LoadSystemAccountIDs(database)
	var ret models.CustomerRetainer
	if err := database.Preload("Customer").Preload("Applications").First(&ret, retainerID).Error; err != nil {
		deleteJournalEntriesBySource(database, "RETAINER", retainerID)
		return nil
	}
	if ret.Status == "VOIDED" || ret.OriginalAmount.Cents <= 0 || sys.DeferredRevenueID == 0 {
		deleteJournalEntriesBySource(database, "RETAINER", ret.ID)
		for _, app := range ret.Applications {
			deleteJournalEntriesBySource(database, "RETAINER_APPLY", app.ID)
			deleteJournalEntriesBySource(database, "RETAINER_APPLY_CASH", app.ID)
		}
		return nil
	}

	custName := ""
	if ret.Customer != nil {
		custName = ret.Customer.Name
	}
	depAccID := ret.DepositAccountID
	if depAccID == 0 {
		depAccID = sys.CheckingID
	}

	recDate := ret.ReceivedDate
	retLines := []models.JournalLine{
		{
			LineOrder:      0,
			ChartAccountID: depAccID,
			Debit:          ret.OriginalAmount.Abs(),
			Description:    fmt.Sprintf("Customer Retainer %s — %s", ret.RetainerNumber, custName),
			VendorOrClient: custName,
		},
		{
			LineOrder:      1,
			ChartAccountID: sys.DeferredRevenueID,
			Credit:         ret.OriginalAmount.Abs(),
			Description:    fmt.Sprintf("Unearned Customer Deposit %s", ret.RetainerNumber),
			VendorOrClient: custName,
		},
	}
	if err := upsertJournalEntry(database, "RETAINER", ret.ID, fmt.Sprintf("JE-RET-%d", ret.ID), recDate, &recDate, fmt.Sprintf("Customer Retainer %s — %s", ret.RetainerNumber, custName), "POSTED", "BOTH", retLines); err != nil {
		return err
	}

	for _, app := range ret.Applications {
		if app.Amount.Cents <= 0 {
			continue
		}
		var inv models.Invoice
		if err := database.Preload("LineItems").First(&inv, app.InvoiceID).Error; err != nil {
			continue
		}
		appDate := app.AppliedDate
		// Accrual: DR 2200 Deferred Revenue / CR 1100 A/R
		if sys.AccountsReceivableID > 0 {
			accApply := []models.JournalLine{
				{
					LineOrder:      0,
					ChartAccountID: sys.DeferredRevenueID,
					Debit:          app.Amount.Abs(),
					Description:    fmt.Sprintf("Apply Retainer %s to Invoice %s", ret.RetainerNumber, inv.InvoiceNumber),
					VendorOrClient: custName,
				},
				{
					LineOrder:      1,
					ChartAccountID: sys.AccountsReceivableID,
					Credit:         app.Amount.Abs(),
					Description:    fmt.Sprintf("Retainer Settlement — Invoice %s", inv.InvoiceNumber),
					VendorOrClient: custName,
				},
			}
			if err := upsertJournalEntry(database, "RETAINER_APPLY", app.ID, fmt.Sprintf("JE-RETA-%d", app.ID), appDate, &appDate, fmt.Sprintf("Apply Retainer %s → Invoice %s", ret.RetainerNumber, inv.InvoiceNumber), "POSTED", "ACCRUAL_ONLY", accApply); err != nil {
				return err
			}
		}
		// Cash: DR 2200 Deferred Revenue / CR 4xxx Revenue
		revID := sys.SalesRevenueID
		if inv.CategoryAccountID != nil && *inv.CategoryAccountID > 0 {
			revID = *inv.CategoryAccountID
		} else if len(inv.LineItems) > 0 && inv.LineItems[0].ChartAccountID != nil {
			revID = *inv.LineItems[0].ChartAccountID
		}
		if revID > 0 {
			cashApply := []models.JournalLine{
				{
					LineOrder:      0,
					ChartAccountID: sys.DeferredRevenueID,
					Debit:          app.Amount.Abs(),
					Description:    fmt.Sprintf("Recognize Retainer %s on Invoice %s", ret.RetainerNumber, inv.InvoiceNumber),
					VendorOrClient: custName,
				},
				{
					LineOrder:      1,
					ChartAccountID: revID,
					Credit:         app.Amount.Abs(),
					Description:    fmt.Sprintf("Cash Basis Revenue — Retainer %s / Invoice %s", ret.RetainerNumber, inv.InvoiceNumber),
					VendorOrClient: custName,
				},
			}
			if err := upsertJournalEntry(database, "RETAINER_APPLY_CASH", app.ID, fmt.Sprintf("JE-RETAC-%d", app.ID), appDate, &appDate, fmt.Sprintf("Cash Revenue from Retainer %s → Invoice %s", ret.RetainerNumber, inv.InvoiceNumber), "POSTED", "CASH_ONLY", cashApply); err != nil {
				return err
			}
		}
	}
	return nil
}

// EnsureMissingJournalEntriesSynced lazily generates JournalEntries for any active Expenses, BankTransactions,
// or Invoices that do not yet have corresponding JournalEntry postings (e.g., direct DB inserts or legacy data).
func EnsureMissingJournalEntriesSynced(database *gorm.DB) {
	if database == nil {
		database = db.DB
	}
	if database == nil || !database.Migrator().HasTable(&models.JournalEntry{}) {
		return
	}

	var invIDs []uint
	_ = database.Model(&models.Invoice{}).
		Where("deleted_at IS NULL AND COALESCE(status, '') NOT IN ('DRAFT', 'VOID') AND COALESCE(review_status, '') NOT IN ('IGNORED', 'DELETED', 'PENDING') AND total_amount > 0").
		Where("id NOT IN (SELECT source_id FROM journal_entries WHERE source_type = 'INVOICE' AND source_id IS NOT NULL)").
		Pluck("id", &invIDs).Error
	for _, id := range invIDs {
		_ = SyncInvoiceJournalEntries(database, id)
	}

	var expIDs []uint
	_ = database.Model(&models.Expense{}).
		Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('DELETED', 'PENDING') AND amount != 0").
		Where("id NOT IN (SELECT source_id FROM journal_entries WHERE source_type = 'EXPENSE' AND source_id IS NOT NULL)").
		Where("id NOT IN (SELECT ebt.expense_id FROM expense_bank_transactions ebt JOIN journal_entries je ON je.source_id = ebt.bank_transaction_id AND je.source_type IN ('BANK_TRANSACTION', 'TRANSFER', 'BILL_PAYMENT') WHERE ebt.status = 'confirmed')").
		Pluck("id", &expIDs).Error
	for _, id := range expIDs {
		_ = SyncExpenseJournalEntry(database, id)
	}

	var btIDs []uint
	btQuery := database.Model(&models.BankTransaction{}).
		Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('DELETED', 'PENDING') AND amount != 0").
		Where("id NOT IN (SELECT source_id FROM journal_entries WHERE source_type IN ('BANK_TRANSACTION', 'TRANSFER', 'BILL_PAYMENT') AND source_id IS NOT NULL)")
	if database.Migrator().HasTable(&models.InvoicePayment{}) {
		btQuery = btQuery.Where("id NOT IN (SELECT bank_transaction_id FROM invoice_payments WHERE bank_transaction_id IS NOT NULL)")
	}
	if database.Migrator().HasTable(&models.BillPayment{}) {
		btQuery = btQuery.Where("id NOT IN (SELECT bank_transaction_id FROM bill_payments WHERE bank_transaction_id IS NOT NULL)")
	}
	if database.Migrator().HasTable(&models.CustomerRetainer{}) {
		btQuery = btQuery.Where("id NOT IN (SELECT bank_transaction_id FROM customer_retainers WHERE bank_transaction_id IS NOT NULL)")
	}
	_ = btQuery.Pluck("id", &btIDs).Error
	for _, id := range btIDs {
		_ = SyncBankTransactionJournalEntry(database, id)
	}

	if database.Migrator().HasTable(&models.BillPayment{}) {
		var bpIDs []uint
		_ = database.Model(&models.BillPayment{}).
			Where("COALESCE(status, 'POSTED') NOT IN ('VOID', 'VOIDED')").
			Where("id NOT IN (SELECT source_id FROM journal_entries WHERE source_type = 'BILL_PAYMENT' AND source_id IS NOT NULL)").
			Pluck("id", &bpIDs).Error
		for _, id := range bpIDs {
			_ = SyncBillPaymentJournalEntries(database, id)
		}
	}

	if database.Migrator().HasTable(&models.CustomerRetainer{}) {
		var retIDs []uint
		_ = database.Model(&models.CustomerRetainer{}).
			Where("COALESCE(status, '') NOT IN ('VOID', 'VOIDED')").
			Where("id NOT IN (SELECT source_id FROM journal_entries WHERE source_type = 'RETAINER' AND source_id IS NOT NULL)").
			Pluck("id", &retIDs).Error
		for _, id := range retIDs {
			_ = SyncRetainerJournalEntries(database, id)
		}
	}
}

func deleteJournalEntriesBySource(database *gorm.DB, sourceType string, sourceID uint) {
	if database == nil {
		return
	}
	var entries []models.JournalEntry
	if err := database.Where("source_type = ? AND source_id = ?", sourceType, sourceID).Find(&entries).Error; err == nil {
		for _, e := range entries {
			database.Where("journal_entry_id = ?", e.ID).Delete(&models.JournalLine{})
			database.Delete(&models.JournalEntry{}, e.ID)
		}
	}
}

func upsertJournalEntry(
	database *gorm.DB,
	sourceType string,
	sourceID uint,
	entryNumber string,
	entryDate time.Time,
	cashDate *time.Time,
	memo string,
	status string,
	basisScope string,
	lines []models.JournalLine,
) error {
	if database == nil || len(lines) < 2 {
		return nil
	}
	if basisScope == "" {
		basisScope = "BOTH"
	}

	// Enforce exact double-entry zero variance: Sum(Debit) == Sum(Credit)
	var sumDR, sumCR int64
	for _, l := range lines {
		sumDR += l.Debit.Cents
		sumCR += l.Credit.Cents
	}
	if sumDR == 0 && sumCR == 0 {
		deleteJournalEntriesBySource(database, sourceType, sourceID)
		return nil
	}
	if sumDR != sumCR {
		errMsg := fmt.Sprintf("GL IMBALANCE REJECTED [%s #%d %s]: DR=%d cents != CR=%d cents (diff=%d)",
			sourceType, sourceID, entryNumber, sumDR, sumCR, sumDR-sumCR)
		log.Printf("ERROR: %s", errMsg)
		if database.Migrator().HasTable(&models.ItemAuditLog{}) {
			_ = database.Create(&models.ItemAuditLog{
				ItemType: strings.ToLower(sourceType),
				ItemID:   sourceID,
				Action:   "GL_IMBALANCE_ERROR",
				Reason:   "UNBALANCED_AUTO_POSTING",
				Note:     errMsg,
			}).Error
		}
		events.Broadcast("GL_POSTING_ERROR", map[string]interface{}{
			"sourceType":  sourceType,
			"sourceId":    sourceID,
			"entryNumber": entryNumber,
			"debitCents":  sumDR,
			"creditCents": sumCR,
		})
		return fmt.Errorf("%s", errMsg)
	}

	var existing models.JournalEntry
	err := database.Where("source_type = ? AND source_id = ?", sourceType, sourceID).First(&existing).Error
	if err == nil {
		existing.EntryDate = entryDate
		existing.CashDate = cashDate
		existing.Memo = memo
		existing.Status = status
		existing.BasisScope = basisScope
		if err := database.Save(&existing).Error; err != nil {
			return err
		}
		if err := database.Where("journal_entry_id = ?", existing.ID).Delete(&models.JournalLine{}).Error; err != nil {
			return err
		}
		for i := range lines {
			lines[i].ID = 0
			lines[i].JournalEntryID = existing.ID
			if err := database.Create(&lines[i]).Error; err != nil {
				return err
			}
		}
		return nil
	}

	srcIDCopy := sourceID
	je := models.JournalEntry{
		EntryNumber: entryNumber,
		EntryDate:   entryDate,
		CashDate:    cashDate,
		Memo:        memo,
		SourceType:  sourceType,
		SourceID:    &srcIDCopy,
		Status:      status,
		BasisScope:  basisScope,
	}
	if err := database.Create(&je).Error; err != nil {
		return err
	}
	for i := range lines {
		lines[i].ID = 0
		lines[i].JournalEntryID = je.ID
		if err := database.Create(&lines[i]).Error; err != nil {
			return err
		}
	}
	return nil
}
