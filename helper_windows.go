//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const helperTask = "OmniWebServerHelper"

var helperMu sync.Mutex // one request file

func helperFile(root string) string { return filepath.Join(root, "tmp", "helper.json") }

// askHelper hands a request to the helper and waits until done reports its effect.
// It is false when there is no helper or it cannot do this: then Windows asks.
func askHelper(root string, req helperRequest, done func() bool) bool {
	if devCopy || req.check() != nil || hiddenCommand("schtasks", "/query", "/tn", helperTask).Run() != nil {
		return false
	}
	helperMu.Lock()
	defer helperMu.Unlock()
	b, err := json.Marshal(req)
	if err != nil || writeFileAtomic(helperFile(root), b) != nil {
		return false
	}
	if hiddenCommand("schtasks", "/run", "/tn", helperTask).Run() != nil {
		return false
	}
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if done() {
			return true
		}
	}
	return false
}

// cmdHelper is what the task runs. It writes only the hosts file and the DNS rule.
func cmdHelper(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: helper <request>")
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer f.Close()
	var req helperRequest
	if err := json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&req); err != nil {
		return errors.New("not a request")
	}
	if err := req.check(); err != nil {
		return err
	}
	if req.Hosts != nil {
		path := defaultHostsFile()
		old, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.WriteFile(path, []byte(renderHosts(string(old), *req.Hosts)), 0o644); err != nil {
			return err
		}
		flushDNS()
	}
	if req.Resolver != nil {
		return applyResolverRule(*req.Resolver, 53)
	}
	return nil
}

// cmdHelperInstall is run by the installer, as the copy in Program Files. Only
// this user may start the task, and nobody but administrators may change it.
func cmdHelperInstall(root string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	me, err := user.Current()
	if err != nil {
		return err
	}
	sddl := "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;GRGX;;;" + me.Uid + ")"
	if sid := desktopUser(); sid != "" && sid != me.Uid {
		sddl += "(A;;GRGX;;;" + sid + ")"
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$s = New-Object -ComObject Schedule.Service; $s.Connect()
$d = $s.NewTask(0)
$d.RegistrationInfo.Description = 'Updates the hosts file and the DNS rule for Omni Web Server.'
$d.Settings.AllowDemandStart = $true
$d.Settings.DisallowStartIfOnBatteries = $false
$d.Settings.StopIfGoingOnBatteries = $false
$d.Settings.ExecutionTimeLimit = 'PT2M'
$d.Settings.MultipleInstances = 1
$a = $d.Actions.Create(0)
$a.Path = %s
$a.Arguments = %s
$s.GetFolder('\').RegisterTaskDefinition(%s, $d, 6, 'SYSTEM', $null, 5, %s) | Out-Null`,
		psQuote(exe), psQuote(`helper "`+helperFile(strings.TrimRight(root, `\`))+`"`), psQuote(helperTask), psQuote(sddl))
	return runPowerShell(script, false)
}

func cmdHelperRemove() error {
	return hiddenCommand("schtasks", "/delete", "/tn", helperTask, "/f").Run()
}
