package utils

import (
	"fmt"
	"math"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"gorm.io/gorm"
)

// macrsAnnualRates maps IRS Pub 946 half-year MACRS annual depreciation rates by recovery year (0-indexed).
var macrsAnnualRates = map[string][]float64{
	"MACRS_5YR":  {0.2000, 0.3200, 0.1920, 0.1152, 0.1152, 0.0576},
	"MACRS_7YR":  {0.1429, 0.2449, 0.1749, 0.1249, 0.0893, 0.0892, 0.0893, 0.0446},
	"MACRS_15YR": {0.0500, 0.0950, 0.0855, 0.0770, 0.0693, 0.0623, 0.0590, 0.0590, 0.0591, 0.0590, 0.0591, 0.0590, 0.0591, 0.0590, 0.0591, 0.0295},
}

// CalculateMonthlyBookDepreciationCents returns one month's GAAP Book depreciation in cents.
func CalculateMonthlyBookDepreciationCents(asset models.FixedAsset, alreadyAccumBookCents int64) int64 {
	depreciableBase := asset.CostBasis.Cents - asset.SalvageValue.Cents
	if depreciableBase <= 0 || asset.BookUsefulLifeMonths <= 0 {
		return 0
	}
	remaining := depreciableBase - alreadyAccumBookCents
	if remaining <= 0 {
		return 0
	}

	var monthly int64
	if asset.BookMethod == "DOUBLE_DECLINING" {
		netBook := asset.CostBasis.Cents - alreadyAccumBookCents
		monthly = int64(math.Round(float64(netBook) * 2.0 / float64(asset.BookUsefulLifeMonths)))
	} else {
		monthly = int64(math.Round(float64(depreciableBase) / float64(asset.BookUsefulLifeMonths)))
	}
	if monthly <= 0 && remaining > 0 {
		monthly = remaining
	}
	if monthly > remaining {
		monthly = remaining
	}
	return monthly
}

// CalculateMonthlyTaxDepreciationCents returns one month's Tax depreciation (§179, Bonus, or MACRS) in cents.
func CalculateMonthlyTaxDepreciationCents(asset models.FixedAsset, monthIndex int, alreadyAccumTaxCents int64) int64 {
	cost := asset.CostBasis.Cents
	if cost <= 0 {
		return 0
	}
	remaining := cost - alreadyAccumTaxCents
	if remaining <= 0 {
		return 0
	}

	var amt int64
	switch asset.TaxMethod {
	case "SECTION_179":
		if monthIndex == 1 {
			cap179 := asset.Section179Amount.Cents
			if cap179 <= 0 || cap179 > cost {
				cap179 = cost
			}
			amt = cap179
		}
	case "BONUS":
		pct := asset.BonusDeprPct
		if pct <= 0 {
			pct = 100
		}
		if monthIndex == 1 {
			bonus := int64(math.Round(float64(cost) * (pct / 100.0)))
			remAfterBonus := cost - bonus
			rate := macrsAnnualRates["MACRS_5YR"][0] / 12.0
			amt = bonus + int64(math.Round(float64(remAfterBonus)*rate))
		} else {
			bonus := int64(math.Round(float64(cost) * (pct / 100.0)))
			remAfterBonus := cost - bonus
			rates := macrsAnnualRates["MACRS_5YR"]
			yr := (monthIndex - 1) / 12
			if yr < len(rates) {
				amt = int64(math.Round(float64(remAfterBonus) * rates[yr] / 12.0))
			}
		}
	case "MACRS_5YR", "MACRS_7YR", "MACRS_15YR":
		rates := macrsAnnualRates[asset.TaxMethod]
		yr := (monthIndex - 1) / 12
		if yr < len(rates) {
			amt = int64(math.Round(float64(cost) * rates[yr] / 12.0))
		}
	default:
		// STRAIGHT_LINE tax parity
		amt = CalculateMonthlyBookDepreciationCents(asset, alreadyAccumTaxCents)
	}

	if amt > remaining {
		amt = remaining
	}
	if amt < 0 {
		amt = 0
	}
	return amt
}

func nextMonthEndUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month()+2, 0, 12, 0, 0, 0, time.UTC)
}

// PostMonthlyDepreciation computes and posts monthly Book GAAP Depreciation entries
// (DR 5720 Depreciation Expense / CR 1350 Accumulated Depreciation) along with parallel Tax depreciation
// for Form 4562 and Schedule M-1 through throughDate.
func PostMonthlyDepreciation(database *gorm.DB, throughDate time.Time) (entriesPosted int, totalBookCents int64, totalTaxCents int64, err error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return 0, 0, 0, fmt.Errorf("database not initialized")
	}

	endCutoff := monthEndUTC(throughDate)

	err = database.Transaction(func(tx *gorm.DB) error {
		var assets []models.FixedAsset
		if findErr := tx.Preload("DepreciationEntries").
			Where("status = 'ACTIVE'").Find(&assets).Error; findErr != nil {
			return findErr
		}

		for i := range assets {
			asset := &assets[i]
			existingMonths := make(map[string]bool)
			postedCount := 0
			for _, de := range asset.DepreciationEntries {
				if de.Status == "POSTED" {
					existingMonths[de.PeriodEndDate.Format("2006-01")] = true
					postedCount++
				}
			}

			cur := monthEndUTC(asset.PlacedInServiceDate)
			for !cur.After(endCutoff) {
				key := cur.Format("2006-01")
				if existingMonths[key] || IsDateInClosedPeriod(cur) {
					cur = nextMonthEndUTC(cur)
					continue
				}

				monthIdx := postedCount + 1
				bookAmt := CalculateMonthlyBookDepreciationCents(*asset, asset.AccumulatedBookDepr.Cents)
				taxAmt := CalculateMonthlyTaxDepreciationCents(*asset, monthIdx, asset.AccumulatedTaxDepr.Cents)
				if bookAmt == 0 && taxAmt == 0 {
					break
				}

				var jeID *uint
				if bookAmt > 0 {
					sid := asset.ID
					je := models.JournalEntry{
						EntryNumber: fmt.Sprintf("JE-DEP-%d-%s", asset.ID, cur.Format("200601")),
						EntryDate:   cur,
						Memo:        fmt.Sprintf("Monthly Depreciation — %s (%s)", asset.Name, asset.AssetCode),
						SourceType:  "DEPRECIATION",
						SourceID:    &sid,
						BasisScope:  "ACCRUAL_ONLY",
						IsAdjusting: true,
						Status:      "POSTED",
						Lines: []models.JournalLine{
							{
								LineOrder:      0,
								ChartAccountID: asset.DeprExpenseAccountID,
								Debit:          models.Money{Cents: bookAmt},
								Description:    fmt.Sprintf("Depreciation Expense — %s", asset.Name),
							},
							{
								LineOrder:      1,
								ChartAccountID: asset.AccumDeprAccountID,
								Credit:         models.Money{Cents: bookAmt},
								Description:    fmt.Sprintf("Accumulated Depreciation — %s", asset.Name),
							},
						},
					}
					if err := tx.Create(&je).Error; err != nil {
						return err
					}
					jeID = &je.ID
				}

				depEntry := models.FixedAssetDepreciationEntry{
					FixedAssetID:   asset.ID,
					PeriodEndDate:  cur,
					BookAmount:     models.Money{Cents: bookAmt},
					TaxAmount:      models.Money{Cents: taxAmt},
					JournalEntryID: jeID,
					Status:         "POSTED",
				}
				if err := tx.Create(&depEntry).Error; err != nil {
					return err
				}

				asset.AccumulatedBookDepr = models.Money{Cents: asset.AccumulatedBookDepr.Cents + bookAmt}
				asset.AccumulatedTaxDepr = models.Money{Cents: asset.AccumulatedTaxDepr.Cents + taxAmt}
				postedCount++
				existingMonths[key] = true
				entriesPosted++
				totalBookCents += bookAmt
				totalTaxCents += taxAmt

				cur = nextMonthEndUTC(cur)
			}

			depreciableBook := asset.CostBasis.Cents - asset.SalvageValue.Cents
			if asset.AccumulatedBookDepr.Cents >= depreciableBook && asset.AccumulatedTaxDepr.Cents >= asset.CostBasis.Cents {
				asset.Status = "FULLY_DEPRECIATED"
			}
			if err := tx.Save(asset).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return entriesPosted, totalBookCents, totalTaxCents, err
}

// DisposeFixedAsset retires or sells a FixedAsset, clearing Cost Basis (1300) and Accumulated Depreciation (1350),
// recording Proceeds into DepositAccount, and posting realized Gain (4290) or Loss (5990).
func DisposeFixedAsset(database *gorm.DB, assetID uint, disposalDate time.Time, proceeds models.Money, depositAccountID uint) (*models.FixedAsset, error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if IsDateInClosedPeriod(disposalDate) {
		return nil, fmt.Errorf("CLOSED_PERIOD: cannot dispose fixed asset in a closed accounting period")
	}

	sys := LoadSystemAccountIDs(database)
	var asset models.FixedAsset
	err := database.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&asset, assetID).Error; err != nil {
			return fmt.Errorf("fixed asset not found")
		}
		if asset.Status == "DISPOSED" {
			return fmt.Errorf("fixed asset is already disposed")
		}
		if depositAccountID == 0 {
			depositAccountID = sys.CheckingID
		}

		cost := asset.CostBasis.Cents
		accum := asset.AccumulatedBookDepr.Cents
		proc := proceeds.Abs().Cents
		nbv := cost - accum
		gainOrLoss := proc - nbv

		var lines []models.JournalLine
		if proc > 0 && depositAccountID > 0 {
			lines = append(lines, models.JournalLine{
				LineOrder:      len(lines),
				ChartAccountID: depositAccountID,
				Debit:          models.Money{Cents: proc},
				Description:    fmt.Sprintf("Disposal Proceeds — %s (%s)", asset.Name, asset.AssetCode),
			})
		}
		if accum > 0 {
			lines = append(lines, models.JournalLine{
				LineOrder:      len(lines),
				ChartAccountID: asset.AccumDeprAccountID,
				Debit:          models.Money{Cents: accum},
				Description:    fmt.Sprintf("Clear Accum. Depreciation — %s", asset.Name),
			})
		}
		lines = append(lines, models.JournalLine{
			LineOrder:      len(lines),
			ChartAccountID: asset.AssetAccountID,
			Credit:         models.Money{Cents: cost},
			Description:    fmt.Sprintf("Retire Asset Cost Basis — %s", asset.Name),
		})
		if gainOrLoss > 0 {
			gainAcc := sys.SalesRevenueID
			if acc, ok := sys.ByCode["4290"]; ok {
				gainAcc = acc.ID
			}
			lines = append(lines, models.JournalLine{
				LineOrder:      len(lines),
				ChartAccountID: gainAcc,
				Credit:         models.Money{Cents: gainOrLoss},
				Description:    fmt.Sprintf("Gain on Asset Disposal — %s", asset.Name),
			})
		} else if gainOrLoss < 0 {
			lossAcc := sys.LossOnDisposalID
			if lossAcc == 0 {
				lossAcc = sys.UncategorizedExpenseID
			}
			lines = append(lines, models.JournalLine{
				LineOrder:      len(lines),
				ChartAccountID: lossAcc,
				Debit:          models.Money{Cents: -gainOrLoss},
				Description:    fmt.Sprintf("Loss on Asset Disposal — %s", asset.Name),
			})
		}

		aid := asset.ID
		dd := disposalDate
		je := models.JournalEntry{
			EntryNumber: fmt.Sprintf("JE-DISP-%d", asset.ID),
			EntryDate:   dd,
			CashDate:    &dd,
			Memo:        fmt.Sprintf("Asset Disposal — %s (%s)", asset.Name, asset.AssetCode),
			SourceType:  "ASSET_DISPOSAL",
			SourceID:    &aid,
			BasisScope:  "ACCRUAL_ONLY",
			IsAdjusting: true,
			Status:      "POSTED",
			Lines:       lines,
		}
		if err := tx.Create(&je).Error; err != nil {
			return err
		}

		asset.Status = "DISPOSED"
		asset.DisposalDate = &dd
		asset.DisposalProceeds = models.Money{Cents: proc}
		asset.DisposalDepositAccountID = &depositAccountID
		asset.DisposalJournalEntryID = &je.ID
		return tx.Save(&asset).Error
	})
	if err != nil {
		return nil, err
	}
	return &asset, nil
}

// ReverseDepreciationEntry reverses a POSTED FixedAssetDepreciationEntry inside an open period.
func ReverseDepreciationEntry(database *gorm.DB, entryID uint) (*models.FixedAssetDepreciationEntry, error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	var entry models.FixedAssetDepreciationEntry
	err := database.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&entry, entryID).Error; err != nil {
			return fmt.Errorf("NOT_FOUND: depreciation entry not found")
		}
		if entry.Status != "POSTED" {
			return fmt.Errorf("CONFLICT: depreciation entry is not POSTED")
		}
		if IsDateInClosedPeriod(entry.PeriodEndDate) {
			return fmt.Errorf("CLOSED_PERIOD: cannot reverse depreciation in a closed accounting period")
		}

		var asset models.FixedAsset
		if err := tx.First(&asset, entry.FixedAssetID).Error; err != nil {
			return fmt.Errorf("NOT_FOUND: fixed asset not found")
		}

		entry.Status = "REVERSED"
		if err := tx.Save(&entry).Error; err != nil {
			return err
		}

		newBook := asset.AccumulatedBookDepr.Cents - entry.BookAmount.Cents
		if newBook < 0 {
			newBook = 0
		}
		newTax := asset.AccumulatedTaxDepr.Cents - entry.TaxAmount.Cents
		if newTax < 0 {
			newTax = 0
		}
		asset.AccumulatedBookDepr = models.NewMoneyFromCents(newBook)
		asset.AccumulatedTaxDepr = models.NewMoneyFromCents(newTax)
		if asset.Status == "FULLY_DEPRECIATED" {
			asset.Status = "ACTIVE"
		}
		if err := tx.Save(&asset).Error; err != nil {
			return err
		}

		if entry.JournalEntryID != nil && *entry.JournalEntryID > 0 {
			if err := tx.Model(&models.JournalEntry{}).Where("id = ?", *entry.JournalEntryID).Update("status", "VOIDED").Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &entry, nil
}
