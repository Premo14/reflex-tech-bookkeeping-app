package controllers

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
)

// magicBytes defines expected magic byte prefixes for non-container binary formats.
var magicBytes = map[string][][]byte{
	".png":  {{0x89, 0x50, 0x4E, 0x47}},
	".jpg":  {{0xFF, 0xD8, 0xFF}},
	".jpeg": {{0xFF, 0xD8, 0xFF}},
	".webp": {[]byte("RIFF")},
	".pdf":  {{0x25, 0x50, 0x44, 0x46}},
}

// validHEICBrands are ISO-BMFF major brands seen on real Apple/Android HEIC/HEIF captures.
var validHEICBrands = map[string]bool{
	"heic": true,
	"heix": true,
	"hevc": true,
	"hevx": true,
	"mif1": true,
	"msf1": true,
	"isom": true,
}

// isRasterImageHeader reports whether header begins with magic bytes for a valid raster image
// (JPEG, PNG, WebP, GIF, BMP, or TIFF). Real-world receipt files frequently carry a .jpg or .png
// extension regardless of whether the underlying image was encoded as JPEG, PNG, or WebP.
func isRasterImageHeader(header []byte) bool {
	if len(header) >= 3 && bytes.HasPrefix(header, []byte{0xFF, 0xD8, 0xFF}) {
		return true // JPEG
	}
	if len(header) >= 4 && bytes.HasPrefix(header, []byte{0x89, 0x50, 0x4E, 0x47}) {
		return true // PNG
	}
	if len(header) >= 12 && bytes.Equal(header[0:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WEBP")) {
		return true // WebP
	}
	if len(header) >= 6 && (bytes.HasPrefix(header, []byte("GIF87a")) || bytes.HasPrefix(header, []byte("GIF89a"))) {
		return true // GIF
	}
	if len(header) >= 2 && bytes.HasPrefix(header, []byte{0x42, 0x4D}) {
		return true // BMP
	}
	if len(header) >= 4 && (bytes.HasPrefix(header, []byte{0x49, 0x49, 0x2A, 0x00}) || bytes.HasPrefix(header, []byte{0x4D, 0x4D, 0x00, 0x2A})) {
		return true // TIFF
	}
	return false
}

// validateMIME checks the first 24 bytes of a file against expected magic headers
// without loading large uploads into memory.
func validateMIME(path string, ext string) error {
	var sig [][]byte
	if ext != ".heic" {
		var ok bool
		sig, ok = magicBytes[ext]
		if !ok {
			return fmt.Errorf("unsupported file type")
		}
	}

	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("cannot read file for MIME validation")
	}
	defer f.Close()

	var buf [24]byte
	n, readErr := io.ReadFull(f, buf[:])
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		return fmt.Errorf("cannot read file for MIME validation")
	}
	header := buf[:n]

	if ext == ".heic" {
		// ISO Base Media File Format: bytes 4..7 == "ftyp" and bytes 8..11 == major brand.
		if len(header) < 12 {
			return fmt.Errorf("file too small to validate MIME type")
		}
		if bytes.Equal(header[4:8], []byte("ftyp")) && validHEICBrands[string(header[8:12])] {
			return nil
		}
		return fmt.Errorf("file does not match expected format for %s", ext)
	}

	// For standard raster image extensions (.jpg, .jpeg, .png, .webp), accept any valid
	// raster image magic bytes (JPEG, PNG, WebP, etc.) since saved receipt images often
	// have a .jpg extension when encoded as WebP or PNG.
	if ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp" {
		if len(header) < 3 {
			return fmt.Errorf("file too small to validate MIME type")
		}
		if isRasterImageHeader(header) {
			return nil
		}
		return fmt.Errorf("file does not match expected format for %s", ext)
	}

	if len(header) < len(sig[0]) {
		return fmt.Errorf("file too small to validate MIME type")
	}
	for _, s := range sig {
		if len(header) >= len(s) && bytes.HasPrefix(header, s) {
			return nil
		}
	}
	return fmt.Errorf("file does not match expected format for %s", ext)
}

// UploadFile receives a file from the frontend and saves it to the inbox.
// Bank statements (.ofx/.qfx/.qbo) are processed immediately without queuing.
// Receipts (.jpg/.png/.webp/.heic/.pdf) are placed in a sequential queue so bulk uploads
// are processed one at a time by the local AI.
func UploadFile(c fiber.Ctx) error {
	file, err := c.FormFile("file")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "No file uploaded"})
	}

	// Enforce max upload size to prevent DoS (20 MB = 20*1024*1024)
	const maxUploadSize int64 = 20 * 1024 * 1024
	if file.Size > maxUploadSize {
		return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{
			"error": "File too large. Maximum upload size is 20 MB.",
		})
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))

	if !constants.IsAllowedReceiptExt(ext) && !constants.IsAllowedBankStatementExt(ext) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Unsupported file type"})
	}

	safeFileName := fmt.Sprintf("%d%s", time.Now().UnixNano(), ext)
	savePath := filepath.Join(constants.GetInboxPath(), safeFileName)

	if err := c.SaveFile(file, savePath); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save file"})
	}
	// Validate the saved file's magic bytes to reject disguised files (skip text bank statement formats)
	if ext != ".ofx" && ext != ".qfx" && ext != ".qbo" && ext != ".csv" && ext != ".xlsx" {
		if err := validateMIME(savePath, ext); err != nil {
			os.Remove(savePath)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "File content does not match extension"})
		}
	} else if ext == ".xlsx" {
		f, openErr := os.Open(savePath)
		if openErr != nil {
			os.Remove(savePath)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid .xlsx file"})
		}
		var sig [4]byte
		n, _ := io.ReadFull(f, sig[:])
		_ = f.Close()
		if n < 4 || !bytes.Equal(sig[:4], []byte{0x50, 0x4B, 0x03, 0x04}) {
			os.Remove(savePath)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid .xlsx file"})
		}
	}
	_ = os.Chmod(savePath, 0644)

	// Bank statements (.ofx/.qfx/.qbo/.csv/.xlsx) do not go to the AI and must be processed immediately.
	if constants.IsAllowedBankStatementExt(ext) {
		res, parseErr := utils.ProcessBankStatementImmediate(savePath)
		if parseErr != nil {
			return c.Status(fiber.StatusUnprocessableEntity).JSON(fiber.Map{
				"status": "error",
				"error":  parseErr.Error(),
			})
		}
		resp := fiber.Map{
			"status": "success",
			"queued": false,
		}
		if res != nil {
			resp["imported"] = res.Imported
			resp["skippedDuplicates"] = res.SkippedDuplicates
			resp["statementId"] = res.StatementID
			resp["accountId"] = res.AccountID
			resp["accountName"] = res.AccountName
			resp["needsColumnMapping"] = res.NeedsColumnMapping
			if len(res.PreviewHeaders) > 0 {
				resp["previewHeaders"] = res.PreviewHeaders
			}
			if len(res.SampleRows) > 0 {
				resp["sampleRows"] = res.SampleRows
			}
		}
		return c.Status(fiber.StatusOK).JSON(resp)
	}

	// Receipts need the local AI. Enqueue them sequentially so bulk uploads process one at a time.
	queued := false
	batchGroupID := strings.TrimSpace(c.FormValue("batchGroupId"))
	docType := strings.ToUpper(strings.TrimSpace(c.FormValue("documentType")))
	if docType != "RECEIPT" && docType != "VENDOR_BILL" && docType != "OTHER" {
		docType = "RECEIPT"
	}
	if constants.IsAllowedReceiptExt(ext) {
		if batchGroupID != "" {
			utils.RegisterFileBatchGroup(savePath, batchGroupID)
		}
		utils.RegisterFileMeta(savePath, file.Filename, docType, file.Size)
		queued = utils.EnqueueOrMarkExtracting(savePath, file.Filename)
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":       "success",
		"queued":       queued,
		"batchGroupId": batchGroupID,
		"documentType": docType,
	})
}

// UploadReceiptToExpense allows manual attachment of a receipt file directly to an existing expense.
// Enforces 20MB max upload size and closed-period preflight on the target expense.
func UploadReceiptToExpense(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	expenseId := c.Params("id")
	if expenseId == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Missing expense ID"})
	}

	// Verify target expense exists and is not in a closed period before accepting file upload
	var expense models.Expense
	if err := db.DB.First(&expense, expenseId).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Expense not found"})
	}

	if utils.IsDateInClosedPeriod(expense.Timestamp) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Cannot attach a receipt to an expense in a closed accounting period.",
		})
	}

	file, err := c.FormFile("file")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "No file uploaded"})
	}

	// Enforce max upload size to prevent DoS (20 MB = 20*1024*1024)
	const maxUploadSize int64 = 20 * 1024 * 1024
	if file.Size > maxUploadSize {
		return c.Status(fiber.StatusRequestEntityTooLarge).JSON(fiber.Map{
			"error": "File too large. Maximum upload size is 20 MB.",
		})
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	if !constants.IsAllowedReceiptExt(ext) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Unsupported file type"})
	}

	nano := time.Now().UnixNano()
	safeFileName := fmt.Sprintf("%d%s", nano, ext)
	savePath := filepath.Join(constants.GetProcessedPath(), safeFileName)

	if err := c.SaveFile(file, savePath); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save file"})
	}
	// Validate magic bytes for image/PDF formats (text formats like OFX/QFX are skipped)
	if ext != ".ofx" && ext != ".qfx" && ext != ".qbo" {
		if err := validateMIME(savePath, ext); err != nil {
			os.Remove(savePath)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "File content does not match extension"})
		}
	}
	_ = os.Chmod(savePath, 0644)

	finalExt := ext
	if ext == ".heic" {
		finalExt = ".png"
		pngFileName := fmt.Sprintf("%d.png", nano)
		pngPath := filepath.Join(constants.GetProcessedPath(), pngFileName)
		// Validate HEIC magic bytes before attempting conversion to avoid wasting I/O on corrupt files
		if err := validateMIME(savePath, ".heic"); err != nil {
			os.Remove(savePath)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "File does not appear to be a valid HEIC image"})
		}
		if err := utils.ConvertHeicToPng(savePath, pngPath); err != nil {
			os.Remove(savePath)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to convert HEIC receipt to PNG"})
		}
		os.Remove(savePath)
		_ = os.Chmod(pngPath, 0644)
		safeFileName = pngFileName
		savePath = pngPath
	}

	// Generate hash of the actual file contents to prevent duplicates
	hashStr, err := utils.HashFile(savePath)
	if err != nil {
		os.Remove(savePath)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to hash file"})
	}

	var documentURI = filepath.Join(constants.GetProcessedPath(), safeFileName)

	// Check if this file was already uploaded to ANY active expense (global deduplication)
	var existingReceipt models.Receipt
	if err := db.DB.Preload("Expense").
		Joins("JOIN expenses ON expenses.id = receipts.expense_id").
		Where("receipts.file_hash = ? AND expenses.deleted_at IS NULL AND COALESCE(expenses.review_status, '') != 'DELETED'", hashStr).
		First(&existingReceipt).Error; err == nil {
		allowDuplicate := c.FormValue("allowDuplicate") == "true"
		if !allowDuplicate {
			// Duplicate found and bypass not requested
			os.Remove(savePath) // Cleanup the duplicate file
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"error":           "Duplicate receipt",
				"existingExpense": existingReceipt.Expense,
			})
		}
		// If allowDuplicate is true, use the existing file and delete the new temporary copy
		os.Remove(savePath)
		documentURI = existingReceipt.DocumentURI
	}

	docType := strings.ToUpper(strings.TrimSpace(c.FormValue("documentType")))
	if docType != "RECEIPT" && docType != "VENDOR_BILL" && docType != "OTHER" {
		docType = "RECEIPT"
	}
	receipt := models.Receipt{
		ExpenseID:        &expense.ID,
		DocumentURI:      documentURI,
		FileExt:          finalExt,
		FileHash:         hashStr,
		OriginalFilename: file.Filename,
		DocumentType:     docType,
		ExtractionStatus: "APPROVED",
		ConfidenceScore:  1.0,
		UploadedBy:       "Owner",
		FileSizeBytes:    file.Size,
	}

	if err := db.DB.Create(&receipt).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create receipt record"})
	}

	// Optional: run AI line-item extraction on the attached receipt and stitch into the target expense
	if c.Query("extractLineItems") == "true" || c.FormValue("extractLineItems") == "true" {
		_ = utils.ExtractAndStitchReceiptIntoExpense(documentURI, &receipt, &expense)
		db.DB.Preload("LineItems.ChartAccount").Preload("Receipts").First(&expense, expense.ID)
	}

	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"receipt": receipt,
	})
}

// DeleteReceipt removes a receipt record and deletes the physical file from the processed folder
// only if no other receipts are referencing the same physical file.
func DeleteReceipt(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}

	id := c.Params("id")
	if id == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Missing receipt ID"})
	}

	var receipt models.Receipt
	if err := db.DB.First(&receipt, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Receipt not found"})
	}

	if receipt.ExpenseID != nil {
		var exp models.Expense
		if err := db.DB.First(&exp, *receipt.ExpenseID).Error; err == nil {
			if utils.IsDateInClosedPeriod(exp.Timestamp) {
				return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
					"error": "Cannot delete a receipt attached to an expense in a closed accounting period.",
				})
			}
		}
	}

	// Delete the DB record first
	if err := db.DB.Delete(&receipt).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete receipt record"})
	}

	// Check if any OTHER receipts are referencing the same physical file
	var count int64
	db.DB.Model(&models.Receipt{}).Where("document_uri = ?", receipt.DocumentURI).Count(&count)

	if count == 0 {
		// No other receipts reference this file, safe to delete.
		// Guard against path traversal: verify DocumentURI is within the processed directory.
		cleaned := filepath.Clean(receipt.DocumentURI)
		processedDir := constants.GetProcessedPath()
		if processedDir != "" {
			if cleaned != processedDir && !strings.HasPrefix(cleaned, processedDir+string(filepath.Separator)) {
				fmt.Printf("Warning: refusing to delete file outside processed dir: %s\n", receipt.DocumentURI)
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Receipt file path is invalid"})
			}
		}
		if err := os.Remove(receipt.DocumentURI); err != nil && !os.IsNotExist(err) {
			fmt.Printf("Warning: failed to delete physical file %s: %v\n", receipt.DocumentURI, err)
		}
	}

	events.Broadcast("EXPENSES_UPDATED", nil)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status": "success",
	})
}
