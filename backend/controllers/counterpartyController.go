package controllers

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

type vendorPayload struct {
	Name                 string `json:"name"`
	LegalName            string `json:"legalName"`
	Email                string `json:"email"`
	Phone                string `json:"phone"`
	Address              string `json:"address"`
	DefaultTerms         string `json:"defaultTerms"`
	DefaultAccountID     *uint  `json:"defaultAccountId"`
	Is1099Eligible       bool   `json:"is1099Eligible"`
	EntityClassification string `json:"entityClassification"`
	W9Status             string `json:"w9Status"`
	TINLast4             string `json:"tinLast4"`
	W9DocumentURI        string `json:"w9DocumentUri"`
	Notes                string `json:"notes"`
	Active               *bool  `json:"active"`
}

type vendorUpdatePayload struct {
	Name                 *string `json:"name"`
	LegalName            *string `json:"legalName"`
	Email                *string `json:"email"`
	Phone                *string `json:"phone"`
	Address              *string `json:"address"`
	DefaultTerms         *string `json:"defaultTerms"`
	DefaultAccountID     *uint   `json:"defaultAccountId"`
	ClearDefaultAccount  *bool   `json:"clearDefaultAccount"`
	Is1099Eligible       *bool   `json:"is1099Eligible"`
	EntityClassification *string `json:"entityClassification"`
	W9Status             *string `json:"w9Status"`
	TINLast4             *string `json:"tinLast4"`
	W9DocumentURI        *string `json:"w9DocumentUri"`
	Notes                *string `json:"notes"`
	Active               *bool   `json:"active"`
}

type customerPayload struct {
	Name                string `json:"name"`
	CompanyName         string `json:"companyName"`
	Email               string `json:"email"`
	Phone               string `json:"phone"`
	BillingAddress      string `json:"billingAddress"`
	ShippingAddress     string `json:"shippingAddress"`
	DefaultTerms        string `json:"defaultTerms"`
	DefaultAccountID    *uint  `json:"defaultAccountId"`
	IsTaxExempt         bool   `json:"isTaxExempt"`
	TaxExemptionCertURI string `json:"taxExemptionCertUri"`
	TaxExemptionNotes   string `json:"taxExemptionNotes"`
	Notes               string `json:"notes"`
	Active              *bool  `json:"active"`
}

type customerUpdatePayload struct {
	Name                *string `json:"name"`
	CompanyName         *string `json:"companyName"`
	Email               *string `json:"email"`
	Phone               *string `json:"phone"`
	BillingAddress      *string `json:"billingAddress"`
	ShippingAddress     *string `json:"shippingAddress"`
	DefaultTerms        *string `json:"defaultTerms"`
	DefaultAccountID    *uint   `json:"defaultAccountId"`
	ClearDefaultAccount *bool   `json:"clearDefaultAccount"`
	IsTaxExempt         *bool   `json:"isTaxExempt"`
	TaxExemptionCertURI *string `json:"taxExemptionCertUri"`
	TaxExemptionNotes   *string `json:"taxExemptionNotes"`
	Notes               *string `json:"notes"`
	Active              *bool   `json:"active"`
}

// GetVendors lists vendor master records enriched with open A/P balances.
func GetVendors(c fiber.Ctx) error {
	var vendors []models.Vendor
	query := db.DB.Preload("DefaultAccount").Order("name ASC")
	if c.Query("activeOnly") == "true" {
		query = query.Where("active = ?", true)
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		query = query.Where("LOWER(name) LIKE ? OR LOWER(legal_name) LIKE ? OR LOWER(email) LIKE ?", like, like, like)
	}
	if err := query.Find(&vendors).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	var openBills []models.Expense
	_ = db.DB.Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED') AND COALESCE(payment_status, 'UNPAID') IN ('UNPAID', 'PARTIALLY_PAID') AND balance_due != 0").
		Find(&openBills).Error

	byID := make(map[uint]int64)
	byName := make(map[string]int64)
	for _, b := range openBills {
		bal := b.BalanceDue.Cents
		if b.IsRefund && bal > 0 {
			bal = -bal
		}
		if b.VendorID != nil && *b.VendorID > 0 {
			byID[*b.VendorID] += bal
		} else if nameKey := strings.ToLower(strings.TrimSpace(b.Vendor)); nameKey != "" {
			byName[nameKey] += bal
		}
	}
	for i := range vendors {
		bal := byID[vendors[i].ID] + byName[strings.ToLower(strings.TrimSpace(vendors[i].Name))]
		vendors[i].OpenBalance = models.Money{Cents: bal}
	}

	return c.JSON(fiber.Map{"vendors": vendors})
}

// CreateVendor creates a new vendor master record.
func CreateVendor(c fiber.Ctx) error {
	var req vendorPayload
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Vendor name is required"})
	}
	terms := strings.TrimSpace(req.DefaultTerms)
	if terms == "" {
		terms = "Net 30"
	}
	entityClass := strings.ToUpper(strings.TrimSpace(req.EntityClassification))
	if entityClass == "" {
		entityClass = "INDIVIDUAL"
	}
	w9 := strings.ToUpper(strings.TrimSpace(req.W9Status))
	if w9 == "" {
		w9 = "MISSING"
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}

	v := models.Vendor{
		Name:                 req.Name,
		LegalName:            strings.TrimSpace(req.LegalName),
		Email:                strings.TrimSpace(req.Email),
		Phone:                strings.TrimSpace(req.Phone),
		Address:              strings.TrimSpace(req.Address),
		DefaultTerms:         terms,
		DefaultAccountID:     req.DefaultAccountID,
		Is1099Eligible:       req.Is1099Eligible,
		EntityClassification: entityClass,
		W9Status:             w9,
		TINLast4:             strings.TrimSpace(req.TINLast4),
		W9DocumentURI:        strings.TrimSpace(req.W9DocumentURI),
		Notes:                strings.TrimSpace(req.Notes),
		Active:               active,
	}
	if err := db.DB.Create(&v).Error; err != nil {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": "Vendor already exists or invalid payload: " + err.Error()})
	}
	_ = db.DB.Preload("DefaultAccount").First(&v, v.ID)
	return c.Status(http.StatusCreated).JSON(fiber.Map{"vendor": v})
}

// UpdateVendor updates an existing vendor master record without wiping omitted fields.
func UpdateVendor(c fiber.Ctx) error {
	id := c.Params("id")
	var v models.Vendor
	if err := db.DB.First(&v, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Vendor not found"})
	}
	var req vendorUpdatePayload
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		v.Name = strings.TrimSpace(*req.Name)
	}
	if req.LegalName != nil {
		v.LegalName = strings.TrimSpace(*req.LegalName)
	}
	if req.Email != nil {
		v.Email = strings.TrimSpace(*req.Email)
	}
	if req.Phone != nil {
		v.Phone = strings.TrimSpace(*req.Phone)
	}
	if req.Address != nil {
		v.Address = strings.TrimSpace(*req.Address)
	}
	if req.DefaultTerms != nil && strings.TrimSpace(*req.DefaultTerms) != "" {
		v.DefaultTerms = strings.TrimSpace(*req.DefaultTerms)
	}
	if req.ClearDefaultAccount != nil && *req.ClearDefaultAccount {
		v.DefaultAccountID = nil
	} else if req.DefaultAccountID != nil {
		v.DefaultAccountID = req.DefaultAccountID
	}
	if req.Is1099Eligible != nil {
		v.Is1099Eligible = *req.Is1099Eligible
	}
	if req.EntityClassification != nil && strings.TrimSpace(*req.EntityClassification) != "" {
		v.EntityClassification = strings.ToUpper(strings.TrimSpace(*req.EntityClassification))
	}
	if req.W9Status != nil && strings.TrimSpace(*req.W9Status) != "" {
		v.W9Status = strings.ToUpper(strings.TrimSpace(*req.W9Status))
	}
	if req.TINLast4 != nil {
		v.TINLast4 = strings.TrimSpace(*req.TINLast4)
	}
	if req.W9DocumentURI != nil {
		v.W9DocumentURI = strings.TrimSpace(*req.W9DocumentURI)
	}
	if req.Notes != nil {
		v.Notes = strings.TrimSpace(*req.Notes)
	}
	if req.Active != nil {
		v.Active = *req.Active
	}
	if err := db.DB.Save(&v).Error; err != nil {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": err.Error()})
	}
	_ = db.DB.Preload("DefaultAccount").First(&v, v.ID)
	return c.JSON(fiber.Map{"vendor": v})
}

// UploadVendorW9 attaches a W-9 PDF/image to a vendor and marks W9Status as ON_FILE.
func UploadVendorW9(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	id := c.Params("id")
	var v models.Vendor
	if err := db.DB.First(&v, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Vendor not found"})
	}

	file, err := c.FormFile("file")
	if err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "No file uploaded"})
	}
	const maxW9Bytes int64 = 20 * 1024 * 1024
	if file.Size > maxW9Bytes {
		return c.Status(http.StatusRequestEntityTooLarge).JSON(fiber.Map{"error": "File too large. Maximum size is 20 MB."})
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	switch ext {
	case ".pdf", ".png", ".jpg", ".jpeg", ".webp":
	default:
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Unsupported W-9 file type (allowed: pdf, png, jpg, jpeg, webp)"})
	}

	_ = os.MkdirAll(constants.GetProcessedPath(), 0755)
	filename := fmt.Sprintf("w9_%d_%d%s", v.ID, time.Now().UnixNano(), ext)
	savePath := filepath.Join(constants.GetProcessedPath(), filename)
	if err := c.SaveFile(file, savePath); err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save W-9 file"})
	}
	if err := validateMIME(savePath, ext); err != nil {
		_ = os.Remove(savePath)
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "File content does not match extension"})
	}
	_ = os.Chmod(savePath, 0644)

	v.W9DocumentURI = filepath.Base(savePath)
	v.W9Status = "ON_FILE"
	if err := db.DB.Save(&v).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	_ = db.DB.Preload("DefaultAccount").First(&v, v.ID)
	return c.JSON(fiber.Map{"vendor": v})
}

// DeleteVendor removes an unused vendor, returning 409 if referenced by bills or bill payments.
func DeleteVendor(c fiber.Ctx) error {
	id := c.Params("id")
	var v models.Vendor
	if err := db.DB.First(&v, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Vendor not found"})
	}
	var expCount, bpCount int64
	db.DB.Model(&models.Expense{}).Where("vendor_id = ?", v.ID).Count(&expCount)
	db.DB.Model(&models.BillPayment{}).Where("vendor_id = ?", v.ID).Count(&bpCount)
	if expCount > 0 || bpCount > 0 {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": "Vendor is referenced by bills or payments; mark inactive instead of deleting"})
	}
	if err := db.DB.Delete(&v).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"message": "Vendor deleted"})
}

// GetCustomers lists customer master records enriched with open A/R and retainer balances.
func GetCustomers(c fiber.Ctx) error {
	var customers []models.Customer
	query := db.DB.Preload("DefaultAccount").Order("name ASC")
	if c.Query("activeOnly") == "true" {
		query = query.Where("active = ?", true)
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		query = query.Where("LOWER(name) LIKE ? OR LOWER(email) LIKE ?", like, like)
	}
	if err := query.Find(&customers).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	var openInvoices []models.Invoice
	_ = db.DB.Where("deleted_at IS NULL AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED') AND status IN ('SENT', 'OVERDUE', 'PARTIALLY_PAID') AND balance_due > 0").
		Find(&openInvoices).Error
	arByID := make(map[uint]int64)
	arByName := make(map[string]int64)
	for _, inv := range openInvoices {
		if inv.CustomerID != nil && *inv.CustomerID > 0 {
			arByID[*inv.CustomerID] += inv.BalanceDue.Cents
		} else if nameKey := strings.ToLower(strings.TrimSpace(inv.ClientName)); nameKey != "" {
			arByName[nameKey] += inv.BalanceDue.Cents
		}
	}

	var openRetainers []models.CustomerRetainer
	_ = db.DB.Where("status IN ('OPEN', 'PARTIALLY_APPLIED') AND remaining_amount > 0").Find(&openRetainers).Error
	retByID := make(map[uint]int64)
	for _, r := range openRetainers {
		retByID[r.CustomerID] += r.RemainingAmount.Cents
	}

	for i := range customers {
		customers[i].OpenBalance = models.Money{Cents: arByID[customers[i].ID] + arByName[strings.ToLower(strings.TrimSpace(customers[i].Name))]}
		customers[i].RetainerBalance = models.Money{Cents: retByID[customers[i].ID]}
	}

	return c.JSON(fiber.Map{"customers": customers})
}

// CreateCustomer creates a new customer master record.
func CreateCustomer(c fiber.Ctx) error {
	var req customerPayload
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Customer name is required"})
	}
	terms := strings.TrimSpace(req.DefaultTerms)
	if terms == "" {
		terms = "Net 30"
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	cust := models.Customer{
		Name:                req.Name,
		CompanyName:         strings.TrimSpace(req.CompanyName),
		Email:               strings.TrimSpace(req.Email),
		Phone:               strings.TrimSpace(req.Phone),
		BillingAddress:      strings.TrimSpace(req.BillingAddress),
		ShippingAddress:     strings.TrimSpace(req.ShippingAddress),
		DefaultTerms:        terms,
		DefaultAccountID:    req.DefaultAccountID,
		IsTaxExempt:         req.IsTaxExempt,
		TaxExemptionCertURI: strings.TrimSpace(req.TaxExemptionCertURI),
		TaxExemptionNotes:   strings.TrimSpace(req.TaxExemptionNotes),
		Notes:               strings.TrimSpace(req.Notes),
		Active:              active,
	}
	if err := db.DB.Create(&cust).Error; err != nil {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": "Customer already exists or invalid payload: " + err.Error()})
	}
	_ = db.DB.Preload("DefaultAccount").First(&cust, cust.ID)
	return c.Status(http.StatusCreated).JSON(fiber.Map{"customer": cust})
}

// UpdateCustomer updates an existing customer master record without wiping omitted fields.
func UpdateCustomer(c fiber.Ctx) error {
	id := c.Params("id")
	var cust models.Customer
	if err := db.DB.First(&cust, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Customer not found"})
	}
	var req customerUpdatePayload
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		cust.Name = strings.TrimSpace(*req.Name)
	}
	if req.CompanyName != nil {
		cust.CompanyName = strings.TrimSpace(*req.CompanyName)
	}
	if req.Email != nil {
		cust.Email = strings.TrimSpace(*req.Email)
	}
	if req.Phone != nil {
		cust.Phone = strings.TrimSpace(*req.Phone)
	}
	if req.BillingAddress != nil {
		cust.BillingAddress = strings.TrimSpace(*req.BillingAddress)
	}
	if req.ShippingAddress != nil {
		cust.ShippingAddress = strings.TrimSpace(*req.ShippingAddress)
	}
	if req.DefaultTerms != nil && strings.TrimSpace(*req.DefaultTerms) != "" {
		cust.DefaultTerms = strings.TrimSpace(*req.DefaultTerms)
	}
	if req.ClearDefaultAccount != nil && *req.ClearDefaultAccount {
		cust.DefaultAccountID = nil
	} else if req.DefaultAccountID != nil {
		cust.DefaultAccountID = req.DefaultAccountID
	}
	if req.IsTaxExempt != nil {
		cust.IsTaxExempt = *req.IsTaxExempt
	}
	if req.TaxExemptionCertURI != nil {
		cust.TaxExemptionCertURI = strings.TrimSpace(*req.TaxExemptionCertURI)
	}
	if req.TaxExemptionNotes != nil {
		cust.TaxExemptionNotes = strings.TrimSpace(*req.TaxExemptionNotes)
	}
	if req.Notes != nil {
		cust.Notes = strings.TrimSpace(*req.Notes)
	}
	if req.Active != nil {
		cust.Active = *req.Active
	}
	if err := db.DB.Save(&cust).Error; err != nil {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": err.Error()})
	}
	_ = db.DB.Preload("DefaultAccount").First(&cust, cust.ID)
	return c.JSON(fiber.Map{"customer": cust})
}

// DeleteCustomer deletes an unused customer, or rejects with 409 if referenced by invoices or retainers.
func DeleteCustomer(c fiber.Ctx) error {
	id := c.Params("id")
	var cust models.Customer
	if err := db.DB.First(&cust, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Customer not found"})
	}
	var invCount, retCount int64
	db.DB.Model(&models.Invoice{}).Where("customer_id = ?", cust.ID).Count(&invCount)
	db.DB.Model(&models.CustomerRetainer{}).Where("customer_id = ?", cust.ID).Count(&retCount)
	if invCount > 0 || retCount > 0 {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": "Customer is referenced by invoices or retainers; mark inactive instead of deleting"})
	}
	if err := db.DB.Delete(&cust).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"message": "Customer deleted"})
}

// SyncCounterpartiesFromHistory scans historical expenses and invoices to create missing Vendor/Customer rows
// and link vendor_id / customer_id foreign keys without altering accounting amounts.
func SyncCounterpartiesFromHistory(c fiber.Ctx) error {
	createdVendors := 0
	linkedExpenses := 0
	createdCustomers := 0
	linkedInvoices := 0

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		var existingVendors []models.Vendor
		if err := tx.Find(&existingVendors).Error; err != nil {
			return err
		}
		vMap := make(map[string]uint, len(existingVendors))
		for _, v := range existingVendors {
			vMap[strings.ToLower(strings.TrimSpace(v.Name))] = v.ID
		}

		var expenses []models.Expense
		if err := tx.Where("deleted_at IS NULL AND TRIM(COALESCE(vendor, '')) != ''").Find(&expenses).Error; err != nil {
			return err
		}
		for _, e := range expenses {
			name := strings.TrimSpace(e.Vendor)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			vID, ok := vMap[key]
			if !ok {
				v := models.Vendor{
					Name:                 name,
					DefaultTerms:         "Net 30",
					EntityClassification: "INDIVIDUAL",
					W9Status:             "MISSING",
					Active:               true,
				}
				if err := tx.Create(&v).Error; err != nil {
					return err
				}
				vID = v.ID
				vMap[key] = vID
				createdVendors++
			}
			if e.VendorID == nil || *e.VendorID != vID {
				if err := tx.Model(&models.Expense{}).Where("id = ?", e.ID).Update("vendor_id", vID).Error; err != nil {
					return err
				}
				linkedExpenses++
			}
		}

		var existingCustomers []models.Customer
		if err := tx.Find(&existingCustomers).Error; err != nil {
			return err
		}
		cMap := make(map[string]uint, len(existingCustomers))
		for _, cu := range existingCustomers {
			cMap[strings.ToLower(strings.TrimSpace(cu.Name))] = cu.ID
		}

		var invoices []models.Invoice
		if err := tx.Where("deleted_at IS NULL AND TRIM(COALESCE(client_name, '')) != ''").Find(&invoices).Error; err != nil {
			return err
		}
		for _, inv := range invoices {
			name := strings.TrimSpace(inv.ClientName)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			cID, ok := cMap[key]
			if !ok {
				cu := models.Customer{
					Name:         name,
					Email:        strings.TrimSpace(inv.ClientEmail),
					DefaultTerms: strings.TrimSpace(inv.PaymentTerms),
					Active:       true,
				}
				if cu.DefaultTerms == "" {
					cu.DefaultTerms = "Net 30"
				}
				if err := tx.Create(&cu).Error; err != nil {
					return err
				}
				cID = cu.ID
				cMap[key] = cID
				createdCustomers++
			}
			if inv.CustomerID == nil || *inv.CustomerID != cID {
				if err := tx.Model(&models.Invoice{}).Where("id = ?", inv.ID).Update("customer_id", cID).Error; err != nil {
					return err
				}
				linkedInvoices++
			}
		}
		return nil
	})
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return c.JSON(fiber.Map{
		"createdVendors":   createdVendors,
		"linkedExpenses":   linkedExpenses,
		"createdCustomers": createdCustomers,
		"linkedInvoices":   linkedInvoices,
	})
}

// GetCustomerRetainers lists customer retainers/deposits with optional customerId or status filter.
func GetCustomerRetainers(c fiber.Ctx) error {
	var retainers []models.CustomerRetainer
	query := db.DB.Preload("Customer").Preload("DepositAccount").Preload("Applications").Order("received_date DESC, id DESC")
	if cid := c.Query("customerId"); cid != "" {
		query = query.Where("customer_id = ?", cid)
	}
	if st := c.Query("status"); st != "" {
		query = query.Where("status = ?", strings.ToUpper(strings.TrimSpace(st)))
	}
	if err := query.Find(&retainers).Error; err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"retainers": retainers})
}

// CreateCustomerRetainer records an advance customer deposit (DR DepositAccount / CR 2200 Deferred Revenue).
func CreateCustomerRetainer(c fiber.Ctx) error {
	var req struct {
		RetainerNumber    string       `json:"retainerNumber"`
		CustomerID        uint         `json:"customerId"`
		DepositAccountID  uint         `json:"depositAccountId"`
		BankTransactionID *uint        `json:"bankTransactionId"`
		ReceivedDate      string       `json:"receivedDate"`
		Amount            models.Money `json:"amount"`
		PaymentMethod     string       `json:"paymentMethod"`
		Notes             string       `json:"notes"`
	}
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	if req.CustomerID == 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "customerId is required"})
	}
	if req.DepositAccountID == 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "depositAccountId is required"})
	}
	if req.Amount.Cents <= 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Retainer amount must be positive"})
	}
	recDate := time.Now()
	if strings.TrimSpace(req.ReceivedDate) != "" {
		parsed, err := parseDateFlexible(req.ReceivedDate)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid receivedDate"})
		}
		recDate = parsed
	}
	if utils.IsDateInClosedPeriod(recDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot record customer retainer in a closed accounting period"})
	}

	var cust models.Customer
	if err := db.DB.First(&cust, req.CustomerID).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Customer not found"})
	}
	var depAcc models.ChartAccount
	if err := db.DB.First(&depAcc, req.DepositAccountID).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Deposit account not found"})
	}

	pm := strings.ToUpper(strings.TrimSpace(req.PaymentMethod))
	if pm == "" {
		pm = "BANK"
	}
	retNum := strings.TrimSpace(req.RetainerNumber)
	if retNum == "" {
		var count int64
		db.DB.Model(&models.CustomerRetainer{}).Count(&count)
		retNum = fmt.Sprintf("RET-%04d", count+1)
	}

	var retainer models.CustomerRetainer
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if req.BankTransactionID != nil && *req.BankTransactionID > 0 {
			var bt models.BankTransaction
			if err := tx.First(&bt, *req.BankTransactionID).Error; err != nil {
				return fmt.Errorf("bank transaction not found")
			}
			if utils.IsDateInClosedPeriod(bt.Date) {
				return fmt.Errorf("linked bank transaction is in a closed accounting period")
			}
			if err := tx.Model(&bt).Updates(map[string]interface{}{
				"review_status":       "APPROVED",
				"allocation_status":   "BALANCED",
				"category_account_id": nil,
			}).Error; err != nil {
				return err
			}
		}

		retainer = models.CustomerRetainer{
			RetainerNumber:    retNum,
			CustomerID:        req.CustomerID,
			DepositAccountID:  req.DepositAccountID,
			BankTransactionID: req.BankTransactionID,
			ReceivedDate:      recDate,
			OriginalAmount:    req.Amount,
			RemainingAmount:   req.Amount,
			PaymentMethod:     pm,
			Status:            "OPEN",
			Notes:             strings.TrimSpace(req.Notes),
		}
		if err := tx.Create(&retainer).Error; err != nil {
			return err
		}
		if req.BankTransactionID != nil && *req.BankTransactionID > 0 {
			_ = utils.SyncBankTransactionJournalEntry(tx, *req.BankTransactionID)
		}
		return utils.SyncRetainerJournalEntries(tx, retainer.ID)
	})
	if err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("Customer").Preload("DepositAccount").Preload("Applications").First(&retainer, retainer.ID)
	return c.Status(http.StatusCreated).JSON(fiber.Map{"retainer": retainer})
}

// ApplyCustomerRetainerToInvoice applies available unearned retainer funds to settle an invoice.
func ApplyCustomerRetainerToInvoice(c fiber.Ctx) error {
	id := c.Params("id")
	var req struct {
		InvoiceID   uint         `json:"invoiceId"`
		AppliedDate string       `json:"appliedDate"`
		Amount      models.Money `json:"amount"`
	}
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON body"})
	}
	if req.InvoiceID == 0 || req.Amount.Cents <= 0 {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "invoiceId and positive amount are required"})
	}
	appliedDate := time.Now()
	if strings.TrimSpace(req.AppliedDate) != "" {
		parsed, err := parseDateFlexible(req.AppliedDate)
		if err != nil {
			return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid appliedDate"})
		}
		appliedDate = parsed
	}
	if utils.IsDateInClosedPeriod(appliedDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot apply customer retainer in a closed accounting period"})
	}

	var updatedRetainer models.CustomerRetainer
	var updatedInvoice models.Invoice
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&updatedRetainer, id).Error; err != nil {
			return fmt.Errorf("retainer not found")
		}
		if updatedRetainer.Status == "VOIDED" || updatedRetainer.RemainingAmount.Cents <= 0 {
			return fmt.Errorf("retainer has no remaining balance")
		}
		if req.Amount.Cents > updatedRetainer.RemainingAmount.Cents {
			return fmt.Errorf("amount exceeds remaining retainer balance")
		}
		if err := tx.First(&updatedInvoice, req.InvoiceID).Error; err != nil {
			return fmt.Errorf("invoice not found")
		}
		if updatedInvoice.Status == "DRAFT" || updatedInvoice.Status == "VOID" {
			return fmt.Errorf("cannot apply retainer to DRAFT or VOID invoice")
		}
		if req.Amount.Cents > updatedInvoice.BalanceDue.Cents {
			return fmt.Errorf("amount exceeds invoice balance due")
		}

		app := models.CustomerRetainerApplication{
			RetainerID:  updatedRetainer.ID,
			InvoiceID:   updatedInvoice.ID,
			AppliedDate: appliedDate,
			Amount:      req.Amount,
		}
		if err := tx.Create(&app).Error; err != nil {
			return err
		}

		updatedRetainer.RemainingAmount = models.Money{Cents: updatedRetainer.RemainingAmount.Cents - req.Amount.Cents}
		if updatedRetainer.RemainingAmount.Cents == 0 {
			updatedRetainer.Status = "APPLIED"
		} else {
			updatedRetainer.Status = "PARTIALLY_APPLIED"
		}
		if err := tx.Save(&updatedRetainer).Error; err != nil {
			return err
		}

		updatedInvoice.AmountPaid = models.Money{Cents: updatedInvoice.AmountPaid.Cents + req.Amount.Cents}
		updatedInvoice.BalanceDue = models.Money{Cents: updatedInvoice.BalanceDue.Cents - req.Amount.Cents}
		if updatedInvoice.BalanceDue.Cents <= 0 {
			updatedInvoice.BalanceDue = models.Money{Cents: 0}
			updatedInvoice.Status = "PAID"
			updatedInvoice.PaidDate = &appliedDate
		} else {
			updatedInvoice.Status = "PARTIALLY_PAID"
		}
		if err := tx.Save(&updatedInvoice).Error; err != nil {
			return err
		}

		if err := utils.SyncRetainerJournalEntries(tx, updatedRetainer.ID); err != nil {
			return err
		}
		return utils.SyncInvoiceJournalEntries(tx, updatedInvoice.ID)
	})
	if err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	_ = db.DB.Preload("Customer").Preload("DepositAccount").Preload("Applications").First(&updatedRetainer, updatedRetainer.ID)
	_ = db.DB.Preload("LineItems").First(&updatedInvoice, updatedInvoice.ID)
	return c.JSON(fiber.Map{"retainer": updatedRetainer, "invoice": updatedInvoice})
}

// VoidCustomerRetainer voids an unapplied customer retainer and removes its GL entries.
func VoidCustomerRetainer(c fiber.Ctx) error {
	id := c.Params("id")
	var ret models.CustomerRetainer
	if err := db.DB.Preload("Applications").First(&ret, id).Error; err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": "Retainer not found"})
	}
	if utils.IsDateInClosedPeriod(ret.ReceivedDate) {
		return c.Status(http.StatusForbidden).JSON(fiber.Map{"error": "Cannot void retainer in a closed accounting period"})
	}
	if len(ret.Applications) > 0 {
		return c.Status(http.StatusConflict).JSON(fiber.Map{"error": "Cannot void a retainer that has already been applied to invoices"})
	}
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		ret.Status = "VOIDED"
		ret.RemainingAmount = models.Money{Cents: 0}
		if err := tx.Save(&ret).Error; err != nil {
			return err
		}
		if err := utils.SyncRetainerJournalEntries(tx, ret.ID); err != nil {
			return err
		}
		if ret.BankTransactionID != nil && *ret.BankTransactionID > 0 {
			if err := tx.Model(&models.BankTransaction{}).Where("id = ?", *ret.BankTransactionID).Updates(map[string]interface{}{
				"review_status":     "APPROVED",
				"allocation_status": "UNLINKED",
			}).Error; err != nil {
				return err
			}
			_ = utils.SyncBankTransactionJournalEntry(tx, *ret.BankTransactionID)
		}
		return nil
	})
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"retainer": ret})
}
