package controllers

import (
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"strings"

	"github.com/gofiber/fiber/v3"
)

// GetTaxRates lists configured sales/use tax jurisdiction rates.
func GetTaxRates(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	query := db.DB.Preload("TaxPayableAccount").Order("jurisdiction ASC, name ASC, id ASC")
	if strings.EqualFold(strings.TrimSpace(c.Query("activeOnly")), "true") {
		query = query.Where("active = ?", true)
	}
	var rates []models.TaxRate
	if err := query.Find(&rates).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch tax rates"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":   "success",
		"taxRates": rates,
	})
}

type taxRatePayload struct {
	Name                *string  `json:"name"`
	Code                *string  `json:"code"`
	Jurisdiction        *string  `json:"jurisdiction"`
	Agency              *string  `json:"agency"`
	RatePercent         *float64 `json:"ratePercent"`
	IsCompound          *bool    `json:"isCompound"`
	ComponentsJSON      *string  `json:"componentsJson"`
	TaxPayableAccountID *uint    `json:"taxPayableAccountId"`
	TaxFormLine         *string  `json:"taxFormLine"`
	IsTaxExempt         *bool    `json:"isTaxExempt"`
	Active              *bool    `json:"active"`
}

func validateTaxPayableAccount(accID *uint) (*uint, error) {
	if accID == nil || *accID == 0 {
		var defaultTaxAcc models.ChartAccount
		if err := db.DB.Where("code = '2150'").First(&defaultTaxAcc).Error; err == nil {
			idCopy := defaultTaxAcc.ID
			return &idCopy, nil
		}
		return nil, nil
	}
	var acc models.ChartAccount
	if err := db.DB.First(&acc, *accID).Error; err != nil {
		return nil, fiber.NewError(fiber.StatusBadRequest, "Tax payable account not found")
	}
	idCopy := acc.ID
	return &idCopy, nil
}

// CreateTaxRate creates a new TaxRate definition.
func CreateTaxRate(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var input taxRatePayload
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid tax rate payload"})
	}

	name := ""
	if input.Name != nil {
		name = strings.TrimSpace(*input.Name)
	}
	code := ""
	if input.Code != nil {
		code = strings.ToUpper(strings.TrimSpace(*input.Code))
	}
	jurisdiction := ""
	if input.Jurisdiction != nil {
		jurisdiction = strings.TrimSpace(*input.Jurisdiction)
	}
	if name == "" || code == "" || jurisdiction == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name, code, and jurisdiction are required"})
	}

	ratePercent := 0.0
	if input.RatePercent != nil {
		ratePercent = *input.RatePercent
	}
	if ratePercent < 0 || ratePercent > 100 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ratePercent must be between 0 and 100"})
	}
	isTaxExempt := false
	if input.IsTaxExempt != nil {
		isTaxExempt = *input.IsTaxExempt
	}
	if isTaxExempt {
		ratePercent = 0
	}

	var existing models.TaxRate
	if err := db.DB.Where("UPPER(code) = ?", code).First(&existing).Error; err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "A tax rate with that code already exists"})
	}

	payableID, err := validateTaxPayableAccount(input.TaxPayableAccountID)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	active := true
	if input.Active != nil {
		active = *input.Active
	}

	rate := models.TaxRate{
		Name:                name,
		Code:                code,
		Jurisdiction:        jurisdiction,
		RatePercent:         ratePercent,
		IsTaxExempt:         isTaxExempt,
		TaxPayableAccountID: payableID,
		Active:              active,
	}
	if input.Agency != nil {
		rate.Agency = strings.TrimSpace(*input.Agency)
	}
	if input.IsCompound != nil {
		rate.IsCompound = *input.IsCompound
	}
	if input.ComponentsJSON != nil {
		rate.ComponentsJSON = strings.TrimSpace(*input.ComponentsJSON)
	}
	if input.TaxFormLine != nil {
		rate.TaxFormLine = strings.TrimSpace(*input.TaxFormLine)
	}

	if err := db.DB.Create(&rate).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create tax rate"})
	}
	db.DB.Preload("TaxPayableAccount").First(&rate, rate.ID)
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"status":  "success",
		"taxRate": rate,
	})
}

// UpdateTaxRate updates an existing TaxRate using pointer-based partial fields.
func UpdateTaxRate(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var rate models.TaxRate
	if err := db.DB.First(&rate, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Tax rate not found"})
	}

	var input taxRatePayload
	if err := c.Bind().JSON(&input); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid tax rate payload"})
	}

	if input.Name != nil {
		trimmed := strings.TrimSpace(*input.Name)
		if trimmed == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name cannot be empty"})
		}
		rate.Name = trimmed
	}
	if input.Code != nil {
		trimmed := strings.ToUpper(strings.TrimSpace(*input.Code))
		if trimmed == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "code cannot be empty"})
		}
		var dup models.TaxRate
		if err := db.DB.Where("UPPER(code) = ? AND id <> ?", trimmed, rate.ID).First(&dup).Error; err == nil {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "A tax rate with that code already exists"})
		}
		rate.Code = trimmed
	}
	if input.Jurisdiction != nil {
		trimmed := strings.TrimSpace(*input.Jurisdiction)
		if trimmed == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "jurisdiction cannot be empty"})
		}
		rate.Jurisdiction = trimmed
	}
	if input.Agency != nil {
		rate.Agency = strings.TrimSpace(*input.Agency)
	}
	if input.RatePercent != nil {
		if *input.RatePercent < 0 || *input.RatePercent > 100 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "ratePercent must be between 0 and 100"})
		}
		rate.RatePercent = *input.RatePercent
	}
	if input.IsCompound != nil {
		rate.IsCompound = *input.IsCompound
	}
	if input.ComponentsJSON != nil {
		rate.ComponentsJSON = strings.TrimSpace(*input.ComponentsJSON)
	}
	if input.TaxPayableAccountID != nil {
		payableID, err := validateTaxPayableAccount(input.TaxPayableAccountID)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		rate.TaxPayableAccountID = payableID
	}
	if input.TaxFormLine != nil {
		rate.TaxFormLine = strings.TrimSpace(*input.TaxFormLine)
	}
	if input.IsTaxExempt != nil {
		rate.IsTaxExempt = *input.IsTaxExempt
		if rate.IsTaxExempt {
			rate.RatePercent = 0
		}
	}
	if input.Active != nil {
		rate.Active = *input.Active
	}

	if err := db.DB.Save(&rate).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update tax rate"})
	}
	db.DB.Preload("TaxPayableAccount").First(&rate, rate.ID)
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"status":  "success",
		"taxRate": rate,
	})
}

// DeleteTaxRate deletes an unreferenced TaxRate, or returns 409 Conflict if in use.
func DeleteTaxRate(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var rate models.TaxRate
	if err := db.DB.First(&rate, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Tax rate not found"})
	}

	var invRefCount int64
	if db.DB.Migrator().HasTable(&models.InvoiceLineItem{}) {
		db.DB.Model(&models.InvoiceLineItem{}).Where("tax_rate_id = ?", rate.ID).Count(&invRefCount)
	}
	var expRefCount int64
	if db.DB.Migrator().HasTable(&models.ExpenseLineItem{}) {
		db.DB.Model(&models.ExpenseLineItem{}).Where("tax_rate_id = ?", rate.ID).Count(&expRefCount)
	}
	if invRefCount+expRefCount > 0 {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Tax rate is referenced by existing invoice or expense line items. Deactivate it instead.",
		})
	}

	if err := db.DB.Delete(&rate).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete tax rate"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "success"})
}
