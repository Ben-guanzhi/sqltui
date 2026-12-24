package core

import (
	"reflect"
	"testing"
	"time"

	"github.com/Ben-guanzhi/dbcore"
)

func TestParsePort(t *testing.T) {
	tests := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"   ", 0},
		{"abc", 0},
		{"-1", 0},
		{"65536", 0},
		{"0", 0},
		{"80", 80},
		{"3306", 3306},
		{" 5432 ", 5432},
		{"65535", 65535},
	}
	for _, tt := range tests {
		if got := ParsePort(tt.in); got != tt.want {
			t.Errorf("ParsePort(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestNativeValueAllKinds(t *testing.T) {
	if got := NativeValue(dbcore.Value{Kind: dbcore.ValNull}); got != nil {
		t.Errorf("Null: got %v, want nil", got)
	}
	if got := NativeValue(dbcore.Value{Kind: dbcore.ValInt, I: 42}); got != int64(42) {
		t.Errorf("Int: got %v, want int64(42)", got)
	}
	if got := NativeValue(dbcore.Value{Kind: dbcore.ValFloat, F: 1.5}); got != 1.5 {
		t.Errorf("Float: got %v, want 1.5", got)
	}
	if got := NativeValue(dbcore.Value{Kind: dbcore.ValText, S: "hi"}); got != "hi" {
		t.Errorf("Text: got %v, want hi", got)
	}
	if got := NativeValue(dbcore.Value{Kind: dbcore.ValBlob, B: []byte{1, 2}}); !reflect.DeepEqual(got, []byte{1, 2}) {
		t.Errorf("Blob: got %v, want []byte{1,2}", got)
	}
	if got := NativeValue(dbcore.Value{Kind: dbcore.ValBool, Bool: true}); got != true {
		t.Errorf("Bool: got %v, want true", got)
	}
	if got := NativeValue(dbcore.Value{Kind: dbcore.ValTime, T: time.Unix(0, 0)}); got != time.Unix(0, 0) {
		t.Errorf("Time: got %v, want epoch", got)
	}
}

func TestQuoteIdent(t *testing.T) {
	if got := QuoteIdent("mysql", "orders"); got != "`orders`" {
		t.Errorf("mysql QuoteIdent orders = %q, want `orders`", got)
	}
	if got := QuoteIdent("postgres", "orders"); got != `"orders"` {
		t.Errorf("postgres QuoteIdent orders = %q, want \"orders\"", got)
	}
	// Empty name is returned verbatim (dialect rejects it).
	if got := QuoteIdent("mysql", ""); got != "" {
		t.Errorf("empty ident = %q", got)
	}
	// Control characters cannot be quoted and pass through.
	if got := QuoteIdent("mysql", "foo\x00bar"); got != "foo\x00bar" {
		t.Errorf("control-char ident = %q", got)
	}
}

func TestCursorValuesTextDoesNotBindNumeric(t *testing.T) {
	out := cursorValues("VARCHAR(255)", []string{"123", "45.6", "abc"})
	if len(out) != 3 {
		t.Fatalf("cursorValues len = %d, want 3", len(out))
	}
	for i, v := range out {
		if v.Kind != dbcore.ValText {
			t.Errorf("index %d: kind = %v, want ValText", i, v.Kind)
		}
	}
	out = cursorValues("INT", []string{"123", "-5", "abc"})
	for i, v := range out {
		if i < 2 {
			if v.Kind != dbcore.ValInt {
				t.Errorf("index %d: kind = %v, want ValInt", i, v.Kind)
			}
		}
		if i == 2 {
			if v.Kind != dbcore.ValText {
				t.Errorf("index %d: kind = %v, want ValText", i, v.Kind)
			}
		}
	}
	out = cursorValues("REAL", []string{"1.5", "bad"})
	if out[0].Kind != dbcore.ValFloat || out[1].Kind != dbcore.ValText {
		t.Errorf("float cursor values wrong: %+v", out)
	}
}
