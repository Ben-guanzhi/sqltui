# JSON Schema 契约（v1）

位置：`schema/v1/`

| Schema | 对应输出 |
|---|---|
| `query.schema.json` | `sqltui query --format json` |
| `schema.schema.json` | `sqltui schema --format json` |
| `engines.schema.json` | `sqltui engines --format json` |
| `probe.schema.json` | `sqltui probe --format json` |
| `doctor.schema.json` | `sqltui doctor --format json` |
| `dialects.schema.json` | `sqltui dialects --format json` |
| `version.schema.json` | `sqltui version --format json` |
| `error.schema.json` | 结构化错误 `{code,exit_code,hint,retryable,message}` |

门禁测试：`go test ./cmd -run "TestJSONSchema|TestGoldenAgainstSchema"`。
破坏性变更必须提升 schema major 并同步 `schema_version`。
