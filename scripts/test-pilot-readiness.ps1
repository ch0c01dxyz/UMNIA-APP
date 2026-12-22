#requires -Version 7.4
# Offline tests, no scheduled tasks, credentials or services required.
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/Test-UmniaPilotReadiness.ps1" -StatusDirectory $PSScriptRoot
$now = [DateTimeOffset]'2026-12-20T00:00:00Z'
$history = '{"events":[{"action":"restore","result":"success"},{"action":"backup","result":"verified","at":"2026-12-19T19:00:00+00:00"}],"next":"2026-12-20T19:00:00+00:00"}' | ConvertFrom-Json -AsHashtable
$tasks = @{
    'UMNIA-Pilot-Broker' = 'Disabled'
    'UMNIA-Pilot-Health' = 'Disabled'
    'UMNIA-Pilot-EncryptedBackup' = 'Ready'
}
$health = @{
    web = $true; api = $true; business_db = $true; admin_db = $true; evidence_store = $true
    disk_free = 10; disk_total = 100; model = 'test/model'; ai_enabled = $false
}
function Assert-PilotChecks([string]$Failures, [int]$Workers = 0, [bool]$NeedBroker = $false) {
    $checks = Get-PilotChecks $health $history $tasks $Workers $NeedBroker $now
    $actual = ($checks.Keys | Where-Object { !$checks[$_] }) -join ','
    if ($actual -ne $Failures) { throw "Expected [$Failures], got [$actual]" }
}
Assert-PilotChecks ''
$health.evidence_store = $false
Assert-PilotChecks 'evidence_store'
$health.evidence_store = 'false'
Assert-PilotChecks 'evidence_store'
$health.Remove('evidence_store')
Assert-PilotChecks 'evidence_store'
$health.evidence_store = $true
if ((Get-PilotDiskShortfall 100 10) -ne 0 -or (Get-PilotDiskShortfall 100 11) -ne 0 -or
    (Get-PilotDiskShortfall 101 10) -ne 1 -or (Get-PilotDiskShortfall 700000000000 45000000000) -ne 25000000000) {
    throw 'Unexpected free-space shortfall'
}
Assert-PilotChecks '' 1 $true
Assert-PilotChecks 'broker_count_ok' 0 $true
Assert-PilotChecks 'broker_count_ok' 2
$health.disk_free = 9
$health.ai_enabled = $true
$health.api = $false
Assert-PilotChecks 'api,disk,ai_catalog'
$health.disk_free = 10
$health.api = $true
$health.router = $health.model_available = $true
$now = $now.AddHours(26)
Assert-PilotChecks 'backup_fresh,backup_schedule'
$history.events[1].result = 'retention_failed'
$history.events[1].at = $now.UtcDateTime.AddMinutes(1)
$history.next = $now.UtcDateTime.AddDays(1)
Assert-PilotChecks 'backup_verified,backup_fresh'
$history.events = @()
$history.next = 'garbled'
$tasks['UMNIA-Pilot-Broker'] = 'Running'
$tasks['UMNIA-Pilot-Health'] = 'Ready'
$tasks['UMNIA-Pilot-EncryptedBackup'] = 'Disabled'
Assert-PilotChecks 'backup_verified,backup_fresh,backup_schedule,backup_enabled,broker_manual,health_manual'
Write-Output 'PASS pilot readiness fixtures'
