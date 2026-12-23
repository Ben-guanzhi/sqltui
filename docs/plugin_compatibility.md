# 插件兼容性矩阵

插件是独立二进制 `sqltui-plugin-<engine>[.exe]`，由主程序校验哈希后加载。

插件连接串不再通过 argv 传递（避免明文密码进入进程列表），改为启动后由 stdin 第一行传入 JSON ConnSpec；插件随后输出 JSON banner：`{proto, version, api_version, min_host_version, kind, name}`。

| 主程序版本 | 插件 API | 行为 |
|---|---|---|
| v1.x | 2 | 正常加载；校验 `proto/version/api_version/kind/min_host_version` |
| v1.x | 非 2（含 1 / 缺少字段的旧插件） | 拒绝加载，返回 `[PLUGIN_API_MISMATCH]`，打印主程序/插件双方版本与 API 版本 |
| 升级主程序 | 旧插件缺少 `api_version`（解码为 0） | 明确报错 `[PLUGIN_API_MISMATCH]` 并标注 `legacy plugin`，不静默降级 |
| 插件要求更高主机 | `min_host_version` > 当前主机 | 拒绝加载 `[PLUGIN_API_MISMATCH]`，提示升级 sqltui |

当前内置插件（`cmd/sqltui-plugin-postgres` 等）通过 `pluginsdk.Main` 自动写入 `api_version=2` 与 `min_host_version=0.1.0`；CLI 连接错误会映射为 `[PLUGIN_API_MISMATCH]`，退出码 3，hint 提示重建/升级插件。
