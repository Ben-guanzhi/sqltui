# Windows-only helper. Canonical generator: `go run ./tools/gengolden`
# (also available as `task golden`) — works on every OS. Kept for parity.
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$exe = Join-Path $root 'sqltui.exe'
if (-not (Test-Path $exe)) { throw "build sqltui.exe first" }
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
# Pin plugin discovery to an empty dir: engine availability in the goldens must
# not depend on which sqltui-plugin-* executables exist beside this binary.
$env:SQLTUI_PLUGIN_DIR = Join-Path ([System.IO.Path]::GetTempPath()) ("sqltui-golden-plugins-" + [guid]::NewGuid())
New-Item -ItemType Directory -Force $env:SQLTUI_PLUGIN_DIR | Out-Null
$g = Join-Path $root 'testdata\golden'
New-Item -ItemType Directory -Force $g | Out-Null
function Capture($outFile, $argList) {
  $old = $ErrorActionPreference
  $ErrorActionPreference = 'Continue'
  & $exe @argList 2>&1 | Out-File -Encoding utf8 -LiteralPath (Join-Path $g $outFile)
  $ErrorActionPreference = $old
}
Capture 'help_root.txt' @('--help')
Capture 'help_query.txt' @('query','--help')
Capture 'help_schema.txt' @('schema','--help')
Capture 'help_engines.txt' @('engines','--help')
Capture 'help_doctor.txt' @('doctor','--help')
Capture 'help_probe.txt' @('probe','--help')
Capture 'help_version.txt' @('version','--help')
Capture 'help_config.txt' @('config','--help')
Capture 'engines.json' @('engines')
Capture 'engines_table.txt' @('engines','--format','table')
$db = Join-Path $env:TEMP 'golden.db'
New-Item -ItemType File -Path $db -Force | Out-Null
Capture 'query_sample.json' @('query','--driver','sqlite','--sqlite',$db,'--sql','SELECT 1 AS ok')
Capture 'schema_sample.json' @('schema','--driver','sqlite','--sqlite',$db)
Capture 'probe_sample.json' @('probe','--format','json')
Capture 'probe.json' @('probe','--format','json')
Capture 'doctor.json' @('doctor','--format','json')
Capture 'version.json' @('version','--format','json')
Capture 'version_sample.json' @('version','--format','json')
Capture 'help_dialects.txt' @('dialects','--help')
Capture 'help_lint.txt' @('lint','--help')
Capture 'help_session.txt' @('session','--help')
Capture 'help_explain.txt' @('explain','--help')
Capture 'help_capabilities.txt' @('capabilities','--help')
Capture 'capabilities.json' @('capabilities','--format','json')
Capture 'dialects.json' @('dialects','--format','json')
$psi = New-Object System.Diagnostics.ProcessStartInfo
$psi.FileName = $exe
$psi.Arguments = 'query --driver mysql --sql "SELECT 1" --format json'
$psi.RedirectStandardError = $true
$psi.RedirectStandardOutput = $true
$psi.UseShellExecute = $false
$p = [System.Diagnostics.Process]::Start($psi)
$errText = $p.StandardError.ReadToEnd()
$p.WaitForExit()
$errText | Out-File -Encoding utf8 -LiteralPath (Join-Path $g 'error_sample.json')
Capture 'lint_portable.json' @('lint','--sql','SELECT "id" FROM t','--target','all')
Capture 'lint_issues.json' @('lint','--sql','SELECT `id` FROM t LIMIT 10','--target','all')
Write-Output "golden generated in $g"
