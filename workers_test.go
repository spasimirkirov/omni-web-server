package main

import (
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWantedWorkers(t *testing.T) {
	root := t.TempDir()
	php := filepath.Join(root, exeName("php"))
	if err := os.WriteFile(php, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{root: root}
	cfg := &Config{PHP: map[string]*PHPInstall{"8.4": {CLI: php}}}
	on := Site{Name: "my.blog", Framework: "laravel", Enabled: true, PHP: "8.4", Path: root, Queue: true, Schedule: true}
	with := func(f func(*Site)) Site { s := on; f(&s); return s }
	if got := a.wantedWorkers(cfg, []Site{on}); len(got) != 2 || got["queue:my.blog"] == nil || got["schedule:my.blog"] == nil {
		t.Errorf("got %v", got)
	}
	for name, s := range map[string]Site{
		"switched off": with(func(s *Site) { s.Queue, s.Schedule = false, false }),
		"vhost off":    with(func(s *Site) { s.Enabled = false }),
		"missing":      with(func(s *Site) { s.Missing = true }),
		"no PHP":       with(func(s *Site) { s.PHP = "7.4" }),
		"not Laravel":  with(func(s *Site) { s.Framework = "php" }),
	} {
		if got := a.wantedWorkers(cfg, []Site{s}); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
	if n := workerLog("queue", "my.blog 2"); n != "queue-my_blog_2" {
		t.Errorf("log name %s", n)
	}
}

// The test program itself is the process that runs.
func TestSyncWorkers(t *testing.T) {
	if os.Getenv("OMNI_TEST_SLEEP") != "" {
		time.Sleep(time.Minute)
		return
	}
	dir := t.TempDir()
	a := &App{root: dir, log: log.New(io.Discard, "", 0)}
	mk := func(setup string) *worker {
		return &worker{site: "blog", kind: workerKinds[0], setup: setup, proc: NewProc(ProcSpec{Name: "w", LogPath: filepath.Join(dir, "w.log"),
			Build: func() (*exec.Cmd, error) {
				c := hiddenCommand(os.Args[0], "-test.run=TestSyncWorkers$")
				c.Env = append(os.Environ(), "OMNI_TEST_SLEEP=1")
				return c, nil
			}})}
	}
	first := mk("1")
	a.syncWorkers(map[string]*worker{"queue:blog": first})
	defer a.stopWorkers()
	if a.workerViews()["blog"]["queue"].State != "running" {
		t.Fatalf("not running: %+v", a.workerViews())
	}
	a.syncWorkers(map[string]*worker{"queue:blog": mk("1")})
	if a.workers["queue:blog"] != first {
		t.Error("restarted without a change")
	}
	a.syncWorkers(map[string]*worker{"queue:blog": mk("2")})
	if first.proc.Running() || a.workers["queue:blog"] == first {
		t.Error("another PHP must restart it")
	}
	last := a.workers["queue:blog"].proc
	a.stopWorkers()
	if last.Running() || len(a.workers) != 0 {
		t.Error("still running")
	}
}
