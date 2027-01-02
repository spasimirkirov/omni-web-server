# Downloads Apache, PHP, MySQL, PostgreSQL, Redis and Mailpit like a first start does, opens a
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
function Status([string]$site, [string]$path) { [int](curl.exe -s -o NUL -w '%{http_code}' --path-as-is -H "Host: $site" "http://127.0.0.1:$http$path") }
# The page adds one row per visit, so the number also proves that no data is lost.
$script:visits = 0
function Visit([string]$what) { $script:visits++; WaitFor "$what (visit $visits)" 30 { (Site) -eq "visits=$visits" } }
function Post([string]$path, $body) {
    $c = cmd /c "`"$Ows`" --root `"$Root`" connect --no-start 2>nul" | ConvertFrom-Json
    Invoke-RestMethod "$($c.base)$path" -Method Post -ContentType 'application/json' -Body ($body | ConvertTo-Json -Compress) -Headers @{ 'X-Omni-Token' = $c.token }
}
function MySQL { (Api '/api/state').services | Where-Object name -eq 'mysql' }
function UpdateMySQL([string]$expect) {
    $id = (Post '/api/install' @{ component = 'mysqlupdate' }).id
    WaitFor "the update ends: $expect" 240 { $script:task = Api "/api/tasks/$id"; $task.status -ne 'running' }
    Write-Host "     $($task.message) $($task.error)"
    Check "the update ended with $expect" ($task.status -eq $expect)
    WaitFor 'all services run' 60 { Up }
}
function Svc([string]$name) { (Api '/api/state').services | Where-Object name -eq $name }
function UpdateService([string]$name, [string]$expect) {
    $id = (Post '/api/install' @{ component = 'serviceupdate'; version = $name }).id
    WaitFor "the $name update ends: $expect" 120 { $script:task = Api "/api/tasks/$id"; $task.status -ne 'running' }
    Write-Host "     $($task.message) $($task.error)"
    Check "the $name update ended with $expect" ($task.status -eq $expect)
    WaitFor 'all services run' 60 { Up }
}
function Exposed([string]$name) {
    @(Get-NetTCPConnection -State Listen -LocalAddress '0.0.0.0', '::' -ErrorAction SilentlyContinue | ForEach-Object {
        $p = (Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).Path
        if ($p -and $p.StartsWith($Root, 'OrdinalIgnoreCase') -and $p -like "*$name*") { "$(Split-Path $p -Leaf):$($_.LocalPort)" } })
}
function PgStops { @(Select-String -Path "$Root\logs\postgres.log" -Pattern 'database system is shut down').Count }
function CleanStops { @(Select-String -Path "$Root\logs\mysql*.log" -Pattern 'Shutdown complete').Count }

$server = $null; $window = $null
try {
    Write-Host '--- an older MySQL'
    $old = '8.4.6'
    New-Item -ItemType Directory -Force "$Root\bin\mysql" | Out-Null
    curl.exe -sSfL -o "$Root\mysql.zip" "https://cdn.mysql.com/archives/mysql-8.4/mysql-$old-winx64.zip"
    tar.exe -xf "$Root\mysql.zip" -C "$Root\bin\mysql"
    Rename-Item "$Root\bin\mysql\mysql-$old-winx64" "mysql-$old"
    Remove-Item "$Root\mysql.zip"
    $oldMailpit = '1.31.6'
    New-Item -ItemType Directory -Force "$Root\bin\mailpit\mailpit" | Out-Null
    curl.exe -sSfL -o "$Root\mailpit.zip" "https://github.com/axllent/mailpit/releases/download/v$oldMailpit/mailpit-windows-amd64.zip"
    tar.exe -xf "$Root\mailpit.zip" -C "$Root\bin\mailpit\mailpit"
    Remove-Item "$Root\mailpit.zip"
    & $Ows --root $Root init --install 'apache,php,mysql,postgres,redis,mailpit' --path off --admin off --updates off
    $c = Get-Content "$Root\omni.json" -Raw | ConvertFrom-Json
    $c.dashboard_port = 18800; $c.http_port = $http; $c.mysql.port = 13306; $c.redis.port = 16379; $c.postgres.port = 15432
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

    # A plain project, and one that serves only its public folder.
    New-Item -ItemType Directory -Force "$Root\www\shop\.git", "$Root\www\shop\.well-known", "$Root\www\blog\public", "$Root\www\blog\storage\logs", "$Root\www\blog\bootstrap" | Out-Null
    foreach ($f in 'shop\.git\config', 'shop\.well-known\x.txt', 'shop\debug.log', 'shop\a.txt', 'blog\artisan', 'blog\composer.json', 'blog\storage\logs\x.txt', 'blog\public\a.txt') { Set-Content "$Root\www\$f" '{}' }

    Write-Host '--- first start: downloads'
    $env:OMNI_TEST_FAIL_MYSQL = '1'
    Serve
    Remove-Item Env:OMNI_TEST_FAIL_MYSQL
    WaitFor 'everything is downloaded and installed' 600 { -not ((Get-Content "$Root\omni.json" -Raw) -match 'pending_installs') }
    $installed = (Api '/api/state').services | Where-Object installed | ForEach-Object name
    foreach ($s in 'apache', 'mysql', 'postgres', 'redis', 'mailpit') { Check "$s is installed" ($installed -contains $s) }
    WaitFor 'all services run' 90 { Up }
    Visit 'the PHP site writes to MySQL'

    WaitFor 'blog is served from public' 15 { (Status 'blog.test' '/a.txt') -eq 200 }
    foreach ($u in '/.git/config', '/.GIT/config', '/%2egit/config', '/GIT~1/config', '/debug.log', '/debug.LOG') { Check "shop$u is closed" ((Status 'shop.test' $u) -eq 403) }
    foreach ($u in '/a.txt', '/.well-known/x.txt') { Check "shop$u is open" ((Status 'shop.test' $u) -eq 200) }
    foreach ($u in '/shop/.git/config', '/blog/composer.json', '/blog/storage/logs/x.txt', '/blog/') { Check "localhost$u is closed" ((Status 'localhost' $u) -eq 403) }
    foreach ($u in '/', '/shop/a.txt', '/blog/public/a.txt') { Check "localhost$u is open" ((Status 'localhost' $u) -eq 200) }

    $open = Exposed ''
    Check "nothing listens on the network $open" ($open.Count -eq 0)
    Post '/api/settings' @{ lan_access = $true } | Out-Null
    WaitFor 'Other devices on: Apache listens on the network' 30 { (Exposed 'httpd').Count -gt 0 }
    Visit 'the site works'
    Post '/api/settings' @{ lan_access = $false } | Out-Null
    WaitFor 'Other devices off: it no longer does' 30 { (Exposed '').Count -eq 0 }
    Visit 'the site works'

    Write-Host '--- queue and scheduler'
    # A stand-in for Laravel's artisan: says what it was asked for, then works on.
    [IO.File]::WriteAllText("$Root\www\blog\artisan", '<?php file_put_contents(__DIR__."/ran-".strtok($argv[1], ":").".txt", PHP_VERSION." ".implode(" ", array_slice($argv, 1))." ".getmypid()); while (true) sleep(1);')
    function Worker([string]$kind) { (Api '/api/state').workers.blog.$kind.state }
    function Switch-Worker($body) { $c = cmd /c "`"$Ows`" --root `"$Root`" connect --no-start 2>nul" | ConvertFrom-Json; Invoke-RestMethod "$($c.base)/api/sites/blog" -Method Patch -ContentType 'application/json' -Body ($body | ConvertTo-Json -Compress) -Headers @{ 'X-Omni-Token' = $c.token } | Out-Null }
    Switch-Worker @{ queue = $true; schedule = $true }
    WaitFor 'queue:listen and schedule:work run' 20 { (Test-Path "$Root\www\blog\ran-queue.txt") -and (Test-Path "$Root\www\blog\ran-schedule.txt") -and (Worker 'queue') -eq 'running' -and (Worker 'schedule') -eq 'running' }
    $first = [int]((Get-Content "$Root\www\blog\ran-queue.txt" -Raw).Trim() -split ' ')[-1]
    Stop-Process -Id $first -Force
    WaitFor 'the queue is back after a crash' 20 { (Worker 'queue') -eq 'running' -and [int]((Get-Content "$Root\www\blog\ran-queue.txt" -Raw).Trim() -split ' ')[-1] -ne $first }
    $second = [int]((Get-Content "$Root\www\blog\ran-queue.txt" -Raw).Trim() -split ' ')[-1]
    Switch-Worker @{ queue = $false; schedule = $false }
    WaitFor 'both are off' 20 { -not (Worker 'queue') -and -not (Worker 'schedule') -and -not (Get-Process -Id $second -ErrorAction SilentlyContinue) }

    Write-Host '--- backup and restore'
    function Done([string]$what, $t) {
        WaitFor "$what ends" 60 { $script:task = Api "/api/tasks/$($t.id)"; $task.status -ne 'running' }
        Write-Host "     $($task.message) $($task.error)"
    }
    Done 'the backup' (Post '/api/backups' @{ database = 'shop' })
    $file = @((Api '/api/backups').backups)[0].file
    Check "the backup is listed: $file" ($task.status -eq 'done' -and $file -like 'shop_*.sql.gz')
    $saved = $visits
    Visit 'a change after the backup'
    Done 'the restore' (Post '/api/backups/restore' @{ file = $file })
    Check 'the restore worked' ($task.status -eq 'done')
    $script:visits = $saved
    Visit 'the change is gone'
    Check 'the replaced database was backed up' (@((Api '/api/backups').backups | Where-Object kind -eq 'before').Count -eq 1)
    # A backup that the server refuses halfway: the database must come back.
    $bad = "$Root\backups\sql\shop_20200101-000000.sql.gz"
    $gz = New-Object IO.Compression.GZipStream([IO.File]::Create($bad), [IO.Compression.CompressionMode]::Compress)
    $sql = [Text.Encoding]::ASCII.GetBytes("CREATE DATABASE shop; USE shop; CREATE TABLE half (id INT); NOT SQL;`n-- Dump completed`n")
    $gz.Write($sql, 0, $sql.Length); $gz.Close()
    Start-Sleep 1
    Done 'the restore of a bad backup' (Post '/api/backups/restore' @{ file = 'shop_20200101-000000.sql.gz' })
    Check 'it is reported' ($task.status -eq 'error')
    Visit 'the data is still there'

    Write-Host '--- PostgreSQL'
    Post '/api/databases' @{ name = 'pgshop'; server = 'pgsql' } | Out-Null
    New-Item -ItemType Directory -Force "$Root\www\pgshop" | Out-Null
    Set-Content "$Root\www\pgshop\index.php" @"
<?php
`$db = new PDO('pgsql:host=127.0.0.1;port=15432;dbname=pgshop', 'postgres', '');
`$db->exec('CREATE TABLE IF NOT EXISTS visits (id SERIAL PRIMARY KEY, name TEXT)');
`$db->exec("INSERT INTO visits (name) VALUES ('\u{0431}')");
echo 'rows=' . `$db->query('SELECT COUNT(*) FROM visits')->fetchColumn();
"@
    $script:rows = 0
    function PgVisit([string]$what) { $script:rows++; WaitFor "$what (row $rows)" 30 { $(try { (Invoke-WebRequest "http://127.0.0.1:$http/" -Headers @{ Host = 'pgshop.test' } -UseBasicParsing -TimeoutSec 10).Content } catch { "$_" }) -eq "rows=$rows" } }
    PgVisit 'PHP writes to PostgreSQL'
    Done 'its backup' (Post '/api/backups' @{ database = 'pgshop'; server = 'pgsql' })
    $file = @((Api '/api/backups').backups | Where-Object server -eq 'pgsql')[0].file
    Check "the backup is listed: $file" ($task.status -eq 'done' -and $file -like 'pgshop_*.pgsql.gz')
    $saved = $rows
    PgVisit 'a change after the backup'
    Done 'its restore' (Post '/api/backups/restore' @{ file = $file })
    Check 'the restore worked' ($task.status -eq 'done')
    $script:rows = $saved
    PgVisit 'the change is gone'
    $gz = New-Object IO.Compression.GZipStream([IO.File]::Create("$Root\backups\sql\pgshop_20200101-000000.pgsql.gz"), [IO.Compression.CompressionMode]::Compress)
    $sql = [Text.Encoding]::ASCII.GetBytes("CREATE DATABASE pgshop;`n\connect pgshop`nCREATE TABLE half (id INT);`nNOT SQL;`n-- PostgreSQL database dump complete`n")
    $gz.Write($sql, 0, $sql.Length); $gz.Close()
    Start-Sleep 1
    Done 'the restore of a bad backup' (Post '/api/backups/restore' @{ file = 'pgshop_20200101-000000.pgsql.gz' })
    Check 'it is reported' ($task.status -eq 'error')
    PgVisit 'the data is still there'

    Write-Host '--- a MySQL update that fails'
    Post '/api/update/check' @{} | Out-Null
    $new = (MySQL).update
    Check "MySQL $old is offered an update: $new" ((MySQL).version -eq $old -and [version]$new -gt [version]$old)
    UpdateMySQL 'error'
    Check "MySQL $old is back" ((MySQL).version -eq $old)
    Visit 'the data is still there'

    Check "Mailpit $oldMailpit is offered an update: $((Svc 'mailpit').update)" ((Svc 'mailpit').version -eq $oldMailpit -and (Svc 'mailpit').update)
    UpdateService 'mailpit' 'error'
    Check "Mailpit $oldMailpit is back" ((Svc 'mailpit').version -eq $oldMailpit)

    if ($Desktop) {
        Write-Host '--- window'
        $env:OMNI_OWS = $Ows; $env:OMNI_ROOT = $Root
        $window = Start-Process $Desktop -PassThru
        WaitFor 'the window opens' 30 { $window.Refresh(); $window.MainWindowTitle -like 'Omni Web Server - *' }
        Start-Sleep 3
    }

    Write-Host '--- quit'
    $before = CleanStops; $pgBefore = PgStops
    Quit
    if ($window) { WaitFor 'the window closes with the server' 10 { $window.HasExited } }
    # At once, as a user who changes their mind does.
    & $Ows --root $Root connect | Out-Null
    Check 'the first server has ended' $server.HasExited
    Check 'MySQL was closed cleanly' ((CleanStops) -gt $before)
    Check 'PostgreSQL was closed cleanly' ((PgStops) -gt $pgBefore)
    WaitFor 'started again right after quitting' 90 { Up }
    Visit 'the data is still there'

    Write-Host '--- MySQL update'
    Post '/api/update/check' @{} | Out-Null
    UpdateMySQL 'done'
    UpdateService 'mailpit' 'done'
    Check "Mailpit is $((Svc 'mailpit').version) now" ([version](Svc 'mailpit').version -gt [version]$oldMailpit -and -not (Svc 'mailpit').update)
    Check "MySQL is $new now" ((MySQL).version -eq $new -and -not (MySQL).update)
    Check 'the backup is there' (@(Get-ChildItem "$Root\backups\mysql-$old-*" -Directory | Where-Object { Test-Path "$($_.FullName)\ibdata1" }).Count -eq 1)
    Visit 'the data is still there'
    Quit
    WaitFor 'stopped' 30 { Stopped }

    Write-Host '--- Windows shuts down'
    Start-Sleep 1
    Serve
    WaitFor 'all services run' 90 { Up }
    $before = CleanStops; $pgBefore = PgStops
    $t = [Diagnostics.Stopwatch]::StartNew()
    Check 'Windows may shut down' ([Win]::EndSession($server.Id))
    $took = $t.Elapsed.TotalSeconds
    Check ("the databases closed in {0:n1} s (Windows allows 5)" -f $took) ((CleanStops) -gt $before -and (PgStops) -gt $pgBefore -and $took -lt 5)
    Check 'the server ended' ($server.WaitForExit(5000))
    Serve
    WaitFor 'all services run after it' 90 { Up }
    Visit 'the data is still there'
    PgVisit 'the PostgreSQL data too'
} catch {
    Write-Host "::error::$_"
    Write-Host "site: $(Site)"
    foreach ($l in 'omni.log', 'mysql_error.log', 'postgres.log', 'postgres_init.log', 'apache_error.log') { Write-Host "== $l"; Get-Content "$Root\logs\$l" -Tail 15 -ErrorAction SilentlyContinue }
    exit 1
} finally {
    if ($window -and -not $window.HasExited) { $window.Kill() }
    Quit
}
