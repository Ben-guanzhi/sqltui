package cmd

import (
	"regexp"
	"strings"
)

var (
	reOrderBy     = regexp.MustCompile(`(?i)\bORDER\s+BY\b`)
	reFromTable   = regexp.MustCompile(`(?i)\bFROM\s+([A-Za-z0-9_."]+)`)
	reLimitOffset = regexp.MustCompile(`(?i)\bLIMIT\b[\s\S]*\bOFFSET\b|\bOFFSET\s+\d+\s+ROWS?\b`)
	reVolatile    = regexp.MustCompile(`(?i)\b(NOW|RAND|RANDOM|UUID|NEWID|CURRENT_TIMESTAMP|SYSDATE|GETDATE)\s*(\(|$)`)
	reLimitTail   = regexp.MustCompile(`(?i)\b(LIMIT\s+\d+(\s+OFFSET\s+\d+)?|OFFSET\s+\d+\s+ROWS?\s+FETCH\s+NEXT\s+\d+\s+ROWS?\s+ONLY)\b`)
)

func hasOrderBy(sql string) bool { return reOrderBy.MatchString(sql) }
func hasFrom(sql string) bool    { return reFromTable.MatchString(sql) }

func deterministicWarnings(sql string) []string {
	var out []string
	upper := strings.ToUpper(strings.TrimSpace(sql))
	isQuery := strings.HasPrefix(upper, "SELECT") || strings.HasPrefix(upper, "WITH")
	if isQuery && hasFrom(sql) && !hasOrderBy(sql) {
		out = append(out, "[NONDETERMINISTIC_ORDER]")
	}
	if reVolatile.MatchString(sql) {
		out = append(out, "[VOLATILE_FUNCTION]")
	}
	return out
}

func isUnstablePagination(sql string) bool {
	return reLimitOffset.MatchString(sql) && !hasOrderBy(sql)
}

func tableFromSQL(sql string) string {
	m := reFromTable.FindStringSubmatch(sql)
	if len(m) < 2 {
		return ""
	}
	return strings.Trim(m[1], `"`)
}

func addOrderBy(sql string, cols []string) string {
	if len(cols) == 0 {
		return sql
	}
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = `"` + strings.ReplaceAll(c, `"`, `""`) + `"`
	}
	order := " ORDER BY " + strings.Join(quoted, ", ")
	if loc := reLimitTail.FindStringIndex(sql); loc != nil {
		return strings.TrimSpace(sql[:loc[0]]) + order + " " + strings.TrimSpace(sql[loc[0]:])
	}
	return strings.TrimSpace(sql) + order
}
