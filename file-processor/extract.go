package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// CategoryItem represents a single Chart of Accounts expense category passed to the AI.
type CategoryItem struct {
	ID          uint   `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// AIReceiptExtraction is the model-facing JSON structure returned by Ollama.
// It supports both the new verification-aware schema (subtotal, taxLines, total, dateAsPrinted,
// merchantAddress, categoryCode) and legacy keys (timestamp, amount, taxAmount, chartAccountId)
// for backwards compatibility with existing unit tests.
type AIReceiptExtraction struct {
	Items           []ReceiptLineItem `json:"items"`
	Vendor          string   `json:"vendor"`
	MerchantAddress string   `json:"merchantAddress"`
	DateAsPrinted   string   `json:"dateAsPrinted"`
	Date            string   `json:"date"`
	Timestamp       string   `json:"timestamp"`
	Subtotal        any      `json:"subtotal"`
	TaxLines        []string `json:"taxLines"`
	TaxAmount       any      `json:"taxAmount"`
	Tip             any      `json:"tip"`
	Total           any      `json:"total"`
	Amount          any      `json:"amount"`
	CurrencyCode    string   `json:"currencyCode"`
	Tender          string   `json:"tender"`
	Description     string   `json:"description"`
	CategoryCode    string   `json:"categoryCode"`
	ChartAccountID  any      `json:"chartAccountId"`
}

// ReceiptLineItem is one purchased line on the receipt as read by the model.
// The category and description of the whole expense are derived deterministically
// from these items (see DeriveCategoryFromItems / BuildItemsDescription) rather than
// trusting a free-form model summary.
type ReceiptLineItem struct {
	Name         string  `json:"name"`
	Quantity     float64 `json:"quantity,omitempty"`
	UnitPrice    any     `json:"unitPrice,omitempty"`
	Amount       any     `json:"amount"`
	TaxFlag      string  `json:"taxFlag,omitempty"`
	CategoryCode string  `json:"categoryCode"`
	IsPersonal   bool    `json:"isPersonal,omitempty"`
	IsTaxExempt  bool    `json:"isTaxExempt,omitempty"`
	IsUnknown    bool    `json:"isUnknown,omitempty"`
}

// OutputLineItem is a normalized, verified line item returned to the backend for persistence in expense_line_items.
type OutputLineItem struct {
	Description      string  `json:"description"`
	Quantity         float64 `json:"quantity"`
	UnitPrice        float64 `json:"unitPrice"`
	Amount           float64 `json:"amount"`
	IsTaxExempt      bool    `json:"isTaxExempt,omitempty"`
	IsPersonal       bool    `json:"isPersonal,omitempty"`
	IsUnknownItem    bool    `json:"isUnknownItem,omitempty"`
	ChartAccountID   any     `json:"chartAccountId"`
	ChartAccountCode string  `json:"chartAccountCode,omitempty"`
}

// ExpenseOutputPayload is the simple expense JSON returned by file-processor to the backend.
type ExpenseOutputPayload struct {
	Timestamp        string           `json:"timestamp"`
	Vendor           string           `json:"vendor"`
	Description      string           `json:"description"`
	Subtotal         float64          `json:"subtotal,omitempty"`
	Amount           float64          `json:"amount"`
	TaxAmount        float64          `json:"taxAmount"`
	TipAmount        float64          `json:"tipAmount,omitempty"`
	DiscountAmount   float64          `json:"discountAmount,omitempty"`
	CurrencyCode     string           `json:"currencyCode"`
	Tender           string           `json:"tender"`
	ChartAccountID   any              `json:"chartAccountId"`
	ChartAccountCode string           `json:"chartAccountCode,omitempty"`
	LineItems        []OutputLineItem `json:"lineItems,omitempty"`
	Warnings         []string         `json:"warnings,omitempty"`
}

// BuildReceiptJSONSchema generates the strict Ollama structured output JSON schema for OCR extraction.
// Category classification is handled in a separate, focused pass (BuildCategoryClassifySchema)
// so OCR is not biased by accounting enums.
func BuildReceiptJSONSchema(categories []CategoryItem) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"vendor":          map[string]any{"type": "string"},
			"merchantAddress": map[string]any{"type": "string"},
			"dateAsPrinted":   map[string]any{"type": "string"},
			"date":            map[string]any{"type": "string"},
			"subtotal":        map[string]any{"type": "string"},
			"taxLines": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string"},
			},
			"taxAmount":    map[string]any{"type": "string"},
			"tip":          map[string]any{"type": "string"},
			"total":        map[string]any{"type": "string"},
			"currencyCode": map[string]any{"type": "string"},
			"tender": map[string]any{
				"type": "string",
				"enum": []string{"", "CARD", "VISA", "MASTERCARD", "AMEX", "DISCOVER", "DEBIT", "CREDIT", "CASH", "CHECK", "TRANSFER", "ACH", "EFT", "PAYPAL", "VENMO", "ZELLE", "OTHER"},
			},
			"items": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":   map[string]any{"type": "string"},
						"amount": map[string]any{"type": "string"},
					},
					"required": []string{"name", "amount"},
				},
			},
		},
		"required": []string{
			"vendor",
			"merchantAddress",
			"dateAsPrinted",
			"date",
			"subtotal",
			"taxLines",
			"taxAmount",
			"tip",
			"total",
			"currencyCode",
			"tender",
			"items",
		},
	}
}

// BuildCategoryClassifySchema generates the JSON schema for the dedicated post-OCR
// categorization pass. Putting "reason" before "categoryCode" forces the model to
// inspect the items before committing to an account code (or "" for uncategorized).
func BuildCategoryClassifySchema(categories []CategoryItem) map[string]any {
	catEnum := []string{""}
	seen := map[string]bool{"": true}
	for _, c := range categories {
		code := strings.TrimSpace(c.Code)
		if code != "" && !seen[code] {
			catEnum = append(catEnum, code)
			seen[code] = true
		}
	}

	categoryProp := map[string]any{
		"type": "string",
	}
	if len(catEnum) > 1 {
		categoryProp["enum"] = catEnum
	}

	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"reason":       map[string]any{"type": "string"},
			"categoryCode": categoryProp,
			"lineCategories": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"index":        map[string]any{"type": "integer"},
						"categoryCode": categoryProp,
						"isPersonal":   map[string]any{"type": "boolean"},
					},
					"required": []string{"index", "categoryCode"},
				},
			},
		},
		"required": []string{"reason", "categoryCode"},
	}
}

// BuildCategoryClassifyPrompt builds the conservative bookkeeping prompt for the
// post-OCR categorization pass, classifying both individual line items and the overall receipt.
func BuildCategoryClassifyPrompt(vendor string, items []ReceiptLineItem, categories []CategoryItem) string {
	var coaBuilder strings.Builder
	for _, c := range categories {
		code := strings.TrimSpace(c.Code)
		name := strings.TrimSpace(c.Name)
		desc := strings.TrimSpace(c.Description)
		if desc != "" {
			coaBuilder.WriteString(fmt.Sprintf("- %s: %s -- %s\n", code, name, desc))
		} else {
			coaBuilder.WriteString(fmt.Sprintf("- %s: %s\n", code, name))
		}
	}

	var itemNames []string
	var indexedItems strings.Builder
	for idx, it := range purchasedItems(items) {
		n := strings.TrimSpace(it.Name)
		if n != "" {
			itemNames = append(itemNames, n)
		} else {
			n = "Unknown Item"
		}
		indexedItems.WriteString(fmt.Sprintf("  [%d] %s\n", idx, n))
	}

	return fmt.Sprintf(`You are a conservative bookkeeper. Classify each purchased line item on this receipt into its appropriate Chart of Accounts code (in "lineCategories"), and set top-level "categoryCode" ONLY if you are 95 percent sure EVERY purchased item on the receipt belongs to that single business expense account.

STRICT RULES:
- For any line item named "Unknown Item" or any unclear/ambiguous abbreviation, set its categoryCode to "" (uncategorized). Never guess a category for an unknown item.
- For top-level "categoryCode": return "" (uncategorized) for ANY grocery store, supermarket, or general retailer receipt (e.g. Walmart, Target, Costco, Whole Foods, Trader Joe's, WinCo, SPAR) that contains food, groceries, drinks, personal care, clothing, shoes, toys, medicine, household/cleaning items, or a mix of different item types.
- If even ONE item on the receipt is food, groceries, personal care, toiletries, dish soap/cleaning, clothing, toys, or an unclear abbreviation, top-level "categoryCode" MUST be "" — EVERY item must clearly belong to the same business account.
- NEVER use 5060 (Supplies & Materials), 5000 (Cost of Goods Sold), or 5050 (Office Supplies) as a catch-all for groceries, household goods, cleaning products, or mixed retail purchases.
- Only return a top-level "categoryCode" if ALL items clearly and unambiguously belong to that single business account (for example: all items are restaurant/cafe food & drinks -> Meals & Entertainment; all items are office stationery/printer supplies -> Office Supplies; all items are fuel/auto -> Vehicle & Mileage).
- In "lineCategories", classify each individual item [index] with its specific business categoryCode (or "" if unknown/personal/ambiguous).

CHART OF ACCOUNTS:
%s
RECEIPT:
Vendor: %s
Items: %s
Indexed Line Items:
%s
Return JSON with "reason" first, then "categoryCode" and "lineCategories".`, coaBuilder.String(), strings.TrimSpace(vendor), strings.Join(itemNames, ", "), indexedItems.String())
}

// BuildFocusedVerifySchema builds a minimal JSON schema for Pass 2 arithmetic/date verification.
func BuildFocusedVerifySchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"dateAsPrinted": map[string]any{"type": "string"},
			"subtotal":      map[string]any{"type": "string"},
			"taxLines": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string"},
			},
			"taxAmount": map[string]any{"type": "string"},
			"tip":       map[string]any{"type": "string"},
			"total":     map[string]any{"type": "string"},
		},
		"required": []string{"dateAsPrinted", "subtotal", "taxLines", "taxAmount", "tip", "total"},
	}
}

// BuildReceiptExtractionPrompt builds the full instruction prompt including the JSON payload
// template, strict rules per field, and the dynamic Chart of Accounts table.
// docPrefix (when non-empty) is placed at token position 0 of the prompt so that Ollama's
// prefix KV-cache never reuses stale text-prefix KV states from a different receipt image.
func BuildReceiptExtractionPrompt(mode string, categories []CategoryItem, docPrefix ...string) string {
	var prefixHeader string
	if len(docPrefix) > 0 && strings.TrimSpace(docPrefix[0]) != "" {
		prefixHeader = fmt.Sprintf("[DocumentRef: %s]\n", strings.TrimSpace(docPrefix[0]))
	}
	var intro string
	switch mode {
	case "text":
		intro = prefixHeader + "You are a receipt data extractor for a bookkeeping system. Analyze the raw receipt text below and extract the expense details."
	case "pdf_vision":
		intro = prefixHeader + "You are a receipt data extractor for a bookkeeping system. Look at these receipt PDF page images carefully and extract the expense details."
	default:
		intro = prefixHeader + "You are a receipt data extractor for a bookkeeping system. Look at this receipt image carefully and extract the expense details."
	}

	return fmt.Sprintf(`%s
Accuracy is the #1 priority. A blank field ("") is ALWAYS better than a guess or wrong value.

STRICT EXTRACTION RULES:
1. Return ONLY a single valid JSON object matching the exact template below. No markdown, no commentary.
2. Fill each field ONLY from text clearly printed on this receipt. Never guess, infer, or invent values.
3. If any field is missing, cut off, creased, blurry, or uncertain, leave it as "" (or [] for taxLines).

FIELD RULES:
- vendor: The merchant/business brand name ONLY (e.g. "Walmart", "Trader Joe's", "Costco Wholesale").
  CRITICAL: An ADDRESS IS NOT A VENDOR. Never put street numbers, street names (Road, Rd, Ave, St, Blvd), city, state/province, postal/ZIP code, phone numbers, URLs, or "STORE #1234" into vendor. If the top of the receipt is cut off and only shows "STORE 1079 / 9455 MISSISSAUGA ROAD", then vendor MUST be "".
- merchantAddress: The store's street address, city, state/province, and postal code as printed. Put all address text here, NEVER in vendor. Default "".
- dateAsPrinted: The transaction date exactly as printed on the receipt (e.g. "08/16/23", "26/01/2015", "06-28-2014", "02/10/2021"). Do not include register/item codes. Default "".
- date: The transaction date normalized to YYYY-MM-DD. Date rule: assume MM/DD/YYYY when the first number is <= 12 (e.g. 08/16/23 -> 2023-08-16); if the first number is > 12, the format is DD/MM/YYYY (e.g. 26/01/2015 -> 2015-01-26, 23.02.21 -> 2021-02-23). Default "" if no date is printed.
- subtotal: The printed SUBTOTAL before tax, digits and decimal point only (e.g. "164.62"). If no line labeled SUBTOTAL is printed, leave as "".
- taxLines: Array of every individual tax amount printed on the receipt (e.g. ["1.40"] or ["1.05", "0.35"]).
  CRITICAL TAX RULES:
  * Only include actual TAX / HST / GST / PST / VAT tax amounts (including leading-decimal tax like "**** TAX .93" -> "0.93").
  * NEVER include DISCOUNT GIVEN, YOU SAVED, CHANGE DUE, CASH TENDERED, or VAT-inclusive / taxable base totals.
  * On a VAT table with columns like "VAT rate | excl. | TAX | incl.", extract ONLY the TAX column value into taxLines and taxAmount, NEVER the "excl." or "incl." value.
  * If there is no tax line or tax is 0, return [].
- taxAmount: The total tax printed on the receipt (if multiple tax lines are printed, add all tax lines together), digits and decimal point only (e.g. "16.51", "0.93", "28.52"). If no tax is printed, return "0".
- tip: Printed tip/gratuity amount if present, otherwise "".
- total: The final grand total paid (labeled TOTAL / TOTAL FOR N ITEMS / AMOUNT DUE / BALANCE / BAL), including tax. NOT subtotal, NOT cash tendered, NOT change due, and NOT a single VAT row's "incl." column. Digits and decimal point only (e.g. "181.13"). Default "".
- currencyCode: 3-letter ISO currency code if printed or unmistakable, otherwise "USD".
- tender: One of "CARD", "CASH", "CHECK", "TRANSFER", "PAYPAL", "VENMO", "ZELLE", "OTHER" ONLY if the payment method is explicitly printed on the receipt:
  * "CASH", "CASH TEND" -> "CASH"
  * "CHECK", "CHEQUE", "Check/Member Prntd" -> "CHECK"
  * "TENDERED Nedbank", "NEDBANK", "ACH", "BANK TRANSFER", "WIRE" -> "TRANSFER"
  * "VISA", "MASTERCARD", "MCARD TEND", "AMEX", "DISCOVER", "DEBIT", "CREDIT", "EFT DEBIT", "US DEBIT", "VISA TEND", "DEBIT TEND" -> "CARD"
  * If no payment tender line is printed on the receipt (for example, the receipt only shows items and TOTAL / Balance Due), tender MUST be "". Do NOT guess "CARD" or "CASH".
- items: EVERY purchased line item printed on the receipt, top to bottom (include ALL items; do NOT cap or drop items, and DO include repeated identical items if printed on separate lines). Do NOT include SUBTOTAL, TAX, TOTAL, TENDER, CHANGE, payment, or account lines.
  * name: a short plain-English name for the item (without UPC/barcode numbers). Expand an abbreviation ONLY when it is obvious (e.g. "GV OATMEAL" -> "Oatmeal", "50YD PKGTAPE" -> "Packing tape", "TIDEHEORG107" -> "Tide detergent"). CRITICAL: NEVER drop or skip a line item because you cannot determine what it is — if a line item's name is unreadable, blurry, cut off, or an undecipherable code/abbreviation, set name to "Unknown Item" and still record its printed amount.
  * amount: the price printed on that line, digits and decimal point only (e.g. "6.99"). Use a leading "-" for discounts, coupons, voids, or savings lines.

EXPECTED JSON PAYLOAD:
{
  "vendor": "",
  "merchantAddress": "",
  "dateAsPrinted": "",
  "date": "",
  "subtotal": "",
  "taxLines": [],
  "taxAmount": "",
  "tip": "",
  "total": "",
  "currencyCode": "USD",
  "tender": "",
  "items": [
    {"name": "", "amount": ""}
  ]
}`, intro)
}

// BuildFocusedVerifyPrompt creates a short, focused prompt for Pass 2 arithmetic/date re-reading,
// optionally injecting the specific arithmetic mismatch discovered in Pass 1 so the model knows
// what didn't add up.
func BuildFocusedVerifyPrompt(docPrefix string, mismatchHint ...string) string {
	var prefixHeader string
	if strings.TrimSpace(docPrefix) != "" {
		prefixHeader = fmt.Sprintf("[DocumentRef: %s-pass2]\n", strings.TrimSpace(docPrefix))
	}
	var hintBlock string
	if len(mismatchHint) > 0 && strings.TrimSpace(mismatchHint[0]) != "" {
		hintBlock = "\nARITHMETIC ALERT FROM FIRST READ:\n" + strings.TrimSpace(mismatchHint[0]) + "\nLook closely at the image to find which number was misread or missed so the totals add up.\n"
	}
	return prefixHeader + `Look ONLY at the summary totals block (SUBTOTAL, TAX lines, TIP, TOTAL) and the transaction date on this cropped receipt image. Ignore all line items, barcodes, and terminal codes.` + hintBlock + `
Read each number digit-by-digit. Watch carefully for:
1. Creases or folds over leading digits (for example "HST 13.0000% $16.51" where the "1" in 16.51 sits on a vertical crease).
2. Multiple tax lines (e.g. TAX 1 + TAX 2 + TAX 5, or TAX 1 + TAX 3/4): include EVERY printed tax line in taxLines and their sum in taxAmount.
3. VAT tables ("VAT rate | excl. | TAX | incl."): read ONLY the TAX column (e.g. "28.52"), NEVER the incl. column.
4. Distinguish "5" vs "6" carefully (e.g. "12.58" vs "12.68", "4.58" vs "4.68", "1.45" vs "1.55") and confirm that subtotal + taxAmount == total.
Rules:
- subtotal: exact digits printed next to SUBTOTAL (or "" if none).
- taxLines: array of each printed tax amount ONLY (HST, GST, PST, TAX, VAT). Never include discounts, savings, change, or VAT-inclusive amounts.
- taxAmount: sum of all printed tax lines (or "0" if no tax).
- tip: printed tip amount (or "").
- total: exact digits printed next to TOTAL (not cash tendered, not change).
- dateAsPrinted: the date string exactly as printed on the receipt (or "").
Return ONLY the JSON object.`
}

// ShortContentHash returns a 12-char hex SHA-256 prefix for deterministic KV-cache isolation per document.
func ShortContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:6])
}
