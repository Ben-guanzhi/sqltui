# 数据类型与列名契约（v1）

- NULL → JSON `null`
- 整数：`|x| ≤ 2^53` 输出 JSON number；超过则输出十进制字符串并记入 `warnings`（`integer > 2^53 encoded as string`）
- 浮点：`NaN` / `±Infinity` 转为 `null` 并记入 `warnings`
- 浮点十进制伪影（如 0.1+0.2）：按 15 位有效数字格式化并记入 `warnings`
- 二进制（`[]byte`）：Base64 编码字符串并记入 `warnings`
- 时间：统一 UTC RFC3339Nano 字符串并记入 `warnings`
- 重名列：按出现顺序确定性去重：`a, a, a_2` → `a, a_1, a_2`；空列名 → `column`
- 告警：`queryOutput.warnings` 为去重后的字符串数组，仅在有转换时输出

官方类型参考：
- MySQL: https://dev.mysql.com/doc/refman/8.0/en/data-types.html
- PostgreSQL: https://www.postgresql.org/docs/current/datatype.html
- SQL Server: https://learn.microsoft.com/sql/t-sql/data-types/data-types-transact-sql
- Oracle: https://docs.oracle.com/en/database/oracle/oracle-database/19/sqlrf/Data-Types.html
- SQLite: https://www.sqlite.org/datatype3.html
