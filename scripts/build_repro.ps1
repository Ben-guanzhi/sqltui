# Windows-only helper. Canonical cross-platform path:
#   SOURCE_DATE_EPOCH=<unix-seconds> task build
# (tools/builddate honors SOURCE_DATE_EPOCH; Taskfile passes -trimpath -buildvcs=false).
param([string]$Out = "sqltui.exe")
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$commit = (git rev-parse --short HEAD 2>$null)
if (-not $commit) { $commit = "dev" }
$date = if ($env:SOURCE_DATE_EPOCH) {
  [DateTimeOffset]::FromUnixTimeSeconds([int64]$env:SOURCE_DATE_EPOCH).UtcDateTime.ToString("yyyy-MM-ddTHH:mm:ssZ")
} else { "unknown" }
$version = (git describe --tags --always --dirty 2>$null)
if (-not $version) { $version = "dev" }
$ldflags = "-s -w -X github.com/LinPr/sqltui/cmd.Version=$version -X github.com/LinPr/sqltui/cmd.Commit=$commit -X github.com/LinPr/sqltui/cmd.BuildDate=$date"
go build -trimpath -buildvcs=false -ldflags $ldflags -o $Out .
Write-Output "built $Out (version=$version commit=$commit build_date=$date)"
