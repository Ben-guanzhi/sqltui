package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/config"
	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/ui/dbmode"
)

var doctorFlags struct {
	format string
	live   bool
}

type doctorDSNFile struct {
	Set    bool   `json:"set"`
	Exists bool   `json:"exists"`
	PermOK bool   `json:"perm_ok"`
	Mode   string `json:"mode,omitempty"`
}

type doctorConfig struct {
	Exists           bool     `json:"exists"`
	PlaintextEngines []string `json:"plaintext_password_engines"`
	PermOK           bool     `json:"perm_ok"`
	Mode             string   `json:"mode,omitempty"`
}

type doctorSessionReadOnly struct {
	Mode            string            `json:"mode"`
	Engines         map[string]string `json:"engines"`
	AccountVerified bool              `json:"account_verified"`
}

type doctorOutput struct {
	OK              bool                  `json:"ok"`
	Engines         []EngineInfo          `json:"engines"`
	Env             map[string]string     `json:"env"`
	DSNFile         *doctorDSNFile        `json:"dsn_file,omitempty"`
	Config          *doctorConfig         `json:"config,omitempty"`
	Plugins         map[string]bool       `json:"plugins"`
	Manifest        bool                  `json:"plugin_manifest"`
	SessionReadOnly doctorSessionReadOnly `json:"session_readonly"`
	Problems        []string              `json:"problems"`
	Degraded        []string              `json:"degraded,omitempty"`
	AccountProbes   []accountProbe        `json:"account_probes,omitempty"`
}

var doctorCmd = &cobra.Command{
	Use:           "doctor",
	Short:         "检查环境变量、插件、配置权限与 DSN 格式（不输出凭据值）",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := config.ValidateConfigFile(config.ConfigFile); err != nil {
			return cliError(exitUsage, "[CONFIG_CORRUPT] 配置文件损坏: %s；请运行 sqltui config repair 从备份恢复（备份路径: %s.bak）: %v", config.ConfigFile, config.ConfigFile, err)
		}
		format := strings.ToLower(strings.TrimSpace(doctorFlags.format))
		if format == "" {
			format = "text"
		}
		if format != "text" && format != "json" {
			return cliError(exitUsage, "用法错误: doctor --format 只支持 text 或 json")
		}
		out := runDoctor()
		if !doctorFlags.live {
			out.Degraded = append(out.Degraded,
				"account_readonly_unverified: 未运行 doctor --live，账号写权限未校验（仍依赖会话级只读与 SQL 只读校验）")
		} else {
			ctx, cancel := probeTimeout()
			defer cancel()
			checked, skipped := 0, 0
			for _, e := range []string{"mysql", "postgres", "sqlserver", "oracle", "sqlite"} {
				p := probeReadOnlyAccount(ctx, e)
				out.AccountProbes = append(out.AccountProbes, p)
				if !p.Checked {
					skipped++
					out.Degraded = append(out.Degraded, e+": 账号只读校验跳过（"+p.Detail+"）；仍依赖会话级只读与只读 SQL 校验")
					continue
				}
				checked++
				if !p.ReadOnly {
					out.Problems = append(out.Problems, "[WARN_NOT_READONLY_ACCOUNT] "+e+": "+p.Detail)
					out.OK = false
				}
			}
			out.SessionReadOnly.AccountVerified = checked > 0 && skipped == 0
		}
		if format == "json" {
			// doctor JSON must not embed machine-local config/dsn_file state,
			// which depends on the host filesystem and is not reproducible.
			out.Config = nil
			out.DSNFile = nil
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetEscapeHTML(false)
			if err := enc.Encode(out); err != nil {
				return cliError(exitFailed, "输出失败: %v", err)
			}
			return nil
		}
		fmt.Fprintf(cmd.OutOrStdout(), "ok: %t\n", out.OK)
		for _, e := range out.Engines {
			reason := e.Reason
			if e.Available {
				reason = "available"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "engine %-12s %s\n", e.ID, reason)
		}
		for _, k := range []string{"mysql", "postgres", "sqlserver", "oracle"} {
			fmt.Fprintf(cmd.OutOrStdout(), "env %-12s %s\n", k, out.Env[k])
		}
		fmt.Fprintf(cmd.OutOrStdout(), "dsn_file set=%t exists=%t perm_ok=%t\n", out.DSNFile.Set, out.DSNFile.Exists, out.DSNFile.PermOK)
		fmt.Fprintf(cmd.OutOrStdout(), "config exists=%t perm_ok=%t plaintext_password_engines=%s\n",
			out.Config.Exists, out.Config.PermOK, strings.Join(out.Config.PlaintextEngines, ","))
		for k, v := range out.Plugins {
			fmt.Fprintf(cmd.OutOrStdout(), "plugin %-12s available=%t\n", k, v)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "plugin_manifest: %t\n", out.Manifest)
		fmt.Fprintf(cmd.OutOrStdout(), "session_readonly mode=%s account_verified=%t\n",
			out.SessionReadOnly.Mode, out.SessionReadOnly.AccountVerified)
		for _, e := range []string{"mysql", "postgres", "sqlite", "oracle", "sqlserver"} {
			fmt.Fprintf(cmd.OutOrStdout(), "session_readonly %-10s %s\n", e, out.SessionReadOnly.Engines[e])
		}
		for _, p := range out.Problems {
			fmt.Fprintf(cmd.OutOrStdout(), "problem: %s\n", p)
		}
		for _, d := range out.Degraded {
			fmt.Fprintf(cmd.OutOrStdout(), "degraded: %s\n", d)
		}
		return nil
	},
}

func runDoctor() doctorOutput {
	mode := sessionReadOnlyMode()
	enginesState := map[string]string{}
	for _, kind := range []string{"mysql", "postgres", "sqlite", "oracle"} {
		if mode == "off" {
			enginesState[kind] = "disabled"
		} else {
			enginesState[kind] = "enforced"
		}
	}
	if mode == "off" {
		enginesState["sqlserver"] = "disabled"
	} else {
		enginesState["sqlserver"] = "not_applicable"
	}
	out := doctorOutput{
		Engines:         discoverEngines(),
		Env:             map[string]string{},
		Plugins:         map[string]bool{},
		SessionReadOnly: doctorSessionReadOnly{Mode: mode, Engines: enginesState},
	}
	out.DSNFile = &doctorDSNFile{}
	out.Config = &doctorConfig{}
	if mode == "off" {
		out.Problems = append(out.Problems, SessionReadOnlyEnv+"=off：数据库会话级只读已禁用，仅剩 SQL 只读校验")
	}
	for _, kind := range []string{"mysql", "postgres", "sqlserver", "oracle"} {
		if strings.TrimSpace(os.Getenv(db.DSNEnvName(kind))) != "" || strings.TrimSpace(os.Getenv("SQLTUI_DSN_FILE")) != "" {
			out.Env[kind] = "set"
		} else {
			out.Env[kind] = "missing"
		}
	}
	if p := strings.TrimSpace(os.Getenv("SQLTUI_DSN_FILE")); p != "" {
		out.DSNFile.Set = true
		if info, err := os.Stat(p); err == nil {
			out.DSNFile.Exists = true
			out.DSNFile.Mode = info.Mode().Perm().String()
			out.DSNFile.PermOK = db.CheckFilePerm(p) == nil
			if !out.DSNFile.PermOK {
				out.Problems = append(out.Problems, "SQLTUI_DSN_FILE 权限过宽或无法检查 ACL")
			}
		} else {
			out.Problems = append(out.Problems, "SQLTUI_DSN_FILE 指向的文件不存在")
		}
	}
	if info, err := os.Stat(config.ConfigFile); err == nil {
		out.Config.Exists = true
		out.Config.Mode = info.Mode().Perm().String()
		out.Config.PermOK = runtime.GOOS == "windows" || info.Mode().Perm()&0077 == 0
		out.Config.PlaintextEngines = config.PlaintextPasswordEngines()
		if len(out.Config.PlaintextEngines) > 0 {
			out.Problems = append(out.Problems, "配置文件仍含明文密码；请迁移到环境变量/SQLTUI_DSN_FILE 并运行 sqltui config init --force")
		}
	}
	for _, kind := range []string{"oracle", "postgres", "sqlserver", "redis"} {
		ok, _ := dbmode.ExtraEngineAvailable(kind)
		out.Plugins[kind] = ok
	}
	if _, err := os.Stat(dbmode.PluginManifestPath()); err == nil {
		out.Manifest = true
	}
	out.OK = len(out.Problems) == 0
	return out
}

func init() {
	doctorCmd.Flags().StringVar(&doctorFlags.format, "format", "text", "output format: text or json")
	doctorCmd.Flags().BoolVar(&doctorFlags.live, "live", false, "also connect and probe whether the configured account is read-only")
	rootCmd.AddCommand(doctorCmd)
}
