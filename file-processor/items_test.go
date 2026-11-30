package main

import "testing"

func TestDeriveCategoryFromItems(t *testing.T) {
	cases := []struct {
		name  string
		items []ReceiptLineItem
		want  string
	}{
		{"no items", nil, ""},
		{"all same", []ReceiptLineItem{{Name: "Copy paper", Amount: "9.99", CategoryCode: "5050"}, {Name: "Pens", Amount: "3.49", CategoryCode: "5050"}}, "5050"},
		{"mixed accounts", []ReceiptLineItem{{Name: "Packing tape", Amount: "1.12", CategoryCode: "5060"}, {Name: "Copy paper", Amount: "9.99", CategoryCode: "5050"}}, ""},
		{"one uncategorized item", []ReceiptLineItem{{Name: "Packing tape", Amount: "1.12", CategoryCode: "5060"}, {Name: "Dish soap", Amount: "5.97", CategoryCode: ""}}, ""},
		{"all uncategorized", []ReceiptLineItem{{Name: "Eggs", Amount: "3.69"}, {Name: "Beans", Amount: "1.29"}}, ""},
		{"discount line ignored", []ReceiptLineItem{{Name: "Toner", Amount: "59.99", CategoryCode: "5050"}, {Name: "$2 off coupon", Amount: "-2.00", CategoryCode: ""}}, "5050"},
		{"trailing minus discount ignored", []ReceiptLineItem{{Name: "Fuel", Amount: "40.00", CategoryCode: "5510"}, {Name: "WC Fill", Amount: "2.00-", CategoryCode: ""}}, "5510"},
		{"only discounts", []ReceiptLineItem{{Name: "Discount given", Amount: "0.57", CategoryCode: "5060"}}, ""},
	}
	for _, tc := range cases {
		if got := DeriveCategoryFromItems(tc.items); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestBuildItemsDescription(t *testing.T) {
	if got := BuildItemsDescription(nil); got != "" {
		t.Errorf("empty: got %q", got)
	}
	few := []ReceiptLineItem{{Name: "TOOTHBRUSH", Amount: "0.96"}, {Name: "Women slippers", Amount: "9.86"}}
	if got := BuildItemsDescription(few); got != "Toothbrush, Women slippers" {
		t.Errorf("few: got %q", got)
	}
	dup := []ReceiptLineItem{{Name: "50YD PKGTAPE", Amount: "1.12"}, {Name: "50YD PKGTAPE", Amount: "1.12"}, {Name: "Lint roller", Amount: "5.78"}}
	if got := BuildItemsDescription(dup); got != "50yd pkgtape, Lint roller" {
		t.Errorf("dup: got %q", got)
	}
	many := []ReceiptLineItem{
		{Name: "Tortillas", Amount: "6.99"}, {Name: "Eggs", Amount: "3.69"}, {Name: "Black beans", Amount: "1.29"},
		{Name: "Frozen mangoes", Amount: "2.99"}, {Name: "Strawberries", Amount: "2.99"}, {Name: "$2 off", Amount: "-2.00"},
		{Name: "007874", Amount: "1.00"},
	}
	if got := BuildItemsDescription(many); got != "Tortillas, Eggs, Black beans + 2 more items" {
		t.Errorf("many: got %q", got)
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

func TestNormalizeExtractedLineItems_UnknownPreservationAndResidualBalance(t *testing.T) {
	cats := []CategoryItem{
		{ID: 26, Code: "5050", Name: "Office Supplies"},
		{ID: 27, Code: "5060", Name: "Supplies & Materials"},
	}

	// Receipt with 1 clear item ($10.00), 1 SKU-only item ($5.00), 1 coupon (-$2.00), and a $20.00 subtotal
	// ($10 + $5 - $2 = $13, leaving $7.00 unitemized -> auto-generates "Unknown Item (Unitemized Receipt Balance)")
	items := []ReceiptLineItem{
		{Name: "Copy paper", Amount: "10.00", CategoryCode: "5050"},
		{Name: "007874", Amount: "5.00", CategoryCode: "5050"}, // SKU-only must become Unknown Item & uncategorized
		{Name: "Store coupon", Amount: "-2.00"},
	}
	outLines, discountCents, warnings := NormalizeExtractedLineItems(items, cats, 2000, 2160, 160, 0, "", nil)
	if discountCents != 200 {
		t.Fatalf("expected discountCents=200, got %d", discountCents)
	}
	if len(outLines) != 3 {
		t.Fatalf("expected 3 output line items (2 extracted + 1 residual balance), got %d: %+v", len(outLines), outLines)
	}
	if outLines[0].Description != "Copy paper" || outLines[0].ChartAccountCode != "5050" || outLines[0].IsUnknownItem {
		t.Errorf("line 0 unexpected: %+v", outLines[0])
	}
	if !outLines[1].IsUnknownItem || outLines[1].ChartAccountID != nil || outLines[1].ChartAccountCode != "" {
		t.Errorf("line 1 (SKU-only) must be marked IsUnknownItem with nil category, got: %+v", outLines[1])
	}
	if !outLines[2].IsUnknownItem || outLines[2].Amount != 7.00 || outLines[2].ChartAccountID != nil {
		t.Errorf("line 2 (residual balance) must be $7.00 Unknown Item, got: %+v", outLines[2])
	}
	if len(warnings) == 0 {
		t.Errorf("expected warning when residual Unknown Item line is appended")
	}
}
