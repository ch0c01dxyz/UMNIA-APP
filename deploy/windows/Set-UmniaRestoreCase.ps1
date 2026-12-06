[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][string[]]$StateDirectory,
    [scriptblock]$Restore,
    [switch]$CloseGate,
    [switch]$RetryInterrupted
)

$ErrorActionPreference = 'Stop'
function Move-RestoreMarker([string]$Source, [string]$Destination) {
    if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {
        [IO.File]::Move($Source, $Destination)
        return
    }
    if (!('Umnia.RestoreMarker' -as [type])) {
        Add-Type -Namespace Umnia -Name RestoreMarker -MemberDefinition @"
[System.Runtime.InteropServices.DllImport("kernel32.dll", CharSet=System.Runtime.InteropServices.CharSet.Unicode, SetLastError=true)]
public static extern bool MoveFileEx(string existing, string target, uint flags);
"@
    }
    if (![Umnia.RestoreMarker]::MoveFileEx($Source, $Destination, 8)) {
        throw [ComponentModel.Win32Exception]::new([Runtime.InteropServices.Marshal]::GetLastWin32Error())
    }
}
if ($RetryInterrupted -and !$Restore) { throw 'Retry requires the foreground restore action.' }
$states = @(foreach ($path in $StateDirectory) {
    $state = Get-Item -LiteralPath $path -Force
    if (!$state.PSIsContainer -or ($state.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw 'Unexpected restore state directory.'
    }
    $state.FullName.TrimEnd([IO.Path]::DirectorySeparatorChar)
})
$states = @($states | Sort-Object -Unique)
$guards = [Collections.Generic.List[IO.FileStream]]::new()
try {
    foreach ($dir in $states) {
        $guard = Get-Item -LiteralPath "$dir.transition" -Force
        if ($guard.PSIsContainer -or ($guard.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw 'Unexpected transition lock file.'
        }
        $guards.Add([IO.File]::Open($guard.FullName, 'Open', 'ReadWrite', 'None'))
    }
    $caseId = [guid]::NewGuid().ToString('D')
    foreach ($dir in $states) {
        $entries = @(Get-ChildItem -LiteralPath $dir -Force)
        if ($entries.Count -ne 1 -or $entries[0].PSIsContainer -or
            ($entries[0].Attributes -band [IO.FileAttributes]::ReparsePoint) -or $entries[0].Length -ne 0) {
            throw 'Verify the sole empty restore marker.'
        }
        $closing = $CloseGate -and $entries[0].Name -ceq 'normal'
        $retrying = $RetryInterrupted -and $entries[0].Name -ceq 'restore.running'
        if (!$closing -and !$retrying -and $entries[0].Name -cne 'restore.lock') {
            throw 'Close the host restore gate before recording a fresh case.'
        }
        $casePath = "$dir.case"
        if ((Test-Path -LiteralPath $casePath) -and
            ([IO.File]::GetAttributes($casePath) -band [IO.FileAttributes]::ReparsePoint)) {
            throw 'Unexpected link at the host case path.'
        }
        $data = [Text.Encoding]::ASCII.GetBytes($caseId)
        $stream = [IO.File]::Open($casePath, 'Create', 'Write', 'None')
        try {
            $stream.Write($data, 0, $data.Length)
            $stream.Flush($true)
        } finally { $stream.Dispose() }
        if ($Restore -and !$retrying) {
            Move-RestoreMarker $entries[0].FullName (Join-Path $dir 'restore.running')
        } elseif ($closing) {
            Move-RestoreMarker $entries[0].FullName (Join-Path $dir 'restore.lock')
        }
    }
    Write-Output $caseId
    if ($Restore) {
        $global:LASTEXITCODE = 0
        & $Restore
        if ($LASTEXITCODE -ne 0) { throw "Restore command exited with status $LASTEXITCODE." }
        foreach ($dir in $states) {
            Move-RestoreMarker (Join-Path $dir 'restore.running') (Join-Path $dir 'restore.lock')
        }
    }
} finally {
    foreach ($guard in $guards) { $guard.Dispose() }
}
