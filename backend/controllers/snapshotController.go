package controllers

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

const (
	DefaultSnapshotIntervalHours  = 6
	DefaultSnapshotRetentionCount = 24
	settingKeySnapshotInterval    = "SnapshotIntervalHours"
	settingKeySnapshotRetention   = "SnapshotRetentionCount"
)

type SnapshotConfig struct {
	IntervalHours  int `json:"intervalHours"`
	RetentionCount int `json:"retentionCount"`
}

// GetSnapshotConfig reads snapshot scheduling settings with safe defaults and bounds.
func GetSnapshotConfig(database *gorm.DB) SnapshotConfig {
	cfg := SnapshotConfig{
		IntervalHours:  DefaultSnapshotIntervalHours,
		RetentionCount: DefaultSnapshotRetentionCount,
	}
	if database == nil || !database.Migrator().HasTable(&models.AppSetting{}) {
		return cfg
	}

	var rows []models.AppSetting
	database.Where("key IN ?", []string{settingKeySnapshotInterval, settingKeySnapshotRetention}).Find(&rows)
	for _, r := range rows {
		val, err := strconv.Atoi(strings.TrimSpace(r.Value))
		if err != nil {
			continue
		}
		switch r.Key {
		case settingKeySnapshotInterval:
			if val >= 0 && val <= 168 {
				cfg.IntervalHours = val
			}
		case settingKeySnapshotRetention:
			if val >= 1 && val <= 200 {
				cfg.RetentionCount = val
			}
		}
	}
	return cfg
}

// CreateDatabaseSnapshot serializes the full database state, gzips it, saves a DatabaseSnapshot row,
// and prunes old SCHEDULED snapshots beyond RetentionCount.
func CreateDatabaseSnapshot(database *gorm.DB, label string, triggerType string) (*models.DatabaseSnapshot, error) {
	if database == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	raw, counts, totalRecords, err := BuildSystemBackupJSON(database)
	if err != nil {
		return nil, fmt.Errorf("failed to build backup payload: %w", err)
	}

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, fmt.Errorf("failed to gzip snapshot: %w", err)
	}
	if err := gw.Close(); err != nil {
		return nil, fmt.Errorf("failed to finalize gzip snapshot: %w", err)
	}

	countsBytes, _ := json.Marshal(counts)
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		cleanLabel = "Manual Snapshot"
	}

	snap := models.DatabaseSnapshot{
		Label:             cleanLabel,
		TriggerType:       triggerType,
		Version:           "2.2.0",
		SizeBytes:         int64(gzBuf.Len()),
		UncompressedBytes: int64(len(raw)),
		RecordCount:       totalRecords,
		CountsJSON:        string(countsBytes),
		PayloadGzip:       gzBuf.Bytes(),
	}

	if err := database.Create(&snap).Error; err != nil {
		return nil, fmt.Errorf("failed to save snapshot: %w", err)
	}

	if triggerType == "SCHEDULED" {
		cfg := GetSnapshotConfig(database)
		pruneScheduledSnapshots(database, cfg.RetentionCount)
	}

	events.Broadcast("SNAPSHOT_CREATED", fiber.Map{
		"id":          snap.ID,
		"label":       snap.Label,
		"triggerType": snap.TriggerType,
	})

	return &snap, nil
}

func pruneScheduledSnapshots(database *gorm.DB, retentionCount int) {
	if database == nil || retentionCount < 1 {
		return
	}
	var scheduled []models.DatabaseSnapshot
	if err := database.Select("id").
		Where("trigger_type = ?", "SCHEDULED").
		Order("created_at DESC, id DESC").
		Find(&scheduled).Error; err != nil {
		return
	}
	if len(scheduled) <= retentionCount {
		return
	}
	var deleteIDs []uint
	for _, s := range scheduled[retentionCount:] {
		deleteIDs = append(deleteIDs, s.ID)
	}
	if len(deleteIDs) > 0 {
		database.Where("id IN ?", deleteIDs).Delete(&models.DatabaseSnapshot{})
	}
}

// RunScheduledSnapshotIfDue checks whether the configured interval has elapsed since
// the most recent SCHEDULED snapshot and creates a new one if due.
func RunScheduledSnapshotIfDue() {
	if db.DB == nil || !db.DB.Migrator().HasTable(&models.DatabaseSnapshot{}) {
		return
	}
	cfg := GetSnapshotConfig(db.DB)
	if cfg.IntervalHours <= 0 {
		return
	}

	var latest models.DatabaseSnapshot
	err := db.DB.Select("id, created_at").
		Where("trigger_type = ?", "SCHEDULED").
		Order("created_at DESC, id DESC").
		First(&latest).Error
	if err == nil {
		if time.Since(latest.CreatedAt) < time.Duration(cfg.IntervalHours)*time.Hour {
			return
		}
	}

	label := fmt.Sprintf("Scheduled Snapshot (%s)", time.Now().UTC().Format("2006-01-02 15:04 UTC"))
	if _, snapErr := CreateDatabaseSnapshot(db.DB, label, "SCHEDULED"); snapErr != nil {
		log.Printf("RunScheduledSnapshotIfDue: failed to create scheduled snapshot: %v", snapErr)
	}
}

func gunzipSnapshotPayload(compressed []byte) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	return io.ReadAll(gr)
}

// ListDatabaseSnapshots returns snapshot metadata (without gzip blobs) and scheduling config.
func ListDatabaseSnapshots(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	var items []models.DatabaseSnapshot
	if err := db.DB.Select("id", "label", "trigger_type", "version", "size_bytes", "uncompressed_bytes", "record_count", "counts_json", "created_at").
		Order("created_at DESC, id DESC").
		Find(&items).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch database snapshots"})
	}

	cfg := GetSnapshotConfig(db.DB)
	var nextScheduledAt string
	if cfg.IntervalHours > 0 {
		var latest models.DatabaseSnapshot
		if err := db.DB.Select("created_at").Where("trigger_type = ?", "SCHEDULED").Order("created_at DESC, id DESC").First(&latest).Error; err == nil {
			nextScheduledAt = latest.CreatedAt.Add(time.Duration(cfg.IntervalHours) * time.Hour).UTC().Format(time.RFC3339)
		} else {
			nextScheduledAt = time.Now().UTC().Format(time.RFC3339)
		}
	}

	return c.JSON(fiber.Map{
		"items":           items,
		"config":          cfg,
		"nextScheduledAt": nextScheduledAt,
	})
}

// CreateManualSnapshot creates an immediate compressed database snapshot.
func CreateManualSnapshot(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	var body struct {
		Label string `json:"label"`
	}
	_ = c.Bind().JSON(&body)

	label := strings.TrimSpace(body.Label)
	if label == "" {
		label = fmt.Sprintf("Manual Snapshot (%s)", time.Now().UTC().Format("2006-01-02 15:04 UTC"))
	}

	snap, err := CreateDatabaseSnapshot(db.DB, label, "MANUAL")
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	snap.PayloadGzip = nil
	return c.Status(fiber.StatusCreated).JSON(snap)
}

// DownloadDatabaseSnapshot decompresses and downloads a snapshot as a standard backup JSON file.
func DownloadDatabaseSnapshot(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid snapshot ID"})
	}

	var snap models.DatabaseSnapshot
	if err := db.DB.First(&snap, uint(id)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Snapshot not found"})
	}

	raw, err := gunzipSnapshotPayload(snap.PayloadGzip)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to decompress snapshot"})
	}

	filename := fmt.Sprintf("reflex_snapshot_%d_%s.json", snap.ID, snap.CreatedAt.UTC().Format("2006-01-02"))
	c.Set("Content-Type", "application/json; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	return c.Send(raw)
}

// RestoreDatabaseSnapshot creates a PRE_RESTORE safety snapshot and restores the selected snapshot.
func RestoreDatabaseSnapshot(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid snapshot ID"})
	}

	var snap models.DatabaseSnapshot
	if err := db.DB.First(&snap, uint(id)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Snapshot not found"})
	}

	raw, err := gunzipSnapshotPayload(snap.PayloadGzip)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to decompress snapshot"})
	}

	var payload SystemBackupRestorePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Invalid snapshot payload: " + err.Error()})
	}

	safetyLabel := fmt.Sprintf("Pre-Restore Safety Snapshot (before #%d)", snap.ID)
	safetySnap, err := CreateDatabaseSnapshot(db.DB, safetyLabel, "PRE_RESTORE")
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to capture safety snapshot before restore: " + err.Error()})
	}

	if err := ApplySystemBackupPayloadWithMode(db.DB, &payload, true); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to restore snapshot: " + err.Error()})
	}

	events.Broadcast("SNAPSHOT_RESTORED", fiber.Map{
		"restoredSnapshotId": snap.ID,
		"safetySnapshotId":   safetySnap.ID,
	})

	return c.JSON(fiber.Map{
		"status":             "success",
		"message":            fmt.Sprintf("Restored snapshot #%d", snap.ID),
		"restoredSnapshotId": snap.ID,
		"safetySnapshotId":   safetySnap.ID,
	})
}

// DeleteDatabaseSnapshot removes a stored snapshot by ID.
func DeleteDatabaseSnapshot(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid snapshot ID"})
	}

	res := db.DB.Delete(&models.DatabaseSnapshot{}, uint(id))
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete snapshot"})
	}
	if res.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Snapshot not found"})
	}

	return c.JSON(fiber.Map{"status": "deleted"})
}

// UpdateSnapshotConfig updates the periodic snapshot interval and retention count.
func UpdateSnapshotConfig(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	var req SnapshotConfig
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid snapshot configuration payload"})
	}

	if req.IntervalHours < 0 || req.IntervalHours > 168 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "intervalHours must be between 0 and 168"})
	}
	if req.RetentionCount < 1 || req.RetentionCount > 200 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "retentionCount must be between 1 and 200"})
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("key = ?", settingKeySnapshotInterval).
			Assign(models.AppSetting{Value: strconv.Itoa(req.IntervalHours)}).
			FirstOrCreate(&models.AppSetting{Key: settingKeySnapshotInterval}).Error; err != nil {
			return err
		}
		if err := tx.Where("key = ?", settingKeySnapshotRetention).
			Assign(models.AppSetting{Value: strconv.Itoa(req.RetentionCount)}).
			FirstOrCreate(&models.AppSetting{Key: settingKeySnapshotRetention}).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save snapshot settings"})
	}

	return c.JSON(req)
}
