//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func acl(t *testing.T, p string) string {
	out, err := hiddenCommand("icacls", p).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return string(out)
}

func TestProtectDir(t *testing.T) {
	dir := t.TempDir()
	// As in a folder under C:\, where every user may change the files.
	if err := icacls(dir, "/grant", "*S-1-5-11:(OI)(CI)M"); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "old.key")
	if err := os.WriteFile(old, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	everyone := strings.Count(acl(t, old), ":")
	if err := icacls(dir, "/remove", "*S-1-5-11"); err != nil {
		t.Fatal(err)
	}
	if err := protectDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(filepath.Join(dir, "new.key"), nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"old.key", "new.key"} {
		// Windows, administrators and this user; the path has one more colon.
		if got := strings.Count(acl(t, filepath.Join(dir, name)), ":("); got != 3 {
			t.Errorf("%s: %d entries (before: %d)\n%s", name, got, everyone, acl(t, filepath.Join(dir, name)))
		}
	}
}

func TestProtectRefusesOtherFolders(t *testing.T) {
	for _, dir := range []string{`C:\`, t.TempDir()} {
		if err := cmdProtect(dir); err == nil {
			t.Errorf("%s: accepted", dir)
		}
	}
}

func TestCheckSigned(t *testing.T) {
	dir := t.TempDir()
	if checkSigned(dir, "Oracle America, Inc.") == nil {
		t.Error("an empty folder was accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "mysqld.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkSigned(dir, "Oracle America, Inc."); err == nil || !strings.Contains(err.Error(), "mysqld.exe") {
		t.Errorf("got %v", err)
	}
}
