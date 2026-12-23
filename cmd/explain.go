package cmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/db"
)

type explainOutput struct {
	SchemaVersion string   `json:"schema_version"`
	Engine        string   `json:"engine"`
	Estimated     bool     `json:"estimated"`
	Cost          float64  `json:"cost,omitempty"`
	CostUnit      string   `json:"cost_unit,omitempty"`
	EstimatedRows int64    `json:"estimated_rows,omitempty"`
	Plan          []string `json:"plan"`
	Reason        string   `json:"reason,omitempty"`
	Warnings      []string `json:"warnings"`
}

var explainFlags struct {
	driver, engine, sqlite, dsn, sql string
	allowPlaintextSecret             bool
}

var explainCmd = &cobra.Command{
	Use:           "explain",
	Short:         "显示只读查询的执行计划与代价（不执行查询）",
	Example:       "  sqltui explain --driver sqlite --sqlite app.db --sql \"SELECT * FROM big\"",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		sqlText := strings.TrimSpace(explainFlags.sql)
		if sqlText == "" {
			return cliError(exitUsage, "用法错误: 请通过 --sql 提供 SQL")
		}
		conn := resolveCLIConnection(explainFlags.driver, explainFlags.engine, explainFlags.sqlite, explainFlags.dsn, explainFlags.allowPlaintextSecret)
		if err := validateReadOnlySQLFor(conn.engine, sqlText); err != nil {
			return err
		}
		be, _, closeFn, err := conn.connect()
		if err != nil {
			return err
		}
		defer closeFn()
		out := explainOutput{SchemaVersion: "1", Engine: conn.engine, Plan: []string{}, Warnings: []string{}}
		switch conn.engine {
		case "sqlite":
			res, eerr := be.Run("EXPLAIN QUERY PLAN " + sqlText)
			if eerr != nil {
				out.Reason = "EXPLAIN_UNSUPPORTED"
				out.Warnings = append(out.Warnings, "COST_UNKNOWN")
			} else if res.Frame != nil {
				for r := 0; r < res.Frame.NumRows(); r++ {
					detail := ""
					if res.Frame.NumCols() > 0 {
						detail = fmt.Sprint(res.Frame.Cell(r, res.Frame.NumCols()-1))
					}
					out.Plan = append(out.Plan, detail)
				}
				out.Reason = "COST_UNKNOWN"
				out.Warnings = append(out.Warnings, "COST_UNKNOWN")
			}
		case "postgres":
			out = runPostgresExplain(be, sqlText)
		case "mysql":
			out = runMySQLExplain(be, sqlText)
		default:
			out.Reason = "EXPLAIN_UNSUPPORTED"
			out.Warnings = append(out.Warnings, "COST_UNKNOWN")
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetEscapeHTML(false)
		return enc.Encode(out)
	},
}

func frameCellText(be db.Backend, sqlText string) (string, error) {
	res, err := be.Run(sqlText)
	if err != nil {
		return "", err
	}
	if res.Frame == nil || res.Frame.NumRows() == 0 || res.Frame.NumCols() == 0 {
		return "", fmt.Errorf("empty explain result")
	}
	v := res.Frame.Cell(0, 0)
	if s, ok := v.(string); ok {
		return s, nil
	}
	return fmt.Sprint(v), nil
}

func runPostgresExplain(be db.Backend, sqlText string) explainOutput {
	out := explainOutput{SchemaVersion: "1", Engine: "postgres", Plan: []string{}, Warnings: []string{}}
	raw, err := frameCellText(be, "EXPLAIN (FORMAT JSON) "+sqlText)
	if err != nil {
		out.Reason = "EXPLAIN_UNSUPPORTED"
		out.Warnings = append(out.Warnings, "COST_UNKNOWN")
		return out
	}
	var plans []struct {
		Plan struct {
			TotalCost float64 `json:"Total Cost"`
			PlanRows  int64   `json:"Plan Rows"`
		} `json:"Plan"`
	}
	if err := json.Unmarshal([]byte(raw), &plans); err != nil || len(plans) == 0 {
		out.Reason = "EXPLAIN_UNSUPPORTED"
		out.Warnings = append(out.Warnings, "COST_UNKNOWN")
		return out
	}
	out.Estimated = true
	out.Cost = plans[0].Plan.TotalCost
	out.CostUnit = "postgres_planner"
	out.EstimatedRows = plans[0].Plan.PlanRows
	out.Plan = []string{raw}
	return out
}

func findJSONFloat(v any, key string) (float64, bool) {
	switch x := v.(type) {
	case map[string]any:
		if val, ok := x[key]; ok {
			if f, ok := val.(float64); ok {
				return f, true
			}
			if s, ok := val.(string); ok {
				var f float64
				if _, err := fmt.Sscanf(s, "%f", &f); err == nil {
					return f, true
				}
			}
		}
		for _, child := range x {
			if f, ok := findJSONFloat(child, key); ok {
				return f, true
			}
		}
	case []any:
		for _, child := range x {
			if f, ok := findJSONFloat(child, key); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func runMySQLExplain(be db.Backend, sqlText string) explainOutput {
	out := explainOutput{SchemaVersion: "1", Engine: "mysql", Plan: []string{}, Warnings: []string{}}
	raw, err := frameCellText(be, "EXPLAIN FORMAT=JSON "+sqlText)
	if err != nil {
		out.Reason = "EXPLAIN_UNSUPPORTED"
		out.Warnings = append(out.Warnings, "COST_UNKNOWN")
		return out
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		out.Reason = "EXPLAIN_UNSUPPORTED"
		out.Warnings = append(out.Warnings, "COST_UNKNOWN")
		return out
	}
	if cost, ok := findJSONFloat(parsed, "query_cost"); ok {
		out.Estimated = true
		out.Cost = cost
		out.CostUnit = "mysql_query_cost"
		out.Plan = []string{raw}
		return out
	}
	out.Reason = "COST_UNKNOWN"
	out.Warnings = append(out.Warnings, "COST_UNKNOWN")
	out.Plan = []string{raw}
	return out
}

func init() {
	f := explainCmd.Flags()
	f.StringVar(&explainFlags.driver, "driver", "", "engine id from `sqltui engines`")
	f.StringVar(&explainFlags.engine, "engine", "", "alias for --driver")
	f.StringVar(&explainFlags.sqlite, "sqlite", "", "SQLite database file")
	f.StringVar(&explainFlags.dsn, "dsn", "", "deprecated: use SQLTUI_DSN_<ENGINE> (will be removed in v1.0)")
	f.BoolVar(&explainFlags.allowPlaintextSecret, "allow-plaintext-secret", false, "allow deprecated --dsn")
	f.StringVar(&explainFlags.sql, "sql", "", "read-only SQL statement to explain")
	rootCmd.AddCommand(explainCmd)
}
