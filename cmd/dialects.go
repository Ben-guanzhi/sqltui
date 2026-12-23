package cmd

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

type dialectInfo struct {
	Pagination      string          `json:"pagination"`
	IdentifierQuote string          `json:"identifier_quote"`
	IdentifierCase  string          `json:"identifier_case"`
	NullSorting     string          `json:"null_sorting"`
	BooleanType     string          `json:"boolean_type"`
	Features        map[string]bool `json:"features"`
}

var dialectMatrix = map[string]dialectInfo{
	"mysql": {
		Pagination: "limit_offset", IdentifierQuote: "`", IdentifierCase: "lower_case_table_names",
		NullSorting: "nulls_first", BooleanType: "tinyint",
		Features: map[string]bool{"cte": true, "window": true, "returning": false},
	},
	"postgres": {
		Pagination: "limit_offset", IdentifierQuote: `"`, IdentifierCase: "lower",
		NullSorting: "nulls_last_asc", BooleanType: "boolean",
		Features: map[string]bool{"cte": true, "window": true, "returning": true},
	},
	"sqlserver": {
		Pagination: "offset_fetch", IdentifierQuote: `"`, IdentifierCase: "collation",
		NullSorting: "nulls_first", BooleanType: "bit",
		Features: map[string]bool{"cte": true, "window": true, "returning": false},
	},
	"oracle": {
		Pagination: "offset_fetch", IdentifierQuote: `"`, IdentifierCase: "upper",
		NullSorting: "nulls_last_asc", BooleanType: "number",
		Features: map[string]bool{"cte": true, "window": true, "returning": false},
	},
	"sqlite": {
		Pagination: "limit_offset", IdentifierQuote: `"`, IdentifierCase: "ascii_insensitive",
		NullSorting: "nulls_first", BooleanType: "integer",
		Features: map[string]bool{"cte": true, "window": true, "returning": true},
	},
}

var dialectsFlags struct {
	format string
	engine string
}

type dialectsOutput struct {
	SchemaVersion string                 `json:"schema_version"`
	Engines       map[string]dialectInfo `json:"engines"`
}

var dialectsCmd = &cobra.Command{
	Use:           "dialects",
	Short:         "显示各引擎的 SQL 方言差异矩阵",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		format := strings.ToLower(strings.TrimSpace(dialectsFlags.format))
		if format == "" {
			format = "json"
		}
		if format != "json" && format != "table" {
			return cliError(exitUsage, "用法错误: dialects --format 只支持 json 或 table")
		}
		engines := map[string]dialectInfo{}
		if e := normalizeDriverName(dialectsFlags.engine); e != "" {
			info, ok := dialectMatrix[e]
			if !ok {
				return cliError(exitUsage, "用法错误: 未知引擎 %q", dialectsFlags.engine)
			}
			engines[e] = info
		} else {
			for k, v := range dialectMatrix {
				engines[k] = v
			}
		}
		if format == "json" {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetEscapeHTML(false)
			return enc.Encode(dialectsOutput{SchemaVersion: "1", Engines: engines})
		}
		keys := make([]string, 0, len(engines))
		for k := range engines {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintln(cmd.OutOrStdout(), "| engine | pagination | quote | case | null_sort | bool | cte | window | returning |")
		fmt.Fprintln(cmd.OutOrStdout(), "|---|---|---|---|---|---|---|---|---|")
		for _, k := range keys {
			v := engines[k]
			fmt.Fprintf(cmd.OutOrStdout(), "| %s | %s | %s | %s | %s | %s | %t | %t | %t |\n",
				k, v.Pagination, v.IdentifierQuote, v.IdentifierCase, v.NullSorting, v.BooleanType,
				v.Features["cte"], v.Features["window"], v.Features["returning"])
		}
		return nil
	},
}

func init() {
	dialectsCmd.Flags().StringVar(&dialectsFlags.format, "format", "json", "output format: json or table")
	dialectsCmd.Flags().StringVar(&dialectsFlags.engine, "engine", "", "show only one engine")
	rootCmd.AddCommand(dialectsCmd)
}
