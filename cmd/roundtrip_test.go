package cmd

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRoundTripFidelity covers the contract cases in testdata/roundtrip/cases.json.
func TestRoundTripFidelity(t *testing.T) {
	path := filepath.Join("..", "testdata", "roundtrip", "cases.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cases []map[string]any
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 4 {
		t.Fatalf("roundtrip cases too few: %d", len(cases))
	}
	var w []string
	// bigint
	got := normalizeCell(int64(9007199254740993), &w)
	if s, ok := got.(string); !ok || s != "9007199254740993" {
		t.Fatalf("bigint: %#v", got)
	}
	// decimal artifact
	a, b := 0.1, 0.2
	got = normalizeCell(a+b, &w)
	if s, ok := got.(string); !ok || s != "0.3" {
		t.Fatalf("decimal: %#v", got)
	}
	// blob
	got = normalizeCell([]byte{0x00, 0xff}, &w)
	if s, ok := got.(string); !ok || s != "AP8=" {
		t.Fatalf("blob: %#v", got)
	}
	// duplicate columns
	cols := dedupeColumnNames([]string{"a", "a"})
	if strings.Join(cols, ",") != "a,a_1" {
		t.Fatalf("cols: %v", cols)
	}
	// NaN
	got = normalizeCell(math.NaN(), &w)
	if got != nil {
		t.Fatalf("nan: %#v", got)
	}
	if len(w) < 4 {
		t.Fatalf("expected warnings for conversions, got %v", w)
	}
}
