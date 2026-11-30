package main

import (
	"fmt"
	"regexp"
	"strings"
)

// adjustmentLineRe matches receipt lines that are not purchased goods (discounts, voids, fees
// for bags, etc.). They are ignored when deriving the category/description of a receipt.
var adjustmentLineRe = regexp.MustCompile(`(?i)\b(discount|coupon|you\s+saved|savings|saved|void|voided|refund|price\s+adj|rollback|tare)\b`)

// isAdjustmentLine reports whether an extracted line is a discount/void/adjustment rather than
// a purchased item.
func isAdjustmentLine(it ReceiptLineItem) bool {
	name := strings.TrimSpace(it.Name)
	if name == "" {
		return true
	}
	if adjustmentLineRe.MatchString(name) {
		return true
	}
	if s, ok := it.Amount.(string); ok {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "-") || strings.HasSuffix(s, "-") {
			return true
		}
	}
	if f, ok := it.Amount.(float64); ok && f < 0 {
		return true
	}
	return false
}

// purchasedItems returns the extracted lines that represent purchased goods.
func purchasedItems(items []ReceiptLineItem) []ReceiptLineItem {
	out := make([]ReceiptLineItem, 0, len(items))
	for _, it := range items {
		if !isAdjustmentLine(it) {
			out = append(out, it)
		}
	}
	return out
}

// DeriveCategoryFromItems returns a category code only when every purchased item on the receipt
// was assigned the same non-empty code. Any uncategorized item, or items spanning more than one
// account, makes the whole receipt uncategorized (""). This is intentionally conservative: a
// mixed receipt must be split or categorized by a human.
func DeriveCategoryFromItems(items []ReceiptLineItem) string {
	purchased := purchasedItems(items)
	if len(purchased) == 0 {
		return ""
	}
	code := ""
	for _, it := range purchased {
		c := strings.TrimSpace(it.CategoryCode)
		if c == "" {
			return ""
		}
		if code == "" {
			code = c
		} else if !strings.EqualFold(code, c) {
			return ""
		}
	}
	return code
}

const maxDescriptionItems = 4

// BuildItemsDescription produces a factual description listing what was actually bought,
// e.g. "Tortillas, Eggs, Black beans + 9 more items". Duplicate lines are collapsed.
func BuildItemsDescription(items []ReceiptLineItem) string {
	var names []string
	seen := map[string]bool{}
	for _, it := range purchasedItems(items) {
		name := strings.Join(strings.Fields(it.Name), " ")
		if name == "" || pureDigitsPunctRe.MatchString(name) {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		names = append(names, sentenceCase(name))
	}
	switch {
	case len(names) == 0:
		return ""
	case len(names) <= maxDescriptionItems:
		return strings.Join(names, ", ")
	default:
		shown := maxDescriptionItems - 1
		rest := len(names) - shown
		return fmt.Sprintf("%s + %d more items", strings.Join(names[:shown], ", "), rest)
	}
}

// sentenceCase turns ALL-CAPS receipt text into "Sentence case" while leaving mixed-case
// names (e.g. "iPhone case") untouched.
func sentenceCase(s string) string {
	if s != strings.ToUpper(s) {
		return s
	}
	lower := strings.ToLower(s)
	r := []rune(lower)
	if len(r) > 0 {
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
	}
	return string(r)
}

// isUnknownItemLabel reports whether an item description indicates an unidentifiable item.
func isUnknownItemLabel(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || pureDigitsPunctRe.MatchString(trimmed) {
		return true
	}
	lower := strings.ToLower(trimmed)
	return lower == "unknown" || lower == "unknown item" || strings.HasPrefix(lower, "unknown item")
}

// isNegativeAmount reports whether an item's amount carries a negative sign.
func isNegativeAmount(val any) bool {
	switch v := val.(type) {
	case float64:
		return v < 0
	case int:
		return v < 0
	case int64:
		return v < 0
	case string:
		s := strings.TrimSpace(v)
		return strings.HasPrefix(s, "-") || strings.HasSuffix(s, "-")
	default:
		return false
	}
}

// NormalizeExtractedLineItems converts raw extracted ReceiptLineItems into verified OutputLineItems,
// preserving EVERY purchased line item (labeling unreadable/SKU-only items as "Unknown Item" with
// uncategorized ChartAccountID = nil), summing negative coupon/discount lines into discountCents,
// and appending an explicit "Unknown Item (Unitemized Receipt Balance)" line if the extracted items
// sum to less than the receipt subtotal.
func NormalizeExtractedLineItems(
	items []ReceiptLineItem,
	categories []CategoryItem,
	subtotalCents int64,
	totalCents int64,
	taxCents int64,
	tipCents int64,
	fallbackHeaderCode string,
	fallbackHeaderID any,
) ([]OutputLineItem, int64, []string) {
	var out []OutputLineItem
	var discountCents int64
	var sumItemCents int64
	var warnings []string

	codeToCat := make(map[string]CategoryItem, len(categories))
	for _, c := range categories {
		code := strings.ToUpper(strings.TrimSpace(c.Code))
		if code != "" {
			codeToCat[code] = c
		}
	}

	for _, it := range items {
		amtCents, hasAmt := ParseAmountCents(it.Amount)
		name := strings.Join(strings.Fields(it.Name), " ")
		isNeg := isNegativeAmount(it.Amount)

		// Negative lines or explicit discount/coupon lines accumulate into discountCents
		if isNeg || (name != "" && adjustmentLineRe.MatchString(name)) {
			// Skip informational "YOU SAVED" lines that are not subtracted from subtotal
			lowerName := strings.ToLower(name)
			if !strings.Contains(lowerName, "you saved") && !strings.Contains(lowerName, "total savings") && isNeg && amtCents > 0 {
				discountCents += amtCents
			}
			continue
		}

		if !hasAmt && name == "" {
			continue
		}

		isUnknown := isUnknownItemLabel(name)
		displayName := sentenceCase(name)
		if isUnknown {
			if name != "" && !strings.EqualFold(name, "Unknown Item") && !strings.EqualFold(name, "Unknown") {
				displayName = fmt.Sprintf("Unknown Item (%s)", name)
			} else {
				displayName = "Unknown Item"
			}
		}

		qty := it.Quantity
		if qty <= 0 {
			qty = 1
		}
		unitCents := amtCents
		if u, ok := ParseAmountCents(it.UnitPrice); ok && u > 0 {
			unitCents = u
		}

		taxFlag := strings.ToUpper(strings.TrimSpace(it.TaxFlag))
		isTaxExempt := it.IsTaxExempt || taxFlag == "N" || taxFlag == "F" || taxFlag == "E"

		var lineAccountID any
		lineAccountCode := strings.TrimSpace(it.CategoryCode)
		if isUnknown {
			// Never guess or assign a category to an Unknown Item
			lineAccountCode = ""
			lineAccountID = nil
		} else {
			if lineAccountCode == "" && fallbackHeaderCode != "" {
				lineAccountCode = fallbackHeaderCode
			}
			if len(categories) > 0 && lineAccountCode != "" {
				if matchedCat, ok := codeToCat[strings.ToUpper(lineAccountCode)]; ok {
					lineAccountCode = strings.TrimSpace(matchedCat.Code)
					if matchedCat.ID > 0 {
						lineAccountID = matchedCat.ID
					}
				} else {
					lineAccountCode = ""
					lineAccountID = nil
				}
			} else if len(categories) == 0 && fallbackHeaderID != nil {
				lineAccountID = fallbackHeaderID
			}
		}

		out = append(out, OutputLineItem{
			Description:      displayName,
			Quantity:         qty,
			UnitPrice:        float64(unitCents) / 100.0,
			Amount:           float64(amtCents) / 100.0,
			IsTaxExempt:      isTaxExempt,
			IsPersonal:       it.IsPersonal,
			IsUnknownItem:    isUnknown,
			ChartAccountID:   lineAccountID,
			ChartAccountCode: lineAccountCode,
		})
		sumItemCents += amtCents
	}

	expectedPreTaxCents := subtotalCents
	if expectedPreTaxCents <= 0 && totalCents > 0 {
		expectedPreTaxCents = totalCents - taxCents - tipCents
		if expectedPreTaxCents < 0 {
			expectedPreTaxCents = totalCents
		}
	}

	netItemsCents := sumItemCents - discountCents
	if expectedPreTaxCents > 0 {
		if len(out) == 0 {
			out = append(out, OutputLineItem{
				Description:   "Unknown Item",
				Quantity:      1,
				UnitPrice:     float64(expectedPreTaxCents) / 100.0,
				Amount:        float64(expectedPreTaxCents) / 100.0,
				IsUnknownItem: true,
			})
		} else if netItemsCents+2 < expectedPreTaxCents {
			gapCents := expectedPreTaxCents - netItemsCents
			out = append(out, OutputLineItem{
				Description:   "Unknown Item (Unitemized Receipt Balance)",
				Quantity:      1,
				UnitPrice:     float64(gapCents) / 100.0,
				Amount:        float64(gapCents) / 100.0,
				IsUnknownItem: true,
			})
			warnings = append(warnings, fmt.Sprintf("[LINE ITEMS INCOMPLETE - Extracted items ($%.2f) were $%.2f less than receipt subtotal ($%.2f); added 'Unknown Item' for the difference]", float64(netItemsCents)/100.0, float64(gapCents)/100.0, float64(expectedPreTaxCents)/100.0))
		}
	}

	return out, discountCents, warnings
}
