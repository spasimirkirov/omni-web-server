//go:build windows

package main

import (
	"fmt"
	"strings"
)

const (
	runKey      = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

// regValue returns the data of a registry value as reg.exe prints it.
func regValue(key, name, typ string) (string, bool) {
	out, err := hiddenCommand("reg", "query", key, "/v", name).Output()
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if _, data, ok := strings.Cut(line, "    "+typ+"    "); ok && strings.HasPrefix(strings.TrimSpace(line), name) {
			return strings.TrimSpace(data), true
		}
	}
	return "", false
}

// readAutorun reports the Run value and whether Task Manager has it switched off
// (StartupApproved data starting with an odd byte, e.g. 03).
func readAutorun(name string) (cmd string, enabled, disabled bool) {
	cmd, enabled = regValue(runKey, name, "REG_SZ")
	if data, ok := regValue(approvedKey, name, "REG_BINARY"); ok && len(data) >= 2 {
		var b byte
		if _, err := fmt.Sscanf(data[:2], "%02x", &b); err == nil {
			disabled = b&1 == 1
		}
	}
	return cmd, enabled, disabled
}

func writeAutorun(name, cmd string) error {
	if out, err := hiddenCommand("reg", "add", runKey, "/v", name, "/t", "REG_SZ", "/d", cmd, "/f").CombinedOutput(); err != nil {
		return fmt.Errorf("reg add: %v: %s", err, strings.TrimSpace(string(out)))
	}
	// Switching it on here also undoes "Disable" in Task Manager > Startup apps.
	_ = hiddenCommand("reg", "delete", approvedKey, "/v", name, "/f").Run()
	return nil
}

func deleteAutorun(name string) error {
	if _, ok := regValue(runKey, name, "REG_SZ"); !ok {
		return nil
	}
	if out, err := hiddenCommand("reg", "delete", runKey, "/v", name, "/f").CombinedOutput(); err != nil {
		return fmt.Errorf("reg delete: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
