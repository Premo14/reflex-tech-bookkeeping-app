package controllers

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"reflex-tech-bookkeeping-app-api/db"
	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"
	"reflex-tech-bookkeeping-app-api/utils"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

func preloadRuleRelations(q *gorm.DB) *gorm.DB {
	return q.Preload("CategoryAccount").
		Preload("TargetChartAccount").
		Preload("TransferAccount").
		Preload("VendorRef")
}

// GetRules lists bank rules ordered by priority ascending, optionally filtered by ?scope=.
func GetRules(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	scope := strings.ToUpper(strings.TrimSpace(c.Query("scope")))
	var rules []models.BankRule
	q := preloadRuleRelations(db.DB)
	if scope != "" && scope != "ALL" {
		if scope == models.RuleScopeTransactionExpense {
			q = q.Where("rule_scope = ? OR rule_scope = '' OR rule_scope IS NULL", models.RuleScopeTransactionExpense)
		} else {
			q = q.Where("rule_scope = ?", scope)
		}
	}
	if err := q.Order("priority ASC, id ASC").Find(&rules).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to fetch bank rules"})
	}
	return c.JSON(rules)
}

// GetRule returns a single rule by ID.
func GetRule(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid rule ID"})
	}

	var rule models.BankRule
	if err := preloadRuleRelations(db.DB).First(&rule, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Rule not found"})
	}
	return c.JSON(rule)
}

func validateRuleConditions(conditions []models.RuleCondition) error {
	for _, c := range conditions {
		if c.Operator == "regex" {
			if strings.TrimSpace(c.Value) == "" {
				return fmt.Errorf("regex pattern cannot be empty")
			}
			if _, err := regexp.Compile(c.Value); err != nil {
				return fmt.Errorf("invalid regular expression '%s': %v", c.Value, err)
			}
		}
	}
	return nil
}

func normalizeRuleScope(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case models.RuleScopeBankFeed:
		return models.RuleScopeBankFeed
	case models.RuleScopeExpenseLineItem:
		return models.RuleScopeExpenseLineItem
	default:
		return models.RuleScopeTransactionExpense
	}
}

func normalizeTargetRecordType(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "TRANSACTION":
		return "TRANSACTION"
	case "EXPENSE":
		return "EXPENSE"
	default:
		return "BOTH"
	}
}

// validateActiveRuleCategory normalizes an optional CategoryAccountID and verifies it points to an active non-control ChartAccount.
func validateActiveRuleCategory(categoryAccountID *uint) (*uint, error) {
	catID := normalizeOptionalID(categoryAccountID)
	if catID == nil {
		return nil, nil
	}
	var cat models.ChartAccount
	if err := db.DB.Where("id = ? AND active = ?", *catID, true).First(&cat).Error; err != nil {
		return nil, fmt.Errorf("Selected category account does not exist or is inactive")
	}
	if cat.IsControlAccount || models.InferIsControlAccount(cat.Code) {
		return nil, fmt.Errorf("cannot assign a bank rule directly to a sub-ledger control account (1100 A/R or 2010 A/P)")
	}
	return catID, nil
}

func validateTargetAccount(accountID *uint, requireDepository bool) (*uint, error) {
	id := normalizeOptionalID(accountID)
	if id == nil {
		return nil, nil
	}
	var acc models.ChartAccount
	if err := db.DB.Where("id = ? AND active = ?", *id, true).First(&acc).Error; err != nil {
		return nil, fmt.Errorf("Selected target account does not exist or is inactive")
	}
	if acc.IsControlAccount || models.InferIsControlAccount(acc.Code) {
		return nil, fmt.Errorf("cannot target sub-ledger control account %s (%s)", acc.Code, acc.Name)
	}
	if requireDepository && !acc.IsDepositoryOrCardSubType() {
		return nil, fmt.Errorf("bank feed target account %s (%s) must be a Bank, Savings, Cash, Credit Card, or Line of Credit account", acc.Code, acc.Name)
	}
	return id, nil
}

func validateRuleSplits(splits []models.RuleSplitSpec) (string, error) {
	if len(splits) == 0 {
		return "", nil
	}
	if len(splits) < 2 {
		return "", fmt.Errorf("split rules require at least 2 split lines")
	}
	var totalPct float64
	for i := range splits {
		sp := &splits[i]
		if sp.Percentage <= 0 {
			return "", fmt.Errorf("split line %d percentage must be greater than 0", i+1)
		}
		totalPct += sp.Percentage
		if !sp.IsPersonal {
			catID, err := validateActiveRuleCategory(&sp.ChartAccountID)
			if err != nil {
				return "", fmt.Errorf("split line %d: %v", i+1, err)
			}
			if catID == nil {
				return "", fmt.Errorf("split line %d requires an account", i+1)
			}
		} else if sp.ChartAccountID != 0 {
			if _, err := validateActiveRuleCategory(&sp.ChartAccountID); err != nil {
				return "", fmt.Errorf("split line %d: %v", i+1, err)
			}
		}
	}
	if math.Abs(totalPct-100.0) > 0.01 {
		return "", fmt.Errorf("split percentages must sum to 100%% (got %.2f%%)", totalPct)
	}
	b, err := json.Marshal(splits)
	if err != nil {
		return "", fmt.Errorf("invalid split configuration")
	}
	return string(b), nil
}

func validateRuleVendor(vendorID *uint) (*uint, error) {
	id := normalizeOptionalID(vendorID)
	if id == nil {
		return nil, nil
	}
	if db.DB.Migrator().HasTable(&models.Vendor{}) {
		var v models.Vendor
		if err := db.DB.First(&v, *id).Error; err != nil {
			return nil, fmt.Errorf("selected vendor does not exist")
		}
	}
	return id, nil
}

// broadcastRuleAppliedUpdates notifies connected clients when rule execution modifies records.
func broadcastRuleAppliedUpdates(res utils.ApplyRulesResult) {
	if res.StatementsUpdated > 0 {
		events.Broadcast("ACCOUNTS_UPDATED", nil)
	}
	if res.TotalUpdated > 0 {
		events.Broadcast("TRANSACTIONS_UPDATED", nil)
		events.Broadcast("EXPENSES_UPDATED", nil)
		events.Broadcast("RECONCILIATION_UPDATED", nil)
		events.Broadcast("SUMMARY_UPDATED", nil)
		events.Broadcast("QUEUE_UPDATED", nil)
	}
}

// resequenceScopePriorities keeps all rules within a scope strictly sequential (1, 2, ..., N).
// If movedRuleID and desiredPriority are provided, that rule is placed at the clamped 1-based position
// and all other rules in the scope shift accordingly.
func resequenceScopePriorities(tx *gorm.DB, scope string, movedRuleID *uint, desiredPriority *int) error {
	var scopeRules []models.BankRule
	q := tx.Order("priority ASC, id ASC")
	if scope == models.RuleScopeTransactionExpense {
		q = q.Where("COALESCE(NULLIF(rule_scope, ''), ?) = ?", models.RuleScopeTransactionExpense, scope)
	} else {
		q = q.Where("rule_scope = ?", scope)
	}
	if err := q.Find(&scopeRules).Error; err != nil {
		return err
	}
	if len(scopeRules) == 0 {
		return nil
	}

	if movedRuleID != nil && desiredPriority != nil {
		targetPos := *desiredPriority
		if targetPos < 1 {
			targetPos = 1
		}
		if targetPos > len(scopeRules) {
			targetPos = len(scopeRules)
		}

		var moved models.BankRule
		found := false
		others := make([]models.BankRule, 0, len(scopeRules)-1)
		for _, r := range scopeRules {
			if r.ID == *movedRuleID {
				moved = r
				found = true
			} else {
				others = append(others, r)
			}
		}
		if found {
			insertIdx := targetPos - 1
			if insertIdx > len(others) {
				insertIdx = len(others)
			}
			reordered := make([]models.BankRule, 0, len(scopeRules))
			reordered = append(reordered, others[:insertIdx]...)
			reordered = append(reordered, moved)
			reordered = append(reordered, others[insertIdx:]...)
			scopeRules = reordered
		}
	}

	for i, r := range scopeRules {
		want := i + 1
		if r.Priority != want {
			if err := tx.Model(&models.BankRule{}).Where("id = ?", r.ID).Update("priority", want).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// CreateRule creates a new 3-tier automated rule.
func CreateRule(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	type CreateRuleReq struct {
		Name                  string                 `json:"name"`
		Priority              *int                   `json:"priority"`
		Active                *bool                  `json:"active"`
		RuleScope             string                 `json:"ruleScope"`
		ContinueMatching      bool                   `json:"continueMatching"`
		MatchLogic            string                 `json:"matchLogic"`
		Conditions            []models.RuleCondition `json:"conditions"`
		TargetChartAccountID  *uint                  `json:"targetChartAccountId"`
		NormalizedAccountName string                 `json:"normalizedAccountName"`
		InvertCSVSign         bool                   `json:"invertCsvSign"`
		TargetRecordType      string                 `json:"targetRecordType"`
		CategoryAccountID     *uint                  `json:"categoryAccountId"`
		RenamedVendor         string                 `json:"renamedVendor"`
		VendorID              *uint                  `json:"vendorId"`
		IsTransfer            bool                   `json:"isTransfer"`
		TransferAccountID     *uint                  `json:"transferAccountId"`
		Splits                []models.RuleSplitSpec `json:"splits"`
		MarkPersonalDraw      bool                   `json:"markPersonalDraw"`
		VendorFilter          string                 `json:"vendorFilter"`
		NormalizedItemName    string                 `json:"normalizedItemName"`
		MarkLinePersonal      bool                   `json:"markLinePersonal"`
		MarkLineTaxExempt     bool                   `json:"markLineTaxExempt"`
		AutoConfirm           bool                   `json:"autoConfirm"`
		AutoExclude           bool                   `json:"autoExclude"`
		ExclusionReason       string                 `json:"exclusionReason"`
		Notes                 string                 `json:"notes"`
		ApplyImmediately      bool                   `json:"applyImmediately"`
	}

	var req CreateRuleReq
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}

	if strings.TrimSpace(req.Name) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Rule name is required"})
	}
	if len(req.Conditions) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "At least one condition is required"})
	}
	if err := validateRuleConditions(req.Conditions); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if req.AutoConfirm && req.AutoExclude {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "A rule cannot both Auto-Approve and Auto-Exclude"})
	}
	if req.MarkPersonalDraw && req.AutoExclude {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Personal Draw (3110) and Auto-Exclude are mutually exclusive"})
	}

	scope := normalizeRuleScope(req.RuleScope)

	catID, err := validateActiveRuleCategory(req.CategoryAccountID)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	targetAccID, err := validateTargetAccount(req.TargetChartAccountID, scope == models.RuleScopeBankFeed)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	transferAccID, err := validateTargetAccount(req.TransferAccountID, false)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if req.IsTransfer && transferAccID == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Transfer rules require a target Transfer Account"})
	}
	vendorID, err := validateRuleVendor(req.VendorID)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	splitsJSON, err := validateRuleSplits(req.Splits)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	conditionsJSON, err := json.Marshal(req.Conditions)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid conditions format"})
	}

	priority := 0
	if req.Priority != nil {
		priority = *req.Priority
	} else {
		var maxPriority struct{ MaxP int }
		db.DB.Model(&models.BankRule{}).Select("COALESCE(MAX(priority), 0) as max_p").Scan(&maxPriority)
		priority = maxPriority.MaxP + 1
	}

	active := true
	if req.Active != nil {
		active = *req.Active
	}
	matchLogic := "AND"
	if strings.EqualFold(strings.TrimSpace(req.MatchLogic), "OR") {
		matchLogic = "OR"
	}

	rule := models.BankRule{
		Name:                  strings.TrimSpace(req.Name),
		Priority:              priority,
		Active:                active,
		RuleScope:             scope,
		ContinueMatching:      req.ContinueMatching,
		MatchLogic:            matchLogic,
		ConditionsJSON:        string(conditionsJSON),
		TargetChartAccountID:  targetAccID,
		NormalizedAccountName: strings.TrimSpace(req.NormalizedAccountName),
		InvertCSVSign:         req.InvertCSVSign,
		TargetRecordType:      normalizeTargetRecordType(req.TargetRecordType),
		CategoryAccountID:     catID,
		RenamedVendor:         strings.TrimSpace(req.RenamedVendor),
		VendorID:              vendorID,
		IsTransfer:            req.IsTransfer,
		TransferAccountID:     transferAccID,
		SplitsJSON:            splitsJSON,
		MarkPersonalDraw:      req.MarkPersonalDraw,
		VendorFilter:          strings.TrimSpace(req.VendorFilter),
		NormalizedItemName:    strings.TrimSpace(req.NormalizedItemName),
		MarkLinePersonal:      req.MarkLinePersonal,
		MarkLineTaxExempt:     req.MarkLineTaxExempt,
		AutoConfirm:           req.AutoConfirm,
		AutoExclude:           req.AutoExclude,
		ExclusionReason:       req.ExclusionReason,
		Notes:                 strings.TrimSpace(req.Notes),
	}

	if err := db.DB.Create(&rule).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to create rule"})
	}
	if err := resequenceScopePriorities(db.DB, scope, &rule.ID, req.Priority); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to assign sequential priority"})
	}

	appliedCount := 0
	if req.ApplyImmediately && rule.Active {
		res, _ := utils.ApplyAllRulesWithOptions(db.DB, utils.ApplyRulesOptions{Scope: scope})
		appliedCount = res.TotalUpdated
		broadcastRuleAppliedUpdates(res)
	}

	preloadRuleRelations(db.DB).First(&rule, rule.ID)
	events.Broadcast("RULES_UPDATED", nil)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"rule":         rule,
		"appliedCount": appliedCount,
	})
}

// UpdateRule updates an existing 3-tier bank rule.
func UpdateRule(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid rule ID"})
	}

	var rule models.BankRule
	if err := db.DB.First(&rule, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Rule not found"})
	}

	type UpdateRuleReq struct {
		Name                  *string                 `json:"name"`
		Priority              *int                    `json:"priority"`
		Active                *bool                   `json:"active"`
		RuleScope             *string                 `json:"ruleScope"`
		ContinueMatching      *bool                   `json:"continueMatching"`
		MatchLogic            *string                 `json:"matchLogic"`
		Conditions            *[]models.RuleCondition `json:"conditions"`
		TargetChartAccountID  *uint                   `json:"targetChartAccountId"`
		ClearTargetAccount    bool                    `json:"clearTargetAccount"`
		NormalizedAccountName *string                 `json:"normalizedAccountName"`
		InvertCSVSign         *bool                   `json:"invertCsvSign"`
		TargetRecordType      *string                 `json:"targetRecordType"`
		CategoryAccountID     *uint                   `json:"categoryAccountId"`
		ClearCategory         bool                    `json:"clearCategory"`
		RenamedVendor         *string                 `json:"renamedVendor"`
		VendorID              *uint                   `json:"vendorId"`
		ClearVendor           bool                    `json:"clearVendor"`
		IsTransfer            *bool                   `json:"isTransfer"`
		TransferAccountID     *uint                   `json:"transferAccountId"`
		ClearTransferAccount  bool                    `json:"clearTransferAccount"`
		Splits                *[]models.RuleSplitSpec `json:"splits"`
		MarkPersonalDraw      *bool                   `json:"markPersonalDraw"`
		VendorFilter          *string                 `json:"vendorFilter"`
		NormalizedItemName    *string                 `json:"normalizedItemName"`
		MarkLinePersonal      *bool                   `json:"markLinePersonal"`
		MarkLineTaxExempt     *bool                   `json:"markLineTaxExempt"`
		AutoConfirm           *bool                   `json:"autoConfirm"`
		AutoExclude           *bool                   `json:"autoExclude"`
		ExclusionReason       *string                 `json:"exclusionReason"`
		Notes                 *string                 `json:"notes"`
		ApplyImmediately      bool                    `json:"applyImmediately"`
	}

	var req UpdateRuleReq
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}

	effectiveScope := rule.EffectiveScope()
	if req.RuleScope != nil {
		effectiveScope = normalizeRuleScope(*req.RuleScope)
	}

	effAutoConfirm := rule.AutoConfirm
	if req.AutoConfirm != nil {
		effAutoConfirm = *req.AutoConfirm
	}
	effAutoExclude := rule.AutoExclude
	if req.AutoExclude != nil {
		effAutoExclude = *req.AutoExclude
	}
	effPersonalDraw := rule.MarkPersonalDraw
	if req.MarkPersonalDraw != nil {
		effPersonalDraw = *req.MarkPersonalDraw
	}
	if effAutoConfirm && effAutoExclude {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "A rule cannot both Auto-Approve and Auto-Exclude"})
	}
	if effPersonalDraw && effAutoExclude {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Personal Draw (3110) and Auto-Exclude are mutually exclusive"})
	}

	updates := map[string]interface{}{}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Priority != nil {
		updates["priority"] = *req.Priority
	}
	if req.Active != nil {
		updates["active"] = *req.Active
	}
	if req.RuleScope != nil {
		updates["rule_scope"] = effectiveScope
	}
	if req.ContinueMatching != nil {
		updates["continue_matching"] = *req.ContinueMatching
	}
	if req.MatchLogic != nil {
		ml := "AND"
		if strings.EqualFold(strings.TrimSpace(*req.MatchLogic), "OR") {
			ml = "OR"
		}
		updates["match_logic"] = ml
	}
	if req.Conditions != nil {
		if len(*req.Conditions) == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "At least one condition is required"})
		}
		if err := validateRuleConditions(*req.Conditions); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		cj, err := json.Marshal(*req.Conditions)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid conditions format"})
		}
		updates["conditions_json"] = string(cj)
	}
	if req.ClearTargetAccount {
		updates["target_chart_account_id"] = nil
	} else if req.TargetChartAccountID != nil {
		tid, err := validateTargetAccount(req.TargetChartAccountID, effectiveScope == models.RuleScopeBankFeed)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		updates["target_chart_account_id"] = tid
	}
	if req.NormalizedAccountName != nil {
		updates["normalized_account_name"] = strings.TrimSpace(*req.NormalizedAccountName)
	}
	if req.InvertCSVSign != nil {
		updates["invert_csv_sign"] = *req.InvertCSVSign
	}
	if req.TargetRecordType != nil {
		updates["target_record_type"] = normalizeTargetRecordType(*req.TargetRecordType)
	}
	if req.ClearCategory {
		updates["category_account_id"] = nil
	} else if req.CategoryAccountID != nil {
		catID, err := validateActiveRuleCategory(req.CategoryAccountID)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		updates["category_account_id"] = catID
	}
	if req.RenamedVendor != nil {
		updates["renamed_vendor"] = strings.TrimSpace(*req.RenamedVendor)
	}
	if req.ClearVendor {
		updates["vendor_id"] = nil
	} else if req.VendorID != nil {
		vid, err := validateRuleVendor(req.VendorID)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		updates["vendor_id"] = vid
	}
	if req.IsTransfer != nil {
		updates["is_transfer"] = *req.IsTransfer
	}
	if req.ClearTransferAccount {
		updates["transfer_account_id"] = nil
	} else if req.TransferAccountID != nil {
		trID, err := validateTargetAccount(req.TransferAccountID, false)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		updates["transfer_account_id"] = trID
	}
	if req.Splits != nil {
		splitsJSON, err := validateRuleSplits(*req.Splits)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
		}
		updates["splits_json"] = splitsJSON
	}
	if req.MarkPersonalDraw != nil {
		updates["mark_personal_draw"] = *req.MarkPersonalDraw
	}
	if req.VendorFilter != nil {
		updates["vendor_filter"] = strings.TrimSpace(*req.VendorFilter)
	}
	if req.NormalizedItemName != nil {
		updates["normalized_item_name"] = strings.TrimSpace(*req.NormalizedItemName)
	}
	if req.MarkLinePersonal != nil {
		updates["mark_line_personal"] = *req.MarkLinePersonal
	}
	if req.MarkLineTaxExempt != nil {
		updates["mark_line_tax_exempt"] = *req.MarkLineTaxExempt
	}
	if req.AutoConfirm != nil {
		updates["auto_confirm"] = *req.AutoConfirm
	}
	if req.AutoExclude != nil {
		updates["auto_exclude"] = *req.AutoExclude
	}
	if req.ExclusionReason != nil {
		updates["exclusion_reason"] = *req.ExclusionReason
	}
	if req.Notes != nil {
		updates["notes"] = strings.TrimSpace(*req.Notes)
	}

	if len(updates) > 0 {
		if err := db.DB.Model(&rule).Updates(updates).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update rule"})
		}
	}
	if req.Priority != nil {
		if err := resequenceScopePriorities(db.DB, effectiveScope, &rule.ID, req.Priority); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update sequential priority"})
		}
	}

	preloadRuleRelations(db.DB).First(&rule, rule.ID)

	appliedCount := 0
	if req.ApplyImmediately && rule.Active {
		res, _ := utils.ApplyAllRulesWithOptions(db.DB, utils.ApplyRulesOptions{Scope: effectiveScope})
		appliedCount = res.TotalUpdated
		broadcastRuleAppliedUpdates(res)
	}

	events.Broadcast("RULES_UPDATED", nil)

	return c.JSON(fiber.Map{
		"rule":         rule,
		"appliedCount": appliedCount,
	})
}

// DeleteRule deletes a rule by ID.
func DeleteRule(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid rule ID"})
	}

	var existing models.BankRule
	if err := db.DB.First(&existing, id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Rule not found"})
	}

	res := db.DB.Delete(&models.BankRule{}, id)
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to delete rule"})
	}
	if res.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Rule not found"})
	}
	_ = resequenceScopePriorities(db.DB, existing.EffectiveScope(), nil, nil)

	events.Broadcast("RULES_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "message": "Rule deleted"})
}

// ReorderRules updates rule priorities sequentially (1..N per scope) based on an array of rule IDs in the desired order.
func ReorderRules(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var ruleIDs []uint
	if err := c.Bind().Body(&ruleIDs); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Expected array of rule IDs"})
	}

	var allRules []models.BankRule
	if err := db.DB.Find(&allRules).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load rules"})
	}
	scopeByID := make(map[uint]string, len(allRules))
	for _, r := range allRules {
		scopeByID[r.ID] = r.EffectiveScope()
	}

	scopeCounters := map[string]int{}
	tx := db.DB.Begin()
	for _, ruleID := range ruleIDs {
		scope := scopeByID[ruleID]
		if scope == "" {
			scope = models.RuleScopeTransactionExpense
		}
		scopeCounters[scope]++
		if err := tx.Model(&models.BankRule{}).Where("id = ?", ruleID).Update("priority", scopeCounters[scope]).Error; err != nil {
			tx.Rollback()
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to reorder rules"})
		}
	}
	if err := tx.Commit().Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to commit rule order"})
	}

	events.Broadcast("RULES_UPDATED", nil)
	return c.JSON(fiber.Map{"status": "success", "message": "Rules reordered"})
}

// ApplyAllRules evaluates active rules across open-period statements, transactions, expenses, and line items.
func ApplyAllRules(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	var opts utils.ApplyRulesOptions
	if len(c.Body()) > 0 {
		_ = c.Bind().Body(&opts)
	}
	if strings.TrimSpace(opts.Scope) == "" {
		opts.Scope = "ALL"
	}

	res, err := utils.ApplyAllRulesWithOptions(db.DB, opts)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to apply bank rules: " + err.Error()})
	}
	broadcastRuleAppliedUpdates(res)
	return c.JSON(fiber.Map{
		"status":              "success",
		"appliedCount":        res.TotalUpdated,
		"statementsUpdated":   res.StatementsUpdated,
		"transactionsUpdated": res.TransactionsUpdated,
		"expensesUpdated":     res.ExpensesUpdated,
		"lineItemsUpdated":    res.LineItemsUpdated,
		"message":             strconv.Itoa(res.TotalUpdated) + " items updated by rules",
	})
}

// TestRulePreview evaluates a draft rule across any of the 3 tiers without saving changes.
func TestRulePreview(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}
	type TestReq struct {
		RuleScope        string                 `json:"ruleScope"`
		TargetRecordType string                 `json:"targetRecordType"`
		VendorFilter     string                 `json:"vendorFilter"`
		MatchLogic       string                 `json:"matchLogic"`
		Conditions       []models.RuleCondition `json:"conditions"`
	}

	var req TestReq
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}

	if len(req.Conditions) == 0 {
		return c.JSON(fiber.Map{"matchCount": 0, "sampleMatches": []interface{}{}})
	}

	if err := validateRuleConditions(req.Conditions); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	conditionsJSON, err := json.Marshal(req.Conditions)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid conditions format"})
	}

	draftRule := models.BankRule{
		Active:           true,
		RuleScope:        normalizeRuleScope(req.RuleScope),
		TargetRecordType: normalizeTargetRecordType(req.TargetRecordType),
		VendorFilter:     strings.TrimSpace(req.VendorFilter),
		MatchLogic:       req.MatchLogic,
		ConditionsJSON:   string(conditionsJSON),
	}

	preview, err := utils.PreviewRuleWithScope(draftRule, db.DB)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to preview rule matches"})
	}

	return c.JSON(preview)
}

// GetRuleSuggestions detects recurring patterns across all 3 rule tiers.
func GetRuleSuggestions(c fiber.Ctx) error {
	if db.DB == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Database not initialized"})
	}

	type candidateRow struct {
		CategoryAccountID uint   `json:"categoryAccountId"`
		Count             int64  `json:"count"`
		SampleDesc        string `json:"sampleDesc"`
	}

	var candidates []candidateRow
	db.DB.Raw(`
		SELECT category_account_id, COUNT(*) as count, MIN(description) as sample_desc
		FROM bank_transactions
		WHERE category_account_id IS NOT NULL 
		  AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED')
		  AND TRIM(description) != ''
		GROUP BY category_account_id, LOWER(TRIM(description))
		HAVING COUNT(*) >= 2
		ORDER BY count DESC
		LIMIT 50
	`).Scan(&candidates)

	var expCandidates []candidateRow
	db.DB.Raw(`
		SELECT chart_account_id as category_account_id, COUNT(*) as count, MIN(vendor) as sample_desc
		FROM expenses
		WHERE chart_account_id IS NOT NULL 
		  AND COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED')
		  AND TRIM(vendor) != ''
		GROUP BY chart_account_id, LOWER(TRIM(vendor))
		HAVING COUNT(*) >= 2
		ORDER BY count DESC
		LIMIT 50
	`).Scan(&expCandidates)

	combinedMap := make(map[string]candidateRow)
	for _, cand := range candidates {
		key := strings.ToLower(strings.TrimSpace(cand.SampleDesc))
		combinedMap[key] = cand
	}
	for _, cand := range expCandidates {
		key := strings.ToLower(strings.TrimSpace(cand.SampleDesc))
		if existing, ok := combinedMap[key]; ok {
			existing.Count += cand.Count
			combinedMap[key] = existing
		} else {
			combinedMap[key] = cand
		}
	}

	var activeRules []models.BankRule
	db.DB.Where("active = ?", true).Find(&activeRules)

	suggestions := make([]fiber.Map, 0)
	for _, cand := range combinedMap {
		alreadyCovered := false
		dummyTx := models.BankTransaction{Description: cand.SampleDesc}
		dummyExp := models.Expense{Vendor: cand.SampleDesc, Description: cand.SampleDesc}
		for _, rule := range activeRules {
			if utils.EvaluateRule(rule, dummyTx) || utils.EvaluateRuleForExpense(rule, dummyExp) {
				alreadyCovered = true
				break
			}
		}

		if !alreadyCovered && cand.CategoryAccountID > 0 {
			var cat models.ChartAccount
			if err := db.DB.Where("id = ? AND active = ?", cand.CategoryAccountID, true).First(&cat).Error; err == nil {
				cleanKeyword := strings.TrimSpace(cand.SampleDesc)
				runes := []rune(cleanKeyword)
				if len(runes) > 24 {
					cleanKeyword = string(runes[:24])
				}
				suggestions = append(suggestions, fiber.Map{
					"ruleScope":         models.RuleScopeTransactionExpense,
					"payeeKeyword":      cleanKeyword,
					"suggestedName":     fmt.Sprintf("Auto-categorize %s to %s", cleanKeyword, cat.Name),
					"categoryAccountId": cat.ID,
					"categoryName":      cat.Name,
					"categoryCode":      cat.Code,
					"matchingTxCount":   cand.Count,
					"sampleDescription": cand.SampleDesc,
				})
			}
		}
	}

	// Tier 1: Statements whose raw OFX/CSV AccountID lacks an active BANK_FEED rule
	bankFeedSuggestions := make([]fiber.Map, 0)
	var stmts []models.BankStatement
	if err := db.DB.Preload("ChartAccount").Where("TRIM(account_id) != ''").Order("id DESC").Limit(25).Find(&stmts).Error; err == nil {
		seenAcct := map[string]bool{}
		for _, st := range stmts {
			if seenAcct[st.AccountID] {
				continue
			}
			seenAcct[st.AccountID] = true
			ctx := utils.BankFeedMatchContext{
				AccountID:      st.AccountID,
				BankID:         st.BankID,
				Institution:    st.Institution,
				AccountSubType: st.AccountSubType,
				Filename:       st.DocumentURI,
			}
			covered := false
			for _, rule := range activeRules {
				if utils.EvaluateBankFeedRule(rule, ctx) {
					covered = true
					break
				}
			}
			if !covered {
				accName := ""
				if st.ChartAccount != nil {
					accName = st.ChartAccount.Name
				}
				bankFeedSuggestions = append(bankFeedSuggestions, fiber.Map{
					"ruleScope":            models.RuleScopeBankFeed,
					"accountId":            st.AccountID,
					"institution":          st.Institution,
					"accountSubType":       st.AccountSubType,
					"targetChartAccountId": st.ChartAccountID,
					"currentAccountName":   accName,
					"suggestedName":        fmt.Sprintf("Map feed %s", st.AccountID),
				})
			}
		}
	}

	// Tier 3: Recurring categorized expense line items lacking an EXPENSE_LINE_ITEM rule
	lineItemSuggestions := make([]fiber.Map, 0)
	if db.DB.Migrator().HasTable(&models.ExpenseLineItem{}) {
		type liRow struct {
			ChartAccountID uint   `json:"chartAccountId"`
			Count          int64  `json:"count"`
			SampleDesc     string `json:"sampleDesc"`
			Vendor         string `json:"vendor"`
		}
		var liRows []liRow
		db.DB.Raw(`
			SELECT eli.chart_account_id, COUNT(*) as count, MIN(eli.description) as sample_desc, MIN(e.vendor) as vendor
			FROM expense_line_items eli
			JOIN expenses e ON e.id = eli.expense_id
			WHERE eli.chart_account_id IS NOT NULL
			  AND COALESCE(e.review_status, '') NOT IN ('DELETED', 'IGNORED')
			  AND TRIM(eli.description) != ''
			GROUP BY eli.chart_account_id, LOWER(TRIM(eli.description))
			HAVING COUNT(*) >= 2
			ORDER BY count DESC
			LIMIT 20
		`).Scan(&liRows)

		for _, lr := range liRows {
			dummyLi := models.ExpenseLineItem{Description: lr.SampleDesc}
			dummyExp := models.Expense{Vendor: lr.Vendor}
			covered := false
			for _, rule := range activeRules {
				if utils.EvaluateLineItemRule(rule, dummyLi, dummyExp) {
					covered = true
					break
				}
			}
			if !covered && lr.ChartAccountID > 0 {
				var cat models.ChartAccount
				if err := db.DB.Where("id = ? AND active = ?", lr.ChartAccountID, true).First(&cat).Error; err == nil {
					lineItemSuggestions = append(lineItemSuggestions, fiber.Map{
						"ruleScope":         models.RuleScopeExpenseLineItem,
						"itemKeyword":       strings.TrimSpace(lr.SampleDesc),
						"vendor":            strings.TrimSpace(lr.Vendor),
						"suggestedName":     fmt.Sprintf("Line item %s → %s", strings.TrimSpace(lr.SampleDesc), cat.Name),
						"categoryAccountId": cat.ID,
						"categoryName":      cat.Name,
						"categoryCode":      cat.Code,
						"matchingCount":     lr.Count,
					})
				}
			}
		}
	}

	return c.JSON(fiber.Map{
		"suggestions":         suggestions,
		"bankFeedSuggestions": bankFeedSuggestions,
		"lineItemSuggestions": lineItemSuggestions,
	})
}
