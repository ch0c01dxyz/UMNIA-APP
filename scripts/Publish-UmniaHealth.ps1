#requires -Version 7.4
[CmdletBinding()]
param(
    [switch]$ProbeOnly,
    [Parameter(Mandatory)][string]$StatusDirectory,
    [string]$PolicyFile = (Join-Path $env:LOCALAPPDATA 'UMNIA\PilotManagedAI\umnia-ai-policy.json')
)

$ErrorActionPreference = 'Stop'
if (!$IsWindows -or $StatusDirectory -notmatch '^[A-Za-z]:[\\/]') {
    throw 'Use a local Windows directory for the health report.'
}
$directory = Get-Item -LiteralPath $StatusDirectory
$drive = [IO.DriveInfo]::new($directory.FullName)
if (!$directory.PSIsContainer -or $directory.LinkType -or $drive.DriveType -ne 'Fixed') {
    throw 'Use an existing, dedicated directory on a fixed drive.'
}

# Limit Docker calls as well as the probes running inside the containers.
function Invoke-PilotProbe([string[]]$Command) {
    $proc = [Diagnostics.Process]::new()
    try {
        $proc.StartInfo.FileName = Join-Path $env:ProgramFiles 'Docker\Docker\resources\bin\docker.exe'
        $proc.StartInfo.UseShellExecute = $false
        $proc.StartInfo.CreateNoWindow = $true
        $proc.StartInfo.RedirectStandardOutput = $true
        $proc.StartInfo.RedirectStandardError = $true
        foreach ($part in @('--host','npipe:////./pipe/dockerDesktopLinuxEngine','exec') + $Command) {
            $proc.StartInfo.ArgumentList.Add($part)
        }
        $null = $proc.Start()
        $out = $proc.StandardOutput.ReadToEndAsync()
        $null = $proc.StandardError.ReadToEndAsync()
        if (!$proc.WaitForExit(6000)) {
            $proc.Kill()
            return
        }
        if ($proc.ExitCode -eq 0 -and $out.Wait(500)) { return $out.Result }
    } catch { Write-Verbose 'Local Docker probe unavailable.' }
    finally { $proc.Dispose() }
}

$health = [ordered]@{
    at = ''
    web = $false
    api = $false
    business_db = $false
    admin_db = $false
    router = $false
    model = ''
    model_available = $false
    ai_enabled = $false
    disk_free = $drive.AvailableFreeSpace
    disk_total = $drive.TotalSize
}
$health.business_db = $null -ne (Invoke-PilotProbe @(
    'umnia-dr-app-postgres-business-1','pg_isready','-t','2','-U','umnia_bootstrap','-d','umnia_business'
))
$health.admin_db = $null -ne (Invoke-PilotProbe @(
    'umnia-local-admin-postgres-admin-1','pg_isready','-t','2','-U','umnia_admin_bootstrap','-d','umnia_admin'
))
try {
    $ready = Invoke-PilotProbe @(
        'umnia-pilot-policy-pilot-api-1','curl','-q','-fsS','--noproxy','*','--max-filesize','4096',
        '--max-time','4','http://127.0.0.1:18186/readyz'
    ) | ConvertFrom-Json -AsHashtable
    $health.api = $ready.service -ceq 'business-api' -and $ready.status -ceq 'ok' -and
        $ready.checks.http -ceq 'ok' -and $ready.checks.database -ceq 'ok'
} catch { Write-Verbose 'Business readiness unavailable.' }

$port = 20127
try {
    $file = Get-Item -LiteralPath $PolicyFile
    if (!$file.LinkType -and $file.Length -le 1024) {
        $policy = Get-Content -LiteralPath $file.FullName -Raw | ConvertFrom-Json -AsHashtable
        if ($policy -is [Collections.IDictionary] -and $policy.psbase.Count -eq 3 -and
            $policy.enabled -is [bool] -and $policy.model -is [string] -and
            $policy.model -cmatch '\A[A-Za-z0-9]([A-Za-z0-9._/-]{0,159}|[A-Za-z0-9._/-]{0,154}:free)\z' -and
            $policy.base_url -is [string] -and $policy.base_url -cmatch '\Ahttp://localhost:(20127|20128)/v1\z') {
            $port = [int]$Matches[1]
            $health.model = $policy.model
            $health.ai_enabled = $policy.enabled
        }
    }
} catch { Write-Verbose 'AI policy unavailable.' }

$handler = [Net.Http.HttpClientHandler]::new()
$handler.AllowAutoRedirect = $false
$handler.UseProxy = $false
$http = [Net.Http.HttpClient]::new($handler)
$http.Timeout = [TimeSpan]::FromSeconds(12)
$http.MaxResponseContentBufferSize = 4MB
try {
    try {
        $web = $http.GetAsync('http://127.0.0.1:18743/').GetAwaiter().GetResult()
        $health.web = $web.StatusCode -eq 200 -and
            $web.Content.ReadAsStringAsync().GetAwaiter().GetResult() -match '<title[^>]*>[^<]*UMNIA'
    } catch { Write-Verbose 'Business web probe unavailable.' }
    try {
        $response = $http.GetAsync("http://127.0.0.1:$port/v1/models").GetAwaiter().GetResult()
        if ($response.StatusCode -eq 200) {
            $catalog = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult() | ConvertFrom-Json -AsHashtable
            $health.router = $catalog.data -is [array]
            if ($health.router -and $health.model) {
                foreach ($item in $catalog.data) {
                    if ($item.id -is [string] -and $item.id -ceq $health.model) {
                        $health.model_available = $true
                        break
                    }
                }
            }
        }
    } catch { Write-Verbose 'Router catalog unavailable.' }
} finally { $http.Dispose() }

# Only the manual pilot checks use the API container's shared RustFS loopback.
# Keep the Admin health.json contract unchanged.
if ($ProbeOnly) {
    $status = Invoke-PilotProbe @(
        'umnia-pilot-policy-pilot-api-1','curl','-q','-fsS','--noproxy','*','--max-filesize','4096',
        '--max-time','4','--output','/dev/null','--write-out','%{http_code}',
        'http://127.0.0.1:9000/minio/health/ready'
    )
    $health.evidence_store = $status -ceq '200'
}
$health.at = [DateTime]::UtcNow.ToString('o')
if ($ProbeOnly) { return $health }
$stage = Join-Path $directory.FullName ([IO.Path]::GetRandomFileName())
try {
    [IO.File]::WriteAllText($stage, ($health | ConvertTo-Json -Compress))
    [IO.File]::Move($stage, (Join-Path $directory.FullName 'health.json'), $true)
} finally {
    if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage }
}
