package cmd

import (
	"strings"
	"testing"
)

func TestDialectsMatrix(t *testing.T) {
	out := dialectsOutput{SchemaVersion: "1", Engines: dialectMatrix}
	if out.SchemaVersion != "1" || len(out.Engines) != 5 {
		t.Fatalf("unexpected dialects output: %+v", out)
	}
	pg := out.Engines["postgres"]
	if pg.Pagination != "limit_offset" || pg.IdentifierQuote != `"` || pg.IdentifierCase != "lower" ||
		pg.NullSorting != "nulls_last_asc" || pg.BooleanType != "boolean" ||
		!pg.Features["cte"] || !pg.Features["window"] || !pg.Features["returning"] {
		t.Fatalf("unexpected postgres row: %+v", pg)
	}
	for _, e := range []string{"mysql", "postgres", "sqlserver", "oracle", "sqlite"} {
		if _, ok := dialectMatrix[e]; !ok {
			t.Fatalf("missing engine %s", e)
		}
	}
}

func TestLintRoundTrip(t *testing.T) {
	q := "SELECT `id` FROM t LIMIT 10"
	got := lintSQL(q, []string{"mysql", "postgres", "sqlserver", "oracle", "sqlite"})
	if got.Portable || len(got.Issues) == 0 {
		t.Fatalf("expected issues, got %+v", got)
	}
	// Apply every hint and verify the result is portable.
	fixed := q
	for _, issue := range got.Issues {
		switch issue.Code {
		case "BACKTICK_IDENTIFIER":
			fixed = strings.ReplaceAll(fixed, "`id`", `"id"`)
		case "LIMIT_UNSUPPORTED":
			fixed = strings.ReplaceAll(fixed, " LIMIT 10", "")
		}
	}
	after := lintSQL(fixed, []string{"mysql", "postgres", "sqlserver", "oracle", "sqlite"})
	if !after.Portable || len(after.Issues) != 0 {
		t.Fatalf("hint round-trip not portable: %+v", after)
	}
	if p := lintSQL(`SELECT "id" FROM t`, []string{"mysql", "postgres", "sqlserver", "oracle", "sqlite"}); !p.Portable {
		t.Fatalf("portable SQL rejected: %+v", p)
	}
}
