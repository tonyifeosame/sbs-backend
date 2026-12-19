# Static review of bootstrap.sql (Readiness §8.7 step 1), for Windows. Offline:
# reads the file and never connects to PostgreSQL.
#   powershell -File deploy/db/bootstrap/check.ps1 [-Path bootstrap.sql]
param([string]$Path = (Join-Path $PSScriptRoot 'bootstrap.sql'))
$ErrorActionPreference = 'Stop'
$code = (Get-Content -Raw -Encoding UTF8 $Path) -replace '--[^\r\n]*', ''
$failures = @()

foreach ($m in [regex]::Matches($code, '(?i)(\bDATABASE|\\connect)\s+([A-Za-z_][A-Za-z0-9_]*)')) {
    $name = $m.Groups[2].Value.ToLowerInvariant()
    if ($name -notin @('surebetslips', 'surebetslips_test')) { $failures += "other database named: $name" }
}
foreach ($m in [regex]::Matches($code, '(?i)(CREATE|ALTER)\s+ROLE\s+([A-Za-z_][A-Za-z0-9_]*)')) {
    $role = $m.Groups[2].Value.ToLowerInvariant()
    if ($role -notin @('sbs_migrator', 'sbs_app', 'sbs_readonly')) { $failures += "non-SBS role: $role" }
}
$forbidden = @('\bDROP\s', '\bALTER\s+SYSTEM\b', '\bREASSIGN\s+OWNED\b', 'pg_reload_conf', '\bCOPY\b[^;]*\bPROGRAM\b',
               '(?<!NO)\bSUPERUSER\b', '(?<!NO)\bCREATEROLE\b', '(?<!NO)\bCREATEDB\b', 'pg_hba',
               '\bALTER\s+DATABASE\s+(?!surebetslips\b)', '\bPASSWORD\b')
foreach ($p in $forbidden) {
    if ([regex]::IsMatch($code, "(?i)$p")) { $failures += "forbidden pattern: $p" }
}
if ($failures.Count -gt 0) {
    $failures | ForEach-Object { Write-Output "check: $_" }
    exit 1
}
Write-Output "check: $Path passes the static review"
