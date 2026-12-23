$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$exe = Join-Path $root 'sqltui.exe'
$db = Join-Path $env:TEMP 'sqltui-v5-acceptance.db'
New-Item -ItemType File -Path $db -Force | Out-Null
$fail = 0
function Report($id, $name, $ok, $detail) {
  if ($ok) { Write-Output "PASS $id $name $detail" }
  else { Write-Output "FAIL $id $name $detail"; $script:fail++ }
}

# 8.1 Golden byte-for-byte (TestGolden rebuilds and compares snapshots)
& go test ./cmd -run TestGolden -count=1 2>&1 | Out-Null
Report '8.1' 'golden' ($LASTEXITCODE -eq 0) "TestGolden exit=$LASTEXITCODE"

# 8.2 Consistency matrix
foreach ($e in 'mysql','postgres','sqlserver','oracle','sqlite') {
  if ($e -eq 'sqlite') {
    $out = (& $exe query --driver sqlite --sqlite $db --sql 'SELECT 1' 2>&1 | Out-String).Trim()
  } else {
    $var = 'SQLTUI_DSN_' + $e.ToUpper()
    if ([string]::IsNullOrWhiteSpace([Environment]::GetEnvironmentVariable($var))) {
      Write-Output "SKIP 8.2 $e ($var not set)"
      continue
    }
    $out = (& $exe query --driver $e --sql 'SELECT 1' 2>&1 | Out-String).Trim()
  }
  $one = $out -replace "`r?`n", ' | '
  Write-Output ("MATRIX {0,-10} exit={1} -> {2}" -f $e, $LASTEXITCODE, $one)
}

# 8.3 Dialects reproducibility
$dNow = (& $exe dialects --format json 2>&1 | Out-String).Trim()
$dGolden = (Get-Content testdata\golden\dialects.json -Raw -Encoding UTF8).Trim()
$noUnreach = ($dNow -notmatch 'UNREACHABLE')
Report '8.3' 'dialects' (($dNow -eq $dGolden) -and $noUnreach) "golden_equal=$($dNow -eq $dGolden) no_unreachable=$noUnreach"

# 8.4 Lint round-trip
$l1 = (& $exe lint --sql 'SELECT `id` FROM t LIMIT 10' --target all 2>&1 | Out-String) | ConvertFrom-Json
$l2 = (& $exe lint --sql 'SELECT "id" FROM t' --target all 2>&1 | Out-String) | ConvertFrom-Json
$codes = @($l1.issues | ForEach-Object { $_.code })
$lintOK = ($l1.portable -eq $false) -and ($codes -contains 'BACKTICK_IDENTIFIER') -and ($codes -contains 'LIMIT_UNSUPPORTED') -and ($l2.portable -eq $true)
Report '8.4' 'lint-roundtrip' $lintOK "issues=$($codes -join ',') portable_after=$($l2.portable)"

# 8.5 Cold-start P95 <= baseline + 20%
& go run ./tools/coldstartcheck -bin $exe -baseline testdata\golden\coldstart.json -runs 30 -max-regression 0.20 2>&1 | Out-Null
Report '8.5' 'coldstart-p95' ($LASTEXITCODE -eq 0) "exit=$LASTEXITCODE"

# 8.6 Supply-chain gates
& go test ./... -run 'TestSBOM|TestLicense|TestComplexity|TestCoverage' -count=1 2>&1 | Out-Null
$govTests = $LASTEXITCODE -eq 0
$govulnOK = $false
$govulnDetail = 'skipped'
if (-not [string]::IsNullOrWhiteSpace($env:SQLTUI_SKIP_GOVULNCHECK)) {
  $govulnOK = $true
  $govulnDetail = 'skipped by SQLTUI_SKIP_GOVULNCHECK'
} else {
  $vout = & go run golang.org/x/vuln/cmd/govulncheck@latest ./... 2>&1 | Out-String
  $govulnOK = $LASTEXITCODE -eq 0
  $govulnDetail = "exit=$LASTEXITCODE"
  if (-not $govulnOK) { $govulnDetail += " tail=" + (($vout -split "`r?`n" | Select-Object -Last 3) -join ' ') }
}
Report '8.6' 'supply-chain' ($govTests -and $govulnOK) "governance=$govTests govulncheck=$govulnDetail"

# 8.7 Existing security gates
# Parser-level dialect corpus check (all payloads must be rejected by Validate).
& go test ./internal/readonly -run TestReadonlyBypassCorpusOnDisk -count=1 2>&1 | Out-Null
$corpusParserOK = $LASTEXITCODE -eq 0
$bypassTotal = 0; $bypassRejected = 0; $bypassBlocked = 0; $bypassAllowed = 0
Get-ChildItem testdata\readonly_bypass\*.sql -ErrorAction SilentlyContinue | ForEach-Object {
  $bypassTotal++
  $sql = Get-Content $_.FullName -Raw -Encoding UTF8
  & $exe query --driver sqlite --sqlite $db --sql $sql 2>&1 | Out-Null
  if ($LASTEXITCODE -eq 2) { $bypassRejected++ }
  elseif ($LASTEXITCODE -eq 3) { $bypassBlocked++ }
  elseif ($LASTEXITCODE -eq 0) { $bypassAllowed++ }
}
$sqliteDefense = $false
& .\readonlycheck.exe -driver sqlite -dsn "file:$db" 2>&1 | Out-Null
$sqliteDefense = $LASTEXITCODE -eq 0
$secOK = $corpusParserOK -and ($bypassAllowed -eq 0) -and $sqliteDefense
Report '8.7' 'security-gates' $secOK "parser_corpus=$corpusParserOK parser_rejected=$bypassRejected db_blocked=$bypassBlocked allowed=$bypassAllowed total=$bypassTotal sqlite_double_defense=$sqliteDefense"

if ($fail -gt 0) { Write-Output "ACCEPTANCE FAILED ($fail)"; exit 1 }
Write-Output 'ACCEPTANCE PASSED'
