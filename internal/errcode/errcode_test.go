package errcode

import (
	"reflect"
	"sort"
	"testing"
)

func TestLookupKnown(t *testing.T) {
	info, ok := Lookup("SQL_REJECTED")
	if !ok {
		t.Fatal("SQL_REJECTED should be in registry")
	}
	if info.Exit != 2 {
		t.Errorf("SQL_REJECTED exit = %d, want 2", info.Exit)
	}
	if info.Hint == "" {
		t.Error("SQL_REJECTED hint should not be empty")
	}
	if info.Retryable {
		t.Error("SQL_REJECTED should not be retryable")
	}
}

func TestLookupUnknown(t *testing.T) {
	if _, ok := Lookup("DOES_NOT_EXIST"); ok {
		t.Fatal("unknown code should not be in registry")
	}
	if _, ok := Lookup(""); ok {
		t.Fatal("empty code should not be in registry")
	}
}

func TestOrderedCodesSortedByExitThenName(t *testing.T) {
	codes := OrderedCodes()
	if len(codes) != len(Registry) {
		t.Fatalf("OrderedCodes returned %d codes, want %d", len(codes), len(Registry))
	}
	// Check sorted by (exit, code).
	for i := 1; i < len(codes); i++ {
		a, b := Registry[codes[i-1]], Registry[codes[i]]
		if a.Exit > b.Exit || (a.Exit == b.Exit && codes[i-1] > codes[i]) {
			t.Errorf("codes not sorted at %d: %s(exit=%d) before %s(exit=%d)", i, codes[i-1], a.Exit, codes[i], b.Exit)
		}
	}
	// All codes from registry must appear exactly once.
	seen := map[string]bool{}
	for _, c := range codes {
		if seen[c] {
			t.Errorf("duplicate code: %s", c)
		}
		seen[c] = true
	}
	for c := range Registry {
		if !seen[c] {
			t.Errorf("missing code: %s", c)
		}
	}
}

func TestAllEntriesHaveHint(t *testing.T) {
	for code, info := range Registry {
		if info.Hint == "" {
			t.Errorf("%s: hint is empty", code)
		}
		if info.Exit < 1 || info.Exit > 4 {
			t.Errorf("%s: exit=%d out of range 1-4", code, info.Exit)
		}
	}
}

func TestExitCodesGrouping(t *testing.T) {
	byExit := map[int][]string{}
	for code, info := range Registry {
		byExit[info.Exit] = append(byExit[info.Exit], code)
	}
	// Expected grouping based on documented semantics.
	expected := map[int][]string{
		1: {"USAGE", "MISSING_ENV", "INSECURE_DSN", "PROTOCOL_MISMATCH", "NO_TTY", "CONFIG_CORRUPT"},
		2: {"SQL_REJECTED", "UNSTABLE_PAGINATION", "NONDETERMINISTIC_ORDER", "VOLATILE_FUNCTION", "COST_EXCEEDED"},
		3: {"DRIVER_MISSING", "PLUGIN_UNTRUSTED", "PLUGIN_API_MISMATCH", "PLUGIN_CRASH", "READONLY_SETUP_FAILED",
			"NO_PRIMARY_KEY", "CONNECT_REFUSED", "CONNECTION_LOST", "AUTH_FAILED", "UNKNOWN_TABLE", "QUERY_FAILED",
			"WRITE_FAILED", "TOO_MANY_COLUMNS", "CELL_TOO_LARGE", "INTERNAL_ERROR"},
		4: {"TIMEOUT"},
	}
	for exit, want := range expected {
		got := byExit[exit]
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("exit %d: got %v, want %v", exit, got, want)
		}
	}
}
