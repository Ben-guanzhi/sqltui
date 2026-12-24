package errcode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestErrorTableContainsAllCodes(t *testing.T) {
	table := ErrorTable()
	for _, code := range OrderedCodes() {
		if !strings.Contains(table, "| "+code+" |") {
			t.Errorf("ErrorTable missing code %s", code)
		}
	}
	if !strings.Contains(table, "| ERROR |") {
		t.Error("ErrorTable missing ERROR fallback row")
	}
	// The shared table header must be present.
	if !strings.Contains(table, "| 错误码 | 退出码 | 动作 |") {
		t.Error("ErrorTable missing markdown header")
	}
}

func TestErrorTableOrderMatchesOrderedCodes(t *testing.T) {
	table := ErrorTable()
	last := -1
	for _, code := range OrderedCodes() {
		idx := strings.Index(table, "| "+code+" |")
		if idx < 0 {
			t.Fatalf("missing code %s", code)
		}
		if idx < last {
			t.Errorf("code %s appeared out of order", code)
		}
		last = idx
	}
}

func TestErrorsDocContainsAllCodes(t *testing.T) {
	doc := ErrorsDoc()
	for _, code := range OrderedCodes() {
		if !strings.Contains(doc, "## "+code+"\n") {
			t.Errorf("ErrorsDoc missing section for %s", code)
		}
	}
	if !strings.Contains(doc, "## ERROR\n") {
		t.Error("ErrorsDoc missing ERROR fallback section")
	}
	if !strings.Contains(doc, "退出码约定") {
		t.Error("ErrorsDoc missing header")
	}
}

func TestApplyBlockReplacesMarkedRegion(t *testing.T) {
	md := "before\n" + BeginMarker + "\nold table\n" + EndMarker + "\nafter\n"
	got, err := ApplyBlock(md, "NEW TABLE\n")
	if err != nil {
		t.Fatalf("ApplyBlock: %v", err)
	}
	if !strings.Contains(got, "NEW TABLE") {
		t.Errorf("replacement table missing: %s", got)
	}
	if strings.Contains(got, "old table") {
		t.Errorf("old table not replaced: %s", got)
	}
	if !strings.HasPrefix(got, "before\n"+BeginMarker) {
		t.Errorf("prefix changed: %s", got)
	}
	if !strings.HasSuffix(got, EndMarker+"\nafter\n") {
		t.Errorf("suffix changed: %s", got)
	}
}

func TestApplyBlockMissingMarkers(t *testing.T) {
	if _, err := ApplyBlock("no markers here", "x"); err == nil {
		t.Fatal("expected error when markers absent")
	}
	// End marker before begin marker also errors.
	md := EndMarker + "\n" + BeginMarker
	if _, err := ApplyBlock(md, "x"); err == nil {
		t.Fatal("expected error when end marker precedes begin marker")
	}
}

func TestRenderedGeneratesAllFiles(t *testing.T) {
	root := t.TempDir()
	// Provide the canonical template.
	tmplPath := filepath.Join(root, filepath.FromSlash(TemplatePath))
	if err := os.MkdirAll(filepath.Dir(tmplPath), 0o755); err != nil {
		t.Fatal(err)
	}
	tmpl := BeginMarker + "\n" + EndMarker + "\n"
	if err := os.WriteFile(tmplPath, []byte(tmpl), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := rendered(root)
	if err != nil {
		t.Fatalf("rendered: %v", err)
	}
	for _, want := range []string{"docs/errors.md", "AGENTS.md", "SKILL.md"} {
		path := filepath.Join(root, filepath.FromSlash(want))
		content, ok := files[path]
		if !ok {
			t.Errorf("rendered missing %s", want)
			continue
		}
		if len(content) == 0 {
			t.Errorf("rendered %s is empty", want)
		}
	}
}

func TestRenderedMissingTemplateErrors(t *testing.T) {
	root := t.TempDir()
	if _, err := rendered(root); err == nil {
		t.Fatal("expected error when template missing")
	}
}

func TestStaleDetectsChanges(t *testing.T) {
	root := t.TempDir()
	files := map[string][]byte{
		filepath.Join(root, "a.txt"): []byte("same"),
		filepath.Join(root, "b.txt"): []byte("new"),
	}
	// Write a.txt matching, b.txt old.
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("same"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "b.txt"), []byte("old"), 0o644)
	stale := stalePaths(root, files)
	if len(stale) != 1 || stale[0] != "b.txt" {
		t.Fatalf("stalePaths = %v, want [b.txt]", stale)
	}
}

func TestStaleDetectsMissingFile(t *testing.T) {
	root := t.TempDir()
	files := map[string][]byte{
		filepath.Join(root, "missing.txt"): []byte("content"),
	}
	stale := stalePaths(root, files)
	if len(stale) != 1 || stale[0] != "missing.txt" {
		t.Fatalf("stalePaths = %v, want [missing.txt]", stale)
	}
}

func TestSyncWritesAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	tmplPath := filepath.Join(root, filepath.FromSlash(TemplatePath))
	if err := os.MkdirAll(filepath.Dir(tmplPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tmplPath, []byte(BeginMarker+"\n"+EndMarker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	written, err := Sync(root)
	if err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	if len(written) == 0 {
		t.Fatal("first Sync should report rewritten files")
	}
	// Second sync must be a no-op.
	written2, err := Sync(root)
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	if len(written2) != 0 {
		t.Fatalf("second Sync rewrote %v, want none", written2)
	}
}
