package main

import (
	"encoding/json"
	"strings"
	"testing"
)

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
