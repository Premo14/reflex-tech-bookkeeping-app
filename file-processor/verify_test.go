package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseReceiptDateWithOwnerRule(t *testing.T) {
	cases := []struct {
		raw    string
		want   string
		wantOK bool
	}{
		{"08/20/10", "2010-08-20", true},
		{"06-28-2014", "2014-06-28", true},
		{"10/18/20", "2020-10-18", true},
		{"04/27/19", "2019-04-27", true},
		{"12/08/15", "2015-12-08", true},
		{"26/01/2015 16:13", "2015-01-26", true}, // first number 26 > 12 -> DD/MM/YYYY
		{"23.02.21 16:17", "2021-02-23", true},   // first number 23 > 12 -> DD/MM/YY
		{"04/20/2016", "2016-04-20", true},       // first number 04 <= 12 -> MM/DD/YYYY
		{"08/16/23 18:51:49", "2023-08-16", true},
		{"2023-08-16T18:51:49Z", "2023-08-16", true},
		{"", "", false},
		{"not-a-date", "", false},
	}

	for _, tc := range cases {
		got, ok := ParseReceiptDateWithOwnerRule(tc.raw)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("ParseReceiptDateWithOwnerRule(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestLooksLikeAddressOrStoreNumber_VendorsAndAddresses(t *testing.T) {
	addresses := []string{
		"9455 MISSISSAUGA ROAD",
		"STORE 1079",
		"ST# 01079",
		"BRAMPTON, ON L6X 0Z8",
		"L6X 0Z8",
		"951 AVENIDA PICO",
		"SAN CLEMENTE CA 92673",
		"2001 Greenville Ave",
		"(469) 334-0614",
		"www.traderjoes.com",
		"survey.walmart.com",
		"RECEIPT",
		"TAX INVOICE",
	}
	for _, a := range addresses {
		if !looksLikeAddressOrStoreNumber(a) {
			t.Errorf("expected %q to be rejected as address/store number", a)
		}
	}

	validVendors := []string{
		"Walmart",
		"WAL*MART",
		"WAL-MART",
		"TRADER JOE'S",
		"Whole Foods Market",
		"MOMI & TOY'S CRÊPERIE",
		"SPAR",
		"Costco Wholesale",
		"WinCo Foods",
		"7-Eleven",
		"76",
		"3M",
	}
	for _, v := range validVendors {
		if looksLikeAddressOrStoreNumber(v) {
			t.Errorf("expected %q to be accepted as a valid vendor", v)
		}
	}
}

func TestResolveTaxAndTotal(t *testing.T) {
	// 1. Discount line misread as tax when subtotal == total (0.jpg: subtotal 5.11, total 5.11, bogus tax 0.57)
	tot, tax, verified, needsPass2 := ResolveTaxAndTotal(AIReceiptExtraction{
		Subtotal:  "5.11",
		TaxAmount: "0.57",
		Total:     "5.11",
	})
	if tot != 511 || tax != 0 || !verified || needsPass2 {
		t.Errorf("0.jpg case: got tot=%d tax=%d verified=%v pass2=%v, want 511, 0, true, false", tot, tax, verified, needsPass2)
	}

	// 2. Multiple tax lines summed (e.g. 1.05 + 0.35 = 1.40, subtotal 17.35, total 18.75)
	tot, tax, verified, needsPass2 = ResolveTaxAndTotal(AIReceiptExtraction{
		Subtotal:  "17.35",
		TaxLines:  []string{"1.05", "0.35"},
		TaxAmount: "1.05",
		Total:     "18.75",
	})
	if tot != 1875 || tax != 140 || !verified || needsPass2 {
		t.Errorf("multi-tax case: got tot=%d tax=%d verified=%v pass2=%v, want 1875, 140, true, false", tot, tax, verified, needsPass2)
	}

	// 3. Creased tax digit (walmart-receipt.jpg: subtotal 164.62, total 181.13, misread tax 6.51 -> triggers Pass 2)
	ext := AIReceiptExtraction{
		Subtotal:  "164.62",
		TaxLines:  []string{"6.51"},
		TaxAmount: "6.51",
		Total:     "181.13",
	}
	tot, tax, verified, needsPass2 = ResolveTaxAndTotal(ext)
	if tot != 18113 || verified || !needsPass2 {
		t.Errorf("creased tax case: got tot=%d tax=%d verified=%v pass2=%v, want verified=false, pass2=true", tot, tax, verified, needsPass2)
	}
	msg := ExplainArithmeticMismatch(ext)
	if !strings.Contains(msg, "[TOTALS MISMATCH") || !strings.Contains(msg, "164.62") || !strings.Contains(msg, "6.51") || !strings.Contains(msg, "181.13") || !strings.Contains(msg, "16.51") {
		t.Errorf("expected detailed TOTALS MISMATCH diagnostic, got: %s", msg)
	}
	payload, _ := VerifyAndBuildPayload(ext, nil)
	foundWarning := false
	for _, w := range payload.Warnings {
		if strings.HasPrefix(w, "[TOTALS MISMATCH") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Errorf("expected VerifyAndBuildPayload to include [TOTALS MISMATCH warning when unresolved, got: %v", payload.Warnings)
	}
}

func TestBuildReceiptJSONSchema_AndPrompt(t *testing.T) {
	cats := []CategoryItem{
		{ID: 5, Code: "5050", Name: "Office Supplies", Description: "Stationery and office materials"},
		{ID: 9, Code: "5090", Name: "Meals & Entertainment", Description: "Client meals"},
	}
	ocrSchema := BuildReceiptJSONSchema(cats)
	rawOCR, err := json.Marshal(ocrSchema)
	if err != nil {
		t.Fatalf("marshal ocr schema: %v", err)
	}
	if !strings.Contains(string(rawOCR), `"items"`) {
		t.Errorf("OCR schema missing items property: %s", string(rawOCR))
	}

	catSchema := BuildCategoryClassifySchema(cats)
	rawCat, err := json.Marshal(catSchema)
	if err != nil {
		t.Fatalf("marshal classify schema: %v", err)
	}
	if !strings.Contains(string(rawCat), `"5050"`) || !strings.Contains(string(rawCat), `"5090"`) {
		t.Errorf("classify schema enum missing category codes: %s", string(rawCat))
	}

	catPrompt := BuildCategoryClassifyPrompt("Staples", []ReceiptLineItem{{Name: "Copy paper", Amount: "9.99"}}, cats)
	if !strings.Contains(catPrompt, "5050: Office Supplies -- Stationery and office materials") {
		t.Errorf("classify prompt missing formatted COA entry: %s", catPrompt)
	}
}
