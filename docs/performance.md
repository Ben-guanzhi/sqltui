# 冷启动性能契约

`sqltui query` 是进程级调用，冷启动延迟直接叠加到 agent 总耗时。门禁以进程实际墙钟时间统计 P50/P95，每次 30 次采样：

- 基线（v5 改动前，记录于 `testdata/golden/coldstart.json`）：
  - `engines` P95 ≈ 119.6 ms
  - `version` P95 ≈ 129.0 ms
  - `query --driver sqlite SELECT 1` P95 ≈ 153.1 ms
- 验收：改动后 P95 劣化不得超过 20%（`TestColdStartRegression` 对比基线，允许 1.2 倍 + 固定抖动余量）。
- 优化原则：新增子命令不得在 `rootCmd` 初始化路径引入网络或大依赖；保持懒加载，不改变插件加载时机。

## 查询基准与内存上限

命令：`go test ./cmd -run '^$' -bench BenchmarkQuery -benchtime=1x`

- `BenchmarkQueryEmpty`：空表查询（0 行）
- `BenchmarkQuery10Rows`：10 行结果
- `BenchmarkQuery100kRows`：后端读取 10 万行，CLI 输出按 max-rows=1000 截断并标记 truncated
- `BenchmarkQueryWide`：20 行 × 200 列宽表

内存门禁：`go test ./cmd -run TestQueryRSSLimit`。100k 行查询 + JSON 整形连续 3 次后，`HeapAlloc <= 128 MiB`、`Sys` 增长 `<= 256 MiB`。2026-12-23 实测：`heap_alloc=1,720,912`、`sys_delta=9,216,000`，通过。
