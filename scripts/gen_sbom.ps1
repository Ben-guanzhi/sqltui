# Windows-only legacy helper. Canonical generator: `go run ./tools/sbomgen -out sbom.json`
# (also `task sbom`).
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$mods = & go list -m -json all 2>$null | Out-String
$entries = @()
foreach ($line in ($mods -split "`n")) {
  $line = $line.Trim()
  if ($line -match '^"Path":\s*"(.*)",?$') { $path = $Matches[1] }
  if ($line -match '^"Version":\s*"(.*)",?$') { $ver = $Matches[1] }
  if ($line -match '^"Sum":\s*"(.*)",?$') {
    $entries += [pscustomobject]@{ path = $path; version = $ver; sum = $Matches[1] }
    $path = $null; $ver = $null
  }
}
$out = [pscustomobject]@{ schema_version = '1'; module = 'github.com/LinPr/sqltui'; dependencies = $entries }
$out | ConvertTo-Json -Depth 6 | Out-File -Encoding utf8 sbom.json
Write-Output "sbom written: sbom.json ($($entries.Count) modules)"
