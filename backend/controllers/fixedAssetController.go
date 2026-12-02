package controllers

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// GetFixedAssets lists all fixed assets along with Book/Tax depreciation entries and aggregate Form 4562 totals.
func GetFixedAssets(c fiber.Ctx) error {
	var assets []models.FixedAsset
	if err := db.DB.Preload("AssetAccount").Preload("AccumDeprAccount").Preload("DeprExpenseAccount").
		Preload("DepreciationEntries", func(db *gorm.DB) *gorm.DB {
			return db.Order("period_end_date ASC, id ASC")
		}).
		Order("placed_in_service_date DESC, id DESC").
		Find(&assets).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	var totalCostCents, totalBookAccumCents, totalTaxAccumCents int64
	for _, a := range assets {
		if a.Status != "DISPOSED" {
			totalCostCents += a.CostBasis.Cents
			totalBookAccumCents += a.AccumulatedBookDepr.Cents
			totalTaxAccumCents += a.AccumulatedTaxDepr.Cents
		}
	}

	return c.JSON(fiber.Map{
		"assets": assets,
		"summary": fiber.Map{
			"totalCostBasis":      models.Money{Cents: totalCostCents},
			"accumulatedBookDepr": models.Money{Cents: totalBookAccumCents},
			"accumulatedTaxDepr":  models.Money{Cents: totalTaxAccumCents},
			"netBookValue":        models.Money{Cents: totalCostCents - totalBookAccumCents},
		},
	})
}

// CreateFixedAsset registers a capital asset in the Fixed Asset Register (optionally capitalizing from an expense).
func CreateFixedAsset(c fiber.Ctx) error {
	var req struct {
		AssetCode             string       `json:"assetCode"`
		Name                  string       `json:"name"`
		AssetClass            string       `json:"assetClass"`
		SourceExpenseID       *uint        `json:"sourceExpenseId"`
		PurchaseDate          string       `json:"purchaseDate"`
		PlacedInServiceDate   string       `json:"placedInServiceDate"`
		CostBasis             models.Money `json:"costBasis"`
		SalvageValue          models.Money `json:"salvageValue"`
		BookMethod            string       `json:"bookMethod"`
		BookUsefulLifeMonths  int          `json:"bookUsefulLifeMonths"`
		TaxMethod             string       `json:"taxMethod"`
		Section179Amount      models.Money `json:"section179Amount"`
		BonusDeprPct          float64      `json:"bonusDeprPct"`
		AssetAccountID        uint         `json:"assetAccountId"`
		AccumDeprAccountID    uint         `json:"accumDeprAccountId"`
		DeprExpenseAccountID  uint         `json:"deprExpenseAccountId"`
		CapitalizeFromExpense bool         `json:"capitalizeFromExpense"`
		SourceExpenseAccID    uint         `json:"sourceExpenseAccountId"`
		Notes                 string       `json:"notes"`
	}
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || req.CostBasis.Cents <= 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "name and positive costBasis are required"})
	}

	purchDate := time.Now().UTC()
	if strings.TrimSpace(req.PurchaseDate) != "" {
		p, err := parseDateFlexible(req.PurchaseDate)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid purchaseDate"})
		}
		purchDate = p
	}
	pisDate := purchDate
	if strings.TrimSpace(req.PlacedInServiceDate) != "" {
		p, err := parseDateFlexible(req.PlacedInServiceDate)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid placedInServiceDate"})
		}
		pisDate = p
	}
	if utils.IsDateInClosedPeriod(purchDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot register fixed asset in a closed accounting period"})
	}

	sys := utils.LoadSystemAccountIDs(db.DB)
	assetAccID := req.AssetAccountID
	if assetAccID == 0 {
		if acc, ok := sys.ByCode["1300"]; ok {
			assetAccID = acc.ID
		}
	}
	accumAccID := req.AccumDeprAccountID
	if accumAccID == 0 {
		if acc, ok := sys.ByCode["1350"]; ok {
			accumAccID = acc.ID
		}
	}
	deprExpID := req.DeprExpenseAccountID
	if deprExpID == 0 {
		if acc, ok := sys.ByCode["5720"]; ok {
			deprExpID = acc.ID
		}
	}
	if assetAccID == 0 || accumAccID == 0 || deprExpID == 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Missing 1300/1350/5720 Fixed Asset GL accounts"})
	}

	usefulMonths := req.BookUsefulLifeMonths
	if usefulMonths <= 0 {
		usefulMonths = 60
	}
	bookMethod := strings.ToUpper(strings.TrimSpace(req.BookMethod))
	if bookMethod != "DOUBLE_DECLINING" {
		bookMethod = "STRAIGHT_LINE"
	}
	taxMethod := strings.ToUpper(strings.TrimSpace(req.TaxMethod))
	if taxMethod == "" {
		taxMethod = "MACRS_5YR"
	}
	assetClass := strings.ToUpper(strings.TrimSpace(req.AssetClass))
	if assetClass == "" {
		assetClass = "EQUIPMENT"
	}
	code := strings.TrimSpace(req.AssetCode)
	if code == "" {
		var count int64
		db.DB.Model(&models.FixedAsset{}).Count(&count)
		code = fmt.Sprintf("FA-%04d", count+1)
	}

	var asset models.FixedAsset
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		asset = models.FixedAsset{
			AssetCode:            code,
			Name:                 req.Name,
			AssetClass:           assetClass,
			SourceExpenseID:      req.SourceExpenseID,
			PurchaseDate:         purchDate,
			PlacedInServiceDate:  pisDate,
			CostBasis:            req.CostBasis.Abs(),
			SalvageValue:         req.SalvageValue.Abs(),
			BookMethod:           bookMethod,
			BookUsefulLifeMonths: usefulMonths,
			TaxMethod:            taxMethod,
			Section179Amount:     req.Section179Amount.Abs(),
			BonusDeprPct:         req.BonusDeprPct,
			AssetAccountID:       assetAccID,
			AccumDeprAccountID:   accumAccID,
			DeprExpenseAccountID: deprExpID,
			Status:               "ACTIVE",
			Notes:                strings.TrimSpace(req.Notes),
		}
		if err := tx.Create(&asset).Error; err != nil {
			return err
		}

		if req.CapitalizeFromExpense {
			creditAccID := req.SourceExpenseAccID
			if creditAccID == 0 && req.SourceExpenseID != nil && *req.SourceExpenseID > 0 {
				var srcExp models.Expense
				if err := tx.Preload("LineItems").First(&srcExp, *req.SourceExpenseID).Error; err == nil {
					if srcExp.ChartAccountID != nil {
						creditAccID = *srcExp.ChartAccountID
					} else if len(srcExp.LineItems) > 0 && srcExp.LineItems[0].ChartAccountID != nil {
						creditAccID = *srcExp.LineItems[0].ChartAccountID
					}
				}
			}
			if creditAccID == 0 {
				creditAccID = sys.CheckingID
			}
			if creditAccID != assetAccID && creditAccID > 0 {
				aid := asset.ID
				je := models.JournalEntry{
					EntryNumber: fmt.Sprintf("JE-CAPEX-%d", asset.ID),
					EntryDate:   purchDate,
					Memo:        fmt.Sprintf("Capitalize Fixed Asset — %s (%s)", asset.Name, asset.AssetCode),
					SourceType:  "DEPRECIATION",
					SourceID:    &aid,
					BasisScope:  "ACCRUAL_ONLY",
					IsAdjusting: true,
					Status:      "POSTED",
					Lines: []models.JournalLine{
						{
							LineOrder:      0,
							ChartAccountID: assetAccID,
							Debit:          asset.CostBasis,
							Description:    fmt.Sprintf("Capitalize %s", asset.Name),
						},
						{
							LineOrder:      1,
							ChartAccountID: creditAccID,
							Credit:         asset.CostBasis,
							Description:    fmt.Sprintf("Reclassify Purchase to Fixed Asset — %s", asset.Name),
						},
					},
				}
				if err := tx.Create(&je).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("AssetAccount").Preload("AccumDeprAccount").Preload("DeprExpenseAccount").First(&asset, asset.ID)
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.Status(http.StatusCreated).JSON(fiber.Map{"asset": asset})
}

// PostMonthlyAssetDepreciation posts Book & Tax monthly depreciation up through throughDate.
func PostMonthlyAssetDepreciation(c fiber.Ctx) error {
	throughStr := strings.TrimSpace(c.Query("throughDate"))
	var req struct {
		ThroughDate string `json:"throughDate"`
	}
	_ = c.Bind().Body(&req)
	if throughStr == "" {
		throughStr = strings.TrimSpace(req.ThroughDate)
	}
	throughDate := time.Now().UTC()
	if throughStr != "" {
		parsed, err := parseDateFlexible(throughStr)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid throughDate"})
		}
		throughDate = parsed
	}
	if utils.IsDateInClosedPeriod(throughDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot post depreciation in a closed accounting period"})
	}

	count, bookCents, taxCents, err := utils.PostMonthlyDepreciation(db.DB, throughDate)
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	events.Broadcast("SUMMARY_UPDATED", nil)
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	return c.JSON(fiber.Map{
		"status":         "success",
		"throughDate":    throughDate.Format("2006-01-02"),
		"entriesPosted":  count,
		"totalBookDepr":  models.Money{Cents: bookCents},
		"totalTaxDepr":   models.Money{Cents: taxCents},
	})
}

// DisposeFixedAssetHandler disposes/retires a fixed asset and posts gain/loss JE.
func DisposeFixedAssetHandler(c fiber.Ctx) error {
	id := c.Params("id")
	var req struct {
		DisposalDate     string       `json:"disposalDate"`
		Proceeds         models.Money `json:"proceeds"`
		DepositAccountID uint         `json:"depositAccountId"`
	}
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	disposalDate := time.Now().UTC()
	if strings.TrimSpace(req.DisposalDate) != "" {
		parsed, err := parseDateFlexible(req.DisposalDate)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid disposalDate"})
		}
		disposalDate = parsed
	}

	var existing models.FixedAsset
	if err := db.DB.First(&existing, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Fixed asset not found"})
	}

	updated, err := utils.DisposeFixedAsset(db.DB, existing.ID, disposalDate, req.Proceeds, req.DepositAccountID)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "CLOSED_PERIOD") {
			status = http.StatusForbidden
		}
		return c.Status(status).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("AssetAccount").Preload("AccumDeprAccount").Preload("DeprExpenseAccount").First(updated, updated.ID)
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "asset": updated})
}

// ReverseAssetDepreciationHandler reverses a POSTED depreciation entry inside an open period.
func ReverseAssetDepreciationHandler(c fiber.Ctx) error {
	idStr := c.Params("entryId")
	var existing models.FixedAssetDepreciationEntry
	if err := db.DB.First(&existing, idStr).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Depreciation entry not found"})
	}
	rev, rErr := utils.ReverseDepreciationEntry(db.DB, existing.ID)
	if rErr != nil {
		status := http.StatusBadRequest
		if strings.Contains(rErr.Error(), "CLOSED_PERIOD") {
			status = http.StatusForbidden
		} else if strings.Contains(rErr.Error(), "CONFLICT") {
			status = http.StatusConflict
		} else if strings.Contains(rErr.Error(), "NOT_FOUND") {
			status = http.StatusNotFound
		}
		return c.Status(status).JSON(fiber.Map{"error": rErr.Error()})
	}
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "entry": rev})
}

// UpdateFixedAsset edits metadata (and financial fields when no POSTED depreciation entries exist).
func UpdateFixedAsset(c fiber.Ctx) error {
	id := c.Params("id")
	var asset models.FixedAsset
	if err := db.DB.First(&asset, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Fixed asset not found"})
	}
	var req struct {
		Name                *string       `json:"name"`
		AssetClass          *string       `json:"assetClass"`
		Notes               *string       `json:"notes"`
		CostBasis           *models.Money `json:"costBasis"`
		SalvageValue        *models.Money `json:"salvageValue"`
		BookMethod          *string       `json:"bookMethod"`
		TaxMethod           *string       `json:"taxMethod"`
		PlacedInServiceDate *string       `json:"placedInServiceDate"`
	}
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}

	var postedCount int64
	db.DB.Model(&models.FixedAssetDepreciationEntry{}).
		Where("fixed_asset_id = ? AND status = 'POSTED'", asset.ID).
		Count(&postedCount)

	hasFinChange := req.CostBasis != nil || req.SalvageValue != nil || req.BookMethod != nil || req.TaxMethod != nil || req.PlacedInServiceDate != nil
	if hasFinChange && postedCount > 0 {
		return c.Status(http.StatusConflict).JSON(fiber.Map{
			"error": "Cannot modify cost basis, salvage, methods, or placed-in-service date after depreciation has been posted.",
		})
	}

	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "name cannot be empty"})
		}
		asset.Name = trimmed
	}
	if req.AssetClass != nil {
		asset.AssetClass = strings.ToUpper(strings.TrimSpace(*req.AssetClass))
	}
	if req.Notes != nil {
		asset.Notes = strings.TrimSpace(*req.Notes)
	}
	if postedCount == 0 {
		if req.CostBasis != nil && req.CostBasis.Cents > 0 {
			asset.CostBasis = req.CostBasis.Abs()
		}
		if req.SalvageValue != nil {
			asset.SalvageValue = req.SalvageValue.Abs()
		}
		if req.BookMethod != nil {
			asset.BookMethod = strings.ToUpper(strings.TrimSpace(*req.BookMethod))
		}
		if req.TaxMethod != nil {
			asset.TaxMethod = strings.ToUpper(strings.TrimSpace(*req.TaxMethod))
		}
		if req.PlacedInServiceDate != nil && strings.TrimSpace(*req.PlacedInServiceDate) != "" {
			p, pErr := parseDateFlexible(*req.PlacedInServiceDate)
			if pErr != nil {
				return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid placedInServiceDate"})
			}
			asset.PlacedInServiceDate = p
		}
	}

	if err := db.DB.Save(&asset).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "success", "asset": asset})
}

// DeleteFixedAsset deletes an undepreciated, undisposed FixedAsset and voids its JE-CAPEX entry.
func DeleteFixedAsset(c fiber.Ctx) error {
	id := c.Params("id")
	var asset models.FixedAsset
	if err := db.DB.First(&asset, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Fixed asset not found"})
	}
	if asset.Status == "DISPOSED" {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": "Cannot delete a disposed fixed asset"})
	}
	var postedCount int64
	db.DB.Model(&models.FixedAssetDepreciationEntry{}).
		Where("fixed_asset_id = ? AND status = 'POSTED'", asset.ID).
		Count(&postedCount)
	if postedCount > 0 {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": "Cannot delete a fixed asset with posted depreciation entries"})
	}
	if utils.IsDateInClosedPeriod(asset.PurchaseDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot delete a fixed asset purchased in a closed period"})
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		tx.Model(&models.JournalEntry{}).
			Where("entry_number = ? AND source_type = 'DEPRECIATION' AND source_id = ?", fmt.Sprintf("JE-CAPEX-%d", asset.ID), asset.ID).
			Update("status", "VOIDED")
		tx.Where("fixed_asset_id = ?", asset.ID).Delete(&models.FixedAssetDepreciationEntry{})
		return tx.Delete(&asset).Error
	})
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	events.Broadcast("SUMMARY_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "message": "Fixed asset deleted"})
}

// ExportFixedAssetRegister exports the Fixed Asset Register in CSV (default) or XLSX format.
func ExportFixedAssetRegister(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "database not initialized"})
	}
	var assets []models.FixedAsset
	if err := db.DB.Order("asset_code ASC, placed_in_service_date ASC, id ASC").Find(&assets).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	headers := []string{
		"Asset Code", "Name", "Class", "Purchase Date", "Placed In Service",
		"Cost Basis", "Salvage Value", "Book Method", "Useful Life (Mo)",
		"Accum Book Depr", "Net Book Value", "Tax Method", "Section 179",
		"Bonus %", "Accum Tax Depr", "Status", "Disposal Date", "Disposal Proceeds",
	}

	dateStamp := time.Now().UTC().Format("2006-01-02")
	format := strings.ToLower(strings.TrimSpace(c.Query("format", "csv")))

	if format == "xlsx" {
		xlsxRows := make([][]interface{}, 0, len(assets))
		for _, fa := range assets {
			nbv := fa.CostBasis.Sub(fa.AccumulatedBookDepr)
			dispDate := ""
			if fa.DisposalDate != nil {
				dispDate = fa.DisposalDate.Format("2006-01-02")
			}
			xlsxRows = append(xlsxRows, []interface{}{
				fa.AssetCode,
				fa.Name,
				fa.AssetClass,
				fa.PurchaseDate.Format("2006-01-02"),
				fa.PlacedInServiceDate.Format("2006-01-02"),
				fa.CostBasis.Dollars(),
				fa.SalvageValue.Dollars(),
				fa.BookMethod,
				fa.BookUsefulLifeMonths,
				fa.AccumulatedBookDepr.Dollars(),
				nbv.Dollars(),
				fa.TaxMethod,
				fa.Section179Amount.Dollars(),
				fa.BonusDeprPct,
				fa.AccumulatedTaxDepr.Dollars(),
				fa.Status,
				dispDate,
				fa.DisposalProceeds.Dollars(),
			})
		}
		raw, err := utils.BuildWorkbookBytes([]utils.XLSXSheetSpec{{
			Name:         "Fixed Asset Register",
			Headers:      headers,
			Rows:         xlsxRows,
			CurrencyCols: []int{5, 6, 9, 10, 12, 14, 17},
		}})
		if err != nil {
			return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
		}
		c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="Fixed_Asset_Register_%s.xlsx"`, dateStamp))
		return c.Send(raw)
	}

	buf := new(bytes.Buffer)
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(buf)
	_ = w.Write(headers)
	for _, fa := range assets {
		nbv := fa.CostBasis.Sub(fa.AccumulatedBookDepr)
		dispDate := ""
		if fa.DisposalDate != nil {
			dispDate = fa.DisposalDate.Format("2006-01-02")
		}
		_ = w.Write([]string{
			sanitizeCSVCell(fa.AssetCode),
			sanitizeCSVCell(fa.Name),
			sanitizeCSVCell(fa.AssetClass),
			fa.PurchaseDate.Format("2006-01-02"),
			fa.PlacedInServiceDate.Format("2006-01-02"),
			fmt.Sprintf("%.2f", fa.CostBasis.Dollars()),
			fmt.Sprintf("%.2f", fa.SalvageValue.Dollars()),
			sanitizeCSVCell(fa.BookMethod),
			strconv.Itoa(fa.BookUsefulLifeMonths),
			fmt.Sprintf("%.2f", fa.AccumulatedBookDepr.Dollars()),
			fmt.Sprintf("%.2f", nbv.Dollars()),
			sanitizeCSVCell(fa.TaxMethod),
			fmt.Sprintf("%.2f", fa.Section179Amount.Dollars()),
			fmt.Sprintf("%.2f", fa.BonusDeprPct),
			fmt.Sprintf("%.2f", fa.AccumulatedTaxDepr.Dollars()),
			sanitizeCSVCell(fa.Status),
			dispDate,
			fmt.Sprintf("%.2f", fa.DisposalProceeds.Dollars()),
		})
	}
	w.Flush()
	c.Set("Content-Type", "text/csv; charset=utf-8")
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="Fixed_Asset_Register_%s.csv"`, dateStamp))
	return c.Send(buf.Bytes())
}
