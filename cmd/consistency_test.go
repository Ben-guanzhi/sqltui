package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LinPr/sqltui/internal/readonly"
)

func TestConsistencyReadonlyAcrossFiveEngines(t *testing.T) {
	dialects := []string{"mysql", "postgres", "sqlserver", "oracle", "sqlite"}
	good := map[string]string{
		"mysql": "SELECT 1", "postgres": "SELECT 1", "sqlserver": "SELECT TOP 1 1",
		"oracle": "SELECT 1 FROM dual", "sqlite": "SELECT 1",
	}
	bad := map[string]string{
		"mysql": "SELECT 1 INTO OUTFILE '/tmp/x'", "postgres": "SELECT pg_read_file('/etc/passwd')",
		"sqlserver": "SELECT * INTO t2 FROM t", "oracle": "SELECT some_seq.NEXTVAL FROM dual",
		"sqlite": "SELECT writefile('/tmp/x','x')",
	}
	for _, d := range dialects {
		if err := readonly.Validate(d, good[d]); err != nil {
			t.Errorf("%s positive rejected: %v", d, err)
		}
		if err := readonly.Validate(d, bad[d]); err == nil {
			t.Errorf("%s adversarial allowed", d)
		}
	}
}

func TestConsistencyJSONShape(t *testing.T) {
	raw, _ := json.Marshal(queryOutput{Columns: []string{}, Rows: [][]any{}, SchemaVersion: "1"})
	s := string(raw)
	for _, field := range []string{"columns", "rows", "row_count", "truncated", "elapsed_ms", "schema_version"} {
		if !strings.Contains(s, `"`+field+`"`) {
			t.Errorf("query JSON missing %s: %s", field, s)
		}
	}
}
