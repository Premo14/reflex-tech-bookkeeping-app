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

// GetAccrualSchedules returns Prepaid Expense and Deferred Revenue schedules plus a waterfall summary.
func GetAccrualSchedules(c fiber.Ctx) error {
	var schedules []models.AccrualSchedule
	q := db.DB.Preload("BalanceAccount").Preload("RecognitionAccount").
		Preload("PeriodLines", func(db *gorm.DB) *gorm.DB {
			return db.Order("period_index ASC")
		}).
		Order("start_date DESC, id DESC")
	if st := strings.TrimSpace(c.Query("type")); st != "" {
		q = q.Where("schedule_type = ?", strings.ToUpper(st))
	}
	if err := q.Find(&schedules).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	var prepaidRemainingCents, prepaidRecognizedCents int64
	var deferredRemainingCents, deferredRecognizedCents int64
	for _, s := range schedules {
		if s.ScheduleType == "DEFERRED_REVENUE" {
			deferredRemainingCents += s.RemainingAmount.Cents
			deferredRecognizedCents += s.RecognizedAmount.Cents
		} else {
			prepaidRemainingCents += s.RemainingAmount.Cents
			prepaidRecognizedCents += s.RecognizedAmount.Cents
		}
	}

	return c.JSON(fiber.Map{
		"schedules": schedules,
		"waterfall": fiber.Map{
			"prepaidRemaining":   models.Money{Cents: prepaidRemainingCents},
			"prepaidRecognized":  models.Money{Cents: prepaidRecognizedCents},
			"deferredRemaining":  models.Money{Cents: deferredRemainingCents},
			"deferredRecognized": models.Money{Cents: deferredRecognizedCents},
		},
	})
}

// CreateAccrualSchedule creates a Prepaid Expense (1400) or Deferred Revenue (2200) amortization schedule
// with precomputed monthly PeriodLines, optionally reclassifying a linked Expense or Invoice into the deferral account.
func CreateAccrualSchedule(c fiber.Ctx) error {
	var req struct {
		ScheduleNumber       string       `json:"scheduleNumber"`
		ScheduleType         string       `json:"scheduleType"` // PREPAID_EXPENSE | DEFERRED_REVENUE
		Name                 string       `json:"name"`
		SourceType           string       `json:"sourceType"`
		SourceID             *uint        `json:"sourceId"`
		TotalAmount          models.Money `json:"totalAmount"`
		StartDate            string       `json:"startDate"`
		EndDate              string       `json:"endDate"`
		Method               string       `json:"method"` // STRAIGHT_LINE_MONTHLY | DAILY_PRO_RATA
		BalanceAccountID     uint         `json:"balanceAccountId"`
		RecognitionAccountID uint         `json:"recognitionAccountId"`
		ReclassifySource     bool         `json:"reclassifySource"`
		Notes                string       `json:"notes"`
	}
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	stype := strings.ToUpper(strings.TrimSpace(req.ScheduleType))
	if stype != "PREPAID_EXPENSE" && stype != "DEFERRED_REVENUE" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "scheduleType must be PREPAID_EXPENSE or DEFERRED_REVENUE"})
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || req.TotalAmount.Cents <= 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "name and positive totalAmount are required"})
	}
	startDate, err := parseDateFlexible(req.StartDate)
	if err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Valid startDate is required"})
	}
	endDate, err := parseDateFlexible(req.EndDate)
	if err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Valid endDate is required"})
	}
	if endDate.Before(startDate) {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "endDate cannot precede startDate"})
	}
	if utils.IsDateInClosedPeriod(startDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot create accrual schedule starting in a closed accounting period"})
	}

	sys := utils.LoadSystemAccountIDs(db.DB)
	balAccID := req.BalanceAccountID
	if balAccID == 0 {
		if stype == "DEFERRED_REVENUE" {
			balAccID = sys.DeferredRevenueID
		} else if acc, ok := sys.ByCode["1400"]; ok {
			balAccID = acc.ID
		}
	}
	recAccID := req.RecognitionAccountID
	if recAccID == 0 {
		if stype == "DEFERRED_REVENUE" {
			recAccID = sys.SalesRevenueID
		} else if acc, ok := sys.ByCode["5080"]; ok {
			recAccID = acc.ID
		}
	}
	if balAccID == 0 || recAccID == 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "balanceAccountId and recognitionAccountId are required"})
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method != "DAILY_PRO_RATA" {
		method = "STRAIGHT_LINE_MONTHLY"
	}
	schedNum := strings.TrimSpace(req.ScheduleNumber)
	if schedNum == "" {
		var count int64
		db.DB.Model(&models.AccrualSchedule{}).Count(&count)
		schedNum = fmt.Sprintf("ACC-%04d", count+1)
	}
	srcType := strings.ToUpper(strings.TrimSpace(req.SourceType))
	if srcType == "" {
		srcType = "MANUAL"
	}

	lines := utils.GenerateAccrualPeriodLines(startDate, endDate, req.TotalAmount.Abs().Cents, method)
	var created models.AccrualSchedule
	err = db.DB.Transaction(func(tx *gorm.DB) error {
		created = models.AccrualSchedule{
			ScheduleNumber:       schedNum,
			ScheduleType:         stype,
			Name:                 req.Name,
			SourceType:           srcType,
			SourceID:             req.SourceID,
			TotalAmount:          req.TotalAmount.Abs(),
			RecognizedAmount:     models.Money{Cents: 0},
			RemainingAmount:      req.TotalAmount.Abs(),
			StartDate:            startDate,
			EndDate:              endDate,
			Method:               method,
			BalanceAccountID:     balAccID,
			RecognitionAccountID: recAccID,
			Status:               "ACTIVE",
			Notes:                strings.TrimSpace(req.Notes),
			PeriodLines:          lines,
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}

		if req.ReclassifySource && req.SourceID != nil && *req.SourceID > 0 {
			amt := req.TotalAmount.Abs()
			var reclassLines []models.JournalLine
			if stype == "PREPAID_EXPENSE" {
				reclassLines = []models.JournalLine{
					{
						LineOrder:      0,
						ChartAccountID: balAccID,
						Debit:          amt,
						Description:    fmt.Sprintf("Capitalize Prepaid Expense — %s", req.Name),
					},
					{
						LineOrder:      1,
						ChartAccountID: recAccID,
						Credit:         amt,
						Description:    fmt.Sprintf("Reclassify Upfront Expense to Prepaid — %s", req.Name),
					},
				}
			} else {
				reclassLines = []models.JournalLine{
					{
						LineOrder:      0,
						ChartAccountID: recAccID,
						Debit:          amt,
						Description:    fmt.Sprintf("Defer Unearned Revenue — %s", req.Name),
					},
					{
						LineOrder:      1,
						ChartAccountID: balAccID,
						Credit:         amt,
						Description:    fmt.Sprintf("Transfer to Deferred Revenue — %s", req.Name),
					},
				}
			}
			sid := created.ID
			je := models.JournalEntry{
				EntryNumber: fmt.Sprintf("JE-ACCRC-%d", created.ID),
				EntryDate:   startDate,
				Memo:        fmt.Sprintf("Initial Deferral Reclassification — %s (%s)", req.Name, schedNum),
				SourceType:  "ACCRUAL_SCHEDULE",
				SourceID:    &sid,
				BasisScope:  "ACCRUAL_ONLY",
				IsAdjusting: true,
				Status:      "POSTED",
				Lines:       reclassLines,
			}
			if err := tx.Create(&je).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("BalanceAccount").Preload("RecognitionAccount").
		Preload("PeriodLines", func(db *gorm.DB) *gorm.DB { return db.Order("period_index ASC") }).
		First(&created, created.ID)
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.Status(http.StatusCreated).JSON(fiber.Map{"schedule": created})
}

// PostDueAccruals posts all pending accrual recognition periods & due auto-reversing JEs up through throughDate.
func PostDueAccruals(c fiber.Ctx) error {
	throughStr := strings.TrimSpace(c.Query("throughDate"))
	var req struct {
		ThroughDate string `json:"throughDate"`
	}
	_ = c.Bind().Body(&req)
	if throughStr == "" {
		throughStr = strings.TrimSpace(req.ThroughDate)
	}
	throughDate := time.Now().UTC()
	if throughStr != "" {
		parsed, err := parseDateFlexible(throughStr)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid throughDate format"})
		}
		throughDate = parsed
	}
	if utils.IsDateInClosedPeriod(throughDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot post accrual recognition inside a closed accounting period"})
	}

	posted, reversed, cents, err := utils.PostDueAccrualPeriods(db.DB, throughDate)
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	return c.JSON(fiber.Map{
		"status":          "success",
		"throughDate":     throughDate.Format("2006-01-02"),
		"postedPeriods":   posted,
		"reversedEntries": reversed,
		"totalPosted":     models.Money{Cents: cents},
	})
}

// CancelAccrualSchedule cancels remaining unposted periods on a schedule.
func CancelAccrualSchedule(c fiber.Ctx) error {
	id := c.Params("id")
	var sched models.AccrualSchedule
	if err := db.DB.First(&sched, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Schedule not found"})
	}
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.AccrualPeriodLine{}).
			Where("schedule_id = ? AND status = 'PENDING'", sched.ID).
			Update("status", "SKIPPED").Error; err != nil {
			return err
		}
		sched.Status = "CANCELLED"
		return tx.Save(&sched).Error
	})
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"schedule": sched})
}

// ReverseAccrualLineHandler reverses a POSTED AccrualPeriodLine inside an open accounting period.
func ReverseAccrualLineHandler(c fiber.Ctx) error {
	idStr := c.Params("lineId")
	var existing models.AccrualPeriodLine
	if err := db.DB.First(&existing, idStr).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Accrual period line not found"})
	}
	line, rErr := utils.ReverseAccrualPeriodLine(db.DB, existing.ID)
	if rErr != nil {
		status := http.StatusBadRequest
		if strings.Contains(rErr.Error(), "CLOSED_PERIOD") {
			status = http.StatusForbidden
		} else if strings.Contains(rErr.Error(), "CONFLICT") {
			status = http.StatusConflict
		} else if strings.Contains(rErr.Error(), "NOT_FOUND") {
			status = http.StatusNotFound
		}
		return c.Status(status).JSON(fiber.Map{"error": rErr.Error()})
	}
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "line": line})
}
