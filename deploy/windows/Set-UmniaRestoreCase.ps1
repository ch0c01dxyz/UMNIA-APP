[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][string]$StateDirectory,
    [guid]$CaseId = [guid]::NewGuid()
)

$ErrorActionPreference = 'Stop'
$state = Get-Item -LiteralPath $StateDirectory -Force
$entries = @(Get-ChildItem -LiteralPath $state.FullName -Force)
if (!$state.PSIsContainer -or ($state.Attributes -band [IO.FileAttributes]::ReparsePoint) -or
    $entries.Count -ne 1 -or $entries[0].Name -cne 'restore.lock' -or $entries[0].PSIsContainer -or
    ($entries[0].Attributes -band [IO.FileAttributes]::ReparsePoint) -or $entries[0].Length -ne 0) {
    throw 'Close the host restore gate before recording a fresh case.'
}
$path = $state.FullName.TrimEnd([IO.Path]::DirectorySeparatorChar) + '.case'
if ([IO.File]::Exists($path) -and ([IO.File]::GetAttributes($path) -band [IO.FileAttributes]::ReparsePoint)) {
    throw 'Unexpected link at the host case path.'
}
# An interrupted write leaves a missing or incomplete UUID; the issuer must reject it.
$data = [Text.Encoding]::ASCII.GetBytes($CaseId.ToString('D'))
$stream = [IO.File]::Open($path, [IO.FileMode]::Create, [IO.FileAccess]::Write, [IO.FileShare]::None)
try {
    $stream.Write($data, 0, $data.Length)
    $stream.Flush($true)
} finally {
    $stream.Dispose()
}
Write-Output $CaseId.ToString('D')
