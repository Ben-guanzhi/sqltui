package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/db/sqlitebe"
)

func v7DB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v7.db")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	be, err := sqlitebe.Connect(sqlitebe.Config{FilePath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer be.Close()
	for _, s := range []string{
		`CREATE TABLE customers(id INTEGER PRIMARY KEY, email TEXT, phone TEXT)`,
		`INSERT INTO customers VALUES(1,'canary.pii.abc123@example.com','13912345678')`,
		`CREATE TABLE big(id INTEGER PRIMARY KEY, v TEXT)`,
		`WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x < 20000) INSERT INTO big SELECT x, 'v' FROM seq`,
	} {
		if _, err := be.Run(s); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	return path
}

func TestPIICanary(t *testing.T) {
	bin := v6TestBinary(t)
	db := v7DB(t)
	mail, phone := "canary.pii.abc123@example.com", "13912345678"
	// Default: warn only, data unchanged.
	cmd := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT * FROM customers")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), mail) || !strings.Contains(string(out), "PII_SUSPECTED") {
		t.Fatalf("default mode must keep data and warn: %s", out)
	}
	// Redact pii: values masked, warning remains, no raw leak.
	for _, format := range []string{"json", "csv", "table"} {
		cmd := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--format", format, "--redact", "pii", "--sql", "SELECT * FROM customers")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), mail) || strings.Contains(string(out), phone) {
			t.Fatalf("format %s leaked PII: %s", format, out)
		}
		if !strings.Contains(string(out), "PII") && format == "json" {
			t.Fatalf("format %s missing PII warning: %s", format, out)
		}
	}
}

func TestCostGuardAndExplain(t *testing.T) {
	bin := v6TestBinary(t)
	db := v7DB(t)
	cmd := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT * FROM big")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "COST_EXCEEDED") {
		t.Fatalf("full scan not blocked: err=%v out=%s", err, out)
	}
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 2 {
		t.Fatalf("expected exit 2, got %v", err)
	}
	allowed := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--allow-expensive", "--sql", "SELECT * FROM big")
	var stderr strings.Builder
	allowed.Stderr = &stderr
	if err := allowed.Run(); err != nil {
		t.Fatalf("allow-expensive failed: %v stderr=%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "EXPENSIVE_QUERY_ALLOWED") {
		t.Fatalf("missing allow warning: %s", stderr.String())
	}
	exp := exec.Command(bin, "explain", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT * FROM big")
	eout, err := exp.Output()
	if err != nil {
		t.Fatal(err)
	}
	var j struct {
		Estimated bool     `json:"estimated"`
		Warnings  []string `json:"warnings"`
		Plan      []string `json:"plan"`
	}
	if err := json.Unmarshal(eout, &j); err != nil {
		t.Fatal(err)
	}
	if j.Estimated || len(j.Plan) == 0 || len(j.Warnings) == 0 {
		t.Fatalf("sqlite explain must be honest and non-empty: %+v", j)
	}
}

func TestSingleExecutionPath(t *testing.T) {
	root := repoRootForSchema(t)
	files := []string{
		"cmd/query.go", "cmd/session.go", "internal/ui/popup/queryexec.go",
	}
	for _, rel := range files {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		if strings.Contains(src, "be.Run(sqlText)") {
			t.Errorf("%s still has direct be.Run(sqlText) bypass", rel)
		}
		if !strings.Contains(src, "guard.ExecuteGuarded") && !strings.Contains(src, "guard.ValidateReadOnly") {
			t.Errorf("%s does not reference guard package", rel)
		}
	}
}

func TestCLIConsistencyAndHelpQuality(t *testing.T) {
	bin := v6TestBinary(t)
	checks := map[string][]string{
		"query":   {"--driver", "--engine", "--format", "--dsn", "v1.0", "Examples"},
		"schema":  {"--driver", "--engine", "--dsn", "v1.0"},
		"explain": {"--driver", "--engine", "--sql"},
		"session": {"--driver", "--engine", "--format", "--dsn", "v1.0"},
	}
	for sub, wants := range checks {
		out, err := exec.Command(bin, sub, "--help").CombinedOutput()
		if err != nil {
			t.Fatalf("%s --help: %v", sub, err)
		}
		for _, w := range wants {
			if !strings.Contains(string(out), w) {
				t.Errorf("%s --help missing %q", sub, w)
			}
		}
	}
}
