package controllers

import (
	"net/http"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/stretchr/testify/require"
)

func TestDocumentVault_ListsReceiptsStatementsW9sAndUpdatesTags(t *testing.T) {
	app, byCode := setupSubledgerTestApp(t)
	app.Get("/api/documents", GetDocuments)
	app.Patch("/api/documents/:source/:id", UpdateDocumentMeta)

	expAcc := byCode["5120"].ID
	chkAcc := byCode["1010"].ID

	// 1. Seed Expense + Receipt with RawExtractedJSON, ConfidenceScore, Tags
	exp := models.Expense{
		Timestamp:        time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC),
		Vendor:           "Delta Airlines",
		Description:      "Flight to NYC",
		Amount:           models.NewMoney(450.00),
		CurrencyCode:     "USD",
		Tender:           "card",
		ChartAccountID:   &expAcc,
		ReviewStatus:     "APPROVED",
		AllocationStatus: "UNLINKED",
	}
	require.NoError(t, db.DB.Create(&exp).Error)

	rec := models.Receipt{
		ExpenseID:        &exp.ID,
		DocumentURI:      "/tmp/processed/101.pdf",
		FileExt:          ".pdf",
		FileHash:         "hash-101",
		OriginalFilename: "delta-receipt.pdf",
		DocumentType:     "RECEIPT",
		ExtractionStatus: "NEEDS_REVIEW",
		RawExtractedJSON: `{"vendor":"Delta Airlines","amount":450}`,
		ConfidenceScore:  0.92,
		Tags:             "travel,q1",
		UploadedBy:       "Owner",
		FileSizeBytes:    2048,
	}
	require.NoError(t, db.DB.Create(&rec).Error)

	// 2. Seed BankStatement
	stmt := models.BankStatement{
		DocumentURI:    "/tmp/processed/chase-apr.ofx",
		FileExt:        ".ofx",
		AccountID:      "CHK-9911",
		Institution:    "Chase Bank",
		StartDate:      time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
		EndDate:        time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC),
		ChartAccountID: &chkAcc,
	}
	require.NoError(t, db.DB.Create(&stmt).Error)

	// 3. Seed Vendor with W9DocumentURI
	vendor := models.Vendor{
		Name:          "Acme Consultant",
		W9DocumentURI: "/tmp/processed/w9-acme.pdf",
	}
	require.NoError(t, db.DB.Create(&vendor).Error)

	// GET /api/documents returns all 3 items
	st, allRes := doSubledgerJSONReq(t, app, http.MethodGet, "/api/documents", nil)
	require.Equal(t, http.StatusOK, st)
	docs := allRes["documents"].([]interface{})
	require.Len(t, docs, 3)

	// ?documentType=W9 returns 1 item with sanitized /api/images/ basename URI
	st, w9Res := doSubledgerJSONReq(t, app, http.MethodGet, "/api/documents?documentType=W9", nil)
	require.Equal(t, http.StatusOK, st)
	w9Docs := w9Res["documents"].([]interface{})
	require.Len(t, w9Docs, 1)
	require.Equal(t, "/api/images/w9-acme.pdf", w9Docs[0].(map[string]interface{})["documentUri"])

	// ?tag=travel returns 1 item
	st, tagRes := doSubledgerJSONReq(t, app, http.MethodGet, "/api/documents?tag=travel", nil)
	require.Equal(t, http.StatusOK, st)
	require.Len(t, tagRes["documents"].([]interface{}), 1)

	// PATCH /api/documents/receipt/:id updates tags and documentType to VENDOR_BILL
	st, patchRes := doSubledgerJSONReq(t, app, http.MethodPatch, "/api/documents/receipt/"+itoa(rec.ID), map[string]interface{}{
		"tags":         "travel,airfare",
		"documentType": "VENDOR_BILL",
	})
	require.Equal(t, http.StatusOK, st)
	updatedRec := patchRes["receipt"].(map[string]interface{})
	require.Equal(t, "travel,airfare", updatedRec["tags"])
	require.Equal(t, "VENDOR_BILL", updatedRec["documentType"])
}
