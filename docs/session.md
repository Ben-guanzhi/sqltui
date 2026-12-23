# sqltui session 协议（v1）

## 协议
- 启动首行固定输出 `{"protocol_version":"1"}`。
- 之后 stdin/stdout 均为 NDJSON，一行一个请求/响应；stdin EOF 正常退出。
- 请求：`{"op":"query","sql":"SELECT ..."}`、`{"op":"schema"}`、`{"op":"ping"}`。
- 请求可携带 `protocol_version`；不匹配时返回 `PROTOCOL_MISMATCH` 并以用法错误退出。
- 单条 query 成功响应在 `query` JSON 字段基础上增加 `ok:true`、`warnings`、`timing`、`bytes_estimate`。
- 单条失败响应：`{"ok":false,"error":{"code":"SQL_REJECTED","exit_code":2,"hint":"...","retryable":false,"message":"..."}}`，会话继续。

## 只读与安全
- 每条 query 在会话内重新调用 `validateReadOnlySQLFor`（与单次 query 相同的 AST 白名单）。
- 会话连接在建立时执行数据库层只读设置；不提供跳过护栏的路径。
- 分页语句缺少 ORDER BY 时返回 `UNSTABLE_PAGINATION` 并拒绝执行。

## 超时与错误
- `--timeout`：单条语句超时。快照事务路径用 `context.WithTimeout` 直接取消语句；无快照回退路径在截止时间返回 `TIMEOUT`（退出码 4），若后端实现 `Canceler` 会同时取消在途语句，否则服务端语句受自身查询超时约束。
- `--session-timeout`：整个会话墙钟超时，超时返回 `TIMEOUT` 退出码 4。
- `--max-consecutive-errors`：连续失败达到上限终止；单条失败默认不终止会话。

## 快照一致性现状（实测记录）
会话复用单连接，并在后端实现事务能力时开启跨语句只读快照事务：
- SQLite：只读事务；
- PostgreSQL：`SET TRANSACTION ISOLATION LEVEL REPEATABLE READ`；
- MySQL InnoDB：`SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ` 后 `BeginTx`；
- Oracle：`SET TRANSACTION READ ONLY`；
- SQL Server：无通用会话级只读快照，不开启快照事务。

开启快照的会话不在 query 响应中附加 `NO_SNAPSHOT_ISOLATION`。SQL Server，以及不实现 `BeginTx`/`ExecInTx` 的插件或测试后端，或快照事务建立失败时，会话继续工作并在每条 query 的 `warnings` 中附带 `NO_SNAPSHOT_ISOLATION`。未实测前不得声称支持快照一致性。
