package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendRedactsAndCanDisable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.ndjson")
	t.Setenv("SQLTUI_HISTORY", "")
	if err := Append(path, Entry{Driver: "mysql", SQL: "SELECT 1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("history should be off by default")
	}
	t.Setenv("SQLTUI_HISTORY", "on")
	if err := Append(path, Entry{Driver: "mysql", SQL: "SELECT 'password=TopSecret' FROM t", RowCount: 1, OK: true}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "TopSecret") {
		t.Fatalf("history leaked secret: %s", raw)
	}
	if !strings.Contains(string(raw), `"driver":"mysql"`) {
		t.Fatalf("history missing entry: %s", raw)
	}
	t.Setenv("SQLTUI_HISTORY", "off")
	if err := Append(path, Entry{Driver: "mysql", SQL: "SELECT 1"}); err != nil {
		t.Fatal(err)
	}
	raw2, _ := os.ReadFile(path)
	if len(raw2) != len(raw) {
		t.Fatalf("disabled history still appended")
	}
}
