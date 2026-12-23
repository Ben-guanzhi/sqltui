package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePluginSourceRejectsTraversal(t *testing.T) {
	for _, bad := range []string{`..\..\evil.exe`, `../../evil.exe`, `..`, `foo/../bar`} {
		if _, err := resolvePluginSource(bad, "sqltui-plugin-mysql.exe"); err == nil {
			t.Errorf("expected traversal rejection for %q", bad)
		}
	}
	if _, err := resolvePluginSource(`..\..\sqltui-plugin-mysql.exe`, "sqltui-plugin-mysql.exe"); err == nil {
		t.Errorf("expected traversal rejection for named plugin too")
	}
}

func TestResolvePluginSourceWrongNameAndGoodDir(t *testing.T) {
	dir := t.TempDir()
	wrong := filepath.Join(dir, "evil.exe")
	if err := os.WriteFile(wrong, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvePluginSource(wrong, "sqltui-plugin-mysql.exe"); err == nil || !strings.Contains(err.Error(), "文件名") {
		t.Fatalf("expected filename rejection, got %v", err)
	}
	good := filepath.Join(dir, "sqltui-plugin-mysql.exe")
	if err := os.WriteFile(good, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := resolvePluginSource(dir, "sqltui-plugin-mysql.exe")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "sqltui-plugin-mysql.exe" {
		t.Fatalf("got %q", got)
	}
}
