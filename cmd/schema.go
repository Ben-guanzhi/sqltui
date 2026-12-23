package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/db"
)

type schemaCLIFlags struct {
	table                string
	sample               bool
	driver               string
	engine               string
	sqlite               string
	connectTimeout       string
	queryTimeout         string
	dsn                  string
	allowPlaintextSecret bool
	format               string
}

var schemaFlags schemaCLIFlags

type schemaTableInfo struct {
	Name    string `json:"name"`
	Comment string `json:"comment"`
	Columns int    `json:"columns"`
}

type schemaListOutput struct {
	Dialect       string            `json:"dialect"`
	Schema        string            `json:"schema"`
	Tables        []schemaTableInfo `json:"tables"`
	SchemaVersion string            `json:"schema_version"`
}

var schemaCmd = &cobra.Command{
	Use:           "schema",
	Short:         "List tables or inspect one table's columns (read-only)",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := configureTimeouts(cmd, schemaFlags.connectTimeout, schemaFlags.queryTimeout); err != nil {
			return cliError(exitUsage, "用法错误: %v", err)
		}
		fmtName := strings.ToLower(strings.TrimSpace(schemaFlags.format))
		if fmtName == "" {
			fmtName = "json"
		}
		if fmtName != "json" && fmtName != "table" {
			return cliError(exitUsage, "用法错误: schema --format 只支持 json 或 table")
		}
		conn := resolveCLIConnection(schemaFlags.driver, schemaFlags.engine, schemaFlags.sqlite, schemaFlags.dsn, schemaFlags.allowPlaintextSecret)
		be, namespace, closeFn, err := conn.connect()
		if err != nil {
			return err
		}
		defer closeFn()

		table := strings.TrimSpace(schemaFlags.table)
		if table == "" {
			if schemaFlags.sample {
				return cliError(exitRejected, "SQL 被拒绝: --sample 需要同时指定 --table <表名>")
			}
			return runSchemaList(be, namespace, fmtName)
		}
		ns := namespace
		if i := strings.Index(table, "."); i > 0 {
			ns = table[:i]
			table = table[i+1:]
		}
		return runSchemaTable(be, ns, table, schemaFlags.sample)
	},
}

func init() {
	f := schemaCmd.Flags()
	f.StringVar(&schemaFlags.table, "table", "", "table name to inspect")
	f.BoolVar(&schemaFlags.sample, "sample", false, "include the first 3 rows of the table")
	f.StringVar(&schemaFlags.driver, "driver", "", "engine id from `sqltui engines` (mysql, postgres, sqlserver, oracle, sqlite)")
	f.StringVar(&schemaFlags.engine, "engine", "", "alias for --driver")
	f.StringVar(&schemaFlags.sqlite, "sqlite", "", "SQLite database file (with --driver sqlite)")
	f.StringVar(&schemaFlags.connectTimeout, "connect-timeout", "", "connection timeout, e.g. 10s (or SQLTUI_CONNECT_TIMEOUT)")
	f.StringVar(&schemaFlags.queryTimeout, "query-timeout", "", "query timeout, e.g. 30s (or SQLTUI_QUERY_TIMEOUT)")
	f.StringVar(&schemaFlags.dsn, "dsn", "", "deprecated: use SQLTUI_DSN_<ENGINE>; will be removed in v1.0")
	f.StringVar(&schemaFlags.format, "format", "json", "output format: json or table")
	f.BoolVar(&schemaFlags.allowPlaintextSecret, "allow-plaintext-secret", false, "allow deprecated --dsn with a plaintext password")
	rootCmd.AddCommand(schemaCmd)
}

func runSchemaList(be db.Backend, namespace, fmtName string) error {
	tables, err := be.Tables(namespace)
	if err != nil {
		return classifyQueryError(err)
	}
	comments := tableComments(be, namespace)
	out := schemaListOutput{
		Dialect:       strings.ToLower(be.Kind()),
		Schema:        namespace,
		Tables:        make([]schemaTableInfo, 0, len(tables)),
		SchemaVersion: "1",
	}
	for _, name := range tables {
		cols, err := be.ColumnsMeta(namespace, name)
		if err != nil {
			return classifyQueryError(err)
		}
		out.Tables = append(out.Tables, schemaTableInfo{
			Name:    name,
			Comment: comments[name],
			Columns: len(cols),
		})
	}
	if fmtName == "table" {
		fmt.Fprintln(os.Stdout, "name\tcolumns\tcomment")
		for _, t := range out.Tables {
			fmt.Fprintf(os.Stdout, "%s\t%d\t%s\n", t.Name, t.Columns, t.Comment)
		}
		return nil
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return cliError(exitFailed, "输出失败: %v", err)
	}
	return nil
}

func runSchemaTable(be db.Backend, namespace, table string, sample bool) error {
	tables, err := be.Tables(namespace)
	if err != nil {
		return classifyQueryError(err)
	}
	found := false
	for _, name := range tables {
		if name == table {
			found = true
			break
		}
	}
	if !found {
		return cliError(exitFailed, "查询失败: 表 %q 不存在", table)
	}
	cols, err := be.ColumnsMeta(namespace, table)
	if err != nil {
		return classifyQueryError(err)
	}
	var b strings.Builder
	b.WriteString("| 字段名 | 类型 | 是否可空 | 默认值 | 注释 |\n")
	b.WriteString("|---|---|---|---|---|\n")
	for _, c := range cols {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n",
			mdCell(c.Name), mdCell(c.DataType), mdCell(c.IsNullable),
			mdCell(c.Default), mdCell(c.Comment))
	}
	if sample {
		frame, err := be.FetchTable(namespace, table, 3)
		if err != nil {
			return classifyQueryError(err)
		}
		b.WriteString("\n### 前 3 行数据\n\n")
		writeMarkdownFrame(&b, frame, "NULL")
	}
	_, _ = os.Stdout.WriteString(b.String())
	return nil
}

// writeMarkdownFrame renders a frame as a GitHub-flavoured Markdown table.
// nullText is shown for SQL NULL values (the schema sample uses NULL, the
// query table output uses NULL as well).
func writeMarkdownFrame(b *strings.Builder, f *data.Frame, nullText string) {
	if f == nil || f.NumCols() == 0 {
		b.WriteString("(无列)\n")
		return
	}
	b.WriteString("|")
	for _, c := range f.Columns {
		fmt.Fprintf(b, " %s |", mdCell(c.Name))
	}
	b.WriteString("\n|")
	for range f.Columns {
		b.WriteString("---|")
	}
	b.WriteString("\n")
	for r := 0; r < f.NumRows(); r++ {
		b.WriteString("|")
		for c := 0; c < f.NumCols(); c++ {
			v := f.Cell(r, c)
			text := nullText
			if v != nil {
				text = f.CellString(r, c)
			}
			fmt.Fprintf(b, " %s |", mdCell(text))
		}
		b.WriteString("\n")
	}
}

// mdCell escapes a value for a single Markdown table cell.
func mdCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	return s
}
