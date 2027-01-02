package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On GitHub the tests run as administrator, which PostgreSQL refuses.
func TestWithoutAdmin(t *testing.T) {
	token, err := restrictedToken()
	if err != nil {
		t.Fatal(err)
	}
	cmd := hiddenCommand(filepath.Join(os.Getenv("SystemRoot"), "System32", "whoami.exe"), "/groups", "/fo", "csv", "/nh")
	cmd.SysProcAttr.Token = token
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, "S-1-5-32-544") && !strings.Contains(l, "deny") {
			t.Errorf("still an administrator: %s", l)
		}
	}
}
