# Downloads Apache, PHP, MySQL, Redis and Mailpit like a first start does, opens a
# site that writes to the database, then checks that quitting and a Windows
# shutdown close the databases cleanly. Uses its own ports and an empty folder
# and leaves the hosts file and PATH alone (OMNI_DEV), so it can run next to an
# installed copy.
#   test-components.ps1 -Ows <ows.exe> -Root <new folder> [-Desktop <OmniDesktop.exe>]
param([string]$Ows, [string]$Root, [string]$Desktop)
$ErrorActionPreference = 'Stop'
$env:OMNI_DEV = '1'
if (Test-Path "$Root\omni.json") { throw "$Root is not empty" }
New-Item -ItemType Directory -Force $Root | Out-Null
$Root = (Resolve-Path $Root).Path
$Ows = (Resolve-Path $Ows).Path
$http = 18080
$sw = [Diagnostics.Stopwatch]::StartNew()

Add-Type @'
using System; using System.Runtime.InteropServices;
public static class Win {
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr FindWindowEx(IntPtr p, IntPtr after, string cls, string title);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll")] static extern IntPtr SendMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
  // Only the window of the given process: another Omni Web Server may be running.
  public static IntPtr Tray(uint pid) {
    IntPtr h = IntPtr.Zero;
    while ((h = FindWindowEx(IntPtr.Zero, h, "OmniWebServerTray", null)) != IntPtr.Zero) { uint p; GetWindowThreadProcessId(h, out p); if (p == pid) return h; }
    return IntPtr.Zero;
  }
  public static bool EndSession(uint pid) {
    IntPtr h = Tray(pid);
    if (h == IntPtr.Zero || SendMessage(h, 0x11, IntPtr.Zero, IntPtr.Zero) == IntPtr.Zero) return false;
    SendMessage(h, 0x16, (IntPtr)1, IntPtr.Zero);
    return true;
  }
}
'@

function Check([string]$what, [bool]$ok) {
    if (-not $ok) { throw "FAILED: $what" }
    Write-Host ("{0,4}s ok: {1}" -f [int]$sw.Elapsed.TotalSeconds, $what)
}
function WaitFor([string]$what, [int]$seconds, [scriptblock]$test) {
    for ($end = (Get-Date).AddSeconds($seconds); (Get-Date) -lt $end; Start-Sleep -Milliseconds 300) { if (& $test) { Check $what $true; return } }
    throw "FAILED after $seconds s: $what"
}
function Api([string]$path) {
    $c = cmd /c "`"$Ows`" --root `"$Root`" connect --no-start 2>nul" | ConvertFrom-Json
    if ($c) { Invoke-RestMethod "$($c.base)$path" -Headers @{ 'X-Omni-Token' = $c.token } }
}
# cmd, because Windows PowerShell stops at the first line a program writes to stderr.
function Quit { cmd /c "`"$Ows`" --root `"$Root`" quit >nul 2>&1" }
function Stopped { cmd /c "`"$Ows`" --root `"$Root`" connect --no-start >nul 2>&1"; $LASTEXITCODE -ne 0 }
function Up { $s = try { Api '/api/state' } catch { $null }; $s -and -not ($s.services | Where-Object { $_.installed -and $_.status.state -ne 'running' }) -and ($s.services | Where-Object installed) }
function Serve { $script:server = Start-Process $Ows "--root `"$Root`" serve --no-browser" -PassThru -WindowStyle Hidden }
function Site { try { (Invoke-WebRequest "http://127.0.0.1:$http/" -Headers @{ Host = 'shop.test' } -UseBasicParsing -TimeoutSec 10).Content } catch { "$_" } }
function CleanStops { @(Select-String -Path "$Root\logs\mysql*.log" -Pattern 'Shutdown complete').Count }

$server = $null; $window = $null
try {
    & $Ows --root $Root init --install 'apache,php,mysql,redis,mailpit' --path off --admin off --updates off
    $c = Get-Content "$Root\omni.json" -Raw | ConvertFrom-Json
    $c.dashboard_port = 18800; $c.http_port = $http; $c.mysql.port = 13306; $c.redis.port = 16379
    $c.mailpit.smtp_port = 11025; $c.mailpit.ui_port = 18025; $c.open_browser = $false
    [IO.File]::WriteAllText("$Root\omni.json", ($c | ConvertTo-Json -Depth 20))
    New-Item -ItemType Directory -Force "$Root\www\shop" | Out-Null
    $password = $c.mysql.root_password
    Set-Content "$Root\www\shop\index.php" @"
<?php
mysqli_report(MYSQLI_REPORT_ERROR | MYSQLI_REPORT_STRICT);
`$db = new mysqli('127.0.0.1', 'root', '$password', '', 13306);
`$db->query('CREATE DATABASE IF NOT EXISTS shop');
`$db->query('CREATE TABLE IF NOT EXISTS shop.visits (id INT AUTO_INCREMENT PRIMARY KEY)');
`$db->query('INSERT INTO shop.visits VALUES ()');
echo 'visits=' . `$db->query('SELECT COUNT(*) FROM shop.visits')->fetch_row()[0];
"@

    Write-Host '--- first start: downloads'
    Serve
    WaitFor 'everything is downloaded and installed' 600 { -not ((Get-Content "$Root\omni.json" -Raw) -match 'pending_installs') }
    $installed = (Api '/api/state').services | Where-Object installed | ForEach-Object name
    foreach ($s in 'apache', 'mysql', 'redis', 'mailpit') { Check "$s is installed" ($installed -contains $s) }
    WaitFor 'all services run' 90 { Up }
    WaitFor 'the PHP site writes to MySQL' 20 { (Site) -eq 'visits=1' }

    # Apache is reachable from phones and other PCs on purpose (README, HTTPS); nothing else is.
    $open = @(Get-NetTCPConnection -State Listen -LocalAddress '0.0.0.0', '::' -ErrorAction SilentlyContinue | Where-Object {
        $p = (Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).Path
        $p -and $p.StartsWith($Root, 'OrdinalIgnoreCase') -and $p -notlike '*httpd.exe' } | ForEach-Object { "$((Get-Process -Id $_.OwningProcess).Name):$($_.LocalPort)" })
    Check "only Apache listens on the network $open" ($open.Count -eq 0)

    if ($Desktop) {
        Write-Host '--- window'
        $env:OMNI_OWS = $Ows; $env:OMNI_ROOT = $Root
        $window = Start-Process $Desktop -PassThru
        WaitFor 'the window opens' 30 { $window.Refresh(); $window.MainWindowTitle -eq 'Omni Web Server' }
        Start-Sleep 3
    }

    Write-Host '--- quit'
    $before = CleanStops
    Quit
    if ($window) { WaitFor 'the window closes with the server' 10 { $window.HasExited } }
    # At once, as a user who changes their mind does.
    & $Ows --root $Root connect | Out-Null
    Check 'the first server has ended' $server.HasExited
    Check 'MySQL was closed cleanly' ((CleanStops) -gt $before)
    WaitFor 'started again right after quitting' 90 { Up }
    WaitFor 'the data is still there' 20 { (Site) -eq 'visits=2' }
    Quit
    WaitFor 'stopped' 30 { Stopped }

    Write-Host '--- Windows shuts down'
    Start-Sleep 1
    Serve
    WaitFor 'all services run' 90 { Up }
    $before = CleanStops
    $t = [Diagnostics.Stopwatch]::StartNew()
    Check 'Windows may shut down' ([Win]::EndSession($server.Id))
    $took = $t.Elapsed.TotalSeconds
    Check ("the databases closed in {0:n1} s (Windows allows 5)" -f $took) ((CleanStops) -gt $before -and $took -lt 5)
    Check 'the server ended' ($server.WaitForExit(5000))
    Serve
    WaitFor 'all services run after it' 90 { Up }
    WaitFor 'the data is still there' 20 { (Site) -eq 'visits=3' }
} catch {
    Write-Host "::error::$_"
    Write-Host "site: $(Site)"
    foreach ($l in 'omni.log', 'mysql_error.log', 'apache_error.log') { Write-Host "== $l"; Get-Content "$Root\logs\$l" -Tail 15 -ErrorAction SilentlyContinue }
    exit 1
} finally {
    if ($window -and -not $window.HasExited) { $window.Kill() }
    Quit
}
