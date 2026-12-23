param([Parameter(Mandatory=$true)][string]$Entry)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$path = Join-Path $root "CHANGELOG.md"
$text = Get-Content -LiteralPath $path -Raw -Encoding UTF8
if ($text -notmatch "## \[Unreleased\]") { throw "missing [Unreleased] section" }
$marker = "## [Unreleased]`n`n### Added`n"
if ($text.Contains($marker)) {
  $text = $text.Replace($marker, $marker + "- " + $Entry + "`n")
} else {
  $text = $text.Replace("## [Unreleased]`n", "## [Unreleased]`n`n### Added`n- " + $Entry + "`n")
}
Set-Content -LiteralPath $path -Value $text -Encoding UTF8
Write-Output "changelog updated"
