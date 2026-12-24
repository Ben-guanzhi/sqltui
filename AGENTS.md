# sqltui Agent 使用规范 v2.1

## 0. 30 秒速查
- 探环境：`sqltui engines --format json` 或 `sqltui probe --format json`
- 查数据：`sqltui query --driver <kind> --sql "..." --max-rows 100`
- 看结构：`sqltui schema --driver <kind>`
- 长 SQL：`--sql-file <file>` 或 PowerShell `Get-Content -Raw q.sql | sqltui query --driver <kind> --sql -`
- SQLite：`sqltui query --driver sqlite --sqlite <已存在的文件> --sql "..."`
- 环境诊断：`sqltui doctor --format json`

标准链路：探环境 → 仅从 env 取凭据 → 一条只读 SQL → 读 JSON → 按错误码处置。

## 1. 标准工作流
### Step 1 探环境（每会话 1 次，结果缓存）
`sqltui engines --format json` 或 `sqltui probe --format json`。
- `available:true` → 可用
- `available:false` + `plugin_missing`（oracle/redis 等无内置驱动的引擎）→ 提示放置对应 `sqltui-plugin-*.exe` 到插件目录，再刷新一次;不要当成永久失败
- `available:false` + `driver_missing` → 该引擎在本构建里既无驱动也无插件通道，放弃，不重试
- 插件目录 = sqltui 可执行文件同目录，`SQLTUI_PLUGIN_DIR` 可覆盖
- 结果缓存在会话上下文；安装/替换插件或用户要求时可刷新

### Step 2 取凭据（仅环境变量，唯一通道）
只检查存在且非空，绝不读取、打印或回显值：
- MySQL → `SQLTUI_DSN_MYSQL`
- Postgres → `SQLTUI_DSN_POSTGRES`
- SQL Server → `SQLTUI_DSN_SQLSERVER`
- Oracle → `SQLTUI_DSN_ORACLE`
- 可选文件通道：`SQLTUI_DSN_FILE`（0600，内容为 DSN）
- SQLite → 不用 DSN，使用 `--driver sqlite --sqlite <已存在的文件>`

环境变量缺失 → 立即停止，提示设置 `SQLTUI_DSN_<ENGINE>`，不降级、不用 `--dsn`、不读配置文件凭据。

### Step 3 执行查询
```bash
sqltui query --driver <kind> --sql "SELECT ..." --max-rows 100
sqltui query --driver <kind> --sql-file query.sql
sqlfile 长 SQL 与 stdin: sqltui query --driver <kind> --sql -
sqltui schema --driver <kind>
sqltui schema --driver <kind> --table <表名>
sqltui query --driver sqlite --sqlite <已存在的文件> --sql "SELECT ..."
```
SQL 规则：只读（SELECT/WITH/EXPLAIN/SHOW/DESCRIBE）；单语句；结尾不带分号；表名不确定先跑 schema。
默认 `--max-rows 200`，上限 1000；Agent 建议显式传 100，可用 `SQLTUI_MAX_ROWS` 改默认值。
可选输出格式：`--format json|ndjson|csv|table`。

### Step 4 解析结果
JSON：`{columns, rows, row_count, truncated, elapsed_ms, schema_version, suggested_action?}`
- `truncated:true` → 提高 `--max-rows`（≤1000）或改写 SQL
- 大结果默认摘要（前 10 行 + 列名 + 统计），`row_count > 20` 不全量倾倒
- 展示为 Markdown 表格，保留 `row_count` / `truncated` 提示

### Step 5 错误处置（优先错误码前缀）
| 错误码 | 退出码 | 动作 |
|---|---|---|
| USAGE | 1 | 检查参数后修正 |
| MISSING_ENV | 1 | 提示设置 `SQLTUI_DSN_<ENGINE>`，不降级 |
| INSECURE_DSN | 1 | 改用 `SQLTUI_DSN_<ENGINE>`；禁用含明文密码的 `--dsn` |
| PROTOCOL_MISMATCH | 1 | 使用 `protocol_version=1` 后重试 |
| NO_TTY | 1 | 改用 `query` / `schema` 非交互命令 |
| SQL_REJECTED | 2 | 改写为只读 SQL |
| DRIVER_MISSING | 3 | 放弃该引擎，不重试 |
| READONLY_SETUP_FAILED | 3 | 检查数据库账号权限与只读会话设置 |
| NO_PRIMARY_KEY | 3 | 该表无主键；手动补 ORDER BY 或去掉 `--deterministic` |
| PLUGIN_UNTRUSTED | 3 | 使用受信插件清单中的官方插件 |
| CONNECT_REFUSED | 3 | 提示启动数据库服务，可原样重试 1 次 |
| AUTH_FAILED | 3 | 检查环境变量中的账号密码 |
| UNKNOWN_TABLE | 3 | 先跑 `sqltui schema` 确认表名 |
| QUERY_FAILED | 3 | 修正 SQL/权限后重试 |
| TIMEOUT | 4 | 检查连接或缩小查询范围（阈值可配） |
| ERROR | 1/3 | 查看具体错误并修正 |

重试预算：同一查询最多 2 次尝试；仅 `CONNECT_REFUSED` 允许原样重试 1 次。
`--format json` 时错误输出为 stderr 单行 JSON：`{code, exit_code, hint, retryable, message}`。

## 2. 凭据安全红线（不可协商）
1. `--dsn` 已废弃；含明文密码时输出 `[INSECURE_DSN]` 并默认拒绝（仅显式 `--allow-plaintext-secret` 可继续），优先使用 `SQLTUI_DSN_<ENGINE>`；禁止密码出现在共享脚本、临时文件与对话中。
2. 禁止读取、打印或 grep `~/.config/sqltui/config.yaml` 等配置凭据；只检查 env 是否存在且非空。
3. 环境变量缺失 → 停止并提示设置 `SQLTUI_DSN_<ENGINE>`，不回退配置文件或命令行。
4. 禁止调用 TUI 入口（`sqltui mysql`、`postgres`、`sqlserver`、`oracle`、`redis`、`openobserve` 及无子命令 `sqltui`）；仅使用 `engines` / `probe` / `query` / `schema` / `doctor` / `quickstart` / `plugin` / `config`。
5. 用户贴出密码 → 提醒轮换，不复述，不写入任何文件或日志。

## 3. 输出脱敏
DSN 输出一律改写为 `user:***@host:port/db`；URL 形式 `scheme://user:***@host:port/db?...`；禁止回显环境变量值。

## 4. 编码与跨平台
PowerShell 下优先读取进程字节流或先执行 `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8`；判断成败只看错误码前缀。PowerShell 不支持 `<` 重定向，长 SQL 用 `Get-Content -Raw q.sql | ... --sql -`。

## 5. 便捷命令
- `sqltui probe --format json`：单次返回 engines + env set/missing（不含值）
- `sqltui doctor --format json`：检查环境变量、插件、配置权限与明文密码风险（不含值）
- `sqltui config init [--path] [--force]`：生成不含 password 字段模板
- `sqltui plugin install <engine> --from <本地目录或file://> [--force]`：需 `sqltui-plugins.sha256` 校验
- `sqltui plugin list`：列出插件
- `sqltui quickstart [engine]`：查看 DSN 格式、env 与常见错误
- 本地查询历史默认关闭；设置 `SQLTUI_HISTORY=on` 开启并自动脱敏写入 `history.ndjson`
- 超时：`--connect-timeout` / `--query-timeout` 或 `SQLTUI_CONNECT_TIMEOUT` / `SQLTUI_QUERY_TIMEOUT`
- 只读强制：`--readonly`（默认行为已只读）

## 6. MISSING_ENV 交互模板
请通过编排层或工具 env 注入能力设置环境变量，不要把真实密码贴进对话或写入 shell history：
- PowerShell 安全输入：
```powershell
$s = Read-Host -AsSecureString
$env:SQLTUI_DSN_MYSQL = [Net.NetworkCredential]::new('', $s).Password
Remove-Variable s
```
- bash 安全输入：
```bash
IFS= read -rsp "SQLTUI_DSN_MYSQL: " SQLTUI_DSN_MYSQL; echo; export SQLTUI_DSN_MYSQL
```
DSN 格式：
```text
mysql     user:pass@tcp(host:port)/db
postgres  postgres://user:pass@host:port/db?sslmode=disable
sqlserver sqlserver://user:pass@host:port?database=db
oracle    oracle://user:pass@host:port/service
```

## 7. 每次查询后自检
- [ ] 命令行无密码、无 `--dsn`
- [ ] 未读取或打印配置文件凭据
- [ ] 输出已脱敏
- [ ] 按错误码处置，未依赖中文关键词
- [ ] `truncated` 已处理
- [ ] 未调用任何 TUI 入口

