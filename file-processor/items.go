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
