package controllers

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

func applyActivityAuditLogFilters(c fiber.Ctx, query *gorm.DB) *gorm.DB {
	if category := strings.TrimSpace(c.Query("category")); category != "" && category != "ALL" {
		query = query.Where("UPPER(category) = ?", strings.ToUpper(category))
	}
	if action := strings.TrimSpace(c.Query("action")); action != "" && action != "ALL" {
		query = query.Where("UPPER(action) = ?", strings.ToUpper(action))
	}
	if outcome := strings.TrimSpace(c.Query("outcome")); outcome != "" && outcome != "ALL" {
		query = query.Where("UPPER(outcome) = ?", strings.ToUpper(outcome))
	}
	if entityType := strings.TrimSpace(c.Query("entityType")); entityType != "" && entityType != "ALL" {
		query = query.Where("LOWER(entity_type) = ?", strings.ToLower(entityType))
	}
	if startDate := strings.TrimSpace(c.Query("startDate")); startDate != "" {
		if parsed, err := time.Parse("2006-01-02", startDate); err == nil {
			query = query.Where("created_at >= ?", parsed.UTC())
		}
	}
	if endDate := strings.TrimSpace(c.Query("endDate")); endDate != "" {
		if parsed, err := time.Parse("2006-01-02", endDate); err == nil {
			endOfDay := parsed.UTC().Add(24 * time.Hour)
			query = query.Where("created_at < ?", endOfDay)
		}
	}
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		query = query.Where(
			"LOWER(summary) LIKE ? OR LOWER(path) LIKE ? OR LOWER(entity_id) LIKE ? OR LOWER(entity_type) LIKE ? OR LOWER(actor) LIKE ? OR LOWER(request_body) LIKE ?",
			like, like, like, like, like, like,
		)
	}
	return query
}

// GetActivityAuditLogs returns paginated, filterable application-wide activity audit logs.
func GetActivityAuditLogs(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	page, _ := strconv.Atoi(c.Query("page", "1"))
	if page < 1 {
		page = 1
	}
	limit, _ := strconv.Atoi(c.Query("limit", "50"))
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}

	filtered := applyActivityAuditLogFilters(c, db.DB.Model(&models.ActivityAuditLog{}))

	var total int64
	if err := filtered.Count(&total).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to count activity audit logs"})
	}

	var items []models.ActivityAuditLog
	offset := (page - 1) * limit
	if err := filtered.
		Select("id", "action", "category", "entity_type", "entity_id", "summary", "method", "path", "route_pattern", "status_code", "outcome", "duration_ms", "actor", "ip_address", "undoable", "undo_strategy", "undone_at", "undo_audit_log_id", "created_at").
		Order("created_at DESC, id DESC").
		Limit(limit).
		Offset(offset).
		Find(&items).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch activity audit logs"})
	}

	var categories []string
	db.DB.Model(&models.ActivityAuditLog{}).Distinct("category").Order("category ASC").Pluck("category", &categories)

	var actions []string
	db.DB.Model(&models.ActivityAuditLog{}).Distinct("action").Order("action ASC").Pluck("action", &actions)

	totalPages := int(math.Ceil(float64(total) / float64(limit)))
	if totalPages < 1 {
		totalPages = 1
	}

	return c.JSON(fiber.Map{
		"items":      items,
		"total":      total,
		"page":       page,
		"limit":      limit,
		"totalPages": totalPages,
		"categories": categories,
		"actions":    actions,
	})
}

// GetActivityAuditLogDetail returns a single activity audit log entry including payloads.
func GetActivityAuditLogDetail(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid audit log ID"})
	}

	var entry models.ActivityAuditLog
	if err := db.DB.First(&entry, uint(id)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Audit log entry not found"})
	}
	return c.JSON(entry)
}

// GetRecordAuditHistory returns the per-record plain-English audit history for a single
// entity: ActivityAuditLog rows matched by entity_type + entity_id plus ItemAuditLog rows
// matched by item_type + item_id, both ordered newest-first (limit 100 each).
// Mounted at GET /api/audit-logs/record/:entityType/:entityId — the route MUST be
// registered BEFORE /api/audit-logs/:id so :entityType never collides with :id.
func GetRecordAuditHistory(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	entityType := strings.ToLower(strings.TrimSpace(c.Params("entityType")))
	switch entityType {
	case "transaction", "expense", "invoice", "journal_entry":
	default:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid entity type. Expected one of: transaction, expense, invoice, journal_entry.",
		})
	}
	entityIdStr := strings.TrimSpace(c.Params("entityId"))
	entityId, err := strconv.ParseUint(entityIdStr, 10, 64)
	if err != nil || entityId == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid entity ID"})
	}

	var activityLogs []models.ActivityAuditLog
	if err := db.DB.
		Where("LOWER(entity_type) = ? AND entity_id = ?", entityType, entityIdStr).
		Order("created_at DESC, id DESC").
		Limit(100).
		Find(&activityLogs).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch activity audit logs for record"})
	}

	var itemLogs []models.ItemAuditLog
	if err := db.DB.
		Where("item_type = ? AND item_id = ?", entityType, entityId).
		Order("created_at DESC, id DESC").
		Limit(100).
		Find(&itemLogs).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch item audit logs for record"})
	}

	return c.JSON(fiber.Map{
		"entityType":   entityType,
		"entityId":     entityId,
		"activityLogs": activityLogs,
		"itemLogs":     itemLogs,
	})
}

// ExportActivityAuditLogsCSV streams filtered activity audit logs as CSV or JSON (?format=json|csv).
func ExportActivityAuditLogsCSV(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	format := strings.ToLower(strings.TrimSpace(c.Query("format", "csv")))
	filtered := applyActivityAuditLogFilters(c, db.DB.Model(&models.ActivityAuditLog{}))

	if format == "json" {
		var items []models.ActivityAuditLog
		if err := filtered.
			Order("created_at DESC, id DESC").
			Limit(10000).
			Find(&items).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to export activity audit logs"})
		}
		raw, err := json.MarshalIndent(items, "", "  ")
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to serialize audit logs JSON"})
		}
		filename := fmt.Sprintf("Audit_Logs_%s.json", time.Now().Format("2006-01-02"))
		c.Set("Content-Type", "application/json; charset=utf-8")
		c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		return c.Send(raw)
	}

	var items []models.ActivityAuditLog
	if err := filtered.
		Select("id", "created_at", "actor", "action", "category", "entity_type", "entity_id", "summary", "method", "path", "status_code", "outcome", "duration_ms", "ip_address").
		Order("created_at DESC, id DESC").
		Limit(10000).
		Find(&items).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to export activity audit logs"})
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"ID", "Timestamp", "Actor", "Action", "Category", "EntityType", "EntityID", "Summary", "Method", "Path", "StatusCode", "Outcome", "DurationMs", "IPAddress"})
	for _, row := range items {
		_ = w.Write([]string{
			strconv.FormatUint(uint64(row.ID), 10),
			row.CreatedAt.UTC().Format(time.RFC3339),
			row.Actor,
			row.Action,
			row.Category,
			row.EntityType,
			row.EntityID,
			row.Summary,
			row.Method,
			row.Path,
			strconv.Itoa(row.StatusCode),
			row.Outcome,
			strconv.FormatInt(row.DurationMs, 10),
			row.IPAddress,
		})
	}
	w.Flush()

	filename := fmt.Sprintf("Audit_Logs_%s.csv", time.Now().Format("2006-01-02"))
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(buf.Bytes())
}
