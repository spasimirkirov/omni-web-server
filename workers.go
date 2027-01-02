package main

import (
	"os"
	"os/exec"
	"strings"
)

// Background processes of Laravel projects: the queue and the scheduler. They
// run while the sites run, with the PHP version of the project, and like every
// other service they are restarted after a crash.

type workerKind struct {
	id, title string
	args      []string
	on        func(Site) bool
}

var workerKinds = []workerKind{
	// queue:listen and not queue:work: it runs each job with the code as it is now.
	{"queue", "Queue", []string{"queue:listen", "--tries=3", "--timeout=0"}, func(s Site) bool { return s.Queue }},
	{"schedule", "Scheduler", []string{"schedule:work"}, func(s Site) bool { return s.Schedule }},
}

type worker struct {
	proc  *Proc
	site  string
	kind  workerKind
	setup string // what it was started with; another one means a restart
}

// WorkerView is the state of one process, for the dashboard.
type WorkerView struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	Log   string `json:"log"`
}

func workerLog(kind, site string) string {
	return kind + "-" + strings.ReplaceAll(strings.ReplaceAll(site, ".", "_"), " ", "_")
}

// wantedWorkers is what should run, by "queue:blog".
func (a *App) wantedWorkers(cfg *Config, sites []Site) map[string]*worker {
	out := map[string]*worker{}
	for _, s := range sites {
		p := cfg.PHP[s.PHP]
		if !s.Enabled || s.Missing || s.Framework != "laravel" || p == nil || a.phpCLI(p) == "" {
			continue
		}
		for _, k := range workerKinds {
			if !k.on(s) {
				continue
			}
			php, ini, dir, minor, node := a.phpCLI(p), a.phpIniPath(s.PHP), s.Path, s.PHP, s.nodeDir
			args := append([]string{"-c", ini, "artisan"}, k.args...)
			log := a.path("logs", workerLog(k.id, s.Name)+".log")
			out[k.id+":"+s.Name] = &worker{site: s.Name, kind: k, setup: php + "|" + dir + "|" + node, proc: NewProc(ProcSpec{
				Name: k.title + " of " + s.Name, LogPath: log,
				Build: func() (*exec.Cmd, error) {
					if st, err := os.Stat(log); err == nil && st.Size() > 10<<20 {
						_ = os.Rename(log, log+".old")
					}
					cmd := hiddenCommand(php, args...)
					cmd.Dir, cmd.Env = dir, firstOnPath(a.toolEnv(minor), node)
					return cmd, nil
				},
			})}
		}
	}
	return out
}

// syncWorkers starts and stops what changed. One that gave up after repeated
// crashes stays so until it is switched off and on. The caller holds applyMu.
func (a *App) syncWorkers(want map[string]*worker) {
	a.mu.Lock()
	have := map[string]*worker{}
	for k, w := range a.workers {
		have[k] = w
	}
	a.mu.Unlock()
	for key, w := range have {
		if n := want[key]; n != nil && n.setup == w.setup {
			continue
		}
		if err := w.proc.Stop(); err != nil {
			a.log.Printf("%s: %v", w.proc.spec.Name, err)
		}
		delete(have, key)
	}
	for key, w := range want {
		if have[key] == nil {
			have[key] = w
			if err := w.proc.Start(); err != nil {
				a.log.Printf("%s: %v", w.proc.spec.Name, err)
			}
		}
	}
	a.mu.Lock()
	a.workers = have
	a.mu.Unlock()
}

func (a *App) stopWorkers() {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	a.syncWorkers(nil)
}

// workerViews is by project, then "queue" or "schedule".
func (a *App) workerViews() map[string]map[string]WorkerView {
	a.mu.Lock()
	var list []*worker
	for _, w := range a.workers {
		list = append(list, w)
	}
	a.mu.Unlock()
	out := map[string]map[string]WorkerView{}
	for _, w := range list {
		st := w.proc.Status()
		if out[w.site] == nil {
			out[w.site] = map[string]WorkerView{}
		}
		out[w.site][w.kind.id] = WorkerView{State: st.State, Error: st.Error, Log: workerLog(w.kind.id, w.site)}
	}
	return out
}
