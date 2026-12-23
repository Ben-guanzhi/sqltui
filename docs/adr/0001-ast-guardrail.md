# ADR 0001: SQL 只读护栏采用词法/AST 判定而非字符串黑名单

- 状态：已接受
- 背景：仅靠关键字匹配会被注释、字符串、CTE 和多语句绕过。
- 决策：`internal/readonly` 先做 SQL 词法切分，再按首关键字白名单（SELECT/WITH/EXPLAIN/SHOW/DESCRIBE）判定，拒绝多语句与写关键字。
- 后果：新增只读语法必须补充 corpus 与测试；数据库侧仍保留第二道只读防线（只读事务/只读账号）。
