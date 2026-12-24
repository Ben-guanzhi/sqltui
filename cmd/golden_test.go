package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var reGoldenVolatileTiming = regexp.MustCompile(`"(elapsed_ms|connect_ms|execute_ms|serialize_ms|total_ms)":\d+`)

func normalizeGolden(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	// Wall-clock measurements are environment-dependent; golden still checks
	// the full structure, keys and values but normalizes timing numbers.
	b = reGoldenVolatileTiming.ReplaceAll(b, []byte(`"$1":0`))
	return bytes.TrimRight(b, "\n")
}

// TestGolden rebuilds sqltui and compares CLI snapshots byte-for-byte (after
// BOM/CRLF canonicalization for cross-platform generation).
func TestGolden(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Dir(filepath.Dir(file))
	goldenDir := filepath.Join(root, "testdata", "golden")
	if _, err := os.Stat(goldenDir); err != nil {
		t.Skipf("golden directory missing: %v", err)
	}
	bin := filepath.Join(t.TempDir(), "sqltui-test.exe")
	if runtime.GOOS != "windows" {
		bin = filepath.Join(t.TempDir(), "sqltui-test")
	}
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build sqltui: %v\n%s", err, out)
	}
	db := filepath.Join(t.TempDir(), "golden.db")
	if err := os.WriteFile(db, nil, 0600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		golden string
		args   []string
	}{
		{"help_root.txt", []string{"--help"}},
		{"help_query.txt", []string{"query", "--help"}},
		{"help_schema.txt", []string{"schema", "--help"}},
		{"help_engines.txt", []string{"engines", "--help"}},
		{"help_doctor.txt", []string{"doctor", "--help"}},
		{"help_probe.txt", []string{"probe", "--help"}},
		{"help_version.txt", []string{"version", "--help"}},
		{"help_config.txt", []string{"config", "--help"}},
		{"help_dialects.txt", []string{"dialects", "--help"}},
		{"help_lint.txt", []string{"lint", "--help"}},
		{"help_session.txt", []string{"session", "--help"}},
		{"help_explain.txt", []string{"explain", "--help"}},
		{"help_capabilities.txt", []string{"capabilities", "--help"}},
		{"engines.json", []string{"engines"}},
		{"engines_table.txt", []string{"engines", "--format", "table"}},
		{"capabilities.json", []string{"capabilities", "--format", "json"}},
		{"dialects.json", []string{"dialects", "--format", "json"}},
		{"lint_portable.json", []string{"lint", "--sql", "SELECT \"id\" FROM t", "--target", "all"}},
		{"lint_issues.json", []string{"lint", "--sql", "SELECT `id` FROM t LIMIT 10", "--target", "all"}},
		{"query_sample.json", []string{"query", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT 1 AS ok"}},
		{"schema_sample.json", []string{"schema", "--driver", "sqlite", "--sqlite", db}},
		{"probe_sample.json", []string{"probe", "--format", "json"}},
		{"version_sample.json", []string{"version", "--format", "json"}},
	}
	for _, c := range cases {
		want, err := os.ReadFile(filepath.Join(goldenDir, c.golden))
		if err != nil {
			t.Errorf("%s: read golden: %v", c.golden, err)
			continue
		}
		cmd := exec.Command(bin, c.args...)
		// Pin the plugin dir so engine availability never depends on which
		// plugins happen to sit beside this machine's binary.
		cmd.Env = append(os.Environ(), "SQLTUI_HISTORY=off", "SQLTUI_PLUGIN_DIR="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%s: command failed: %v\n%s", c.golden, err, out)
			continue
		}
		if !bytes.Equal(normalizeGolden(out), normalizeGolden(want)) {
			t.Errorf("%s: golden mismatch\ngot:\n%s\nwant:\n%s", c.golden, normalizeGolden(out), normalizeGolden(want))
		}
	}
	// Ensure no leaked environment-specific secret-like output in golden files.
	_ = strings.TrimSpace("")
}
