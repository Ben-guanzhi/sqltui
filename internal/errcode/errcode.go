// Package errcode is the single source of truth for sqltui's structured
// error codes: exit code, actionable hint and retryability. The CLI error
// emitter, `sqltui capabilities`, docs/errors.md and the agent-facing tables
// in AGENTS.md/SKILL.md all derive from this registry; run
// `go run ./tools/specgen` after adding or changing an entry.
package errcode

import "sort"

// Info describes one error code.
type Info struct {
	Exit      int
	Hint      string
	Retryable bool
}

// FallbackHint is used for codes not present in the registry.
const FallbackHint = "查看错误信息并修正"

// Registry maps an error code to its metadata. Adding an entry here is the
// only edit needed; the generated docs and capabilities output follow.
var Registry = map[string]Info{
	"USAGE":                  {1, "检查命令行参数；非交互环境请改用 query/schema", false},
	"MISSING_ENV":            {1, "设置 SQLTUI_DSN_<ENGINE> 环境变量后重试", false},
	"INSECURE_DSN":           {1, "改用 SQLTUI_DSN_<ENGINE> 环境变量；不要使用含明文密码的 --dsn", false},
	"PROTOCOL_MISMATCH":      {1, "使用 protocol_version=1 后重试", false},
	"NO_TTY":                 {1, "检查命令行参数；非交互环境请改用 query/schema", false},
	"SQL_REJECTED":           {2, "改写为只读 SQL 后重试", false},
	"UNSTABLE_PAGINATION":    {2, "补 ORDER BY <唯一键> 后重试", false},
	"NONDETERMINISTIC_ORDER": {2, "补 ORDER BY <唯一键> 或去掉 --strict", false},
	"VOLATILE_FUNCTION":      {2, "改用确定性表达式，或去掉 --strict", false},
	"COST_EXCEEDED":          {2, "增加过滤/索引，或使用 --allow-expensive 显式放行", false},
	"DRIVER_MISSING":         {3, "安装对应插件或重新构建后重试", false},
	"PLUGIN_UNTRUSTED":       {3, "使用受信插件清单中的官方插件", false},
	"PLUGIN_API_MISMATCH":    {3, "重建或升级插件到与当前 sqltui 兼容的版本", false},
	"PLUGIN_CRASH":           {3, "重启 sqltui 或更换插件；主进程可继续使用其他连接", true},
	"READONLY_SETUP_FAILED":  {3, "检查数据库账号权限与只读会话设置，确认连接可用后重试", false},
	"NO_PRIMARY_KEY":         {3, "为该表定义主键，或去掉 --deterministic 并手动补 ORDER BY", false},
	"CONNECT_REFUSED":        {3, "检查数据库服务与网络，可原样重试 1 次", true},
	"CONNECTION_LOST":        {3, "检查数据库服务与网络，可原样重试 1 次", true},
	"AUTH_FAILED":            {3, "检查环境变量中的账号密码", false},
	"UNKNOWN_TABLE":          {3, "先执行 sqltui schema 确认表名", false},
	"QUERY_FAILED":           {3, "修正 SQL 语法或权限后重试", false},
	"WRITE_FAILED":           {3, "检查输出路径权限与磁盘空间后重试", false},
	"TOO_MANY_COLUMNS":       {3, "缩小查询列数（--max-columns）", false},
	"CELL_TOO_LARGE":         {3, "缩小单元格大小（--max-cell-bytes）", false},
	"CONFIG_CORRUPT":         {1, "运行 sqltui config repair 从备份恢复", false},
	"INTERNAL_ERROR":         {3, "记录 trace id 并向维护者反馈", false},
	"TIMEOUT":                {4, "检查连接或缩小查询范围", false},
}

// Lookup returns the metadata for code, or the fallback hint.
func Lookup(code string) (Info, bool) {
	info, ok := Registry[code]
	return info, ok
}

// OrderedCodes returns registry codes sorted by (exit code, code) so the
// generated docs list actionable low-exit codes first.
func OrderedCodes() []string {
	codes := make([]string, 0, len(Registry))
	for code := range Registry {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool {
		a, b := Registry[codes[i]], Registry[codes[j]]
		if a.Exit != b.Exit {
			return a.Exit < b.Exit
		}
		return codes[i] < codes[j]
	})
	return codes
}
