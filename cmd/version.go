package cmd

import (
	"encoding/json"
	"fmt"
	"runtime"

	"github.com/spf13/cobra"
)

// Build metadata, overridable with -ldflags -X at build time.
var (
	Commit    = "dev"
	BuildDate = "unknown"
)

var versionFlags struct {
	format string
}

type versionOutput struct {
	Version          string `json:"version"`
	Commit           string `json:"commit"`
	BuildDate        string `json:"build_date"`
	GoVersion        string `json:"go_version"`
	SchemaVersion    string `json:"schema_version"`
	ConfigVersion    string `json:"config_version"`
	MinConfigVersion string `json:"min_config_version"`
}

var versionCmd = &cobra.Command{
	Use:           "version",
	Short:         "显示版本与契约版本信息",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		v := Version
		if v == "" {
			v = "dev"
		}
		c := Commit
		if c == "" {
			c = "dev"
		}
		d := BuildDate
		if d == "" {
			d = "unknown"
		}
		out := versionOutput{Version: v, Commit: c, BuildDate: d, GoVersion: runtime.Version(), SchemaVersion: "1", ConfigVersion: "2", MinConfigVersion: "1"}
		format := versionFlags.format
		if format == "" {
			format = "table"
		}
		if format == "json" {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetEscapeHTML(false)
			return enc.Encode(out)
		}
		if format != "table" {
			return cliError(exitUsage, "用法错误: version --format 只支持 json 或 table")
		}
		fmt.Fprintf(cmd.OutOrStdout(), "version: %s\ncommit: %s\nbuild_date: %s\ngo_version: %s\nschema_version: %s\nconfig_version: %s\nmin_config_version: %s\n",
			out.Version, out.Commit, out.BuildDate, out.GoVersion, out.SchemaVersion, out.ConfigVersion, out.MinConfigVersion)
		return nil
	},
}

func init() {
	versionCmd.Flags().StringVar(&versionFlags.format, "format", "table", "output format: table or json")
	rootCmd.AddCommand(versionCmd)
}
