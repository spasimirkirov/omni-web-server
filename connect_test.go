package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
	"time"
)

func TestGuard(t *testing.T) {
	h := guard(8800, "secret", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for _, c := range []struct {
		method, host, path, token string
		want                      int
	}{
		{"GET", "localhost:8800", "/api/state", "secret", 200},
		{"POST", "127.0.0.1:8800", "/api/quit", "secret", 200},
		{"GET", "localhost:8800", "/api/state", "", 401},
		{"GET", "localhost:8800", "/api/state", "wrong", 401},
		{"POST", "localhost:8800", "/api/quit", "", 401},
		{"POST", "localhost:8800", "/", "", 401},
		{"GET", "localhost:8800", "/", "", 200}, // the page itself holds no data
		{"GET", "evil.example:8800", "/api/state", "secret", 403},
	} {
		r := httptest.NewRequest(c.method, "http://"+c.host+c.path, nil)
		if c.token != "" {
			r.Header.Set(tokenHeader, c.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s%s token %q: got %d, want %d", c.method, c.host, c.path, c.token, w.Code, c.want)
		}
	}
	// Without a key nothing may pass, not even an empty one.
	w := httptest.NewRecorder()
	guard(8800, "", http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest("GET", "http://localhost:8800/api/state", nil))
	if w.Code != 401 {
		t.Errorf("empty key: got %d, want 401", w.Code)
	}
}

func TestConnectionFile(t *testing.T) {
	root := t.TempDir()
	if _, ok := readConnection(root); ok {
		t.Fatal("a connection before the server started")
	}
	a, _ := newToken()
	b, _ := newToken()
	if a == b || len(a) != 64 {
		t.Fatalf("bad keys %q %q", a, b)
	}
	if err := writeConnection(root, connection{8801, a}); err != nil {
		t.Fatal(err)
	}
	removeConnection(root, b) // an older server must not remove the file of a newer one
	if c, ok := readConnection(root); !ok || c.Port != 8801 || c.Token != a {
		t.Fatalf("got %+v %v", c, ok)
	}
	removeConnection(root, a)
	if _, ok := readConnection(root); ok {
		t.Fatal("the file was not removed")
	}
}

// A development copy must never touch the system's hosts file.
func TestDevCopyHosts(t *testing.T) {
	defer func(v bool) { devCopy = v }(devCopy)
	devCopy = true
	a := &App{root: t.TempDir()}
	for _, cfg := range []*Config{{}, {HostsFile: defaultHostsFile()}} {
		if got := a.hostsFile(cfg); got != a.path("tmp", "hosts") {
			t.Errorf("hosts file %s", got)
		}
	}
}

func TestTaskNotification(t *testing.T) {
	now := time.Now().Unix()
	for _, c := range []struct {
		v    TaskView
		want bool
	}{
		{TaskView{Status: "done", Started: now - 60, Ended: now}, true},
		{TaskView{Status: "done", Started: now - 1, Ended: now}, false}, // still looking at it
		{TaskView{Status: "error", Started: now, Ended: now}, true},
	} {
		if got := worthNotifying(c.v); got != c.want {
			t.Errorf("%+v: got %v", c.v, got)
		}
	}
}

// The window and the server are released together under one version.
func TestDesktopVersion(t *testing.T) {
	b, err := os.ReadFile("desktop/Cargo.toml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^version = "(.+)"`).FindSubmatch(b)
	if m == nil || string(m[1]) != appVersion {
		t.Fatalf("desktop/Cargo.toml has version %s, app.go has %s", m[1], appVersion)
	}
	// The version Windows shows for ows.exe (UTF-16 in the resource file).
	rsrc, err := os.ReadFile("rsrc_windows_amd64.syso")
	if err != nil {
		t.Fatal(err)
	}
	var want []byte
	for _, c := range []byte("ProductVersion\x00" + appVersion + "\x00") {
		want = append(want, c, 0)
	}
	if !bytes.Contains(rsrc, want) {
		t.Fatalf("rsrc_windows_amd64.syso is not for version %s: regenerate it (README, Building from source)", appVersion)
	}
}
