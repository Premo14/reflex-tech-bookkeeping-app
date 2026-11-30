package main

import (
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

func TestVerifyAndBuildPayload_CategoryRequiresUnanimousItems(t *testing.T) {
	cats := []CategoryItem{{ID: 26, Code: "5050", Name: "Office Supplies"}, {ID: 27, Code: "5060", Name: "Supplies & Materials"}}

	mixed := AIReceiptExtraction{
		Vendor: "Walmart", Total: "26.60", DateAsPrinted: "05/04/17",
		CategoryCode: "5060", // a receipt-level guess must be ignored
		Items: []ReceiptLineItem{
			{Name: "Packing tape", Amount: "1.12", CategoryCode: "5060"},
			{Name: "Dawn dish soap", Amount: "5.97", CategoryCode: ""},
		},
	}
	p, _ := VerifyAndBuildPayload(mixed, cats)
	if p.ChartAccountID != nil || p.ChartAccountCode != "" {
		t.Errorf("mixed receipt should be uncategorized, got id=%v code=%q", p.ChartAccountID, p.ChartAccountCode)
	}
	if p.Description != "Packing tape, Dawn dish soap" {
		t.Errorf("description should list items, got %q", p.Description)
	}

	uniform := mixed
	uniform.Items = []ReceiptLineItem{{Name: "Copy paper", Amount: "9.99", CategoryCode: "5050"}, {Name: "Pens", Amount: "3.49", CategoryCode: "5050"}}
	p, _ = VerifyAndBuildPayload(uniform, cats)
	if p.ChartAccountCode != "5050" || p.ChartAccountID != uint(26) {
		t.Errorf("uniform receipt should be 5050/26, got id=%v code=%q", p.ChartAccountID, p.ChartAccountCode)
	}

	unknownCode := mixed
	unknownCode.Items = []ReceiptLineItem{{Name: "Thing", Amount: "1.00", CategoryCode: "9999"}}
	p, _ = VerifyAndBuildPayload(unknownCode, cats)
	if p.ChartAccountID != nil || p.ChartAccountCode != "" {
		t.Errorf("unknown code should be uncategorized, got id=%v code=%q", p.ChartAccountID, p.ChartAccountCode)
	}
}

func TestNormalizeExtractedTender_EFTIsCard(t *testing.T) {
	if got := normalizeExtractedTender("EFT"); got != "CARD" {
		t.Errorf("EFT: got %q want CARD", got)
	}
	if got := normalizeExtractedTender(""); got != "" {
		t.Errorf("blank tender must stay blank, got %q", got)
	}
}
