# sqltui CLI 命令清单

| 子命令 | 用途 | 主要 flags | 备注 |
|---|---|---|---|
| `query` | 只读查询（可显式放行写入） | `--driver/--engine`, `--sql/--sql-file`, `--sqlite`, `--format`, `--max-rows`, `--redact`, `--allow-expensive`, `--allow-write`, `--allow-ddl`, `--max-scan-rows`, `--strict`, `--deterministic`, `--profile`, `--slow-query-ms`, `--dsn` | `--dsn` 将在 v1.0 移除 |
| `schema` | 表结构 | `--driver/--engine`, `--sqlite`, `--table`, `--sample`, `--dsn` | `--dsn` 将在 v1.0 移除 |
| `explain` | 执行计划与代价 | `--driver/--engine`, `--sqlite`, `--sql`, `--dsn` | SQLite 如实返回 `estimated:false` |
| `session` | NDJSON 会话（可显式放行写入） | `--driver/--engine`, `--sqlite`, `--format`, `--timeout`, `--session-timeout`, `--max-consecutive-errors`, `--allow-write`, `--allow-ddl`, `--dsn` | 仅支持 `ndjson` |
| `dialects` | 方言矩阵 | `--format`, `--engine` | 只读 |
| `dialectprobe` | 真实能力探针 | `--engine`, `--feature`, `--sqlite` | 结果缓存 testdata/dialects |
| `lint` | 离线可移植性检查 | `--sql`, `--target` | hint 可应用 |
| `engines` | 引擎发现 | `--format` | 输出冻结 |
| `probe` | 环境探测 | `--format` | 不含凭据值 |
| `capabilities` | 机器可读的能力与命令清单 | `--format` | 与 --help 同源 |
| `config` | 配置管理 | `init` | 生成不含密码字段的配置模板 |
| `doctor` | 环境诊断 | `--format`, `--live` | 不输出凭据 |
| `quickstart` | 引擎快速入门 | `--engine` | 显示 DSN、env 与常见错误 |
| `version` | 版本信息 | `--format` | |
| `plugin` | 插件管理 | `install/list` | 受信清单校验 |

写入放行（仅 `query`/`session`）：默认只读；`--allow-write` 放行 DML（INSERT/UPDATE/DELETE/REPLACE/MERGE），`--allow-ddl` 在其之上再放行结构变更（CREATE/ALTER/DROP/TRUNCATE/RENAME/ANALYZE/VACUUM/REINDEX）。放行时跳过数据库会话级只读与快照（告警 `[WRITE_POLICY_ACTIVE]`），语句仍按策略校验；文件/程序访问、权限、锁类拒绝在任何策略下都不可放行。写语句不返回结果集，`json`/`ndjson` 输出带 `rows_affected` 字段。

成本护栏覆盖范围：PostgreSQL / MySQL 用 EXPLAIN 估算代价（阈值 100000）；SQLite 对全表扫描估计行数（`--max-scan-rows`，默认 10000）；SQL Server 与 Oracle 暂不设成本护栏，依赖查询超时与账号权限。

统一错误退出码：0 成功、1 用法/配置、2 只读/成本/分页拒绝、3 执行失败、4 超时。
`--dsn` 已弃用并计划在 v1.0 移除；凭据统一通过 `SQLTUI_DSN_<ENGINE>` 注入。
