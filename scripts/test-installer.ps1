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
    $acl = (Get-Acl $dir).Access
    Check 'other users cannot change the folder' (-not ($acl | Where-Object { $_.IsInherited -or $_.IdentityReference -match 'Authenticated Users|BUILTIN\\Users|Everyone' }))
    Check 'only administrators can change the programs' (-not ((Get-Acl $ows).Access | Where-Object { $_.IdentityReference -notmatch 'SYSTEM|Administrators' -and $_.FileSystemRights -match 'Write|Modify|FullControl' }))
    Check 'it does not run as administrator' ((Get-Content "$dir\omni.json" -Raw) -notmatch 'run_as_admin.: *true')
    $lnk = (New-Object -ComObject WScript.Shell).CreateShortcut("$([Environment]::GetFolderPath('Programs'))\Omni Web Server\Omni Web Server.lnk")
    Check 'the shortcut opens the window' ($lnk.TargetPath -eq "$dir\OmniDesktop.exe")
    SkipDownloads

    Write-Host '--- window'
    Start-Process "$dir\OmniDesktop.exe"
    WaitFor 'the window started the server' { Running }
    WaitFor 'the window is visible' { (Get-Process OmniDesktop -ErrorAction SilentlyContinue).MainWindowTitle -like 'Omni Web Server - *' }
    Check 'requests without the key are refused' ((Invoke-WebRequest http://localhost:8800/api/state -SkipHttpErrorCheck).StatusCode -eq 401)
    (Get-Process OmniDesktop).CloseMainWindow() | Out-Null
    WaitFor 'the window closes' { -not (Get-Process OmniDesktop -ErrorAction SilentlyContinue) }
    Check 'the server runs on without the window' (Running)

    Write-Host '--- helper'
    & $ows quit
    WaitFor 'the server has ended' { -not (Get-Process ows, owsw -ErrorAction SilentlyContinue) }
    New-Item -ItemType Directory -Force "$www\helped" | Out-Null
    # The same user without administrator rights.
    runas.exe /trustlevel:0x20000 "$dir\owsw.exe serve --no-browser"
    WaitFor 'the server runs without administrator rights' { Running }
    $c = & $ows connect --no-start | ConvertFrom-Json
    Check 'it has no administrator rights' (-not (Invoke-RestMethod "$($c.base)/api/state" -Headers @{ 'X-Omni-Token' = $c.token }).admin)
    WaitFor 'the helper adds the new project to the hosts file' { (Get-Content $hosts -Raw) -match '127\.0\.0\.1\s+helped\.(test|local)' }
    Check 'the task did it' ((Get-ScheduledTaskInfo OmniWebServerHelper).LastTaskResult -eq 0 -and (Get-ScheduledTaskInfo OmniWebServerHelper).LastRunTime -gt (Get-Date).AddMinutes(-2))

    Write-Host '--- Update now'
    # The same programs, built to believe that they are version 0.0.1 and to
    # look for releases on this machine.
    $feed = Join-Path $env:RUNNER_TEMP 'feed'
    $name = "OmniWebServer-$Version-Setup.exe"
    New-Item -ItemType Directory -Force "$feed\v$Version" | Out-Null
    Copy-Item $New "$feed\v$Version\$name"
    @(@{ tag_name = "v$Version"; html_url = 'http://127.0.0.1:8899/'; body = 'notes'; assets = @(@{ name = $name; browser_download_url = "http://127.0.0.1:8899/v$Version/$name"; digest = 'sha256:' + (Get-FileHash $New).Hash.ToLower() }) }) |
        ConvertTo-Json -Depth 5 -AsArray | Set-Content "$feed\releases.json"
    $web = Start-Process python "-m http.server 8899 --bind 127.0.0.1 --directory `"$feed`"" -PassThru -WindowStyle Hidden
    WaitFor 'the test release is served' { try { (Invoke-WebRequest http://127.0.0.1:8899/releases.json -UseBasicParsing).StatusCode -eq 200 } catch { $false } }
    & $ows quit
    WaitFor 'the server has ended' { -not (Get-Process ows, owsw -ErrorAction SilentlyContinue) }
    $released = (Get-FileHash $ows).Hash
    go build -ldflags '-X main.updateFrom=0.0.1 -X main.releasesAPI=http://127.0.0.1:8899/releases.json -X main.releaseFiles=http://127.0.0.1:8899/' -o $ows .
    if ($LASTEXITCODE) { throw 'go build failed' }
    Copy-Item $ows "$dir\owsw.exe"
    # Choices of the user that an update must not undo.
    $desktop = "$([Environment]::GetFolderPath('Desktop'))\Omni Web Server.lnk"
    Remove-Item $desktop -ErrorAction SilentlyContinue
    $settings = Get-Content "$dir\omni.json" -Raw
    Start-Process "$dir\OmniDesktop.exe"
    WaitFor 'the window started the old version' { Running }
    $c = & $ows connect --no-start | ConvertFrom-Json
    $h = @{ 'X-Omni-Token' = $c.token }
    $u = Invoke-RestMethod "$($c.base)/api/update/check" -Method Post -Headers $h
    Check "it finds the new version $($u.error)" ($u.available -and $u.can_install -and $u.version -eq $Version)
    $before = (Get-Process OmniDesktop).Id
    Invoke-RestMethod "$($c.base)/api/update/install" -Method Post -Headers $h | Out-Null
    WaitFor 'the programs were replaced' { (Get-FileHash $ows -ErrorAction SilentlyContinue).Hash -eq $released -and (Get-FileHash "$dir\owsw.exe" -ErrorAction SilentlyContinue).Hash -ne $null }
    WaitFor 'the server runs again' { Running }
    WaitFor 'a new window is open' { $w = Get-Process OmniDesktop -ErrorAction SilentlyContinue; $w -and $w.Id -ne $before -and $w.MainWindowTitle -like 'Omni Web Server - *' }
    Check 'the settings are unchanged' ((Get-Content "$dir\omni.json" -Raw) -eq $settings)
    Check 'no desktop shortcut came back' (-not (Test-Path $desktop))
    Stop-Process $web.Id
    (Get-Process OmniDesktop).CloseMainWindow() | Out-Null
    WaitFor 'the window closes again' { -not (Get-Process OmniDesktop -ErrorAction SilentlyContinue) }

    Write-Host '--- uninstall'
    # _?= runs the uninstaller in place, so that it can be waited for.
    Run "$dir\uninstall.exe" "/S _?=$dir"
    Check 'the programs are gone' (-not ((Test-Path $ows) -or (Test-Path "$dir\owsw.exe") -or (Test-Path "$dir\OmniDesktop.exe")))
    Check 'nothing runs any more' (-not (Get-Process ows, owsw, OmniDesktop -ErrorAction SilentlyContinue))
    Check 'the hosts file is clean' ((Get-Content $hosts -Raw) -notmatch 'Omni Web Server')
    Check 'PATH is clean' ([Environment]::GetEnvironmentVariable('Path', 'User') -notmatch 'OmniWebServer')
    Check 'the helper is gone' (-not ((Get-ScheduledTask OmniWebServerHelper -ErrorAction SilentlyContinue) -or (Test-Path "$env:ProgramFiles\Omni Web Server Helper")))
    Check 'the registry key is gone' (-not (Test-Path $runKey))
    Check 'the projects are untouched' ((Get-Content "$www\shop\index.html") -eq 'keep me')
} catch {
    Write-Host "::error::$_"
    Get-Content "$dir\logs\omni.log" -Tail 30 -ErrorAction SilentlyContinue
    exit 1
}
