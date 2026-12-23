package cmd

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestNormalizeCellFidelity(t *testing.T) {
	var warnings []string
	if got := normalizeCell(math.NaN(), &warnings); got != nil {
		t.Fatalf("NaN -> %v, want nil", got)
	}
	if got := normalizeCell(math.Inf(1), &warnings); got != nil {
		t.Fatalf("Inf -> %v, want nil", got)
	}
	if got := normalizeCell(int64(9007199254740993), &warnings); got != "9007199254740993" {
		t.Fatalf("bigint -> %#v", got)
	}
	if got := normalizeCell([]byte{0x00, 0xff}, &warnings); got != "AP8=" {
		t.Fatalf("blob -> %#v, want AP8=", got)
	}
	loc := time.FixedZone("CST", 8*3600)
	if got := normalizeCell(time.Date(2026, 1, 2, 3, 4, 5, 0, loc), &warnings); got != "2026-01-01T19:04:05Z" {
		t.Fatalf("time -> %#v", got)
	}
	if len(warnings) < 4 {
		t.Fatalf("expected warnings for silent conversions, got %v", warnings)
	}
}

func TestDedupeColumnNames(t *testing.T) {
	got := dedupeColumnNames([]string{"a", "a", "a_2", "b", ""})
	want := []string{"a", "a_1", "a_2", "b", "column"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFidelityWarningsSerialized(t *testing.T) {
	out := queryOutput{Columns: []string{"ok"}, Rows: [][]any{{nil}}, SchemaVersion: "1", Warnings: []string{"non-finite float coerced to null"}}
	if !strings.Contains(mustJSON(out), `"warnings"`) {
		t.Fatalf("warnings missing in JSON")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
