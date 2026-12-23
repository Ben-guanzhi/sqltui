// Package readonly implements fail-closed, dialect-aware read-only SQL
// validation using a tokenizer (lightweight AST-level checks) plus explicit
// per-dialect deny lists.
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

// Validate returns nil only when sql is a single, structurally balanced,
// read-only statement for dialect. Unknown syntax is rejected (fail-closed).
func Validate(dialect, sql string) error {
	toks, err := lex(sql)
	if err != nil {
		return err
	}
	if len(toks) == 0 {
		return fmt.Errorf("empty SQL")
	}
	first := toks[0].upper
	switch first {
	case "SELECT", "WITH", "EXPLAIN", "SHOW", "DESCRIBE", "DESC":
	default:
		return fmt.Errorf("statement %q is not an allowed read-only verb", toks[0].raw)
	}
	if first == "EXPLAIN" {
		for _, t := range toks[1:] {
			if t.upper == "ANALYZE" || t.upper == "ANALYSE" {
				return fmt.Errorf("EXPLAIN ANALYZE executes the statement and is not read-only")
			}
		}
	}
	if err := checkStructure(toks); err != nil {
		return err
	}
	if err := checkCommon(toks); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(dialect)) {
	case "mysql", "mariadb":
		return checkMySQL(toks)
	case "postgres", "postgresql", "pgx", "pg":
		return checkPostgres(toks)
	case "sqlserver", "mssql", "sql-server":
		return checkSQLServer(toks)
	case "oracle", "ora":
		return checkOracle(toks)
	case "sqlite", "sqlite3":
		return checkSQLite(toks)
	default:
		return fmt.Errorf("unsupported dialect %q for read-only validation", dialect)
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

var commonDenied = map[string]string{
	"INSERT": "write", "UPDATE": "write", "DELETE": "write", "MERGE": "write",
	"DROP": "DDL", "ALTER": "DDL", "CREATE": "DDL", "TRUNCATE": "DDL",
	"GRANT": "privilege", "REVOKE": "privilege", "CALL": "procedure call",
	"EXEC": "procedure call", "EXECUTE": "procedure call", "COPY": "file/program copy",
	"ATTACH": "database attach", "DETACH": "database detach",
	"PRAGMA": "session/file pragma", "VACUUM": "maintenance", "REPLACE": "write",
	"UPSERT": "write", "INTO": "SELECT INTO writes table/file",
	"RETURNING": "write/returning", "RETURN": "non-query control flow",
}

func checkCommon(toks []token) error {
	for i, t := range toks {
		if t.quoted {
			continue
		}
		if why, bad := commonDenied[t.upper]; bad {
			return fmt.Errorf("forbidden token %s (%s)", t.upper, why)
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

func deniedAny(toks []token, denied map[string]string) error {
	for _, t := range toks {
		if t.quoted {
			continue
		}
		if why, bad := denied[t.upper]; bad {
			return fmt.Errorf("forbidden function/keyword %s (%s)", t.upper, why)
		}
	}
	return nil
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
