package guard

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
)

// fakeBackend implements db.Backend for guard tests. It records statements
// passed to Run/RunContext and returns a fixed result.
type fakeBackend struct {
	runCalls    []string
	runCtxCalls []struct {
		ctx  context.Context
		stmt string
	}
	err    error
	result db.Result
}

func (f *fakeBackend) Kind() string  { return "sqlite" }
func (f *fakeBackend) Title() string { return "test" }
func (f *fakeBackend) Run(stmt string) (db.Result, error) {
	f.runCalls = append(f.runCalls, stmt)
	return f.result, f.err
}
func (f *fakeBackend) RunContext(ctx context.Context, stmt string) (db.Result, error) {
	f.runCtxCalls = append(f.runCtxCalls, struct {
		ctx  context.Context
		stmt string
	}{ctx, stmt})
	return f.result, f.err
}
func (f *fakeBackend) Namespaces() ([]string, error)                       { return nil, nil }
func (f *fakeBackend) Tables(string) ([]string, error)                     { return nil, nil }
func (f *fakeBackend) FetchTable(string, string, int) (*data.Frame, error) { return nil, nil }
func (f *fakeBackend) PrimaryKeys(string, string) ([]string, error)        { return nil, nil }
func (f *fakeBackend) ColumnsMeta(string, string) ([]db.ColumnMeta, error) { return nil, nil }
func (f *fakeBackend) ColumnIndexTypes(string, string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (f *fakeBackend) Close() error { return nil }

func TestValidateReadOnlyUnknownDialect(t *testing.T) {
	// Unknown dialects pass through unchanged (plugin/test backends).
	if err := ValidateReadOnly("plugin", "DELETE FROM t"); err != nil {
		t.Fatalf("unknown dialect should pass through: %v", err)
	}
	if err := ValidateReadOnly("", "SELECT 1"); err != nil {
		t.Fatalf("empty dialect should pass through: %v", err)
	}
}

func TestValidateReadOnlyAllowed(t *testing.T) {
	for _, dialect := range []string{"mysql", "postgres", "sqlite", "sqlserver", "oracle"} {
		for _, sql := range []string{
			"SELECT 1",
			"SELECT id, name FROM users WHERE id = 1",
			"WITH cte AS (SELECT 1 AS x) SELECT * FROM cte",
			"EXPLAIN SELECT * FROM users",
			"SHOW TABLES",
			"DESCRIBE users",
		} {
			if err := ValidateReadOnly(dialect, sql); err != nil {
				t.Fatalf("%s: %q should be allowed: %v", dialect, sql, err)
			}
		}
	}
}

func TestValidateReadOnlyRejected(t *testing.T) {
	for _, dialect := range []string{"mysql", "postgres", "sqlite", "sqlserver", "oracle"} {
		for _, sql := range []string{
			"DELETE FROM users",
			"UPDATE users SET name = 'x'",
			"INSERT INTO users VALUES (1)",
			"DROP TABLE users",
			"CREATE TABLE t (id int)",
			"ALTER TABLE t ADD COLUMN x int",
			"TRUNCATE TABLE users",
		} {
			if err := ValidateReadOnly(dialect, sql); err == nil {
				t.Fatalf("%s: %q should be rejected", dialect, sql)
			}
		}
	}
}

func TestExecuteGuardedNilBackend(t *testing.T) {
	_, err := ExecuteGuarded(context.Background(), nil, "sqlite", "SELECT 1")
	if err == nil {
		t.Fatal("nil backend should return error")
	}
	if !strings.Contains(err.Error(), "no database backend") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestExecuteGuardedRejectsWrite(t *testing.T) {
	be := &fakeBackend{}
	_, err := ExecuteGuarded(context.Background(), be, "sqlite", "DELETE FROM users")
	if err == nil {
		t.Fatal("write SQL should be rejected by ExecuteGuarded")
	}
	if len(be.runCalls) != 0 || len(be.runCtxCalls) != 0 {
		t.Fatal("write SQL should not reach backend")
	}
}

func TestExecuteGuardedExecutesRead(t *testing.T) {
	be := &fakeBackend{result: db.Result{Frame: &data.Frame{Columns: []data.Column{data.NewColumn("ok", data.TypeInt, []any{int64(1)})}}}}
	res, err := ExecuteGuarded(context.Background(), be, "sqlite", "SELECT 1 AS ok")
	if err != nil {
		t.Fatalf("read SQL should execute: %v", err)
	}
	if res.Frame.Columns[0].Name != "ok" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(be.runCalls) == 0 && len(be.runCtxCalls) == 0 {
		t.Fatal("backend Run should have been called")
	}
}

func TestExecuteGuardedContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	be := &fakeBackend{}
	_, err := ExecuteGuarded(ctx, be, "sqlite", "SELECT 1")
	if err == nil {
		t.Fatal("canceled context should return error")
	}
}

func TestRedactRowsModeOff(t *testing.T) {
	cols := []string{"email", "name"}
	rows := [][]any{{"alice@example.com", "Alice"}}
	warnings, out := RedactRows(cols, rows, "off")
	if len(warnings) != 0 {
		t.Fatalf("off mode should have no warnings: %v", warnings)
	}
	if out[0][0] != "alice@example.com" {
		t.Fatalf("off mode should not modify data: %v", out)
	}
}

func TestRedactRowsDefaultMode(t *testing.T) {
	cols := []string{"email", "name"}
	rows := [][]any{{"alice@example.com", "Alice"}}
	warnings, out := RedactRows(cols, rows, "")
	if len(warnings) == 0 {
		t.Fatal("default mode should warn about PII column")
	}
	if !strings.Contains(warnings[0], "PII_SUSPECTED: email") {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	// Data unchanged in default mode.
	if out[0][0] != "alice@example.com" {
		t.Fatalf("default mode should not modify data: %v", out[0][0])
	}
}

func TestRedactRowsPIIMode(t *testing.T) {
	cols := []string{"email", "name"}
	rows := [][]any{{"alice@example.com", "Alice"}}
	warnings, out := RedactRows(cols, rows, "pii")
	if len(warnings) == 0 {
		t.Fatal("pii mode should warn about PII column")
	}
	if !strings.Contains(warnings[0], "PII_SUSPECTED: email") {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if out[0][0] == "alice@example.com" {
		t.Fatal("pii mode should mask email value")
	}
	if !strings.HasPrefix(out[0][0].(string), "a***@") {
		t.Fatalf("unexpected masked email: %v", out[0][0])
	}
}

func TestRedactRowsValueShapeDetection(t *testing.T) {
	// Column name doesn't match PII, but value shape does.
	cols := []string{"col1", "note"}
	rows := [][]any{{"1", "alice@example.com"}}
	_, out := RedactRows(cols, rows, "pii")
	if out[0][1] == "alice@example.com" {
		t.Fatal("value-shape PII detection should mask email in non-PII column")
	}
}

func TestRedactRowsNonStringValues(t *testing.T) {
	cols := []string{"email", "age"}
	rows := [][]any{{"alice@example.com", int64(30)}, {"bob@example.com", nil}}
	warnings, out := RedactRows(cols, rows, "pii")
	if len(warnings) == 0 {
		t.Fatal("should warn about PII column email")
	}
	// Non-string values pass through unchanged.
	if out[1][1] != nil {
		t.Fatalf("nil should pass through: %v", out[1][1])
	}
	if out[0][1] != int64(30) {
		t.Fatalf("int64 should pass through: %v", out[0][1])
	}
}

func TestMaskPII(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"alice@example.com", "a***@example.com"},
		{"a@b.c", "a***c"},
		{"13812345678", "138****5678"},
		{"110123456789012345", "110***********2345"},
		{"secret-token-abc", "s**************c"},
		{"ab", "***"},
		{"a", "***"},
		{"", "***"},
	}
	for _, tt := range tests {
		got := maskPII(tt.in)
		if got != tt.want {
			t.Errorf("maskPII(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestPolicyModeAbsent(t *testing.T) {
	t.Setenv("SQLTUI_REDACT_CONFIG", "")
	// Point to a nonexistent config path.
	t.Setenv("SQLTUI_REDACT_CONFIG", filepath.Join(t.TempDir(), "nonexistent.yaml"))
	if got := PolicyMode(); got != "" {
		t.Fatalf("absent config should return empty mode: %q", got)
	}
}

func TestPolicyModePII(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "redact.yaml")
	if err := os.WriteFile(path, []byte("mode: pii\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SQLTUI_REDACT_CONFIG", path)
	if got := PolicyMode(); got != "pii" {
		t.Fatalf("expected pii mode: %q", got)
	}
}

func TestPolicyModeOff(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "redact.yaml")
	if err := os.WriteFile(path, []byte("mode: off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SQLTUI_REDACT_CONFIG", path)
	if got := PolicyMode(); got != "off" {
		t.Fatalf("expected off mode: %q", got)
	}
}

func TestPolicyModeInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "redact.yaml")
	if err := os.WriteFile(path, []byte("mode: invalid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SQLTUI_REDACT_CONFIG", path)
	if got := PolicyMode(); got != "" {
		t.Fatalf("invalid mode should return empty: %q", got)
	}
}

// Ensure compile-time interface satisfaction.
var _ db.Backend = (*fakeBackend)(nil)
