package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/spf13/cobra"

	"github.com/LinPr/sqltui/internal/config"
	"github.com/LinPr/sqltui/internal/db"
	"github.com/LinPr/sqltui/internal/db/core"
	"github.com/LinPr/sqltui/internal/db/mysqlbe"
	"github.com/LinPr/sqltui/internal/db/postgresbe"
	"github.com/LinPr/sqltui/internal/db/sqlitebe"
	"github.com/LinPr/sqltui/internal/db/sqlserverbe"
	"github.com/LinPr/sqltui/internal/readonly"
	"github.com/LinPr/sqltui/internal/ui/dbmode"
)

// CLI exit codes documented in SKILL.md and the query --help text.
const (
	exitOK       = 0
	exitUsage    = 1 // CLI usage error
	exitRejected = 2 // SQL rejected by the read-only guard
	exitFailed   = 3 // query / connection failure
	exitTimeout  = 4 // statement timeout
)

type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func cliError(code int, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if !hasErrorCodePrefix(msg) {
		msg = "[" + defaultErrorCode(code) + "] " + msg
	}
	return &exitError{code: code, msg: msg}
}

// hasErrorCodePrefix reports whether msg already starts with a pure-ASCII
// machine-readable code such as [CONNECT_REFUSED].
func hasErrorCodePrefix(msg string) bool {
	if len(msg) < 3 || msg[0] != '[' {
		return false
	}
	end := strings.IndexByte(msg, ']')
	if end <= 1 {
		return false
	}
	for i := 1; i < end; i++ {
		c := msg[i]
		if !(c >= 'A' && c <= 'Z') && c != '_' {
			return false
		}
	}
	return true
}

func defaultErrorCode(code int) string {
	switch code {
	case exitUsage:
		return "USAGE"
	case exitRejected:
		return "SQL_REJECTED"
	case exitTimeout:
		return "TIMEOUT"
	default:
		return "ERROR"
	}
}

// cliConnection holds the resolved connection target for the headless
// schema/query commands. --driver selects a configured engine; --engine and
// --sqlite remain accepted as aliases for earlier headless scripts.
type cliConnection struct {
	engine               string
	sqlite               string
	dsn                  string
	allowPlaintextSecret bool
	// policy is the SQL statement policy this connection dials under: "" is
	// the read-only default. --allow-write / --allow-ddl set it (query/session
	// only), and it both widens guard validation and skips the database-side
	// read-only session that would otherwise reject every write server-side.
	policy readonly.Policy
}

// writesAllowed reports whether the caller opted into a statement policy at
// or above DML. Read-only commands never set policy, so their behavior is
// unchanged.
func (c cliConnection) writesAllowed() bool {
	return c.policy == readonly.PolicyWrite || c.policy == readonly.PolicyDDL
}

func normalizeDriverName(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	switch d {
	case "pg", "postgresql":
		return "postgres"
	case "mssql", "sql-server":
		return "sqlserver"
	case "ora":
		return "oracle"
	case "oo", "open-observe":
		return "openobserve"
	}
	return d
}

func resolveCLIConnection(driver, engine, sqlitePath, dsn string, allowPlaintextSecret bool) cliConnection {
	selected := strings.TrimSpace(driver)
	if selected == "" {
		selected = strings.TrimSpace(engine)
	}
	if selected == "" {
		selected = os.Getenv("SQLTUI_ENGINE")
	}
	selected = normalizeDriverName(selected)
	if selected == "" {
		selected = "mysql"
	}
	return cliConnection{
		engine: selected, sqlite: strings.TrimSpace(sqlitePath),
		dsn: strings.TrimSpace(dsn), allowPlaintextSecret: allowPlaintextSecret,
	}
}

func dsnHasPassword(engine, raw string) bool {
	parts, err := db.ParseDSN(engine, raw)
	if err == nil {
		return parts.Password != ""
	}
	low := strings.ToLower(raw)
	return strings.Contains(low, "password=") || (strings.Contains(raw, "@") && (strings.Contains(raw, ":") || strings.Contains(raw, "/")))
}

// resolveDSN applies the credential channel rules: --dsn is deprecated and
// rejected when it carries a plaintext password unless explicitly allowed;
// otherwise only SQLTUI_DSN_<ENGINE> / SQLTUI_DSN_FILE are used.
func (c cliConnection) resolveDSN(engine string) (raw, masked string, err error) {
	if strings.TrimSpace(c.dsn) != "" {
		raw = strings.TrimSpace(c.dsn)
		if dsnHasPassword(engine, raw) {
			fmt.Fprintf(os.Stderr, "[INSECURE_DSN] 警告: --dsn 含明文密码，会进入 argv 与 shell history；请改用 %s（--dsn 将在 v1.0 移除）\n", db.DSNEnvName(engine))
			if !c.allowPlaintextSecret {
				return "", "", cliError(exitUsage,
					"[INSECURE_DSN] --dsn 含明文密码，已拒绝执行；请改用环境变量 %s，或显式添加 --allow-plaintext-secret 继续",
					db.DSNEnvName(engine))
			}
			if parts, perr := db.ParseDSN(engine, raw); perr == nil && parts.Password != "" {
				scrubProcessArgv(parts.Password)
			}
		}
		return raw, db.MaskDSN(raw), nil
	}
	raw = db.ResolveDSN(engine, "", "")
	if raw == "" {
		return "", "", cliError(exitUsage,
			"[MISSING_ENV] 缺少环境变量 %s；请通过编排层或工具 env 注入连接串后重试（禁止使用 --dsn 或命令行明文密码）",
			db.DSNEnvName(engine))
	}
	return raw, db.MaskDSN(raw), nil
}

// ensureDriver fails fast before sql.Open when the engine's database/sql
// driver was not linked into this binary.
func ensureDriver(name string) error {
	if driverRegistered(name) {
		return nil
	}
	return cliError(exitFailed,
		"[DRIVER_MISSING] %s 驱动未编译进当前二进制；请任选其一：\n"+
			"  1) 重新构建：go build -tags extra_engines\n"+
			"  2) 构建插件：go build -o sqltui-plugin-%s.exe ./cmd/sqltui-plugin-%s\n"+
			"     并将 sqltui-plugin-%s.exe 放在 sqltui 可执行文件同目录",
		name, name, name, name)
}

// missingEngineError explains how to make a non-built-in engine dialable:
// either drop its process plugin beside the executable or rebuild with
// -tags extra_engines.
func missingEngineError(engine string) error {
	switch engine {
	case "postgres", "sqlserver", "oracle":
		name := dbmode.ExtraPluginName(engine)
		return cliError(exitFailed,
			"[DRIVER_MISSING] %s is not available — 插件缺失，请构建 %s 并放到 sqltui 可执行文件同目录后重试（go build -o %s ./cmd/sqltui-plugin-%s）",
			engine, name, name, engine)
	}
	return cliError(exitFailed,
		"[DRIVER_MISSING] unknown driver %q — 驱动未链接，请重新编译或换用其他可用引擎（查看 sqltui engines --format json）", engine)
}

// connect opens the backend. The returned close function is safe to call when
// be is nil.
var (
	cliConnectTimeout = 10 * time.Second
	cliQueryTimeout   = 30 * time.Second
)

func parseTimeoutValue(s string, def time.Duration) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return def, nil
	}
	if d, err := time.ParseDuration(s); err == nil {
		if d > 0 {
			return d, nil
		}
		return 0, fmt.Errorf("timeout must be positive: %q", s)
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return time.Duration(n) * time.Second, nil
	}
	return 0, fmt.Errorf("invalid timeout %q (use 30s or 500ms)", s)
}

// configureTimeouts applies CLI flags or environment defaults to the process
// connection/query timeout settings. Flag values win over environment values.
func configureTimeouts(cmd *cobra.Command, flagConnect, flagQuery string) error {
	ct := cliConnectTimeout
	qt := cliQueryTimeout
	if v := strings.TrimSpace(os.Getenv("SQLTUI_CONNECT_TIMEOUT")); v != "" {
		d, err := parseTimeoutValue(v, ct)
		if err != nil {
			return err
		}
		ct = d
	}
	if v := strings.TrimSpace(os.Getenv("SQLTUI_QUERY_TIMEOUT")); v != "" {
		d, err := parseTimeoutValue(v, qt)
		if err != nil {
			return err
		}
		qt = d
	}
	if cmd.Flags().Changed("connect-timeout") {
		d, err := parseTimeoutValue(flagConnect, ct)
		if err != nil {
			return err
		}
		ct = d
	}
	if cmd.Flags().Changed("query-timeout") {
		d, err := parseTimeoutValue(flagQuery, qt)
		if err != nil {
			return err
		}
		qt = d
	}
	cliConnectTimeout = ct
	cliQueryTimeout = qt
	core.SetQueryTimeout(qt)
	return nil
}

func (c cliConnection) connect() (db.Backend, string, func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), cliConnectTimeout)
	defer cancel()

	// Credentials come exclusively from SQLTUI_DSN_<ENGINE>; every SQL engine
	// resolves them after its driver pre-check, and a missing variable stops
	// the command without falling back to argv or config files.
	rawDSN := ""
	maskedDSN := ""

	switch c.engine {
	case "mysql":
		if err := ensureDriver(db.DriverMySQL); err != nil {
			return nil, "", func() {}, err
		}
		var err error
		rawDSN, maskedDSN, err = c.resolveDSN("mysql")
		if err != nil {
			return nil, "", func() {}, err
		}
		parts, err := db.ParseDSN("mysql", rawDSN)
		if err != nil {
			return nil, "", func() {}, cliError(exitUsage, "[USAGE] 用法错误: DSN 格式无法解析（%s）: %v", maskedDSN, err)
		}
		cfg := mysqlbe.Config{
			UserName: parts.User, Password: parts.Password, Host: parts.Host,
			Port: parts.Port, DbName: parts.Database,
		}
		be, err := mysqlbe.Connect(ctx, cfg)
		if err != nil {
			return nil, "", func() {}, classifyConnectErrorScoped(err, rawDSN, parts.Password, maskedDSN)
		}
		if err := c.setupRO("mysql", be); err != nil {
			_ = be.Close()
			return nil, "", func() {}, err
		}
		return be, strings.TrimSpace(cfg.DbName), func() { _ = be.Close() }, nil
	case "sqlite":
		if err := ensureDriver(db.DriverSQLite); err != nil {
			return nil, "", func() {}, err
		}
		path := c.sqlite
		if path == "" {
			cfg, err := config.ReadSqliteConfig()
			if err == nil {
				path = strings.TrimSpace(cfg.FilePath)
			}
		}
		if path == "" {
			return nil, "", func() {}, cliError(exitFailed, "未配置 SQLite 文件路径，请使用 --sqlite <文件>")
		}
		be, err := sqlitebe.Connect(sqlitebe.Config{FilePath: path})
		if err != nil {
			if _, statErr := os.Stat(path); statErr != nil && os.IsNotExist(statErr) {
				return nil, "", func() {}, cliError(exitFailed,
					"[CONNECT_REFUSED] SQLite 文件不存在: %s\n提示: 请检查 --sqlite 路径；若需新建空库，请先手动创建文件或使用其他工具", path)
			}
			return nil, "", func() {}, classifyConnectError(err)
		}
		if err := c.setupRO("sqlite", be); err != nil {
			_ = be.Close()
			return nil, "", func() {}, err
		}
		return be, "", func() { _ = be.Close() }, nil
	case "postgres":
		if err := ensureDriver(db.DriverPostgres); err != nil {
			return nil, "", func() {}, err
		}
		var err error
		rawDSN, maskedDSN, err = c.resolveDSN("postgres")
		if err != nil {
			return nil, "", func() {}, err
		}
		parts, err := db.ParseDSN("postgres", rawDSN)
		if err != nil {
			return nil, "", func() {}, cliError(exitUsage, "[USAGE] 用法错误: DSN 格式无法解析（%s）: %v", maskedDSN, err)
		}
		cfg := postgresbe.Config{
			UserName: parts.User, Password: parts.Password, Host: parts.Host,
			Port: parts.Port, DbName: parts.Database, SslMode: parts.SSLMode,
		}
		be, err := postgresbe.Connect(ctx, cfg)
		if err != nil {
			return nil, "", func() {}, classifyConnectErrorScoped(err, rawDSN, parts.Password, maskedDSN)
		}
		if err := c.setupRO("postgres", be); err != nil {
			_ = be.Close()
			return nil, "", func() {}, err
		}
		return be, "public", func() { _ = be.Close() }, nil
	case "sqlserver":
		if err := ensureDriver(db.DriverSQLServer); err != nil {
			return nil, "", func() {}, err
		}
		var err error
		rawDSN, maskedDSN, err = c.resolveDSN("sqlserver")
		if err != nil {
			return nil, "", func() {}, err
		}
		parts, err := db.ParseDSN("sqlserver", rawDSN)
		if err != nil {
			return nil, "", func() {}, cliError(exitUsage, "[USAGE] 用法错误: DSN 格式无法解析（%s）: %v", maskedDSN, err)
		}
		cfg := sqlserverbe.Config{
			UserName: parts.User, Password: parts.Password, Host: parts.Host,
			Port: parts.Port, DbName: parts.Database,
		}
		be, err := sqlserverbe.Connect(ctx, cfg)
		if err != nil {
			return nil, "", func() {}, classifyConnectErrorScoped(err, rawDSN, parts.Password, maskedDSN)
		}
		if err := c.setupRO("sqlserver", be); err != nil {
			_ = be.Close()
			return nil, "", func() {}, err
		}
		return be, strings.TrimSpace(cfg.DbName), func() { _ = be.Close() }, nil
	case "oracle":
		// Oracle is never linked into the default binary: it dials through the
		// process plugin / extra_engines route, so gate on that route instead
		// of the database/sql driver registry.
		if available, _ := dbmode.ExtraEngineAvailable("oracle"); !available {
			return nil, "", func() {}, missingEngineError("oracle")
		}
		var err error
		rawDSN, maskedDSN, err = c.resolveDSN("oracle")
		if err != nil {
			return nil, "", func() {}, err
		}
	case "redis":
		return nil, "", func() {}, cliError(exitFailed, "Redis 查询需要交互界面，请在终端执行 sqltui redis。我可以帮你写只读命令（SCAN / HGETALL 等）供你手动执行。")
	case "openobserve":
		return nil, "", func() {}, cliError(exitFailed, "OpenObserve 查询需要交互界面，请在终端执行 sqltui openobserve。")
	}

	// Non-built-in SQL engines (postgres/sqlserver/oracle) and discovered
	// process plugins. Availability comes from the same plugin/extra_engines
	// routing used by the TUI connection form.
	available, _ := dbmode.ExtraEngineAvailable(c.engine)
	if !available {
		return nil, "", func() {}, missingEngineError(c.engine)
	}

	fields := map[string]string{}
	ns := ""
	password := ""
	if c.engine == "oracle" {
		parts, err := db.ParseDSN("oracle", rawDSN)
		if err != nil {
			return nil, "", func() {}, cliError(exitUsage, "[USAGE] 用法错误: DSN 格式无法解析（%s）: %v", maskedDSN, err)
		}
		password = parts.Password
		fields = map[string]string{
			"host": parts.Host, "port": parts.Port, "user": parts.User,
			"password": parts.Password, "database": parts.Database,
		}
		ns = strings.TrimSpace(parts.User)
	}

	be, kv, err := dbmode.DialExtraEngine(ctx, c.engine, fields)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not available") {
			return nil, "", func() {}, cliError(exitFailed, "[DRIVER_MISSING] %s is not available — %v", c.engine, err)
		}
		return nil, "", func() {}, classifyConnectErrorScoped(err, rawDSN, password, maskedDSN)
	}
	if be == nil {
		if kv != nil {
			_ = kv.Close()
			return nil, "", func() {}, cliError(exitFailed, "%s 不是 SQL 引擎，不支持 schema/query 命令", c.engine)
		}
		return nil, "", func() {}, cliError(exitFailed, "连接 %s 失败: 未返回连接", c.engine)
	}
	if err := c.setupRO(c.engine, be); err != nil {
		_ = be.Close()
		return nil, "", func() {}, err
	}
	return be, ns, func() { _ = be.Close() }, nil
}

// setupRO applies the database-side read-only session unless the caller opted
// into a write policy: a read-only transaction would reject every write
// statement server-side. Read-only commands always take the session.
func (c cliConnection) setupRO(engine string, be db.Backend) error {
	if c.writesAllowed() {
		sessionReadOnlyStates.Store(be, sessionReadOnlyWritePolicy)
		return nil
	}
	return applySessionReadOnly(engine, be)
}

// scrubSecrets removes the raw DSN and password from an error message before
// it can reach stderr.
func scrubSecrets(msg, rawDSN, password, maskedDSN string) string {
	if rawDSN == "" {
		return msg
	}
	if maskedDSN == "" {
		maskedDSN = db.MaskDSN(rawDSN)
	}
	msg = strings.ReplaceAll(msg, rawDSN, maskedDSN)
	if len(password) >= 4 {
		msg = strings.ReplaceAll(msg, password, "***")
	}
	return msg
}

func isAuthErrorMessage(msg string) bool {
	m := strings.ToLower(msg)
	for _, needle := range []string{
		"access denied", "password authentication failed", "authentication failed",
		"login failed", "invalid password", "invalid username/password",
		"28000", "18456", "ora-01017",
	} {
		if strings.Contains(m, needle) {
			return true
		}
	}
	return false
}

// SessionReadOnlyEnv names the opt-out switch for the database-side read-only
// session. The default is on; only "off"/"0"/"false" disable it (anything
// else keeps the fail-closed default). CLI query/session and `doctor` share
// this interpretation.
const SessionReadOnlyEnv = "SQLTUI_SESSION_READONLY"

type sessionReadOnlyState string

const (
	sessionReadOnlyEnforced    sessionReadOnlyState = "enforced"
	sessionReadOnlyDisabled    sessionReadOnlyState = "disabled"
	sessionReadOnlyUnsupported sessionReadOnlyState = "unsupported"
	// sessionReadOnlyWritePolicy marks a connection that deliberately skipped
	// the database-side read-only session because the caller opted into
	// --allow-write/--allow-ddl: the statement policy is the guard, not the
	// session.
	sessionReadOnlyWritePolicy sessionReadOnlyState = "write_policy"
)

var sessionReadOnlyStates sync.Map // db.Backend -> sessionReadOnlyState

func sessionReadOnlyDisabledByEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(SessionReadOnlyEnv)))
	return v == "off" || v == "0" || v == "false"
}

// sessionReadOnlyMode reports the configured mode ("on" or "off").
func sessionReadOnlyMode() string {
	if sessionReadOnlyDisabledByEnv() {
		return "off"
	}
	return "on"
}

// sessionReadOnlyFor reports how the database-side read-only session was set
// up for be. Backends opened outside applySessionReadOnly (e.g. the TUI) return "".
func sessionReadOnlyFor(be db.Backend) sessionReadOnlyState {
	if be == nil {
		return ""
	}
	if v, ok := sessionReadOnlyStates.Load(be); ok {
		return v.(sessionReadOnlyState)
	}
	return ""
}

// sessionReadOnlyWarnings surfaces a degraded second defense layer in the
// machine-readable query/session responses. Healthy setups return nil.
func sessionReadOnlyWarnings(be db.Backend) []string {
	switch sessionReadOnlyFor(be) {
	case sessionReadOnlyDisabled:
		return []string{"[READONLY_SESSION_DISABLED] " + SessionReadOnlyEnv + "=off：已跳过数据库会话级只读，仅剩 SQL 只读校验"}
	case sessionReadOnlyUnsupported:
		return []string{"[READONLY_SESSION_UNSUPPORTED] 当前引擎无会话级只读模式：仅依赖 SQL 只读校验与账号权限"}
	case sessionReadOnlyWritePolicy:
		return []string{"[WRITE_POLICY_ACTIVE] --allow-write/--allow-ddl：已按显式放行跳过数据库会话级只读与快照，语句按策略校验"}
	}
	return nil
}

// engineSupportsSessionReadOnly reports whether the dialect has a
// session-level read-only statement. SQL Server does not.
func engineSupportsSessionReadOnly(engine string) bool {
	switch engine {
	case "mysql", "postgres", "sqlite", "oracle":
		return true
	}
	return false
}

// applySessionReadOnly is the second independent defense layer: the database
// itself rejects writes even if the SQL validator is bypassed. It is on by
// default; SQLTUI_SESSION_READONLY=off skips it and query/session responses
// carry a [READONLY_SESSION_DISABLED] warning. SQL Server has no general
// session-level read-only mode; it is recorded as unsupported so callers can
// surface [READONLY_SESSION_UNSUPPORTED] and rely on account permissions.
func applySessionReadOnly(engine string, be db.Backend) error {
	if sessionReadOnlyDisabledByEnv() {
		sessionReadOnlyStates.Store(be, sessionReadOnlyDisabled)
		return nil
	}
	var stmt string
	switch engine {
	case "mysql":
		stmt = "SET SESSION TRANSACTION READ ONLY"
	case "postgres":
		stmt = "SET default_transaction_read_only = on"
	case "sqlite":
		stmt = "PRAGMA query_only = 1"
	case "oracle":
		stmt = "SET TRANSACTION READ ONLY"
	default:
		sessionReadOnlyStates.Store(be, sessionReadOnlyUnsupported)
		return nil
	}
	if _, err := be.Run(stmt); err != nil {
		return cliError(exitFailed, "[READONLY_SETUP_FAILED] 方言 %s 设置只读会话失败: %v", engine, err)
	}
	sessionReadOnlyStates.Store(be, sessionReadOnlyEnforced)
	return nil
}

func classifyConnectError(err error) error {
	return classifyConnectErrorScoped(err, "", "", "")
}

func classifyConnectErrorScoped(err error, rawDSN, password, maskedDSN string) error {
	msg := scrubSecrets(err.Error(), rawDSN, password, maskedDSN)
	target := ""
	if maskedDSN != "" {
		target = " (dsn: " + maskedDSN + ")"
	}
	if isTimeoutError(err) || isTimeoutMessage(msg) {
		return cliError(exitTimeout, "[TIMEOUT] 连接超时（阈值 %s）%s: %s", cliConnectTimeout, target, msg)
	}
	if strings.Contains(strings.ToLower(msg), "plugin_untrusted") {
		return cliError(exitFailed, "[PLUGIN_UNTRUSTED] 插件未通过信任校验: %s", msg)
	}
	if strings.Contains(strings.ToLower(msg), "plugin_api_mismatch") {
		return cliError(exitFailed, "[PLUGIN_API_MISMATCH] 插件 API 版本不兼容: %s", msg)
	}
	if strings.Contains(strings.ToLower(msg), "plugin") && (strings.Contains(strings.ToLower(msg), "panic") || strings.Contains(strings.ToLower(msg), "eof") || strings.Contains(strings.ToLower(msg), "exit status")) {
		return cliError(exitFailed, "[PLUGIN_CRASH] 插件进程异常退出，主进程仍可用: %s", msg)
	}
	if isConnectionLostMessage(msg) {
		return cliError(exitFailed, "[CONNECTION_LOST] 连接已断开（可重试）: %s", msg)
	}
	if isAuthErrorMessage(msg) {
		return cliError(exitFailed, "[AUTH_FAILED] 连接数据库失败%s: %s", target, msg)
	}
	return cliError(exitFailed, "[CONNECT_REFUSED] 连接数据库失败%s: %s", target, msg)
}

func isConnectionLostMessage(msg string) bool {
	m := strings.ToLower(msg)
	for _, needle := range []string{"connection reset", "broken pipe", "server closed the connection", "unexpected eof", "bad connection", "connection lost", "connection closed"} {
		if strings.Contains(m, needle) {
			return true
		}
	}
	return false
}

func classifyQueryError(err error) error {
	if isTimeoutError(err) {
		return cliError(exitTimeout, "[TIMEOUT] 查询超时（阈值 %s）: %v", core.QueryTimeout, err)
	}
	if isConnectionLostMessage(err.Error()) {
		return cliError(exitFailed, "[CONNECTION_LOST] 连接已断开（可重试）: %v", err)
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{"does not exist", "no such table", "unknown table", "invalid object name", "ora-00942"} {
		if strings.Contains(msg, needle) {
			return cliError(exitFailed, "[UNKNOWN_TABLE] 查询失败: %v", err)
		}
	}
	return cliError(exitFailed, "[QUERY_FAILED] 查询失败: %v", err)
}

func isTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return isTimeoutMessage(err.Error())
}

func isTimeoutMessage(msg string) bool {
	msg = strings.ToLower(msg)
	for _, needle := range []string{"deadline exceeded", "timeout", "timed out", "context canceled"} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// tableComments fetches table comments through the kernel driver when the
// backend supports it. Engines without a comment catalog simply return an
// empty map.
func tableComments(be db.Backend, namespace string) map[string]string {
	out := map[string]string{}
	dp, ok := be.(interface{ Driver() dbcore.SQLDriver })
	if !ok || strings.ToLower(be.Kind()) != "mysql" || namespace == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), cliConnectTimeout)
	defer cancel()
	res, err := dp.Driver().Execute(ctx,
		"SELECT TABLE_NAME, TABLE_COMMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = 'BASE TABLE'",
		dbcore.ValueOf(namespace))
	if err != nil || res == nil {
		return out
	}
	for _, row := range res.Rows {
		if len(row) < 2 {
			continue
		}
		name := fmt.Sprint(core.NativeValue(row[0]))
		comment := fmt.Sprint(core.NativeValue(row[1]))
		if name != "" && comment != "" && comment != "<nil>" {
			out[name] = comment
		}
	}
	return out
}
