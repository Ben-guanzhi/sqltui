package cmd

import (
	"strings"
	"testing"
	"time"
)

func TestParseTimeoutValue(t *testing.T) {
	d, err := parseTimeoutValue("5s", time.Second)
	if err != nil || d != 5*time.Second {
		t.Fatalf("5s => %v, %v", d, err)
	}
	d, err = parseTimeoutValue("3", time.Second)
	if err != nil || d != 3*time.Second {
		t.Fatalf("3 => %v, %v", d, err)
	}
	if _, err := parseTimeoutValue("bogus", time.Second); err == nil {
		t.Fatal("expected invalid timeout error")
	}
}

func TestRequireTTYRejectsNonTerminal(t *testing.T) {
	err := requireTTY("sqltui query --driver sqlite --sqlite x --sql \"SELECT 1\"")
	if err == nil {
		t.Fatal("expected NO_TTY under test pipe")
	}
	if !strings.Contains(err.Error(), "NO_TTY") || !strings.Contains(err.Error(), "query") {
		t.Fatalf("unexpected error: %v", err)
	}
}
