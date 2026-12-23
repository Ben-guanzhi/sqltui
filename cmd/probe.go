package cmd

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/config"
	"github.com/LinPr/sqltui/internal/db"
)

var probeFlags struct {
	format string
}

type probeOutput struct {
	Engines             []EngineInfo      `json:"engines"`
	Env                 map[string]string `json:"env"`
	SQLiteDefaultExists bool              `json:"sqlite_default_exists"`
}

var probeCmd = &cobra.Command{
	Use:           "probe",
	Short:         "一次性探测引擎与凭据环境（只报告 set/missing，不输出值）",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		format := strings.ToLower(strings.TrimSpace(probeFlags.format))
		if format == "" {
			format = "json"
		}
		if format != "json" {
			return cliError(exitUsage, "用法错误: probe 仅支持 --format json")
		}
		env := map[string]string{}
		for _, kind := range []string{"mysql", "postgres", "sqlserver", "oracle"} {
			if strings.TrimSpace(os.Getenv(db.DSNEnvName(kind))) != "" {
				env[kind] = "set"
			} else {
				env[kind] = "missing"
			}
		}
		env["sqlite"] = "not_required"
		sqliteExists := false
		if cfg, err := config.ReadSqliteConfig(); err == nil && strings.TrimSpace(cfg.FilePath) != "" {
			if _, err := os.Stat(cfg.FilePath); err == nil {
				sqliteExists = true
			}
		}
		out := probeOutput{Engines: discoverEngines(), Env: env, SQLiteDefaultExists: sqliteExists}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			return cliError(exitFailed, "输出失败: %v", err)
		}
		return nil
	},
}

func init() {
	probeCmd.Flags().StringVar(&probeFlags.format, "format", "json", "output format: json")
	rootCmd.AddCommand(probeCmd)
}
