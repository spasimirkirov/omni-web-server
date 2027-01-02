package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed web/index.html web/app.css web/app.js web/favicon.ico web/favicon-48x48.png web/apple-touch-icon.png
var webFS embed.FS

type ServiceView struct {
	Name      string     `json:"name"`
	Title     string     `json:"title"`
	Installed bool       `json:"installed"`
	Version   string     `json:"version"`
	Port      int        `json:"port"`
	Path      string     `json:"path"`
	URL       string     `json:"url,omitempty"`
	Info      string     `json:"info,omitempty"`
	Status    ProcStatus `json:"status"`
	Update    string     `json:"update,omitempty"` // newer version that can be installed from here
	// RestartNeeded: the generated config changed while the service runs.
	RestartNeeded bool `json:"restart_needed,omitempty"`
}

type DevToolsView struct {
	Composer       string   `json:"composer"`                  // version, "" when not installed
	ComposerLatest string   `json:"composer_latest,omitempty"` // latest stable, "" when unknown
	ComposerPath   string   `json:"composer_path"`
	Node           []string `json:"node"`
	NodeDefault    string   `json:"node_default"`
	Shims          []string `json:"shims"`
}

type ExtView struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Builtin bool   `json:"builtin"`
	Missing bool   `json:"missing,omitempty"` // enabled, but its DLL is gone
}

type PHPView struct {
	Minor      string            `json:"minor"`
	Version    string            `json:"version"`
	Update     string            `json:"update,omitempty"` // newer patch release, install it with Update
	Pecl       []PeclView        `json:"pecl,omitempty"`
	Path       string            `json:"path"`
	IniPath    string            `json:"ini_path"`
	Default    bool              `json:"default"`
	InUse      bool              `json:"in_use"`
	Workers    int               `json:"workers"`
	Running    int               `json:"running"`
	Port       int               `json:"port"`
	Ports      []int             `json:"ports"`
	Extensions []ExtView         `json:"extensions"`
	INI        map[string]string `json:"ini"`
	Defaults   map[string]string `json:"ini_defaults"`
	Warnings   []string          `json:"warnings"`
	Removable  bool              `json:"removable"`
	// MaxRequests: a worker restarts after this many requests (0 = never).
	MaxRequests int `json:"max_requests"`
	// XdebugOn: the xdebug extension is switched on; XdebugMode is xdebug.mode.
	XdebugOn   bool   `json:"xdebug_on"`
	XdebugMode string `json:"xdebug_mode"`
	Busy       int    `json:"busy"`
	Queued     int    `json:"queued"`
}

type StateView struct {
	Version   string                           `json:"version"`
	Root      string                           `json:"root"`
	Platform  string                           `json:"platform"`
	Admin     bool                             `json:"admin"`
	Settings  SettingsView                     `json:"settings"`
	Services  []ServiceView                    `json:"services"`
	Sites     []Site                           `json:"sites"`
	PHP       []PHPView                        `json:"php"`
	Tasks     []TaskView                       `json:"tasks"`
	Warnings  []string                         `json:"warnings"`
	WebOn     bool                             `json:"web_on"`
	ShimsDir  string                           `json:"shims_dir"`
	HostsFile string                           `json:"hosts_file"`
	DNS       dnsStatus                        `json:"dns"`
	SSL       sslStatus                        `json:"ssl"`
	Tools     DevToolsView                     `json:"tools"`
	Shares    map[string]string                `json:"shares"`
	Workers   map[string]map[string]WorkerView `json:"workers"`
	Update    UpdateView                       `json:"update"`
	Updates   []UpdateItem                     `json:"updates"`
}

type SettingsView struct {
	DashboardPort int    `json:"dashboard_port"`
	HTTPPort      int    `json:"http_port"`
	MySQLPort     int    `json:"mysql_port"`
	PostgresPort  int    `json:"postgres_port"`
	TLD           string `json:"tld"`
	WWWDir        string `json:"www_dir"`
	AutoVhost     bool   `json:"auto_vhost"`
	ManageHosts   bool   `json:"manage_hosts"`
	WildcardDNS   bool   `json:"wildcard_dns"`
	AddToPath     bool   `json:"add_to_path"`
	DNSPort       int    `json:"dns_port"`
	SSL           bool   `json:"ssl"`
	LANAccess     bool   `json:"lan_access"`
	LANAddress    string `json:"lan_address,omitempty"` // of this PC, when LANAccess is on
	HTTPSPort     int    `json:"https_port"`
	Autostart     bool   `json:"autostart"`
	OpenBrowser   bool   `json:"open_browser"`
	RunAsAdmin    bool   `json:"run_as_admin"`
	DefaultPHP    string `json:"default_php"`
	MySQLFlavor   string `json:"mysql_flavor"`
	HasRootPass   bool   `json:"has_root_password"`

	Tuning TuningView `json:"tuning"`
}

// TuningView is the performance settings with their defaults applied, plus
// facts about this PC that the dashboard uses for recommendations.
type TuningView struct {
	CodeVisible     string `json:"code_visible"` // "2" or "0"
	OpcacheCLI      bool   `json:"opcache_cli"`
	LogStatic       bool   `json:"log_static"`
	HTTP2           bool   `json:"http2"`
	FastDB          bool   `json:"fast_db"`
	BufferPool      string `json:"innodb_buffer_pool"`
	RedisPersist    bool   `json:"redis_persist"`
	RedisMaxMemory  string `json:"redis_maxmemory"`
	CPUs            int    `json:"cpus"`
	WorkersAdvice   int    `json:"workers_recommended"`
	RAMMB           int    `json:"ram_mb"`
	PoolAdviceMB    int    `json:"pool_recommended_mb"`
	DefenderApplied bool   `json:"defender_applied"`
}

func (a *App) cachedVersion(key string, fn func() string) string {
	a.mu.Lock()
	v, ok := a.versions[key]
	a.mu.Unlock()
	if ok {
		return v
	}
	v = fn()
	a.mu.Lock()
	a.versions[key] = v
	a.mu.Unlock()
	return v
}

// fileDiffers reports whether the file exists and differs from want.
func fileDiffers(path, want string) bool {
	old, err := os.ReadFile(path)
	return err == nil && string(old) != want
}

func (a *App) tuningView(cfg *Config) TuningView {
	t := cfg.Tuning
	ram := totalRAMMB()
	v := TuningView{
		CodeVisible: t.revalidateFreq(), OpcacheCLI: t.opcacheCLIOn(), LogStatic: t.LogStatic, HTTP2: t.http2On(),
		FastDB: t.FastDB, BufferPool: t.bufferPool(), RedisPersist: t.RedisPersist, RedisMaxMemory: t.redisMax(),
		CPUs: runtime.NumCPU(), WorkersAdvice: recommendedWorkers(runtime.NumCPU()), RAMMB: ram,
		DefenderApplied: t.DefenderApplied,
	}
	if ram > 0 {
		v.PoolAdviceMB = recommendBufferPoolMB(ram)
	}
	return v
}

func (a *App) State() StateView {
	cfg := a.config()
	a.mu.Lock()
	sites := append([]Site(nil), a.sites...)
	warnings := append([]string(nil), a.warnings...)
	phpWarn := a.phpWarnings
	webOn := a.webWanted
	dns := a.dnsSnap
	pools := map[string]*phpPool{}
	for k, v := range a.pools {
		pools[k] = v
	}
	a.mu.Unlock()

	st := StateView{
		Version:  appVersion,
		Root:     a.root,
		Platform: runtime.GOOS,
		Admin:    isAdmin(),
		Settings: SettingsView{
			DashboardPort: cfg.DashboardPort, HTTPPort: cfg.HTTPPort, MySQLPort: cfg.MySQL.Port, PostgresPort: cfg.Postgres.Port,
			TLD: cfg.TLD, WWWDir: a.abs(cfg.WWWDir), AutoVhost: cfg.AutoVhost, ManageHosts: cfg.ManageHosts,
			WildcardDNS: cfg.WildcardDNS, AddToPath: cfg.AddToPath, DNSPort: cfg.DNSPort, SSL: cfg.SSL, HTTPSPort: cfg.HTTPSPort, LANAccess: cfg.LANAccess, LANAddress: lanAddress(cfg),
			Autostart: cfg.Autostart, OpenBrowser: cfg.OpenBrowser, RunAsAdmin: cfg.RunAsAdmin, DefaultPHP: cfg.DefaultPHP,
			MySQLFlavor: cfg.MySQL.Flavor, HasRootPass: cfg.MySQL.RootPassword != "",
			Tuning: a.tuningView(cfg),
		},
		Sites:     sites,
		Tasks:     a.tasks.List(),
		Warnings:  warnings,
		WebOn:     webOn,
		ShimsDir:  a.path("bin", "shims"),
		HostsFile: a.hostsFile(cfg),
		DNS:       dns,
		SSL:       a.sslStatus(cfg),
	}
	apacheBin := a.apacheBin(cfg)
	st.Services = append(st.Services, ServiceView{
		Name: "apache", Title: "Apache", Installed: apacheBin != "" && exists(apacheBin),
		Version: a.cachedVersion("apache", func() string { return binVersion(apacheBin, apacheVersionRe, "-v") }),
		Port:    cfg.HTTPPort, Path: apacheBin, Status: a.apache.Status(),
	})
	mysqlBin := a.mysqlBin(cfg)
	title := "MySQL"
	if cfg.MySQL.Flavor == "mariadb" {
		title = "MariaDB"
	}
	st.Services = append(st.Services, ServiceView{
		Name: "mysql", Title: title, Installed: mysqlBin != "" && exists(mysqlBin),
		Version: a.cachedVersion("mysql", func() string { return binVersion(mysqlBin, mysqlVersionRe, "--version") }),
		Port:    cfg.MySQL.Port, Path: mysqlBin, Status: a.mysql.Status(), Update: a.mysqlUpdate(cfg),
		RestartNeeded: a.mysql.Running() && fileDiffers(a.mysqlIniPath(), a.renderMyIni(cfg)),
	})
	postgresBin := a.postgresBin(cfg)
	st.Services = append(st.Services, ServiceView{
		Name: "postgres", Title: "PostgreSQL", Installed: installed(postgresBin), Version: a.postgresVersion(cfg),
		Port: cfg.Postgres.Port, Path: postgresBin, Status: a.postgres.Status(),
		RestartNeeded: a.postgres.Running() && fileDiffers(a.postgresConfPath(), a.renderPostgresConf(cfg)),
	})
	mailpitBin := a.mailpitBin(cfg)
	st.Services = append(st.Services, ServiceView{
		Name: "mailpit", Title: "Mailpit", Installed: installed(mailpitBin),
		Version: a.cachedVersion("mailpit", func() string { return binVersion(mailpitBin, mailpitVersionRe, "version") }),
		Port:    cfg.Mailpit.SMTPPort, Path: mailpitBin, Status: a.mailpit.Status(),
		URL:  fmt.Sprintf("http://localhost:%d/", cfg.Mailpit.UIPort),
		Info: fmt.Sprintf("SMTP 127.0.0.1:%d · inbox on port %d", cfg.Mailpit.SMTPPort, cfg.Mailpit.UIPort),
	})
	redisBin := a.redisBin(cfg)
	st.Services = append(st.Services, ServiceView{
		Name: "redis", Title: "Redis", Installed: installed(redisBin),
		Version: a.cachedVersion("redis", func() string { return binVersion(redisBin, redisVersionRe, "--version") }),
		Port:    cfg.Redis.Port, Path: redisBin, Status: a.redis.Status(),
		RestartNeeded: a.redis.Running() && fileDiffers(a.path("etc", "redis", "redis.conf"), a.redisConfText(cfg)),
	})
	for i := range st.Services {
		if v := &st.Services[i]; v.Name != "mysql" {
			v.Update, _ = a.serviceUpdate(v.Name, cfg)
		}
	}
	st.Tools = DevToolsView{NodeDefault: cfg.Node.Default}
	if exists(a.composerPhar()) {
		st.Tools.ComposerPath = a.composerPhar()
		st.Tools.Composer = a.composerCurrent(cfg)
		if !cfg.SkipUpdateCheck { // peek asks getcomposer.org
			st.Tools.ComposerLatest = composerLatest.peek()
		}
	}
	for v := range cfg.Node.Versions {
		st.Tools.Node = append(st.Tools.Node, v)
	}
	sort.Slice(st.Tools.Node, func(i, j int) bool { return compareVersions(st.Tools.Node[i], st.Tools.Node[j]) > 0 })
	for n := range a.shims(cfg) {
		st.Tools.Shims = append(st.Tools.Shims, n)
	}
	sort.Strings(st.Tools.Shims)
	st.Shares = a.shareURLs()
	st.Workers = a.workerViews()
	st.Update = a.updateView()

	required := requiredPHP(cfg, sites)
	defaults := map[string]string{}
	for _, kv := range phpDefaultIni(cfg.Tuning) {
		defaults[kv[0]] = kv[1]
	}
	for _, minor := range cfg.phpVersions() {
		p := cfg.PHP[minor]
		v := PHPView{
			Minor: minor, Version: p.Version, Path: a.phpCGI(p), IniPath: a.phpIniPath(minor),
			Default: minor == cfg.DefaultPHP, InUse: contains(required, minor), Workers: p.Workers,
			Port: phpPortBase(minor), Ports: phpPorts(minor, p.Workers), INI: p.INI, Defaults: defaults, Warnings: phpWarn[minor],
			Removable:   p.Dir != "" && strings.HasPrefix(a.abs(p.Dir), a.path("bin")+string(os.PathSeparator)),
			MaxRequests: p.maxRequests(), XdebugOn: contains(p.Extensions, "xdebug"), XdebugMode: p.xdebugMode(),
		}
		if pool := pools[minor]; pool != nil {
			v.Busy, v.Queued = pool.dispatcher.stats()
			for _, w := range pool.workers {
				if w.Status().State == "running" {
					v.Running++
				}
			}
		}
		enabled := withDependencies(p.Extensions, a.availableExtensions(p))
		seen := map[string]bool{}
		for _, e := range a.availableExtensions(p) {
			seen[e] = true
			v.Extensions = append(v.Extensions, ExtView{Name: e, Enabled: contains(enabled, e) || contains(p.Builtin, e), Builtin: contains(p.Builtin, e)})
		}
		for _, e := range p.Builtin {
			if !seen[e] && e != "core" && e != "standard" {
				v.Extensions = append(v.Extensions, ExtView{Name: e, Enabled: true, Builtin: true})
			}
		}
		for _, e := range extMissing(p.Extensions, p.Builtin, a.availableExtensions(p)) {
			v.Extensions = append(v.Extensions, ExtView{Name: e, Enabled: true, Missing: true})
		}
		sort.Slice(v.Extensions, func(i, j int) bool { return v.Extensions[i].Name < v.Extensions[j].Name })
		v.Pecl = a.peclViews(p)
		for _, r := range catalogPeek() {
			if r.Minor == minor && newerPatch(p.Version, r.Version) {
				v.Update = r.Version
			}
		}
		st.PHP = append(st.PHP, v)
	}
	st.Updates = updateItems(st, toolUpdates())
	return st
}

// ---- HTTP plumbing ----

type apiError struct {
	code int
	msg  string
}

func (e apiError) Error() string { return e.msg }

func badRequest(format string, args ...any) error {
	return apiError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func handle(fn func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		if err != nil {
			code := http.StatusInternalServerError
			var ae apiError
			if errors.As(err, &ae) {
				code = ae.code
			}
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		if v == nil {
			v = map[string]bool{"ok": true}
		}
		writeJSON(w, http.StatusOK, v)
	}
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v); err != nil {
		return badRequest("invalid JSON body: %v", err)
	}
	return nil
}

// guard blocks cross-site requests and DNS rebinding: the Host header must be
// local, and everything except the static pages needs the key (see connect.go).
func guard(port int, token string, next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, h := range []string{"localhost", "127.0.0.1", "[::1]"} {
		allowed[fmt.Sprintf("%s:%d", h, port)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		page := r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/")
		if !page && !validToken(r, token) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or old key: open Omni Web Server again from the tray icon or with `ows open`"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if desktopExe() != "" {
			http.Error(w, "Omni Web Server has its own window: open it from the Start menu, the tray icon or with `ows open`.", http.StatusNotFound)
			return
		}
		b, _ := webFS.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	})
	for _, f := range []string{"app.css", "app.js", "favicon.ico", "favicon-48x48.png", "apple-touch-icon.png"} {
		f := f
		cache := "max-age=86400"
		if strings.HasPrefix(f, "app.") {
			cache = "no-store"
		}
		mux.HandleFunc("GET /"+f, func(w http.ResponseWriter, r *http.Request) {
			b, _ := webFS.ReadFile("web/" + f)
			w.Header().Set("Cache-Control", cache)
			http.ServeContent(w, r, f, time.Time{}, bytes.NewReader(b))
		})
	}
	mux.HandleFunc("GET /api/ping", handle(func(r *http.Request) (any, error) {
		return map[string]bool{"quitting": a.isQuitting()}, nil
	}))
	// Answered only when the server is quit: the desktop window keeps this
	// request open and closes with the server. After a crash there is no
	// answer, so the window stays and offers to start the server again.
	mux.HandleFunc("GET /api/quit/wait", handle(func(r *http.Request) (any, error) {
		select {
		case <-a.quitting:
		case <-r.Context().Done():
			go a.windowClosed()
		}
		return nil, nil
	}))
	mux.HandleFunc("GET /api/state", handle(func(r *http.Request) (any, error) { return a.State(), nil }))

	mux.HandleFunc("POST /api/services/{name}/{action}", handle(func(r *http.Request) (any, error) {
		return nil, a.serviceAction(r.PathValue("name"), r.PathValue("action"))
	}))

	mux.HandleFunc("POST /api/rescan", handle(func(r *http.Request) (any, error) { return nil, a.Apply(false) }))
	mux.HandleFunc("POST /api/hosts/sync", handle(func(r *http.Request) (any, error) { return nil, a.Apply(true) }))

	mux.HandleFunc("POST /api/sites", handle(func(r *http.Request) (any, error) {
		var body struct {
			Name, Path, PHP, DocRoot string
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.addSite(body.Name, body.Path, body.PHP, body.DocRoot)
	}))
	mux.HandleFunc("PATCH /api/sites/{name}", handle(func(r *http.Request) (any, error) {
		var body struct {
			Enabled *bool   `json:"enabled"`
			PHP     *string `json:"php"`
			DocRoot *string `json:"docroot"`
			// FastRewrite puts the front controller in the vhost and ignores .htaccess.
			FastRewrite *bool   `json:"fast_rewrite"`
			Queue       *bool   `json:"queue"`
			Schedule    *bool   `json:"schedule"`
			Node        *string `json:"node"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.updateSite(r.PathValue("name"), body.Enabled, body.PHP, body.DocRoot, body.FastRewrite, body.Queue, body.Schedule, body.Node)
	}))
	mux.HandleFunc("DELETE /api/sites/{name}", handle(func(r *http.Request) (any, error) {
		name := r.PathValue("name")
		return nil, a.update(func(c *Config) error {
			s, ok := c.Sites[name]
			if !ok {
				return apiError{404, "no such site"}
			}
			if s.Path == "" {
				return badRequest("projects inside www are removed by deleting or moving their folder")
			}
			delete(c.Sites, name)
			return nil
		})
	}))
	mux.HandleFunc("POST /api/app-url/fix", handle(func(r *http.Request) (any, error) {
		var body struct {
			Names []string `json:"names"`
		}
		_ = decode(r, &body)
		done, err := a.fixEnvURLs(body.Names)
		return map[string]any{"fixed": done}, err
	}))
	// WordPress settings (see wordpress.go)
	mux.HandleFunc("GET /api/sites/{name}/wordpress", handle(func(r *http.Request) (any, error) {
		return a.wordpressView(r.PathValue("name"))
	}))
	mux.HandleFunc("POST /api/sites/{name}/wordpress/config", handle(func(r *http.Request) (any, error) {
		var body struct {
			Values map[string]string `json:"values"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.wpSetConfig(r.PathValue("name"), body.Values)
	}))
	mux.HandleFunc("POST /api/sites/{name}/wordpress/options", handle(func(r *http.Request) (any, error) {
		var body map[string]any
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.wpSetOptions(r.PathValue("name"), body)
	}))
	mux.HandleFunc("POST /api/sites/{name}/wordpress/password", handle(func(r *http.Request) (any, error) {
		var body struct{ User, Password string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.wpSetPassword(r.PathValue("name"), body.User, body.Password)
	}))
	mux.HandleFunc("POST /api/sites/{name}/wordpress/flush", handle(func(r *http.Request) (any, error) {
		n, err := a.wpFlush(r.PathValue("name"))
		return map[string]int{"transients": n}, err
	}))
	mux.HandleFunc("POST /api/sites/{name}/wordpress/url", handle(func(r *http.Request) (any, error) {
		var body struct{ From string }
		_ = decode(r, &body)
		t, err := a.startWPFixURL(r.PathValue("name"), body.From)
		if err != nil {
			return nil, err
		}
		return t.View(), nil
	}))
	mux.HandleFunc("POST /api/wpcli/install", handle(func(r *http.Request) (any, error) {
		const title = "Install WP-CLI"
		if a.tasks.Busy(title) {
			return nil, badRequest("already running")
		}
		return a.tasks.Run(title, a.installWPCLI).View(), nil
	}))
	mux.HandleFunc("GET /api/autorun", handle(func(r *http.Request) (any, error) { return a.autorunView(), nil }))
	mux.HandleFunc("POST /api/autorun", handle(func(r *http.Request) (any, error) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		if err := a.setAutorun(body.Enabled); err != nil {
			return nil, err
		}
		return a.autorunView(), nil
	}))
	mux.HandleFunc("POST /api/sites/{name}/open", handle(func(r *http.Request) (any, error) {
		var body struct{ What string }
		_ = decode(r, &body)
		return nil, a.openSite(r.PathValue("name"), body.What)
	}))

	mux.HandleFunc("GET /api/php/catalog", handle(func(r *http.Request) (any, error) {
		cat, err := phpCatalog()
		if err != nil {
			return nil, fmt.Errorf("could not load the PHP release list: %v", err)
		}
		cfg := a.config()
		out := make([]PHPRelease, len(cat))
		copy(out, cat)
		for i := range out {
			if p, ok := cfg.PHP[out[i].Minor]; ok {
				out[i].Installed = p.Version
				out[i].Update = newerPatch(p.Version, out[i].Version)
			}
		}
		return out, nil
	}))
	mux.HandleFunc("GET /api/php/{minor}/pecl", handle(func(r *http.Request) (any, error) {
		return a.peclAvailability(r.PathValue("minor"))
	}))
	mux.HandleFunc("POST /api/php/add", handle(func(r *http.Request) (any, error) {
		var body struct{ Path string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		if !confirmElevated("Add this PHP? Its programs will run with administrator rights, because Omni Web Server does.\n\n" + body.Path) {
			return nil, badRequest("cancelled")
		}
		return nil, a.addPHPFolder(body.Path)
	}))
	mux.HandleFunc("POST /api/php/default", handle(func(r *http.Request) (any, error) {
		var body struct{ Version string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.update(func(c *Config) error {
			if _, ok := c.PHP[body.Version]; !ok {
				return badRequest("PHP %s is not installed", body.Version)
			}
			c.DefaultPHP = body.Version
			return nil
		})
	}))
	mux.HandleFunc("POST /api/php/{minor}/extensions", handle(func(r *http.Request) (any, error) {
		var body struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.setExtension(r.PathValue("minor"), body.Name, body.Enabled)
	}))
	mux.HandleFunc("POST /api/php/{minor}/settings", handle(func(r *http.Request) (any, error) {
		var body struct {
			Workers     int               `json:"workers"`
			INI         map[string]string `json:"ini"`
			MaxRequests *int              `json:"max_requests"`
			XdebugMode  *string           `json:"xdebug_mode"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.setPHPSettings(r.PathValue("minor"), body.Workers, body.INI, body.MaxRequests, body.XdebugMode)
	}))
	mux.HandleFunc("DELETE /api/php/{minor}", handle(func(r *http.Request) (any, error) {
		return nil, a.removePHP(r.PathValue("minor"))
	}))

	mux.HandleFunc("POST /api/install", handle(func(r *http.Request) (any, error) {
		var body struct {
			Component string `json:"component"`
			Version   string `json:"version"`
			URL       string `json:"url"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		if body.URL != "" && !confirmElevated("Download and install "+body.Component+" from this address? Its programs will run with administrator rights, because Omni Web Server does.\n\n"+body.URL) {
			return nil, badRequest("cancelled")
		}
		t, err := a.startInstall(body.Component, body.Version, body.URL)
		if err != nil {
			return nil, err
		}
		return t.View(), nil
	}))
	mux.HandleFunc("GET /api/tasks/{id}", handle(func(r *http.Request) (any, error) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		t := a.tasks.Get(id)
		if t == nil {
			return nil, apiError{404, "no such task"}
		}
		return t.View(), nil
	}))

	mux.HandleFunc("POST /api/settings", handle(func(r *http.Request) (any, error) {
		var body map[string]json.RawMessage
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.updateSettings(body)
	}))

	mux.HandleFunc("POST /api/tld", handle(func(r *http.Request) (any, error) {
		var body struct{ TLD string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		t, err := a.startTLDChange(body.TLD)
		if err != nil {
			return nil, err
		}
		return t.View(), nil
	}))
	mux.HandleFunc("GET /api/defender", handle(func(r *http.Request) (any, error) { return a.defenderView(), nil }))
	mux.HandleFunc("POST /api/defender", handle(func(r *http.Request) (any, error) {
		var body struct{ Action string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.defenderAction(body.Action)
	}))

	mux.HandleFunc("GET /api/databases", handle(func(r *http.Request) (any, error) {
		s, err := a.dbServer(r.URL.Query().Get("server"))
		if err == nil {
			err = s.ready()
		}
		if err != nil {
			return nil, err
		}
		dbs, err := s.list()
		if dbs == nil {
			dbs = []string{}
		}
		return dbs, err
	}))
	mux.HandleFunc("POST /api/databases", handle(func(r *http.Request) (any, error) {
		var body struct{ Name, Server string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		s, err := a.dbServer(body.Server)
		if err != nil {
			return nil, err
		}
		return nil, s.create(body.Name)
	}))
	mux.HandleFunc("DELETE /api/databases/{name}", handle(func(r *http.Request) (any, error) {
		s, err := a.dbServer(r.URL.Query().Get("server"))
		if err != nil {
			return nil, err
		}
		return nil, s.drop(r.PathValue("name"))
	}))
	mux.HandleFunc("GET /api/backups", handle(func(r *http.Request) (any, error) {
		return map[string]any{"backups": a.listBackups(), "daily": !a.config().SkipDailyBackup, "folder": a.backupDir()}, nil
	}))
	mux.HandleFunc("POST /api/backups", handle(func(r *http.Request) (any, error) {
		var body struct{ Database, Server string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		t, err := a.startBackup(body.Server, body.Database)
		if err != nil {
			return nil, err
		}
		return t.View(), nil
	}))
	mux.HandleFunc("POST /api/backups/restore", handle(func(r *http.Request) (any, error) {
		var body struct{ File string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		t, err := a.startRestore(body.File)
		if err != nil {
			return nil, err
		}
		return t.View(), nil
	}))
	mux.HandleFunc("DELETE /api/backups/{file}", handle(func(r *http.Request) (any, error) {
		return nil, a.deleteBackup(r.PathValue("file"))
	}))
	mux.HandleFunc("POST /api/mysql/password", handle(func(r *http.Request) (any, error) {
		var body struct{ Password string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		if err := a.setRootPassword(a.config(), body.Password); err != nil {
			return nil, err
		}
		return nil, a.update(func(c *Config) error { c.MySQL.RootPassword = body.Password; return nil })
	}))

	mux.HandleFunc("GET /api/report", handle(func(r *http.Request) (any, error) {
		id, _ := strconv.Atoi(r.URL.Query().Get("task"))
		return a.report(a.tasks.Get(id)), nil
	}))
	mux.HandleFunc("GET /api/logs", handle(func(r *http.Request) (any, error) {
		entries, _ := os.ReadDir(a.path("logs"))
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".log") {
				names = append(names, strings.TrimSuffix(e.Name(), ".log"))
			}
		}
		sort.Strings(names)
		return names, nil
	}))
	mux.HandleFunc("GET /api/logs/{name}", handle(func(r *http.Request) (any, error) {
		name := r.PathValue("name")
		if strings.ContainsAny(name, `/\.`) {
			return nil, badRequest("invalid log name")
		}
		n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		if n <= 0 || n > 2000 {
			n = 300
		}
		return map[string]string{"text": lastLines(a.path("logs", name+".log"), n)}, nil
	}))
	mux.HandleFunc("POST /api/ssl/trust", handle(func(r *http.Request) (any, error) { return nil, a.TrustCA() }))
	mux.HandleFunc("GET /api/ssl/ca.crt", func(w http.ResponseWriter, r *http.Request) {
		if _, _, err := a.loadCA(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", `attachment; filename="omni-ca.crt"`)
		http.ServeFile(w, r, a.caCertPath())
	})
	mux.HandleFunc("GET /api/tools", handle(func(r *http.Request) (any, error) { return a.listTools(), nil }))
	mux.HandleFunc("GET /api/migrate", handle(func(r *http.Request) (any, error) {
		return a.withImported(detectSources(r.URL.Query().Get("fresh") != "")), nil
	}))
	mux.HandleFunc("POST /api/migrate", handle(func(r *http.Request) (any, error) {
		var body struct {
			Kind      string
			Root      string
			Password  *string
			Projects  []string // nil: all
			Databases []string
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		t, err := a.startMigration(body.Kind, body.Root, migrateOptions{Password: body.Password, Projects: body.Projects, Databases: body.Databases})
		if err != nil {
			return nil, err
		}
		return t.View(), nil
	}))
	mux.HandleFunc("GET /api/node/majors", handle(func(r *http.Request) (any, error) {
		all, err := nodeReleases()
		return nodeMajors(all), err
	}))
	mux.HandleFunc("POST /api/node/default", handle(func(r *http.Request) (any, error) {
		var body struct{ Version string }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return nil, a.update(func(c *Config) error {
			if _, ok := c.Node.Versions[body.Version]; !ok {
				return badRequest("Node.js %s is not installed", body.Version)
			}
			c.Node.Default = body.Version
			return nil
		})
	}))
	mux.HandleFunc("GET /api/sites/{name}/share", handle(func(r *http.Request) (any, error) {
		a.mu.Lock()
		sites := append([]Site(nil), a.sites...)
		a.mu.Unlock()
		for _, s := range sites {
			if s.Name == r.PathValue("name") {
				return map[string]any{"problems": shareProblems(s)}, nil
			}
		}
		return nil, apiError{404, "no such site"}
	}))
	mux.HandleFunc("POST /api/sites/{name}/share", handle(func(r *http.Request) (any, error) {
		var body struct{ On bool }
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		if !body.On {
			a.stopShare(r.PathValue("name"))
			return nil, nil
		}
		u, err := a.startShare(r.PathValue("name"))
		return map[string]string{"url": u}, err
	}))
	mux.HandleFunc("GET /api/templates", handle(func(r *http.Request) (any, error) {
		return map[string]any{"templates": a.templates(r.URL.Query().Get("fresh") != ""), "git": toolPath("git") != "", "node": a.nodeBinDir(a.config()) != ""}, nil
	}))
	mux.HandleFunc("POST /api/projects", handle(func(r *http.Request) (any, error) {
		var body newProject
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		t, err := a.startNewProject(body)
		if err != nil {
			return nil, err
		}
		return t.View(), nil
	}))
	mux.HandleFunc("POST /api/update/check", handle(func(r *http.Request) (any, error) {
		return a.checkEverything(), nil
	}))
	mux.HandleFunc("POST /api/update/install", handle(func(r *http.Request) (any, error) {
		t, err := a.startUpdate()
		if err != nil {
			return nil, err
		}
		return t.View(), nil
	}))
	mux.HandleFunc("POST /api/quit", handle(func(r *http.Request) (any, error) {
		go a.Shutdown()
		return nil, nil
	}))
	return guard(a.conn.Port, a.conn.Token, mux)
}

func (a *App) serviceAction(name, action string) error {
	type fns struct{ start, stop func() error }
	m := map[string]fns{
		"all":      {a.StartAll, a.StopAll},
		"apache":   {a.StartWeb, a.StopWeb},
		"mysql":    {a.StartMySQL, a.StopMySQL},
		"mailpit":  {a.mailpit.Start, a.mailpit.Stop},
		"redis":    {a.redis.Start, a.redis.Stop},
		"postgres": {a.postgres.Start, a.postgres.Stop},
	}
	f, ok := m[name]
	if !ok {
		return apiError{404, "unknown service " + name}
	}
	switch action {
	case "start":
		return f.start()
	case "stop":
		return f.stop()
	case "restart":
		_ = f.stop()
		return f.start()
	}
	return apiError{404, "unknown action " + action}
}

func (a *App) addSite(name, path, php, docroot string) error {
	if !validSiteName(name) {
		return badRequest("invalid site name (letters, digits, dot, dash, underscore)")
	}
	if path == "" || !filepath.IsAbs(path) || !isDir(path) {
		return badRequest("project path must be an existing absolute folder")
	}
	return a.update(func(c *Config) error {
		if _, ok := c.Sites[name]; ok {
			return badRequest("a site named %s already exists", name)
		}
		if php != "" {
			if _, ok := c.PHP[php]; !ok {
				return badRequest("PHP %s is not installed", php)
			}
		}
		c.Sites[name] = &SiteConfig{Enabled: true, Path: a.rel(filepath.Clean(path)), PHP: php, DocRoot: docroot}
		return nil
	})
}

func (a *App) updateSite(name string, enabled *bool, php, docroot *string, fastRewrite, queue, schedule *bool, node *string) error {
	return a.update(func(c *Config) error {
		s, ok := c.Sites[name]
		if !ok {
			return apiError{404, "no such site: " + name}
		}
		if enabled != nil {
			s.Enabled = *enabled
		}
		if php != nil {
			if *php != "" {
				if _, ok := c.PHP[*php]; !ok {
					return badRequest("PHP %s is not installed", *php)
				}
			}
			s.PHP = *php
		}
		if fastRewrite != nil {
			s.FastRewrite = *fastRewrite
		}
		if queue != nil {
			s.Queue = *queue
		}
		if schedule != nil {
			s.Schedule = *schedule
		}
		if node != nil {
			if *node != "" && !nodeMajorRe.MatchString(*node) {
				return badRequest("choose a Node.js version such as 22")
			}
			s.Node = *node
		}
		if docroot != nil {
			d := strings.TrimSpace(*docroot)
			if strings.Contains(filepath.ToSlash(d), "../") {
				return badRequest("document root must not contain ..")
			}
			s.DocRoot = filepath.ToSlash(d)
		}
		return nil
	})
}

func (a *App) openSite(name, what string) error {
	a.mu.Lock()
	var site *Site
	for i := range a.sites {
		if a.sites[i].Name == name {
			s := a.sites[i]
			site = &s
		}
	}
	a.mu.Unlock()
	if site == nil {
		return apiError{404, "no such site"}
	}
	switch what {
	case "folder":
		return openFolder(site.Path)
	case "terminal":
		return openTerminal(site.Path, firstOnPath(firstOnPath(os.Environ(), a.path("bin", "shims")), site.nodeDir))
	default:
		return openURL("http://" + site.Host + portSuffix(a.config().HTTPPort))
	}
}

func portSuffix(p int) string {
	if p == 80 {
		return ""
	}
	return fmt.Sprintf(":%d", p)
}

func (a *App) addPHPFolder(dir string) error {
	cgi := ""
	if isDir(dir) {
		if !exists(filepath.Join(dir, exeName("php-cgi"))) {
			return badRequest("%s does not contain %s", dir, exeName("php-cgi"))
		}
	} else if exists(dir) && strings.Contains(filepath.Base(dir), "php-cgi") {
		cgi, dir = dir, ""
	} else {
		return badRequest("enter a PHP folder or a php-cgi binary")
	}
	return a.update(func(c *Config) error {
		_, err := a.registerPHP(c, dir, cgi)
		return err
	})
}

func (a *App) setExtension(minor, name string, on bool) error {
	return a.update(func(c *Config) error {
		p, ok := c.PHP[minor]
		if !ok {
			return apiError{404, "PHP " + minor + " is not installed"}
		}
		if contains(p.Builtin, name) {
			return badRequest("%s is built into PHP and always on", name)
		}
		if on && !contains(a.availableExtensions(p), name) {
			return badRequest("extension %s not found in %s", name, a.phpExtDir(p))
		}
		var out []string
		for _, e := range p.Extensions {
			if e != name {
				out = append(out, e)
			}
		}
		if on {
			out = append(out, name)
		}
		sort.Strings(out)
		p.Extensions = out
		return nil
	})
}

var iniKeyRe = func() func(string) bool {
	return func(k string) bool {
		if k == "" || len(k) > 100 {
			return false
		}
		for _, r := range k {
			if !(r == '.' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				return false
			}
		}
		return true
	}
}()

func (a *App) setPHPSettings(minor string, workers int, ini map[string]string, maxRequests *int, xdebugMode *string) error {
	return a.update(func(c *Config) error {
		p, ok := c.PHP[minor]
		if !ok {
			return apiError{404, "PHP " + minor + " is not installed"}
		}
		if workers != 0 {
			if workers < 1 || workers > maxWorkers {
				return badRequest("workers must be between 1 and %d", maxWorkers)
			}
			p.Workers = workers
		}
		if maxRequests != nil {
			if *maxRequests < 0 || *maxRequests > maxMaxReqs {
				return badRequest("requests per worker must be 0 (never restart) or up to %d", maxMaxReqs)
			}
			v := *maxRequests
			p.MaxRequests = &v
		}
		if xdebugMode != nil {
			if !validXdebugMode(*xdebugMode) {
				return badRequest("debug mode must be one of: %s", strings.Join(xdebugModes, " / "))
			}
			p.XdebugMode = *xdebugMode
		}
		if ini != nil {
			clean := map[string]string{}
			for k, v := range ini {
				k = strings.TrimSpace(k)
				if !iniKeyRe(k) || strings.ContainsAny(v, "\r\n") {
					return badRequest("invalid ini setting %q", k)
				}
				if k == "extension" || k == "zend_extension" || k == "extension_dir" {
					return badRequest("use the extension toggles instead of %s", k)
				}
				clean[k] = strings.TrimSpace(v)
			}
			p.INI = clean
		}
		return nil
	})
}

func (a *App) removePHP(minor string) error {
	var dir string
	err := a.update(func(c *Config) error {
		p, ok := c.PHP[minor]
		if !ok {
			return apiError{404, "PHP " + minor + " is not installed"}
		}
		if len(c.PHP) == 1 {
			return badRequest("cannot remove the only PHP version")
		}
		dir = a.abs(p.Dir)
		delete(c.PHP, minor)
		for _, s := range c.Sites {
			if s.PHP == minor {
				s.PHP = ""
			}
		}
		if c.DefaultPHP == minor {
			c.DefaultPHP = ""
		}
		return nil
	})
	if err != nil {
		return err
	}
	if dir != "" && strings.HasPrefix(dir, a.path("bin", "php")+string(os.PathSeparator)) {
		return os.RemoveAll(dir)
	}
	return nil
}

func (a *App) startInstall(component, version, u string) (*Task, error) {
	if u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return nil, badRequest("URL must start with http:// or https://")
	}
	if u != "" && !contains([]string{"php", "apache", "mysql", "mariadb", "postgres", "mailpit", "redis"}, component) {
		// Never install something else than what was asked for.
		return nil, badRequest("%s cannot be installed from a URL", component)
	}
	var title string
	var fn func(t *Task) error
	switch component {
	case "php":
		title = "Install PHP " + version
		fn = func(t *Task) error { return a.installPHP(t, version, u) }
	case "apache":
		title = "Install Apache"
		fn = func(t *Task) error { return a.installApache(t, u) }
	case "mysql", "mariadb":
		title = "Install " + map[string]string{"mysql": "MySQL", "mariadb": "MariaDB"}[component]
		fn = func(t *Task) error { return a.installMySQL(t, component, u) }
	case "mysqlupdate":
		title = "Update the database server"
		fn = a.updateMySQL
	case "serviceupdate":
		s, ok := a.updatables()[version]
		if !ok {
			return nil, badRequest("unknown service %q", version)
		}
		title = "Update " + s.title
		fn = func(t *Task) error { return a.updateService(t, version) }
	case "updateall":
		title = "Update all"
		fn = func(t *Task) error {
			return updateAll(t, func() []UpdateItem { return installable(a.State().Updates) }, a.startInstall)
		}
	case "adminer":
		title = "Install Adminer"
		fn = func(t *Task) error { return a.installAdminer(t) }
	case "composer":
		title = "Install Composer"
		fn = func(t *Task) error { return a.installComposer(t) }
	case "composer-reinstall":
		title = "Reinstall Composer"
		fn = func(t *Task) error { return a.installComposerOpt(t, true) }
	case "toolupdate":
		if findDevTool(version) == nil {
			return nil, badRequest("unknown tool %q", version)
		}
		title = "Update " + version
		fn = func(t *Task) error { return a.updateTool(t, version) }
	case "node": // system-wide through winget; also queued by older installers
		title = "Install Node.js"
		fn = func(t *Task) error { return a.installTool(t, "node") }
	case "projectnode": // for the projects that choose it
		if !nodeMajorRe.MatchString(version) {
			return nil, badRequest("choose a Node.js version such as 22")
		}
		title = "Install Node.js " + version
		fn = func(t *Task) error { return a.installProjectNode(t, version) }
	case "mailpit":
		title = "Install Mailpit"
		fn = func(t *Task) error { return a.installMailpit(t, u) }
	case "redis":
		title = "Install Redis"
		fn = func(t *Task) error { return a.installRedis(t, u) }
	case "postgres":
		title = "Install PostgreSQL"
		fn = func(t *Task) error { return a.installPostgres(t, u) }
	case "phpredis": // alias of "phpext" for redis; empty version = every installed PHP
		title = "Add Redis extension to PHP"
		if version != "" {
			title += " " + version
		}
		fn = func(t *Task) error { return a.installPECLAll(t, version, "redis", true) }
	case "phpext": // PECL extension from the registry; version is "8.4:redis" or "8.4:redis:download"
		minor, rest, _ := strings.Cut(version, ":")
		name, mode, _ := strings.Cut(rest, ":")
		if !peclKnown(name) {
			return nil, badRequest("unknown extension %q", name)
		}
		title = "Download " + name + " for PHP " + minor
		fn = func(t *Task) error { return a.installPECLAll(t, minor, name, mode != "download") }
	case "xdebug":
		title = "Install Xdebug for PHP " + version
		fn = func(t *Task) error { return a.installXdebug(t, version) }
	case "tool":
		title = "Install " + version
		fn = func(t *Task) error { return a.installTool(t, version) }
	case "migrate": // queued by the installer: "migrate:laragon"
		return a.startMigration(version, "", migrateOptions{})
	default:
		return nil, badRequest("unknown component %q", component)
	}
	if a.tasks.Busy(title) {
		return nil, badRequest("%s is already running", title)
	}
	if other := a.tasks.Running(); strings.HasPrefix(other, selfUpdateTitle) {
		return nil, badRequest("Omni Web Server is being updated; try again after it")
	}
	return a.tasks.Run(title, fn), nil
}

func (a *App) updateSettings(body map[string]json.RawMessage) error {
	return a.update(func(c *Config) error {
		for k, raw := range body {
			var err error
			switch k {
			case "auto_vhost":
				err = json.Unmarshal(raw, &c.AutoVhost)
			case "manage_hosts":
				err = json.Unmarshal(raw, &c.ManageHosts)
			case "wildcard_dns":
				err = json.Unmarshal(raw, &c.WildcardDNS)
			case "ssl":
				err = json.Unmarshal(raw, &c.SSL)
			case "lan_access":
				err = json.Unmarshal(raw, &c.LANAccess)
			case "autostart":
				err = json.Unmarshal(raw, &c.Autostart)
			case "add_to_path":
				err = json.Unmarshal(raw, &c.AddToPath)
			case "check_updates":
				var on bool
				if err = json.Unmarshal(raw, &on); err == nil {
					c.SkipUpdateCheck = !on
				}
			case "daily_backup":
				var on bool
				if err = json.Unmarshal(raw, &on); err == nil {
					c.SkipDailyBackup = !on
				}
			case "run_as_admin":
				err = json.Unmarshal(raw, &c.RunAsAdmin)
			case "open_browser":
				err = json.Unmarshal(raw, &c.OpenBrowser)
			case "tld":
				var t string
				if err = json.Unmarshal(raw, &t); err == nil {
					t, terr := normalizeTLD(t)
					if terr != nil {
						return badRequest("%v", terr)
					}
					c.TLD = t
				}
			case "code_visible":
				var v string
				if err = json.Unmarshal(raw, &v); err == nil {
					if v != "0" && v != "2" {
						return badRequest("code_visible must be 0 or 2")
					}
					if v == "2" {
						v = ""
					}
					c.Tuning.CodeVisible = v
				}
			case "opcache_cli":
				var on bool
				if err = json.Unmarshal(raw, &on); err == nil {
					c.Tuning.OpcacheCLI = &on
				}
			case "http2":
				var on bool
				if err = json.Unmarshal(raw, &on); err == nil {
					c.Tuning.HTTP2 = &on
				}
			case "log_static":
				err = json.Unmarshal(raw, &c.Tuning.LogStatic)
			case "fast_db":
				err = json.Unmarshal(raw, &c.Tuning.FastDB)
			case "redis_persist":
				err = json.Unmarshal(raw, &c.Tuning.RedisPersist)
			case "innodb_buffer_pool":
				var v string
				if err = json.Unmarshal(raw, &v); err == nil {
					v, verr := normalizePool(v)
					if verr != nil {
						return badRequest("%v", verr)
					}
					c.Tuning.BufferPool = v
				}
			case "redis_maxmemory":
				var v string
				if err = json.Unmarshal(raw, &v); err == nil {
					v, verr := normalizeRedisMax(v)
					if verr != nil {
						return badRequest("%v", verr)
					}
					c.Tuning.RedisMaxMemory = v
				}
			case "www_dir":
				var d string
				if err = json.Unmarshal(raw, &d); err == nil {
					if d == "" {
						return badRequest("www folder cannot be empty")
					}
					if err := os.MkdirAll(a.abs(d), 0o755); err != nil {
						return badRequest("cannot use %s: %v", d, err)
					}
					c.WWWDir = a.rel(a.abs(d))
				}
			case "http_port", "mysql_port", "postgres_port", "dashboard_port", "dns_port", "https_port":
				var p int
				if err = json.Unmarshal(raw, &p); err == nil {
					if p < 1 || p > 65535 {
						return badRequest("invalid port")
					}
					switch k {
					case "http_port":
						if a.apache.Running() && p != c.HTTPPort {
							return badRequest("stop Apache before changing its port")
						}
						c.HTTPPort = p
						a.apache.spec.Port = p
					case "mysql_port":
						if a.mysql.Running() && p != c.MySQL.Port {
							return badRequest("stop MySQL before changing its port")
						}
						c.MySQL.Port = p
						a.mysql.spec.Port = p
					case "postgres_port":
						if a.postgres.Running() && p != c.Postgres.Port {
							return badRequest("stop PostgreSQL before changing its port")
						}
						c.Postgres.Port = p
						a.postgres.spec.Port = p
					case "dashboard_port":
						c.DashboardPort = p
					case "dns_port":
						c.DNSPort = p
					case "https_port":
						c.HTTPSPort = p
					}
				}
			default:
				return badRequest("unknown setting %q", k)
			}
			if err != nil {
				return badRequest("invalid value for %s", k)
			}
		}
		return nil
	})
}

// Serve runs the dashboard until Shutdown is called.
func (a *App) Serve(openBrowser bool) error {
	cfg := a.config()
	addr := fmt.Sprintf("127.0.0.1:%d", cfg.DashboardPort)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("dashboard port %d is in use (is Omni Web Server already running?): %v", cfg.DashboardPort, err)
	}
	token, err := newToken()
	if err != nil {
		return err
	}
	a.conn = connection{Port: cfg.DashboardPort, Token: token}
	if err := writeConnection(a.root, a.conn); err != nil {
		return fmt.Errorf("cannot save the key of the dashboard: %v", err)
	}
	defer removeConnection(a.root, token)
	srv := &http.Server{Handler: a.routes(), ReadHeaderTimeout: 10 * time.Second}
	url := fmt.Sprintf("http://localhost:%d/", cfg.DashboardPort)
	a.log.Printf("Omni Web Server %s dashboard at %s (root %s)", appVersion, url, a.root)

	if err := a.Apply(false); err != nil {
		a.log.Printf("apply: %v", err)
	}
	a.removeUnfinishedProjects()
	a.removeOldSetups()
	go a.watch()
	go a.updateLoop()
	if !devCopy {
		go a.backupLoop()
	}
	a.startTray()
	go func() {
		a.runPendingInstalls()
		if a.config().Autostart {
			if err := a.StartAll(); err != nil {
				a.log.Printf("autostart: %v", err)
			}
		}
	}()
	if openBrowser && cfg.OpenBrowser {
		go func() { time.Sleep(500 * time.Millisecond); _ = openDashboard(a.conn) }()
	}
	go func() {
		<-a.quit
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown stops everything and ends Serve.
func (a *App) Shutdown() { a.shutdown("shutting down", a.StopAll) }

// shutdownWithWindows is Shutdown for when Windows shuts down or the user signs
// out. There are only seconds left and new programs may no longer start, so it
// closes the databases, which could lose data; the rest ends with this process.
func (a *App) shutdownWithWindows() {
	a.shutdown("Windows is shutting down: stopping the databases", a.stopDatabases)
}

func (a *App) shutdown(why string, stop func() error) {
	a.quitOnce.Do(func() {
		a.log.Print(why)
		close(a.quitting)
		time.Sleep(200 * time.Millisecond) // lets the answers to the window and to "ows quit" out
		if err := stop(); err != nil {
			a.log.Printf("stopping: %v", err)
		}
		a.stopDNS()
		closeTray()
		a.log.Printf("stopped")
		close(a.quit)
	})
}

func (a *App) isQuitting() bool {
	select {
	case <-a.quitting:
		return true
	default:
		return false
	}
}

// windowClosed tells the user, once ever, that the server goes on without the window.
func (a *App) windowClosed() {
	time.Sleep(time.Second) // the window also closes when the server is about to quit
	if a.isQuitting() || a.config().TrayHintShown {
		return
	}
	a.trayBalloon("Omni Web Server is still running", "Your sites stay available. To stop it, right-click this icon and choose Quit.", false)
	_ = a.update(func(c *Config) error { c.TrayHintShown = true; return nil })
}
