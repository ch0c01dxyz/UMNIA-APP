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
  $first = & $recordCase -StateDirectory $resolved
  $second = & $recordCase -StateDirectory $resolved
  if ($first -eq $second -or [guid]::Parse($second).ToString('D') -cne [IO.File]::ReadAllText("$gate.case")) {
    throw 'Each new restore must replace the external case UUID before restoring.'
  }
  Set-Content -LiteralPath $lock -Value 'invalid'
  Expect-Denied 'Close the Admin host gate'
  Set-Content -LiteralPath $ComposeFile -Value ($config.Replace('read_only: true','read_only: false'))
  Expect-Denied 'read-only host bind'
  Set-Content -LiteralPath $ComposeFile -Value "services: {business-api: {image: scratch}}"
  Assert-AdminRestoreLocked $NewProject
  Write-Host 'Admin restore gate preflight passed.'
} finally {
  foreach ($path in @("$gate.case",$lock,$normal,$ComposeFile,$gate,$fixture)) {
    if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path }
  }
}
