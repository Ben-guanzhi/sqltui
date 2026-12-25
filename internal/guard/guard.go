// Package guard is the single SQL execution entry point shared by CLI,
// session and TUI. Every statement must pass the AST read-only guard here.
package guard

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/LinPr/sqltui/internal/config"
	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/readonly"
	"gopkg.in/yaml.v3"
)

// ExecuteGuarded validates a statement against the dialect read-only AST
// whitelist, then executes it on the backend. This is the only execution
// entry point for user SQL.
var knownDialects = map[string]bool{"mysql": true, "postgres": true, "sqlite": true, "sqlserver": true, "oracle": true}

// ValidatePolicy checks sql against dialect under an explicit statement
// policy: the read-only default, PolicyWrite (--allow-write, DML) or PolicyDDL
// (--allow-ddl, DML + schema). The unknown-dialect guard is shared: a plugin
// reporting an unvalidated kind is rejected under every policy.
func ValidatePolicy(dialect, sql string, policy readonly.Policy) error {
	if !knownDialects[strings.ToLower(strings.TrimSpace(dialect))] {
		// Fail closed: an unrecognized SQL dialect has no validated grammar,
		// so allowing arbitrary statements through would open a write path
		// whenever a plugin reports an unknown kind.
		return fmt.Errorf("[SQL_REJECTED] unknown dialect %q for read-only validation", dialect)
	}
	if err := readonly.ValidateStmt(dialect, sql, policy); err != nil {
		return fmt.Errorf("[SQL_REJECTED] %v", err)
	}
	return nil
}

// ValidateReadOnly is ValidatePolicy under the read-only default.
func ValidateReadOnly(dialect, sql string) error {
	return ValidatePolicy(dialect, sql, readonly.PolicyReadOnly)
}

// ExecuteGuardedPolicy is ExecuteGuarded under an explicit statement policy.
// Callers must only reach this with a policy the user opted into (--allow-write
// / --allow-ddl or the TUI's risk-confirmation overlay); everything else stays
// on ExecuteGuarded.
func ExecuteGuardedPolicy(ctx context.Context, be db.Backend, dialect, sql string, policy readonly.Policy) (db.Result, error) {
	if be == nil {
		return db.Result{}, fmt.Errorf("no database backend")
	}
	if err := ValidatePolicy(dialect, sql, policy); err != nil {
		return db.Result{}, err
	}
	if ctx != nil && ctx.Err() != nil {
		return db.Result{}, ctx.Err()
	}
	// Kernel-backed drivers honor ctx (deadline/cancel); backends without
	// ContextRunner (plugins, test fakes) fall back to the context-free Run.
	if cr, ok := be.(db.ContextRunner); ok {
		if ctx == nil {
			ctx = context.Background()
		}
		return cr.RunContext(ctx, sql)
	}
	return be.Run(sql)
}

// ExecuteGuarded is ExecuteGuardedPolicy under the read-only default: the
// single execution entry for unconfirmed user SQL.
func ExecuteGuarded(ctx context.Context, be db.Backend, dialect, sql string) (db.Result, error) {
	return ExecuteGuardedPolicy(ctx, be, dialect, sql, readonly.PolicyReadOnly)
}

var (
	piiColRe = regexp.MustCompile(`(?i)(email|mail|phone|mobile|ssn|id_card|idcard|passport|bank_card|card_no|address|real_name|salary|token|api_key|secret)`)
	emailRe  = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
	phoneRe  = regexp.MustCompile(`^1[3-9]\d{9}$`)
	cardRe   = regexp.MustCompile(`^\d{16,19}$`)
	idCardRe = regexp.MustCompile(`^\d{17}[\dXx]$`)
)

// RedactRows detects PII by column name and value shape. In default ("") or
// "off" mode data is never modified; "pii" masks values while preserving shape.
func RedactRows(columns []string, rows [][]any, mode string) ([]string, [][]any) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	warnings := []string{}
	suspicious := make([]bool, len(columns))
	for i, c := range columns {
		if piiColRe.MatchString(c) {
			suspicious[i] = true
			warnings = append(warnings, "PII_SUSPECTED: "+c)
		}
	}
	for r := range rows {
		for c := range columns {
			if c >= len(rows[r]) {
				continue
			}
			s, ok := rows[r][c].(string)
			if !ok {
				continue
			}
			if emailRe.MatchString(s) || phoneRe.MatchString(s) || idCardRe.MatchString(s) || cardRe.MatchString(s) {
				if !suspicious[c] {
					suspicious[c] = true
					warnings = append(warnings, "PII_SUSPECTED: "+columns[c])
				}
			}
		}
	}
	if mode == "off" {
		return []string{}, rows
	}
	if mode != "pii" {
		return warnings, rows
	}
	for r := range rows {
		for c := range columns {
			if c >= len(rows[r]) || !suspicious[c] {
				continue
			}
			if s, ok := rows[r][c].(string); ok {
				rows[r][c] = maskPII(s)
			}
		}
	}
	if len(warnings) > 0 {
		warnings = append(warnings, "PII_REDACTED")
	}
	return warnings, rows
}

type RedactPolicy struct {
	Mode  string `yaml:"mode"`
	Force bool   `yaml:"force"`
}

// PolicyMode loads the optional redaction policy from the canonical sqltui
// state directory (or SQLTUI_REDACT_CONFIG). An absent file is simply "":
// detection remains warn-only.
func PolicyMode() string {
	path := strings.TrimSpace(os.Getenv("SQLTUI_REDACT_CONFIG"))
	if path == "" {
		path = config.StatePath("redact.yaml")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var p RedactPolicy
	if err := yaml.Unmarshal(raw, &p); err != nil {
		return ""
	}
	m := strings.ToLower(strings.TrimSpace(p.Mode))
	if m == "pii" || m == "off" {
		return m
	}
	return ""
}

// RedactFrame applies the PII policy to a frame for TUI display. Only
// "pii" mode produces a new frame; other modes return f unchanged.
func RedactFrame(f *data.Frame, mode string) *data.Frame {
	if f == nil || strings.ToLower(strings.TrimSpace(mode)) != "pii" {
		return f
	}
	rows := make([][]any, 0, f.NumRows())
	for r := 0; r < f.NumRows(); r++ {
		rows = append(rows, f.Row(r))
	}
	_, red := RedactRows(f.ColumnNames(), rows, mode)
	out := &data.Frame{Truncated: f.Truncated, Columns: make([]data.Column, len(f.Columns))}
	for c, col := range f.Columns {
		vals := make([]any, len(red))
		for r := range red {
			if c < len(red[r]) {
				vals[r] = red[r][c]
			}
		}
		out.Columns[c] = data.NewColumn(col.Name, col.Type, vals)
	}
	return out
}

func maskPII(s string) string {
	if emailRe.MatchString(s) {
		parts := strings.SplitN(s, "@", 2)
		if len(parts[0]) <= 1 {
			return "*@" + parts[1]
		}
		return parts[0][:1] + "***@" + parts[1]
	}
	if phoneRe.MatchString(s) {
		return s[:3] + "****" + s[len(s)-4:]
	}
	if idCardRe.MatchString(s) {
		return s[:3] + "***********" + s[len(s)-4:]
	}
	if len(s) <= 2 {
		return "***"
	}
	return s[:1] + strings.Repeat("*", len(s)-2) + s[len(s)-1:]
}
