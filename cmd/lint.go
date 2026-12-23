// complexity-exempt: lint rule dispatch table; each rule is a simple branch
package cmd

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

type lintIssue struct {
	Engine string `json:"engine"`
	Code   string `json:"code"`
	Hint   string `json:"hint"`
}

type lintOutput struct {
	Portable bool        `json:"portable"`
	Issues   []lintIssue `json:"issues"`
}

var lintFlags struct {
	sql    string
	target string
}

var (
	reBacktick = regexp.MustCompile("`([^`]+)`")
	reLimit    = regexp.MustCompile(`(?i)\bLIMIT\s+(\d+)`)
)

var lintCmd = &cobra.Command{
	Use:           "lint",
	Short:         "离线检查 SQL 在五个引擎上的语法可移植性",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		sqlText := strings.TrimSpace(lintFlags.sql)
		if sqlText == "" {
			return cliError(exitUsage, "用法错误: 请通过 --sql 提供 SQL")
		}
		target := strings.ToLower(strings.TrimSpace(lintFlags.target))
		if target == "" {
			target = "all"
		}
		engines := []string{"mysql", "postgres", "sqlserver", "oracle", "sqlite"}
		if target != "all" {
			t := normalizeDriverName(target)
			if _, ok := dialectMatrix[t]; !ok {
				return cliError(exitUsage, "用法错误: 未知 target %q", lintFlags.target)
			}
			engines = []string{t}
		}
		out := lintSQL(sqlText, engines)
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetEscapeHTML(false)
		return enc.Encode(out)
	},
}

func lintSQL(sqlText string, engines []string) lintOutput {
	out := lintOutput{Portable: true, Issues: []lintIssue{}}
	for _, e := range engines {
		// Backtick identifiers are MySQL-specific (SQLite accepts them too,
		// but the portable contract uses ANSI double quotes).
		if e != "mysql" && e != "sqlite" {
			for _, m := range reBacktick.FindAllStringSubmatch(sqlText, -1) {
				out.Portable = false
				out.Issues = append(out.Issues, lintIssue{
					Engine: e, Code: "BACKTICK_IDENTIFIER",
					Hint: fmt.Sprintf("改用双引号：\"%s\"", m[1]),
				})
			}
		}
		// LIMIT is not supported by SQL Server or Oracle.
		if e == "sqlserver" || e == "oracle" {
			if m := reLimit.FindStringSubmatch(sqlText); m != nil {
				out.Portable = false
				hint := fmt.Sprintf("改用 FETCH FIRST %s ROWS ONLY", m[1])
				if e == "sqlserver" {
					hint = fmt.Sprintf("改用 OFFSET 0 ROWS FETCH NEXT %s ROWS ONLY", m[1])
				}
				out.Issues = append(out.Issues, lintIssue{Engine: e, Code: "LIMIT_UNSUPPORTED", Hint: hint})
			}
		}
		// Engine-specific clock functions: CURRENT_TIMESTAMP is portable.
		upper := strings.ToUpper(sqlText)
		badClock := false
		switch e {
		case "mysql":
			badClock = strings.Contains(upper, "GETDATE(") || strings.Contains(upper, "SYSDATE")
		case "postgres":
			badClock = strings.Contains(upper, "GETDATE(") || strings.Contains(upper, "SYSDATE") || strings.Contains(upper, "DATETIME(")
		case "sqlserver":
			badClock = strings.Contains(upper, "NOW()") || strings.Contains(upper, "SYSDATE") || strings.Contains(upper, "DATETIME(")
		case "oracle":
			badClock = strings.Contains(upper, "NOW()") || strings.Contains(upper, "GETDATE(") || strings.Contains(upper, "DATETIME(")
		case "sqlite":
			badClock = strings.Contains(upper, "NOW()") || strings.Contains(upper, "GETDATE(") || strings.Contains(upper, "SYSDATE")
		}
		if badClock {
			out.Portable = false
			out.Issues = append(out.Issues, lintIssue{Engine: e, Code: "TIME_FUNCTION", Hint: "改用 CURRENT_TIMESTAMP"})
		}
	}
	return out
}

func init() {
	lintCmd.Flags().StringVar(&lintFlags.sql, "sql", "", "SQL statement to lint")
	lintCmd.Flags().StringVar(&lintFlags.target, "target", "all", "target engine or all")
	rootCmd.AddCommand(lintCmd)
}
