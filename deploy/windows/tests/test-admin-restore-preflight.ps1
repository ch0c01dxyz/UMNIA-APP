# Exercise the upgrade preflight against a resolved Compose config with an isolated host bind.
$ErrorActionPreference = 'Stop'
$scriptPath = Join-Path $PSScriptRoot '../Upgrade-UmniaVolume.ps1'
$tokens = $null
$parseErrors = $null
$ast = [Management.Automation.Language.Parser]::ParseFile($scriptPath, [ref]$tokens, [ref]$parseErrors)
if ($parseErrors.Count) { throw 'Upgrade script failed to parse.' }
foreach ($name in 'Get-ComposeFile','Test-ServiceDefined','Get-ServiceContainerOrNull','Invoke-ComposeCapture','Assert-AdminRestoreLocked') {
  $fn = $ast.Find({param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq $name}, $false)
  . ([ScriptBlock]::Create($fn.Extent.Text))
}

$NewProject = 'umnia-gate-fixture-' + [guid]::NewGuid().ToString('N')
$fixture = Join-Path ([IO.Path]::GetTempPath()) $NewProject
$null = New-Item -ItemType Directory $fixture
$ComposeFile = Join-Path $fixture 'compose.yml'
$gate = Join-Path $fixture 'state'
$null = New-Item -ItemType Directory $gate
$lock = Join-Path $gate 'restore.lock'
$normal = Join-Path $gate 'normal'
$config = @'
services:
  admin-api:
    image: scratch
    volumes:
      - type: bind
        source: ./state
        target: /etc/umnia/admin-state
        read_only: true
'@
function Expect-Denied($reason) {
  try { Assert-AdminRestoreLocked $NewProject }
  catch { if ($_.Exception.Message -notlike "*$reason*") { throw }; return }
  throw "Expected refusal for $reason."
}
try {
  Set-Content -LiteralPath $ComposeFile -Value $config
  Expect-Denied 'Close the Admin host gate'
  $null = New-Item -ItemType File $normal
  Expect-Denied 'Close the Admin host gate'
  $null = New-Item -ItemType File $lock
  Expect-Denied 'Close the Admin host gate'
  Remove-Item -LiteralPath $normal
  $resolved = Assert-AdminRestoreLocked $NewProject -ReturnHostState
  $recordCase = Join-Path $PSScriptRoot '../Set-UmniaRestoreCase.ps1'
  $null = New-Item -ItemType File -Path "$gate.transition"
  $first = & $recordCase -StateDirectory $resolved
  $second = & $recordCase -StateDirectory $resolved
  if ($first -eq $second -or [guid]::Parse($second).ToString('D') -cne [IO.File]::ReadAllText("$gate.case")) {
    throw 'Each new restore must replace the external case UUID before restoring.'
  }
  [IO.File]::Move($lock, $normal)
  $null = & $recordCase -StateDirectory $resolved -CloseGate -Restore {
    if (!(Test-Path -LiteralPath (Join-Path $gate 'restore.running')) -or (Test-Path -LiteralPath $normal)) { throw 'Gate did not close.' }
    try { $competing = [IO.File]::Open("$gate.transition", 'Open', 'ReadWrite', 'None') }
    catch [IO.IOException] { return }
    $competing.Dispose()
    throw 'Restore did not retain the transition lock.'
  }
  try { & $recordCase -StateDirectory $resolved -Restore { throw 'restore fixture failure' } | Out-Null }
  catch { if ($_.Exception.Message -ne 'restore fixture failure') { throw } }
  if (Test-Path -LiteralPath $lock) { throw 'Failed restore permitted recovery.' }
  $failedCase = [IO.File]::ReadAllText("$gate.case")
  try { & $recordCase -StateDirectory $resolved -RetryInterrupted -Restore { pwsh -NoProfile -Command 'exit 3' } | Out-Null }
  catch { if ($_.Exception.Message -notmatch 'status 3|exit code 3') { throw } }
  if (!(Test-Path -LiteralPath (Join-Path $gate 'restore.running'))) { throw 'Native restore failure permitted recovery.' }
  $null = & $recordCase -StateDirectory $resolved -RetryInterrupted -Restore { }
  if ([IO.File]::ReadAllText("$gate.case") -ceq $failedCase) { throw 'Interrupted retry reused a case.' }
  if (!(Test-Path -LiteralPath $lock)) { throw 'Completed retry did not permit recovery.' }
  Set-Content -LiteralPath $lock -Value 'invalid'
  Expect-Denied 'Close the Admin host gate'
  Set-Content -LiteralPath $ComposeFile -Value ($config.Replace('read_only: true','read_only: false'))
  Expect-Denied 'read-only host bind'
  Set-Content -LiteralPath $ComposeFile -Value "services: {business-api: {image: scratch}}"
  Assert-AdminRestoreLocked $NewProject
  Write-Host 'Admin restore gate preflight passed.'
} finally {
  foreach ($path in @("$gate.transition","$gate.case",$lock,$normal,(Join-Path $gate 'restore.running'),$ComposeFile,$gate,$fixture)) {
    if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path }
  }
}
