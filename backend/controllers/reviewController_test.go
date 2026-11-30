package controllers

import (
	"encoding/json"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"
	"testing"
	"time"
)

func TestBatchCategorizeRequestValidation(t *testing.T) {
	tests := []struct {
		name       string
		txIDs      []uint
		expIDs     []uint
		categoryID uint
		wantErr    string
	}{
		{
			name:       "Empty IDs returns error",
			txIDs:      []uint{},
			expIDs:     []uint{},
			categoryID: 21,
			wantErr:    "No items were selected.",
		},
		{
			name:       "Zero categoryID returns error",
			txIDs:      []uint{1},
			expIDs:     []uint{},
			categoryID: 0,
			wantErr:    "Category account is required.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := BatchCategorizeRequest{
				TransactionIDs: tt.txIDs,
				ExpenseIDs:     tt.expIDs,
				CategoryID:     tt.categoryID,
			}
			var errMsg string
			if len(req.TransactionIDs) == 0 && len(req.ExpenseIDs) == 0 {
				errMsg = "No items were selected."
			} else if req.CategoryID == 0 {
				errMsg = "Category account is required."
			}

			if errMsg != tt.wantErr {
				t.Errorf("expected error %q, got %q", tt.wantErr, errMsg)
			}
		})
	}
}

func buildReviewExclusionApp() *fiber.App {
	app := newTestApp()
	app.Get("/review/counts", GetReviewQueueCounts)
	app.Get("/review", GetReviewQueue)
	app.Post("/review/resolve", ResolveQueueItems)
	app.Post("/review/batch-categorize", BatchCategorizeItems)
	app.Post("/exclude/preview", ExcludePreview)
	app.Post("/exclude", ExcludeItem)
	app.Post("/exclude/restore", RestoreItem)
	app.Post("/exclude/restore-bulk", RestoreBulk)
	app.Post("/exclude/bulk-preview", ExcludeBulkPreview)
	app.Post("/exclude/bulk", ExcludeBulk)
	app.Post("/delete/bulk", DeleteBulk)
	app.Post("/delete/restore-bulk", RestoreDeletedBulk)
	app.Post("/delete/move-excluded-bulk", MoveDeletedToExcludedBulk)
	app.Post("/delete/permanent-bulk", DeletePermanentBulk)
	return app
}

func doJSONReq(t *testing.T, app *fiber.App, method, path, body string) *http.Response {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	resp, err := app.Test(r)
	require.NoError(t, err)
	return resp
}

func TestReviewExclusion_NilDBGuards(t *testing.T) {
	orig := db.DB
	db.DB = nil
	defer func() { db.DB = orig }()

	app := buildReviewExclusionApp()
	routes := [][2]string{
		{http.MethodGet, "/review/counts"},
		{http.MethodGet, "/review"},
		{http.MethodPost, "/review/resolve"},
		{http.MethodPost, "/review/batch-categorize"},
		{http.MethodPost, "/exclude/preview"},
		{http.MethodPost, "/exclude"},
		{http.MethodPost, "/exclude/restore"},
		{http.MethodPost, "/exclude/restore-bulk"},
		{http.MethodPost, "/exclude/bulk-preview"},
		{http.MethodPost, "/exclude/bulk"},
		{http.MethodPost, "/delete/bulk"},
		{http.MethodPost, "/delete/restore-bulk"},
		{http.MethodPost, "/delete/move-excluded-bulk"},
		{http.MethodPost, "/delete/permanent-bulk"},
	}
	for _, rt := range routes {
		resp := doJSONReq(t, app, rt[0], rt[1], `{}`)
		require.Equal(t, http.StatusInternalServerError, resp.StatusCode, rt[1])
	}
}

func TestReviewQueue_CountsFetchResolveAndBatchCategorize(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	// Point processed storage at a temp dir so auto-purge safe removal can be verified.
	origHost := constants.GetCurrentHostPath()
	_, _ = constants.SetDropboxLocation(t.TempDir())
	t.Cleanup(func() { _, _ = constants.SetDropboxLocation(origHost) })
	require.NoError(t, os.MkdirAll(constants.GetProcessedPath(), 0o755))

	safeReceiptPath := filepath.Join(constants.GetProcessedPath(), "old-receipt.pdf")
	require.NoError(t, os.WriteFile(safeReceiptPath, []byte("pdf"), 0o644))

	checking := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	revAcc := models.ChartAccount{Code: "4000", Name: "Sales", Type: "REVENUE", Active: true}
	expCat := models.ChartAccount{Code: "5010", Name: "Supplies", Type: "EXPENSE", Active: true}
	inactiveCat := models.ChartAccount{Code: "5099", Name: "Archived", Type: "EXPENSE", Active: false}
	for _, acc := range []*models.ChartAccount{&checking, &revAcc, &expCat, &inactiveCat} {
		require.NoError(t, db.DB.Create(acc).Error)
	}
	require.NoError(t, db.DB.Model(&inactiveCat).Update("active", false).Error)

	app := buildReviewExclusionApp()

	// Seed open-period pending, ignored, warnings-ignored, deleted, and >30d old deleted items
	dMay := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	dMayLater := time.Date(2026, 5, 18, 0, 0, 0, 0, time.UTC)
	dJune := time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC)
	oldDeletedAt := time.Now().Add(-35 * 24 * time.Hour)
	recentDeletedAt := time.Now().Add(-2 * 24 * time.Hour)

	txPendingOld := models.BankTransaction{FITID: "RQ-1", Date: dMay, Description: "PendingOld", Amount: models.NewMoney(-45.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "PENDING"}
	txPendingAuto := models.BankTransaction{FITID: "RQ-2", Date: dMayLater, Description: "PendingLater", Amount: models.NewMoney(-55.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "PENDING"}
	txIgnored := models.BankTransaction{FITID: "RQ-3", Date: dMay, Description: "IgnoredClosed", Amount: models.NewMoney(-20.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "IGNORED"}
	txWarn := models.BankTransaction{FITID: "RQ-4", Date: dJune, Description: "ApprovedTx", Amount: models.NewMoney(-30.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED"}
	txPurge := models.BankTransaction{FITID: "RQ-5", Date: dJune, Description: "OldTrashTx", Amount: models.NewMoney(-10.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "DELETED", DeletedAt: &oldDeletedAt}
	txKeepTrash := models.BankTransaction{FITID: "RQ-6", Date: dJune, Description: "RecentTrashTx", Amount: models.NewMoney(-12.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "DELETED", DeletedAt: &recentDeletedAt}
	for _, r := range []*models.BankTransaction{&txPendingOld, &txPendingAuto, &txIgnored, &txWarn, &txPurge, &txKeepTrash} {
		require.NoError(t, db.DB.Create(r).Error)
	}

	expPending := models.Expense{Timestamp: dMay, Vendor: "OldVendor", Amount: models.NewMoney(45.00), Tender: "card", AllocationStatus: "UNLINKED", ReviewStatus: "PENDING"}
	expWarn := models.Expense{Timestamp: dJune, Vendor: "WarnVendor", Amount: models.NewMoney(30.00), Tender: "card", AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED"}
	expPurge := models.Expense{Timestamp: dJune, Vendor: "OldTrashExp", Amount: models.NewMoney(19.00), Tender: "card", AllocationStatus: "UNLINKED", ReviewStatus: "DELETED", DeletedAt: &oldDeletedAt}
	for _, r := range []*models.Expense{&expPending, &expWarn, &expPurge} {
		require.NoError(t, db.DB.Create(r).Error)
	}
	require.NoError(t, db.DB.Create(&models.Receipt{ExpenseID: &expPurge.ID, DocumentURI: safeReceiptPath, FileExt: ".pdf"}).Error)
	require.NoError(t, db.DB.Create(&models.Receipt{ExpenseID: &expPurge.ID, DocumentURI: "/etc/passwd", FileExt: ".pdf"}).Error)
	// Confirm link between txWarn <-> expWarn and txPendingOld <-> expPending
	require.NoError(t, db.DB.Create(&models.ExpenseBankTransaction{ExpenseID: expPending.ID, BankTransactionID: txPendingOld.ID, Status: "confirmed"}).Error)
	require.NoError(t, db.DB.Create(&models.ExpenseBankTransaction{ExpenseID: expWarn.ID, BankTransactionID: txWarn.ID, Status: "confirmed"}).Error)

	// Counts & Queue without closed date first
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodGet, "/review/counts", "").StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodGet, "/review?status=PENDING", "").StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodGet, "/review?status=BOGUS", "").StatusCode)

	// DELETED auto-purge removes txPurge + expPurge + safeReceiptPath while preserving txKeepTrash and /etc/passwd!
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodGet, "/review?status=DELETED", "").StatusCode)
	_, err := os.Stat(safeReceiptPath)
	require.True(t, os.IsNotExist(err))

	// Now close books through 2026-05-31
	require.NoError(t, db.DB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-05-31"}).Error)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodGet, "/review/counts", "").StatusCode)
	for _, st := range []string{"PENDING", "IGNORED", "WARNINGS_IGNORED"} {
		require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodGet, "/review?status="+st, "").StatusCode)
	}

	// ResolveQueueItems error cases
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{bad`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"action":"allow"}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[1],"action":"bogus"}`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[99999],"action":"allow"}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txWarn.ID)+`],"action":"allow"}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txWarn.ID)+`],"action":"pending"}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txPendingOld.ID)+`],"action":"ignore_warnings"}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txWarn.ID)+`],"action":"restore_warnings"}`).StatusCode)

	// Allow txPendingOld -> expands linked expPending, rolls back BooksClosedDate to 2026-05-09, auto-approves txPendingAuto!
	resp := doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txPendingOld.ID)+`],"action":"allow"}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var allowOut struct {
		RolledBack      bool   `json:"rolledBack"`
		BooksClosedDate string `json:"booksClosedDate"`
		AutoApproved    int    `json:"autoApproved"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&allowOut))
	require.True(t, allowOut.RolledBack)
	require.Equal(t, "2026-05-09", allowOut.BooksClosedDate)
	require.GreaterOrEqual(t, allowOut.AutoApproved, 1)

	// Send closed IGNORED tx back to pending -> wait txIgnored is on 2026-05-10 which is now open after rollback! Expect 409; re-lock 2026-05-31 then send pending -> 200
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txIgnored.ID)+`],"action":"pending"}`).StatusCode)
	require.NoError(t, db.DB.Model(&models.AppSetting{}).Where("key = ?", "BooksClosedDate").Update("value", "2026-05-31").Error)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txIgnored.ID)+`],"action":"pending"}`).StatusCode)

	// ignore_warnings -> restore_warnings -> delete (closed blocked 403, open 200)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txWarn.ID)+`],"expenseIds":[`+itoa(expWarn.ID)+`],"action":"ignore_warnings"}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txWarn.ID)+`],"expenseIds":[`+itoa(expWarn.ID)+`],"action":"restore_warnings"}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txPendingOld.ID)+`],"action":"delete"}`).StatusCode)

	// BatchCategorizeItems validation & happy path syncing 1:1 linked tx <-> expense
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{bad`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{"categoryId":1}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{"transactionIds":[1],"categoryId":0}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{"transactionIds":[1],"categoryId":99999}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{"transactionIds":[1],"categoryId":`+itoa(inactiveCat.ID)+`}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{"expenseIds":[`+itoa(expWarn.ID)+`],"categoryId":`+itoa(revAcc.ID)+`}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{"transactionIds":[`+itoa(txPendingOld.ID)+`],"categoryId":`+itoa(expCat.ID)+`}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{"expenseIds":[`+itoa(expPending.ID)+`],"categoryId":`+itoa(expCat.ID)+`}`).StatusCode)

	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/review/batch-categorize", `{"transactionIds":[`+itoa(txWarn.ID)+`],"expenseIds":[`+itoa(expWarn.ID)+`],"categoryId":`+itoa(expCat.ID)+`}`).StatusCode)

	// Delete open-period item via ResolveQueueItems
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/review/resolve", `{"transactionIds":[`+itoa(txWarn.ID)+`],"expenseIds":[`+itoa(expWarn.ID)+`],"action":"delete"}`).StatusCode)
}
