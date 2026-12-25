//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func connectionFile(root string) string { return filepath.Join(root, "tmp", "connection.json") }

// shareWithOwner gives the file to the owner of the folder, so that "ows status"
// works for them while the server runs as root (port 80).
func shareWithOwner(path, root string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	st, err := os.Stat(root)
	if err != nil {
		return err
	}
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return os.Lchown(path, int(s.Uid), int(s.Gid))
	}
	return nil
}

func launchDesktop(exe string) error {
	p := exec.Command(exe)
	detach(p)
	return p.Start()
}

func startElevated(exe string, args []string, window uintptr) error {
	return errors.New("only supported on Windows")
}

func confirmElevated(question string) bool { return true }
