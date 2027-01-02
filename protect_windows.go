//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// Who may read and change the files. Folders under C:\ can be changed by every
// user of the PC unless the program says otherwise, and file modes do nothing.

const (
	sidSystem = "*S-1-5-18"
	sidAdmins = "*S-1-5-32-544"
	sidUsers  = "*S-1-5-32-545"
)

func icacls(args ...string) error {
	if out, err := hiddenCommand("icacls", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("icacls: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// protectDir leaves a folder to this user, administrators and Windows.
func protectDir(dir string) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	return icacls(dir, "/inheritance:r", "/grant:r", sidSystem+":(OI)(CI)F", sidAdmins+":(OI)(CI)F", "*"+u.Uid+":(OI)(CI)F")
}

// cmdProtect is run by the installer: other users may no longer change the
// program folder, and the programs themselves only by administrators, because
// Windows starts them as administrator for the hosts file and the uninstaller.
func cmdProtect(root string) error {
	root = filepath.Clean(root)
	if filepath.Dir(root) == root || !exists(filepath.Join(root, "ows.exe")) {
		return fmt.Errorf("%s is not the folder of Omni Web Server", root)
	}
	out, err := hiddenCommand("icacls", root).CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls: %v: %s", err, out)
	}
	if strings.Contains(string(out), "(I)") { // not done yet; slow with many files
		me, err := user.Current()
		if err != nil {
			return err
		}
		args := []string{root, "/inheritance:r", "/grant:r", sidSystem + ":(OI)(CI)F", sidAdmins + ":(OI)(CI)F", "*" + me.Uid + ":(OI)(CI)M"}
		// With the password of another account Setup runs as that one, not as the user.
		if sid := desktopUser(); sid != "" && sid != me.Uid {
			args = append(args, "*"+sid+":(OI)(CI)M")
		}
		if err := icacls(args...); err != nil {
			return err
		}
	}
	var errs []error
	for _, name := range []string{"ows.exe", "owsw.exe", "OmniDesktop.exe", "uninstall.exe"} {
		p := filepath.Join(root, name)
		if !exists(p) {
			continue
		}
		// An owner could give the rights back to themselves.
		errs = append(errs, icacls(p, "/setowner", sidAdmins),
			icacls(p, "/inheritance:r", "/grant:r", sidSystem+":F", sidAdmins+":F", sidUsers+":RX"))
	}
	return errors.Join(errs...)
}

// desktopUser is the SID of the user whose desktop is shown, "" when there is none.
func desktopUser() string {
	h, _, _ := user32.NewProc("GetShellWindow").Call()
	if h == 0 {
		return ""
	}
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
	const queryLimitedInformation = 0x1000
	p, err := syscall.OpenProcess(queryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(p)
	var t syscall.Token
	if err := syscall.OpenProcessToken(p, syscall.TOKEN_QUERY, &t); err != nil {
		return ""
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return ""
	}
	sid, err := u.User.Sid.String()
	if err != nil {
		return ""
	}
	return sid
}

// checkSigned: every program and library in dir has a valid signature of publisher.
func checkSigned(dir, publisher string) error {
	cmd := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$files = @(Get-ChildItem -LiteralPath %s -Recurse -File -Force | Where-Object { $_.Extension -in '.exe', '.dll' })
if (-not $files) { 'no programs found'; exit 0 }
foreach ($f in $files) {
  $s = Get-AuthenticodeSignature -LiteralPath $f.FullName
  if ($s.Status -ne 'Valid' -or $s.SignerCertificate.GetNameInfo('SimpleName', $false) -cne %s) { "$($f.Name): $($s.Status)"; exit 0 }
}
'signed'`, psQuote(dir), psQuote(publisher)))
	// Started from PowerShell 7, Windows PowerShell would load the wrong modules.
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToLower(e), "psmodulepath=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("checking the signatures: %v", err)
	}
	if s := strings.TrimSpace(string(out)); s != "signed" {
		return fmt.Errorf("the download is not signed by %s (%s)", publisher, s)
	}
	return nil
}
