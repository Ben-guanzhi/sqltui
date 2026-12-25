// Package readonly implements fail-closed, dialect-aware SQL validation
// using a tokenizer (lightweight AST-level checks) plus explicit per-dialect
// deny lists. Three policies share one lexer: read-only (the default, the only
// one reachable unless a caller passes an explicit flag), write (DML) and DDL
// (DML + schema statements). Every statement is checked against the whole
// tokenizer stream, never against leading keywords alone.
package readonly

import (
	"fmt"
	"strings"
	"unicode"
)

type token struct {
	upper  string
	raw    string
	quoted bool
}

// Policy selects which statement classes are acceptable.
type Policy string

const (
	// PolicyReadOnly accepts only queries and plan/describe statements.
	PolicyReadOnly Policy = "readonly"
	// PolicyWrite additionally accepts DML (INSERT/UPDATE/DELETE/REPLACE/MERGE).
	PolicyWrite Policy = "write"
	// PolicyDDL additionally accepts schema statements (CREATE/ALTER/DROP/...).
	PolicyDDL Policy = "ddl"
)

// readVerbs are accepted under every policy.
var readVerbs = map[string]bool{
	"SELECT": true, "WITH": true, "EXPLAIN": true, "SHOW": true, "DESCRIBE": true, "DESC": true,
}

// writeVerbs are DML: accepted under PolicyWrite and PolicyDDL.
var writeVerbs = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true, "MERGE": true,
}

// ddlVerbs are schema/maintenance statements: accepted only under PolicyDDL.
var ddlVerbs = map[string]bool{
	"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true,
	"RENAME": true, "ANALYZE": true, "VACUUM": true, "REINDEX": true,
}

// Validate reports nil when sql is a single, structurally balanced, read-only
// statement for dialect. Unknown syntax is rejected (fail-closed).
func Validate(dialect, sql string) error {
	return ValidateStmt(dialect, sql, PolicyReadOnly)
}

// ValidateStmt checks sql against the given policy for dialect. Unknown
// dialects, unknown policies, unparseable input and any statement whose first
// verb or tokens fall outside the policy are rejected — the read-only path
// keeps its original behavior, the write policies only relax the statement
// class gate; every structural and deny-list check still applies in full.
func ValidateStmt(dialect, sql string, policy Policy) error {
	toks, err := lex(sql)
	if err != nil {
		return err
	}
	if len(toks) == 0 {
		return fmt.Errorf("empty SQL")
	}
	if err := checkPolicyVerb(toks[0], policy); err != nil {
		return err
	}
	if toks[0].upper == "EXPLAIN" && policy == PolicyReadOnly {
		for _, t := range toks[1:] {
			if t.upper == "ANALYZE" || t.upper == "ANALYSE" {
				return fmt.Errorf("EXPLAIN ANALYZE executes the statement and is not read-only")
			}
		}
	}
	if err := checkStructure(toks); err != nil {
		return err
	}
	if err := checkCommon(toks, policy); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(dialect)) {
	case "mysql", "mariadb":
		return checkMySQL(toks, policy)
	case "postgres", "postgresql", "pgx", "pg":
		return checkPostgres(toks, policy)
	case "sqlserver", "mssql", "sql-server":
		return checkSQLServer(toks, policy)
	case "oracle", "ora":
		return checkOracle(toks, policy)
	case "sqlite", "sqlite3":
		return checkSQLite(toks, policy)
	default:
		return fmt.Errorf("unsupported dialect %q for validation", dialect)
	}
}

// checkPolicyVerb gates the statement's leading verb by policy.
func checkPolicyVerb(first token, policy Policy) error {
	switch policy {
	case PolicyReadOnly:
		if readVerbs[first.upper] {
			return nil
		}
		return fmt.Errorf("statement %q is not an allowed read-only verb", first.raw)
	case PolicyWrite:
		if readVerbs[first.upper] || writeVerbs[first.upper] {
			return nil
		}
		return fmt.Errorf("statement %q is not an allowed write-policy verb (DDL needs --allow-ddl)", first.raw)
	case PolicyDDL:
		if readVerbs[first.upper] || writeVerbs[first.upper] || ddlVerbs[first.upper] {
			return nil
		}
		return fmt.Errorf("statement %q is not an allowed DDL-policy verb", first.raw)
	default:
		return fmt.Errorf("unknown validation policy %q", policy)
	}
}

func checkStructure(toks []token) error {
	depth := 0
	for _, t := range toks {
		switch t.upper {
		case "(":
			depth++
		case ")":
			depth--
			if depth < 0 {
				return fmt.Errorf("unbalanced parentheses")
			}
		}
	}
	if depth != 0 {
		return fmt.Errorf("unbalanced parentheses")
	}
	return nil
}

// policyRank orders the policies so a deny entry can name the minimum policy
// that unlocks it. Entries default to rank 0 (never unlocked).
func policyRank(p Policy) int {
	switch p {
	case PolicyWrite:
		return 1
	case PolicyDDL:
		return 2
	}
	return 0
}

// denyRule is one forbidden keyword/function with the minimum policy that
// unlocks it. Rank 0 stays forbidden under every policy (file/RCE/lock/etc.);
// rank 1 needs --allow-write, rank 2 needs --allow-ddl.
type denyRule struct {
	why  string
	need int
}

func rule(why string) denyRule      { return denyRule{why: why, need: 0} }
func writeRule(why string) denyRule { return denyRule{why: why, need: 1} }
func ddlRule(why string) denyRule   { return denyRule{why: why, need: 2} }

// commonDenied applies to every dialect. The "need" rank is the minimum
// policy that unlocks the token: DML words need PolicyWrite, schema words
// need PolicyDDL, everything else stays forbidden under all policies.
var commonDenied = map[string]denyRule{
	// DML: unlocked by --allow-write.
	"INSERT": writeRule("write"), "UPDATE": writeRule("write"), "DELETE": writeRule("write"),
	"MERGE": writeRule("write"), "REPLACE": writeRule("write"), "UPSERT": writeRule("write"),
	"RETURNING": writeRule("write/returning"),
	// Schema: unlocked by --allow-ddl.
	"DROP": ddlRule("DDL"), "ALTER": ddlRule("DDL"), "CREATE": ddlRule("DDL"),
	"TRUNCATE": ddlRule("DDL"), "VACUUM": ddlRule("maintenance"),
	// Never unlocked: privilege, file/program, attach, session-state escapes.
	"GRANT": rule("privilege"), "REVOKE": rule("privilege"), "CALL": rule("procedure call"),
	"EXEC": rule("procedure call"), "EXECUTE": rule("procedure call"), "COPY": rule("file/program copy"),
	"ATTACH": rule("database attach"), "DETACH": rule("database detach"),
	"PRAGMA": rule("session/file pragma"), "RETURN": rule("non-query control flow"),
}

func checkCommon(toks []token, policy Policy) error {
	rank := policyRank(policy)
	seenInsert := false
	for i, t := range toks {
		if t.quoted {
			continue
		}
		if d, bad := commonDenied[t.upper]; bad && denyBlocked(d, rank) {
			return fmt.Errorf("forbidden token %s (%s)", t.upper, d.why)
		}
		// INTO is a DML target under INSERT ... INTO (write policy) but a
		// table/file creation under SELECT ... INTO (schema change): only the
		// INSERT form is unlocked by --allow-write.
		if t.upper == "INTO" && rank < 2 && !(rank >= 1 && seenInsert) {
			return fmt.Errorf("forbidden token INTO (%s)", "SELECT INTO writes table/file; INSERT INTO needs --allow-write")
		}
		if t.upper == "INSERT" {
			seenInsert = true
		}
		if t.upper == "FOR" && i+1 < len(toks) {
			switch toks[i+1].upper {
			case "UPDATE", "SHARE", "KEY", "NO":
				return fmt.Errorf("FOR %s locking clause is not read-only", toks[i+1].upper)
			}
		}
		if t.upper == "LOCK" && i+1 < len(toks) && toks[i+1].upper == "IN" {
			return fmt.Errorf("LOCK IN SHARE MODE is not read-only")
		}
	}
	return nil
}

func deniedAny(toks []token, denied map[string]denyRule, policy Policy) error {
	rank := policyRank(policy)
	for _, t := range toks {
		if t.quoted {
			continue
		}
		if d, bad := denied[t.upper]; bad && denyBlocked(d, rank) {
			return fmt.Errorf("forbidden function/keyword %s (%s)", t.upper, d.why)
		}
	}
	return nil
}

// denyBlocked reports whether a deny rule still applies at policy rank r:
// need 0 is forbidden under every policy, higher needs unlock at their rank.
func denyBlocked(d denyRule, r int) bool {
	return d.need == 0 || r < d.need
}

func lex(s string) ([]token, error) {
	var out []token
	i, n := 0, len(s)
	for i < n {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '-' && i+1 < n && s[i+1] == '-' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '#' {
			i++
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && s[i+1] == '*' {
			// MySQL executable comments /*! ... */ are code, not comments.
			if i+2 < n && s[i+2] == '!' {
				return nil, fmt.Errorf("executable/versioned comment is not allowed")
			}
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return nil, fmt.Errorf("unterminated block comment")
			}
			i += 2 + end + 2
			continue
		}
		if c == '\'' {
			j := i + 1
			closed := false
			for j < n {
				if s[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if s[j] == '\'' {
					if j+1 < n && s[j+1] == '\'' {
						j += 2
						continue
					}
					closed = true
					j++
					break
				}
				j++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated string literal")
			}
			out = append(out, token{upper: "'", raw: s[i:j], quoted: true})
			i = j
			continue
		}
		if c == '"' || c == '`' || c == '[' {
			closer := c
			if c == '[' {
				closer = ']'
			}
			j := i + 1
			closed := false
			for j < n {
				if s[j] == closer {
					if closer != ']' && j+1 < n && s[j+1] == closer {
						j += 2
						continue
					}
					closed = true
					j++
					break
				}
				j++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted identifier")
			}
			raw := s[i:j]
			inner := raw[1 : len(raw)-1]
			out = append(out, token{upper: strings.ToUpper(inner), raw: raw, quoted: true})
			i = j
			continue
		}
		if c == ';' {
			return nil, fmt.Errorf("multiple statements or trailing semicolon are not allowed")
		}
		if c == '(' || c == ')' || c == ',' || c == '.' || c == '=' || c == '<' || c == '>' || c == '+' || c == '-' || c == '*' || c == '/' || c == '%' || c == '!' || c == ':' || c == '|' || c == '&' || c == '@' {
			out = append(out, token{upper: string(c), raw: string(c)})
			i++
			continue
		}
		if isIdentStart(rune(c)) {
			j := i + 1
			for j < n && isIdentPart(rune(s[j])) {
				j++
			}
			word := s[i:j]
			out = append(out, token{upper: strings.ToUpper(word), raw: word})
			i = j
			continue
		}
		if c >= '0' && c <= '9' {
			j := i + 1
			for j < n && ((s[j] >= '0' && s[j] <= '9') || s[j] == '.' || s[j] == 'e' || s[j] == 'E' || s[j] == '+' || s[j] == '-') {
				j++
			}
			out = append(out, token{upper: "NUM", raw: s[i:j]})
			i = j
			continue
		}
		// Unknown/control bytes are rejected (fail-closed).
		if c < 32 || c == 0 {
			return nil, fmt.Errorf("invalid control character in SQL")
		}
		// Accept remaining printable operators as literal tokens; they cannot
		// start a statement or hide keywords.
		out = append(out, token{upper: string(c), raw: string(c)})
		i++
	}
	return out, nil
}

func isIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}
func isIdentPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
