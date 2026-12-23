$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$fail = 0
function Report($id, $name, $ok, $detail) {
  if ($ok) { Write-Output "PASS $id $name $detail" }
  else { Write-Output "FAIL $id $name $detail"; $script:fail++ }
}
& go test ./cmd -run 'TestGolden|TestPIICanary|TestCostGuardAndExplain|TestSingleExecutionPath|TestCLIConsistencyAndHelpQuality|TestJSONSchema|TestGoldenAgainstSchema' -count=1 2>&1 | Out-Null
Report '8.3-8.7' 'v7-gates' ($LASTEXITCODE -eq 0) 'canary/cost/single-path/consistency/schema'
& go test ./internal/ui/popup -count=1 2>&1 | Out-Null
Report '8.5' 'tui-popup' ($LASTEXITCODE -eq 0) 'popup tests'
& go test ./internal/readonly -run TestReadonlyBypassCorpusOnDisk -count=1 2>&1 | Out-Null
Report '8.8' 'readonly-corpus' ($LASTEXITCODE -eq 0) 'bypass corpus'
if ($fail -gt 0) { Write-Output "V7 ACCEPTANCE FAILED ($fail)"; exit 1 }
Write-Output 'V7 ACCEPTANCE PASSED'
