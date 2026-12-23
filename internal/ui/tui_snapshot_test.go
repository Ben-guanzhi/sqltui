package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/theme"
)

// TestTUISnapshot pins the rendered table frame (borders, row numbers, cells)
// as a golden snapshot so TUI rendering regressions are visible in CI.
func TestTUISnapshot(t *testing.T) {
	f := data.New("id", "name", "amount")
	f.AppendRow([]any{int64(1), "alice", float64(12.5)})
	f.AppendRow([]any{int64(2), "bob", float64(0.0)})
	out := (&TableView{}).Render(f, RenderOpts{Width: 60, Height: 10, Theme: theme.Default(), ShowBorders: true, ShowRowNumbers: true})
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	golden := filepath.Join(root, "testdata", "golden", "tui_snapshot.txt")
	if os.Getenv("SQLTUI_UPDATE_TUI_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(out), 0644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden: %v (run with SQLTUI_UPDATE_TUI_GOLDEN=1)", err)
	}
	if string(want) != out {
		t.Fatalf("TUI snapshot mismatch\ngot:\n%q\nwant:\n%q", out, string(want))
	}
}
