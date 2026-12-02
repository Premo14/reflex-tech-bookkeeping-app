package utils

import (
	"fmt"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"gorm.io/gorm"
)

func monthEndUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month()+1, 0, 12, 0, 0, 0, time.UTC)
}

func monthStartUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// GenerateAccrualPeriodLines breaks an AccrualSchedule into balanced monthly AccrualPeriodLine slices
// summing to the exact integer-cent TotalAmount.
func GenerateAccrualPeriodLines(startDate, endDate time.Time, totalCents int64, method string) []models.AccrualPeriodLine {
	if totalCents <= 0 {
		return nil
	}
	sDay := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, time.UTC)
	eDay := time.Date(endDate.Year(), endDate.Month(), endDate.Day(), 0, 0, 0, 0, time.UTC)
	if eDay.Before(sDay) {
		eDay = sDay
	}

	type bucket struct {
		periodEnd time.Time
		days      int64
	}
	var buckets []bucket
	cur := monthStartUTC(sDay)
	lastMonth := monthStartUTC(eDay)
	for !cur.After(lastMonth) {
		mStart := cur
		mEndDay := time.Date(cur.Year(), cur.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		activeStart := mStart
		if sDay.After(activeStart) {
			activeStart = sDay
		}
		activeEnd := mEndDay
		if eDay.Before(activeEnd) {
			activeEnd = eDay
		}
		days := int64(activeEnd.Sub(activeStart)/(24*time.Hour)) + 1
		if days < 1 {
			days = 1
		}
		buckets = append(buckets, bucket{
			periodEnd: monthEndUTC(cur),
			days:      days,
		})
		cur = cur.AddDate(0, 1, 0)
	}
	if len(buckets) == 0 {
		return nil
	}

	weights := make([]int64, len(buckets))
	useDaily := strings.EqualFold(strings.TrimSpace(method), "DAILY_PRO_RATA")
	for i, b := range buckets {
		if useDaily {
			weights[i] = b.days
		} else {
			weights[i] = 1
		}
	}
	shares := models.AllocateCentsProportionally(totalCents, weights)

	lines := make([]models.AccrualPeriodLine, 0, len(buckets))
	for i, b := range buckets {
		lines = append(lines, models.AccrualPeriodLine{
			PeriodIndex:   i + 1,
			PeriodEndDate: b.periodEnd,
			Amount:        models.Money{Cents: shares[i]},
			Status:        "PENDING",
		})
	}
	return lines
}

// PostDueAccrualPeriods posts all PENDING accrual schedule period lines whose PeriodEndDate <= throughDate,
// and executes any due Auto-Reversing Journal Entries whose AutoReverseDate <= throughDate.
func PostDueAccrualPeriods(database *gorm.DB, throughDate time.Time) (postedPeriods int, reversedEntries int, totalPostedCents int64, err error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return 0, 0, 0, fmt.Errorf("database not initialized")
	}

	endCutoff := time.Date(throughDate.Year(), throughDate.Month(), throughDate.Day(), 23, 59, 59, 0, time.UTC)

	err = database.Transaction(func(tx *gorm.DB) error {
		var schedules []models.AccrualSchedule
		if findErr := tx.Preload("BalanceAccount").Preload("RecognitionAccount").
			Preload("PeriodLines", func(db *gorm.DB) *gorm.DB {
				return db.Order("period_index ASC")
			}).
			Where("status = 'ACTIVE'").Find(&schedules).Error; findErr != nil {
			return findErr
		}

		for i := range schedules {
			sched := &schedules[i]
			var recognizedDelta int64
			for j := range sched.PeriodLines {
				line := &sched.PeriodLines[j]
				if line.Status != "PENDING" || line.PeriodEndDate.After(endCutoff) {
					continue
				}
				if IsDateInClosedPeriod(line.PeriodEndDate) {
					continue
				}
				amt := line.Amount.Abs().Cents
				if amt == 0 {
					line.Status = "SKIPPED"
					if err := tx.Save(line).Error; err != nil {
						return err
					}
					continue
				}

				var jeLines []models.JournalLine
				if sched.ScheduleType == "DEFERRED_REVENUE" {
					jeLines = []models.JournalLine{
						{
							LineOrder:      0,
							ChartAccountID: sched.BalanceAccountID,
							Debit:          models.Money{Cents: amt},
							Description:    fmt.Sprintf("Recognize Deferred Revenue — %s (Period %d)", sched.Name, line.PeriodIndex),
						},
						{
							LineOrder:      1,
							ChartAccountID: sched.RecognitionAccountID,
							Credit:         models.Money{Cents: amt},
							Description:    fmt.Sprintf("Accrual Revenue Recognition — %s", sched.Name),
						},
					}
				} else {
					jeLines = []models.JournalLine{
						{
							LineOrder:      0,
							ChartAccountID: sched.RecognitionAccountID,
							Debit:          models.Money{Cents: amt},
							Description:    fmt.Sprintf("Prepaid Amortization Expense — %s (Period %d)", sched.Name, line.PeriodIndex),
						},
						{
							LineOrder:      1,
							ChartAccountID: sched.BalanceAccountID,
							Credit:         models.Money{Cents: amt},
							Description:    fmt.Sprintf("Amortize Prepaid Asset — %s", sched.Name),
						},
					}
				}

				sid := line.ID
				pDate := line.PeriodEndDate
				je := models.JournalEntry{
					EntryNumber: fmt.Sprintf("JE-ACC-%d-%d", sched.ID, line.PeriodIndex),
					EntryDate:   pDate,
					Memo:        fmt.Sprintf("%s (%s) — Period %d/%d", sched.Name, sched.ScheduleNumber, line.PeriodIndex, len(sched.PeriodLines)),
					SourceType:  "ACCRUAL_SCHEDULE",
					SourceID:    &sid,
					BasisScope:  "ACCRUAL_ONLY",
					IsAdjusting: true,
					Status:      "POSTED",
					Lines:       jeLines,
				}
				if err := tx.Create(&je).Error; err != nil {
					return err
				}

				now := time.Now().UTC()
				line.Status = "POSTED"
				line.JournalEntryID = &je.ID
				line.PostedAt = &now
				if err := tx.Save(line).Error; err != nil {
					return err
				}

				recognizedDelta += amt
				postedPeriods++
				totalPostedCents += amt
			}

			if recognizedDelta > 0 {
				sched.RecognizedAmount = models.Money{Cents: sched.RecognizedAmount.Cents + recognizedDelta}
				rem := sched.TotalAmount.Cents - sched.RecognizedAmount.Cents
				if rem < 0 {
					rem = 0
				}
				sched.RemainingAmount = models.Money{Cents: rem}
				if rem == 0 {
					sched.Status = "COMPLETED"
				}
				if err := tx.Save(sched).Error; err != nil {
					return err
				}
			}
		}

		// Execute due Auto-Reversing Journal Entries
		var pendingReversals []models.JournalEntry
		if findErr := tx.Preload("Lines").
			Where("auto_reverse_date IS NOT NULL AND auto_reverse_date <= ? AND status = 'POSTED'", endCutoff).
			Where("id NOT IN (SELECT reversed_entry_id FROM journal_entries WHERE reversed_entry_id IS NOT NULL)").
			Find(&pendingReversals).Error; findErr == nil {
			for _, orig := range pendingReversals {
				if orig.AutoReverseDate == nil || IsDateInClosedPeriod(*orig.AutoReverseDate) || len(orig.Lines) < 2 {
					continue
				}
				revLines := make([]models.JournalLine, 0, len(orig.Lines))
				for i, l := range orig.Lines {
					revLines = append(revLines, models.JournalLine{
						LineOrder:         i,
						ChartAccountID:    l.ChartAccountID,
						Debit:             l.Credit,
						Credit:            l.Debit,
						Description:       fmt.Sprintf("Auto-Reversal of %s — %s", orig.EntryNumber, l.Description),
						VendorOrClient:    l.VendorOrClient,
						DepartmentOrClass: l.DepartmentOrClass,
					})
				}
				origID := orig.ID
				revDate := *orig.AutoReverseDate
				var cashPtr *time.Time
				if orig.BasisScope != "ACCRUAL_ONLY" {
					cd := revDate
					cashPtr = &cd
				}
				revJE := models.JournalEntry{
					EntryNumber:     fmt.Sprintf("JE-AREV-%d", orig.ID),
					EntryDate:       revDate,
					CashDate:        cashPtr,
					Memo:            fmt.Sprintf("Auto-Reversal of %s: %s", orig.EntryNumber, orig.Memo),
					SourceType:      "AUTO_REVERSE",
					SourceID:        &origID,
					ReversedEntryID: &origID,
					BasisScope:      orig.BasisScope,
					IsAdjusting:     true,
					Status:          "POSTED",
					Lines:           revLines,
				}
				if err := tx.Create(&revJE).Error; err != nil {
					return err
				}
				reversedEntries++
			}
		}
		return nil
	})
	return postedPeriods, reversedEntries, totalPostedCents, err
}

// ReverseAccrualPeriodLine reverses a POSTED AccrualPeriodLine inside an open accounting period.
func ReverseAccrualPeriodLine(database *gorm.DB, lineID uint) (*models.AccrualPeriodLine, error) {
	if database == nil {
		database = db.DB
	}
	if database == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	var line models.AccrualPeriodLine
	err := database.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&line, lineID).Error; err != nil {
			return fmt.Errorf("NOT_FOUND: accrual period line not found")
		}
		if line.Status != "POSTED" {
			return fmt.Errorf("CONFLICT: accrual period line is not POSTED")
		}
		if IsDateInClosedPeriod(line.PeriodEndDate) {
			return fmt.Errorf("CLOSED_PERIOD: cannot reverse accrual entry in a closed accounting period")
		}

		var sched models.AccrualSchedule
		if err := tx.First(&sched, line.ScheduleID).Error; err != nil {
			return fmt.Errorf("NOT_FOUND: accrual schedule not found")
		}

		if line.JournalEntryID != nil && *line.JournalEntryID > 0 {
			if err := tx.Model(&models.JournalEntry{}).Where("id = ?", *line.JournalEntryID).Update("status", "VOIDED").Error; err != nil {
				return err
			}
		}

		newRec := sched.RecognizedAmount.Cents - line.Amount.Abs().Cents
		if newRec < 0 {
			newRec = 0
		}
		sched.RecognizedAmount = models.NewMoneyFromCents(newRec)
		rem := sched.TotalAmount.Cents - newRec
		if rem < 0 {
			rem = 0
		}
		sched.RemainingAmount = models.NewMoneyFromCents(rem)
		sched.Status = "ACTIVE"
		if err := tx.Save(&sched).Error; err != nil {
			return err
		}

		line.Status = "PENDING"
		line.PostedAt = nil
		line.JournalEntryID = nil
		return tx.Save(&line).Error
	})
	if err != nil {
		return nil, err
	}
	return &line, nil
}
