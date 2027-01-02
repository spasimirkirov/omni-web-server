package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// How the desktop window (desktop/), the command line and, without the window,
// a browser reach the server: plain HTTP on 127.0.0.1 with a key. The key is
// new on every start and kept in a file only this user (and administrators)
// can read, so other users and web pages cannot control the server.

// devCopy marks a copy started for development next to the installed one
// (OMNI_DEV=1): it may run at the same time and leaves the hosts file, the DNS
// rule, PATH and the registry alone.
var devCopy = os.Getenv("OMNI_DEV") != ""

const tokenHeader = "X-Omni-Token"

// connection is the content of connectionFile.
type connection struct {
	Port  int    `json:"port"` // the port in use, also after the setting was changed
	Token string `json:"token"`
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func writeConnection(root string, c connection) error {
	p := connectionFile(root)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(c)
	// A new file, so the mode applies also when an old one was there.
	_ = os.Remove(p)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return err
	}
	return shareWithOwner(p, root)
}

func readConnection(root string) (connection, bool) {
	var c connection
	b, err := os.ReadFile(connectionFile(root))
	return c, err == nil && json.Unmarshal(b, &c) == nil && c.Token != ""
}

// removeConnection deletes the file unless a newer server has replaced it.
func removeConnection(root, token string) {
	if c, ok := readConnection(root); ok && c.Token == token {
		_ = os.Remove(connectionFile(root))
	}
}

func validToken(r *http.Request, token string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(tokenHeader)), []byte(token)) == 1
}

// desktopExe is the window program next to this one ("" when it is not installed).
func desktopExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(exe), exeName("OmniDesktop"))
	if !exists(p) {
		return ""
	}
	return p
}

// openDashboard shows the desktop window, or the same pages in the browser
// where the window is not installed (Linux, a build from source).
func openDashboard(c connection) error {
	if exe := desktopExe(); exe != "" {
		return launchDesktop(exe)
	}
	// The part after # is not sent over the network; the page keeps the key for its tab.
	return openURL(fmt.Sprintf("http://localhost:%d/#t=%s", c.Port, c.Token))
}

// startBackground starts the server without a window or console.
func startBackground(root string, elevate bool, window uintptr) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if w := filepath.Join(filepath.Dir(exe), exeName("owsw")); exists(w) {
		exe = w
	}
	args := []string{"--root", root, "serve", "--no-browser"}
	if elevate && startElevated(exe, args, window) == nil {
		return nil
	}
	// Not elevated, or the prompt was declined: Windows asks again when the
	// hosts file or DNS rule has to change.
	p := exec.Command(exe, args...)
	detach(p)
	return p.Start()
}

// waitForServer returns a client once the server answers.
func waitForServer(root string, d time.Duration) (*client, error) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if c, err := newClient(root); err != nil {
			return nil, err
		} else if c.running() {
			return c, nil
		}
	}
	return nil, fmt.Errorf("Omni Web Server did not start; see %s", filepath.Join(root, "logs", "omni.log"))
}

// cmdConnect tells the desktop window where the server is, as JSON. It starts
// the server when needed, unless --no-start is given.
func cmdConnect(root string, args []string) error {
	if !hasFlag(args, "--no-start") {
		waitWhileQuitting(root)
	}
	c, err := newClient(root)
	if err != nil {
		return err
	}
	if !c.running() {
		if hasFlag(args, "--no-start") {
			return errors.New("Omni Web Server is not running")
		}
		cfg, _, err := loadConfig(root)
		if err != nil {
			return err
		}
		var window uint64
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--window" {
				window, _ = strconv.ParseUint(args[i+1], 10, strconv.IntSize)
			}
		}
		if err := startBackground(root, cfg.RunAsAdmin && !isAdmin(), uintptr(window)); err != nil {
			return err
		}
		if c, err = waitForServer(root, 60*time.Second); err != nil {
			return err
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]string{"base": c.base, "token": c.token})
}
