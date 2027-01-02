package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Without the prompt, which a test cannot answer.
func TestElevatedScript(t *testing.T) {
	cmd := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	for args, want := range map[string]string{"exit 0": "0", "exit -2147009240": "-2147009240"} {
		out, err := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", elevatedScript(cmd, append([]string{"/c"}, strings.Fields(args)...), "")).Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != want {
			t.Errorf("%s: %q %v", args, got, err)
		}
	}
	if out, err := hiddenCommand("powershell", "-NoProfile", "-NonInteractive", "-Command", elevatedScript(cmd+".missing", []string{"x"}, "")).Output(); err == nil || len(out) > 0 {
		t.Errorf("a program that does not start: %q %v", out, err)
	}
}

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
