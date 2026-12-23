# 版本契约（二进制 / CLI / JSON）

- 二进制版本：`sqltui version --format json` 的 `version` / `commit` / `build_date` / `go_version`，由 `-ldflags` 注入。
- CLI 契约版本：命令与 flag 集合；新增为加法，破坏性变更提升主版本。
- JSON 契约版本：`schema_version`，当前 `"1"`；只增不删不改名。

# schema_version 语义

`sqltui query` 与 `sqltui schema` 的 JSON 输出包含 `schema_version` 字段，当前值为 `"1"`。

含义：
- `schema_version` 标识 JSON 输出契约版本；新增字段（只增不删不改名）保持主版本不变。
- 破坏性变更（删除/重命名字段、改变类型或语义）必须提升 `schema_version` 并在 CHANGELOG 中说明迁移方式。
- 消费方应忽略未知字段，并对 `schema_version` 做兼容判断。

字段契约（v1）：

| 命令 | 字段 |
|---|---|
| `query` | `columns`, `rows`, `row_count`, `truncated`, `elapsed_ms`, `schema_version`, `suggested_action?` |
| `schema` | `dialect`, `schema`, `tables`, `schema_version` |
| `probe` | `engines`, `env`, `sqlite_default_exists` |
| 结构化错误（stderr） | `code`, `exit_code`, `hint`, `retryable`, `message` |
