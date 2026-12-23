package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var dialectprobeFlags struct {
	engine  string
	feature string
	sqlite  string
}

var dialectprobeCmd = &cobra.Command{
	Use:           "dialectprobe",
	Short:         "对真实数据库执行只读能力探针并缓存结果",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		engine := normalizeDriverName(dialectprobeFlags.engine)
		if engine == "" {
			engine = strings.ToLower(strings.TrimSpace(dialectprobeFlags.engine))
		}
		if _, ok := dialectMatrix[engine]; !ok {
			return cliError(exitUsage, "用法错误: 未知引擎 %q", dialectprobeFlags.engine)
		}
		feature := strings.ToLower(strings.TrimSpace(dialectprobeFlags.feature))
		if feature == "" {
			return cliError(exitUsage, "用法错误: 请通过 --feature 指定特性（cte/window/limit_offset）")
		}
		conn := cliConnection{engine: engine, sqlite: dialectprobeFlags.sqlite}
		if engine == "sqlite" && strings.TrimSpace(dialectprobeFlags.sqlite) == "" {
			return cliError(exitUsage, "用法错误: SQLite 探针需要通过 --sqlite 指定已存在的数据库文件")
		}
		be, _, closeFn, err := conn.connect()
		if err != nil {
			return cliError(exitFailed, "[UNREACHABLE] 无法连接 %s，未写入任何猜测值: %v", engine, err)
		}
		defer closeFn()
		var sqlText string
		switch feature {
		case "cte":
			sqlText = "WITH t AS (SELECT 1 AS x) SELECT x FROM t"
			if engine == "oracle" {
				sqlText = "WITH t AS (SELECT 1 AS x FROM dual) SELECT x FROM t"
			}
		case "window":
			sqlText = "SELECT ROW_NUMBER() OVER (ORDER BY 1) AS rn"
			if engine == "oracle" {
				sqlText = "SELECT ROW_NUMBER() OVER (ORDER BY 1) AS rn FROM dual"
			}
			if engine == "sqlserver" {
				sqlText = "SELECT ROW_NUMBER() OVER (ORDER BY (SELECT NULL)) AS rn"
			}
			if engine == "mysql" {
				sqlText = "SELECT ROW_NUMBER() OVER (ORDER BY 1+0) AS rn"
			}
		case "limit_offset":
			switch engine {
			case "sqlserver":
				sqlText = "SELECT TOP 1 1"
			case "oracle":
				sqlText = "SELECT 1 FROM dual FETCH FIRST 1 ROWS ONLY"
			default:
				sqlText = "SELECT 1 LIMIT 1"
			}
		default:
			return cliError(exitUsage, "用法错误: 不支持的 feature %q", feature)
		}
		_, err = be.Run(sqlText)
		supported := err == nil
		out := map[string]any{
			"engine": engine, "feature": feature, "supported": supported,
			"probed_at": time.Now().UTC().Format(time.RFC3339),
		}
		if err != nil {
			out["error"] = err.Error()
		}
		probeErr := probeError(err)
		if cerr := cacheDialectProbe(engine, feature, supported, probeErr); cerr != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: cache write failed: %v\n", cerr)
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetEscapeHTML(false)
		return enc.Encode(out)
	},
}

func probeError(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func cacheDialectProbe(engine, feature string, supported bool, probeErr string) error {
	dir := filepath.Join("testdata", "dialects")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, engine+".json")
	data := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &data)
	}
	feats, _ := data["features"].(map[string]any)
	if feats == nil {
		feats = map[string]any{}
	}
	errsMap, _ := data["errors"].(map[string]any)
	if errsMap == nil {
		errsMap = map[string]any{}
	}
	data["errors"] = errsMap
	feats[feature] = supported
	data["engine"] = engine
	data["features"] = feats
	data["probed_at"] = time.Now().UTC().Format(time.RFC3339)
	if probeErr != "" {
		errsMap[feature] = probeErr
	} else {
		delete(errsMap, feature)
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0644)
}

func init() {
	dialectprobeCmd.Flags().StringVar(&dialectprobeFlags.engine, "engine", "", "engine kind")
	dialectprobeCmd.Flags().StringVar(&dialectprobeFlags.feature, "feature", "", "feature: cte, window, limit_offset")
	dialectprobeCmd.Flags().StringVar(&dialectprobeFlags.sqlite, "sqlite", "", "SQLite database file path")
	rootCmd.AddCommand(dialectprobeCmd)
}
