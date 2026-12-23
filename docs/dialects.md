# SQL 方言差异矩阵

> 查询入口：`sqltui dialects --format json|table`；`sqltui dialectprobe --engine <e> --feature cte|window|limit_offset` 会对真实数据库执行只读探针并缓存到 `testdata/dialects/<engine>.json`。
>
> 实测日期：2026-12-23（WSL Docker：MySQL 8.4.13、PostgreSQL 16、SQL Server 2022、Oracle Free 23/26ai；SQLite 本地文件）。
>
> 实测命令（凭据仅从 WSL 容器环境变量读取，不落盘）：
> - MySQL：`sqltui dialectprobe --engine mysql --feature cte|window|limit_offset`
> - PostgreSQL：`sqltui dialectprobe --engine postgres --feature cte|window|limit_offset`
> - SQL Server：`sqltui dialectprobe --engine sqlserver --feature cte|window|limit_offset`
> - Oracle：`sqltui dialectprobe --engine oracle --feature cte|window|limit_offset`
> - SQLite：`sqltui dialectprobe --engine sqlite --sqlite <db-file> --feature cte|window|limit_offset`
>
> 探针结果：五个引擎的 `cte`、`window`、`limit_offset` 均为 `true`；各引擎缓存文件均含 `probed_at` 与 `features`，`errors` 为空。RETURNING 属于 DML 能力，未在只读探针中执行，矩阵中该行按引擎文档标注。

| 特性 | mysql | postgres | sqlserver | oracle | sqlite |
|---|---|---|---|---|---|
| 分页 | `LIMIT n OFFSET m` | `LIMIT n OFFSET m` | `OFFSET m ROWS FETCH NEXT n ROWS ONLY` | `OFFSET m ROWS FETCH NEXT n ROWS ONLY` | `LIMIT n OFFSET m` |
| 标识符引用 | `` `x` `` | `"x"` | `"x"` | `"x"` | `"x"` |
| 标识符大小写 | `lower_case_table_names` 配置决定 | 小写折叠 | 取决于排序规则 | 大写折叠 | ASCII 不敏感 |
| NULL 排序 | NULL 视为最小 | ASC 时 NULL 在末尾 | NULL 视为最小 | ASC 时 NULL 在末尾 | NULL 视为最小 |
| 布尔类型 | `TINYINT(1)` | `BOOLEAN` | `BIT` | `NUMBER(1)` | `INTEGER` |
| CTE | 支持 | 支持 | 支持 | 支持 | 支持 |
| 窗口函数 | 支持 | 支持 | 支持 | 支持 | 支持 |
| RETURNING | 不支持 | 支持 | 不支持（使用 OUTPUT） | 不支持（PL/SQL RETURNING INTO） | 支持 |

## 迁移提示

- 跨引擎标识符统一使用双引号。
- 分页优先使用 `LIMIT/OFFSET`；SQL Server / Oracle 使用 `OFFSET ... FETCH`（Oracle 12c+）。
- 时间统一使用标准 `CURRENT_TIMESTAMP`。
- `sqltui lint --sql "..." --target all` 离线返回可移植性问题与可应用 hint；应用后应满足 `portable: true`。
