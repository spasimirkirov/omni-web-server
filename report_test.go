package main

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestReportURL(t *testing.T) {
	for _, what := range []string{"", "short", strings.Repeat("грешка ", 2000)} {
		raw := reportURL("Windows 11 (build 26300)", what)
		if len(raw) > maxReportURL {
			t.Fatalf("%d characters", len(raw))
		}
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("version") != appVersion || q.Get("windows") != "Windows 11 (build 26300)" || !strings.HasPrefix(what, q.Get("what")) || (what != "" && q.Get("what") == "") {
			t.Fatalf("wrong fields: %v", q)
		}
	}
	form, err := os.ReadFile(".github/ISSUE_TEMPLATE/bug.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"what", "version", "windows", "log"} {
		if !strings.Contains(string(form), "id: "+id) {
			t.Errorf("bug.yml has no field %q", id)
		}
	}
}

func TestRedact(t *testing.T) {
	in := `C:\Users\Maria\www c:/users/maria/x "C:\\Users\\Maria\\y" pass s3cret maria.p@example.com C:\OmniWebServer`
	want := `<home>\www <home>/x "<home>\\y" pass *** <email> C:\OmniWebServer`
	if got := redact(in, `C:\Users\Maria`, "s3cret", ""); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if got := redact("/etc/x", "/"); got != "/etc/x" {
		t.Fatal(got)
	}
}

// An address must never be ignored: "node" would run winget for real.
func TestInstallFromURLRefused(t *testing.T) {
	a := &App{}
	for _, c := range []string{"node", "tool", "toolupdate", "composer", "adminer", "xdebug", "migrate"} {
		if _, err := a.startInstall(c, "", "https://example.com/x.zip"); err == nil {
			t.Fatalf("%s: accepted", c)
		}
	}
}
