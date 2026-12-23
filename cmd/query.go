package cmd

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/history"
	"github.com/LinPr/sqltui/internal/readonly"
)

type queryCLIFlags struct {
	sql                  string
	sqlFile              string
	maxRows              int
	format               string
	driver               string
	engine               string
	sqlite               string
	readonly             bool
	connectTimeout       string
	queryTimeout         string
	dsn                  string
	allowPlaintextSecret bool
	maxCellBytes         int
	maxColumns           int
}

var queryFlags queryCLIFlags

const (
	defaultQueryMaxRows = 200
	hardQueryMaxRows    = 1000
	defaultMaxCellBytes = 1 << 20
	defaultMaxColumns   = 1000
)

type queryOutput struct {
	Columns         []string `json:"columns"`
	Rows            [][]any  `json:"rows"`
	RowCount        int      `json:"row_count"`
	Truncated       bool     `json:"truncated"`
	ElapsedMs       int64    `json:"elapsed_ms"`
	SchemaVersion   string   `json:"schema_version"`
	SuggestedAction string   `json:"suggested_action,omitempty"`
}

var queryCmd = &cobra.Command{
	Use:   "query",
	Short: "执行只读 SQL（供 agent 调用）",
	Long: `执行一条只读 SQL 并返回结果。
只能执行 SELECT / WITH ... SELECT / EXPLAIN / SHOW / DESCRIBE。
一次只能执行一条语句，结尾不要带分号。
退出码:
  0 成功   1 用法错误   2 SQL 被拒绝   3 查询失败   4 查询超时`,
	Example: `  # 查询订单总数
  sqltui query --sql "SELECT count(*) FROM orders"
  # 限制返回行数（默认 200，上限 1000）
  sqltui query --sql "SELECT * FROM orders" --max-rows 50
  # 长 SQL 从 stdin 读，避免 shell 转义问题
  sqltui query --sql - < query.sql`,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := configureTimeouts(cmd, queryFlags.connectTimeout, queryFlags.queryTimeout); err != nil {
			return cliError(exitUsage, "用法错误: %v", err)
		}
		if queryFlags.sqlFile != "" && strings.TrimSpace(queryFlags.sql) != "" {
			return cliError(exitUsage, "用法错误: --sql 与 --sql-file 不能同时使用")
		}
		sqlText := strings.TrimSpace(queryFlags.sql)
		if queryFlags.sqlFile != "" {
			if info, statErr := os.Stat(queryFlags.sqlFile); statErr == nil && info.Size() > 1<<20 {
				return cliError(exitUsage, "用法错误: --sql-file 超过 1 MiB 上限")
			}
			raw, err := os.ReadFile(queryFlags.sqlFile)
			if err != nil {
				return cliError(exitUsage, "用法错误: 读取 --sql-file 失败: %v", err)
			}
			sqlText = strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
		} else if sqlText == "" {
			return cliError(exitUsage, "用法错误: 请通过 --sql 或 --sql-file 提供 SQL（--sql - 从 stdin 读取）")
		}
		if sqlText == "-" {
			raw, err := io.ReadAll(os.Stdin)
			if err != nil {
				return cliError(exitUsage, "用法错误: 读取 stdin 失败: %v", err)
			}
			sqlText = strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
		}
		conn := resolveCLIConnection(queryFlags.driver, queryFlags.engine, queryFlags.sqlite, queryFlags.dsn, queryFlags.allowPlaintextSecret)
		if err := validateReadOnlySQLFor(conn.engine, sqlText); err != nil {
			return err
		}
		format := strings.ToLower(strings.TrimSpace(queryFlags.format))
		if format == "" {
			format = "json"
		}
		switch format {
		case "json", "ndjson", "csv", "table":
		default:
			return cliError(exitUsage, "用法错误: --format 只支持 json、ndjson、csv 或 table")
		}

		maxRows := queryFlags.maxRows
		if !cmd.Flags().Changed("max-rows") {
			if v := strings.TrimSpace(os.Getenv("SQLTUI_MAX_ROWS")); v != "" {
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					maxRows = n
				}
			}
		}
		if maxRows <= 0 {
			maxRows = defaultQueryMaxRows
		}
		if maxRows > hardQueryMaxRows {
			maxRows = hardQueryMaxRows
		}

		be, _, closeFn, err := conn.connect()
		if err != nil {
			return err
		}
		defer closeFn()

		start := time.Now()
		res, err := be.Run(sqlText)
		elapsedMs := time.Since(start).Milliseconds()
		if err != nil {
			return classifyQueryError(err)
		}
		if res.Frame == nil {
			return cliError(exitFailed, "查询失败: 语句未返回结果集")
		}

		frame := res.Frame
		available := frame.NumRows()
		truncated := res.Truncated || frame.Truncated || available > maxRows
		show := available
		if show > maxRows {
			show = maxRows
		}

		if queryFlags.maxColumns > 0 && frame.NumCols() > queryFlags.maxColumns {
			return cliError(exitFailed, "[TOO_MANY_COLUMNS] 结果列数 %d 超过上限 %d", frame.NumCols(), queryFlags.maxColumns)
		}
		if queryFlags.maxCellBytes > 0 {
			for r := 0; r < show; r++ {
				for c := 0; c < frame.NumCols(); c++ {
					v := frame.Cell(r, c)
					sz := 0
					switch x := v.(type) {
					case string:
						sz = len(x)
					case []byte:
						sz = len(x)
					}
					if sz > queryFlags.maxCellBytes {
						return cliError(exitFailed, "[CELL_TOO_LARGE] 单元格大小 %d 超过上限 %d", sz, queryFlags.maxCellBytes)
					}
				}
			}
		}

		out := queryOutput{
			Columns:       frame.ColumnNames(),
			Rows:          make([][]any, 0, show),
			RowCount:      show,
			Truncated:     truncated,
			ElapsedMs:     elapsedMs,
			SchemaVersion: "1",
		}
		if truncated {
			out.SuggestedAction = "提高 --max-rows（上限 1000）或改写 SQL 缩小结果集"
		}
		for r := 0; r < show; r++ {
			row := make([]any, frame.NumCols())
			for c := 0; c < frame.NumCols(); c++ {
				row[c] = frame.Cell(r, c)
			}
			out.Rows = append(out.Rows, row)
		}
		if !history.Disabled() {
			if p, err := history.DefaultPath(); err == nil {
				_ = history.Append(p, history.Entry{
					Driver: conn.engine, SQL: sqlText, RowCount: out.RowCount,
					Truncated: out.Truncated, ElapsedMs: out.ElapsedMs, OK: true,
				})
			}
		}

		if format == "table" {
			writeQueryTable(frame, show, out)
			return nil
		}
		if format == "csv" {
			writeQueryCSV(frame, show)
			return nil
		}
		if format == "ndjson" {
			writeQueryNDJSON(out.Columns, out.Rows)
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
	f := queryCmd.Flags()
	f.StringVar(&queryFlags.sql, "sql", "", "single read-only SQL statement")
	f.StringVar(&queryFlags.sqlFile, "sql-file", "", "read SQL from file (mutually exclusive with --sql)")
	f.IntVar(&queryFlags.maxRows, "max-rows", defaultQueryMaxRows, "maximum rows to return (default 200 or SQLTUI_MAX_ROWS, max 1000)")
	f.StringVar(&queryFlags.format, "format", "json", "output format: json, ndjson, csv or table")
	f.BoolVar(&queryFlags.readonly, "readonly", false, "enforce read-only SQL mode (default behavior is already read-only)")
	f.StringVar(&queryFlags.driver, "driver", "", "engine id from `sqltui engines` (mysql, postgres, sqlserver, oracle, sqlite)")
	f.StringVar(&queryFlags.engine, "engine", "", "alias for --driver")
	f.StringVar(&queryFlags.sqlite, "sqlite", "", "SQLite database file (with --driver sqlite)")
	f.StringVar(&queryFlags.connectTimeout, "connect-timeout", "", "connection timeout, e.g. 10s (or SQLTUI_CONNECT_TIMEOUT)")
	f.StringVar(&queryFlags.queryTimeout, "query-timeout", "", "query timeout, e.g. 30s (or SQLTUI_QUERY_TIMEOUT)")
	f.StringVar(&queryFlags.dsn, "dsn", "", "deprecated: connection string; use SQLTUI_DSN_<ENGINE> instead")
	f.BoolVar(&queryFlags.allowPlaintextSecret, "allow-plaintext-secret", false, "allow deprecated --dsn with a plaintext password")
	f.IntVar(&queryFlags.maxCellBytes, "max-cell-bytes", defaultMaxCellBytes, "maximum bytes per cell value (default 1 MiB)")
	f.IntVar(&queryFlags.maxColumns, "max-columns", defaultMaxColumns, "maximum number of result columns")
	rootCmd.AddCommand(queryCmd)
}

func writeQueryCSV(frame *data.Frame, show int) {
	w := csv.NewWriter(os.Stdout)
	_ = w.Write(frame.ColumnNames())
	for r := 0; r < show; r++ {
		rec := make([]string, frame.NumCols())
		for c := 0; c < frame.NumCols(); c++ {
			if v := frame.Cell(r, c); v != nil {
				rec[c] = frame.CellString(r, c)
			}
		}
		_ = w.Write(rec)
	}
	w.Flush()
}

func writeQueryNDJSON(cols []string, rows [][]any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	for _, row := range rows {
		obj := make(map[string]any, len(cols))
		for i, name := range cols {
			if i < len(row) {
				obj[name] = row[i]
			}
		}
		_ = enc.Encode(obj)
	}
}

func writeQueryTable(frame *data.Frame, show int, out queryOutput) {
	var b strings.Builder
	if frame.NumCols() == 0 {
		b.WriteString("(无列)\n")
	} else {
		b.WriteString("|")
		for _, c := range frame.Columns {
			fmt.Fprintf(&b, " %s |", mdCell(c.Name))
		}
		b.WriteString("\n|")
		for range frame.Columns {
			b.WriteString("---|")
		}
		b.WriteString("\n")
		for r := 0; r < show; r++ {
			b.WriteString("|")
			for c := 0; c < frame.NumCols(); c++ {
				v := frame.Cell(r, c)
				text := "NULL"
				if v != nil {
					text = frame.CellString(r, c)
				}
				fmt.Fprintf(&b, " %s |", mdCell(text))
			}
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "\nrow_count: %d | truncated: %t | elapsed_ms: %d\n",
		out.RowCount, out.Truncated, out.ElapsedMs)
	_, _ = os.Stdout.WriteString(b.String())
}

var (
	reForbiddenKeyword = regexp.MustCompile(`(?i)\b(insert|update|delete|drop|alter|create|truncate|merge|replace|grant|revoke|call|exec|execute|set|use|attach|detach|vacuum|reindex|analyze|returning|into|outfile|dumpfile|load_file|lock|unlock|rename|commit|rollback|savepoint|prepare|deallocate)\b`)
	reSystemCatalog    = regexp.MustCompile(`(?i)\b(information_schema|pg_catalog|performance_schema|sqlite_master|sqlite_schema|sqlite_temp_master)\b|(?:^|[^a-zA-Z0-9_])["` + "`" + `]?(mysql|sys)["` + "`" + `]?\s*\.`)
	reLeadingWord      = regexp.MustCompile(`^\s*([a-zA-Z]+)`)
)

// validateReadOnlySQL enforces the headless CLI contract using the
// dialect-aware readonly validator (defaulting to MySQL for legacy callers).
func validateReadOnlySQL(stmt string) error {
	return validateReadOnlySQLFor("mysql", stmt)
}

func validateReadOnlySQLFor(dialect, stmt string) error {
	if strings.TrimSpace(stmt) == "" {
		return cliError(exitRejected, "SQL 被拒绝: SQL 不能为空")
	}
	clean, hasSemicolon := sanitizeSQL(stmt)
	if hasSemicolon {
		return cliError(exitRejected, "SQL 被拒绝: 一次只能执行一条 SQL，且结尾不要写分号")
	}
	if cat := reSystemCatalog.FindString(clean); cat != "" {
		return cliError(exitRejected, "SQL 被拒绝: 禁止查询系统目录 %q，请使用 sqltui schema 查看结构；改写建议: 用 sqltui schema --driver <kind> 查看表结构", strings.TrimSpace(cat))
	}
	if err := readonly.Validate(dialect, stmt); err != nil {
		return cliError(exitRejected, "SQL 被拒绝: %v；改写建议: 仅使用只读 SELECT/WITH/EXPLAIN/SHOW/DESCRIBE", err)
	}
	return nil
}

// sanitizeSQL removes comments and blanks single-quoted string literals so the
// keyword guard does not trip on string contents, while reporting any
// semicolon outside literals/comments.
func sanitizeSQL(sql string) (string, bool) {
	var b strings.Builder
	b.Grow(len(sql))
	hasSemicolon := false
	i, n := 0, len(sql)
	for i < n {
		c := sql[i]
		switch {
		case c == '\'':
			i++
			for i < n {
				if sql[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if sql[i] == '\'' {
					if i+1 < n && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteByte(' ')
		case c == '"' || c == '`':
			quote := c
			b.WriteByte(c)
			i++
			for i < n {
				if sql[i] == quote {
					if i+1 < n && sql[i+1] == quote {
						b.WriteByte(sql[i])
						b.WriteByte(sql[i+1])
						i += 2
						continue
					}
					b.WriteByte(quote)
					i++
					break
				}
				b.WriteByte(sql[i])
				i++
			}
		case c == '-' && i+1 < n && sql[i+1] == '-':
			i += 2
			for i < n && sql[i] != '\n' {
				i++
			}
			b.WriteByte(' ')
		case c == '#':
			i++
			for i < n && sql[i] != '\n' {
				i++
			}
			b.WriteByte(' ')
		case c == '/' && i+1 < n && sql[i+1] == '*':
			i += 2
			for i+1 < n && !(sql[i] == '*' && sql[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			b.WriteByte(' ')
		case c == ';':
			hasSemicolon = true
			i++
			b.WriteByte(' ')
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), hasSemicolon
}
