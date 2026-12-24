package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

var quickstartPages = map[string]string{
	"mysql": "MySQL quickstart\n" +
		"  env:  SQLTUI_DSN_MYSQL\n" +
		"  dsn:  <user>:<pass>@tcp(host:3306)/db\n" +
		"  query: sqltui query --driver mysql --sql \"SELECT 1\" --max-rows 100\n" +
		"  errors: MISSING_ENV=设置 env; AUTH_FAILED=检查账号密码; CONNECT_REFUSED=检查服务\n",
	"postgres": "PostgreSQL quickstart\n" +
		"  env:  SQLTUI_DSN_POSTGRES\n" +
		"  dsn:  postgres://<user>:<pass>@host:5432/db?sslmode=disable\n" +
		"  query: sqltui query --driver postgres --sql \"SELECT 1\" --max-rows 100\n" +
		"  errors: MISSING_ENV=设置 env; AUTH_FAILED=检查账号密码; UNKNOWN_TABLE=先跑 schema\n",
	"sqlserver": "SQL Server quickstart\n" +
		"  env:  SQLTUI_DSN_SQLSERVER\n" +
		"  dsn:  sqlserver://<user>:<pass>@host:1433?database=db\n" +
		"  query: sqltui query --driver sqlserver --sql \"SELECT TOP 10 * FROM t\" --max-rows 100\n" +
		"  errors: MISSING_ENV=设置 env; AUTH_FAILED=检查账号密码; DRIVER_MISSING=安装插件\n",
	"oracle": "Oracle quickstart\n" +
		"  env:  SQLTUI_DSN_ORACLE\n" +
		"  dsn:  oracle://<user>:<pass>@host:1521/service\n" +
		"  query: sqltui query --driver oracle --sql \"SELECT 1 FROM dual\" --max-rows 100\n" +
		"  errors: DRIVER_MISSING=构建 sqltui-plugin-oracle.exe; MISSING_ENV=设置 env\n",
	"sqlite": "SQLite quickstart\n" +
		"  env:  不需要\n" +
		"  usage: sqltui query --driver sqlite --sqlite <已存在的文件> --sql \"SELECT 1\"\n" +
		"  note:  SQLite 不会自动建库，文件必须事先存在\n",
}

var quickstartCmd = &cobra.Command{
	Use:           "quickstart [engine]",
	Short:         "查看引擎的连接、环境变量与常见错误速查",
	Args:          cobra.MaximumNArgs(1),
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 {
			key := strings.ToLower(strings.TrimSpace(args[0]))
			if key == "pg" || key == "postgresql" {
				key = "postgres"
			}
			page, ok := quickstartPages[key]
			if !ok {
				return cliError(exitUsage, "用法错误: 未知引擎 %q（可选 mysql/postgres/sqlserver/oracle/sqlite）", args[0])
			}
			fmt.Fprint(cmd.OutOrStdout(), page)
			return nil
		}
		for _, key := range []string{"mysql", "postgres", "sqlserver", "oracle", "sqlite"} {
			fmt.Fprint(cmd.OutOrStdout(), quickstartPages[key])
			fmt.Fprintln(cmd.OutOrStdout())
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(quickstartCmd)
}
