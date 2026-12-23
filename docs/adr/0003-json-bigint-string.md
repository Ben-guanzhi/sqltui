# ADR 0003: JSON 输出中的大整数以字符串保留精度

- 状态：已接受
- 背景：JavaScript/agent 消费 JSON 时，超过 2^53-1 的整数会丢精度。
- 决策：数据保真层对超出安全整数范围的整数序列化为字符串；普通整数保持数值类型。列名去重与单元格归一化在输出前完成，并可通过 `warnings` 字段提示。
- 后果：契约记录于 `docs/contract/data_types.md` 与 `schema_version.md`；新增类型必须补充往返测试。
