package utils

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
)

// XLSXSheetSpec describes a single worksheet to write inside an exported .xlsx workbook.
type XLSXSheetSpec struct {
	Name         string
	Headers      []string
	Rows         [][]interface{}
	CurrencyCols []int
}

// ReadSpreadsheetRows parses .csv (trimming optional UTF-8 BOM) or .xlsx files into string rows.
func ReadSpreadsheetRows(filePath string) ([][]string, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	return ReadSpreadsheetRowsFromBytes(data, filepath.Ext(filePath))
}

// ReadSpreadsheetRowsFromBytes parses in-memory .csv or .xlsx bytes into string rows.
func ReadSpreadsheetRowsFromBytes(data []byte, ext string) ([][]string, error) {
	extLower := strings.ToLower(strings.TrimSpace(ext))
	switch extLower {
	case ".csv", "":
		cleaned := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
		reader := csv.NewReader(bytes.NewReader(cleaned))
		reader.FieldsPerRecord = -1
		reader.TrimLeadingSpace = true
		rows, err := reader.ReadAll()
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("failed to parse CSV: %w", err)
		}
		return rows, nil
	case ".xlsx":
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("failed to open XLSX workbook: %w", err)
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("XLSX workbook contains no worksheets")
		}
		for _, sheetName := range sheets {
			rows, rErr := f.GetRows(sheetName)
			if rErr != nil {
				return nil, fmt.Errorf("failed to read XLSX sheet %q: %w", sheetName, rErr)
			}
			if len(rows) > 0 {
				return rows, nil
			}
		}
		return [][]string{}, nil
	default:
		return nil, fmt.Errorf("unsupported spreadsheet format %q", ext)
	}
}

func sanitizeSheetName(raw string, fallbackIdx int, used map[string]bool) string {
	replacer := strings.NewReplacer("[", "", "]", "", ":", "", "*", "", "?", "", "/", "-", "\\", "-")
	clean := strings.TrimSpace(replacer.Replace(raw))
	if clean == "" {
		clean = fmt.Sprintf("Sheet%d", fallbackIdx)
	}
	runes := []rune(clean)
	if len(runes) > 31 {
		clean = string(runes[:31])
	}
	candidate := clean
	for suffix := 2; used[strings.ToLower(candidate)]; suffix++ {
		sfx := fmt.Sprintf("_%d", suffix)
		maxBase := 31 - len([]rune(sfx))
		baseRunes := []rune(clean)
		if len(baseRunes) > maxBase {
			baseRunes = baseRunes[:maxBase]
		}
		candidate = string(baseRunes) + sfx
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// BuildWorkbookBytes constructs a formatted .xlsx workbook in memory.
func BuildWorkbookBytes(sheets []XLSXSheetSpec) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	boldHeaderStyle, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
	})
	if err != nil {
		return nil, err
	}
	currencyFmt := "#,##0.00"
	currencyStyle, err := f.NewStyle(&excelize.Style{
		CustomNumFmt: &currencyFmt,
	})
	if err != nil {
		return nil, err
	}

	usedNames := make(map[string]bool)
	defaultSheet := f.GetSheetName(0)

	if len(sheets) == 0 {
		sheets = []XLSXSheetSpec{{Name: "Sheet1"}}
	}

	for idx, spec := range sheets {
		sheetName := sanitizeSheetName(spec.Name, idx+1, usedNames)
		if idx == 0 {
			if err := f.SetSheetName(defaultSheet, sheetName); err != nil {
				return nil, err
			}
		} else {
			if _, err := f.NewSheet(sheetName); err != nil {
				return nil, err
			}
		}

		currencyColSet := make(map[int]bool, len(spec.CurrencyCols))
		for _, c := range spec.CurrencyCols {
			currencyColSet[c] = true
		}

		numCols := len(spec.Headers)
		for _, r := range spec.Rows {
			if len(r) > numCols {
				numCols = len(r)
			}
		}
		colWidths := make([]int, numCols)
		for c := range colWidths {
			colWidths[c] = 12
		}

		if len(spec.Headers) > 0 {
			for cIdx, h := range spec.Headers {
				cell, _ := excelize.CoordinatesToCellName(cIdx+1, 1)
				_ = f.SetCellValue(sheetName, cell, h)
				_ = f.SetCellStyle(sheetName, cell, cell, boldHeaderStyle)
				if l := len(h) + 4; l > colWidths[cIdx] {
					colWidths[cIdx] = l
				}
			}
			_ = f.SetPanes(sheetName, &excelize.Panes{
				Freeze:      true,
				YSplit:      1,
				TopLeftCell: "A2",
				ActivePane:  "bottomLeft",
			})
		}

		rowOffset := 1
		if len(spec.Headers) > 0 {
			rowOffset = 2
		}
		for rIdx, rowVals := range spec.Rows {
			excelRow := rIdx + rowOffset
			for cIdx, val := range rowVals {
				cell, _ := excelize.CoordinatesToCellName(cIdx+1, excelRow)
				_ = f.SetCellValue(sheetName, cell, val)
				if currencyColSet[cIdx] {
					_ = f.SetCellStyle(sheetName, cell, cell, currencyStyle)
				}
				strLen := len(fmt.Sprintf("%v", val)) + 3
				if strLen > colWidths[cIdx] {
					colWidths[cIdx] = strLen
				}
			}
		}

		for cIdx, w := range colWidths {
			if w < 12 {
				w = 12
			} else if w > 48 {
				w = 48
			}
			colName, err := excelize.ColumnNumberToName(cIdx + 1)
			if err == nil {
				_ = f.SetColWidth(sheetName, colName, colName, float64(w))
			}
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
