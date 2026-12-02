[CmdletBinding()]
param(
    [string]$Version = '1.5.0-beta.1',
    [string]$BaselineVersion = '1.4.4',
    [string]$Distribution = 'Ubuntu'
)

$ErrorActionPreference = 'Stop'
foreach ($value in @($Version, $BaselineVersion)) {
    if ($value -cnotmatch '^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$') { throw 'Invalid release version.' }
}
$installRoot = Join-Path $env:LOCALAPPDATA 'Mirage'
$frontend = Join-Path $installRoot 'bin\mirage.exe'
$configPath = Join-Path $installRoot 'config.json'
if ((Test-Path -LiteralPath $frontend) -or (Test-Path -LiteralPath $configPath)) {
    throw 'This acceptance test requires a clean Windows account with no Mirage install. Existing installation was not changed.'
}
$linuxHome = ((& wsl.exe -d $Distribution --exec printenv HOME) -join "`n").Trim()
if ($LASTEXITCODE -ne 0 -or -not $linuxHome.StartsWith('/') -or $linuxHome.Contains('/../')) {
    throw 'Prepare WSL2 and complete Ubuntu first-run setup before this test.'
}
$backend = "$linuxHome/.local/share/mirage/bin/mirage"
& wsl.exe -d $Distribution --exec test -e $backend
if ($LASTEXITCODE -ne 1) { throw 'The WSL account must have no Mirage backend; nothing was changed.' }
& wsl.exe -d $Distribution --exec test -L $backend
if ($LASTEXITCODE -ne 1) { throw 'The WSL backend path must not be a symlink; nothing was changed.' }

$evidence = Join-Path ([IO.Path]::GetTempPath()) ('mirage-install-acceptance-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $evidence | Out-Null
$binDirectory = Join-Path $installRoot 'bin'
$originalPath = [string][Environment]::GetEnvironmentVariable('Path', 'User')
$hadPathEntry = $binDirectory -in @($originalPath -split ';')

function Install-Release([string]$Release) {
    $source = Invoke-RestMethod -Uri "https://raw.githubusercontent.com/MrGray17/Mirage/v$Release/scripts/install-plugin.ps1"
    & ([scriptblock]::Create($source)) -Only none -Version $Release -Distribution $Distribution | Out-Host
    if (-not $?) { throw "Installer failed for $Release. Preserve its diagnostics." }
    $metadata = (& $frontend version --json) -join "`n"
    if ($LASTEXITCODE -ne 0) { throw 'Installed frontend failed to start.' }
    $info = $metadata | ConvertFrom-Json
    if ($info.version -cne $Release -or $info.commit -cnotmatch '^[0-9a-f]{40}$') { throw 'Unexpected installed build identity.' }
    $linuxMetadata = (& wsl.exe -d $Distribution --exec $backend version --json) -join "`n"
    if ($LASTEXITCODE -ne 0) { throw 'Installed backend failed to start.' }
    $linuxInfo = $linuxMetadata | ConvertFrom-Json
    if ($linuxInfo.commit -cne $info.commit -or $linuxInfo.version -cne $Release) { throw 'Frontend/backend build mismatch.' }
    return $info
}

function Verify-Preview([string]$Label) {
    $json = (& $frontend check --json) -join "`n"
    if ($LASTEXITCODE -ne 0) { throw 'Real MCP readiness check failed.' }
    $report = $json | ConvertFrom-Json
    foreach ($field in @('mcp_stdio_ready', 'capabilities_ready', 'proposal_preview_ready', 'scratch_workspace_unchanged')) {
        if ($report.$field -ne $true) { throw "Readiness field failed: $field" }
    }
    [IO.File]::WriteAllText((Join-Path $evidence "$Label.json"), $json, [Text.UTF8Encoding]::new($false))
}

$null = Install-Release $BaselineVersion
$target = Install-Release $Version
Verify-Preview 'upgraded'

# Remove exactly the files produced by this test, never transaction state or
# directories. Validate the bridge selection before touching either platform.
$bridge = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
if ($bridge.wsl_distribution -cne $Distribution -or $bridge.backend -cne $backend) { throw 'Bridge configuration changed; preserve all files for inspection.' }
& wsl.exe -d $Distribution --exec test -L $backend
if ($LASTEXITCODE -ne 1) { throw 'Backend path changed; preserve all files.' }
& wsl.exe -d $Distribution --exec rm -f -- $backend
if ($LASTEXITCODE -ne 0) { throw 'Could not remove the test backend.' }
Remove-Item -LiteralPath $frontend
Remove-Item -LiteralPath $configPath
if (Test-Path -LiteralPath $frontend) { throw 'Test frontend remains after removal.' }
& wsl.exe -d $Distribution --exec test -e $backend
if ($LASTEXITCODE -ne 1) { throw 'Test backend remains after removal.' }

# Preserve unrelated PATH edits, including any made while the test ran.
if (-not $hadPathEntry) {
    $currentPath = [string][Environment]::GetEnvironmentVariable('Path', 'User')
    $retainedPath = @($currentPath -split ';' | Where-Object { $_ -ine $binDirectory }) -join ';'
    [Environment]::SetEnvironmentVariable('Path', $retainedPath, 'User')
}
$null = Install-Release $Version
Verify-Preview 'reinstalled'
$summary = @{
    schema = 'mirage.clean-windows-install-acceptance/v1'
    result = 'passed'
    version = $Version
    commit = $target.commit
    scope = 'Windows frontend and WSL backend binary lifecycle; native client lifecycle tested separately'
} | ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $evidence 'result.json'), $summary, [Text.UTF8Encoding]::new($false))
Write-Output $summary
Write-Host "Evidence retained at $evidence. Mirage remains installed. No client compatibility claim is established by this test alone."
