package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/db/sqlitebe"
)

func v6TestBinary(t *testing.T) string {
	t.Helper()
	root := repoRootForSchema(t)
	bin := filepath.Join(t.TempDir(), "sqltui-v6")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

func v6TestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v6.db")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	be, err := sqlitebe.Connect(sqlitebe.Config{FilePath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer be.Close()
	for _, stmt := range []string{
		`CREATE TABLE t(id INTEGER PRIMARY KEY, v TEXT)`,
		`WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x < 100)
		 INSERT INTO t SELECT x, 'x' FROM seq`,
	} {
		if _, err := be.Run(stmt); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	return path
}

func TestSessionNDJSON(t *testing.T) {
	bin := v6TestBinary(t)
	db := v6TestDB(t)
	input := `{"op":"schema"}
{"op":"query","sql":"SELECT id FROM t ORDER BY id LIMIT 2"}
{"op":"query","sql":"DELETE FROM t"}
{"op":"query","sql":"SELECT 1"}
`
	cmd := exec.Command(bin, "session", "--driver", "sqlite", "--sqlite", db, "--format", "ndjson")
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("session failed: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 4 || !strings.Contains(lines[0], `"protocol_version":"1"`) {
		t.Fatalf("missing protocol line: %s", out)
	}
	if !strings.Contains(lines[1], `"ok":true`) || !strings.Contains(lines[1], `"tables"`) {
		t.Fatalf("schema response: %s", lines[1])
	}
	if !strings.Contains(lines[2], `"row_count":2`) || !strings.Contains(lines[2], `"timing"`) {
		t.Fatalf("query response missing timing/row_count: %s", lines[2])
	}
	if !strings.Contains(lines[3], `"SQL_REJECTED"`) {
		t.Fatalf("write must be rejected in session: %s", lines[3])
	}
	if !strings.Contains(lines[4], `"ok":true`) {
		t.Fatalf("session must continue after rejection: %s", lines[4])
	}
}

func TestPaginationDeterminismAndStability(t *testing.T) {
	bin := v6TestBinary(t)
	db := v6TestDB(t)
	seen := map[int]bool{}
	for page := 0; page < 10; page++ {
		sql := "SELECT id FROM t ORDER BY id LIMIT 10 OFFSET " + itoa(page*10)
		cmd := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--sql", sql)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		var j struct {
			Rows [][]any `json:"rows"`
		}
		if err := json.Unmarshal(out, &j); err != nil {
			t.Fatal(err)
		}
		for _, r := range j.Rows {
			seen[int(r[0].(float64))] = true
		}
	}
	if len(seen) != 100 {
		t.Fatalf("pagination distinct rows = %d, want 100", len(seen))
	}
	// Pagination without ORDER BY must be rejected.
	cmd := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT id FROM t LIMIT 10 OFFSET 0")
	out, err := cmd.CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("UNSTABLE_PAGINATION")) {
		t.Fatalf("unstable pagination not rejected: err=%v out=%s", err, out)
	}
}

func TestQueryTimingAndDeterminismWarnings(t *testing.T) {
	bin := v6TestBinary(t)
	db := v6TestDB(t)
	cmd := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--sql", "SELECT id FROM t")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var j struct {
		Warnings []string `json:"warnings"`
		Timing   struct {
			ConnectMs   int64 `json:"connect_ms"`
			ExecuteMs   int64 `json:"execute_ms"`
			SerializeMs int64 `json:"serialize_ms"`
			TotalMs     int64 `json:"total_ms"`
		} `json:"timing"`
		Bytes int `json:"bytes_estimate"`
	}
	if err := json.Unmarshal(out, &j); err != nil {
		t.Fatal(err)
	}
	if j.Timing.TotalMs != j.Timing.ConnectMs+j.Timing.ExecuteMs+j.Timing.SerializeMs {
		t.Fatalf("timing sum mismatch: %+v", j.Timing)
	}
	if j.Bytes <= 0 {
		t.Fatalf("bytes_estimate missing")
	}
	found := false
	for _, w := range j.Warnings {
		if w == "[NONDETERMINISTIC_ORDER]" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing determinism warning: %v", j.Warnings)
	}
	// --strict upgrades the warning to a rejected error.
	strict := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--strict", "--sql", "SELECT id FROM t")
	sout, serr := strict.CombinedOutput()
	if serr == nil || !bytes.Contains(sout, []byte("NONDETERMINISTIC_ORDER")) {
		t.Fatalf("--strict did not reject: %v %s", serr, sout)
	}
	// --deterministic appends primary-key ORDER BY.
	det := exec.Command(bin, "query", "--driver", "sqlite", "--sqlite", db, "--deterministic", "--sql", "SELECT id FROM t")
	if dout, derr := det.CombinedOutput(); derr != nil || bytes.Contains(dout, []byte("NONDETERMINISTIC_ORDER")) {
		t.Fatalf("--deterministic failed: %v %s", derr, dout)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
