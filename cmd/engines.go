package cmd

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/ui/dbmode"
)

// EngineInfo is one row of `sqltui engines` output. JSON field names and
// order are part of the agent-facing contract; do not rename or reorder.
type EngineInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Dialect   string `json:"dialect,omitempty"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type enginesOutput struct {
	Engines []EngineInfo `json:"engines"`
}

type enginesCLIFlags struct {
	format string
}

var enginesFlags enginesCLIFlags

var enginesCmd = &cobra.Command{
	Use:           "engines",
	Short:         "发现可用数据库引擎（供 agent 调用）",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		format := strings.ToLower(strings.TrimSpace(enginesFlags.format))
		if format == "" {
			format = "json"
		}
		if format != "json" && format != "table" {
			return cliError(exitUsage, "用法错误: --format 只支持 json 或 table")
		}
		out := enginesOutput{Engines: discoverEngines()}
		if format == "table" {
			fmt.Fprintln(os.Stdout, "| id | kind | available | reason |")
			fmt.Fprintln(os.Stdout, "|---|---|---|---|")
			for _, e := range out.Engines {
				reason := e.Reason
				if reason == "" {
					reason = "-"
				}
				fmt.Fprintf(os.Stdout, "| %s | %s | %t | %s |\n", e.ID, e.Kind, e.Available, reason)
			}
			return nil
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			return cliError(exitFailed, "输出失败: %v", err)
		}
		return nil
	},
}

func init() {
	enginesCmd.Flags().StringVar(&enginesFlags.format, "format", "json", "output format: json or table")
	rootCmd.AddCommand(enginesCmd)
}

// driverRegistered reports whether a database/sql driver is linked into this
// binary. It prevents engines from advertising an engine whose driver import
// was omitted (the same failure mode as sql: unknown driver "oracle").
func driverRegistered(name string) bool {
	for _, d := range sql.Drivers() {
		if d == name {
			return true
		}
	}
	return false
}

func sqlEngine(id, name, driverName string) EngineInfo {
	e := EngineInfo{
		ID: id, Name: name, Kind: "sql",
		Dialect: id, Available: true,
	}
	if driverRegistered(driverName) {
		return e
	}
	// The database/sql driver is not linked, but the engine may still dial
	// through a process plugin or the extra_engines build: report the route
	// the query command actually takes, not just the registry.
	if available, _ := dbmode.ExtraEngineAvailable(id); available {
		return e
	}
	e.Available = false
	e.Reason = "plugin_missing"
	return e
}

// kvEngine reports a key-value engine's availability through the same plugin
// route it dials with; it never has a database/sql driver.
func kvEngine(id, name string) EngineInfo {
	e := EngineInfo{ID: id, Name: name, Kind: "kv"}
	e.Available, e.Reason = dbmode.ExtraEngineAvailable(id)
	return e
}

func discoverEngines() []EngineInfo {
	entries := []EngineInfo{
		sqlEngine("mysql", "MySQL", db.DriverMySQL),
		sqlEngine("postgres", "PostgreSQL", db.DriverPostgres),
		sqlEngine("sqlserver", "SQL Server", db.DriverSQLServer),
		sqlEngine("oracle", "Oracle", db.DriverOracle),
		sqlEngine("sqlite", "SQLite", db.DriverSQLite),
		kvEngine("redis", "Redis"),
		{ID: "openobserve", Name: "OpenObserve", Kind: "http", Available: true},
	}
	known := map[string]bool{}
	for i := range entries {
		known[entries[i].ID] = true
	}
	for _, kind := range dbmode.PluginKinds() {
		kind = strings.ToLower(kind)
		if kind == "" || known[kind] {
			continue
		}
		known[kind] = true
		entries = append(entries, EngineInfo{
			ID:        kind,
			Name:      kind,
			Kind:      "sql",
			Available: true,
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		order := func(id string) int {
			switch id {
			case "mysql":
				return 0
			case "postgres":
				return 1
			case "sqlserver":
				return 2
			case "oracle":
				return 3
			case "sqlite":
				return 4
			case "redis":
				return 5
			case "openobserve":
				return 6
			}
			return 10
		}
		return order(entries[i].ID) < order(entries[j].ID)
	})
	return entries
}
