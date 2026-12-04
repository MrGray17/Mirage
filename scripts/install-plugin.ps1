[CmdletBinding()]
param(
    [ValidateSet('all', 'codex', 'claude', 'opencode', 'none')]
    [string]$Only = 'all',
    [string]$Version = '1.6.0',
    [string]$Distribution = ''
)

$ErrorActionPreference = 'Stop'
if (-not [Environment]::Is64BitOperatingSystem -or $env:PROCESSOR_ARCHITECTURE -ne 'AMD64') {
    throw 'Mirage currently publishes a Windows x64 frontend only.'
}
if (-not (Get-Command wsl.exe -ErrorAction SilentlyContinue)) {
    throw 'Install WSL2 with Ubuntu: run wsl --install -d Ubuntu in an elevated terminal, finish first-run setup, then rerun this installer.'
}

function Invoke-WSLExact {
    param([string[]]$Arguments)
    & wsl.exe -d $Distribution --exec @Arguments
    if ($LASTEXITCODE -ne 0) { throw "WSL command failed (exit $LASTEXITCODE)." }
}

function Get-BuildInfo {
    param([string]$Binary, [bool]$Linux)
    if ($Linux) {
        $output = & wsl.exe -d $Distribution --exec $Binary version --json
    } else {
        $output = & $Binary version --json
    }
    if ($LASTEXITCODE -ne 0) { throw "Could not run $Binary version." }
    return (($output -join "`n") | ConvertFrom-Json)
}

$distributions = @(& wsl.exe --list --quiet | ForEach-Object { $_.Trim([char]0).Trim() } | Where-Object { $_ -and $_ -notlike 'docker-desktop*' })
if ($LASTEXITCODE -ne 0) { throw 'Could not list WSL distributions.' }
if ($distributions.Count -eq 0) { throw 'No WSL distribution found. Run wsl --install -d Ubuntu and complete first-run setup.' }
if (-not $Distribution) {
    if ('Ubuntu' -in $distributions) { $Distribution = 'Ubuntu' }
    elseif ($distributions.Count -eq 1) { $Distribution = $distributions[0] }
    else { throw "Choose a WSL distribution with -Distribution. Found: $($distributions -join ', ')" }
}
if ($Distribution -notin $distributions) { throw "WSL distribution '$Distribution' was not found." }

$linuxHome = ((& wsl.exe -d $Distribution --exec printenv HOME) -join "`n").Trim()
if ($LASTEXITCODE -ne 0 -or -not $linuxHome.StartsWith('/')) { throw 'Could not find the WSL home directory.' }
$backendDir = "$linuxHome/.local/share/mirage/bin"
$backend = "$backendDir/mirage"
$installRoot = Join-Path $env:LOCALAPPDATA 'Mirage'
$windowsBin = Join-Path $installRoot 'bin'
$frontend = Join-Path $windowsBin 'mirage.exe'
$configPath = Join-Path $installRoot 'config.json'
$temporary = Join-Path ([IO.Path]::GetTempPath()) ('mirage-release-' + [Guid]::NewGuid().ToString('N'))
$transaction = [Guid]::NewGuid().ToString('N')
$windowsStage = Join-Path $windowsBin ".mirage-stage-$transaction.exe"
$windowsBackup = Join-Path $windowsBin ".mirage-backup-$transaction.exe"
$configStage = Join-Path $installRoot ".config-stage-$transaction.json"
$configBackup = Join-Path $installRoot ".config-backup-$transaction.json"
$linuxStage = "$backendDir/.mirage-stage-$transaction"
$linuxBackup = "$backendDir/.mirage-backup-$transaction"
$hadFrontend = $false
$hadBackend = $false
$hadConfig = $false
$switchStarted = $false
$preserveBackups = $false

try {
    New-Item -ItemType Directory -Force -Path $temporary, $windowsBin, $installRoot | Out-Null
    $base = "https://github.com/MrGray17/Mirage/releases/download/v$Version"
    $windowsAsset = "mirage_${Version}_windows_amd64.exe"
    $linuxAsset = "mirage_${Version}_linux_amd64"
    $checksums = Join-Path $temporary 'SHA256SUMS'
    Invoke-WebRequest -Uri "$base/SHA256SUMS" -OutFile $checksums
    foreach ($asset in @($windowsAsset, $linuxAsset)) {
        $destination = Join-Path $temporary $asset
        Invoke-WebRequest -Uri "$base/$asset" -OutFile $destination
        $pattern = '^([0-9a-f]{64})  ' + [regex]::Escape($asset) + '$'
        $matchesFound = @(Get-Content -LiteralPath $checksums | Where-Object { $_ -match $pattern })
        if ($matchesFound.Count -ne 1) { throw "No unique checksum for $asset." }
        $expected = [regex]::Match($matchesFound[0], $pattern).Groups[1].Value
        if ((Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash.ToLowerInvariant() -cne $expected) {
            throw "Checksum mismatch for $asset."
        }
    }

    $sourceWindows = Join-Path $temporary $windowsAsset
    $sourceLinux = Join-Path $temporary $linuxAsset
    $windowsInfo = Get-BuildInfo -Binary $sourceWindows -Linux $false
    if ($windowsInfo.version -ne $Version -or $windowsInfo.commit -cnotmatch '^[0-9a-f]{40}$' -or $windowsInfo.platform -ne 'windows') {
        throw 'The Windows release binary has unexpected build identity.'
    }

    $linuxSource = ((& wsl.exe -d $Distribution --exec wslpath -a -u $sourceLinux) -join "`n").Trim()
    if ($LASTEXITCODE -ne 0 -or -not $linuxSource.StartsWith('/')) { throw 'Could not translate the Linux release path into WSL.' }
    Invoke-WSLExact -Arguments @('mkdir', '-p', '--', $backendDir)
    Copy-Item -LiteralPath $sourceWindows -Destination $windowsStage
    Invoke-WSLExact -Arguments @('install', '-m', '0755', $linuxSource, $linuxStage)
    $linuxInfo = Get-BuildInfo -Binary $linuxStage -Linux $true
    if ($linuxInfo.version -ne $Version -or $linuxInfo.commit -cne $windowsInfo.commit -or $linuxInfo.platform -ne 'linux' -or $linuxInfo.bridge_protocol -ne $windowsInfo.bridge_protocol) {
        throw 'The Windows and Linux release binaries do not match.'
    }

    $config = @{ wsl_distribution = $Distribution; backend = $backend } | ConvertTo-Json
    [IO.File]::WriteAllText($configStage, $config, [Text.UTF8Encoding]::new($false))
    foreach ($path in @($frontend, $configPath)) {
        if ((Test-Path -LiteralPath $path) -and -not (Test-Path -LiteralPath $path -PathType Leaf)) {
            throw "Existing install path is not a file: $path"
        }
    }
    if (Test-Path -LiteralPath $frontend) { $hadFrontend = $true }
    if (Test-Path -LiteralPath $configPath) { $hadConfig = $true }
    & wsl.exe -d $Distribution --exec test -L $backend
    if ($LASTEXITCODE -eq 0) { throw 'The existing WSL backend is a symbolic link.' }
    if ($LASTEXITCODE -ne 1) { throw 'Could not inspect the existing WSL backend.' }
    & wsl.exe -d $Distribution --exec test -e $backend
    if ($LASTEXITCODE -eq 0) {
        Invoke-WSLExact -Arguments @('test', '-f', $backend)
        Invoke-WSLExact -Arguments @('cp', '-p', '--', $backend, $linuxBackup)
        $hadBackend = $true
    } elseif ($LASTEXITCODE -ne 1) { throw 'Could not inspect the existing WSL backend.' }

    $switchStarted = $true
    Invoke-WSLExact -Arguments @('mv', '-f', '--', $linuxStage, $backend)
    if ($hadFrontend) { [IO.File]::Replace($windowsStage, $frontend, $windowsBackup) }
    else { [IO.File]::Move($windowsStage, $frontend) }
    if ($hadConfig) { [IO.File]::Replace($configStage, $configPath, $configBackup) }
    else { [IO.File]::Move($configStage, $configPath) }
    $liveWindows = Get-BuildInfo -Binary $frontend -Linux $false
    $liveLinux = Get-BuildInfo -Binary $backend -Linux $true
    if ($liveWindows.commit -cne $windowsInfo.commit -or $liveLinux.commit -cne $windowsInfo.commit) {
        throw 'Installed frontend and backend did not validate after activation.'
    }
    $null = & $frontend setup --help
    if ($LASTEXITCODE -ne 0) { throw 'Windows-to-WSL bridge smoke check failed.' }

    $userPath = [string][Environment]::GetEnvironmentVariable('Path', 'User')
    if ($windowsBin -notin @($userPath -split ';')) {
        [Environment]::SetEnvironmentVariable('Path', (($userPath.TrimEnd(';') + ';' + $windowsBin).TrimStart(';')), 'User')
    }
    if ($windowsBin -notin @($env:Path -split ';')) { $env:Path += ";$windowsBin" }
    if (-not $hadFrontend) {
        Write-Host "Hey there! Thanks for trying Mirage. It's still under development."
        Write-Host 'Found an issue? Report it at https://github.com/MrGray17/Mirage/issues/new'
        Write-Host 'Have a good time! :)'
    }
    Write-Host "Installed $((& $frontend version) -join ' ') with WSL backend in $Distribution."
} catch {
    $failure = $_.Exception.Message
    if ($switchStarted) {
        try {
            if ($hadBackend) { Invoke-WSLExact -Arguments @('mv', '-f', '--', $linuxBackup, $backend) }
            else { Invoke-WSLExact -Arguments @('rm', '-f', '--', $backend) }
            if ($hadFrontend -and (Test-Path -LiteralPath $windowsBackup)) { [IO.File]::Copy($windowsBackup, $frontend, $true) }
            elseif (-not $hadFrontend -and (Test-Path -LiteralPath $frontend)) { Remove-Item -LiteralPath $frontend -Force }
            if ($hadConfig -and (Test-Path -LiteralPath $configBackup)) { [IO.File]::Copy($configBackup, $configPath, $true) }
            elseif (-not $hadConfig -and (Test-Path -LiteralPath $configPath)) { Remove-Item -LiteralPath $configPath -Force }
        } catch {
            $preserveBackups = $true
            throw "Install failed: $failure. Rollback also failed; recovery copies remain in $windowsBin and $backendDir."
        }
    }
    throw "Mirage install failed: $failure"
} finally {
    try { Invoke-WSLExact -Arguments @('rm', '-f', '--', $linuxStage) } catch { }
    foreach ($path in @($windowsStage, $configStage)) {
        if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path -Force -ErrorAction SilentlyContinue }
    }
    if (-not $preserveBackups) {
        foreach ($path in @($windowsBackup, $configBackup)) {
            if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path -Force -ErrorAction SilentlyContinue }
        }
        try { Invoke-WSLExact -Arguments @('rm', '-f', '--', $linuxBackup) } catch { }
    }
    if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary -Recurse -Force -ErrorAction SilentlyContinue }
}

function Install-MiragePlugin {
    param([string]$Harness)
    if (-not (Get-Command $Harness -ErrorAction SilentlyContinue)) {
        if ($Only -eq 'all') { return }
        throw "Install $Harness first, then rerun this command."
    }
    switch ($Harness) {
        'codex' {
            $installed = (& codex plugin list --marketplace mirage-marketplace --json 2>$null | ConvertFrom-Json).installed
            $existing = @($installed | Where-Object { $_.pluginId -eq 'mirage@mirage-marketplace' })
            if ($existing.Count -gt 0 -and $existing[0].version -eq $Version) {
                Write-Host "Codex already has Mirage plugin $Version."
                break
            }
            if ($existing.Count -gt 0) {
                & codex plugin remove mirage@mirage-marketplace
                if ($LASTEXITCODE -ne 0) { throw 'Could not replace the Codex plugin. Close running Codex sessions and rerun the installer.' }
            }
            $marketplaces = (& codex plugin marketplace list --json | ConvertFrom-Json).marketplaces
            if (@($marketplaces | Where-Object { $_.name -eq 'mirage-marketplace' }).Count -gt 0) {
                & codex plugin marketplace remove mirage-marketplace
                if ($LASTEXITCODE -ne 0) { throw 'Could not refresh the Codex marketplace.' }
            }
            & codex plugin marketplace add MrGray17/Mirage --ref "v$Version"
            if ($LASTEXITCODE -ne 0) { throw 'Could not add the Codex marketplace.' }
            & codex plugin add mirage@mirage-marketplace
            if ($LASTEXITCODE -ne 0) { throw 'Could not install the Codex plugin.' }
        }
        'claude' {
            # The marketplace must match the selected binary release.
            $installed = (& claude plugin list 2>$null) -join "`n"
            if ($installed.Contains('mirage@mirage-marketplace')) {
                & claude plugin uninstall mirage@mirage-marketplace
                if ($LASTEXITCODE -ne 0) { throw 'Could not replace the Claude plugin.' }
            }
            $marketplaces = (& claude plugin marketplace list 2>$null) -join "`n"
            if ($marketplaces.Contains('mirage-marketplace')) {
                & claude plugin marketplace remove mirage-marketplace
                if ($LASTEXITCODE -ne 0) { throw 'Could not refresh the Claude marketplace.' }
            }
            & claude plugin marketplace add "MrGray17/Mirage#v$Version"
            if ($LASTEXITCODE -ne 0) { throw 'Could not add the Claude marketplace.' }
            & claude plugin install mirage@mirage-marketplace
            if ($LASTEXITCODE -ne 0) { throw 'Could not install the Claude plugin.' }
        }
        'opencode' {
            $targetPlugin = "github:MrGray17/Mirage#v${Version}::path:integrations/opencode-plugin"
            # Service inventory can be empty at cold startup. Read persisted
            # configuration without starting it, and replace every old pin.
            $configuration = (& opencode debug config --standalone 2>$null) -join "`n"
            if ($LASTEXITCODE -ne 0 -or -not $configuration) { throw 'Could not inspect OpenCode configuration; no plugin changes made.' }
            try {
                if (-not $configuration.TrimStart().StartsWith('[')) { throw 'Unexpected format' }
                $sources = $configuration | ConvertFrom-Json
            } catch {
                # Configuration may contain credentials. Never echo parse input.
                throw 'Could not parse OpenCode configuration; no plugin changes made.'
            }
            $currentPlugins = @($sources | ForEach-Object { $_.info.plugins } | Where-Object {
                $_ -is [string] -and $_ -cmatch '^github:MrGray17/Mirage#[A-Za-z0-9._/-]+::path:integrations/opencode-plugin$'
            } | Sort-Object -Unique)
            foreach ($currentPlugin in $currentPlugins) {
                & opencode plugin remove $currentPlugin
                if ($LASTEXITCODE -ne 0) { throw 'Could not remove the old OpenCode plugin.' }
            }
            & opencode plugin add $targetPlugin
            if ($LASTEXITCODE -ne 0) { throw 'Could not install the OpenCode plugin.' }
        }
    }
    Write-Host "Configured Mirage for $Harness. Restart the app to load it."
}

$found = 0
if ($Only -eq 'all') {
    $failures = @()
    foreach ($harness in @('codex', 'claude', 'opencode')) {
        if (-not (Get-Command $harness -ErrorAction SilentlyContinue)) { continue }
        $found++
        try { Install-MiragePlugin -Harness $harness } catch {
            $failures += $harness
            Write-Warning "$harness registration failed: $($_.Exception.Message)"
        }
    }
    if ($found -eq 0) {
        Write-Host 'Mirage is installed. No supported coding-agent CLI was found. See the agent integration guide for other clients.'
    }
    if ($failures.Count -gt 0) { throw "Mirage is installed, but registration failed for: $($failures -join ', '). Rerun with -Only and the affected agent name." }
} elseif ($Only -ne 'none') {
    Install-MiragePlugin -Harness $Only
}

# Newer builds also verify the installed agent's plugin registration. Older
# pinned release binaries retain the original scratch-preview check.
$helpText = (& $frontend help) -join "`n"
if ($LASTEXITCODE -ne 0) { throw 'Could not read installed Mirage help.' }
if ($helpText.Contains('  mirage check')) {
    $checkHelp = (& $frontend check --help) -join "`n"
    $checkArgs = @()
    if ($LASTEXITCODE -eq 0 -and $checkHelp.Contains('--agent')) {
        if ($Only -eq 'all' -and $found -gt 0) {
            $checkArgs = @('--agent', 'auto')
        } elseif ($Only -notin @('all', 'none')) {
            $checkArgs = @('--agent', $Only)
        }
    }
    if ($checkArgs.Count -gt 0 -and $checkHelp.Contains('--plugin-version')) {
        $checkArgs += @('--plugin-version', $Version)
    }
    & $frontend check @checkArgs
    if ($LASTEXITCODE -ne 0) { throw 'Mirage integration check failed. See the agent integration guide.' }
}
Write-Host 'Next: restart your agent and ask it to use Mirage to preview an edit.'
Write-Host 'Help: https://github.com/MrGray17/Mirage/blob/main/docs/agent-harnesses.md'
