package utils

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"reflex-tech-bookkeeping-app-api/events"
	"reflex-tech-bookkeeping-app-api/models"

	"gorm.io/gorm"
)

// BankFeedMatchContext captures metadata extracted from an OFX/QFX/QBO/CSV upload or BankStatement.
type BankFeedMatchContext struct {
	AccountID      string
	BankID         string
	Institution    string
	AccountSubType string
	Filename       string
}

// ApplyRulesOptions controls which rule tiers run and whether existing categorizations may be overwritten.
type ApplyRulesOptions struct {
	Scope             string `json:"scope"` // "ALL" | "BANK_FEED" | "TRANSACTION_EXPENSE" | "EXPENSE_LINE_ITEM"
	OverwriteExisting bool   `json:"overwriteExisting"`
}

// ApplyRulesResult reports updates across all 3 tiers.
type ApplyRulesResult struct {
	TotalUpdated        int `json:"totalUpdated"`
	StatementsUpdated   int `json:"statementsUpdated"`
	TransactionsUpdated int `json:"transactionsUpdated"`
	ExpensesUpdated     int `json:"expensesUpdated"`
	LineItemsUpdated    int `json:"lineItemsUpdated"`
}

// LineItemPreviewSample provides parent context when previewing Tier 3 rules.
type LineItemPreviewSample struct {
	ID             uint         `json:"id"`
	ExpenseID      uint         `json:"expenseId"`
	Vendor         string       `json:"vendor"`
	Description    string       `json:"description"`
	RawDescription string       `json:"rawDescription,omitempty"`
	Amount         models.Money `json:"amount"`
	IsPersonal     bool         `json:"isPersonal"`
	IsTaxExempt    bool         `json:"isTaxExempt"`
	ChartAccountID *uint        `json:"chartAccountId,omitempty"`
}

// RulePreviewResponse holds live preview matches for any of the 3 rule tiers.
type RulePreviewResponse struct {
	MatchCount            int                     `json:"matchCount"`
	TransactionMatchCount int                     `json:"transactionMatchCount,omitempty"`
	ExpenseMatchCount     int                     `json:"expenseMatchCount,omitempty"`
	SampleMatches         []models.BankTransaction `json:"sampleMatches"`
	SampleStatements      []models.BankStatement   `json:"sampleStatements,omitempty"`
	SampleExpenses        []models.Expense         `json:"sampleExpenses,omitempty"`
	SampleLineItems       []LineItemPreviewSample `json:"sampleLineItems,omitempty"`
}

func parseConditionsJSON(raw string) ([]models.RuleCondition, bool) {
	var conditions []models.RuleCondition
	if err := json.Unmarshal([]byte(raw), &conditions); err != nil || len(conditions) == 0 {
		return nil, false
	}
	return conditions, true
}

func evaluateConditionList(matchLogic string, conditions []models.RuleCondition, evalFn func(models.RuleCondition) bool) bool {
	isOr := strings.EqualFold(strings.TrimSpace(matchLogic), "OR")
	if isOr {
		for _, cond := range conditions {
			if evalFn(cond) {
				return true
			}
		}
		return false
	}
	for _, cond := range conditions {
		if !evalFn(cond) {
			return false
		}
	}
	return true
}

func evaluateStringOperator(val, op, target string) bool {
	lowerVal := strings.ToLower(val)
	lowerTarget := strings.ToLower(target)

	switch op {
	case "contains":
		return strings.Contains(lowerVal, lowerTarget)
	case "not_contains":
		return !strings.Contains(lowerVal, lowerTarget)
	case "equals", "eq", "==":
		return strings.EqualFold(strings.TrimSpace(val), target)
	case "not_equals", "neq", "!=":
		return !strings.EqualFold(strings.TrimSpace(val), target)
	case "starts_with":
		return strings.HasPrefix(lowerVal, lowerTarget)
	case "ends_with":
		return strings.HasSuffix(lowerVal, lowerTarget)
	case "regex", "matches":
		re, err := regexp.Compile("(?i)" + target)
		if err != nil {
			return false
		}
		return re.MatchString(val)
	default:
		return strings.Contains(lowerVal, lowerTarget)
	}
}

func evaluateNumericAmountCents(absCents int64, op, targetVal string) bool {
	targetFloat, err := strconv.ParseFloat(strings.ReplaceAll(targetVal, "$", ""), 64)
	if err != nil {
		return false
	}
	targetCents := int64(math.Round(math.Abs(targetFloat * 100)))

	switch op {
	case "equals", "equals_amount", "eq", "==":
		return absCents == targetCents
	case "greater_than", "gt", ">":
		return absCents > targetCents
	case "greater_than_or_equal", "gte", ">=":
		return absCents >= targetCents
	case "less_than", "lt", "<":
		return absCents < targetCents
	case "less_than_or_equal", "lte", "<=":
		return absCents <= targetCents
	default:
		return false
	}
}

func evaluateAccountIDCondition(accountIDPtr *uint, op, targetVal string) bool {
	if accountIDPtr == nil {
		return false
	}
	targetID, err := strconv.ParseUint(targetVal, 10, 64)
	if err != nil {
		return false
	}
	if op == "not_equals" || op == "!=" {
		return uint(targetID) != *accountIDPtr
	}
	return uint(targetID) == *accountIDPtr
}

func extractRawFromNotes(notes string) string {
	for _, line := range strings.Split(notes, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Raw: ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "Raw: "))
		}
	}
	return ""
}

func matchesAnyText(op, targetVal string, candidates ...string) bool {
	isNegative := op == "not_contains" || op == "not_equals" || op == "neq" || op == "!="
	nonEmpty := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if strings.TrimSpace(c) != "" {
			nonEmpty = append(nonEmpty, c)
		}
	}
	if len(nonEmpty) == 0 {
		return evaluateStringOperator("", op, targetVal)
	}
	if isNegative {
		for _, c := range nonEmpty {
			if !evaluateStringOperator(c, op, targetVal) {
				return false
			}
		}
		return true
	}
	for _, c := range nonEmpty {
		if evaluateStringOperator(c, op, targetVal) {
			return true
		}
	}
	return false
}

func appendNoteIfMissing(existing, addition string) (string, bool) {
	cleanAdd := strings.TrimSpace(addition)
	if cleanAdd == "" {
		return existing, false
	}
	if strings.TrimSpace(existing) == "" {
		return cleanAdd, true
	}
	if strings.Contains(existing, cleanAdd) {
		return existing, false
	}
	return existing + "\n" + cleanAdd, true
}

func recordRuleApplyMetric(db *gorm.DB, ruleID uint) {
	if db == nil || ruleID == 0 {
		return
	}
	now := time.Now().UTC()
	db.Model(&models.BankRule{}).Where("id = ?", ruleID).Updates(map[string]interface{}{
		"apply_count":     gorm.Expr("apply_count + 1"),
		"last_applied_at": now,
	})
}

func parseRuleSplits(raw string) []models.RuleSplitSpec {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var specs []models.RuleSplitSpec
	if err := json.Unmarshal([]byte(trimmed), &specs); err != nil || len(specs) < 2 {
		return nil
	}
	var totalPct float64
	for _, s := range specs {
		if s.Percentage <= 0 || (s.ChartAccountID == 0 && !s.IsPersonal) {
			return nil
		}
		totalPct += s.Percentage
	}
	if math.Abs(totalPct-100.0) > 0.05 {
		return nil
	}
	return specs
}

func allocatePercentageCents(totalAbsCents int64, specs []models.RuleSplitSpec) []int64 {
	n := len(specs)
	out := make([]int64, n)
	if totalAbsCents == 0 || n == 0 {
		return out
	}
	type rem struct {
		idx  int
		frac float64
	}
	rems := make([]rem, n)
	var assigned int64
	for i, s := range specs {
		exact := float64(totalAbsCents) * (s.Percentage / 100.0)
		fl := int64(math.Floor(exact))
		out[i] = fl
		assigned += fl
		rems[i] = rem{idx: i, frac: exact - float64(fl)}
	}
	diff := totalAbsCents - assigned
	for diff > 0 {
		best := 0
		for i := 1; i < len(rems); i++ {
			if rems[i].frac > rems[best].frac {
				best = i
			}
		}
		out[rems[best].idx]++
		rems[best].frac = -1
		diff--
	}
	return out
}

func isNormalizationOnlyRule(rule models.BankRule) bool {
	switch rule.EffectiveScope() {
	case models.RuleScopeExpenseLineItem:
		return rule.CategoryAccountID == nil && !rule.MarkLinePersonal && !rule.MarkLineTaxExempt
	case models.RuleScopeTransactionExpense:
		return rule.CategoryAccountID == nil &&
			!rule.IsTransfer &&
			rule.TransferAccountID == nil &&
			!rule.MarkPersonalDraw &&
			strings.TrimSpace(rule.SplitsJSON) == "" &&
			!rule.AutoConfirm &&
			!rule.AutoExclude
	default:
		return false
	}
}

func shouldContinueRule(rule models.BankRule) bool {
	return rule.ContinueMatching || isNormalizationOnlyRule(rule)
}

// =========================================================================
// Tier 1: BANK_FEED Rules (OFX / QFX / QBO / CSV Statement Account Mapping)
// =========================================================================

// EvaluateBankFeedCondition tests a single condition against statement upload metadata.
func EvaluateBankFeedCondition(cond models.RuleCondition, ctx BankFeedMatchContext) bool {
	field := strings.ToLower(strings.TrimSpace(cond.Field))
	op := strings.ToLower(strings.TrimSpace(cond.Operator))
	targetVal := strings.TrimSpace(cond.Value)

	switch field {
	case "ofx_account_id", "account_id":
		return evaluateStringOperator(ctx.AccountID, op, targetVal)
	case "bank_id":
		return evaluateStringOperator(ctx.BankID, op, targetVal)
	case "institution", "org":
		return evaluateStringOperator(ctx.Institution, op, targetVal)
	case "account_type", "account_sub_type":
		return evaluateStringOperator(ctx.AccountSubType, op, targetVal)
	case "filename", "document_uri":
		base := filepath.Base(ctx.Filename)
		return matchesAnyText(op, targetVal, base, ctx.Filename)
	default:
		return matchesAnyText(op, targetVal, ctx.AccountID, ctx.Institution, ctx.BankID, filepath.Base(ctx.Filename))
	}
}

// EvaluateBankFeedRule tests whether an active BANK_FEED rule matches the statement upload context.
func EvaluateBankFeedRule(rule models.BankRule, ctx BankFeedMatchContext) bool {
	if !rule.Active || rule.EffectiveScope() != models.RuleScopeBankFeed {
		return false
	}
	conditions, ok := parseConditionsJSON(rule.ConditionsJSON)
	if !ok {
		return false
	}
	return evaluateConditionList(rule.MatchLogic, conditions, func(cond models.RuleCondition) bool {
		return EvaluateBankFeedCondition(cond, ctx)
	})
}

// MatchBankFeedRule returns the highest-priority active BANK_FEED rule matching the context.
func MatchBankFeedRule(database *gorm.DB, ctx BankFeedMatchContext) *models.BankRule {
	if database == nil {
		return nil
	}
	var rules []models.BankRule
	if err := database.Where("active = ? AND rule_scope = ?", true, models.RuleScopeBankFeed).
		Order("priority ASC, id ASC").Find(&rules).Error; err != nil {
		return nil
	}
	for i := range rules {
		if EvaluateBankFeedRule(rules[i], ctx) {
			return &rules[i]
		}
	}
	return nil
}

// =========================================================================
// Tier 2: TRANSACTION_EXPENSE Rules (Transactions & Expenses)
// =========================================================================

// EvaluateCondition tests a single condition against a BankTransaction.
func EvaluateCondition(cond models.RuleCondition, tx models.BankTransaction) bool {
	field := strings.ToLower(strings.TrimSpace(cond.Field))
	op := strings.ToLower(strings.TrimSpace(cond.Operator))
	targetVal := strings.TrimSpace(cond.Value)

	switch field {
	case "description", "vendor", "payee":
		return matchesAnyText(op, targetVal, tx.Description, tx.RawDescription, extractRawFromNotes(tx.Notes))
	case "amount":
		return evaluateNumericAmountCents(tx.Amount.Abs().Cents, op, targetVal)
	case "direction":
		dir := "OUTFLOW"
		if tx.Amount.Cents > 0 {
			dir = "INFLOW"
		}
		normTarget := strings.ToUpper(targetVal)
		if normTarget == "DEBIT" || normTarget == "CHARGE" {
			normTarget = "OUTFLOW"
		} else if normTarget == "CREDIT" || normTarget == "DEPOSIT" || normTarget == "REFUND" {
			normTarget = "INFLOW"
		}
		return evaluateStringOperator(dir, op, normTarget)
	case "transaction_type", "type":
		return evaluateStringOperator(tx.TransactionType, op, targetVal)
	case "chart_account_id", "account_id":
		return evaluateAccountIDCondition(tx.ChartAccountID, op, targetVal)
	default:
		return matchesAnyText(op, targetVal, tx.Description, tx.RawDescription, extractRawFromNotes(tx.Notes))
	}
}

// EvaluateRule tests whether an active TRANSACTION_EXPENSE rule matches a BankTransaction.
func EvaluateRule(rule models.BankRule, tx models.BankTransaction) bool {
	if !rule.Active || rule.EffectiveScope() != models.RuleScopeTransactionExpense {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(rule.TargetRecordType), "EXPENSE") {
		return false
	}
	conditions, ok := parseConditionsJSON(rule.ConditionsJSON)
	if !ok {
		return false
	}
	return evaluateConditionList(rule.MatchLogic, conditions, func(cond models.RuleCondition) bool {
		return EvaluateCondition(cond, tx)
	})
}

// ApplyBankRulesToTransaction evaluates Tier 2 rules in priority order with chaining support.
// Normalization-only rules (or rules with ContinueMatching) normalize without blocking categorization/split rules.
func ApplyBankRulesToTransaction(tx *models.BankTransaction, db *gorm.DB) (*models.BankRule, bool) {
	if db == nil || tx == nil {
		return nil, false
	}
	var rules []models.BankRule
	if err := db.Where("active = ? AND (rule_scope = ? OR rule_scope = '' OR rule_scope IS NULL)", true, models.RuleScopeTransactionExpense).
		Order("priority ASC, id ASC").Find(&rules).Error; err != nil {
		return nil, false
	}

	sys := LoadSystemAccountIDs(db)
	if strings.TrimSpace(tx.RawDescription) == "" && strings.TrimSpace(tx.Description) != "" {
		tx.RawDescription = tx.Description
	}

	var firstMatched *models.BankRule
	anyModified := false
	hasRenamed := false
	hasCategorized := false
	hasReviewed := false

	for i := range rules {
		rule := &rules[i]
		if !EvaluateRule(*rule, *tx) {
			continue
		}
		if firstMatched == nil {
			firstMatched = rule
		}
		ruleModified := false

		// 1. Clean Vendor / Description Renaming
		if !hasRenamed && strings.TrimSpace(rule.RenamedVendor) != "" {
			renamed := strings.TrimSpace(rule.RenamedVendor)
			if tx.Description != renamed {
				if strings.TrimSpace(tx.RawDescription) == "" {
					tx.RawDescription = tx.Description
				}
				if !strings.Contains(tx.Notes, "Raw: ") {
					tx.Notes, _ = appendNoteIfMissing(tx.Notes, "Raw: "+tx.Description)
				}
				tx.Description = renamed
				ruleModified = true
			}
			hasRenamed = true
		}

		// 2. Notes / Annotation
		if nextNotes, changed := appendNoteIfMissing(tx.Notes, rule.Notes); changed {
			tx.Notes = nextNotes
			ruleModified = true
		}

		// 3. Categorization / Splits / Transfer / Personal Draw
		if !hasCategorized {
			if rule.MarkPersonalDraw && sys.OwnerDrawID > 0 {
				drawID := sys.OwnerDrawID
				tx.CategoryAccountID = &drawID
				tx.DirectSplits = nil
				ruleModified = true
				hasCategorized = true
			} else if rule.IsTransfer && rule.TransferAccountID != nil {
				tx.CategoryAccountID = rule.TransferAccountID
				tx.DirectSplits = nil
				tx.AllocationStatus = "BALANCED"
				ruleModified = true
				hasCategorized = true
			} else if specs := parseRuleSplits(rule.SplitsJSON); len(specs) >= 2 {
				allocCents := allocatePercentageCents(tx.Amount.Abs().Cents, specs)
				sign := int64(1)
				if tx.Amount.Cents < 0 {
					sign = -1
				}
				splits := make([]models.BankTransactionSplit, 0, len(specs))
				for idx, sp := range specs {
					catID := sp.ChartAccountID
					if sp.IsPersonal && sys.OwnerDrawID > 0 {
						catID = sys.OwnerDrawID
					}
					catPtr := catID
					desc := strings.TrimSpace(sp.Description)
					if desc == "" {
						desc = tx.Description
					}
					splits = append(splits, models.BankTransactionSplit{
						LineOrder:      idx,
						Description:    desc,
						Amount:         models.Money{Cents: sign * allocCents[idx]},
						IsPersonal:     sp.IsPersonal,
						ChartAccountID: &catPtr,
					})
				}
				tx.CategoryAccountID = nil
				tx.DirectSplits = splits
				ruleModified = true
				hasCategorized = true
			} else if rule.CategoryAccountID != nil {
				tx.CategoryAccountID = rule.CategoryAccountID
				ruleModified = true
				hasCategorized = true
			}
		}

		// 4. Review Actions
		if !hasReviewed {
			if rule.AutoExclude {
				tx.ReviewStatus = "IGNORED"
				if strings.TrimSpace(rule.ExclusionReason) != "" {
					tx.ExclusionReason = rule.ExclusionReason
				} else {
					tx.ExclusionReason = "PERSONAL"
				}
				ruleModified = true
				hasReviewed = true
			} else if rule.AutoConfirm {
				inClosedPeriod := IsDateInClosedPeriod(tx.Date) || strings.Contains(tx.Notes, "[CLOSED PERIOD")
				if !inClosedPeriod && (tx.ReviewStatus == "" || tx.ReviewStatus == "PENDING") {
					tx.ReviewStatus = "APPROVED"
					ruleModified = true
				}
				hasReviewed = true
			}
		}

		if ruleModified {
			anyModified = true
			recordRuleApplyMetric(db, rule.ID)
		}

		if !shouldContinueRule(*rule) {
			break
		}
	}

	return firstMatched, anyModified
}

// EvaluateConditionForExpense tests a single condition against an Expense.
func EvaluateConditionForExpense(cond models.RuleCondition, exp models.Expense) bool {
	field := strings.ToLower(strings.TrimSpace(cond.Field))
	op := strings.ToLower(strings.TrimSpace(cond.Operator))
	targetVal := strings.TrimSpace(cond.Value)

	switch field {
	case "description", "vendor", "payee":
		return matchesAnyText(op, targetVal, exp.Vendor, exp.RawVendor, exp.Description, extractRawFromNotes(exp.Notes))
	case "amount":
		return evaluateNumericAmountCents(exp.Amount.Abs().Cents, op, targetVal)
	case "direction":
		dir := "OUTFLOW"
		if exp.IsRefund || exp.Amount.Cents < 0 {
			dir = "INFLOW"
		}
		normTarget := strings.ToUpper(targetVal)
		if normTarget == "DEBIT" || normTarget == "CHARGE" {
			normTarget = "OUTFLOW"
		} else if normTarget == "CREDIT" || normTarget == "DEPOSIT" || normTarget == "REFUND" {
			normTarget = "INFLOW"
		}
		return evaluateStringOperator(dir, op, normTarget)
	case "chart_account_id", "account_id":
		return evaluateAccountIDCondition(exp.PaymentAccountID, op, targetVal)
	case "category_account_id":
		return evaluateAccountIDCondition(exp.ChartAccountID, op, targetVal)
	default:
		return matchesAnyText(op, targetVal, exp.Vendor, exp.RawVendor, exp.Description, extractRawFromNotes(exp.Notes))
	}
}

// EvaluateRuleForExpense tests whether an active TRANSACTION_EXPENSE rule matches an Expense.
func EvaluateRuleForExpense(rule models.BankRule, exp models.Expense) bool {
	if !rule.Active || rule.EffectiveScope() != models.RuleScopeTransactionExpense {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(rule.TargetRecordType), "TRANSACTION") {
		return false
	}
	conditions, ok := parseConditionsJSON(rule.ConditionsJSON)
	if !ok {
		return false
	}
	return evaluateConditionList(rule.MatchLogic, conditions, func(cond models.RuleCondition) bool {
		return EvaluateConditionForExpense(cond, exp)
	})
}

// ApplyBankRulesToExpense evaluates Tier 2 header rules (with chaining) followed by Tier 3 line-item rules.
func ApplyBankRulesToExpense(exp *models.Expense, db *gorm.DB) (*models.BankRule, bool) {
	if db == nil || exp == nil {
		return nil, false
	}
	var rules []models.BankRule
	if err := db.Where("active = ? AND (rule_scope = ? OR rule_scope = '' OR rule_scope IS NULL)", true, models.RuleScopeTransactionExpense).
		Order("priority ASC, id ASC").Find(&rules).Error; err != nil {
		return nil, false
	}

	sys := LoadSystemAccountIDs(db)
	if strings.TrimSpace(exp.RawVendor) == "" && strings.TrimSpace(exp.Vendor) != "" {
		exp.RawVendor = exp.Vendor
	}

	var firstMatched *models.BankRule
	var headerFallbackCatID *uint
	anyModified := false
	hasRenamed := false
	hasCategorized := false
	hasReviewed := false

	for i := range rules {
		rule := &rules[i]
		if !EvaluateRuleForExpense(*rule, *exp) {
			continue
		}
		if firstMatched == nil {
			firstMatched = rule
		}
		ruleModified := false

		// 1. Vendor directory linking + Vendor name normalization
		if rule.VendorID != nil && (exp.VendorID == nil || *exp.VendorID != *rule.VendorID) {
			exp.VendorID = rule.VendorID
			ruleModified = true
			if !hasRenamed && strings.TrimSpace(rule.RenamedVendor) == "" {
				var v models.Vendor
				if err := db.First(&v, *rule.VendorID).Error; err == nil && strings.TrimSpace(v.Name) != "" && exp.Vendor != v.Name {
					if !strings.Contains(exp.Notes, "Raw: ") {
						exp.Notes, _ = appendNoteIfMissing(exp.Notes, "Raw: "+exp.Vendor)
					}
					exp.Vendor = v.Name
					hasRenamed = true
				}
			}
		}

		if !hasRenamed && strings.TrimSpace(rule.RenamedVendor) != "" {
			renamed := strings.TrimSpace(rule.RenamedVendor)
			if strings.TrimSpace(exp.Vendor) != renamed {
				if strings.TrimSpace(exp.RawVendor) == "" {
					exp.RawVendor = exp.Vendor
				}
				if !strings.Contains(exp.Notes, "Raw: ") {
					exp.Notes, _ = appendNoteIfMissing(exp.Notes, "Raw: "+exp.Vendor)
				}
				exp.Vendor = renamed
				ruleModified = true
			}
			hasRenamed = true
		}

		// 2. Notes
		if nextNotes, changed := appendNoteIfMissing(exp.Notes, rule.Notes); changed {
			exp.Notes = nextNotes
			ruleModified = true
		}

		// 3. Categorization / Splits / Personal Draw
		if !hasCategorized {
			if rule.MarkPersonalDraw && sys.OwnerDrawID > 0 {
				drawID := sys.OwnerDrawID
				exp.ChartAccountID = &drawID
				for liIdx := range exp.LineItems {
					exp.LineItems[liIdx].IsPersonal = true
					exp.LineItems[liIdx].ChartAccountID = &drawID
				}
				ruleModified = true
				hasCategorized = true
			} else if specs := parseRuleSplits(rule.SplitsJSON); len(specs) >= 2 && len(exp.LineItems) <= 1 {
				baseCents := exp.Subtotal.Abs().Cents
				if baseCents == 0 {
					baseCents = exp.Amount.Abs().Cents
				}
				allocCents := allocatePercentageCents(baseCents, specs)
				newLines := make([]models.ExpenseLineItem, 0, len(specs))
				for idx, sp := range specs {
					catID := sp.ChartAccountID
					if sp.IsPersonal && sys.OwnerDrawID > 0 {
						catID = sys.OwnerDrawID
					}
					catPtr := catID
					desc := strings.TrimSpace(sp.Description)
					if desc == "" {
						desc = exp.Description
						if desc == "" {
							desc = exp.Vendor
						}
					}
					newLines = append(newLines, models.ExpenseLineItem{
						ExpenseID:      exp.ID,
						LineOrder:      idx,
						Description:    desc,
						RawDescription: desc,
						Quantity:       1,
						UnitPrice:      models.Money{Cents: allocCents[idx]},
						Amount:         models.Money{Cents: allocCents[idx]},
						IsPersonal:     sp.IsPersonal,
						ChartAccountID: &catPtr,
						InvoiceID:      exp.InvoiceID,
					})
				}
				exp.LineItems = newLines
				exp.ChartAccountID = nil
				ruleModified = true
				hasCategorized = true
			} else if rule.CategoryAccountID != nil {
				if exp.ChartAccountID == nil || *exp.ChartAccountID != *rule.CategoryAccountID {
					exp.ChartAccountID = rule.CategoryAccountID
					ruleModified = true
				}
				headerFallbackCatID = rule.CategoryAccountID
				hasCategorized = true
			}
		}

		// 4. Review Actions
		if !hasReviewed {
			if rule.AutoExclude {
				exp.ReviewStatus = "IGNORED"
				if strings.TrimSpace(rule.ExclusionReason) != "" {
					exp.ExclusionReason = rule.ExclusionReason
				} else {
					exp.ExclusionReason = "PERSONAL"
				}
				ruleModified = true
				hasReviewed = true
			} else if rule.AutoConfirm {
				hasUnknownLine := false
				for _, li := range exp.LineItems {
					if li.IsUnknownItem {
						hasUnknownLine = true
						break
					}
				}
				hasBlockingWarning := IsDateInClosedPeriod(exp.Timestamp) ||
					strings.Contains(exp.Notes, "[MISSING AMOUNT") ||
					strings.Contains(exp.Notes, "[MISSING DATE") ||
					strings.Contains(exp.Notes, "[CLOSED PERIOD") ||
					hasUnknownLine
				if !hasBlockingWarning && (exp.ReviewStatus == "" || exp.ReviewStatus == "PENDING") {
					exp.ReviewStatus = "APPROVED"
					ruleModified = true
				}
				hasReviewed = true
			}
		}

		if ruleModified {
			anyModified = true
			recordRuleApplyMetric(db, rule.ID)
		}

		if !shouldContinueRule(*rule) {
			break
		}
	}

	// Stage 3: Evaluate EXPENSE_LINE_ITEM rules after Stage 2 vendor normalization!
	if _, lineModified := ApplyLineItemRulesToExpense(exp, db); lineModified {
		anyModified = true
	}

	// Fill any remaining uncategorized non-unknown line items with Stage 2 header category
	if headerFallbackCatID != nil {
		for liIdx := range exp.LineItems {
			li := &exp.LineItems[liIdx]
			if !li.IsUnknownItem && !li.IsPersonal && li.ChartAccountID == nil {
				li.ChartAccountID = headerFallbackCatID
				anyModified = true
			}
		}
	}

	return firstMatched, anyModified
}

// =========================================================================
// Tier 3: EXPENSE_LINE_ITEM Rules (Per-Line Normalization & Categorization)
// =========================================================================

// EvaluateLineItemCondition tests a single condition against an ExpenseLineItem and its parent Expense.
func EvaluateLineItemCondition(cond models.RuleCondition, li models.ExpenseLineItem, exp models.Expense) bool {
	field := strings.ToLower(strings.TrimSpace(cond.Field))
	op := strings.ToLower(strings.TrimSpace(cond.Operator))
	targetVal := strings.TrimSpace(cond.Value)

	switch field {
	case "item_description", "description":
		return matchesAnyText(op, targetVal, li.Description, li.RawDescription)
	case "vendor", "payee":
		return matchesAnyText(op, targetVal, exp.Vendor, exp.RawVendor)
	case "amount":
		amtCents := li.TotalLineAmount.Abs().Cents
		if amtCents == 0 {
			amtCents = li.Amount.Abs().Cents
		}
		return evaluateNumericAmountCents(amtCents, op, targetVal)
	case "is_unknown_item":
		valStr := "false"
		if li.IsUnknownItem {
			valStr = "true"
		}
		return evaluateStringOperator(valStr, op, targetVal)
	default:
		return matchesAnyText(op, targetVal, li.Description, li.RawDescription)
	}
}

// EvaluateLineItemRule tests whether an active EXPENSE_LINE_ITEM rule matches a line item.
func EvaluateLineItemRule(rule models.BankRule, li models.ExpenseLineItem, exp models.Expense) bool {
	if !rule.Active || rule.EffectiveScope() != models.RuleScopeExpenseLineItem {
		return false
	}
	if vf := strings.TrimSpace(rule.VendorFilter); vf != "" {
		if !matchesAnyText("contains", vf, exp.Vendor, exp.RawVendor) {
			return false
		}
	}
	conditions, ok := parseConditionsJSON(rule.ConditionsJSON)
	if !ok {
		return false
	}
	return evaluateConditionList(rule.MatchLogic, conditions, func(cond models.RuleCondition) bool {
		return EvaluateLineItemCondition(cond, li, exp)
	})
}

func applyLineItemRulesToLine(
	li *models.ExpenseLineItem,
	exp models.Expense,
	rules []models.BankRule,
	sys SystemAccountIDs,
	db *gorm.DB,
	overwrite bool,
) bool {
	if strings.TrimSpace(li.RawDescription) == "" && strings.TrimSpace(li.Description) != "" {
		li.RawDescription = li.Description
	}
	wasUnknown := li.IsUnknownItem
	anyLineMod := false
	hasRenamed := false
	hasCategorized := false

	for i := range rules {
		rule := &rules[i]
		if !EvaluateLineItemRule(*rule, *li, exp) {
			continue
		}
		ruleMod := false

		if !hasRenamed && strings.TrimSpace(rule.NormalizedItemName) != "" {
			clean := strings.TrimSpace(rule.NormalizedItemName)
			if li.Description != clean {
				if strings.TrimSpace(li.RawDescription) == "" {
					li.RawDescription = li.Description
				}
				li.Description = clean
				li.IsUnknownItem = false
				ruleMod = true
			}
			hasRenamed = true
		}

		if rule.MarkLineTaxExempt && !li.IsTaxExempt {
			li.IsTaxExempt = true
			ruleMod = true
		}

		if !hasCategorized {
			if rule.MarkLinePersonal && sys.OwnerDrawID > 0 {
				if !li.IsPersonal || li.ChartAccountID == nil || *li.ChartAccountID != sys.OwnerDrawID {
					drawID := sys.OwnerDrawID
					li.IsPersonal = true
					li.IsUnknownItem = false
					li.ChartAccountID = &drawID
					ruleMod = true
				}
				hasCategorized = true
			} else if rule.CategoryAccountID != nil {
				if overwrite || li.ChartAccountID == nil || wasUnknown {
					if li.ChartAccountID == nil || *li.ChartAccountID != *rule.CategoryAccountID || wasUnknown {
						catID := *rule.CategoryAccountID
						li.ChartAccountID = &catID
						li.IsUnknownItem = false
						ruleMod = true
					}
					hasCategorized = true
				}
			}
		}

		if ruleMod {
			anyLineMod = true
			recordRuleApplyMetric(db, rule.ID)
		}

		if !shouldContinueRule(*rule) {
			break
		}
	}

	return anyLineMod
}

// ApplyLineItemRulesToExpense evaluates all active EXPENSE_LINE_ITEM rules across an Expense's line items.
func ApplyLineItemRulesToExpense(exp *models.Expense, db *gorm.DB) (int, bool) {
	if db == nil || exp == nil || len(exp.LineItems) == 0 {
		return 0, false
	}
	var rules []models.BankRule
	if err := db.Where("active = ? AND rule_scope = ?", true, models.RuleScopeExpenseLineItem).
		Order("priority ASC, id ASC").Find(&rules).Error; err != nil || len(rules) == 0 {
		return 0, false
	}

	sys := LoadSystemAccountIDs(db)
	linesModified := 0
	for liIdx := range exp.LineItems {
		if applyLineItemRulesToLine(&exp.LineItems[liIdx], *exp, rules, sys, db, true) {
			linesModified++
		}
	}
	return linesModified, linesModified > 0
}

// =========================================================================
// Retroactive Apply & 3-Tier Live Preview
// =========================================================================

// ApplyAllRulesToExisting runs all active rules across open-period items without overwriting existing categories.
func ApplyAllRulesToExisting(db *gorm.DB) (int, error) {
	res, err := ApplyAllRulesWithOptions(db, ApplyRulesOptions{Scope: "ALL", OverwriteExisting: false})
	return res.TotalUpdated, err
}

// ApplyAllRulesWithOptions executes active rules across the requested scope(s) in pipeline order:
// BANK_FEED -> TRANSACTION_EXPENSE -> EXPENSE_LINE_ITEM.
func ApplyAllRulesWithOptions(db *gorm.DB, opts ApplyRulesOptions) (ApplyRulesResult, error) {
	var res ApplyRulesResult
	if db == nil {
		return res, fmt.Errorf("nil database")
	}

	scope := strings.ToUpper(strings.TrimSpace(opts.Scope))
	if scope == "" {
		scope = "ALL"
	}

	var allRules []models.BankRule
	if err := db.Where("active = ?", true).Order("priority ASC, id ASC").Find(&allRules).Error; err != nil {
		return res, err
	}
	if len(allRules) == 0 {
		return res, nil
	}

	var feedRules, txExpRules, lineRules []models.BankRule
	for _, r := range allRules {
		switch r.EffectiveScope() {
		case models.RuleScopeBankFeed:
			feedRules = append(feedRules, r)
		case models.RuleScopeExpenseLineItem:
			lineRules = append(lineRules, r)
		default:
			txExpRules = append(txExpRules, r)
		}
	}

	sys := LoadSystemAccountIDs(db)
	anyAccountUpdated := false

	// ── Stage 1: BANK_FEED rules on existing BankStatements & ChartAccounts ───
	updatedAccountIDs := map[uint]bool{}
	if (scope == "ALL" || scope == models.RuleScopeBankFeed) && len(feedRules) > 0 {
		var statements []models.BankStatement
		if err := db.Find(&statements).Error; err == nil {
			for _, stmt := range statements {
				ctx := BankFeedMatchContext{
					AccountID:      stmt.AccountID,
					BankID:         stmt.BankID,
					Institution:    stmt.Institution,
					AccountSubType: stmt.AccountSubType,
					Filename:       stmt.DocumentURI,
				}
				for _, r := range feedRules {
					if !EvaluateBankFeedRule(r, ctx) {
						continue
					}
					stmtModified := false
					cleanName := strings.TrimSpace(r.NormalizedAccountName)
					if r.TargetChartAccountID != nil {
						var targetAcc models.ChartAccount
						if err := db.Where("id = ? AND active = ?", *r.TargetChartAccountID, true).First(&targetAcc).Error; err == nil {
							if cleanName != "" && targetAcc.Name != cleanName {
								db.Model(&targetAcc).Update("name", cleanName)
								anyAccountUpdated = true
								updatedAccountIDs[targetAcc.ID] = true
								stmtModified = true
							}
							if stmt.ChartAccountID == nil || *stmt.ChartAccountID != targetAcc.ID {
								if opts.OverwriteExisting || stmt.ChartAccountID == nil {
									db.Model(&models.BankStatement{}).Where("id = ?", stmt.ID).Update("chart_account_id", targetAcc.ID)
									stmtModified = true
								}
							}
							var stmtTxs []models.BankTransaction
							db.Where("bank_statement_id = ? AND COALESCE(review_status, '') != 'DELETED'", stmt.ID).Find(&stmtTxs)
							for _, stx := range stmtTxs {
								if IsDateInClosedPeriod(stx.Date) {
									continue
								}
								if stx.ChartAccountID == nil || (opts.OverwriteExisting && *stx.ChartAccountID != targetAcc.ID) {
									db.Model(&models.BankTransaction{}).Where("id = ?", stx.ID).Update("chart_account_id", targetAcc.ID)
									_ = SyncBankTransactionJournalEntry(db, stx.ID)
									stmtModified = true
								}
							}
						}
					} else if cleanName != "" && stmt.ChartAccountID != nil {
						var curAcc models.ChartAccount
						if err := db.First(&curAcc, *stmt.ChartAccountID).Error; err == nil && curAcc.Name != cleanName {
							db.Model(&curAcc).Update("name", cleanName)
							anyAccountUpdated = true
							updatedAccountIDs[curAcc.ID] = true
							stmtModified = true
						}
					}
					if stmtModified {
						res.StatementsUpdated++
						recordRuleApplyMetric(db, r.ID)
					}
					break
				}
			}
		}

		// Also evaluate BANK_FEED rules directly against ChartAccounts with ofx_account_id
		// (covers manual transactions or accounts without a matching BankStatement row).
		var accountsWithOfx []models.ChartAccount
		if err := db.Where("active = ? AND ofx_account_id IS NOT NULL AND TRIM(ofx_account_id) != ''", true).Find(&accountsWithOfx).Error; err == nil {
			for _, acc := range accountsWithOfx {
				if updatedAccountIDs[acc.ID] || acc.OfxAccountID == nil {
					continue
				}
				ctx := BankFeedMatchContext{
					AccountID: strings.TrimSpace(*acc.OfxAccountID),
				}
				for _, r := range feedRules {
					if !EvaluateBankFeedRule(r, ctx) {
						continue
					}
					cleanName := strings.TrimSpace(r.NormalizedAccountName)
					acctMod := false
					if r.TargetChartAccountID != nil {
						var targetAcc models.ChartAccount
						if err := db.Where("id = ? AND active = ?", *r.TargetChartAccountID, true).First(&targetAcc).Error; err == nil {
							if cleanName != "" && targetAcc.Name != cleanName && !updatedAccountIDs[targetAcc.ID] {
								db.Model(&targetAcc).Update("name", cleanName)
								anyAccountUpdated = true
								updatedAccountIDs[targetAcc.ID] = true
								acctMod = true
							}
							if targetAcc.ID != acc.ID && opts.OverwriteExisting {
								var orphanTxs []models.BankTransaction
								db.Where("chart_account_id = ? AND COALESCE(review_status, '') != 'DELETED'", acc.ID).Find(&orphanTxs)
								for _, otx := range orphanTxs {
									if IsDateInClosedPeriod(otx.Date) {
										continue
									}
									db.Model(&models.BankTransaction{}).Where("id = ?", otx.ID).Update("chart_account_id", targetAcc.ID)
									_ = SyncBankTransactionJournalEntry(db, otx.ID)
									acctMod = true
								}
							}
						}
					} else if cleanName != "" && acc.Name != cleanName {
						db.Model(&acc).Update("name", cleanName)
						anyAccountUpdated = true
						updatedAccountIDs[acc.ID] = true
						acctMod = true
					}
					if acctMod {
						res.StatementsUpdated++
						recordRuleApplyMetric(db, r.ID)
					}
					break
				}
			}
		}
	}

	// ── Stage 2: TRANSACTION_EXPENSE rules on BankTransactions & Expenses ────
	if (scope == "ALL" || scope == models.RuleScopeTransactionExpense) && len(txExpRules) > 0 {
		// 2A. Open transactions
		var transactions []models.BankTransaction
		if err := db.Preload("DirectSplits").Where("COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED')").Find(&transactions).Error; err != nil {
			return res, err
		}
		for i := range transactions {
			tx := &transactions[i]
			if IsDateInClosedPeriod(tx.Date) {
				continue
			}

			hasRenamed := false
			hasCategorized := !opts.OverwriteExisting && (tx.CategoryAccountID != nil || len(tx.DirectSplits) > 0)
			hasReviewed := false
			txAnyMod := false
			updates := map[string]interface{}{}
			var newSplits []models.BankTransactionSplit
			replaceSplits := false

			for _, rule := range txExpRules {
				if !EvaluateRule(rule, *tx) {
					continue
				}
				ruleMod := false

				if !hasRenamed && strings.TrimSpace(rule.RenamedVendor) != "" {
					renamed := strings.TrimSpace(rule.RenamedVendor)
					if tx.Description != renamed {
						if strings.TrimSpace(tx.RawDescription) == "" {
							tx.RawDescription = tx.Description
							updates["raw_description"] = tx.RawDescription
						}
						if !strings.Contains(tx.Notes, "Raw: ") {
							if nextNotes, ch := appendNoteIfMissing(tx.Notes, "Raw: "+tx.Description); ch {
								tx.Notes = nextNotes
								updates["notes"] = nextNotes
							}
						}
						tx.Description = renamed
						updates["description"] = renamed
						ruleMod = true
					}
					hasRenamed = true
				}

				if nextNotes, ch := appendNoteIfMissing(tx.Notes, rule.Notes); ch {
					tx.Notes = nextNotes
					updates["notes"] = nextNotes
					ruleMod = true
				}

				if !hasCategorized {
					if rule.MarkPersonalDraw && sys.OwnerDrawID > 0 {
						drawID := sys.OwnerDrawID
						tx.CategoryAccountID = &drawID
						updates["category_account_id"] = drawID
						if len(tx.DirectSplits) > 0 {
							replaceSplits = true
							newSplits = nil
						}
						ruleMod = true
						hasCategorized = true
					} else if rule.IsTransfer && rule.TransferAccountID != nil {
						tID := *rule.TransferAccountID
						tx.CategoryAccountID = &tID
						tx.AllocationStatus = "BALANCED"
						updates["category_account_id"] = tID
						updates["allocation_status"] = "BALANCED"
						if len(tx.DirectSplits) > 0 {
							replaceSplits = true
							newSplits = nil
						}
						ruleMod = true
						hasCategorized = true
					} else if specs := parseRuleSplits(rule.SplitsJSON); len(specs) >= 2 {
						allocCents := allocatePercentageCents(tx.Amount.Abs().Cents, specs)
						sign := int64(1)
						if tx.Amount.Cents < 0 {
							sign = -1
						}
						newSplits = make([]models.BankTransactionSplit, 0, len(specs))
						for idx, sp := range specs {
							catID := sp.ChartAccountID
							if sp.IsPersonal && sys.OwnerDrawID > 0 {
								catID = sys.OwnerDrawID
							}
							catPtr := catID
							desc := strings.TrimSpace(sp.Description)
							if desc == "" {
								desc = tx.Description
							}
							newSplits = append(newSplits, models.BankTransactionSplit{
								BankTransactionID: tx.ID,
								LineOrder:         idx,
								Description:       desc,
								Amount:            models.Money{Cents: sign * allocCents[idx]},
								IsPersonal:        sp.IsPersonal,
								ChartAccountID:    &catPtr,
							})
						}
						tx.CategoryAccountID = nil
						updates["category_account_id"] = nil
						replaceSplits = true
						ruleMod = true
						hasCategorized = true
					} else if rule.CategoryAccountID != nil {
						catID := *rule.CategoryAccountID
						tx.CategoryAccountID = &catID
						updates["category_account_id"] = catID
						ruleMod = true
						hasCategorized = true
					}
				}

				if !hasReviewed {
					if rule.AutoExclude && tx.ReviewStatus != "IGNORED" {
						tx.ReviewStatus = "IGNORED"
						reason := rule.ExclusionReason
						if strings.TrimSpace(reason) == "" {
							reason = "PERSONAL"
						}
						tx.ExclusionReason = reason
						updates["review_status"] = "IGNORED"
						updates["exclusion_reason"] = reason
						ruleMod = true
						hasReviewed = true
					} else if rule.AutoConfirm && tx.ReviewStatus != "APPROVED" {
						tx.ReviewStatus = "APPROVED"
						updates["review_status"] = "APPROVED"
						ruleMod = true
						hasReviewed = true
					}
				}

				if ruleMod {
					txAnyMod = true
					recordRuleApplyMetric(db, rule.ID)
				}
				if !shouldContinueRule(rule) {
					break
				}
			}

			if txAnyMod && (len(updates) > 0 || replaceSplits) {
				if replaceSplits && db.Migrator().HasTable(&models.BankTransactionSplit{}) {
					_ = db.Where("bank_transaction_id = ?", tx.ID).Delete(&models.BankTransactionSplit{}).Error
					if len(newSplits) > 0 {
						_ = db.Create(&newSplits).Error
					}
				}
				if len(updates) > 0 {
					_ = db.Model(&models.BankTransaction{}).Where("id = ?", tx.ID).Updates(updates).Error
				}
				_ = SyncBankTransactionJournalEntry(db, tx.ID)
				res.TransactionsUpdated++
			}
		}

		// 2B. Open expenses (header level)
		var expenses []models.Expense
		if err := db.Preload("LineItems").Where("COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED')").Find(&expenses).Error; err == nil {
			for i := range expenses {
				exp := &expenses[i]
				if IsDateInClosedPeriod(exp.Timestamp) {
					continue
				}

				hasRenamed := false
				hasCategorized := !opts.OverwriteExisting && exp.ChartAccountID != nil
				hasReviewed := false
				expAnyMod := false
				updates := map[string]interface{}{}
				lineUpdated := false

				for _, rule := range txExpRules {
					if !EvaluateRuleForExpense(rule, *exp) {
						continue
					}
					ruleMod := false

					if rule.VendorID != nil && (exp.VendorID == nil || *exp.VendorID != *rule.VendorID) {
						exp.VendorID = rule.VendorID
						updates["vendor_id"] = *rule.VendorID
						ruleMod = true
						if !hasRenamed && strings.TrimSpace(rule.RenamedVendor) == "" {
							var v models.Vendor
							if err := db.First(&v, *rule.VendorID).Error; err == nil && strings.TrimSpace(v.Name) != "" && exp.Vendor != v.Name {
								if strings.TrimSpace(exp.RawVendor) == "" {
									exp.RawVendor = exp.Vendor
									updates["raw_vendor"] = exp.RawVendor
								}
								exp.Vendor = v.Name
								updates["vendor"] = v.Name
								hasRenamed = true
							}
						}
					}

					if !hasRenamed && strings.TrimSpace(rule.RenamedVendor) != "" {
						renamed := strings.TrimSpace(rule.RenamedVendor)
						if strings.TrimSpace(exp.Vendor) != renamed {
							if strings.TrimSpace(exp.RawVendor) == "" {
								exp.RawVendor = exp.Vendor
								updates["raw_vendor"] = exp.RawVendor
							}
							if !strings.Contains(exp.Notes, "Raw: ") {
								if nextNotes, ch := appendNoteIfMissing(exp.Notes, "Raw: "+exp.Vendor); ch {
									exp.Notes = nextNotes
									updates["notes"] = nextNotes
								}
							}
							exp.Vendor = renamed
							updates["vendor"] = renamed
							ruleMod = true
						}
						hasRenamed = true
					}

					if nextNotes, ch := appendNoteIfMissing(exp.Notes, rule.Notes); ch {
						exp.Notes = nextNotes
						updates["notes"] = nextNotes
						ruleMod = true
					}

					if !hasCategorized {
						if rule.MarkPersonalDraw && sys.OwnerDrawID > 0 {
							drawID := sys.OwnerDrawID
							exp.ChartAccountID = &drawID
							updates["chart_account_id"] = drawID
							if resLi := db.Model(&models.ExpenseLineItem{}).Where("expense_id = ?", exp.ID).
								Updates(map[string]interface{}{"is_personal": true, "chart_account_id": drawID}); resLi.Error == nil && resLi.RowsAffected > 0 {
								lineUpdated = true
							}
							ruleMod = true
							hasCategorized = true
						} else if specs := parseRuleSplits(rule.SplitsJSON); len(specs) >= 2 && (len(exp.LineItems) <= 1 || opts.OverwriteExisting) {
							baseCents := exp.Subtotal.Abs().Cents
							if baseCents == 0 {
								baseCents = exp.Amount.Abs().Cents
							}
							allocCents := allocatePercentageCents(baseCents, specs)
							newLines := make([]models.ExpenseLineItem, 0, len(specs))
							for idx, sp := range specs {
								catID := sp.ChartAccountID
								if sp.IsPersonal && sys.OwnerDrawID > 0 {
									catID = sys.OwnerDrawID
								}
								catPtr := catID
								desc := strings.TrimSpace(sp.Description)
								if desc == "" {
									desc = exp.Description
									if desc == "" {
										desc = exp.Vendor
									}
								}
								newLines = append(newLines, models.ExpenseLineItem{
									ExpenseID:      exp.ID,
									LineOrder:      idx,
									Description:    desc,
									RawDescription: desc,
									Quantity:       1,
									UnitPrice:      models.Money{Cents: allocCents[idx]},
									Amount:         models.Money{Cents: allocCents[idx]},
									IsPersonal:     sp.IsPersonal,
									ChartAccountID: &catPtr,
									InvoiceID:      exp.InvoiceID,
								})
							}
							if db.Migrator().HasTable(&models.ExpenseLineItem{}) {
								_ = db.Where("expense_id = ?", exp.ID).Delete(&models.ExpenseLineItem{}).Error
								if len(newLines) > 0 {
									_ = db.Create(&newLines).Error
								}
							}
							exp.LineItems = newLines
							exp.ChartAccountID = nil
							updates["chart_account_id"] = nil
							lineUpdated = true
							ruleMod = true
							hasCategorized = true
						} else if rule.CategoryAccountID != nil {
							if opts.OverwriteExisting || exp.ChartAccountID == nil {
								catID := *rule.CategoryAccountID
								exp.ChartAccountID = &catID
								updates["chart_account_id"] = catID
								ruleMod = true
							}
							q := db.Model(&models.ExpenseLineItem{}).Where("expense_id = ? AND is_unknown_item = ? AND is_personal = ?", exp.ID, false, false)
							if !opts.OverwriteExisting {
								q = q.Where("chart_account_id IS NULL")
							}
							if resLi := q.Update("chart_account_id", rule.CategoryAccountID); resLi.Error == nil && resLi.RowsAffected > 0 {
								lineUpdated = true
								ruleMod = true
							}
							hasCategorized = true
						}
					} else if rule.CategoryAccountID != nil {
						// Even when header already had a category, fill any remaining uncategorized non-unknown lines
						q := db.Model(&models.ExpenseLineItem{}).Where("expense_id = ? AND is_unknown_item = ? AND is_personal = ? AND chart_account_id IS NULL", exp.ID, false, false)
						if resLi := q.Update("chart_account_id", rule.CategoryAccountID); resLi.Error == nil && resLi.RowsAffected > 0 {
							lineUpdated = true
							ruleMod = true
						}
					}

					if !hasReviewed {
						if rule.AutoExclude && exp.ReviewStatus != "IGNORED" {
							exp.ReviewStatus = "IGNORED"
							reason := rule.ExclusionReason
							if strings.TrimSpace(reason) == "" {
								reason = "PERSONAL"
							}
							exp.ExclusionReason = reason
							updates["review_status"] = "IGNORED"
							updates["exclusion_reason"] = reason
							ruleMod = true
							hasReviewed = true
						} else if rule.AutoConfirm && exp.ReviewStatus != "APPROVED" {
							hasUnknownLine := false
							for _, li := range exp.LineItems {
								if li.IsUnknownItem {
									hasUnknownLine = true
									break
								}
							}
							hasBlockingWarning := strings.Contains(exp.Notes, "[MISSING AMOUNT") ||
								strings.Contains(exp.Notes, "[MISSING DATE") ||
								strings.Contains(exp.Notes, "[CLOSED PERIOD") ||
								hasUnknownLine
							if !hasBlockingWarning {
								exp.ReviewStatus = "APPROVED"
								updates["review_status"] = "APPROVED"
								ruleMod = true
							}
							hasReviewed = true
						}
					}

					if ruleMod {
						expAnyMod = true
						recordRuleApplyMetric(db, rule.ID)
					}
					if !shouldContinueRule(rule) {
						break
					}
				}

				if expAnyMod && (len(updates) > 0 || lineUpdated) {
					if lineUpdated {
						var freshLines []models.ExpenseLineItem
						if err := db.Where("expense_id = ?", exp.ID).Order("line_order ASC, id ASC").Find(&freshLines).Error; err == nil {
							exp.LineItems = freshLines
						}
						RecalculateExpenseLineAllocations(exp, sys.OwnerDrawID)
						updates["subtotal"] = exp.Subtotal
						updates["chart_account_id"] = exp.ChartAccountID
						updates["ledger_status"] = exp.LedgerStatus
					}
					if len(updates) > 0 {
						_ = db.Model(&models.Expense{}).Where("id = ?", exp.ID).Updates(updates).Error
					}
					_ = SyncExpenseJournalEntry(db, exp.ID)
					res.ExpensesUpdated++
				}
			}
		}
	}

	// ── Stage 3: EXPENSE_LINE_ITEM rules on open ExpenseLineItems ────────────
	if (scope == "ALL" || scope == models.RuleScopeExpenseLineItem) && len(lineRules) > 0 && db.Migrator().HasTable(&models.ExpenseLineItem{}) {
		var expenses []models.Expense
		if err := db.Preload("LineItems").Where("COALESCE(review_status, '') NOT IN ('DELETED', 'IGNORED')").Find(&expenses).Error; err == nil {
			for i := range expenses {
				exp := &expenses[i]
				if IsDateInClosedPeriod(exp.Timestamp) || len(exp.LineItems) == 0 {
					continue
				}
				expModified := false
				for liIdx := range exp.LineItems {
					li := &exp.LineItems[liIdx]
					if applyLineItemRulesToLine(li, *exp, lineRules, sys, db, opts.OverwriteExisting) {
						_ = db.Model(&models.ExpenseLineItem{}).Where("id = ?", li.ID).Updates(map[string]interface{}{
							"description":     li.Description,
							"raw_description": li.RawDescription,
							"is_personal":     li.IsPersonal,
							"is_tax_exempt":   li.IsTaxExempt,
							"is_unknown_item": li.IsUnknownItem,
							"chart_account_id": li.ChartAccountID,
						}).Error
						res.LineItemsUpdated++
						expModified = true
					}
				}
				if expModified {
					RecalculateExpenseLineAllocations(exp, sys.OwnerDrawID)
					_ = db.Model(&models.Expense{}).Where("id = ?", exp.ID).Updates(map[string]interface{}{
						"chart_account_id": exp.ChartAccountID,
						"ledger_status":    exp.LedgerStatus,
					}).Error
					_ = SyncExpenseJournalEntry(db, exp.ID)
				}
			}
		}
	}

	res.TotalUpdated = res.StatementsUpdated + res.TransactionsUpdated + res.ExpensesUpdated + res.LineItemsUpdated
	if anyAccountUpdated {
		events.Broadcast("ACCOUNTS_UPDATED", nil)
	}
	if res.TotalUpdated > 0 {
		UpdateAllocationStatuses()
		events.Broadcast("TRANSACTIONS_UPDATED", nil)
		events.Broadcast("EXPENSES_UPDATED", nil)
		events.Broadcast("RECONCILIATION_UPDATED", nil)
		events.Broadcast("QUEUE_UPDATED", nil)
		events.Broadcast("SUMMARY_UPDATED", nil)
	}

	return res, nil
}

// TestRulePreview tests a draft Tier 2 rule against existing transactions (legacy compatibility helper).
func TestRulePreview(rule models.BankRule, db *gorm.DB) (int, []models.BankTransaction, error) {
	if db == nil {
		return 0, nil, fmt.Errorf("nil database")
	}
	rule.Active = true
	if rule.RuleScope == "" {
		rule.RuleScope = models.RuleScopeTransactionExpense
	}
	res, err := PreviewRuleWithScope(rule, db)
	if err != nil {
		return 0, nil, err
	}
	return res.MatchCount, res.SampleMatches, nil
}

// PreviewRuleWithScope evaluates a draft rule across any of the 3 tiers and returns count + sample records.
func PreviewRuleWithScope(rule models.BankRule, db *gorm.DB) (RulePreviewResponse, error) {
	out := RulePreviewResponse{
		SampleMatches:    []models.BankTransaction{},
		SampleStatements: []models.BankStatement{},
		SampleExpenses:   []models.Expense{},
		SampleLineItems:  []LineItemPreviewSample{},
	}
	if db == nil {
		return out, fmt.Errorf("nil database")
	}
	rule.Active = true

	switch rule.EffectiveScope() {
	case models.RuleScopeBankFeed:
		var stmts []models.BankStatement
		if err := db.Preload("ChartAccount").Order("id DESC").Limit(500).Find(&stmts).Error; err != nil {
			return out, err
		}
		for _, s := range stmts {
			ctx := BankFeedMatchContext{
				AccountID:      s.AccountID,
				BankID:         s.BankID,
				Institution:    s.Institution,
				AccountSubType: s.AccountSubType,
				Filename:       s.DocumentURI,
			}
			if EvaluateBankFeedRule(rule, ctx) {
				out.MatchCount++
				if len(out.SampleStatements) < 10 {
					out.SampleStatements = append(out.SampleStatements, s)
				}
			}
		}
		return out, nil

	case models.RuleScopeExpenseLineItem:
		if !db.Migrator().HasTable(&models.ExpenseLineItem{}) {
			return out, nil
		}
		var expenses []models.Expense
		if err := db.Preload("LineItems").Where("COALESCE(review_status, '') != 'DELETED'").
			Order("timestamp DESC").Limit(500).Find(&expenses).Error; err != nil {
			return out, err
		}
		for _, exp := range expenses {
			for _, li := range exp.LineItems {
				if EvaluateLineItemRule(rule, li, exp) {
					out.MatchCount++
					if len(out.SampleLineItems) < 10 {
						amt := li.TotalLineAmount
						if amt.Cents == 0 {
							amt = li.Amount
						}
						out.SampleLineItems = append(out.SampleLineItems, LineItemPreviewSample{
							ID:             li.ID,
							ExpenseID:      exp.ID,
							Vendor:         exp.Vendor,
							Description:    li.Description,
							RawDescription: li.RawDescription,
							Amount:         amt,
							IsPersonal:     li.IsPersonal,
							IsTaxExempt:    li.IsTaxExempt,
							ChartAccountID: li.ChartAccountID,
						})
					}
				}
			}
		}
		return out, nil

	default:
		var transactions []models.BankTransaction
		if err := db.Where("COALESCE(review_status, '') != 'DELETED'").Order("date DESC").Limit(500).Find(&transactions).Error; err != nil {
			return out, err
		}
		for _, tx := range transactions {
			if EvaluateRule(rule, tx) {
				out.TransactionMatchCount++
				if len(out.SampleMatches) < 10 {
					out.SampleMatches = append(out.SampleMatches, tx)
				}
			}
		}
		var expenses []models.Expense
		if err := db.Where("COALESCE(review_status, '') != 'DELETED'").Order("timestamp DESC").Limit(500).Find(&expenses).Error; err == nil {
			for _, exp := range expenses {
				if EvaluateRuleForExpense(rule, exp) {
					out.ExpenseMatchCount++
					if len(out.SampleExpenses) < 10 {
						out.SampleExpenses = append(out.SampleExpenses, exp)
					}
				}
			}
		}
		out.MatchCount = out.TransactionMatchCount + out.ExpenseMatchCount
		return out, nil
	}
}
