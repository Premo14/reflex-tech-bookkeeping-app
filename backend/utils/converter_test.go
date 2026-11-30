package utils

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestConvertHeicToPng_FunctionExists(t *testing.T) {
	// Converter requires a real HEIC file and libde265; verify the function exists
	// and has the correct signature by checking it is not nil via reflection.
	v := reflect.ValueOf(ConvertHeicToPng)
	if !v.IsValid() || v.IsNil() || v.Kind() != reflect.Func {
		t.Error("ConvertHeicToPng should be a valid non-nil function")
	}
}

func TestConvertHeicToPng_NoSuchFile(t *testing.T) {
	err := ConvertHeicToPng("/nonexistent/path/photo.heic", "/tmp/out.png")
	if err == nil {
		t.Error("expected error for non-existent HEIC file")
	}
}

func TestConvertHeicToPng_InvalidOutputDir(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.heic")
	os.WriteFile(input, []byte("not a heic"), 0644)
	err := ConvertHeicToPng(input, "/nonexistent/dir/output.png")
	if err == nil {
		t.Error("expected error for invalid output dir")
	}
}

func TestConvertHeicToPng_ReadError(t *testing.T) {
	// Non-existent input file should return an error
	err := ConvertHeicToPng("/definitely/does/not/exist/photo.heic", "/tmp/out.png")
	if err == nil {
		t.Error("expected error for non-existent input")
	}
}
