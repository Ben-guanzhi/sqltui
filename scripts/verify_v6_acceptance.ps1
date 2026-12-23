$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$fail = 0
function Report($id, $name, $ok, $detail) {
  if ($ok) { Write-Output "PASS $id $name $detail" }
  else { Write-Output "FAIL $id $name $detail"; $script:fail++ }
}
$bin = Join-Path $root 'sqltui.exe'
& go test ./cmd -run 'TestGolden' -count=1 2>&1 | Out-Null
Report '8.1' 'golden' ($LASTEXITCODE -eq 0) 'TestGolden'

& go test ./cmd -run 'TestSessionNDJSON' -count=1 2>&1 | Out-Null
Report '8.3' 'session-readonly' ($LASTEXITCODE -eq 0) 'session SQL_REJECTED + continue'

& go test ./cmd -run 'TestPaginationDeterminismAndStability' -count=1 2>&1 | Out-Null
Report '8.4' 'pagination-100' ($LASTEXITCODE -eq 0) 'SQLite 100 rows / 10 pages'

& go test ./cmd -run 'TestQueryTimingAndDeterminismWarnings' -count=1 2>&1 | Out-Null
Report '8.5' 'determinism-subset' ($LASTEXITCODE -eq 0) 'strict/deterministic/timing'

& go test ./cmd -run 'TestJSONSchema|TestGoldenAgainstSchema' -count=1 2>&1 | Out-Null
Report '8.7' 'json-schema' ($LASTEXITCODE -eq 0) 'golden schema validation'

& go test ./internal/readonly ./cmd -run 'TestReadonlyBypassCorpusOnDisk|TestAgentTraceReplay' -count=1 2>&1 | Out-Null
$gate = $LASTEXITCODE -eq 0
$db = Join-Path $env:TEMP 'sqltui-v6-acceptance.db'
New-Item -ItemType File -Path $db -Force | Out-Null
& .\readonlycheck.exe -driver sqlite -dsn "file:$db" 2>&1 | Out-Null
$def = $LASTEXITCODE -eq 0
Report '8.8' 'security-gates' ($gate -and $def) "corpus_and_trace=$gate sqlite_double_defense=$def"

if ($fail -gt 0) { Write-Output "V6 ACCEPTANCE FAILED ($fail)"; exit 1 }
Write-Output 'V6 ACCEPTANCE PASSED'
