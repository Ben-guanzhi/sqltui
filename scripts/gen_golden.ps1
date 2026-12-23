$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$exe = Join-Path $root 'sqltui.exe'
if (-not (Test-Path $exe)) { throw "build sqltui.exe first" }
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$g = Join-Path $root 'testdata\golden'
New-Item -ItemType Directory -Force $g | Out-Null
function Capture($outFile, $argList) {
  & $exe @argList 2>&1 | Out-File -Encoding utf8 -LiteralPath (Join-Path $g $outFile)
}
Capture 'help_root.txt' @('--help')
Capture 'help_query.txt' @('query','--help')
Capture 'help_schema.txt' @('schema','--help')
Capture 'help_engines.txt' @('engines','--help')
Capture 'help_doctor.txt' @('doctor','--help')
Capture 'help_probe.txt' @('probe','--help')
Capture 'engines.json' @('engines')
Capture 'engines_table.txt' @('engines','--format','table')
$db = Join-Path $env:TEMP 'golden.db'
New-Item -ItemType File -Path $db -Force | Out-Null
Capture 'query_sample.json' @('query','--driver','sqlite','--sqlite',$db,'--sql','SELECT 1 AS ok')
Capture 'schema_sample.json' @('schema','--driver','sqlite','--sqlite',$db)
Capture 'probe_sample.json' @('probe','--format','json')
Write-Output "golden generated in $g"
