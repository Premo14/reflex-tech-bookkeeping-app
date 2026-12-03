package controllers

import (
	"encoding/json"
	"fmt"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/middleware"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// GetJournalEntries returns a paginated list of General Ledger JournalEntries with their balanced JournalLines.
func GetJournalEntries(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	startDate := c.Query("startDate")
	endDate := c.Query("endDate")
	sourceType := strings.ToUpper(strings.TrimSpace(c.Query("sourceType")))
	status := strings.ToUpper(strings.TrimSpace(c.Query("status")))
	accountIDStr := c.Query("accountId")
	search := strings.TrimSpace(c.Query("search"))
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "50"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 500 {
		limit = 50
	}

	query := db.DB.Model(&models.JournalEntry{})
	query = ApplyDateRange(query, "entry_date", startDate, endDate)

	if sourceType != "" && sourceType != "ALL" {
		query = query.Where("source_type = ?", sourceType)
	}
	if status != "" && status != "ALL" {
		query = query.Where("status = ?", status)
	} else {
		query = query.Where("COALESCE(status, '') != 'VOIDED'")
	}
	if accountIDStr != "" {
		if accID, err := strconv.ParseUint(accountIDStr, 10, 64); err == nil && accID > 0 {
			query = query.Where("EXISTS (SELECT 1 FROM journal_lines jl WHERE jl.journal_entry_id = journal_entries.id AND jl.chart_account_id = ?)", accID)
		}
	}
	if search != "" {
		like := "%" + strings.ToLower(search) + "%"
		query = query.Where(
			"LOWER(entry_number) LIKE ? OR LOWER(memo) LIKE ? OR EXISTS (SELECT 1 FROM journal_lines jl WHERE jl.journal_entry_id = journal_entries.id AND (LOWER(jl.description) LIKE ? OR LOWER(jl.vendor_or_client) LIKE ?))",
			like, like, like, like,
		)
	}

	var total int64
	query.Count(&total)

	var entries []models.JournalEntry
	offset := (page - 1) * limit
	if err := query.
		Preload("Lines", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("Lines.ChartAccount").
		Order("entry_date DESC, id DESC").
		Offset(offset).
		Limit(limit).
		Find(&entries).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch journal entries"})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":         "success",
		"journalEntries": entries,
		"entries":        entries,
		"total":          total,
		"page":           page,
		"limit":          limit,
	})
}

// GetJournalEntry returns a single JournalEntry by ID with all of its JournalLines.
func GetJournalEntry(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var entry models.JournalEntry
	if err := db.DB.
		Preload("Lines", func(gdb *gorm.DB) *gorm.DB {
			return gdb.Order("line_order ASC, id ASC")
		}).
		Preload("Lines.ChartAccount").
		First(&entry, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Journal entry not found"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":       "success",
		"journalEntry": entry,
	})
}

type manualJournalLineInput struct {
	ChartAccountID    uint         `json:"chartAccountId"`
	Debit             models.Money `json:"debit"`
	Credit            models.Money `json:"credit"`
	Description       string       `json:"description"`
	VendorOrClient    string       `json:"vendorOrClient"`
	DepartmentOrClass string       `json:"departmentOrClass"`
}

type manualJournalEntryInput struct {
	EntryDate            string                   `json:"entryDate"`
	Memo                 string                   `json:"memo"`
	BasisScope           string                   `json:"basisScope"` // BOTH, ACCRUAL_ONLY, CASH_ONLY
	IsAdjusting          bool                     `json:"isAdjusting"`
	AllowControlOverride bool                     `json:"allowControlOverride"`
	AutoReverseDate      string                   `json:"autoReverseDate"`
	SourceType           string                   `json:"sourceType"` // MANUAL or OPENING_BALANCE
	Lines                []manualJournalLineInput `json:"lines"`
	Reason               *string                  `json:"reason"`
}

func validateManualJournalInput(input manualJournalEntryInput) (time.Time, []models.JournalLine, error) {
	var parsedDate time.Time
	var err error
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02T15:04:05Z"} {
		if t, pErr := time.Parse(layout, strings.TrimSpace(input.EntryDate)); pErr == nil {
			parsedDate = t.UTC()
			err = nil
			break
		} else {
			err = pErr
		}
	}
	if err != nil || parsedDate.IsZero() {
		return time.Time{}, nil, fmt.Errorf("valid entryDate (YYYY-MM-DD) is required")
	}
	if utils.IsDateInClosedPeriod(parsedDate) {
		return time.Time{}, nil, fmt.Errorf("CLOSED_PERIOD: cannot post a journal entry inside a locked accounting period")
	}
	if len(input.Lines) < 2 {
		return time.Time{}, nil, fmt.Errorf("a double-entry journal entry requires at least 2 lines (at least one Debit and one Credit)")
	}

	var sumDR, sumCR int64
	var lines []models.JournalLine
	for i, l := range input.Lines {
		if l.ChartAccountID == 0 {
			return time.Time{}, nil, fmt.Errorf("line %d is missing chartAccountId", i+1)
		}
		var acc models.ChartAccount
		if err := db.DB.First(&acc, l.ChartAccountID).Error; err != nil {
			return time.Time{}, nil, fmt.Errorf("line %d references a non-existent chart account", i+1)
		}
		if !acc.Active {
			return time.Time{}, nil, fmt.Errorf("line %d references inactive account '%s' (%s)", i+1, acc.Name, acc.Code)
		}
		isControl := acc.IsControlAccount || models.InferIsControlAccount(acc.Code)
		if isControl && !input.AllowControlOverride {
			return time.Time{}, nil, fmt.Errorf("CONTROL_ACCOUNT_LOCKED: line %d targets sub-ledger control account '%s' (%s); manage A/R and A/P via Invoices/Bills or pass allowControlOverride=true", i+1, acc.Name, acc.Code)
		}
		dr := l.Debit.Abs().Cents
		cr := l.Credit.Abs().Cents
		if dr == 0 && cr == 0 {
			continue
		}
		if dr > 0 && cr > 0 {
			return time.Time{}, nil, fmt.Errorf("line %d cannot have both a Debit and a Credit on the same line", i+1)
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

	if len(lines) < 2 {
		return time.Time{}, nil, fmt.Errorf("at least 2 non-zero journal lines are required")
	}
	if sumDR == 0 || sumCR == 0 {
		return time.Time{}, nil, fmt.Errorf("journal entry must contain both Debit and Credit amounts")
	}
	if sumDR != sumCR {
		return time.Time{}, nil, fmt.Errorf("unbalanced journal entry: Total Debits ($%.2f) do not equal Total Credits ($%.2f)", float64(sumDR)/100.0, float64(sumCR)/100.0)
	}
	return parsedDate, lines, nil
}

// CreateManualJournalEntry creates a balanced manual or adjusting double-entry JournalEntry.
func CreateManualJournalEntry(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	var input manualJournalEntryInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON payload"})
	}

	entryDate, lines, vErr := validateManualJournalInput(input)
	if vErr != nil {
		if strings.HasPrefix(vErr.Error(), "CLOSED_PERIOD:") {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": strings.TrimPrefix(vErr.Error(), "CLOSED_PERIOD: ")})
		}
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": vErr.Error()})
	}

	sourceType := "MANUAL"
	if strings.EqualFold(strings.TrimSpace(input.SourceType), "OPENING_BALANCE") {
		sourceType = "OPENING_BALANCE"
	}

	basisScope := strings.ToUpper(strings.TrimSpace(input.BasisScope))
	if basisScope != "ACCRUAL_ONLY" && basisScope != "CASH_ONLY" {
		basisScope = "BOTH"
	}
	var autoRevPtr *time.Time
	if strings.TrimSpace(input.AutoReverseDate) != "" {
		if t, pErr := time.Parse("2006-01-02", strings.TrimSpace(input.AutoReverseDate)); pErr == nil {
			u := t.UTC()
			autoRevPtr = &u
		}
	}

	entryNumber := fmt.Sprintf("JE-MAN-%d", time.Now().UTC().UnixNano()/1e6)
	cashDate := entryDate
	entry := models.JournalEntry{
		EntryNumber:     entryNumber,
		EntryDate:       entryDate,
		CashDate:        &cashDate,
		Memo:            strings.TrimSpace(input.Memo),
		SourceType:      sourceType,
		Status:          "POSTED",
		BasisScope:      basisScope,
		IsAdjusting:     input.IsAdjusting,
		IsManual:        true,
		AutoReverseDate: autoRevPtr,
		Lines:           lines,
	}

	if err := db.DB.Create(&entry).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save journal entry"})
	}

	// Record audit snapshot
	if snap, mErr := json.Marshal(entry); mErr == nil {
		db.DB.Create(&models.ItemAuditLog{
			ItemType:     "journal_entry",
			ItemID:       entry.ID,
			Action:       "CREATED",
			Note:         entry.Memo,
			SnapshotJSON: string(snap),
		})
	}

	db.DB.Preload("Lines.ChartAccount").First(&entry, entry.ID)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"status":       "success",
		"journalEntry": entry,
	})
}

// UpdateManualJournalEntry updates an existing MANUAL or OPENING_BALANCE JournalEntry.
func UpdateManualJournalEntry(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var existing models.JournalEntry
	if err := db.DB.Preload("Lines").First(&existing, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Journal entry not found"})
	}
	if existing.SourceType != "MANUAL" && existing.SourceType != "OPENING_BALANCE" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Auto-generated sub-ledger journal entries must be edited via their source Expense, Invoice, or Bank Transaction.",
		})
	}
	if utils.IsDateInClosedPeriod(existing.EntryDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot modify a journal entry in a locked accounting period."})
	}

	var input manualJournalEntryInput
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON payload"})
	}

	entryDate, lines, vErr := validateManualJournalInput(input)
	if vErr != nil {
		if strings.HasPrefix(vErr.Error(), "CLOSED_PERIOD:") {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": strings.TrimPrefix(vErr.Error(), "CLOSED_PERIOD: ")})
		}
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": vErr.Error()})
	}

	cashDate := entryDate
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		existing.EntryDate = entryDate
		existing.CashDate = &cashDate
		existing.Memo = strings.TrimSpace(input.Memo)
		existing.IsAdjusting = input.IsAdjusting
		if err := tx.Save(&existing).Error; err != nil {
			return err
		}
		if err := tx.Where("journal_entry_id = ?", existing.ID).Delete(&models.JournalLine{}).Error; err != nil {
			return err
		}
		for i := range lines {
			lines[i].JournalEntryID = existing.ID
			if err := tx.Create(&lines[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update journal entry"})
	}

	db.DB.Preload("Lines.ChartAccount").First(&existing, existing.ID)
	if snap, mErr := json.Marshal(existing); mErr == nil {
		db.DB.Create(&models.ItemAuditLog{
			ItemType:     "journal_entry",
			ItemID:       existing.ID,
			Action:       "UPDATED",
			Note:         existing.Memo,
			SnapshotJSON: string(snap),
		})
	}

	// Record an immutable OVERRIDE audit when the user supplied a change reason.
	if input.Reason != nil && strings.TrimSpace(*input.Reason) != "" {
		reasonText := strings.TrimSpace(*input.Reason)
		middleware.EnrichAudit(c, func(ctx *middleware.AuditContext) {
			if ctx.Metadata == nil {
				ctx.Metadata = map[string]interface{}{}
			}
			ctx.Metadata["reason"] = reasonText
		})
		db.DB.Create(&models.ItemAuditLog{
			ItemType: "journal_entry",
			ItemID:   existing.ID,
			Action:   "OVERRIDE",
			Reason:   reasonText,
			Note:     "Manual override recorded by user",
		})
	}

	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":       "success",
		"journalEntry": existing,
	})
}

// VoidManualJournalEntry marks a manual journal entry as VOIDED while preserving its audit trail.
func VoidManualJournalEntry(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var existing models.JournalEntry
	if err := db.DB.Preload("Lines").First(&existing, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Journal entry not found"})
	}
	if existing.SourceType != "MANUAL" && existing.SourceType != "OPENING_BALANCE" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Only manual or opening-balance journal entries can be voided directly."})
	}
	if utils.IsDateInClosedPeriod(existing.EntryDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Cannot void a journal entry in a locked accounting period."})
	}

	existing.Status = "VOIDED"
	if err := db.DB.Save(&existing).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to void journal entry"})
	}

	if snap, mErr := json.Marshal(existing); mErr == nil {
		db.DB.Create(&models.ItemAuditLog{
			ItemType:     "journal_entry",
			ItemID:       existing.ID,
			Action:       "VOIDED",
			Note:         existing.Memo,
			SnapshotJSON: string(snap),
		})
	}

	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":       "success",
		"journalEntry": existing,
	})
}

// ReverseManualJournalEntry creates an automatic reversing entry with swapped Debits and Credits on a specified date.
func ReverseManualJournalEntry(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var existing models.JournalEntry
	if err := db.DB.Preload("Lines").First(&existing, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Journal entry not found"})
	}

	var req struct {
		ReversalDate string `json:"reversalDate"`
	}
	_ = c.Bind().JSON(&req)
	revDate := time.Now().UTC()
	if strings.TrimSpace(req.ReversalDate) != "" {
		if t, pErr := time.Parse("2006-01-02", strings.TrimSpace(req.ReversalDate)); pErr == nil {
			revDate = t.UTC()
		}
	}
	if utils.IsDateInClosedPeriod(revDate) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "Reversal date falls in a locked accounting period."})
	}

	var revLines []models.JournalLine
	for i, l := range existing.Lines {
		revLines = append(revLines, models.JournalLine{
			LineOrder:      i,
			ChartAccountID: l.ChartAccountID,
			Debit:          l.Credit,
			Credit:         l.Debit,
			Description:    fmt.Sprintf("Reversal of %s — %s", existing.EntryNumber, l.Description),
			VendorOrClient: l.VendorOrClient,
		})
	}

	revEntry := models.JournalEntry{
		EntryNumber: fmt.Sprintf("JE-REV-%d", time.Now().UTC().UnixNano()/1e6),
		EntryDate:   revDate,
		CashDate:    &revDate,
		Memo:        fmt.Sprintf("Reversal of %s: %s", existing.EntryNumber, existing.Memo),
		SourceType:  "MANUAL",
		Status:      "POSTED",
		IsAdjusting: true,
		Lines:       revLines,
	}
	if err := db.DB.Create(&revEntry).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create reversing journal entry"})
	}

	db.DB.Preload("Lines.ChartAccount").First(&revEntry, revEntry.ID)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"status":       "success",
		"journalEntry": revEntry,
	})
}

// AccountRegisterLine represents one chronological line in an account's General Ledger register.
type AccountRegisterLine struct {
	JournalLineID      uint         `json:"journalLineId"`
	JournalEntryID     uint         `json:"journalEntryId"`
	EntryNumber        string       `json:"entryNumber"`
	Date               string       `json:"date"`
	SourceType         string       `json:"sourceType"`
	SourceID           *uint        `json:"sourceId,omitempty"`
	VendorOrClient     string       `json:"vendorOrClient"`
	Description        string       `json:"description"`
	Memo               string       `json:"memo"`
	OffsetAccountLabel string       `json:"offsetAccountLabel"`
	Debit              models.Money `json:"debit"`
	Credit             models.Money `json:"credit"`
	RunningBalance     models.Money `json:"runningBalance"`
	ClearedStatus      string       `json:"clearedStatus"`
}

// GetAccountRegister returns the chronological double-entry register for a single ChartAccount.
func GetAccountRegister(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var account models.ChartAccount
	if err := db.DB.First(&account, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Account not found"})
	}
	if account.NormalBalance == "" {
		account.NormalBalance = models.InferNormalBalance(account.Type, account.IsContra || models.InferIsContra(account.Code))
	}

	startDate := c.Query("startDate")
	endDate := c.Query("endDate")

	var allLines []models.JournalLine
	db.DB.
		Joins("JOIN journal_entries je ON je.id = journal_lines.journal_entry_id").
		Where("journal_lines.chart_account_id = ? AND COALESCE(je.status, '') != 'VOIDED'", account.ID).
		Order("je.entry_date ASC, je.id ASC, journal_lines.line_order ASC").
		Find(&allLines)

	entryIDs := make([]uint, 0, len(allLines))
	for _, l := range allLines {
		entryIDs = append(entryIDs, l.JournalEntryID)
	}
	entryMap := make(map[uint]models.JournalEntry)
	if len(entryIDs) > 0 {
		var entries []models.JournalEntry
		db.DB.Preload("Lines.ChartAccount").Where("id IN ?", entryIDs).Find(&entries)
		for _, e := range entries {
			entryMap[e.ID] = e
		}
	}

	var startTime, endTime time.Time
	hasStart := false
	hasEnd := false
	if startDate != "" {
		if t, err := time.Parse("2006-01-02", startDate); err == nil {
			startTime = t.UTC()
			hasStart = true
		}
	}
	if endDate != "" {
		if t, err := time.Parse("2006-01-02", endDate); err == nil {
			endTime = t.UTC().Add(24*time.Hour - time.Nanosecond)
			hasEnd = true
		}
	}

	runningCents := account.OpeningBalance.Cents
	openingBalCents := runningCents
	registerLines := make([]AccountRegisterLine, 0)

	for _, l := range allLines {
		je, ok := entryMap[l.JournalEntryID]
		if !ok {
			continue
		}
		var delta int64
		if account.NormalBalance == "CREDIT" {
			delta = l.Credit.Cents - l.Debit.Cents
		} else {
			delta = l.Debit.Cents - l.Credit.Cents
		}

		if hasStart && je.EntryDate.Before(startTime) {
			runningCents += delta
			openingBalCents = runningCents
			continue
		}
		if hasEnd && je.EntryDate.After(endTime) {
			continue
		}

		runningCents += delta

		// Determine offset account label from the other lines in je
		var offsets []string
		for _, ol := range je.Lines {
			if ol.ID == l.ID {
				continue
			}
			if ol.ChartAccount != nil {
				offsets = append(offsets, fmt.Sprintf("%s · %s", ol.ChartAccount.Code, ol.ChartAccount.Name))
			}
		}
		offsetLabel := "Split"
		if len(offsets) == 1 {
			offsetLabel = offsets[0]
		} else if len(offsets) > 1 {
			offsetLabel = fmt.Sprintf("Split (%d accounts)", len(offsets))
		}

		registerLines = append(registerLines, AccountRegisterLine{
			JournalLineID:      l.ID,
			JournalEntryID:     je.ID,
			EntryNumber:        je.EntryNumber,
			Date:               je.EntryDate.Format("2006-01-02"),
			SourceType:         je.SourceType,
			SourceID:           je.SourceID,
			VendorOrClient:     l.VendorOrClient,
			Description:        l.Description,
			Memo:               je.Memo,
			OffsetAccountLabel: offsetLabel,
			Debit:              l.Debit,
			Credit:             l.Credit,
			RunningBalance:     models.Money{Cents: runningCents},
			ClearedStatus:      l.ClearedStatus,
		})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":         "success",
		"account":        account,
		"openingBalance": models.Money{Cents: openingBalCents},
		"closingBalance": models.Money{Cents: runningCents},
		"lines":          registerLines,
	})
}
