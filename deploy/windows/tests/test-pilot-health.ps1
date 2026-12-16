#requires -Version 7.4
# Offline-safe smoke test. Real local endpoints may be down.
$ErrorActionPreference = 'Stop'
$script = Join-Path $PSScriptRoot '../../../scripts/Publish-UmniaHealth.ps1'
$root = [IO.Directory]::CreateTempSubdirectory('umnia-health-').FullName
$policy = Join-Path $root 'policy.json'
$outputFile = Join-Path $root 'health.json'
try {
    $cases = @(
        '{"enabled":true,"model":"demo/private","base_url":"http://localhost:20127/v1@invalid"}',
        '{"enabled":false,"model":"test/demo","base_url":"http://localhost:20127/v1"}'
    )
    foreach ($body in $cases) {
        Set-Content -LiteralPath $policy -Value $body
        & $script -StatusDirectory $root -PolicyFile $policy
        $result = Get-Content -LiteralPath $outputFile -Raw | ConvertFrom-Json -AsHashtable
        $expectedModel = if ($body -eq $cases[0]) { '' } else { 'test/demo' }
        if ($result.Count -ne 11 -or $result.model -cne $expectedModel -or $result.ai_enabled -or
            $result.disk_total -le 0 -or $result.disk_free -lt 0 -or $result.disk_free -gt $result.disk_total -or
            !([DateTimeOffset]$result.at -gt [DateTimeOffset]::UtcNow.AddMinutes(-2))) {
            throw 'Unexpected status report'
        }
        foreach ($key in 'web','api','business_db','admin_db','router','model_available','ai_enabled') {
            if ($result[$key] -isnot [bool]) { throw "Invalid status for $key" }
        }
    }
    if (@(Get-ChildItem -LiteralPath $root -Force).Count -ne 2) { throw 'Unexpected staging file' }
    Write-Output 'PASS pilot health publication, invalid policy rejection and disabled AI'
} finally {
    foreach ($file in $outputFile,$policy) {
        if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file }
    }
    [IO.Directory]::Delete($root, $false)
}
