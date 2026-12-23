# ADR 0002: 凭据仅通过环境变量注入，`--dsn` 废弃

- 状态：已接受
- 背景：命令行参数会进入进程列表与 shell history，明文密码泄露风险高。
- 决策：凭据唯一通道为 `SQLTUI_DSN_<ENGINE>`（或 0600 权限的 `SQLTUI_DSN_FILE`）；`--dsn` 仅在显式 `--allow-plaintext-secret` 下允许并输出 `[INSECURE_DSN]`。
- 后果：所有子命令共享统一解析与脱敏；错误消息与日志不得回显 DSN 值。
