package cmd

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/guard"
	"github.com/LinPr/sqltui/internal/readonly"
)

type sessionFlagsT struct {
	driver               string
	engine               string
	sqlite               string
	dsn                  string
	allowPlaintextSecret bool
	connectTimeout       string
	queryTimeout         string
	timeout              string
	sessionTimeout       string
	maxConsecutiveErrors int
	maxRows              int
	format               string
	redact               string
	allowWrite           bool
	allowDDL             bool
}

var sessionFlags sessionFlagsT

type sessionTxBackend interface {
	BeginTx(ctx context.Context) (*sql.Tx, error)
	ExecInTx(ctx context.Context, tx *sql.Tx, stmt string) (db.Result, error)
}

// runStatementWithTimeout executes one statement with an optional per-statement
// deadline for backends without a snapshot transaction. db.Backend.Run takes
// no context, so the deadline is enforced around the guard call: on expiry a
// Canceler backend is asked to stop the in-flight statement and the caller
// sees context.DeadlineExceeded (classified as TIMEOUT, exit 4). A backend
// without Canceler stops waiting at the deadline; its own query timeout still
// bounds the server-side statement. policy is the session's statement policy
// (read-only default; --allow-write/--allow-ddl opt in per session start).
func runStatementWithTimeout(be db.Backend, dialect, sqlText string, timeout time.Duration, policy readonly.Policy) (db.Result, error) {
	if timeout <= 0 {
		return guard.ExecuteGuardedPolicy(context.Background(), be, dialect, sqlText, policy)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	type outcome struct {
		res db.Result
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		res, err := guard.ExecuteGuardedPolicy(ctx, be, dialect, sqlText, policy)
		ch <- outcome{res: res, err: err}
	}()
	select {
	case o := <-ch:
		return o.res, o.err
	case <-ctx.Done():
		if c, ok := be.(db.Canceler); ok {
			c.CancelRunning()
		}
		return db.Result{}, ctx.Err()
	}
}

type sessionRequest struct {
	ProtocolVersion string `json:"protocol_version,omitempty"`
	Op              string `json:"op"`
	SQL             string `json:"sql,omitempty"`
}

type sessionError struct {
	Code      string   `json:"code"`
	ExitCode  int      `json:"exit_code"`
	Hint      string   `json:"hint"`
	Retryable bool     `json:"retryable"`
	Message   string   `json:"message"`
	Warnings  []string `json:"warnings,omitempty"`
}

type sessionResponse struct {
	OK            bool              `json:"ok"`
	Columns       []string          `json:"columns,omitempty"`
	Rows          [][]any           `json:"rows,omitempty"`
	RowCount      int               `json:"row_count,omitempty"`
	Truncated     bool              `json:"truncated,omitempty"`
	ElapsedMs     int64             `json:"elapsed_ms,omitempty"`
	SchemaVersion string            `json:"schema_version,omitempty"`
	Dialect       string            `json:"dialect,omitempty"`
	Schema        string            `json:"schema,omitempty"`
	Tables        []schemaTableInfo `json:"tables,omitempty"`
	Warnings      []string          `json:"warnings,omitempty"`
	Timing        *queryTiming      `json:"timing,omitempty"`
	BytesEstimate int               `json:"bytes_estimate,omitempty"`
	RowsAffected  int64             `json:"rows_affected,omitempty"`
	Error         *sessionError     `json:"error,omitempty"`
}

var sessionCmd = &cobra.Command{
	Use:           "session",
	Short:         "复用单个数据库连接的 NDJSON 会话（只读）",
	Example:       "  echo '{\"op\":\"query\",\"sql\":\"SELECT 1\"}' | sqltui session --driver sqlite --sqlite app.db",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := configureTimeouts(cmd, sessionFlags.connectTimeout, sessionFlags.queryTimeout); err != nil {
			return cliError(exitUsage, "用法错误: %v", err)
		}
		if strings.ToLower(strings.TrimSpace(sessionFlags.format)) != "ndjson" {
			return cliError(exitUsage, "用法错误: session 仅支持 --format ndjson")
		}
		perStmtTimeout := time.Duration(0)
		if strings.TrimSpace(sessionFlags.timeout) != "" {
			d, err := time.ParseDuration(sessionFlags.timeout)
			if err != nil || d <= 0 {
				return cliError(exitUsage, "用法错误: --timeout 格式无效")
			}
			perStmtTimeout = d
		}
		sessionTimeout := time.Duration(0)
		if strings.TrimSpace(sessionFlags.sessionTimeout) != "" {
			d, err := time.ParseDuration(sessionFlags.sessionTimeout)
			if err != nil || d <= 0 {
				return cliError(exitUsage, "用法错误: --session-timeout 格式无效")
			}
			sessionTimeout = d
		}
		maxErr := sessionFlags.maxConsecutiveErrors
		if maxErr <= 0 {
			maxErr = 5
		}
		if strings.TrimSpace(sessionFlags.redact) == "" {
			sessionFlags.redact = guard.PolicyMode()
		}
		maxRows := sessionFlags.maxRows
		if maxRows <= 0 {
			maxRows = defaultQueryMaxRows
		}
		if maxRows > hardQueryMaxRows {
			maxRows = hardQueryMaxRows
		}

		conn := resolveCLIConnection(sessionFlags.driver, sessionFlags.engine, sessionFlags.sqlite, sessionFlags.dsn, sessionFlags.allowPlaintextSecret)
		conn.policy = policyFromFlags(sessionFlags.allowWrite, sessionFlags.allowDDL)
		connectStart := time.Now()
		be, namespace, closeFn, err := conn.connect()
		connectMs := time.Since(connectStart).Milliseconds()
		if err != nil {
			return err
		}
		defer closeFn()

		// Hold a read-only snapshot transaction when the engine can provide one
		// and the session is read-only: a read-only snapshot would reject every
		// write statement server-side, so write sessions skip it and report
		// NO_SNAPSHOT_ISOLATION. If the engine cannot provide one, the session
		// keeps working and reports the same.
		var snapTx *sql.Tx
		var snapBackend sessionTxBackend
		snapshotOK := false
		if txb, ok := be.(sessionTxBackend); ok && !conn.writesAllowed() {
			switch conn.engine {
			case "sqlite", "postgres", "mysql", "oracle":
				sctx := context.Background()
				if conn.engine == "mysql" {
					_, _ = be.Run("SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ")
				}
				if tx, txErr := txb.BeginTx(sctx); txErr == nil {
					if conn.engine == "oracle" {
						if _, eerr := txb.ExecInTx(sctx, tx, "SET TRANSACTION READ ONLY"); eerr != nil {
							_ = tx.Rollback()
							tx = nil
						}
					}
					if conn.engine == "postgres" && tx != nil {
						if _, eerr := txb.ExecInTx(sctx, tx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ"); eerr != nil {
							_ = tx.Rollback()
							tx = nil
						}
					}
					if tx != nil {
						snapTx = tx
						snapBackend = txb
						snapshotOK = true
						defer func() { _ = tx.Rollback() }()
					}
				}
			}
		}

		out := bufio.NewWriter(cmd.OutOrStdout())
		defer out.Flush()
		writeSession := func(v any) {
			raw, _ := json.Marshal(v)
			_, _ = out.Write(append(raw, '\n'))
			_ = out.Flush()
		}
		writeSession(map[string]string{"protocol_version": "1"})

		sessionStart := time.Now()
		consecutive := 0
		lastExit := 0
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		firstQuery := true
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			if sessionTimeout > 0 && time.Since(sessionStart) > sessionTimeout {
				writeSession(sessionResponse{OK: false, Error: &sessionError{Code: "TIMEOUT", ExitCode: exitTimeout, Hint: "检查连接或缩小查询范围", Message: "会话超时"}})
				return cliError(exitTimeout, "[TIMEOUT] 会话超时")
			}
			var req sessionRequest
			if err := json.Unmarshal([]byte(line), &req); err != nil {
				consecutive++
				lastExit = exitUsage
				writeSession(sessionResponse{OK: false, Error: &sessionError{Code: "USAGE", ExitCode: exitUsage, Hint: "检查参数后修正", Message: "NDJSON 请求格式错误: " + err.Error()}})
				if consecutive >= maxErr {
					return cliError(exitUsage, "[USAGE] 连续错误达到上限")
				}
				continue
			}
			if req.ProtocolVersion != "" && req.ProtocolVersion != "1" {
				writeSession(sessionResponse{OK: false, Error: &sessionError{Code: "PROTOCOL_MISMATCH", ExitCode: exitUsage, Hint: "使用 protocol_version=1", Message: fmt.Sprintf("不支持的会话协议版本 %q", req.ProtocolVersion)}})
				return cliError(exitUsage, "[USAGE] 不支持的会话协议版本 %q", req.ProtocolVersion)
			}
			switch strings.ToLower(strings.TrimSpace(req.Op)) {
			case "query":
				sqlText := strings.TrimSpace(req.SQL)
				if sqlText == "" {
					consecutive++
					lastExit = exitUsage
					writeSession(sessionResponse{OK: false, Error: &sessionError{Code: "USAGE", ExitCode: exitUsage, Hint: "检查参数后修正", Message: "query 缺少 sql"}})
					if consecutive >= maxErr {
						return cliError(exitUsage, "[USAGE] 连续错误达到上限")
					}
					continue
				}
				if err := guard.ValidatePolicy(conn.engine, sqlText, conn.policy); err != nil {
					consecutive++
					lastExit = exitRejected
					writeSession(sessionResponse{OK: false, Error: &sessionError{Code: "SQL_REJECTED", ExitCode: exitRejected, Hint: hintForPolicy(conn.policy), Message: err.Error(), Warnings: []string{"NO_SNAPSHOT_ISOLATION"}}})
					if consecutive >= maxErr {
						return cliError(exitRejected, "[SQL_REJECTED] 连续错误达到上限")
					}
					continue
				}
				// Unstable pagination describes read queries; write statements
				// do not page (they are already restricted by their policy).
				if conn.policy == readonly.PolicyReadOnly && isUnstablePagination(sqlText) {
					consecutive++
					lastExit = exitRejected
					writeSession(sessionResponse{OK: false, Error: &sessionError{Code: "UNSTABLE_PAGINATION", ExitCode: exitRejected, Hint: "补 ORDER BY <唯一键>", Message: "分页查询缺少稳定排序"}})
					if consecutive >= maxErr {
						return cliError(exitRejected, "[UNSTABLE_PAGINATION] 连续错误达到上限")
					}
					continue
				}
				stmtStart := time.Now()
				var res db.Result
				var runErr error
				if snapTx != nil && snapBackend != nil {
					execCtx := context.Background()
					var ecancel context.CancelFunc
					if perStmtTimeout > 0 {
						execCtx, ecancel = context.WithTimeout(execCtx, perStmtTimeout)
					}
					res, runErr = snapBackend.ExecInTx(execCtx, snapTx, sqlText)
					if ecancel != nil {
						ecancel()
					}
				} else {
					res, runErr = runStatementWithTimeout(be, conn.engine, sqlText, perStmtTimeout, conn.policy)
				}
				execMs := time.Since(stmtStart).Milliseconds()
				if runErr != nil {
					ce := classifyQueryError(runErr)
					code, exitCode := "QUERY_FAILED", exitFailed
					if ee, ok := ce.(*exitError); ok {
						exitCode = ee.code
						code, _ = splitErrorCode(ee.msg)
					}
					consecutive++
					lastExit = exitCode
					writeSession(sessionResponse{OK: false, Error: &sessionError{Code: code, ExitCode: exitCode, Hint: "修正 SQL/权限后重试", Retryable: isConnectionLostMessage(runErr.Error()), Message: runErr.Error()}})
					if consecutive >= maxErr {
						return cliError(exitCode, "[%s] 连续错误达到上限", code)
					}
					continue
				}
				consecutive = 0
				// DML/DDL under a write policy returns rows-affected instead of
				// a row set: report it as an ok response with rows_affected.
				if res.Frame == nil {
					if res.Exec != nil && conn.writesAllowed() {
						resp := sessionResponse{OK: true, RowsAffected: res.Exec.RowsAffected, ElapsedMs: execMs, SchemaVersion: "1"}
						resp.Warnings = sessionReadOnlyWarnings(be)
						writeSession(resp)
						continue
					}
					writeSession(sessionResponse{OK: false, Error: &sessionError{Code: "QUERY_FAILED", ExitCode: exitFailed, Hint: "语句未返回结果集", Message: "语句未返回结果集"}})
					continue
				}
				frame := res.Frame
				show := frame.NumRows()
				if show > maxRows {
					show = maxRows
				}
				warnings := deterministicWarnings(sqlText)
				warnings = append(warnings, sessionReadOnlyWarnings(be)...)
				if !snapshotOK {
					warnings = append(warnings, "NO_SNAPSHOT_ISOLATION")
				}
				resp := sessionResponse{
					OK: true, Columns: dedupeColumnNames(frame.ColumnNames()), Rows: make([][]any, 0, show),
					RowCount: show, Truncated: res.Truncated || frame.Truncated || frame.NumRows() > maxRows,
					ElapsedMs: execMs, SchemaVersion: "1",
				}
				for r := 0; r < show; r++ {
					row := make([]any, frame.NumCols())
					for c := 0; c < frame.NumCols(); c++ {
						row[c] = normalizeCell(frame.Cell(r, c), &warnings)
					}
					resp.Rows = append(resp.Rows, row)
				}
				piiWarnings, redactedRows := guard.RedactRows(resp.Columns, resp.Rows, sessionFlags.redact)
				resp.Rows = redactedRows
				warnings = append(warnings, piiWarnings...)
				resp.Warnings = warnings
				cms := int64(0)
				if firstQuery {
					cms = connectMs
					firstQuery = false
				}
				resp.Timing = &queryTiming{ConnectMs: cms, ExecuteMs: execMs, SerializeMs: 0, TotalMs: cms + execMs}
				raw, _ := json.Marshal(resp)
				resp.BytesEstimate = len(raw)
				writeSession(resp)
			case "schema":
				tables, terr := be.Tables(namespace)
				if terr != nil {
					ce := classifyQueryError(terr)
					code, exitCode := "QUERY_FAILED", exitFailed
					if ee, ok := ce.(*exitError); ok {
						exitCode = ee.code
						code, _ = splitErrorCode(ee.msg)
					}
					writeSession(sessionResponse{OK: false, Error: &sessionError{Code: code, ExitCode: exitCode, Hint: "检查 schema 权限", Message: terr.Error()}})
					continue
				}
				resp := sessionResponse{OK: true, Dialect: strings.ToLower(be.Kind()), Schema: namespace, SchemaVersion: "1",
					Warnings: sessionReadOnlyWarnings(be)}
				for _, name := range tables {
					cols, _ := be.ColumnsMeta(namespace, name)
					resp.Tables = append(resp.Tables, schemaTableInfo{Name: name, Columns: len(cols)})
				}
				writeSession(resp)
			case "ping":
				writeSession(sessionResponse{OK: true})
			default:
				consecutive++
				lastExit = exitUsage
				writeSession(sessionResponse{OK: false, Error: &sessionError{Code: "USAGE", ExitCode: exitUsage, Hint: "支持的 op: query/schema/ping", Message: "未知 op: " + req.Op}})
				if consecutive >= maxErr {
					return cliError(exitUsage, "[USAGE] 连续错误达到上限")
				}
			}
		}
		if err := scanner.Err(); err != nil {
			return cliError(exitFailed, "读取会话输入失败: %v", err)
		}
		if lastExit != 0 && consecutive >= maxErr {
			return cliError(lastExit, "会话连续错误达到上限")
		}
		return nil
	},
}

func init() {
	f := sessionCmd.Flags()
	f.StringVar(&sessionFlags.driver, "driver", "", "engine id from `sqltui engines`")
	f.StringVar(&sessionFlags.engine, "engine", "", "alias for --driver")
	f.StringVar(&sessionFlags.sqlite, "sqlite", "", "SQLite database file (with --driver sqlite)")
	f.StringVar(&sessionFlags.dsn, "dsn", "", "deprecated: use SQLTUI_DSN_<ENGINE>; will be removed in v1.0")
	f.BoolVar(&sessionFlags.allowPlaintextSecret, "allow-plaintext-secret", false, "allow deprecated --dsn with a plaintext password")
	f.StringVar(&sessionFlags.connectTimeout, "connect-timeout", "", "connection timeout, e.g. 10s")
	f.StringVar(&sessionFlags.queryTimeout, "query-timeout", "", "query timeout, e.g. 30s")
	f.StringVar(&sessionFlags.timeout, "timeout", "", "per-statement timeout, e.g. 5s")
	f.StringVar(&sessionFlags.sessionTimeout, "session-timeout", "", "overall session timeout, e.g. 60s")
	f.IntVar(&sessionFlags.maxConsecutiveErrors, "max-consecutive-errors", 5, "stop after this many consecutive errors")
	f.IntVar(&sessionFlags.maxRows, "max-rows", defaultQueryMaxRows, "maximum rows per query (max 1000)")
	f.StringVar(&sessionFlags.format, "format", "ndjson", "session output format (ndjson)")
	f.StringVar(&sessionFlags.redact, "redact", "", "PII handling: off, pii (default: detect and warn only)")
	f.BoolVar(&sessionFlags.allowWrite, "allow-write", false, "allow DML statements (INSERT/UPDATE/DELETE/REPLACE); disables the database read-only session and snapshot")
	f.BoolVar(&sessionFlags.allowDDL, "allow-ddl", false, "allow schema statements (CREATE/ALTER/DROP/TRUNCATE) in addition to DML")
	rootCmd.AddCommand(sessionCmd)
}
