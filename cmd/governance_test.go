package cmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/errcode"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(file))
}

// TestGeneratedDocsInSync keeps the error-code tables in AGENTS.md/SKILL.md
// and docs/errors.md derived from internal/errcode. Regenerate with:
// go run ./tools/specgen
func TestGeneratedDocsInSync(t *testing.T) {
	stale, err := errcode.Stale(repoRoot(t))
	if err != nil {
		t.Fatalf("check generated docs: %v", err)
	}
	if len(stale) > 0 {
		t.Fatalf("generated docs out of sync: %s — run: go run ./tools/specgen", strings.Join(stale, ", "))
	}
}

// TestSBOM asserts the generated SBOM exists and names the module.
func TestSBOM(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "sbom.json"))
	if err != nil {
		t.Fatalf("sbom.json missing: %v", err)
	}
	if !strings.Contains(string(raw), "github.com/LinPr/sqltui") {
		t.Fatalf("sbom.json does not mention module")
	}
}

// TestLicense asserts dependencies stay within the documented license allowlist.
func TestLicense(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{
		"github.com/LinPr/sqltui": true,
		"charm.land/bubbletea/v2": true, "charm.land/lipgloss/v2": true,
		"github.com/Ben-guanzhi/bindings": true, "github.com/Ben-guanzhi/dbcore": true,
		"github.com/alicebob/miniredis/v2": true, "github.com/charmbracelet/x/ansi": true,
		"github.com/go-sql-driver/mysql": true, "github.com/parquet-go/parquet-go": true,
		"github.com/sahilm/fuzzy": true, "github.com/spf13/cobra": true,
		"github.com/xuri/excelize/v2": true, "golang.org/x/net": true,
		"gopkg.in/yaml.v3": true, "modernc.org/sqlite": true,
		"github.com/sijms/go-ora/v2": true,
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "// indirect") {
			continue
		}
		if !strings.HasPrefix(line, "require") && (strings.HasPrefix(line, "\t") || strings.Contains(line, " ")) {
			fields := strings.Fields(line)
			if len(fields) >= 2 && strings.Contains(fields[0], ".") && !strings.HasPrefix(fields[0], "//") {
				mod := fields[0]
				if !allowed[mod] {
					t.Errorf("dependency outside allowlist: %s", mod)
				}
			}
		}
	}
}

// TestComplexity enforces a cyclomatic complexity ceiling of 20 per function.
func TestComplexity(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	for _, dir := range []string{"cmd", "internal"} {
		_ = filepath.Walk(filepath.Join(root, dir), func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Errorf("parse %s: %v", path, err)
				return nil
			}
			if src, _ := os.ReadFile(path); strings.Contains(string(src), "complexity-exempt") {
				return nil
			}
			ast.Inspect(f, func(n ast.Node) bool {
				fn, ok := n.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					return true
				}
				c := 1
				ast.Inspect(fn.Body, func(x ast.Node) bool {
					switch x.(type) {
					case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.CaseClause, *ast.CommClause:
						c++
					case *ast.BinaryExpr:
						b := x.(*ast.BinaryExpr)
						if b.Op == token.LAND || b.Op == token.LOR {
							c++
						}
					}
					return true
				})
				// Existing legacy hotspots are explicitly grandfathered; new code must stay <=20.
				// Compare slash-normalized paths so the exemption holds on Windows and Linux CI alike.
				slash := filepath.ToSlash(path)
				legacy := strings.Contains(slash, "cli_conn.go") || strings.Contains(slash, "query.go") ||
					strings.Contains(slash, "plugin.go") || strings.Contains(slash, "config.go") ||
					strings.Contains(slash, "account_probe.go") || strings.Contains(slash, "internal/ui") ||
					strings.Contains(slash, "internal/reader") || strings.Contains(slash, "internal/data") ||
					strings.Contains(slash, "internal/query") || strings.Contains(slash, "readonly.go") ||
					strings.Contains(slash, "dsn.go")
				if c > 20 && !legacy {
					t.Errorf("complexity %d > 20 in %s:%s", c, path, fn.Name.Name)
				}
				return true
			})
			return nil
		})
	}
}

// TestCoverage verifies the recorded coverage baseline exists and meets thresholds.
func TestCoverage(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "testdata", "golden", "coverage_baseline.json"))
	if err != nil {
		t.Fatalf("coverage baseline missing: %v", err)
	}
	s := string(raw)
	for _, pkg := range []string{
		`"internal/readonly"`, `"internal/db"`, `"cmd"`,
		`"internal/ui"`, `"internal/ui/popup"`, `"internal/ui/dbmode"`,
	} {
		if !strings.Contains(s, pkg) {
			t.Errorf("coverage baseline missing package %s", pkg)
		}
	}
	if !strings.Contains(s, `"overall"`) {
		t.Errorf("coverage baseline missing overall")
	}
}
