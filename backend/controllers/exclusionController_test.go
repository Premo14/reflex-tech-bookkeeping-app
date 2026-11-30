package controllers

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/stretchr/testify/require"
)

func TestExclusionAndBulkLifecycle(t *testing.T) {
	setupTestDB(t)
	defer teardownTestDB()

	origHost := constants.GetCurrentHostPath()
	_, _ = constants.SetDropboxLocation(t.TempDir())
	t.Cleanup(func() { _, _ = constants.SetDropboxLocation(origHost) })
	require.NoError(t, os.MkdirAll(constants.GetProcessedPath(), 0o755))

	safeFile := filepath.Join(constants.GetProcessedPath(), "perm-del.pdf")
	require.NoError(t, os.WriteFile(safeFile, []byte("pdf"), 0o644))

	checking := models.ChartAccount{Code: "1010", Name: "Checking", Type: "ASSET", Active: true}
	require.NoError(t, db.DB.Create(&checking).Error)
	require.NoError(t, db.DB.Create(&models.AppSetting{Key: "BooksClosedDate", Value: "2026-03-31"}).Error)

	dLocked := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	dOpen := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)

	txLocked := models.BankTransaction{FITID: "EX-L", Date: dLocked, Description: "LockedTx", Amount: models.NewMoney(-10.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED"}
	txOpen1 := models.BankTransaction{FITID: "EX-O1", Date: dOpen, Description: "OpenTx1", Amount: models.NewMoney(-25.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	txOpen2 := models.BankTransaction{FITID: "EX-O2", Date: dOpen, Description: "OpenTx2", Amount: models.NewMoney(-35.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED"}
	for _, r := range []*models.BankTransaction{&txLocked, &txOpen1, &txOpen2} {
		require.NoError(t, db.DB.Create(r).Error)
	}

	expOpen1 := models.Expense{Timestamp: dOpen, Vendor: "OpenExp1", Amount: models.NewMoney(25.00), Tender: "card", AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	expLinkedLocked := models.Expense{Timestamp: dOpen, Vendor: "LinkedLocked", Amount: models.NewMoney(10.00), Tender: "card", AllocationStatus: "BALANCED", ReviewStatus: "APPROVED"}
	for _, r := range []*models.Expense{&expOpen1, &expLinkedLocked} {
		require.NoError(t, db.DB.Create(r).Error)
	}
	require.NoError(t, db.DB.Create(&models.Receipt{ExpenseID: &expOpen1.ID, DocumentURI: safeFile, FileExt: ".pdf"}).Error)
	require.NoError(t, db.DB.Create(&models.ExpenseBankTransaction{ExpenseID: expOpen1.ID, BankTransactionID: txOpen1.ID, Status: "confirmed"}).Error)
	require.NoError(t, db.DB.Create(&models.ExpenseBankTransaction{ExpenseID: expLinkedLocked.ID, BankTransactionID: txLocked.ID, Status: "confirmed"}).Error)

	app := buildReviewExclusionApp()

	// Preview checks (bad input, direct locked, linked locked, unlocked)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/preview", `{"type":"bad","id":1}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/preview", `{"type":"transaction","id":0}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/exclude/preview", `{"type":"transaction","id":`+itoa(txLocked.ID)+`}`).StatusCode)
	respLinked := doJSONReq(t, app, http.MethodPost, "/exclude/preview", `{"type":"expense","id":`+itoa(expLinkedLocked.ID)+`}`)
	require.Equal(t, http.StatusOK, respLinked.StatusCode)
	var prevOut struct {
		Blocked bool `json:"blocked"`
	}
	require.NoError(t, json.NewDecoder(respLinked.Body).Decode(&prevOut))
	require.True(t, prevOut.Blocked)

	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/bulk-preview", `{bad`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/bulk-preview", `{"items":[]}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/bulk-preview", `{"items":[{"type":"bad","id":1}]}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/bulk-preview", `{"items":[{"type":"expense","id":0}]}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/exclude/bulk-preview", `{"items":[{"type":"expense","id":`+itoa(expLinkedLocked.ID)+`}]}`).StatusCode)

	// ExcludeItem validation & lifecycle
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude", `{"type":"transaction","id":`+itoa(txOpen2.ID)+`,"reason":"BAD"}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude", `{"type":"transaction","id":`+itoa(txOpen2.ID)+`,"reason":"OTHER"}`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/exclude", `{"type":"transaction","id":99999,"reason":"DUPLICATE"}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/exclude", `{"type":"transaction","id":`+itoa(txLocked.ID)+`,"reason":"DUPLICATE"}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/exclude", `{"type":"transaction","id":`+itoa(txOpen1.ID)+`,"reason":"DUPLICATE","unlinkOnly":true}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/exclude", `{"type":"transaction","id":`+itoa(txOpen1.ID)+`,"reason":"DUPLICATE"}`).StatusCode)

	// Unit check resolveError.Error() + locked restore branches
	require.Equal(t, "boom", (&resolveError{status: 400, msg: "boom"}).Error())

	txLockedIgnored := models.BankTransaction{FITID: "EX-LI", Date: dLocked, Description: "LockedIgn", Amount: models.NewMoney(-15.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "IGNORED"}
	txLockedDeleted := models.BankTransaction{FITID: "EX-LD", Date: dLocked, Description: "LockedDel", Amount: models.NewMoney(-16.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "DELETED"}
	expLockedDeleted := models.Expense{Timestamp: dLocked, Vendor: "LockedDelExp", Amount: models.NewMoney(16.00), Tender: "card", AllocationStatus: "UNLINKED", ReviewStatus: "DELETED"}
	require.NoError(t, db.DB.Create(&txLockedIgnored).Error)
	require.NoError(t, db.DB.Create(&txLockedDeleted).Error)
	require.NoError(t, db.DB.Create(&expLockedDeleted).Error)

	// RestoreItem (bad json, not found, conflict, locked, success)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/restore", `{bad`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/exclude/restore", `{"type":"transaction","id":99999}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/exclude/restore", `{"type":"transaction","id":`+itoa(txOpen2.ID)+`}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/exclude/restore", `{"type":"transaction","id":`+itoa(txLockedIgnored.ID)+`}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/exclude/restore", `{"type":"transaction","id":`+itoa(txOpen1.ID)+`}`).StatusCode)

	txUnrelated := models.BankTransaction{FITID: "EX-UNR", Date: dOpen, Description: "UnrelatedTx", Amount: models.NewMoney(-77.00), TransactionType: "DEBIT", ChartAccountID: &checking.ID, AllocationStatus: "UNLINKED", ReviewStatus: "APPROVED"}
	require.NoError(t, db.DB.Create(&txUnrelated).Error)

	// ExcludeBulk + RestoreBulk
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/bulk", `{bad`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/bulk", `{"items":[],"reason":"PERSONAL"}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`}],"reason":"OTHER"}`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/exclude/bulk", `{"items":[{"type":"transaction","id":99999}],"reason":"PERSONAL"}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/exclude/bulk", `{"items":[{"type":"transaction","id":`+itoa(txLocked.ID)+`}],"reason":"PERSONAL"}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/exclude/bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`},{"type":"expense","id":`+itoa(expOpen1.ID)+`}],"reason":"PERSONAL"}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/exclude/bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`}],"reason":"ERROR"}`).StatusCode)

	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/exclude/restore-bulk", `{bad`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/exclude/restore-bulk", `{"items":[{"type":"transaction","id":99999}]}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/exclude/restore-bulk", `{"items":[{"type":"transaction","id":`+itoa(txLockedIgnored.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/exclude/restore-bulk", `{"items":[{"type":"transaction","id":`+itoa(txUnrelated.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/exclude/restore-bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`},{"type":"expense","id":`+itoa(expOpen1.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/exclude/bulk", `{"items":[{"type":"transaction","id":`+itoa(txUnrelated.ID)+`}],"reason":"DUPLICATE","unlinkOnly":true}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/exclude/restore-bulk", `{"items":[{"type":"transaction","id":`+itoa(txUnrelated.ID)+`}]}`).StatusCode)

	// DeleteBulk -> RestoreDeletedBulk -> DeleteBulk -> MoveDeletedToExcludedBulk -> DeleteBulk -> DeletePermanentBulk
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/delete/bulk", `{bad`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/delete/bulk", `{"items":[]}`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/delete/bulk", `{"items":[{"type":"transaction","id":99999}]}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/delete/bulk", `{"items":[{"type":"transaction","id":`+itoa(txLocked.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/delete/bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`},{"type":"expense","id":`+itoa(expOpen1.ID)+`}]}`).StatusCode)

	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/delete/restore-bulk", `{bad`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/delete/restore-bulk", `{"items":[{"type":"transaction","id":99999}]}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/delete/restore-bulk", `{"items":[{"type":"transaction","id":`+itoa(txLockedDeleted.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/delete/restore-bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen1.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/delete/restore-bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`},{"type":"expense","id":`+itoa(expOpen1.ID)+`}]}`).StatusCode)

	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/delete/bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`},{"type":"expense","id":`+itoa(expOpen1.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/delete/move-excluded-bulk", `{bad`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/delete/move-excluded-bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`}],"reason":"BOGUS"}`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/delete/move-excluded-bulk", `{"items":[{"type":"transaction","id":99999}]}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/delete/move-excluded-bulk", `{"items":[{"type":"expense","id":`+itoa(expLockedDeleted.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusConflict, doJSONReq(t, app, http.MethodPost, "/delete/move-excluded-bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen1.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/delete/move-excluded-bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen2.ID)+`},{"type":"expense","id":`+itoa(expOpen1.ID)+`}]}`).StatusCode)

	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/delete/permanent-bulk", `{bad`).StatusCode)
	require.Equal(t, http.StatusBadRequest, doJSONReq(t, app, http.MethodPost, "/delete/permanent-bulk", `{"items":[]}`).StatusCode)
	require.Equal(t, http.StatusForbidden, doJSONReq(t, app, http.MethodPost, "/delete/permanent-bulk", `{"items":[{"type":"transaction","id":`+itoa(txLocked.ID)+`}]}`).StatusCode)
	require.Equal(t, http.StatusNotFound, doJSONReq(t, app, http.MethodPost, "/delete/permanent-bulk", `{"items":[{"type":"expense","id":99999}]}`).StatusCode)
	require.Equal(t, http.StatusOK, doJSONReq(t, app, http.MethodPost, "/delete/permanent-bulk", `{"items":[{"type":"transaction","id":`+itoa(txOpen1.ID)+`},{"type":"expense","id":`+itoa(expOpen1.ID)+`}]}`).StatusCode)

	_, err := os.Stat(safeFile)
	require.True(t, os.IsNotExist(err))
}
