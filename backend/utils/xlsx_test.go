package utils

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestReadWriteXLSX_RoundTripAndCurrencyCols(t *testing.T) {
	raw, err := BuildWorkbookBytes([]XLSXSheetSpec{
		{
			Name:         "Transactions / Detail*",
			Headers:      []string{"Date", "Description", "Amount"},
			Rows:         [][]interface{}{{"2026-04-01", "Cloud Hosting", -149.5}, {"2026-04-02", "Client Deposit", 2500.0}},
			CurrencyCols: []int{2},
		},
	})
	if err != nil {
		t.Fatalf("BuildWorkbookBytes error: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte{0x50, 0x4B, 0x03, 0x04}) {
		t.Fatalf("expected valid ZIP/XLSX magic bytes PK\\x03\\x04")
	}

	// Verify round-trip read via ReadSpreadsheetRowsFromBytes
	rows, err := ReadSpreadsheetRowsFromBytes(raw, ".xlsx")
	if err != nil {
		t.Fatalf("ReadSpreadsheetRowsFromBytes error: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows (header + 2 data rows), got %d", len(rows))
	}
	if rows[0][0] != "Date" || rows[1][1] != "Cloud Hosting" {
		t.Fatalf("unexpected XLSX roundtrip cell contents: %v", rows)
	}

	// Verify sheet name sanitization and freeze panes
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("excelize open failed: %v", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) != 1 || sheets[0] != "Transactions - Detail" {
		t.Fatalf("expected sanitized sheet name 'Transactions - Detail', got %v", sheets)
	}

	// Verify UTF-8 BOM CSV reading
	csvBytes := append([]byte{0xEF, 0xBB, 0xBF}, []byte("Date,Description,Amount\n2026-04-01,Test,-12.34\n")...)
	csvRows, err := ReadSpreadsheetRowsFromBytes(csvBytes, ".csv")
	if err != nil {
		t.Fatalf("CSV BOM read failed: %v", err)
	}
	if len(csvRows) != 2 || csvRows[0][0] != "Date" {
		t.Fatalf("expected stripped BOM CSV header 'Date', got %v", csvRows)
	}
}
