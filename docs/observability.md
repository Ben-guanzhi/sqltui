# 可观测性契约

## query 响应新增字段（加法，兼容旧字段）
- `timing`: `{connect_ms, execute_ms, serialize_ms, total_ms}`
- `bytes_estimate`: JSON 序列化前估算字节数
- `warnings`: 可能包含 `[NONDETERMINISTIC_ORDER]`、`[VOLATILE_FUNCTION]`、`[SLOW_QUERY]`
- `elapsed_ms` 保留原语义（执行阶段耗时）。

## 慢查询与 profile
- `--slow-query-ms`（默认 1000）：执行耗时超过阈值追加 `[SLOW_QUERY]`。
- `--profile <path>`：本地写 CPU profile（不联网）；默认关闭。

## 一致性校验
`total_ms = connect_ms + execute_ms + serialize_ms`，由实现直接按分解值计算，误差为 0。
