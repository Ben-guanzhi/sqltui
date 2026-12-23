# 错误码与下一步

每条结构化错误包含：发生了什么 / 为什么（message）/ 下一步（hint 与 docs 链接）。

## MISSING_ENV
下一步：设置 `SQLTUI_DSN_<ENGINE>` 后重试。

## INSECURE_DSN
下一步：改用 `SQLTUI_DSN_<ENGINE>` 环境变量；不要使用含明文密码的 `--dsn`。

## PROTOCOL_MISMATCH
下一步：使用 `protocol_version=1` 后重试。

## READONLY_SETUP_FAILED
下一步：检查数据库账号权限与只读会话设置，确认连接可用后重试。

## NO_PRIMARY_KEY
下一步：为该表定义主键，或去掉 `--deterministic` 并手动补 `ORDER BY`。

## SQL_REJECTED
下一步：改写为只读 SQL 后重试。

## VOLATILE_FUNCTION
下一步：`--strict` 下易变函数（如 NOW/RAND/UUID）会被拒绝；改用确定性表达式或去掉 `--strict`。

## COST_EXCEEDED
下一步：增加过滤/索引，或使用 `--allow-expensive` 显式放行。

## UNSTABLE_PAGINATION
下一步：补 `ORDER BY <唯一键>` 后重试。

## CONFIG_CORRUPT
下一步：运行 `sqltui config repair` 从 `.bak` 备份恢复。

## WRITE_FAILED
下一步：检查输出路径权限与磁盘空间后重试。

## INTERNAL_ERROR
下一步：记录 trace id 并向维护者反馈。

## PLUGIN_CRASH
下一步：重启 sqltui 或更换插件；主进程可继续使用其他连接。

## TIMEOUT
下一步：检查连接或缩小查询范围。

## QUERY_FAILED
下一步：修正 SQL 语法或权限后重试。

## USAGE
下一步：检查命令行参数；非交互环境请改用 query/schema。

## PLUGIN_API_MISMATCH
下一步：重建或升级插件到与当前 sqltui 兼容的版本。

## PLUGIN_UNTRUSTED
下一步：使用受信插件清单中的官方插件。

## DRIVER_MISSING
下一步：安装对应插件或重新构建后重试。

## CONNECT_REFUSED
下一步：检查数据库服务与网络，可原样重试 1 次。

## AUTH_FAILED
下一步：检查环境变量中的账号密码。

## UNKNOWN_TABLE
下一步：先执行 `sqltui schema` 确认表名。

## NO_TTY
下一步：改用 query/schema 非交互命令。
