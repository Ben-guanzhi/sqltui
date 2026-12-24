# 第三方依赖许可与供应链门禁

- 许可白名单：MIT / Apache-2.0 / BSD-3-Clause；禁止 AGPL / SSPL 等 copyleft 许可。
- 新增依赖必须同步更新 `go.mod`、`sbom.json`、本文件与 `TestLicense` 白名单。
- 门禁命令：
  - `go test ./cmd -run "TestSBOM|TestLicense|TestComplexity|TestCoverage"`
  - `go run ./tools/sbomgen -out sbom.json`（等价 `task sbom`；`scripts/gen_sbom.ps1` 仅为 Windows 遗留助手）
- 当前直接依赖：bubbletea/lipgloss、dbcore/bindings、miniredis、ansi、go-sql-driver/mysql、parquet-go、fuzzy、cobra、excelize、x/net、yaml.v3、modernc.org/sqlite；Oracle 可选驱动 `github.com/sijms/go-ora/v2`（MIT，仅 `-tags oracle` 引入）。
