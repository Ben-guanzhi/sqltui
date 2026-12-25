package cmd

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/data"
	"github.com/LinPr/sqltui/internal/guard"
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
	strict               bool
	deterministic        bool
	profile              string
	slowQueryMs          int
	allowExpensive       bool
	maxScanRows          int
	redact               string
	allowWrite           bool
	allowDDL             bool
}

var queryFlags queryCLIFlags

const (
	defaultQueryMaxRows = 200
	hardQueryMaxRows    = 1000
	defaultMaxCellBytes = 1 << 20
	defaultMaxColumns   = 1000
)

type queryTiming struct {
	ConnectMs   int64 `json:"connect_ms"`
	ExecuteMs   int64 `json:"execute_ms"`
	SerializeMs int64 `json:"serialize_ms"`
	TotalMs     int64 `json:"total_ms"`
}

type queryOutput struct {
	Columns         []string     `json:"columns"`
	Rows            [][]any      `json:"rows"`
	RowCount        int          `json:"row_count"`
	Truncated       bool         `json:"truncated"`
	ElapsedMs       int64        `json:"elapsed_ms"`
	SchemaVersion   string       `json:"schema_version"`
	SuggestedAction string       `json:"suggested_action,omitempty"`
	Warnings        []string     `json:"warnings,omitempty"`
	Timing          *queryTiming `json:"timing,omitempty"`
	BytesEstimate   int          `json:"bytes_estimate,omitempty"`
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
		if strings.TrimSpace(queryFlags.redact) == "" {
			queryFlags.redact = guard.PolicyMode()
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
		conn.policy = policyFromFlags(queryFlags.allowWrite, queryFlags.allowDDL)
		if err := validateSQLPolicyFor(conn.engine, sqlText, conn.policy); err != nil {
			return err
		}
		// Read-only checks (determinism, pagination, cost) describe queries;
		// writes are gated by their policy instead — cost only falls back to a
		// plan scan for statements that still produce one (SQLite UPDATE).
		if conn.policy == readonly.PolicyReadOnly {
			if isUnstablePagination(sqlText) {
				return cliError(exitRejected, "[UNSTABLE_PAGINATION] 分页查询缺少 ORDER BY，请补 ORDER BY <唯一键> 后再执行")
			}
			if queryFlags.strict {
				for _, w := range deterministicWarnings(sqlText) {
					switch w {
					case "[NONDETERMINISTIC_ORDER]":
						return cliError(exitRejected, "[NONDETERMINISTIC_ORDER] --strict 要求 SELECT 带 ORDER BY")
					case "[VOLATILE_FUNCTION]":
						return cliError(exitRejected, "[VOLATILE_FUNCTION] --strict 拒绝易变函数，请改用确定性表达式或去掉 --strict")
					}
				}
			}
		}
		if queryFlags.profile != "" {
			if f, err := os.Create(queryFlags.profile); err == nil {
				_ = pprof.StartCPUProfile(f)
				defer func() { pprof.StopCPUProfile(); _ = f.Close() }()
			} else {
				return cliError(exitUsage, "用法错误: 无法创建 profile 文件: %v", err)
			}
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

		connectStart := time.Now()
		be, namespace, closeFn, err := conn.connect()
		connectMs := time.Since(connectStart).Milliseconds()
		if err != nil {
			return err
		}
		defer closeFn()
		if queryFlags.deterministic && hasFrom(sqlText) && !hasOrderBy(sqlText) {
			tbl := tableFromSQL(sqlText)
			if tbl == "" {
				return cliError(exitFailed, "[NO_PRIMARY_KEY] 无法识别 FROM 表名，无法自动补稳定排序")
			}
			pks, pkErr := be.PrimaryKeys(namespace, tbl)
			if pkErr != nil || len(pks) == 0 {
				return cliError(exitFailed, "[NO_PRIMARY_KEY] 表 %s 无主键，无法自动补稳定排序", tbl)
			}
			sqlText = addOrderBy(sqlText, pks)
		}

		if err := enforceCostGuard(be, conn.engine, sqlText, queryFlags.maxScanRows, queryFlags.allowExpensive); err != nil {
			return err
		}
		start := time.Now()
		res, err := guard.ExecuteGuardedPolicy(context.Background(), be, conn.engine, sqlText, conn.policy)
		elapsedMs := time.Since(start).Milliseconds()
		if err != nil {
			return classifyQueryError(err)
		}
		// A DML/DDL statement returns rows-affected instead of a row set.
		if res.Frame == nil {
			if res.Exec != nil {
				return writeExecOutput(format, res.Exec.RowsAffected, elapsedMs)
			}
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

		cols := dedupeColumnNames(frame.ColumnNames())
		warnings := deterministicWarnings(sqlText)
		warnings = append(warnings, sessionReadOnlyWarnings(be)...)
		if queryFlags.slowQueryMs > 0 && elapsedMs > int64(queryFlags.slowQueryMs) {
			warnings = append(warnings, "[SLOW_QUERY]")
		}
		out := queryOutput{
			Columns:       cols,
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
				row[c] = normalizeCell(frame.Cell(r, c), &warnings)
			}
			out.Rows = append(out.Rows, row)
		}
		piiWarnings, redactedRows := guard.RedactRows(cols, out.Rows, queryFlags.redact)
		out.Rows = redactedRows
		warnings = append(warnings, piiWarnings...)
		if len(warnings) > 0 {
			out.Warnings = warnings
		}
		if !history.Disabled() {
			if p, err := history.DefaultPath(); err == nil {
				_ = history.Append(p, history.Entry{
					Driver: conn.engine, SQL: sqlText, RowCount: out.RowCount,
					Truncated: out.Truncated, ElapsedMs: out.ElapsedMs, OK: true,
				})
			}
		}

		displayFrame := frame
		if queryFlags.redact == "pii" && len(out.Rows) > 0 {
			colsData := make([]data.Column, len(cols))
			for c := range cols {
				vals := make([]any, len(out.Rows))
				for r := range out.Rows {
					if c < len(out.Rows[r]) {
						vals[r] = out.Rows[r][c]
					}
				}
				colsData[c] = data.NewColumn(cols[c], data.TypeString, vals)
			}
			displayFrame = &data.Frame{Columns: colsData}
		}
		if format == "table" {
			return writeQueryTable(displayFrame, show, out)
		}
		if format == "csv" {
			writeQueryCSV(displayFrame, show)
			return nil
		}
		if format == "ndjson" {
			writeQueryNDJSON(out.Columns, out.Rows)
			return nil
		}
		serStart := time.Now()
		raw, err := json.Marshal(out)
		serMs := time.Since(serStart).Milliseconds()
		if err != nil {
			return cliError(exitFailed, "输出失败: %v", err)
		}
		out.BytesEstimate = len(raw)
		out.Timing = &queryTiming{ConnectMs: connectMs, ExecuteMs: elapsedMs, SerializeMs: serMs, TotalMs: connectMs + elapsedMs + serMs}
		raw, err = json.Marshal(out)
		if err != nil {
			return cliError(exitFailed, "输出失败: %v", err)
		}
		if err := writeOutput(os.Stdout, append(raw, '\n')); err != nil {
			return err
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
	f.StringVar(&queryFlags.dsn, "dsn", "", "deprecated: use SQLTUI_DSN_<ENGINE>; will be removed in v1.0")
	f.BoolVar(&queryFlags.allowPlaintextSecret, "allow-plaintext-secret", false, "allow deprecated --dsn with a plaintext password")
	f.IntVar(&queryFlags.maxCellBytes, "max-cell-bytes", defaultMaxCellBytes, "maximum bytes per cell value (default 1 MiB)")
	f.IntVar(&queryFlags.maxColumns, "max-columns", defaultMaxColumns, "maximum number of result columns")
	f.BoolVar(&queryFlags.strict, "strict", false, "upgrade determinism warnings to errors")
	f.BoolVar(&queryFlags.deterministic, "deterministic", false, "append primary-key ORDER BY when missing")
	f.StringVar(&queryFlags.profile, "profile", "", "write CPU/heap profile to this path (offline, disabled by default)")
	f.IntVar(&queryFlags.slowQueryMs, "slow-query-ms", 1000, "mark query slow when execute_ms exceeds this threshold")
	f.BoolVar(&queryFlags.allowExpensive, "allow-expensive", false, "allow queries exceeding the per-engine cost guard")
	f.IntVar(&queryFlags.maxScanRows, "max-scan-rows", 10000, "SQLite fallback row limit for full table scans")
	f.StringVar(&queryFlags.redact, "redact", "", "PII handling: off, pii (default: detect and warn only)")
	f.BoolVar(&queryFlags.allowWrite, "allow-write", false, "allow DML statements (INSERT/UPDATE/DELETE/REPLACE); disables the database read-only session")
	f.BoolVar(&queryFlags.allowDDL, "allow-ddl", false, "allow schema statements (CREATE/ALTER/DROP/TRUNCATE) in addition to DML")
	rootCmd.AddCommand(queryCmd)
}

func dedupeColumnNames(names []string) []string {
	used := map[string]bool{}
	out := make([]string, len(names))
	for i, name := range names {
		if name == "" {
			name = "column"
		}
		base := name
		dup := used[name]
		// dbcore disambiguates duplicates with _2, _3...; CLI contract uses _1.
		if cut := strings.LastIndex(name, "_"); cut > 0 {
			if n, err := strconv.Atoi(name[cut+1:]); err == nil && n >= 2 {
				if b := name[:cut]; used[b] {
					base = b
					dup = true
				}
			}
		}
		key := name
		if dup {
			for n := 1; ; n++ {
				cand := fmt.Sprintf("%s_%d", base, n)
				if !used[cand] {
					key = cand
					break
				}
			}
		}
		used[key] = true
		out[i] = key
	}
	return out
}

func normalizeCell(v any, warnings *[]string) any {
	add := func(s string) {
		for _, x := range *warnings {
			if x == s {
				return
			}
		}
		*warnings = append(*warnings, s)
	}
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			add("non-finite float coerced to null")
			return nil
		}
		// Correct binary floating artifacts (e.g. 0.1+0.2) by formatting
		// to 15 significant digits; only converts when it changes the shortest
		// representation, and always records a warning.
		short := strconv.FormatFloat(x, 'g', -1, 64)
		fixed := strconv.FormatFloat(x, 'g', 15, 64)
		if fixed != short {
			add("float rounded to 15 significant digits (decimal-safe)")
			return fixed
		}
		return x
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			add("non-finite float coerced to null")
			return nil
		}
		return x
	case int64:
		if x > 1<<53 || x < -(1<<53) {
			add("integer > 2^53 encoded as string")
			return strconv.FormatInt(x, 10)
		}
		return x
	case uint64:
		if x > 1<<53 {
			add("integer > 2^53 encoded as string")
			return strconv.FormatUint(x, 10)
		}
		return x
	case []byte:
		add("binary column encoded as base64")
		return base64.StdEncoding.EncodeToString(x)
	case time.Time:
		if x.Location() != time.UTC {
			add("timestamp normalized to UTC RFC3339")
		}
		return x.UTC().Format(time.RFC3339Nano)
	default:
		return v
	}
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

func writeQueryTable(frame *data.Frame, show int, out queryOutput) error {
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
	return writeOutputString(os.Stdout, b.String())
}

var (
	reSystemCatalog = regexp.MustCompile(`(?i)\b(information_schema|pg_catalog|performance_schema|sqlite_master|sqlite_schema|sqlite_temp_master)\b|(?:^|[^a-zA-Z0-9_])["` + "`" + `]?(mysql|sys)["` + "`" + `]?\s*\.`)
)

// policyFromFlags maps --allow-write/--allow-ddl onto the validator policy.
// Both flags give PolicyDDL (a caller who may write DDL may also write DML).
func policyFromFlags(allowWrite, allowDDL bool) readonly.Policy {
	switch {
	case allowDDL:
		return readonly.PolicyDDL
	case allowWrite:
		return readonly.PolicyWrite
	}
	return readonly.PolicyReadOnly
}

// hintForPolicy is the agent-facing hint attached to a [SQL_REJECTED]
// response: it tells the caller which explicit flag (if any) would widen the
// statement class, and that file/RCE-class denials are never widenable.
func hintForPolicy(p readonly.Policy) string {
	switch p {
	case readonly.PolicyWrite:
		return "结构变更需 --allow-ddl；文件/程序访问、权限类拒绝不可放行"
	case readonly.PolicyDDL:
		return "文件/程序访问、权限类拒绝不可放行"
	}
	return "改写为只读 SQL（或用 --allow-write/--allow-ddl 显式放行）"
}

// validateReadOnlySQL enforces the headless CLI contract using the
// dialect-aware readonly validator (defaulting to MySQL for legacy callers).
func validateReadOnlySQL(stmt string) error {
	return validateReadOnlySQLFor("mysql", stmt)
}

func validateReadOnlySQLFor(dialect, stmt string) error {
	return validateSQLPolicyFor(dialect, stmt, readonly.PolicyReadOnly)
}

// validateSQLPolicyFor is validateReadOnlySQLFor under an explicit policy:
// structural checks and the system-catalog guard always run, then the
// statement class gate follows the policy. Rejections carry the same
// [SQL_REJECTED]-style exit code 2 as before.
func validateSQLPolicyFor(dialect, stmt string, policy readonly.Policy) error {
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
	if err := readonly.ValidateStmt(dialect, stmt, policy); err != nil {
		return cliError(exitRejected, "SQL 被拒绝: %v；改写建议: %s", err, hintForPolicy(policy))
	}
	return nil
}

// writeExecOutput reports rows-affected for a DML/DDL statement (no row set).
// json/ndjson emit an object shaped like queryOutput with rows_affected so
// agents parse it with the same schema; csv/table render one column of values.
func writeExecOutput(format string, rowsAffected, elapsedMs int64) error {
	switch format {
	case "csv":
		fmt.Printf("rows_affected\n%d\n", rowsAffected)
		return nil
	case "table":
		fmt.Printf("rows_affected: %d (%dms)\n", rowsAffected, elapsedMs)
		return nil
	}
	p := queryOutput{
		Columns: []string{}, Rows: [][]any{}, RowCount: 0, Truncated: false,
		ElapsedMs: elapsedMs, SchemaVersion: "1",
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		queryOutput
		RowsAffected int64 `json:"rows_affected"`
	}{p, rowsAffected}); err != nil {
		return err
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
