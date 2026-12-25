# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]
### Added
- `query`/`session` 显式写入放行：`--allow-write`（DML）与 `--allow-ddl`（DML + 结构变更），默认仍为只读。`internal/readonly` 引入 `Policy` 与按策略分级的 deny 规则（DML/结构词按策略解锁，文件/RCE/锁/权限类任何策略下仍拒绝），`internal/guard` 增加 `ValidatePolicy`/`ExecuteGuardedPolicy`（`ValidateReadOnly`/`ExecuteGuarded` 为其只读默认）。放行时跳过数据库会话级只读与快照并返回 `[WRITE_POLICY_ACTIVE]`；写语句以 `rows_affected` 回执。TUI 编辑器按 `sqlrisk` 分级选策略：write 直接按写策略执行，destructive 仍需确认框，确认后按 DDL 策略执行；文件模式写入返回明确错误。
- 错误码单一来源 `internal/errcode`：`go run ./tools/specgen`（`task docs`）生成 `docs/errors.md`、`AGENTS.md`、`SKILL.md`（模板 `docs/agent_spec.md.in`），CI 以 `TestGeneratedDocsInSync` 防漂移。
- `SQLTUI_SESSION_READONLY=off` 会话级只读开关（默认开启）；关闭时 query/session 返回 `[READONLY_SESSION_DISABLED]` 告警，无会话级只读的引擎返回 `[READONLY_SESSION_UNSUPPORTED]`。
- `doctor` 新增 `session_readonly`（`mode`/`engines`/`account_verified`）与 `degraded` 字段：未运行 `--live` 或探测跳过时给出明确降级提示。
- 跨平台工具：`tools/builddate`（支持 `SOURCE_DATE_EPOCH`）、`tools/gengolden`（`task golden`）；`docs/large_files.md` 说明大文件/分页/`truncated` 语义。

### Changed
- 弹层注册从 34 个文件级 `init()` 收敛为显式 `popup.Register()`：文件模式在 `cmd/run.go` 调用、数据库模式在 `dbmode.RegisterFactories` 调用、弹层测试由 `TestMain` 引导。
- `internal/ui/app.go` 拆分为 `app.go`/`app_update.go`/`app_actions.go`，`tableview.go` 拆出 `tableview_width.go`（行为不变）。
- 覆盖率基线纳入 `internal/ui`、`internal/ui/popup`、`internal/ui/dbmode` 并按实测更新；`README.md`/`DESIGN.md` 同步 dbcore 内核 + 插件架构与跨平台开发命令。

### Fixed
- `engines`/`probe`/`doctor` 的可用性改为按真实连接路由判定:无内置驱动但存在 `sqltui-plugin-<kind>`（或 `extra_engines` 内置通道）时为 `available:true`;缺插件时 oracle/redis 报 `plugin_missing` 而不是误导性的 `driver_missing`（后者表示不可修复）。
- 新增 `SQLTUI_PLUGIN_DIR` 覆盖插件目录（默认仍为可执行文件同目录),`plugin list/install`、`doctor`、`engines` 一致使用;该目录只加载 `sqltui-plugins.sha256` 已登记的插件,未登记返回 `[PLUGIN_UNTRUSTED]`。golden 用例固定空插件目录以保证快照稳定。

### Added
- v7 P19：新增 `sqltui explain`；SQLite 成本护栏（EXPLAIN QUERY PLAN + 行数阈值，`COST_EXCEEDED` / `--allow-expensive`）。
- v7 P20：PII 检测与脱敏（`--redact off|pii`，默认只告警不改数据；json/csv/table 一致）。
- v7 P22：新增 `internal/guard.ExecuteGuarded` 统一执行入口，CLI query/session 与 TUI query editor 接入只读校验。
- v7 测试：`TestPIICanary`、`TestCostGuardAndExplain`、`TestSingleExecutionPath`、`TestCLIConsistencyAndHelpQuality`；新增 ADR 0004 与 `docs/cli.md`。

### Added
- v6 P15：新增 `sqltui session` NDJSON 会话子命令（protocol_version=1、每语句只读校验、schema/query/ping、连续错误上限与超时）。
- v6 P16：query 增加 `--strict`、`--deterministic`，检测 `[NONDETERMINISTIC_ORDER]`、`[VOLATILE_FUNCTION]`、分页缺 ORDER BY 返回 `UNSTABLE_PAGINATION`。
- v6 P17：query 响应增加 `timing`（connect/execute/serialize/total）与 `bytes_estimate`，支持 `--slow-query-ms` 与离线 `--profile`。
- v6 P18：新增 `schema/v1/*.schema.json` 与 `TestJSONSchema`/`TestGoldenAgainstSchema` 契约门禁。
- v6 文档：`docs/session.md`、`docs/observability.md`、`docs/schema.md`。

### Added
- P11：新增 `sqltui dialects` 方言差异矩阵子命令（JSON/table），不改变已冻结的 `engines` 输出。
- P11：新增 `sqltui dialectprobe` 只读能力探针，结果缓存至 `testdata/dialects/<engine>.json`；不可达返回 `[UNREACHABLE]`，不写入猜测值。
- P11：新增离线 `sqltui lint`，对反引号标识符、`LIMIT` 与引擎特定时间函数给出可执行 hint，支持 `--target all|<engine>`。
- P12：记录冷启动基线 `testdata/golden/coldstart.json`，新增 `docs/performance.md` 性能契约。
- P13：新增 `docs/plugin_compatibility.md` 插件兼容性矩阵。
- P14：新增 `sbom.json` 生成脚本、许可证白名单文档与 `TestSBOM/TestLicense/TestComplexity/TestCoverage` 治理门禁，补充 ADR 0001-0003。
- 新增方言文档 `docs/dialects.md` 与 v5 golden 快照（dialects/lint/help）。
- P12：新增 `cmd/query_bench_test.go`，覆盖空查询/10 行/10 万行/200 列宽表基准与 `TestQueryRSSLimit` 内存上限测试。

### Added
- --dsn deprecated with [INSECURE_DSN] warning and explicit --allow-plaintext-secret; plugin pinning warns [UNPINNED_PLUGIN] for unregistered plugins
- sqltui doctor, configurable timeouts, non-TTY fast fail, --sql-file, --readonly, --format ndjson|csv, structured error JSON
- P3: local-only plugin install --from, per-engine quickstart, opt-in redacted query history (SQLTUI_HISTORY=on)
- `sqltui probe --format json`: engines + credential env presence (set/missing only) in one call
- `sqltui config init`: generates a password-free config template; `SQLTUI_DSN_FILE` (0600) credential file support
- `internal/redact`: DSN/secret redaction package wired into the application log writer
- Plugin SHA-256 manifest verification (`sqltui-plugins.sha256`) with `PLUGIN_UNTRUSTED` rejection
- Bubbletea-based TUI database client
- Multi-engine support: MySQL, PostgreSQL, SQLite, SQL Server, Oracle, Redis
- OpenObserve (OOBE) log backend integration
- Plot/visualization for query results
- Cell editing with dialect-aware quoting/escaping
- Query history and navigation

### Changed
- Cell edits and row deletes execute as parameter-bound statements (`db.BoundRunner` capability, kernel `Execute` with bind arguments): user text never reaches the statement text, PK values bind in their native types, and new values are parsed by the column type before binding. Backends without binding (OpenObserve) keep the inline-literal path; the placeholder spelling (`?`/`$n`/`@pn`/`:n`) comes from the kernel dialect
- SQL engines and Redis dial through the shared dbcore kernel (`dbcore.Open` + per-engine `ConnSpec`): statement routing, catalog metadata, identifier quoting, literals, and row limits come from the kernel; the per-engine DAOs (~1,700 lines of catalog SQL) are gone
- Fixed by live smoke against real servers (gate: `SQLTUI_SMOKE_*` env vars): SQL Server's primary-key listing was always empty — the old `OBJECTPROPERTY(OBJECT_ID(<table>), 'IsPrimaryKey')` filter tested a constraint-object property against the table; it now joins `TABLE_CONSTRAINTS`. SQL Server's index map lost PK/UNIQUE labels because `bit` columns scan as bool; the flags are `CAST` to int. The SQL Server wrapper also registers the kernel mssql factory it depends on (missing blank import made every SQL Server connection fail with `ERR_NOT_SUPPORTED`)
- Read-statement routing gained `DESC`/`DESCRIBE` and `INSERT`/`UPDATE`/`DELETE ... RETURNING` (kernel `IsReadQuery`, contributed upstream)
- Query results keep native types: NULL is no longer collapsed to the empty string on MySQL/PostgreSQL/SQLite
- PostgreSQL connections are pooled (`*sql.DB` via the kernel) instead of a single `pgx.Conn`
- SQL Server keeps its cross-database browsing locally (`sys.databases`, `[db].dbo.[table]`; the kernel has no cross-database catalog yet), and its index map now labels primary keys, which previously showed as UNIQUE
- Oracle's current namespace is the login user; the old service-name answer never matched a schema in the listing
- Redis connection, scanning, raw commands, and value decoding go through the kernel KVDriver, including its type-enriched scan loop
- Quoter/Escaper optional interfaces to eliminate hardcoded MySQL checks
- Backend interface with capability pattern (Namespaced, TimeRanger, Paged, TableTargeter)
- Inline-prompt SQL builders use TableTargeter interface

## [0.1.0] - 2026-10-13

### Added
- Initial release
- Multi-engine database TUI
- Cell editing with primary-key-based updates
- Inline select/filter/order prompts
- Multi-pane navigation
- Theme system
- Config file persistence

