package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Updating Apache, Mailpit and Redis: the new version goes next to the old one,
// which comes back when the new one does not start. (MySQL: mysqlupdate.go.)

type updatable struct {
	title   string
	proc    *Proc
	bin     func(*Config) string
	version func(*Config) string // installed
	marker  string               // file that shows where the program is inside the zip
	referer string
	find    func() (u string, err error) // newest build; its version is part of the address
	start   func() error
	stop    func() error
	get     func(*Config) any // the part of the config that says where it is
	set     func(*Config, any)
	moved   func(dir string) any
}

func (a *App) updatables() map[string]updatable {
	cached := func(key string, bin string, find func() string) string {
		if !installed(bin) {
			return ""
		}
		return a.cachedVersion(key, find)
	}
	return map[string]updatable{
		"apache": {
			title: "Apache", proc: a.apache, bin: a.apacheBin,
			version: func(c *Config) string {
				bin := a.apacheBin(c)
				return cached("apache", bin, func() string { return binVersion(bin, apacheVersionRe, "-v") })
			},
			marker: "bin/" + exeName("httpd"), referer: "https://www.apachelounge.com/download/",
			find: latestApacheURL, start: a.StartWeb, stop: a.apache.Stop,
			get:   func(c *Config) any { return c.Apache },
			set:   func(c *Config, v any) { c.Apache = v.(ApacheConfig) },
			moved: func(dir string) any { return ApacheConfig{Dir: dir} },
		},
		"mailpit": {
			title: "Mailpit", proc: a.mailpit, bin: a.mailpitBin,
			version: func(c *Config) string {
				bin := a.mailpitBin(c)
				return cached("mailpit", bin, func() string { return binVersion(bin, mailpitVersionRe, "version") })
			},
			marker: exeName("mailpit"), find: latestMailpitURL, start: a.mailpit.Start, stop: a.mailpit.Stop,
			get:   func(c *Config) any { return [2]string{c.Mailpit.Dir, c.Mailpit.Bin} },
			set:   func(c *Config, v any) { p := v.([2]string); c.Mailpit.Dir, c.Mailpit.Bin = p[0], p[1] },
			moved: func(dir string) any { return [2]string{dir, ""} },
		},
		"redis": {
			title: "Redis", proc: a.redis, bin: a.redisBin,
			version: func(c *Config) string {
				bin := a.redisBin(c)
				return cached("redis", bin, func() string { return binVersion(bin, redisVersionRe, "--version") })
			},
			marker: exeName("redis-server"), find: latestRedisURL, start: a.redis.Start, stop: a.redis.Stop,
			get:   func(c *Config) any { return [2]string{c.Redis.Dir, c.Redis.Bin} },
			set:   func(c *Config, v any) { p := v.([2]string); c.Redis.Dir, c.Redis.Bin = p[0], p[1] },
			moved: func(dir string) any { return [2]string{dir, ""} },
		},
	}
}

// latestMailpitURL is the newest Windows build, with its version in the address.
func latestMailpitURL() (string, error) {
	body, err := fetchText("https://api.github.com/repos/axllent/mailpit/releases/latest")
	if err != nil {
		return "", err
	}
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal([]byte(body), &rel); err != nil {
		return "", err
	}
	if versionRe.FindString(rel.Tag) == "" {
		return "", fmt.Errorf("unexpected Mailpit release %q", rel.Tag)
	}
	return "https://github.com/axllent/mailpit/releases/download/" + rel.Tag + "/mailpit-windows-amd64.zip", nil
}

// versionInURL prefers the file name: a folder may carry another number.
func versionInURL(u string) string {
	if v := versionRe.FindString(path.Base(u)); v != "" {
		return v
	}
	return versionRe.FindString(u)
}

// refreshLatest looks up the newest versions of the installed services. A
// failed lookup keeps what was known before.
func (a *App) refreshLatest() {
	if runtime.GOOS != "windows" {
		return
	}
	a.refreshMySQLLatest()
	cfg := a.config()
	for name, s := range a.updatables() {
		if !a.ownInstall(name, s.bin(cfg)) {
			continue
		}
		u, err := s.find()
		if err != nil {
			a.log.Printf("looking for a newer %s: %v", s.title, err)
			continue
		}
		a.mu.Lock()
		a.latest[name] = u
		a.mu.Unlock()
	}
}

// ownInstall: a program that Omni Web Server downloaded itself, in bin/<kind>.
func (a *App) ownInstall(kind, bin string) bool {
	return runtime.GOOS == "windows" && installed(bin) &&
		strings.HasPrefix(strings.ToLower(filepath.Clean(bin)), strings.ToLower(a.path("bin", kind)+string(os.PathSeparator)))
}

// serviceUpdate is the newer version to offer and where it is, "" when there is none.
func (a *App) serviceUpdate(name string, cfg *Config) (version, u string) {
	a.mu.Lock()
	u = a.latest[name]
	a.mu.Unlock()
	if u == "" {
		return "", ""
	}
	s := a.updatables()[name]
	cur := s.version(cfg)
	version = versionInURL(u)
	if cur == "" || version == "" || compareVersions(version, cur) <= 0 || !a.ownInstall(name, s.bin(cfg)) {
		return "", ""
	}
	return version, u
}

func (a *App) updateService(t *Task, name string) error {
	s := a.updatables()[name]
	cfg := a.config()
	from := s.version(cfg)
	to, u := a.serviceUpdate(name, cfg)
	if to == "" {
		return fmt.Errorf("%s has no update", s.title)
	}
	folder := map[string]string{"apache": "httpd"}[name]
	if folder == "" {
		folder = name
	}
	folder += "-" + to
	if a.ownInstall(filepath.Join(name, folder), s.bin(cfg)) {
		return fmt.Errorf("%s already runs from %s", s.title, folder)
	}

	t.SetSteps([]string{"Download the new version", "Stop " + s.title, "Start the new version"})
	step := func(i int, fn func() error) error {
		t.StepStatus(i, "running")
		if err := fn(); err != nil {
			t.StepStatus(i, "failed")
			return err
		}
		t.StepStatus(i, "done")
		return nil
	}
	var dir string
	if err := step(0, func() (err error) {
		dir, err = a.installZip(t, u, s.referer, "", name, folder, s.marker)
		return err
	}); err != nil {
		return err
	}

	wasRunning := s.proc.Running()
	if err := step(1, s.stop); err != nil {
		return err
	}
	// A newer Redis may save its data in a format the old one cannot read.
	data, saved := a.path("data", "redis"), a.path("tmp", "redis-before-update")
	if name == "redis" && exists(data) {
		_ = os.RemoveAll(saved)
		if _, err := copyTree(data, saved, func(int) {}); err != nil {
			if wasRunning {
				_ = s.start()
			}
			return fmt.Errorf("nothing was changed: copying the Redis data failed: %v", err)
		}
		defer os.RemoveAll(saved)
	}

	old := s.get(cfg)
	use := func(v any) error {
		defer func() { // the caches belong to the other version
			a.mu.Lock()
			delete(a.versions, name)
			if name == "apache" {
				a.staticMods = map[string]map[string]bool{}
			}
			a.mu.Unlock()
		}()
		return a.update(func(c *Config) error { s.set(c, v); return nil })
	}
	err := step(2, func() error {
		if err := use(s.moved(a.rel(dir))); err != nil {
			return err
		}
		if err := s.start(); err != nil {
			return err
		}
		time.Sleep(2 * time.Second) // one that ends right after it answered
		if !s.proc.Running() {
			return fmt.Errorf("it stopped right after the start: %s", s.proc.Status().Error)
		}
		if failMySQLUpdate {
			return errors.New("failed for a test")
		}
		return nil
	})
	if err != nil {
		a.log.Printf("%s update to %s failed, going back to %s: %v", name, to, from, err)
		t.Set("Going back to "+from, -1)
		back := s.stop()
		if back == nil && name == "redis" && exists(saved) {
			back = swapDir(data, saved)
		}
		if e := use(old); back == nil {
			back = e
		}
		if back == nil && wasRunning {
			back = s.start()
		}
		if back != nil {
			return fmt.Errorf("%s %s did not work (%v) and going back to %s failed: %v", s.title, to, err, from, back)
		}
		return fmt.Errorf("%s %s did not work, so %s is back: %v", s.title, to, from, err)
	}
	if !wasRunning {
		_ = s.stop()
	}
	t.Set(fmt.Sprintf("%s %s works. The old version stays in %s; delete that folder when you no longer need it.", s.title, to, a.ownFolder(name, s.bin(cfg))), 1)
	return nil
}

// ownFolder is the folder in bin/<kind> that holds the program.
func (a *App) ownFolder(kind, bin string) string {
	rel, err := filepath.Rel(a.path("bin", kind), bin)
	if err != nil {
		return filepath.Dir(bin)
	}
	return a.path("bin", kind, strings.Split(rel, string(os.PathSeparator))[0])
}
