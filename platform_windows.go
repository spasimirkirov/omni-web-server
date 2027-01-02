//go:build windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	createNoWindow         = 0x08000000
	createNewProcessGroup  = 0x00000200
	detachedProcess        = 0x00000008
	jobObjectExtendedLimit = 9
	jobKillOnClose         = 0x00002000
	jobBreakawayOK         = 0x00000800
)

func exeName(n string) string { return n + ".exe" }

func hiddenCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

type jobBasicLimit struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount, WriteOperationCount, OtherOperationCount uint64
	ReadTransferCount, WriteTransferCount, OtherTransferCount    uint64
}

type jobExtendedLimit struct {
	Basic                 jobBasicLimit
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObject    = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJob  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJob = kernel32.NewProc("AssignProcessToJobObject")
	procGetCurrentProcess  = kernel32.NewProc("GetCurrentProcess")
	procGetConsoleWindow   = kernel32.NewProc("GetConsoleWindow")
	procMessageBox         = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
)

// hasConsole is false for owsw.exe (built with -H windowsgui), which the
// shortcuts and the autostart entry use so no console window appears.
func hasConsole() bool {
	h, _, _ := procGetConsoleWindow.Call()
	return h != 0
}

func showError(msg string) {
	title, _ := syscall.UTF16PtrFromString("Omni Web Server")
	text, _ := syscall.UTF16PtrFromString(msg)
	const mbIconError = 0x10
	procMessageBox.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), mbIconError)
}

// singleInstance claims a per-user mutex so only one Omni Web Server runs at
// a time, whichever folder it is in. The handle stays open until exit.
func singleInstance() bool {
	name, _ := syscall.UTF16PtrFromString(`Local\OmniWebServer.Serve`)
	const errorAlreadyExists = syscall.Errno(183)
	// One that is just quitting holds it a moment longer than its port.
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		h, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(name)))
		if h != 0 && err != errorAlreadyExists {
			return true
		}
		if h != 0 {
			_ = syscall.CloseHandle(syscall.Handle(h))
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// runSetup starts the installer of an update. It must outlive this server, so
// it cannot be a child in the job object: a short-lived helper outside of it
// ("ows run-setup") starts it.
func (a *App) runSetup(file, sum string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	const createBreakawayFromJob = 0x01000000
	cmd := exec.Command(exe, "--root", a.root, "run-setup", file, sum)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | createBreakawayFromJob}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("the update was not installed: %s", strings.TrimPrefix(strings.TrimSpace(string(out)+" "+err.Error()), "error: "))
	}
	return nil
}

func cmdRunSetup(root string, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: run-setup <file> <sha256>")
	}
	// Nobody can replace the file between this check and its start: others may only read it.
	name, err := syscall.UTF16PtrFromString(args[0])
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), args[0])
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), args[1]) {
		return errors.New("the installer was changed after the download")
	}
	setup := []string{"/S", "/UPDATE"}
	if isAdmin() {
		setup = append(setup, "/ELEVATED") // start the server as administrator again
	}
	window, _, _ := user32.NewProc("GetForegroundWindow").Call()
	// /D has to be last and unquoted, so it is not an argument like the others.
	return startElevatedLine(args[0], strings.Join(setup, " ")+" /D="+root, window)
}

// freeBytes is the free space on the drive of dir (0 when unknown).
func freeBytes(dir string) int64 {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0
	}
	var free int64
	kernel32.NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0)
	return free
}

// systemVersion is for problem reports: "Windows 11 (build 26300)".
func systemVersion() string {
	var v struct {
		size, major, minor, build, platform uint32
		csd                                 [128]uint16
	}
	v.size = uint32(unsafe.Sizeof(v))
	// Not GetVersionEx, which answers with the version in the program's manifest.
	syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion").Call(uintptr(unsafe.Pointer(&v)))
	name := fmt.Sprint(v.major)
	if v.major == 10 && v.build >= 22000 {
		name = "11"
	}
	return fmt.Sprintf("Windows %s (build %d)", name, v.build)
}

// signalMySQLStop asks a server started by us for a clean shutdown through the
// event it creates for that (MySQL 8.4 and older ones or MariaDB name it differently).
func signalMySQLStop(pid int) bool {
	if pid == 0 {
		return false
	}
	const eventModifyState = 0x0002
	for _, format := range []string{"mysqld%d_shutdown", "MySQLShutdown%d"} {
		name, _ := syscall.UTF16PtrFromString(fmt.Sprintf(format, pid))
		h, _, _ := kernel32.NewProc("OpenEventW").Call(eventModifyState, 0, uintptr(unsafe.Pointer(name)))
		if h == 0 {
			continue
		}
		r, _, _ := kernel32.NewProc("SetEvent").Call(h)
		_ = syscall.CloseHandle(syscall.Handle(h))
		if r != 0 {
			return true
		}
	}
	return false
}

// signalPostgresStop asks for a "fast" shutdown: open connections end, data is
// written. PostgreSQL takes its signals through a pipe; like for MySQL, no other
// program is needed, which Windows may refuse to start while it shuts down.
func signalPostgresStop(pid int) error {
	if pid == 0 {
		return errors.New("PostgreSQL does not run")
	}
	f, err := os.OpenFile(fmt.Sprintf(`\\.\pipe\pgsignal_%d`, pid), os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	const sigint = 2
	if _, err := f.Write([]byte{sigint}); err != nil {
		return err
	}
	_, err = f.Read(make([]byte, 1)) // its answer: the signal has arrived
	return err
}

// initProcessGroup puts Omni Web Server in a job object that kills every child
// (Apache, php-cgi, mysqld) when Omni Web Server exits, even if it is closed abruptly.
func initProcessGroup() {
	h, _, _ := procCreateJobObject.Call(0, 0)
	if h == 0 {
		return
	}
	var info jobExtendedLimit
	info.Basic.LimitFlags = jobKillOnClose | jobBreakawayOK // runSetup
	r, _, _ := procSetInformationJob.Call(h, jobObjectExtendedLimit, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if r == 0 {
		return
	}
	// The handle is never closed on purpose: the job ends (and kills the
	// children) only when this process exits.
	self, _, _ := procGetCurrentProcess.Call()
	_, _, _ = procAssignProcessToJob.Call(h, self)
}

func terminateTree(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = hiddenCommand("taskkill", "/T", "/F", "/PID", fmt.Sprint(cmd.Process.Pid)).Run()
	}
}

func killTree(cmd *exec.Cmd) {
	terminateTree(cmd)
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func isAdmin() bool {
	f, err := os.Open(`\\.\PHYSICALDRIVE0`)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: detachedProcess | createNewProcessGroup}
}

func openURL(url string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func openFolder(path string) error {
	return exec.Command("explorer", filepath.FromSlash(path)).Start()
}

func openTerminal(dir string, env []string) error {
	// Raw command line: start's first quoted argument is the window title and
	// Go's argument quoting would turn it into the program name.
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: fmt.Sprintf(`cmd.exe /C start "Omni" /D "%s" cmd.exe /K`, dir)}
	cmd.Env = env
	return cmd.Start()
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// elevatedWriteHosts asks for administrator rights (UAC) to replace the hosts file.
// runElevatedWait runs a program as administrator and returns its exit code, or
// -1 when it did not start or did not end in time. Its output cannot be read.
func runElevatedWait(timeout time.Duration, exe string, args []string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	ps := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", elevatedScript(exe, args, " -Verb RunAs"))
	stop := context.AfterFunc(ctx, func() {
		if ps.Process != nil {
			_ = ps.Process.Kill()
		}
	})
	defer stop()
	out, err := ps.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return -1, fmt.Errorf("it did not finish in %d minutes", int(timeout.Minutes()))
	}
	code, convErr := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || convErr != nil {
		return -1, errors.New("Windows needs your permission for this, and it was not given")
	}
	if code != 0 {
		return code, fmt.Errorf("exit status %#x", uint32(code))
	}
	return 0, nil
}

// elevatedScript prints the exit code: nothing is printed when the prompt is declined.
func elevatedScript(exe string, args []string, verb string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	return fmt.Sprintf("$ErrorActionPreference = 'Stop'; $p = Start-Process -FilePath %s -ArgumentList %s%s -WindowStyle Hidden -Wait -PassThru; $p.ExitCode",
		psQuote(exe), psQuote(strings.Join(quoted, " ")), verb)
}

func elevatedWriteHosts(path, content string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "omni-hosts-*.txt")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, err = f.WriteString(content)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	ps := fmt.Sprintf("$p = Start-Process -FilePath %s -ArgumentList @('hosts-apply', %s, %s) -Verb RunAs -WindowStyle Hidden -Wait -PassThru; exit $p.ExitCode",
		psQuote(exe), psQuote(`"`+tmp+`"`), psQuote(`"`+path+`"`))
	out, err := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", ps).CombinedOutput()
	if err != nil {
		return fmt.Errorf("updating hosts as administrator failed (UAC declined?): %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func flushDNS() { _ = hiddenCommand("ipconfig", "/flushdns").Run() }

func defaultHostsFile() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "drivers", "etc", "hosts")
}

func portOwner(port int) string {
	out, err := hiddenCommand("netstat", "-ano", "-p", "TCP").Output()
	if err != nil {
		return ""
	}
	suffix := fmt.Sprintf(":%d", port)
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 5 && strings.HasSuffix(f[1], suffix) && strings.EqualFold(f[3], "LISTENING") {
			pid := f[4]
			name := ""
			if t, err := hiddenCommand("tasklist", "/FI", "PID eq "+pid, "/FO", "CSV", "/NH").Output(); err == nil {
				if parts := strings.Split(string(t), ","); len(parts) > 0 {
					name = strings.Trim(strings.TrimSpace(parts[0]), `"`)
				}
			}
			if pid == "4" {
				name = "System (IIS / http.sys / World Wide Web Publishing service)"
			}
			return fmt.Sprintf(" by PID %s %s", pid, name)
		}
	}
	return ""
}

// addToUserPath prepends dir to the user's PATH (registry HKCU\Environment);
// Windows broadcasts the change so new terminals and IDEs pick it up.
func addToUserPath(dir string) error {
	return runPowerShell(fmt.Sprintf(`$d=%s; $p=[Environment]::GetEnvironmentVariable('Path','User'); if (-not $p) {$p=''}
if (($p -split ';') -notcontains $d) { [Environment]::SetEnvironmentVariable('Path', ($d + ';' + $p).TrimEnd(';'), 'User') }`, psQuote(dir)), false)
}

func removeFromUserPath(dir string) error {
	return runPowerShell(fmt.Sprintf(`$d=%s; $p=[Environment]::GetEnvironmentVariable('Path','User')
if ($p -and (($p -split ';') -contains $d)) { [Environment]::SetEnvironmentVariable('Path', ((($p -split ';') | Where-Object { $_ -and $_ -ne $d }) -join ';'), 'User') }`, psQuote(dir)), false)
}

const registryKey = `HKCU:\Software\OmniWebServer`

// writeRegistry replaces HKCU\Software\OmniWebServer with the given values and
// sets the OMNI_WEB_SERVER_HOME user variable, so IDEs and scripts can find the stack.
func writeRegistry(vals map[string]map[string]string) error {
	var b strings.Builder
	// Replace the subkeys (PHP versions come and go) but keep values other tools
	// wrote on the main key, such as the installer's language choice.
	fmt.Fprintf(&b, "$ErrorActionPreference='Stop'\nGet-ChildItem -Path %s -ErrorAction SilentlyContinue | Remove-Item -Recurse\n", psQuote(registryKey))
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		path := registryKey
		if k != "" {
			path += `\` + k
		}
		fmt.Fprintf(&b, "New-Item -Path %s -Force | Out-Null\n", psQuote(path))
		for n, v := range vals[k] {
			fmt.Fprintf(&b, "New-ItemProperty -Path %s -Name %s -Value %s -PropertyType String -Force | Out-Null\n", psQuote(path), psQuote(n), psQuote(v))
		}
	}
	if home := vals[""]["InstallDir"]; home != "" {
		fmt.Fprintf(&b, "[Environment]::SetEnvironmentVariable('%s', %s, 'User')\n", homeEnv, psQuote(home))
		fmt.Fprintf(&b, "if ([Environment]::GetEnvironmentVariable('%[1]s', 'User') -eq %[2]s) { [Environment]::SetEnvironmentVariable('%[1]s', $null, 'User') }\n", legacyHomeEnv, psQuote(home))
	}
	return runPowerShell(b.String(), false)
}

func removeRegistry() error {
	script := fmt.Sprintf("Remove-Item -Path %s -Recurse -ErrorAction SilentlyContinue\n[Environment]::SetEnvironmentVariable('%s', $null, 'User')\n", psQuote(registryKey), homeEnv)
	// The old name only goes when it points to an Omni Web Server folder.
	script += fmt.Sprintf("$v = [Environment]::GetEnvironmentVariable('%[1]s', 'User'); if ($v -and (Test-Path (Join-Path $v 'omni.json'))) { [Environment]::SetEnvironmentVariable('%[1]s', $null, 'User') }", legacyHomeEnv)
	return runPowerShell(script, false)
}

// missingRuntimes reports a missing Visual C++ runtime, needed by Apache, PHP and MySQL builds.
func missingRuntimes() []string {
	sys := filepath.Join(os.Getenv("SystemRoot"), "System32")
	for _, dll := range []string{"vcruntime140.dll", "vcruntime140_1.dll", "msvcp140.dll"} {
		if !exists(filepath.Join(sys, dll)) {
			return []string{"Microsoft Visual C++ Redistributable (x64) is missing: install it from https://aka.ms/vs/17/release/vc_redist.x64.exe"}
		}
	}
	return nil
}

func powershellOutput(script string) (string, error) {
	out, err := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	return strings.TrimSpace(string(out)), err
}

// foreignProcesses lists the processes whose executable lives under root.
func foreignProcesses(root string) []foreignProc {
	out, err := powershellOutput(fmt.Sprintf(`$r=%s + '\'; Get-Process | Where-Object { $_.Path -and $_.Path.StartsWith($r, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { "$($_.Id)|$($_.ProcessName)" }`, psQuote(filepath.Clean(root))))
	if err != nil {
		return nil
	}
	var procs []foreignProc
	for _, line := range strings.Split(out, "\n") {
		id, name, ok := strings.Cut(strings.TrimSpace(line), "|")
		pid, err := strconv.Atoi(id)
		if ok && err == nil {
			procs = append(procs, foreignProc{PID: pid, Name: strings.ToLower(name)})
		}
	}
	return procs
}

func killPID(pid int) error {
	return hiddenCommand("taskkill", "/F", "/PID", strconv.Itoa(pid)).Run()
}

// stopForeignServices stops the Windows services whose program lives under
// root and sets them to manual start (one UAC prompt when there are any).
func stopForeignServices(root string) (int, error) {
	find := fmt.Sprintf(`$r=%s.ToLower(); $s=@(Get-CimInstance Win32_Service | Where-Object { $_.PathName -and $_.PathName.ToLower().Contains($r) })`, psQuote(filepath.Clean(root)))
	out, err := powershellOutput(find + "; $s.Count")
	if err != nil {
		return 0, err
	}
	n, _ := strconv.Atoi(out)
	if n == 0 {
		return 0, nil
	}
	return n, runPowerShell(find+"\n$s | ForEach-Object { Stop-Service -Name $_.Name -Force -ErrorAction SilentlyContinue; Set-Service -Name $_.Name -StartupType Manual }", true)
}

// removeUserPathUnder removes user PATH entries that start with any of the prefixes.
func removeUserPathUnder(prefixes []string) error {
	quoted := make([]string, len(prefixes))
	for i, p := range prefixes {
		quoted[i] = psQuote(strings.ToLower(filepath.Clean(p)))
	}
	return runPowerShell(fmt.Sprintf(`$pre=@(%s); $p=[Environment]::GetEnvironmentVariable('Path','User'); if (-not $p) { exit 0 }
$parts=@($p -split ';' | Where-Object { $_ })
$keep=@($parts | Where-Object { $e=$_.ToLower().TrimEnd('\'); -not ($pre | Where-Object { $e -eq $_ -or $e.StartsWith($_ + '\') }) })
if ($keep.Count -ne $parts.Count) { [Environment]::SetEnvironmentVariable('Path', ($keep -join ';'), 'User') }`, strings.Join(quoted, ",")), false)
}

// removeStartupEntries removes the old stack's Startup-folder shortcut and Run values.
func removeStartupEntries(kind, root string) error {
	return runPowerShell(fmt.Sprintf(`$r=%s.ToLower() + '\'; $sh=New-Object -ComObject WScript.Shell
Get-ChildItem ([Environment]::GetFolderPath('Startup')) -Filter '*.lnk' -ErrorAction SilentlyContinue | Where-Object { $sh.CreateShortcut($_.FullName).TargetPath.ToLower().StartsWith($r) } | Remove-Item -Force
$run='HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
(Get-ItemProperty $run -ErrorAction SilentlyContinue).PSObject.Properties | Where-Object { $_.Name -notlike 'PS*' -and "$($_.Value)".ToLower().Contains($r) } | ForEach-Object { Remove-ItemProperty $run -Name $_.Name }`, psQuote(filepath.Clean(root))), false)
}

// listeningPorts returns the TCP ports a process listens on.
func listeningPorts(pid int) []int {
	out, err := hiddenCommand("netstat", "-ano", "-p", "TCP").Output()
	if err != nil {
		return nil
	}
	var ports []int
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 5 && strings.EqualFold(f[3], "LISTENING") && f[4] == strconv.Itoa(pid) {
			if i := strings.LastIndex(f[1], ":"); i >= 0 {
				if p, err := strconv.Atoi(f[1][i+1:]); err == nil && !containsInt(ports, p) {
					ports = append(ports, p)
				}
			}
		}
	}
	return ports
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

var errResolverUnsupported = errors.New("unsupported")

const nrptComment = "OmniWebServer"

func resolverKind() string { return "nrpt" }

// currentResolverRule returns the namespace of Omni Web Server's NRPT rule ("" if none).
// Reading the table does not need administrator rights.
func currentResolverRule() string {
	ps := fmt.Sprintf(`Get-DnsClientNrptRule | Where-Object { $_.Comment -eq '%s' } | Select-Object -First 1 -ExpandProperty Namespace`, nrptComment)
	out, err := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", ps).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// applyResolverRule replaces Omni Web Server's NRPT rule so that only names under
// namespace (".test") are resolved by the DNS server on 127.0.0.1. An empty
// namespace removes the rule.
func applyResolverRule(namespace string, port int) error {
	if namespace != "" && port != 53 {
		return fmt.Errorf("Windows can only send queries to DNS port 53 (configured: %d)", port)
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
Get-DnsClientNrptRule | Where-Object { $_.Comment -eq '%s' } | ForEach-Object { Remove-DnsClientNrptRule -Name $_.Name -Force }
`, nrptComment)
	if namespace != "" {
		script += fmt.Sprintf("Add-DnsClientNrptRule -Namespace %s -NameServers '127.0.0.1' -Comment '%s' | Out-Null\n", psQuote(namespace), nrptComment)
	}
	script += "Clear-DnsClientCache\n"
	return runPowerShell(script, true)
}

// runPowerShell runs a script, elevating through UAC when needed and asked to.
func runPowerShell(script string, elevate bool) error {
	u16 := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u16))
	for i, c := range u16 {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	enc := base64.StdEncoding.EncodeToString(b)
	if !elevate || isAdmin() {
		out, err := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-EncodedCommand", enc).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	ps := fmt.Sprintf("$p = Start-Process -FilePath powershell -ArgumentList @('-NoProfile','-NonInteractive','-EncodedCommand','%s') -Verb RunAs -WindowStyle Hidden -Wait -PassThru; exit $p.ExitCode", enc)
	out, err := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", ps).CombinedOutput()
	if err != nil {
		return fmt.Errorf("running as administrator failed (UAC declined?): %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// trustCA adds the CA to the current user's Trusted Root store. Windows shows
// its own confirmation dialog; no administrator rights are needed.
func trustCA(path string) error {
	// No console window, but not HideWindow: that could hide the confirmation dialog.
	cmd := exec.Command("certutil", "-user", "-addstore", "Root", path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("certutil: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func caInstalled(thumb, path string) bool {
	if thumb == "" {
		return false
	}
	ps := fmt.Sprintf(`if ((Test-Path 'Cert:\CurrentUser\Root\%[1]s') -or (Test-Path 'Cert:\LocalMachine\Root\%[1]s')) { 'yes' }`, thumb)
	out, _ := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", ps).Output()
	return strings.TrimSpace(string(out)) == "yes"
}

// totalRAMMB is the installed physical memory in MB (0 when unknown).
func totalRAMMB() int {
	var m struct {
		Length               uint32
		MemoryLoad           uint32
		TotalPhys, AvailPhys uint64
		TotalPage, AvailPage uint64
		TotalVirt, AvailVirt uint64
		AvailExtendedVirtual uint64
	}
	m.Length = uint32(unsafe.Sizeof(m))
	r, _, _ := kernel32.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return 0
	}
	return int(m.TotalPhys >> 20)
}

// defenderStatus reads the Defender exclusions. Without administrator rights
// Windows hides them, which parseDefenderStatus reports as "unknown".
func defenderStatus(paths, procs []string) string {
	out, err := powershellOutput(`$p = Get-MpPreference; @{ p = @($p.ExclusionPath); x = @($p.ExclusionProcess) } | ConvertTo-Json -Compress`)
	if err != nil {
		return "unknown"
	}
	return parseDefenderStatus(out, paths, procs)
}

// defenderRun adds or removes the exclusions through an elevated PowerShell (UAC prompt).
func defenderRun(action string, paths, procs []string) error {
	script, err := defenderScript(action, paths, procs)
	if err != nil {
		return err
	}
	return runPowerShell(script, true)
}
