//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// connectionFile is in the user's local profile, not in the install folder:
// folders created under C:\ can be read by every user of the PC.
func connectionFile(root string) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	id := hashBytes([]byte(strings.ToLower(filepath.Clean(root))))
	return filepath.Join(dir, "OmniWebServer", fmt.Sprintf("connection-%016x.json", id))
}

func shareWithOwner(path, root string) error { return nil }

// launchDesktop goes through Explorer, so the window runs as the normal user
// even when the server is elevated (drag and drop from Explorer needs that),
// and is not in the server's job object.
func launchDesktop(exe string) error { return exec.Command("explorer", exe).Start() }

// startElevated starts a program as administrator; Windows shows the UAC prompt on top of window.
func startElevated(exe string, args []string, window uintptr) error {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	return startElevatedLine(exe, strings.Join(quoted, " "), window)
}

// startElevatedLine takes the arguments as one line, for programs with their own quoting.
func startElevatedLine(exe, args string, window uintptr) error {
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := syscall.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	r, _, err := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(window,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(params)), 0, 0)
	if r <= 32 {
		return fmt.Errorf("starting as administrator failed: %v", err)
	}
	return nil
}

// confirmElevated asks before an elevated server runs a program that did not
// come from a known download. The question belongs to an elevated process, so
// a program without administrator rights cannot answer it for the user.
func confirmElevated(question string) bool {
	if !isAdmin() {
		return true
	}
	title, _ := syscall.UTF16PtrFromString("Omni Web Server")
	text, _ := syscall.UTF16PtrFromString(question)
	const mbYesNo, mbIconWarning, mbDefButton2, mbSetForeground, mbTopmost, idYes = 0x4, 0x30, 0x100, 0x10000, 0x40000, 6
	r, _, _ := procMessageBox.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)),
		mbYesNo|mbIconWarning|mbDefButton2|mbSetForeground|mbTopmost)
	return r == idYes
}
