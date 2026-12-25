# Installs an older release, upgrades it while it runs, opens the window and
# uninstalls. Changes the PC (C:\OmniWebServer, hosts, PATH, registry), so it
# runs only on the throwaway machines of GitHub Actions.
#   test-installer.ps1 -Old <Setup.exe> -New <Setup.exe> -Version 1.6.1
param([string]$Old, [string]$New, [string]$Version)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'Only for GitHub Actions: it would replace the Omni Web Server of this PC.' }

$dir = 'C:\OmniWebServer'
$www = 'C:\OmniTestProjects'
$ows = "$dir\ows.exe"
$hosts = "$env:SystemRoot\System32\drivers\etc\hosts"
$runKey = 'HKCU:\Software\OmniWebServer'

function Check([string]$what, [bool]$ok) {
    if (-not $ok) { throw "FAILED: $what" }
    Write-Host "ok: $what"
}
function Run([string]$exe, [string]$arguments) {
    $p = Start-Process $exe $arguments -PassThru
    if (-not $p.WaitForExit(180000)) { $p.Kill(); throw "$exe did not finish in 3 minutes" }
    Check "$(Split-Path $exe -Leaf) exit code 0" ($p.ExitCode -eq 0)
}
function WaitFor([string]$what, [scriptblock]$test) {
    for ($i = 0; $i -lt 60; $i++) { if (& $test) { Write-Host "ok: $what"; return }; Start-Sleep -Milliseconds 500 }
    throw "FAILED after 30 s: $what"
}
function Running { & $ows status *> $null; $LASTEXITCODE -eq 0 }
# The components (Apache, PHP, MySQL) are large downloads from other sites; not tested here.
function SkipDownloads {
    $c = Get-Content "$dir\omni.json" -Raw | ConvertFrom-Json
    $c.PSObject.Properties.Remove('pending_installs')
    [IO.File]::WriteAllText("$dir\omni.json", ($c | ConvertTo-Json -Depth 20))
}

try {
    Write-Host '--- old release'
    New-Item -ItemType Directory -Force "$www\shop" | Out-Null
    Set-Content "$www\shop\index.html" 'keep me'
    Run $Old "/S /WWW=$www /D=$dir"
    SkipDownloads
    Start-Process "$dir\owsw.exe" 'serve --no-browser'
    WaitFor 'the old server runs' { Running }
    WaitFor 'the project is in the hosts file' { (Get-Content $hosts -Raw) -match 'shop\.test' }

    Write-Host '--- upgrade while it runs'
    Run $New "/S /WWW=$www /D=$dir"
    Check 'the new version is installed' ((& $ows version) -match [regex]::Escape($Version))
    Check 'the window is installed' (Test-Path "$dir\OmniDesktop.exe")
    Check 'the old server was stopped' (-not (Running))
    Check 'the projects folder is kept' ((Get-Content "$dir\omni.json" -Raw) -match 'OmniTestProjects')
    $lnk = (New-Object -ComObject WScript.Shell).CreateShortcut("$([Environment]::GetFolderPath('Programs'))\Omni Web Server\Omni Web Server.lnk")
    Check 'the shortcut opens the window' ($lnk.TargetPath -eq "$dir\OmniDesktop.exe")
    SkipDownloads

    Write-Host '--- window'
    Start-Process "$dir\OmniDesktop.exe"
    WaitFor 'the window started the server' { Running }
    WaitFor 'the window is visible' { (Get-Process OmniDesktop -ErrorAction SilentlyContinue).MainWindowTitle -eq 'Omni Web Server' }
    Check 'requests without the key are refused' ((Invoke-WebRequest http://localhost:8800/api/state -SkipHttpErrorCheck).StatusCode -eq 401)
    (Get-Process OmniDesktop).CloseMainWindow() | Out-Null
    WaitFor 'the window closes' { -not (Get-Process OmniDesktop -ErrorAction SilentlyContinue) }
    Check 'the server runs on without the window' (Running)

    Write-Host '--- uninstall'
    # _?= runs the uninstaller in place, so that it can be waited for.
    Run "$dir\uninstall.exe" "/S _?=$dir"
    Check 'the programs are gone' (-not ((Test-Path $ows) -or (Test-Path "$dir\owsw.exe") -or (Test-Path "$dir\OmniDesktop.exe")))
    Check 'nothing runs any more' (-not (Get-Process ows, owsw, OmniDesktop -ErrorAction SilentlyContinue))
    Check 'the hosts file is clean' ((Get-Content $hosts -Raw) -notmatch 'Omni Web Server')
    Check 'PATH is clean' ([Environment]::GetEnvironmentVariable('Path', 'User') -notmatch 'OmniWebServer')
    Check 'the registry key is gone' (-not (Test-Path $runKey))
    Check 'the projects are untouched' ((Get-Content "$www\shop\index.html") -eq 'keep me')
} catch {
    Write-Host "::error::$_"
    Get-Content "$dir\logs\omni.log" -Tail 30 -ErrorAction SilentlyContinue
    exit 1
}
