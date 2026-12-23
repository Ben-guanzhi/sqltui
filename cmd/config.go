package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/config"
)

var configInitFlags struct {
	path  string
	force bool
}

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "配置管理",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cliError(exitUsage, "用法错误: 请使用 sqltui config init")
	},
}

var configInitCmd = &cobra.Command{
	Use:           "init",
	Short:         "生成不含密码字段的配置模板",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		path := configInitFlags.path
		if path == "" {
			path = config.ConfigFile
		}
		if err := config.WriteTemplate(path, configInitFlags.force); err != nil {
			return cliError(exitUsage, "生成配置模板失败: %v", err)
		}
		fmt.Fprintln(cmd.OutOrStdout(), path)
		return nil
	},
}

func init() {
	configInitCmd.Flags().StringVar(&configInitFlags.path, "path", "", "output path (default: sqltui config file)")
	configInitCmd.Flags().BoolVar(&configInitFlags.force, "force", false, "overwrite an existing config file")
	configCmd.AddCommand(configInitCmd)
	rootCmd.AddCommand(configCmd)
}
