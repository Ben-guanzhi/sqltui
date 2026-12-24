// Command gengolden regenerates the CLI golden snapshots in testdata/golden.
// It is the cross-platform replacement for scripts/gen_golden.ps1: build the
// binary first (`go build -o sqltui .` / `sqltui.exe` on Windows), then run
// `go run ./tools/gengolden`. Plugin discovery is pinned to an empty temp
// directory so availability never depends on plugins installed on the host.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
)

type goldenCase struct {
	file string
	args []string
}

// reGoldenVolatileTiming matches wall-clock timing fields, which vary per run.
// gengolden zeroes them so regenerated snapshots are byte-stable; TestGolden
// applies the same normalization before comparing.
var reGoldenVolatileTiming = regexp.MustCompile(`"(elapsed_ms|connect_ms|execute_ms|serialize_ms|total_ms)":\d+`)

func main() {
	root := flag.String("root", ".", "repository root")
	outDir := flag.String("out", "", "output directory (default <root>/testdata/golden)")
	flag.Parse()

	binName := "sqltui"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	rootAbs, err := filepath.Abs(*root)
	if err != nil {
		fail(err)
	}
	*root = rootAbs
	// On Windows exec.Command does not search the working directory for a
	// relative program name, so always invoke the binary by absolute path.
	bin := filepath.Join(rootAbs, binName)
	if _, err := os.Stat(bin); err != nil {
		fmt.Fprintf(os.Stderr, "gengolden: %s not found; build it first (go build -o %s .)\n", bin, binName)
		os.Exit(1)
	}
	out := *outDir
	if out == "" {
		out = filepath.Join(rootAbs, "testdata", "golden")
	} else if !filepath.IsAbs(out) {
		if abs, absErr := filepath.Abs(out); absErr == nil {
			out = abs
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail(err)
	}

	pluginDir, err := os.MkdirTemp("", "sqltui-golden-plugins-")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(pluginDir)
	// Pin plugin discovery and history so snapshots do not depend on the host.
	env := append(os.Environ(), "SQLTUI_PLUGIN_DIR="+pluginDir, "SQLTUI_HISTORY=off")

	db := filepath.Join(pluginDir, "golden.db")
	if err := os.WriteFile(db, nil, 0o600); err != nil {
		fail(err)
	}

	cases := []goldenCase{
		{"help_root.txt", []string{"--help"}},
		{"help_query.txt", []string{"query", "--help"}},
		{"help_schema.txt", []string{"schema", "--help"}},
		{"help_engines.txt", []string{"engines", "--help"}},
		{"help_doctor.txt", []string{"doctor", "--help"}},
		{"help_probe.txt", []string{"probe", "--help"}},
		{"help_version.txt", []string{"version", "--help"}},
		{"help_config.txt", []string{"config", "--help"}},
		{"engines.json", []string{"engines"}},
		{"engines_table.txt", []string{"engines", "--format", "table"}},
		{"query_sample.json", []string{"query", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT 1 AS ok"}},
		{"schema_sample.json", []string{"schema", "--driver", "sqlite", "--sqlite", db}},
		{"probe_sample.json", []string{"probe", "--format", "json"}},
		{"probe.json", []string{"probe", "--format", "json"}},
		{"doctor.json", []string{"doctor", "--format", "json"}},
		{"version.json", []string{"version", "--format", "json"}},
		{"version_sample.json", []string{"version", "--format", "json"}},
		{"help_dialects.txt", []string{"dialects", "--help"}},
		{"help_lint.txt", []string{"lint", "--help"}},
		{"help_session.txt", []string{"session", "--help"}},
		{"help_explain.txt", []string{"explain", "--help"}},
		{"help_capabilities.txt", []string{"capabilities", "--help"}},
		{"capabilities.json", []string{"capabilities", "--format", "json"}},
		{"dialects.json", []string{"dialects", "--format", "json"}},
		{"lint_portable.json", []string{"lint", "--sql", "SELECT \"id\" FROM t", "--target", "all"}},
		{"lint_issues.json", []string{"lint", "--sql", "SELECT `id` FROM t LIMIT 10", "--target", "all"}},
	}
	for _, c := range cases {
		cmd := exec.Command(bin, c.args...)
		cmd.Dir = *root
		cmd.Env = env
		combined, err := cmd.CombinedOutput()
		if err != nil {
			fail(fmt.Errorf("%s: %v\n%s", c.file, err, combined))
		}
		data := combined
		if filepath.Ext(c.file) == ".json" {
			// Wall-clock timing is environment-dependent; zero it so repeated
			// regenerations produce identical bytes.
			data = reGoldenVolatileTiming.ReplaceAll(data, []byte(`"$1":0`))
		}
		if err := writeBOM(filepath.Join(out, c.file), data); err != nil {
			fail(err)
		}
	}

	// error_sample.json is the stderr JSON of a --format json failure.
	cmd := exec.Command(bin, "query", "--driver", "mysql", "--sql", "SELECT 1", "--format", "json")
	cmd.Dir = *root
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()
	if err := writeBOM(filepath.Join(out, "error_sample.json"), stderr.Bytes()); err != nil {
		fail(err)
	}
	fmt.Println("golden generated in", out)
}

// writeBOM keeps the UTF-8 BOM the existing snapshots carry so regenerating
// with `task golden` produces minimal diffs.
func writeBOM(path string, data []byte) error {
	out := append([]byte{0xEF, 0xBB, 0xBF}, data...)
	return os.WriteFile(path, out, 0o644)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gengolden:", err)
	os.Exit(1)
}
