package config

import (
	"os"
	"strings"
	"testing"
)

func TestTemplateYAMLHasNoPasswordField(t *testing.T) {
	data, err := TemplateYAML()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(data)), "password") {
		t.Fatalf("template contains password field:\n%s", data)
	}
}

func TestWriteTemplateDoesNotOverwriteWithoutForce(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/config.yaml"
	if err := os.WriteFile(path, []byte("keep: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteTemplate(path, false); err == nil {
		t.Fatal("expected error without --force")
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "keep: true") {
		t.Fatalf("file overwritten without force: %q", raw)
	}
	if err := WriteTemplate(path, true); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(strings.ToLower(string(raw)), "password") {
		t.Fatalf("forced template contains password field")
	}
}

func TestPlaintextPasswordEnginesReportsNamesOnly(t *testing.T) {
	useTempConfig(t)
	if err := os.WriteFile(ConfigFile, []byte("mysql:\n  userName: root\n  password: TopSecret123\n  host: 127.0.0.1\n  port: '3306'\n  dbName: test_db\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got := PlaintextPasswordEngines()
	if len(got) != 1 || got[0] != "mysql" {
		t.Fatalf("got %v, want [mysql]", got)
	}
	for _, name := range got {
		if strings.Contains(name, "TopSecret123") {
			t.Fatalf("value leaked: %v", got)
		}
	}
}
