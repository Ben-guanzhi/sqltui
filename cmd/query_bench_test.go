package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/db/sqlitebe"
)

// benchFixture builds a real SQLite database and returns a read-only CLI
// backend connected to it. The fixture is shared by benchmarks and the RSS
// ceiling test so both measure the same query path as `sqltui query`.
type benchFixture struct {
	be       db.Backend
	closeFn  func()
	rows100k int
}

func newBenchFixture(tb testing.TB) *benchFixture {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "bench.db")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		tb.Fatal(err)
	}
	setup, err := sqlitebe.Connect(sqlitebe.Config{FilePath: path})
	if err != nil {
		tb.Fatalf("setup connect: %v", err)
	}
	stmts := []string{
		`CREATE TABLE bench_empty (id INTEGER, name TEXT, amount REAL)`,
		`CREATE TABLE bench_10 (id INTEGER, name TEXT, amount REAL)`,
		`WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x < 10)
		 INSERT INTO bench_10 SELECT x, 'row-' || x, x * 1.5 FROM seq`,
		`CREATE TABLE bench_100k (id INTEGER, name TEXT, amount REAL)`,
		`WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x < 100000)
		 INSERT INTO bench_100k SELECT x, 'row-' || x, x * 1.5 FROM seq`,
	}
	// Wide table: 200 columns x 20 rows.
	cols := make([]string, 200)
	vals := make([]string, 200)
	for i := range cols {
		cols[i] = fmt.Sprintf("c%d INTEGER", i)
		vals[i] = "x"
	}
	stmts = append(stmts,
		"CREATE TABLE bench_wide ("+strings.Join(cols, ", ")+")",
		"WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x < 20) INSERT INTO bench_wide SELECT "+strings.Join(vals, ", ")+" FROM seq",
	)
	for _, s := range stmts {
		if _, err := setup.Run(s); err != nil {
			_ = setup.Close()
			tb.Fatalf("setup %q: %v", s[:minInt(len(s), 60)], err)
		}
	}
	if err := setup.Close(); err != nil {
		tb.Fatal(err)
	}
	be, _, closeFn, err := (cliConnection{engine: "sqlite", sqlite: path}).connect()
	if err != nil {
		tb.Fatalf("read connect: %v", err)
	}
	return &benchFixture{be: be, closeFn: closeFn, rows100k: 100000}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// benchQueryOutput mirrors the CLI's JSON result shaping (dedupe/normalize +
// max-rows truncation) so the benchmark includes the agent-facing payload.
func benchQueryOutput(frame *data.Frame, maxRows int) (queryOutput, error) {
	available := frame.NumRows()
	show := available
	if show > maxRows {
		show = maxRows
	}
	out := queryOutput{
		Columns:       dedupeColumnNames(frame.ColumnNames()),
		Rows:          make([][]any, 0, show),
		RowCount:      show,
		Truncated:     available > maxRows,
		SchemaVersion: "1",
	}
	warnings := []string{}
	for r := 0; r < show; r++ {
		row := make([]any, frame.NumCols())
		for c := 0; c < frame.NumCols(); c++ {
			row[c] = normalizeCell(frame.Cell(r, c), &warnings)
		}
		out.Rows = append(out.Rows, row)
	}
	if len(warnings) > 0 {
		out.Warnings = warnings
	}
	return out, nil
}

func runBenchQuery(be db.Backend, sql string, maxRows int) (queryOutput, error) {
	res, err := be.Run(sql)
	if err != nil {
		return queryOutput{}, err
	}
	if res.Frame == nil {
		return queryOutput{}, fmt.Errorf("no frame")
	}
	out, err := benchQueryOutput(res.Frame, maxRows)
	if err != nil {
		return out, err
	}
	_, err = json.Marshal(out)
	return out, err
}

func benchmarkQuery(b *testing.B, sqlText string, maxRows, wantRows, wantCols int) {
	b.Helper()
	fx := newBenchFixture(b)
	defer fx.closeFn()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := runBenchQuery(fx.be, sqlText, maxRows)
		if err != nil {
			b.Fatal(err)
		}
		if out.RowCount != wantRows || len(out.Columns) != wantCols {
			b.Fatalf("shape = rows:%d cols:%d, want %d/%d", out.RowCount, len(out.Columns), wantRows, wantCols)
		}
	}
}

func BenchmarkQueryEmpty(b *testing.B) {
	benchmarkQuery(b, "SELECT * FROM bench_empty", 1000, 0, 3)
}

func BenchmarkQuery10Rows(b *testing.B) {
	benchmarkQuery(b, "SELECT * FROM bench_10", 1000, 10, 3)
}

func BenchmarkQuery100kRows(b *testing.B) {
	// The backend fetches all 100k rows; the CLI payload keeps max-rows 1000
	// and marks the result truncated, matching real `sqltui query` behavior.
	benchmarkQuery(b, "SELECT * FROM bench_100k", 1000, 1000, 3)
}

func BenchmarkQueryWide(b *testing.B) {
	benchmarkQuery(b, "SELECT * FROM bench_wide", 1000, 20, 200)
}

// TestQueryRSSLimit is the memory ceiling regression: a 100k-row query plus
// JSON shaping must not retain unbounded memory (HeapAlloc <= 128 MiB and
// process Sys growth <= 256 MiB after GC).
func TestQueryRSSLimit(t *testing.T) {
	fx := newBenchFixture(t)
	defer fx.closeFn()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := 0; i < 3; i++ {
		if _, err := runBenchQuery(fx.be, "SELECT * FROM bench_100k", 1000); err != nil {
			t.Fatal(err)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	heap := after.HeapAlloc
	sysDelta := int64(after.Sys) - int64(before.Sys)
	t.Logf("rss-limit heap_alloc=%d sys_delta=%d", heap, sysDelta)
	if heap > 128<<20 {
		t.Fatalf("heap_alloc %d exceeds 128 MiB RSS ceiling", heap)
	}
	if sysDelta > 256<<20 {
		t.Fatalf("sys delta %d exceeds 256 MiB RSS growth ceiling", sysDelta)
	}
}
