package controllers

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"

	"github.com/gofiber/fiber/v3"
)

type DocumentVaultItem struct {
	Source           string    `json:"source"` // "receipt" | "statement" | "w9"
	ID               uint      `json:"id"`
	Filename         string    `json:"filename"`
	DocumentURI      string    `json:"documentUri"`
	FileExt          string    `json:"fileExt"`
	FileSizeBytes    int64     `json:"fileSizeBytes"`
	DocumentType     string    `json:"documentType"`
	Status           string    `json:"status"`
	ConfidenceScore  float64   `json:"confidenceScore"`
	RawExtractedJSON string    `json:"rawExtractedJson,omitempty"`
	Tags             string    `json:"tags,omitempty"`
	UploadedBy       string    `json:"uploadedBy"`
	LinkedEntityType string    `json:"linkedEntityType"` // "expense" | "account" | "vendor"
	LinkedEntityID   uint      `json:"linkedEntityId"`
	LinkedLabel      string    `json:"linkedLabel"`
	CreatedAt        time.Time `json:"createdAt"`
}

func safeDocumentImageURI(rawURI string) string {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" || trimmed == "." || trimmed == "/" {
		return ""
	}
	base := filepath.Base(trimmed)
	if base == "" || base == "." || base == "/" {
		return ""
	}
	return "/api/images/" + base
}

// GetDocuments lists unified receipts, bank statements, and vendor W-9 documents across the vault.
func GetDocuments(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	qFilter := strings.ToLower(strings.TrimSpace(c.Query("q")))
	docTypeFilter := strings.ToUpper(strings.TrimSpace(c.Query("documentType")))
	statusFilter := strings.ToUpper(strings.TrimSpace(c.Query("status")))
	tagFilter := strings.ToLower(strings.TrimSpace(c.Query("tag")))
	startStr := strings.TrimSpace(c.Query("startDate"))
	endStr := strings.TrimSpace(c.Query("endDate"))

	var startTime, endTime *time.Time
	if startStr != "" {
		if t, err := parseDateFlexible(startStr); err == nil {
			s := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			startTime = &s
		}
	}
	if endStr != "" {
		if t, err := parseDateFlexible(endStr); err == nil {
			e := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, time.UTC)
			endTime = &e
		}
	}

	var items []DocumentVaultItem

	// 1. Receipts (joined to non-deleted Expenses)
	var receipts []models.Receipt
	if db.DB.Migrator().HasTable(&models.Receipt{}) {
		db.DB.Preload("Expense").Order("created_at DESC, id DESC").Find(&receipts)
		for _, rec := range receipts {
			if rec.Expense != nil && (rec.Expense.DeletedAt != nil || strings.EqualFold(rec.Expense.ReviewStatus, "DELETED")) {
				continue
			}
			docType := strings.ToUpper(strings.TrimSpace(rec.DocumentType))
			if docType == "" {
				docType = "RECEIPT"
			}
			status := strings.ToUpper(strings.TrimSpace(rec.ExtractionStatus))
			if status == "" {
				status = "NEEDS_REVIEW"
			}
			fname := strings.TrimSpace(rec.OriginalFilename)
			if fname == "" {
				fname = filepath.Base(rec.DocumentURI)
			}
			linkedID := uint(0)
			linkedLabel := "Unlinked Receipt"
			if rec.Expense != nil {
				linkedID = rec.Expense.ID
				vendor := strings.TrimSpace(rec.Expense.Vendor)
				if vendor == "" {
					vendor = rec.Expense.Description
				}
				if rec.Expense.RecordType == "BILL" {
					docType = rec.DocumentType
					if docType == "" || docType == "RECEIPT" {
						docType = "VENDOR_BILL"
					}
				}
				linkedLabel = fmt.Sprintf("%s ($%.2f)", vendor, rec.Expense.Amount.Dollars())
			} else if rec.ExpenseID != nil {
				linkedID = *rec.ExpenseID
			}
			uploadedBy := strings.TrimSpace(rec.UploadedBy)
			if uploadedBy == "" {
				uploadedBy = "Owner"
			}
			items = append(items, DocumentVaultItem{
				Source:           "receipt",
				ID:               rec.ID,
				Filename:         fname,
				DocumentURI:      safeDocumentImageURI(rec.DocumentURI),
				FileExt:          rec.FileExt,
				FileSizeBytes:    rec.FileSizeBytes,
				DocumentType:     docType,
				Status:           status,
				ConfidenceScore:  rec.ConfidenceScore,
				RawExtractedJSON: rec.RawExtractedJSON,
				Tags:             rec.Tags,
				UploadedBy:       uploadedBy,
				LinkedEntityType: "expense",
				LinkedEntityID:   linkedID,
				LinkedLabel:      linkedLabel,
				CreatedAt:        rec.CreatedAt,
			})
		}
	}

	// 2. Bank Statements
	if db.DB.Migrator().HasTable(&models.BankStatement{}) {
		var statements []models.BankStatement
		db.DB.Preload("ChartAccount").Order("created_at DESC, id DESC").Find(&statements)
		for _, st := range statements {
			fname := filepath.Base(strings.TrimSpace(st.DocumentURI))
			if fname == "" || fname == "." {
				fname = fmt.Sprintf("statement_%d%s", st.ID, st.FileExt)
			}
			acctLabel := strings.TrimSpace(st.AccountID)
			if st.ChartAccount != nil {
				acctLabel = fmt.Sprintf("%s %s", st.ChartAccount.Code, st.ChartAccount.Name)
			}
			inst := strings.TrimSpace(st.Institution)
			if inst == "" {
				inst = "Bank Statement"
			}
			dateRange := ""
			if !st.StartDate.IsZero() || !st.EndDate.IsZero() {
				dateRange = fmt.Sprintf(" (%s – %s)", st.StartDate.Format("2006-01-02"), st.EndDate.Format("2006-01-02"))
			}
			linkedID := uint(0)
			if st.ChartAccountID != nil {
				linkedID = *st.ChartAccountID
			}
			items = append(items, DocumentVaultItem{
				Source:           "statement",
				ID:               st.ID,
				Filename:         fname,
				DocumentURI:      safeDocumentImageURI(st.DocumentURI),
				FileExt:          st.FileExt,
				DocumentType:     "STATEMENT",
				Status:           "LINKED",
				ConfidenceScore:  1.0,
				UploadedBy:       "Owner",
				LinkedEntityType: "account",
				LinkedEntityID:   linkedID,
				LinkedLabel:      strings.TrimSpace(inst + " " + acctLabel + dateRange),
				CreatedAt:        st.CreatedAt,
			})
		}
	}

	// 3. Vendor W-9 Documents
	if db.DB.Migrator().HasTable(&models.Vendor{}) {
		var vendors []models.Vendor
		db.DB.Where("COALESCE(w9_document_uri, '') != ''").Order("updated_at DESC, id DESC").Find(&vendors)
		for _, v := range vendors {
			ext := strings.ToLower(filepath.Ext(v.W9DocumentURI))
			fname := filepath.Base(strings.TrimSpace(v.W9DocumentURI))
			items = append(items, DocumentVaultItem{
				Source:           "w9",
				ID:               v.ID,
				Filename:         fname,
				DocumentURI:      safeDocumentImageURI(v.W9DocumentURI),
				FileExt:          ext,
				DocumentType:     "W9",
				Status:           "APPROVED",
				ConfidenceScore:  1.0,
				UploadedBy:       "Owner",
				LinkedEntityType: "vendor",
				LinkedEntityID:   v.ID,
				LinkedLabel:      v.Name,
				CreatedAt:        v.UpdatedAt,
			})
		}
	}

	filtered := make([]DocumentVaultItem, 0, len(items))
	for _, it := range items {
		if docTypeFilter != "" && docTypeFilter != "ALL" && it.DocumentType != docTypeFilter {
			continue
		}
		if statusFilter != "" && statusFilter != "ALL" && it.Status != statusFilter {
			continue
		}
		if tagFilter != "" {
			if !strings.Contains(strings.ToLower(it.Tags), tagFilter) {
				continue
			}
		}
		if qFilter != "" {
			haystack := strings.ToLower(it.Filename + " " + it.LinkedLabel + " " + it.Tags + " " + it.DocumentType)
			if !strings.Contains(haystack, qFilter) {
				continue
			}
		}
		if startTime != nil && it.CreatedAt.Before(*startTime) {
			continue
		}
		if endTime != nil && it.CreatedAt.After(*endTime) {
			continue
		}
		filtered = append(filtered, it)
	}

	sort.Slice(filtered, func(i, j int) bool {
		if !filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
		}
		return filtered[i].ID > filtered[j].ID
	})

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":    "success",
		"documents": filtered,
	})
}

// UpdateDocumentMeta updates tags or documentType on a vault document (currently receipt source).
func UpdateDocumentMeta(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	source := strings.ToLower(strings.TrimSpace(c.Params("source")))
	id := c.Params("id")
	if source != "receipt" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Only receipt documents support tag/type updates"})
	}

	var rec models.Receipt
	if err := db.DB.First(&rec, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Document not found"})
	}

	var req struct {
		Tags         *string `json:"tags"`
		DocumentType *string `json:"documentType"`
	}
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid update payload"})
	}

	if req.Tags != nil {
		rec.Tags = strings.TrimSpace(*req.Tags)
	}
	if req.DocumentType != nil {
		dt := strings.ToUpper(strings.TrimSpace(*req.DocumentType))
		switch dt {
		case "RECEIPT", "VENDOR_BILL", "STATEMENT", "W9", "OTHER":
			rec.DocumentType = dt
		default:
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid documentType"})
		}
	}

	if err := db.DB.Save(&rec).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update document metadata"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"receipt": rec,
	})
}
