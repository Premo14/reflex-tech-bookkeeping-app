package controllers

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

type recurringInvoiceTemplateSpec struct {
	CustomerID        *uint                    `json:"customerId,omitempty"`
	ClientName        string                   `json:"clientName"`
	ClientEmail       string                   `json:"clientEmail,omitempty"`
	ClientAddress     string                   `json:"clientAddress,omitempty"`
	DueDays           int                      `json:"dueDays,omitempty"`
	PaymentTerms      string                   `json:"paymentTerms,omitempty"`
	TaxRate           float64                  `json:"taxRate,omitempty"`
	CategoryAccountID *uint                    `json:"categoryAccountId,omitempty"`
	Notes             string                   `json:"notes,omitempty"`
	Items             []InvoiceLineItemInput   `json:"items,omitempty"`
	LineItems         []InvoiceLineItemInput   `json:"lineItems,omitempty"`
}

type recurringBillTemplateSpec struct {
	VendorID       *uint                  `json:"vendorId,omitempty"`
	Vendor         string                 `json:"vendor"`
	Description    string                 `json:"description,omitempty"`
	Amount         models.Money           `json:"amount"`
	TaxAmount      models.Money           `json:"taxAmount,omitempty"`
	DueDays        int                    `json:"dueDays,omitempty"`
	Tender         string                 `json:"tender,omitempty"`
	ChartAccountID *uint                  `json:"chartAccountId,omitempty"`
	Notes          string                 `json:"notes,omitempty"`
	LineItems      []ExpenseLineItemInput `json:"lineItems,omitempty"`
}

type recurringJournalTemplateLineSpec struct {
	ChartAccountID    uint         `json:"chartAccountId"`
	Debit             models.Money `json:"debit"`
	Credit            models.Money `json:"credit"`
	Description       string       `json:"description,omitempty"`
	VendorOrClient    string       `json:"vendorOrClient,omitempty"`
	DepartmentOrClass string       `json:"departmentOrClass,omitempty"`
}

type recurringJournalTemplateSpec struct {
	Memo        string                             `json:"memo"`
	BasisScope  string                             `json:"basisScope,omitempty"`
	IsAdjusting bool                               `json:"isAdjusting,omitempty"`
	Lines       []recurringJournalTemplateLineSpec `json:"lines"`
}

func normalizeRecurringFrequency(raw string) (string, bool) {
	f := strings.ToUpper(strings.TrimSpace(raw))
	switch f {
	case "WEEKLY", "BIWEEKLY", "MONTHLY", "QUARTERLY", "ANNUALLY":
		return f, true
	default:
		return "", false
	}
}

func validateRecurringTemplateSpec(entityType, rawJSON string) error {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" {
		return fmt.Errorf("templateJson is required")
	}
	var generic map[string]interface{}
	if err := json.Unmarshal([]byte(trimmed), &generic); err != nil {
		return fmt.Errorf("templateJson must be valid JSON")
	}

	switch entityType {
	case "INVOICE":
		var spec recurringInvoiceTemplateSpec
		if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
			return fmt.Errorf("invalid invoice templateJson")
		}
		if strings.TrimSpace(spec.ClientName) == "" {
			return fmt.Errorf("invoice template requires clientName")
		}
		if len(spec.Items) == 0 && len(spec.LineItems) == 0 {
			return fmt.Errorf("invoice template requires at least one line item")
		}
	case "BILL":
		var spec recurringBillTemplateSpec
		if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
			return fmt.Errorf("invalid bill templateJson")
		}
		if strings.TrimSpace(spec.Vendor) == "" {
			return fmt.Errorf("bill template requires vendor")
		}
		if spec.Amount.Cents <= 0 {
			return fmt.Errorf("bill template requires positive amount")
		}
	case "JOURNAL_ENTRY":
		var spec recurringJournalTemplateSpec
		if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
			return fmt.Errorf("invalid journal entry templateJson")
		}
		if len(spec.Lines) < 2 {
			return fmt.Errorf("journal entry template requires at least 2 lines")
		}
		var drSum, crSum int64
		for i, l := range spec.Lines {
			if l.ChartAccountID == 0 {
				return fmt.Errorf("journal line %d missing chartAccountId", i+1)
			}
			dr := l.Debit.Abs().Cents
			cr := l.Credit.Abs().Cents
			if dr > 0 && cr > 0 {
				return fmt.Errorf("journal line %d cannot have both debit and credit", i+1)
			}
			drSum += dr
			crSum += cr
		}
		if drSum <= 0 || drSum != crSum {
			return fmt.Errorf("journal entry template debits (%d) must equal credits (%d) and be non-zero", drSum, crSum)
		}
	default:
		return fmt.Errorf("entityType must be INVOICE, BILL, or JOURNAL_ENTRY")
	}
	return nil
}

func advanceRecurrenceDate(d time.Time, freq string, interval int) time.Time {
	if interval < 1 {
		interval = 1
	}
	u := time.Date(d.UTC().Year(), d.UTC().Month(), d.UTC().Day(), 0, 0, 0, 0, time.UTC)
	switch strings.ToUpper(strings.TrimSpace(freq)) {
	case "WEEKLY":
		return u.AddDate(0, 0, 7*interval)
	case "BIWEEKLY":
		return u.AddDate(0, 0, 14*interval)
	case "MONTHLY":
		return u.AddDate(0, interval, 0)
	case "QUARTERLY":
		return u.AddDate(0, 3*interval, 0)
	case "ANNUALLY":
		return u.AddDate(interval, 0, 0)
	default:
		return u.AddDate(0, interval, 0)
	}
}

// GetRecurringTemplates lists all recurring schedules ordered by nextRunDate ASC.
func GetRecurringTemplates(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var templates []models.RecurringTemplate
	if err := db.DB.Order("active DESC, next_run_date ASC, id ASC").Find(&templates).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to list recurring templates"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":    "success",
		"templates": templates,
	})
}

// CreateRecurringTemplate creates a new recurring schedule for an Invoice, AP Bill, or Journal Entry.
func CreateRecurringTemplate(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var input struct {
		Name          string  `json:"name"`
		EntityType    string  `json:"entityType"`
		Frequency     string  `json:"frequency"`
		IntervalCount int     `json:"intervalCount"`
		StartDate     string  `json:"startDate"`
		EndDate       *string `json:"endDate"`
		NextRunDate   *string `json:"nextRunDate"`
		AutoPost      bool    `json:"autoPost"`
		TemplateJSON  string  `json:"templateJson"`
		Active        *bool   `json:"active"`
	}
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid recurring template payload"})
	}

	name := strings.TrimSpace(input.Name)
	entityType := strings.ToUpper(strings.TrimSpace(input.EntityType))
	freq, freqOK := normalizeRecurringFrequency(input.Frequency)
	if name == "" || !freqOK {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name and valid frequency are required"})
	}
	interval := input.IntervalCount
	if interval < 1 {
		interval = 1
	}

	if err := validateRecurringTemplateSpec(entityType, input.TemplateJSON); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	startDate := time.Now().UTC().Truncate(24 * time.Hour)
	if strings.TrimSpace(input.StartDate) != "" {
		t, err := parseDateFlexible(input.StartDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid startDate format"})
		}
		startDate = time.Date(t.UTC().Year(), t.UTC().Month(), t.UTC().Day(), 0, 0, 0, 0, time.UTC)
	}
	nextRunDate := startDate
	if input.NextRunDate != nil && strings.TrimSpace(*input.NextRunDate) != "" {
		t, err := parseDateFlexible(*input.NextRunDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid nextRunDate format"})
		}
		nextRunDate = time.Date(t.UTC().Year(), t.UTC().Month(), t.UTC().Day(), 0, 0, 0, 0, time.UTC)
	}
	var endDatePtr *time.Time
	if input.EndDate != nil && strings.TrimSpace(*input.EndDate) != "" {
		t, err := parseDateFlexible(*input.EndDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid endDate format"})
		}
		u := time.Date(t.UTC().Year(), t.UTC().Month(), t.UTC().Day(), 23, 59, 59, 0, time.UTC)
		endDatePtr = &u
	}

	active := true
	if input.Active != nil {
		active = *input.Active
	}

	tmpl := models.RecurringTemplate{
		Name:          name,
		EntityType:    entityType,
		Frequency:     freq,
		IntervalCount: interval,
		StartDate:     startDate,
		EndDate:       endDatePtr,
		NextRunDate:   nextRunDate,
		AutoPost:      input.AutoPost,
		TemplateJSON:  strings.TrimSpace(input.TemplateJSON),
		Active:        active,
	}
	if err := db.DB.Create(&tmpl).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create recurring template"})
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"status":   "success",
		"template": tmpl,
	})
}

// UpdateRecurringTemplate partially updates a recurring schedule.
func UpdateRecurringTemplate(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var tmpl models.RecurringTemplate
	if err := db.DB.First(&tmpl, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Recurring template not found"})
	}

	var input struct {
		Name          *string `json:"name"`
		Frequency     *string `json:"frequency"`
		IntervalCount *int    `json:"intervalCount"`
		EndDate       *string `json:"endDate"`
		NextRunDate   *string `json:"nextRunDate"`
		AutoPost      *bool   `json:"autoPost"`
		Active        *bool   `json:"active"`
		TemplateJSON  *string `json:"templateJson"`
	}
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid update payload"})
	}
	var raw map[string]interface{}
	_ = json.Unmarshal(c.Body(), &raw)

	if input.Name != nil {
		trimmed := strings.TrimSpace(*input.Name)
		if trimmed == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name cannot be empty"})
		}
		tmpl.Name = trimmed
	}
	if input.Frequency != nil {
		freq, ok := normalizeRecurringFrequency(*input.Frequency)
		if !ok {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid frequency"})
		}
		tmpl.Frequency = freq
	}
	if input.IntervalCount != nil {
		if *input.IntervalCount < 1 {
			tmpl.IntervalCount = 1
		} else {
			tmpl.IntervalCount = *input.IntervalCount
		}
	}
	if _, hasEnd := raw["endDate"]; hasEnd {
		if input.EndDate == nil || strings.TrimSpace(*input.EndDate) == "" {
			tmpl.EndDate = nil
		} else if t, err := parseDateFlexible(*input.EndDate); err == nil {
			u := time.Date(t.UTC().Year(), t.UTC().Month(), t.UTC().Day(), 23, 59, 59, 0, time.UTC)
			tmpl.EndDate = &u
		} else {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid endDate"})
		}
	}
	if input.NextRunDate != nil && strings.TrimSpace(*input.NextRunDate) != "" {
		t, err := parseDateFlexible(*input.NextRunDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid nextRunDate"})
		}
		tmpl.NextRunDate = time.Date(t.UTC().Year(), t.UTC().Month(), t.UTC().Day(), 0, 0, 0, 0, time.UTC)
	}
	if input.AutoPost != nil {
		tmpl.AutoPost = *input.AutoPost
	}
	if input.Active != nil {
		tmpl.Active = *input.Active
	}
	if input.TemplateJSON != nil {
		if err := validateRecurringTemplateSpec(tmpl.EntityType, *input.TemplateJSON); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		tmpl.TemplateJSON = strings.TrimSpace(*input.TemplateJSON)
	}

	if err := db.DB.Save(&tmpl).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update recurring template"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":   "success",
		"template": tmpl,
	})
}

// DeleteRecurringTemplate removes a recurring template.
func DeleteRecurringTemplate(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var tmpl models.RecurringTemplate
	if err := db.DB.First(&tmpl, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Recurring template not found"})
	}
	if err := db.DB.Delete(&tmpl).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete recurring template"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "success"})
}

// RunDueRecurringTemplatesHandler runs all active due templates as of asOfDate (default today UTC).
func RunDueRecurringTemplatesHandler(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var req struct {
		AsOfDate string `json:"asOfDate"`
	}
	_ = c.Bind().JSON(&req)

	asOf := time.Now().UTC()
	if strings.TrimSpace(req.AsOfDate) != "" {
		t, err := parseDateFlexible(req.AsOfDate)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid asOfDate format"})
		}
		asOf = t.UTC()
	}

	generated, skippedClosed, err := RunDueRecurringTemplates(db.DB, asOf)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":        "success",
		"generated":     generated,
		"skippedClosed": skippedClosed,
	})
}

// RunDueRecurringTemplates generates all due Invoices, Bills, and Journal Entries up to asOf.
func RunDueRecurringTemplates(database *gorm.DB, asOf time.Time) (int, int, error) {
	if database == nil || !database.Migrator().HasTable(&models.RecurringTemplate{}) {
		return 0, 0, nil
	}
	asOfDayEnd := time.Date(asOf.UTC().Year(), asOf.UTC().Month(), asOf.UTC().Day(), 23, 59, 59, 0, time.UTC)

	var templates []models.RecurringTemplate
	if err := database.Where("active = ? AND next_run_date <= ?", true, asOfDayEnd).
		Order("next_run_date ASC, id ASC").
		Find(&templates).Error; err != nil {
		return 0, 0, err
	}

	generated := 0
	skippedClosed := 0
	const maxPerTemplate = 24

	for i := range templates {
		tmpl := templates[i]
		for step := 0; step < maxPerTemplate; step++ {
			runDate := time.Date(tmpl.NextRunDate.UTC().Year(), tmpl.NextRunDate.UTC().Month(), tmpl.NextRunDate.UTC().Day(), 12, 0, 0, 0, time.UTC)
			if runDate.After(asOfDayEnd) {
				break
			}
			if tmpl.EndDate != nil && runDate.After(*tmpl.EndDate) {
				tmpl.Active = false
				_ = database.Save(&tmpl).Error
				break
			}
			if utils.IsDateInClosedPeriod(runDate) {
				skippedClosed++
				break
			}

			if err := database.Transaction(func(tx *gorm.DB) error {
				switch tmpl.EntityType {
				case "INVOICE":
					var spec recurringInvoiceTemplateSpec
					if err := json.Unmarshal([]byte(tmpl.TemplateJSON), &spec); err != nil {
						return err
					}
					rawItems := spec.Items
					if len(rawItems) == 0 {
						rawItems = spec.LineItems
					}
					resolvedLines, subtotal, taxAmount, err := resolveInvoiceLinesAndTotals(tx, normalizeOptionalID(spec.CustomerID), spec.TaxRate, rawItems)
					if err != nil {
						return err
					}
					totalAmount := subtotal.Add(taxAmount)
					itemsJSON, _ := json.Marshal(resolvedLines)

					catID := normalizeOptionalID(spec.CategoryAccountID)
					if catID == nil {
						var revAccount models.ChartAccount
						if err := tx.Where("code = '4010'").First(&revAccount).Error; err == nil {
							catID = &revAccount.ID
						}
					}
					invNum := fmt.Sprintf("INV-REC-%d-%s", tmpl.ID, runDate.Format("20060102"))
					if checkInvoiceNumberUnique(tx, invNum, 0) != nil {
						invNum = fmt.Sprintf("%s-%d", invNum, tmpl.GeneratedCount+1)
					}
					dueDays := spec.DueDays
					if dueDays <= 0 {
						dueDays = 30
					}
					dueDate := calculateDueDate(runDate, spec.PaymentTerms, "")
					if spec.DueDays > 0 && spec.PaymentTerms == "" {
						dueDate = runDate.AddDate(0, 0, dueDays)
					}
					terms := strings.TrimSpace(spec.PaymentTerms)
					if terms == "" {
						terms = fmt.Sprintf("Net %d", dueDays)
					}
					status := "DRAFT"
					if tmpl.AutoPost {
						status = "SENT"
					}

					inv := models.Invoice{
						InvoiceNumber:     invNum,
						CustomerID:        normalizeOptionalID(spec.CustomerID),
						ClientName:        strings.TrimSpace(spec.ClientName),
						ClientEmail:       strings.TrimSpace(spec.ClientEmail),
						ClientAddress:     strings.TrimSpace(spec.ClientAddress),
						IssueDate:         runDate,
						DueDate:           dueDate,
						Items:             string(itemsJSON),
						Subtotal:          subtotal,
						TaxRate:           spec.TaxRate,
						TaxAmount:         taxAmount,
						TotalAmount:       totalAmount,
						AmountPaid:        models.NewMoney(0),
						BalanceDue:        totalAmount,
						Notes:             strings.TrimSpace(spec.Notes),
						PaymentTerms:      terms,
						Status:            status,
						CategoryAccountID: catID,
					}
					if err := tx.Create(&inv).Error; err != nil {
						return err
					}
					for idx := range resolvedLines {
						row := resolvedLines[idx]
						row.InvoiceID = inv.ID
						if row.ChartAccountID == nil {
							row.ChartAccountID = catID
						}
						if err := tx.Create(&row).Error; err != nil {
							return err
						}
					}
					if err := utils.SyncInvoiceJournalEntries(tx, inv.ID); err != nil {
						return err
					}

				case "BILL":
					var spec recurringBillTemplateSpec
					if err := json.Unmarshal([]byte(tmpl.TemplateJSON), &spec); err != nil {
						return err
					}
					var lines []models.ExpenseLineItem
					for idx, li := range spec.LineItems {
						qty := li.Quantity
						if qty <= 0 {
							qty = 1
						}
						desc := strings.TrimSpace(li.Description)
						if desc == "" {
							desc = strings.TrimSpace(spec.Description)
						}
						catID := normalizeOptionalID(li.ChartAccountID)
						if catID == nil {
							catID = normalizeOptionalID(spec.ChartAccountID)
						}
						lines = append(lines, models.ExpenseLineItem{
							LineOrder:      idx,
							Description:    desc,
							RawDescription: desc,
							Quantity:       qty,
							UnitPrice:      li.UnitPrice.Abs(),
							Amount:         li.Amount.Abs(),
							IsTaxExempt:    li.IsTaxExempt,
							IsPersonal:     li.IsPersonal,
							TaxRateID:      li.TaxRateID,
							ChartAccountID: catID,
						})
					}
					dueDays := spec.DueDays
					if dueDays <= 0 {
						dueDays = 30
					}
					dueDate := runDate.AddDate(0, 0, dueDays)
					billNum := fmt.Sprintf("BILL-REC-%d-%s", tmpl.ID, runDate.Format("20060102"))
					var dupCount int64
					tx.Model(&models.Expense{}).Where("bill_number = ?", billNum).Count(&dupCount)
					if dupCount > 0 {
						billNum = fmt.Sprintf("%s-%d", billNum, tmpl.GeneratedCount+1)
					}
					ledgerStatus := "DRAFT"
					if tmpl.AutoPost {
						ledgerStatus = "POSTED"
					}
					desc := strings.TrimSpace(spec.Description)
					if desc == "" {
						desc = fmt.Sprintf("%s (%s)", tmpl.Name, spec.Vendor)
					}
					normTender := utils.NormalizeTender(spec.Tender)
					if normTender == "" || normTender == "cash" {
						normTender = "other"
					}

					bill := models.Expense{
						Timestamp:        runDate,
						VendorID:         normalizeOptionalID(spec.VendorID),
						Vendor:           strings.TrimSpace(spec.Vendor),
						RawVendor:        strings.TrimSpace(spec.Vendor),
						Description:      desc,
						Amount:           spec.Amount.Abs(),
						TaxAmount:        spec.TaxAmount.Abs(),
						AmountPaid:       models.NewMoney(0),
						BalanceDue:       spec.Amount.Abs(),
						PaymentStatus:    "UNPAID",
						RecordType:       "BILL",
						BillNumber:       billNum,
						DueDate:          &dueDate,
						CurrencyCode:     "USD",
						Tender:           normTender,
						ChartAccountID:   normalizeOptionalID(spec.ChartAccountID),
						LineItems:        lines,
						Notes:            strings.TrimSpace(spec.Notes),
						IsManual:         true,
						AllocationStatus: "UNLINKED",
						LedgerStatus:     ledgerStatus,
						ReviewStatus:     "APPROVED",
					}
					sys := utils.LoadSystemAccountIDs(tx)
					utils.RecalculateExpenseLineAllocations(&bill, sys.OwnerDrawID)
					if err := tx.Create(&bill).Error; err != nil {
						return err
					}
					if err := utils.SyncExpenseJournalEntry(tx, bill.ID); err != nil {
						return err
					}

				case "JOURNAL_ENTRY":
					var spec recurringJournalTemplateSpec
					if err := json.Unmarshal([]byte(tmpl.TemplateJSON), &spec); err != nil {
						return err
					}
					var lines []models.JournalLine
					var sumDR, sumCR int64
					for _, l := range spec.Lines {
						dr := l.Debit.Abs().Cents
						cr := l.Credit.Abs().Cents
						if dr == 0 && cr == 0 {
							continue
						}
						sumDR += dr
						sumCR += cr
						lines = append(lines, models.JournalLine{
							LineOrder:         len(lines),
							ChartAccountID:    l.ChartAccountID,
							Debit:             models.Money{Cents: dr},
							Credit:            models.Money{Cents: cr},
							Description:       strings.TrimSpace(l.Description),
							VendorOrClient:    strings.TrimSpace(l.VendorOrClient),
							DepartmentOrClass: strings.TrimSpace(l.DepartmentOrClass),
						})
					}
					if len(lines) < 2 || sumDR == 0 || sumDR != sumCR {
						return fmt.Errorf("recurring journal entry %s is unbalanced", tmpl.Name)
					}
					entryNumber := fmt.Sprintf("JE-REC-%d-%s", tmpl.ID, runDate.Format("20060102"))
					var dupJE int64
					tx.Model(&models.JournalEntry{}).Where("entry_number = ?", entryNumber).Count(&dupJE)
					if dupJE > 0 {
						entryNumber = fmt.Sprintf("%s-%d", entryNumber, tmpl.GeneratedCount+1)
					}
					basisScope := strings.ToUpper(strings.TrimSpace(spec.BasisScope))
					if basisScope != "ACCRUAL_ONLY" && basisScope != "CASH_ONLY" {
						basisScope = "BOTH"
					}
					status := "DRAFT"
					if tmpl.AutoPost {
						status = "POSTED"
					}
					memo := strings.TrimSpace(spec.Memo)
					if memo == "" {
						memo = tmpl.Name
					}
					cashDate := runDate
					entry := models.JournalEntry{
						EntryNumber: entryNumber,
						EntryDate:   runDate,
						CashDate:    &cashDate,
						Memo:        memo,
						SourceType:  "MANUAL",
						Status:      status,
						BasisScope:  basisScope,
						IsAdjusting: spec.IsAdjusting,
						IsManual:    true,
						Lines:       lines,
					}
					if err := tx.Create(&entry).Error; err != nil {
						return err
					}
				}

				nextDate := advanceRecurrenceDate(runDate, tmpl.Frequency, tmpl.IntervalCount)
				nowUTC := time.Now().UTC()
				tmpl.NextRunDate = nextDate
				tmpl.GeneratedCount++
				tmpl.LastRunAt = &nowUTC
				if tmpl.EndDate != nil && nextDate.After(*tmpl.EndDate) {
					tmpl.Active = false
				}
				return tx.Save(&tmpl).Error
			}); err != nil {
				return generated, skippedClosed, err
			}
			generated++
		}
	}

	if generated > 0 {
		events.Broadcast("INVOICES_UPDATED", nil)
		events.Broadcast("EXPENSES_UPDATED", nil)
		events.Broadcast("SUMMARY_UPDATED", nil)
		events.Broadcast("TRANSACTIONS_UPDATED", nil)
	}

	return generated, skippedClosed, nil
}
