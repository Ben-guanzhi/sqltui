$ErrorActionPreference = "Continue"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
if (-not (Test-Path ".\readonlycheck.exe")) {
  go build -o readonlycheck.exe ./tools/readonlycheck
  if ($LASTEXITCODE -ne 0) { throw "build readonlycheck failed" }
}
$map = @{
  mysql = "SQLTUI_DSN_MYSQL"
  postgres = "SQLTUI_DSN_POSTGRES"
  sqlserver = "SQLTUI_DSN_SQLSERVER"
  oracle = "SQLTUI_DSN_ORACLE"
}
$failed = 0
foreach ($engine in $map.Keys) {
  $varName = $map[$engine]
  $dsn = [Environment]::GetEnvironmentVariable($varName)
  if ([string]::IsNullOrWhiteSpace($dsn)) {
    Write-Output "SKIP $engine ($varName not set)"
    continue
  }
  & .\readonlycheck.exe -driver $engine -dsn $dsn
  if ($LASTEXITCODE -eq 0) { Write-Output "PASS $engine double-defense" }
  else { Write-Output "FAIL $engine double-defense exit=$LASTEXITCODE"; $failed++ }
}
$sqlite = Join-Path $env:TEMP "sqltui-double-defense.db"
if (-not (Test-Path $sqlite)) { New-Item -ItemType File -Path $sqlite -Force | Out-Null }
& .\readonlycheck.exe -driver sqlite -dsn "file:$sqlite"
if ($LASTEXITCODE -eq 0) { Write-Output "PASS sqlite double-defense" } else { Write-Output "FAIL sqlite double-defense"; $failed++ }
if ($failed -gt 0) { exit 1 }
