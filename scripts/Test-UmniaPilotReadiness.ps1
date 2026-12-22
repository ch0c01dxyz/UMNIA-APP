#requires -Version 7.4
[CmdletBinding()]
param(
    [string]$StatusDirectory = (Join-Path $env:LOCALAPPDATA 'UMNIA\PilotBackupStatus'),
    [switch]$RequireBroker
)

function Get-PilotDiskShortfall([long]$TotalBytes, [long]$FreeBytes) {
    $target = [long][Math]::Ceiling($TotalBytes / 10.0)
    return [Math]::Max(0L, $target - $FreeBytes)
}

function Get-PilotChecks($Health, $Report, $Tasks, $Workers, [bool]$NeedBroker, [DateTimeOffset]$Now) {
    $checks = [ordered]@{}
    foreach ($name in 'web','api','business_db','admin_db','evidence_store') {
        $checks[$name] = $Health[$name] -is [bool] -and $Health[$name]
    }
    $checks.disk = $Health.disk_total -gt 0 -and (Get-PilotDiskShortfall $Health.disk_total $Health.disk_free) -eq 0
    $checks.ai_policy = ![string]::IsNullOrEmpty($Health.model)
    if ($Health.ai_enabled) { $checks.ai_catalog = $Health.router -and $Health.model_available }

    # Ignore restores. A failed or retention-failed backup must not be hidden by older successes.
    $backup = $Report.events | Where-Object action -CEQ 'backup' | Select-Object -First 1
    $checks.backup_verified = $backup.result -is [string] -and $backup.result -ceq 'verified'
    $checks.backup_fresh = $false
    $checks.backup_schedule = $false
    if ($backup.at -is [DateTime] -and $backup.at.Kind -ne 'Unspecified') {
        $at = [DateTimeOffset]$backup.at
        $checks.backup_fresh = $at -le $Now -and $at -ge $Now.AddHours(-25)
    }
    if ($Report.next -is [DateTime] -and $Report.next.Kind -ne 'Unspecified') {
        $next = [DateTimeOffset]$Report.next
        $checks.backup_schedule = $next -gt $Now -and $next -le $Now.AddHours(25)
    }
    $checks.backup_enabled = $Tasks['UMNIA-Pilot-EncryptedBackup'] -in 'Ready','Running'
    $checks.broker_manual = $Tasks['UMNIA-Pilot-Broker'] -eq 'Disabled'
    $checks.health_manual = $Tasks['UMNIA-Pilot-Health'] -eq 'Disabled'
    $checks.broker_count_ok = $Workers -eq 1 -or (!$NeedBroker -and $Workers -eq 0)
    return $checks
}

# Dot-source only the decision function for offline fixture tests.
if ($MyInvocation.InvocationName -eq '.') { return }
$ErrorActionPreference = 'Stop'
try {
    $health = & "$PSScriptRoot/Publish-UmniaHealth.ps1" -StatusDirectory $StatusDirectory -ProbeOnly
    $info = Get-Item -LiteralPath (Join-Path $StatusDirectory 'history.json')
    if ($info.PSIsContainer -or $info.LinkType -or $info.Length -gt 16384) { throw 'Invalid history.' }
    $report = Get-Content -LiteralPath $info.FullName -Raw | ConvertFrom-Json -AsHashtable -Depth 5
    if ($report.events -isnot [array] -or $report.events.Count -gt 20) { throw 'Invalid events.' }
    $tasks = @{}
    foreach ($task in Get-ScheduledTask -TaskPath '\' -TaskName 'UMNIA-Pilot-*') {
        $tasks[$task.TaskName] = [string]$task.State
    }
    # Only collect process IDs. Never inspect queue contents or send a management request.
    $workers = @(Get-CimInstance Win32_Process -Property ProcessId -Filter "Name LIKE 'python%.exe' AND CommandLine LIKE '%umnia_management_broker.py%'").Count
    $checks = Get-PilotChecks $health $report $tasks $workers $RequireBroker.IsPresent ([DateTimeOffset]::UtcNow)
    $failed = @($checks.Keys | Where-Object { !$checks[$_] })
    [ordered]@{
        at = $health.at
        disk_free_bytes = $health.disk_free
        disk_shortfall_bytes = Get-PilotDiskShortfall $health.disk_total $health.disk_free
        disk_free_percent = [Math]::Round(100 * $health.disk_free / $health.disk_total, 2)
        broker_processes = $workers
        checks = $checks
        failed = $failed
    } | ConvertTo-Json -Depth 3
    if ($failed.Count) { exit 1 }
    exit 0
} catch {
    [Console]::Error.WriteLine('Pilot check unavailable. Verify report directory, history JSON, Docker Desktop and Windows task/process access.')
    exit 2
}
