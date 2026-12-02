package utils

import (
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/models"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/clause"
)

func TestFITID_PerAccountDeduplication(t *testing.T) {
	gdb := setupUtilsTestDB(t)
	checkingID := getAcctID(t, gdb, "1010")
	ccID := getAcctID(t, gdb, "2020")
	day := time.Date(2026, 2, 15, 12, 0, 0, 0, time.UTC)

	// Insert identical sequential FITID on Checking (1010) and Credit Card (2020)
	txChecking := models.BankTransaction{
		ChartAccountID:  &checkingID,
		Date:            day,
		Description:     "Checking Tx 1",
		Amount:          models.NewMoney(-45.00),
		TransactionType: "DEBIT",
		FITID:           "SEQ-001",
		ReviewStatus:    "APPROVED",
	}
	res1 := gdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chart_account_id"}, {Name: "fit_id"}},
		DoNothing: true,
	}).Create(&txChecking)
	require.NoError(t, res1.Error)
	require.Equal(t, int64(1), res1.RowsAffected)

	txCard := models.BankTransaction{
		ChartAccountID:  &ccID,
		Date:            day,
		Description:     "Credit Card Tx 1",
		Amount:          models.NewMoney(-89.00),
		TransactionType: "DEBIT",
		FITID:           "SEQ-001",
		ReviewStatus:    "APPROVED",
	}
	res2 := gdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chart_account_id"}, {Name: "fit_id"}},
		DoNothing: true,
	}).Create(&txCard)
	require.NoError(t, res2.Error)
	require.Equal(t, int64(1), res2.RowsAffected)

	var total int64
	require.NoError(t, gdb.Model(&models.BankTransaction{}).Where("fit_id = ?", "SEQ-001").Count(&total).Error)
	require.Equal(t, int64(2), total, "identical FITID across different accounts must both persist")

	// Re-inserting same FITID on Checking (1010) must be silently skipped by OnConflict
	txCheckingDup := models.BankTransaction{
		ChartAccountID:  &checkingID,
		Date:            day,
		Description:     "Checking Tx 1 Duplicate",
		Amount:          models.NewMoney(-45.00),
		TransactionType: "DEBIT",
		FITID:           "SEQ-001",
		ReviewStatus:    "APPROVED",
	}
	res3 := gdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chart_account_id"}, {Name: "fit_id"}},
		DoNothing: true,
	}).Create(&txCheckingDup)
	require.NoError(t, res3.Error)
	require.Equal(t, int64(0), res3.RowsAffected)

	require.NoError(t, gdb.Model(&models.BankTransaction{}).Where("fit_id = ?", "SEQ-001").Count(&total).Error)
	require.Equal(t, int64(2), total)
}
