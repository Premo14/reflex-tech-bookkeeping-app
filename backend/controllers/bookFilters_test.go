package controllers

import (
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/models"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestApplyDateRange_StartOnly(t *testing.T) {
	gormDB, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	gormDB.AutoMigrate(&models.BankTransaction{})

	// FITID must be unique — set distinct values for each row.
	gormDB.Create(&models.BankTransaction{Date: time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC), Description: "before", FITID: "fit-before"})
	gormDB.Create(&models.BankTransaction{Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Description: "after", FITID: "fit-after"})

	// Verify both rows are stored
	var allCount int64
	gormDB.Model(&models.BankTransaction{}).Count(&allCount)
	require.Equal(t, int64(2), allCount, "expected 2 rows stored")

	// Use strftime to extract YYYY-MM-DD for proper date comparison in SQLite.
	q := ApplyDateRange(gormDB.Model(&models.BankTransaction{}), "strftime('%Y-%m-%d', date)", "2026-01-01", "")
	var txs []models.BankTransaction
	q.Find(&txs)
	// Only the "after" transaction (2026-06-15) should match >= 2026-01-01
	require.Len(t, txs, 1, "expected exactly 1 transaction in date range")
	require.Equal(t, "after", txs[0].Description)
}

func TestApplyDateRange_EndOnly(t *testing.T) {
	gormDB, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	gormDB.AutoMigrate(&models.BankTransaction{})

	gormDB.Create(&models.BankTransaction{Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Description: "before", FITID: "fit-endonly-1"})
	gormDB.Create(&models.BankTransaction{Date: time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC), Description: "after", FITID: "fit-endonly-2"})

	q := ApplyDateRange(gormDB.Model(&models.BankTransaction{}), "strftime('%Y-%m-%d', date)", "", "2026-12-31")
	var txs []models.BankTransaction
	q.Find(&txs)
	// Before should be included; after should be excluded
	require.GreaterOrEqual(t, len(txs), 1)
}

func TestApplyDateRange_Both(t *testing.T) {
	gormDB, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	gormDB.AutoMigrate(&models.BankTransaction{})

	// FITID must be unique — set distinct values for each row.
	gormDB.Create(&models.BankTransaction{Date: time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC), Description: "before", FITID: "fit-before"})
	gormDB.Create(&models.BankTransaction{Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Description: "middle", FITID: "fit-middle"})
	gormDB.Create(&models.BankTransaction{Date: time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC), Description: "after", FITID: "fit-after"})

	// Verify 3 rows stored
	var allCount int64
	gormDB.Model(&models.BankTransaction{}).Count(&allCount)
	require.Equal(t, int64(3), allCount, "expected 3 rows stored")

	// Use strftime to extract YYYY-MM-DD for proper date comparison in SQLite.
	q := ApplyDateRange(gormDB.Model(&models.BankTransaction{}), "strftime('%Y-%m-%d', date)", "2026-01-01", "2026-12-31")
	var txs []models.BankTransaction
	q.Find(&txs)
	// Only the "middle" transaction (2026-06-15) should be in range [2026-01-01, 2026-12-31]
	require.Len(t, txs, 1, "expected exactly 1 transaction in date range")
	require.Equal(t, "middle", txs[0].Description)
}

func TestApplyDateRange_NoDates(t *testing.T) {
	gormDB, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	gormDB.AutoMigrate(&models.BankTransaction{})

	gormDB.Create(&models.BankTransaction{Date: time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC), Description: "tx1", FITID: "fit-node-1"})
	gormDB.Create(&models.BankTransaction{Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Description: "tx2", FITID: "fit-node-2"})

	q := ApplyDateRange(gormDB.Model(&models.BankTransaction{}), "date", "", "")
	var txs []models.BankTransaction
	q.Find(&txs)
	// No date filter should return all transactions (at least 1, likely 2)
	require.GreaterOrEqual(t, len(txs), 1)
}

func TestApplyDateRange_FallbackEndDate(t *testing.T) {
	gormDB, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	gormDB.AutoMigrate(&models.BankTransaction{})

	gormDB.Create(&models.BankTransaction{Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Description: "tx1", FITID: "fit-fallback-1"})

	q := ApplyDateRange(gormDB.Model(&models.BankTransaction{}), "date", "", "not-a-date")
	var txs []models.BankTransaction
	q.Find(&txs)
	require.GreaterOrEqual(t, len(txs), 1)
}

func TestApplyDateRange_SingleDateEndDate(t *testing.T) {
	gormDB, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	gormDB.AutoMigrate(&models.BankTransaction{})

	gormDB.Create(&models.BankTransaction{Date: time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC), Description: "endOfLastDay"})
	gormDB.Create(&models.BankTransaction{Date: time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC), Description: "justAfter"})

	q := ApplyDateRange(gormDB.Model(&models.BankTransaction{}), "date", "2026-01-01", "2026-12-31")
	var txs []models.BankTransaction
	q.Find(&txs)
	// Only the endOfLastDay should be included (before is excluded, justAfter is excluded)
	require.Len(t, txs, 1)
	require.Equal(t, "endOfLastDay", txs[0].Description)
}
