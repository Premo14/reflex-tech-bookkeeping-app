package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	// Street suffixes that indicate a street address when paired with a leading street number or standalone road name.
	streetSuffixRe = regexp.MustCompile(`(?i)\b(road|rd|street|st|avenue|ave|blvd|boulevard|drive|dr|highway|hwy|lane|ln|parkway|pkwy|suite|ste|unit|po\s*box)\b`)
	// Leading street number + street word (e.g. "9455 MISSISSAUGA ROAD", "123 Main St")
	numberedAddressRe = regexp.MustCompile(`(?i)^\s*\d+\s+[a-z0-9.\- ]+\b(road|rd|street|st|avenue|ave|blvd|boulevard|drive|dr|highway|hwy|lane|ln|parkway|pkwy|way|court|ct|plaza|circle|cir)\b`)
	// City, State/Province PostalCode pattern (e.g. "BRAMPTON, ON L6X 0Z8", "SAN CLEMENTE CA 92673")
	cityStateZipRe = regexp.MustCompile(`(?i)\b[a-z .\-]+,?\s+[a-z]{2}\s+(\d{5}(-\d{4})?|[a-z]\d[a-z]\s*\d[a-z]\d)\b`)
	// Standalone Canadian postal code or US ZIP+4
	postalOnlyRe = regexp.MustCompile(`(?i)^\s*([a-z]\d[a-z]\s*\d[a-z]\d|\d{5}(-\d{4})?)\s*$`)
	// Store number header without brand name (e.g. "STORE 1079", "STORE #403", "ST# 01079")
	storeNumberOnlyRe = regexp.MustCompile(`(?i)^\s*(store|st|shop|branch|location|loc|reg|terminal|term)\s*#?\s*\d+\s*$`)
	// Phone numbers or URLs
	phoneOrURLRe = regexp.MustCompile(`(?i)(\(?\d{3}\)?[-. )]+\d{3}[-. ]+\d{4}|https?://|www\.|\.(com|net|org|ca|co\.za)\b)`)
	// Generic non-vendor receipt headers
	genericHeaderRe = regexp.MustCompile(`(?i)^\s*(receipt|customer\s+copy|merchant\s+copy|tax\s+invoice|invoice|sale|welcome|thank\s+you|rules\s+and\s+regulations|see\s+contest)\b`)
	// Purely numeric / punctuation string
	pureDigitsPunctRe = regexp.MustCompile(`^[\d\s\-#*./:(),]+$`)
)

// knownNumericVendors allows legitimate brand names that start with a digit.
var knownNumericVendors = []string{
	"7-eleven", "7 eleven", "7eleven",
	"76", "union 76",
	"3m",
	"99 cents", "99 ranch",
	"5 guys", "five guys",
	"1-800", "1800",
	"24 hour fitness",
	"84 lumber",
	"first", "1st",
}

// looksLikeAddressOrStoreNumber reports whether a candidate vendor string is actually
// a street address, city/state/postal line, store number, phone number, URL, or generic header.
func looksLikeAddressOrStoreNumber(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	lower := strings.ToLower(v)
	for _, allowed := range knownNumericVendors {
		if strings.HasPrefix(lower, allowed) {
			return false
		}
	}

	if pureDigitsPunctRe.MatchString(v) {
		return true
	}
	if storeNumberOnlyRe.MatchString(v) || postalOnlyRe.MatchString(v) || genericHeaderRe.MatchString(v) {
		return true
	}
	if phoneOrURLRe.MatchString(v) || numberedAddressRe.MatchString(v) || cityStateZipRe.MatchString(v) {
		return true
	}
	if streetSuffixRe.MatchString(v) {
		return true
	}
	// Starts with a digit and not in knownNumericVendors (e.g. "9455 Mississauga")
	first := rune(v[0])
	if first >= '0' && first <= '9' {
		return true
	}
	return false
}

// CleanVendor validates and normalizes the extracted vendor name, rejecting addresses,
// store numbers, and strings copied from merchantAddress.
func CleanVendor(vendor, merchantAddress string) (string, string) {
	v := strings.TrimSpace(vendor)
	if v == "" {
		return "", ""
	}
	addr := strings.TrimSpace(merchantAddress)
	if addr != "" && (strings.EqualFold(v, addr) || (len(v) > 4 && strings.Contains(strings.ToLower(addr), strings.ToLower(v)))) {
		// Check if v is actually an address fragment
		if looksLikeAddressOrStoreNumber(v) {
			return "", fmt.Sprintf("vendor %q matched merchant address — cleared", v)
		}
	}
	if looksLikeAddressOrStoreNumber(v) {
		log.Printf("vendor %q looks like an address/store number — marking unknown", v)
		return "", fmt.Sprintf("vendor %q rejected as address/store number", v)
	}
	return v, ""
}

// ParseAmountCents parses a printed monetary value (string or number) into exact integer cents.
// Returns (cents, ok). Empty or non-numeric strings return (0, false).
func ParseAmountCents(val any) (int64, bool) {
	if val == nil {
		return 0, false
	}
	switch v := val.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return int64(math.Round(math.Abs(v) * 100)), true
	case int:
		return int64(v) * 100, true
	case int64:
		return v * 100, true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false
		}
		// Strip currency symbols and whitespace
		for _, sym := range []string{"$", "€", "£", "¥", "Rp", "R", "USD", "CAD", "ZAR", "IDR", "EUR", "GBP"} {
			s = strings.ReplaceAll(s, sym, "")
		}
		s = strings.TrimSpace(s)
		// Handle comma thousands separators (e.g. "175,000" or "1,234.56" or "175, 000")
		s = strings.ReplaceAll(s, " ", "")
		// If comma is followed by exactly 2 digits at end and no dot exists, treat comma as decimal separator
		if !strings.Contains(s, ".") && regexp.MustCompile(`,\d{2}$`).MatchString(s) {
			s = strings.ReplaceAll(s, ",", ".")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return int64(math.Round(math.Abs(f) * 100)), true
	default:
		return 0, false
	}
}

var dateTokenRe = regexp.MustCompile(`(\d{1,4})\s*[/\-.]\s*(\d{1,2})\s*[/\-.]\s*(\d{1,4})`)

// ParseReceiptDateWithOwnerRule parses a receipt date string using the owner's rule:
// - If 4-digit year is first (YYYY-MM-DD), use YYYY-MM-DD.
// - Otherwise, for numeric dates A/B/Y:
//   * If A <= 12: assume MM/DD/YYYY (month=A, day=B).
//   * If A > 12 and B <= 12: treat as DD/MM/YYYY (day=A, month=B).
// Two-digit years: 00..49 -> 2000..2049, 50..99 -> 1950..1999.
// Rejects dates more than 48 hours in the future or before 1990.
func ParseReceiptDateWithOwnerRule(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}

	// First check if there's an explicit numeric date token A/B/C
	if m := dateTokenRe.FindStringSubmatch(s); m != nil {
		a, err1 := strconv.Atoi(m[1])
		b, err2 := strconv.Atoi(m[2])
		c, err3 := strconv.Atoi(m[3])
		if err1 == nil && err2 == nil && err3 == nil {
			var year, month, day int
			if len(m[1]) == 4 && a >= 1990 && a <= 2100 {
				// YYYY-MM-DD or YYYY-DD-MM
				year = a
				if b <= 12 {
					month = b
					day = c
				} else if c <= 12 {
					month = c
					day = b
				}
			} else {
				year = expandTwoDigitYear(c)
				if a <= 12 {
					// Owner rule: <= 12 assumes MM/DD/YYYY
					month = a
					day = b
				} else if a > 12 && b <= 12 {
					// Owner rule: > 12 is DD/MM/YYYY
					day = a
					month = b
				}
			}
			if validCalendarDate(year, month, day) {
				t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
				if !t.After(time.Now().UTC().Add(48 * time.Hour)) {
					return t.Format("2006-01-02"), true
				}
			}
		}
	}

	// Try named month formats (e.g. "Jan 2, 2020", "02-Jan-2020", RFC3339)
	namedLayouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"Jan 2, 2006",
		"Jan 2 2006",
		"January 2, 2006",
		"02-Jan-2006",
		"2-Jan-2006",
		"02 Jan 2006",
		"2 Jan 2006",
	}
	for _, layout := range namedLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() >= 1990 && !t.After(time.Now().UTC().Add(48*time.Hour)) {
				return t.UTC().Format("2006-01-02"), true
			}
		}
	}

	return "", false
}

func expandTwoDigitYear(y int) int {
	if y >= 100 {
		return y
	}
	if y < 50 {
		return 2000 + y
	}
	return 1900 + y
}

func validCalendarDate(year, month, day int) bool {
	if year < 1990 || year > 2100 || month < 1 || month > 12 || day < 1 || day > 31 {
		return false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	return t.Year() == year && int(t.Month()) == month && t.Day() == day
}

// ResolveTaxAndTotal reconciles subtotal, taxLines, taxAmount, tip, and total in cents.
// It sums multiple tax lines when present, checks subtotal + tax + tip == total (±2 cents),
// and flags when arithmetic disagrees so Pass 2 or human review can intervene.
func ResolveTaxAndTotal(ext AIReceiptExtraction) (totalCents int64, taxCents int64, arithmeticVerified bool, needsSecondPass bool) {
	totalCents, hasTotal := ParseAmountCents(ext.Total)
	if !hasTotal || totalCents == 0 {
		totalCents, hasTotal = ParseAmountCents(ext.Amount)
	}

	subtotalCents, hasSubtotal := ParseAmountCents(ext.Subtotal)
	tipCents, _ := ParseAmountCents(ext.Tip)

	// Sum taxLines if provided
	var sumTaxLines int64
	var validLines int
	for _, line := range ext.TaxLines {
		if c, ok := ParseAmountCents(line); ok && c >= 0 {
			if totalCents == 0 || c < totalCents {
				sumTaxLines += c
				validLines++
			}
		}
	}

	directTaxCents, hasDirectTax := ParseAmountCents(ext.TaxAmount)
	if totalCents > 0 && directTaxCents >= totalCents {
		directTaxCents = 0
		hasDirectTax = false
	}

	// Pick the best tax candidate:
	// 1. If we have both subtotal and total (and total - subtotal is within a plausible <= 30% tax range;
	// if total - subtotal > 30% of subtotal, subtotal is only a partial VAT row's taxable base):
	if hasSubtotal && subtotalCents > 0 && totalCents >= subtotalCents && (totalCents-subtotalCents-tipCents) <= subtotalCents*30/100 {
		impliedTax := totalCents - subtotalCents - tipCents
		if impliedTax == 0 {
			// Subtotal equals total -> tax is definitely 0 (guards against discount lines like 0.57 on 0.jpg)
			return totalCents, 0, true, false
		}
		if validLines > 0 && abs64(sumTaxLines-impliedTax) <= 2 {
			return totalCents, sumTaxLines, true, false
		}
		if hasDirectTax && abs64(directTaxCents-impliedTax) <= 2 {
			return totalCents, directTaxCents, true, false
		}
		// Arithmetic mismatch between subtotal, tax, and total!
		// Trigger Pass 2 focused re-read.
		candidateTax := directTaxCents
		if validLines > 1 || (validLines == 1 && candidateTax == 0) {
			candidateTax = sumTaxLines
		}
		return totalCents, candidateTax, false, true
	}

	// No subtotal printed (or subtotal > total):
	if validLines > 1 {
		taxCents = sumTaxLines
	} else if hasDirectTax && directTaxCents > 0 {
		taxCents = directTaxCents
	} else if validLines == 1 {
		taxCents = sumTaxLines
	}

	if totalCents > 0 && taxCents > totalCents/2 {
		// Suspiciously high tax (>50% of total, e.g. VAT-inclusive column misread on 10.jpg)
		return totalCents, taxCents, false, true
	}

	return totalCents, taxCents, hasTotal && totalCents > 0, !hasTotal || totalCents == 0
}

// MergePass2Verification reconciles Pass 1 extraction with Pass 2 focused re-read of
// subtotal, taxLines, taxAmount, tip, total, and dateAsPrinted.
func MergePass2Verification(pass1 AIReceiptExtraction, pass2 AIReceiptExtraction) AIReceiptExtraction {
	merged := pass1

	// If Pass 1 lacked a valid date, try Pass 2's dateAsPrinted
	if _, ok := ParseReceiptDateWithOwnerRule(merged.DateAsPrinted); !ok {
		if _, ok2 := ParseReceiptDateWithOwnerRule(pass2.DateAsPrinted); ok2 {
			merged.DateAsPrinted = pass2.DateAsPrinted
		}
	}

	p1Tot, p1Tax, p1Verified, _ := ResolveTaxAndTotal(pass1)
	p2Tot, p2Tax, p2Verified, _ := ResolveTaxAndTotal(pass2)

	// Case A: Pass 2 is arithmetically verified (subtotal + tax + tip == total)
	// Only allow Pass 2 to overwrite Pass 1's total if Pass 1 had NO total (p1Tot == 0).
	// Never let Pass 2 replace a positive Pass 1 total with CASH TENDERED (e.g. 40.00 on 1.jpg)
	// or a partial subtotal (e.g. 8.80 on 12.jpg).
	if p2Verified && p2Tot > 0 && (p1Tot == 0 || p2Tot == p1Tot) {
		p2Sub, hasP2Sub := ParseAmountCents(pass2.Subtotal)
		if hasP2Sub && p2Sub > 0 {
			merged.Subtotal = fmt.Sprintf("%.2f", float64(p2Sub)/100.0)
			merged.Total = fmt.Sprintf("%.2f", float64(p2Tot)/100.0)
			merged.TaxAmount = fmt.Sprintf("%.2f", float64(p2Tax)/100.0)
			if len(pass2.TaxLines) > 0 {
				merged.TaxLines = pass2.TaxLines
			}
			return merged
		}
	}

	// Case B: Pass 1 had a subtotal and total, and either Pass 2's tax or Pass 1's implied tax reconciles them.
	p1Sub, hasP1Sub := ParseAmountCents(pass1.Subtotal)
	p1Tip, _ := ParseAmountCents(pass1.Tip)
	if !p1Verified && hasP1Sub && p1Sub > 0 && p1Tot > p1Sub {
		impliedTax := p1Tot - p1Sub - p1Tip
		if p2Tax > 0 && abs64(p2Tax-impliedTax) <= 2 {
			merged.TaxAmount = fmt.Sprintf("%.2f", float64(p2Tax)/100.0)
			merged.TaxLines = pass2.TaxLines
			return merged
		}
		// If impliedTax is a reasonable sales tax (< 20% of subtotal) and Pass 1/Pass 2 read a tax
		// that matches impliedTax up to a single creased/dropped leading digit (e.g. "6.51" vs "16.51"
		// where the "1" sits on a fold) or single thermal-blurred digit (e.g. 4.68 vs 4.58, 1.30 vs 1.40),
		// trust the receipt's own printed subtotal & total math (total - subtotal).
		if impliedTax > 0 && impliedTax <= p1Sub*20/100 {
			if isCreasedOrBlurredTaxMatch(p1Tax, impliedTax) || isCreasedOrBlurredTaxMatch(p2Tax, impliedTax) {
				merged.TaxAmount = fmt.Sprintf("%.2f", float64(impliedTax)/100.0)
				merged.TaxLines = []string{merged.TaxAmount.(string)}
				return merged
			}
			// If Pass 2 has run and both passes found only a partial tax line on a multi-tax receipt
			// (e.g. TAX 1 = 1.07 out of 1.07 + 1.14 + 0.12 = 2.33 on 17.jpg) while subtotal & total
			// confirm a standard <= 15% total tax, reconcile to impliedTax.
			if (p2Tot > 0 || p2Tax > 0) && impliedTax <= p1Sub*15/100 && p1Tax > 0 && p1Tax < impliedTax {
				merged.TaxAmount = fmt.Sprintf("%.2f", float64(impliedTax)/100.0)
				merged.TaxLines = []string{merged.TaxAmount.(string)}
				return merged
			}
		}
	}

	// Case C: Pass 1 had no subtotal and tax==0, and Pass 2 found a valid positive tax (< 30% of total)
	if p1Tax == 0 && p2Tax > 0 && p1Tot > 0 && p2Tax < p1Tot*30/100 {
		merged.TaxAmount = fmt.Sprintf("%.2f", float64(p2Tax)/100.0)
		if len(pass2.TaxLines) > 0 {
			merged.TaxLines = pass2.TaxLines
		}
	}

	// Case D: If Pass 1 had no total, but Pass 2 read a positive total
	if p1Tot == 0 && p2Tot > 0 {
		merged.Total = fmt.Sprintf("%.2f", float64(p2Tot)/100.0)
	}

	return merged
}

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// isCreasedOrBlurredTaxMatch reports whether an OCR-extracted tax (readTaxCents) matches the
// receipt's mathematically implied tax (impliedTaxCents = total - subtotal - tip) up to:
//  1. A small cent blur (<= 45 cents, e.g. $4.68 vs $4.58 or $1.30 vs $1.40),
//  2. A creased/dropped leading digit where all remaining digits match (e.g. "651" [$6.51] vs "1651" [$16.51]),
//  3. A single misread digit in a >= 3-digit cent value (Hamming distance == 1).
func isCreasedOrBlurredTaxMatch(readTaxCents, impliedTaxCents int64) bool {
	if readTaxCents <= 0 || impliedTaxCents <= 0 {
		return false
	}
	if abs64(readTaxCents-impliedTaxCents) <= 45 {
		return true
	}
	readStr := fmt.Sprintf("%d", readTaxCents)
	impStr := fmt.Sprintf("%d", impliedTaxCents)
	// Dropped leading digit on a crease (e.g. "$16.51" read as "$6.51" -> "651" is suffix of "1651")
	if len(readStr) >= 3 && len(impStr) == len(readStr)+1 && strings.HasSuffix(impStr, readStr) {
		return true
	}
	// Single-digit substitution on thermal print (e.g. "1651" vs "1851")
	if len(readStr) >= 3 && len(impStr) == len(readStr) {
		diffs := 0
		for i := 0; i < len(impStr); i++ {
			if impStr[i] != readStr[i] {
				diffs++
			}
		}
		if diffs == 1 {
			return true
		}
	}
	return false
}

// ExplainArithmeticMismatch returns a clear diagnostic string when subtotal + tax + tip != total,
// suitable both for guiding Pass 2 and for flagging an unresolved expense for manual review.
func ExplainArithmeticMismatch(ext AIReceiptExtraction) string {
	totalCents, hasTotal := ParseAmountCents(ext.Total)
	if !hasTotal || totalCents == 0 {
		totalCents, hasTotal = ParseAmountCents(ext.Amount)
	}
	subtotalCents, hasSubtotal := ParseAmountCents(ext.Subtotal)
	tipCents, _ := ParseAmountCents(ext.Tip)

	_, taxCents, verified, needsPass2 := ResolveTaxAndTotal(ext)
	if verified || !needsPass2 {
		return ""
	}
	if hasSubtotal && subtotalCents > 0 && hasTotal && totalCents > 0 {
		sumCents := subtotalCents + taxCents + tipCents
		impliedTax := totalCents - subtotalCents - tipCents
		if tipCents > 0 {
			return fmt.Sprintf(
				"[TOTALS MISMATCH - Subtotal ($%.2f) + Tax ($%.2f) + Tip ($%.2f) = $%.2f, which does not equal Total ($%.2f); expected tax of $%.2f — please verify]",
				float64(subtotalCents)/100.0,
				float64(taxCents)/100.0,
				float64(tipCents)/100.0,
				float64(sumCents)/100.0,
				float64(totalCents)/100.0,
				float64(impliedTax)/100.0,
			)
		}
		return fmt.Sprintf(
			"[TOTALS MISMATCH - Subtotal ($%.2f) + Tax ($%.2f) = $%.2f, which does not equal Total ($%.2f); expected tax of $%.2f — please verify]",
			float64(subtotalCents)/100.0,
			float64(taxCents)/100.0,
			float64(sumCents)/100.0,
			float64(totalCents)/100.0,
			float64(impliedTax)/100.0,
		)
	}
	if hasTotal && totalCents > 0 && taxCents > totalCents/2 {
		return fmt.Sprintf(
			"[TOTALS MISMATCH - Extracted tax ($%.2f) exceeds 50%% of receipt total ($%.2f) — please verify]",
			float64(taxCents)/100.0,
			float64(totalCents)/100.0,
		)
	}
	return ""
}

// VerifyAndBuildPayload converts an AIReceiptExtraction into the backend-facing ExpenseOutputPayload,
// applying all deterministic verification rules.
func VerifyAndBuildPayload(ext AIReceiptExtraction, categories []CategoryItem) (ExpenseOutputPayload, bool) {
	var warnings []string

	// 1. Vendor verification
	vendor, vendorWarn := CleanVendor(ext.Vendor, ext.MerchantAddress)
	if vendorWarn != "" {
		warnings = append(warnings, vendorWarn)
	}

	// 2. Date verification (check all returned date fields so a valid date isn't dropped if dateAsPrinted had extra text)
	var finalDate string
	for _, candidate := range []string{ext.DateAsPrinted, ext.Date, ext.Timestamp} {
		if d, ok := ParseReceiptDateWithOwnerRule(candidate); ok {
			finalDate = d
			break
		}
	}

	// 3. Amount & Tax verification
	totalCents, taxCents, _, needsPass2 := ResolveTaxAndTotal(ext)
	if finalDate == "" {
		needsPass2 = true
	}
	if mismatchMsg := ExplainArithmeticMismatch(ext); mismatchMsg != "" {
		warnings = append(warnings, mismatchMsg)
	}
	if totalCents > 0 && taxCents >= totalCents {
		taxCents = 0
	}

	// 4. Description: built deterministically from the printed line items so it never
	// over-generalizes (e.g. "Grocery Shopping" for a receipt that also has tape and batteries).
	// Free-form model summaries are only used on the legacy schema (no items array).
	var desc string
	if len(ext.Items) > 0 {
		desc = BuildItemsDescription(ext.Items)
	} else {
		desc = strings.TrimSpace(ext.Description)
		if len(strings.Fields(desc)) > 8 || strings.EqualFold(desc, vendor) || looksLikeAddressOrStoreNumber(desc) {
			desc = ""
		}
	}

	// 5. Tender normalization
	tender := normalizeExtractedTender(ext.Tender)

	// 6. Currency defaults to USD per owner rule
	currency := "USD"

	// 7. Category resolution. When a Chart of Accounts is provided:
	// - If items carry per-item categoryCodes, require every purchased item to agree.
	// - Otherwise use the dedicated classification pass's categoryCode (if any), validated against categories.
	var chartAccountID any = ext.ChartAccountID
	catCode := strings.TrimSpace(ext.CategoryCode)
	if len(categories) > 0 {
		chartAccountID = nil
		hasItemCodes := false
		for _, it := range ext.Items {
			if strings.TrimSpace(it.CategoryCode) != "" {
				hasItemCodes = true
				break
			}
		}
		if hasItemCodes {
			catCode = DeriveCategoryFromItems(ext.Items)
		}
		if catCode != "" {
			matched := false
			for _, c := range categories {
				if strings.EqualFold(strings.TrimSpace(c.Code), catCode) {
					if c.ID > 0 {
						chartAccountID = c.ID
					}
					catCode = strings.TrimSpace(c.Code)
					matched = true
					break
				}
			}
			if !matched {
				catCode = ""
				chartAccountID = nil
			}
		}
	}

	var timestampOut string
	if finalDate != "" {
		timestampOut = finalDate + "T00:00:00Z"
	}

	subtotalCents, _ := ParseAmountCents(ext.Subtotal)
	tipCents, _ := ParseAmountCents(ext.Tip)
	lineItems, discountCents, itemWarnings := NormalizeExtractedLineItems(
		ext.Items,
		categories,
		subtotalCents,
		totalCents,
		taxCents,
		tipCents,
		catCode,
		chartAccountID,
	)
	warnings = append(warnings, itemWarnings...)
	if subtotalCents <= 0 && totalCents > 0 {
		subtotalCents = totalCents - taxCents - tipCents
		if subtotalCents < 0 {
			subtotalCents = 0
		}
	}

	payload := ExpenseOutputPayload{
		Timestamp:        timestampOut,
		Vendor:           vendor,
		Description:      desc,
		Subtotal:         float64(subtotalCents) / 100.0,
		Amount:           float64(totalCents) / 100.0,
		TaxAmount:        float64(taxCents) / 100.0,
		TipAmount:        float64(tipCents) / 100.0,
		DiscountAmount:   float64(discountCents) / 100.0,
		CurrencyCode:     currency,
		Tender:           tender,
		ChartAccountID:   chartAccountID,
		ChartAccountCode: catCode,
		LineItems:        lineItems,
		Warnings:         warnings,
	}
	return payload, needsPass2
}

func normalizeExtractedTender(raw string) string {
	t := strings.ToUpper(strings.TrimSpace(raw))
	switch t {
	case "CARD", "VISA", "MASTERCARD", "AMEX", "AMERICAN EXPRESS", "DISCOVER", "DEBIT", "CREDIT", "VISA DEBIT", "US DEBIT", "EFT DEBIT", "EFT":
		// "EFT" on a POS receipt is printed as "EFT DEBIT" (a debit card purchase), not a bank transfer.
		return "CARD"
	case "CASH":
		return "CASH"
	case "CHECK", "CHEQUE":
		return "CHECK"
	case "TRANSFER", "ACH", "WIRE", "NEDBANK":
		return "TRANSFER"
	case "PAYPAL":
		return "PAYPAL"
	case "VENMO":
		return "VENMO"
	case "ZELLE":
		return "ZELLE"
	case "OTHER":
		return "OTHER"
	default:
		return ""
	}
}

// enforceUnknownDefaults preserves backwards compatibility for existing unit tests
// while delegating to VerifyAndBuildPayload.
func enforceUnknownDefaults(raw string) string {
	var ext AIReceiptExtraction
	if err := json.Unmarshal([]byte(raw), &ext); err != nil {
		return raw
	}
	payload, _ := VerifyAndBuildPayload(ext, nil)
	out, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return string(out)
}
