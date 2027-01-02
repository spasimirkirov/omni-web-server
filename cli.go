package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
)

const usage = `Omni Web Server %s - Apache + PHP + MySQL with automatic virtual hosts

Usage: ows.exe [command]

  serve [--no-browser]           run the dashboard and services in the foreground (default)
  start                          start Omni Web Server in the background and all services
  stop                           stop Apache, PHP and MySQL
  restart [apache|mysql]         restart services
  quit                           stop services and close Omni Web Server
  status                         show services and sites
  open                           open the window (or the dashboard in the browser)

  new <name> --git <url> [--branch x] [--depth 1] [--php 8.3] [--composer] [--env] [--npm] [--db [--db-name n]]
                                 clone a Git repository into a new project (nothing runs unless asked)
  sites                          list projects and their vhosts
  site enable|disable <name>     toggle the vhost of a project
  site php <name> <ver|default>  choose the PHP version of a project
  site root <name> <dir|auto>    override the document root (relative to the project)
  site add <name> <path> [ver]   add a vhost for a folder outside www
  site remove <name>             remove a vhost added with "site add"

  php                            list installed PHP versions
  php available                  list PHP versions that can be downloaded
  php install <ver>              download PHP (e.g. 8.4, or 7.4.33 from the archives)
  php default <ver>              set the default PHP version
  php add <folder|php-cgi>       register an existing PHP folder
  ext <ver>                      list extensions of a PHP version
  ext <ver> on|off <ext...>      enable or disable extensions
  ini <ver> <key>=<value>...     set php.ini values (empty value resets)

  install apache|mysql|mariadb|postgres|adminer|mailpit|redis [url]   download a component
  install composer               download Composer (shim: composer)
  install node                   Node.js LTS, system-wide via winget (same as: install tool node)
  install xdebug <php-ver>       download Xdebug for a PHP version and enable it
  install phpredis [php-ver]     same as: ext <ver> install redis (without a version: every PHP)
  ext <ver> pecl                 PECL extensions (redis, apcu, ...) with builds for this PHP
  ext <ver> install <name> [--no-enable]   download a PECL extension (php_<name>.dll) and enable it
  install tool <id>              install a Windows app with winget (see "tools")
  install toolupdate <id>        update a Windows app with winget (tools shows "update available")
  migrate [laragon|xampp] [--root <dir>] [--password <pw>] [--yes]
                                 import projects and databases from Laragon or XAMPP
                                 and take over as the main server (shows the steps first)
  tools                          list developer tools and whether they are installed
  node [default <ver>]           bundled Node.js from older versions: list / choose the default
  share <site> [off]             public https URL for a site (Cloudflare quick tunnel)

  init [--www <folder>] [--install apache,php,mysql,...] [--path on|off] [--admin on|off] [--updates on|off]
                                 prepare settings without starting (used by the installer);
                                 --install queues downloads for the first start,
                                 --path puts php, composer, mysql and ows on the user PATH,
                                 --admin starts the server as administrator from the window,
                                 --updates checks for new versions once a day
  cleanup                        remove hosts entries, DNS rule, PATH entry and registry key
  db                             list databases
  db create|drop <name>          create or drop a database
  db backup [name]               back up one database or all of them
  db backups                     list the backups
  db restore <file>              replace a database with a backup
  hosts                          rewrite the hosts file (and DNS rule) now
  dns [on|off]                   wildcard DNS: every *.<suffix> name resolves to this PC
  ssl [on|off|trust]             HTTPS for every site with a locally trusted certificate
  logs <name> [lines]            print a log (apache_error, mysql_error, php83_error, ...)
`

func runCLI(root string, args []string) int {
	cmd := args[0]
	rest := args[1:]
	var err error
	switch cmd {
	case "serve", "run":
		err = cmdServe(root, !hasFlag(rest, "--no-browser"))
	case "hosts-apply": // internal: invoked elevated to replace the hosts file
		err = cmdHostsApply(rest)
	case "protect": // internal: the installer limits who may change the folder
		err = cmdProtect(root)
	case "helper": // internal: run as Windows by the scheduled task (helper.go)
		err = cmdHelper(rest)
	case "helper-install": // internal: used by the installer
		err = cmdHelperInstall(root)
	case "helper-remove": // internal: used by the uninstaller
		err = cmdHelperRemove()
	case "run-setup": // internal: starts the installer of an update
		err = cmdRunSetup(root, rest)
	case "connect": // internal: used by the desktop window
		err = cmdConnect(root, rest)
	case "init":
		err = cmdInit(root, rest)
	case "cleanup":
		err = cmdCleanup(root)
	case "migrate":
		if len(rest) > 0 && rest[0] == "detect" { // used by the installer: "kind|root" per line
			for _, s := range detectSources(true) {
				fmt.Printf("%s|%s\n", s.Kind, s.Root)
			}
			break
		}
		c, cerr := newClient(root)
		if cerr != nil {
			err = cerr
			break
		}
		err = c.migrate(rest)
	case "help", "-h", "--help", "/?":
		fmt.Printf(usage, appVersion)
	case "version", "--version":
		fmt.Println("Omni Web Server", appVersion)
	default:
		c, cerr := newClient(root)
		if cerr != nil {
			err = cerr
			break
		}
		err = c.run(cmd, rest)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		// A message box only when nobody can read the line above: not in Git Bash or
		// a script, and not for helpers that another program waits for.
		_, noStderr := os.Stderr.Stat()
		if !hasConsole() && noStderr != nil && cmd != "hosts-apply" && cmd != "connect" && cmd != "run-setup" {
			showError(err.Error())
		}
		return 1
	}
	return 0
}

func hasFlag(args []string, f string) bool {
	for _, a := range args {
		if a == f {
			return true
		}
	}
	return false
}

func cmdServe(root string, browser bool) error {
	waitWhileQuitting(root)
	// Already running (e.g. the shortcut clicked again): just show the dashboard.
	if c, err := newClient(root); err == nil && c.running() {
		fmt.Println("Omni Web Server is already running")
		if browser {
			conn, _ := readConnection(root)
			return openDashboard(conn)
		}
		return nil
	}
	if !devCopy && !singleInstance() {
		return errors.New("Omni Web Server is already running from another folder. Quit it first (tray icon → Quit Omni Web Server)")
	}
	initProcessGroup()
	app, err := NewApp(root, "")
	if err != nil {
		return err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		app.Shutdown()
	}()
	fmt.Printf("Omni Web Server %s is running (Ctrl+C to stop; `ows open` shows the window)\n", appVersion)
	return app.Serve(browser)
}

// cmdInit prepares the folder (settings, www) without starting services. The
// installer runs it with the www folder the user picked.
func cmdInit(root string, args []string) error {
	www, install, path, admin, updates := "", "", "", "", ""
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "--www":
			www = args[i+1]
		case "--install":
			install = args[i+1]
		case "--path":
			path = args[i+1]
		case "--admin":
			admin = args[i+1]
		case "--updates":
			updates = args[i+1]
		}
	}
	if admin != "" && admin != "on" && admin != "off" {
		return errors.New("usage: ows init --admin on|off")
	}
	if path != "" && path != "on" && path != "off" {
		return errors.New("usage: ows init --path on|off")
	}
	if updates != "" && updates != "on" && updates != "off" {
		return errors.New("usage: ows init --updates on|off")
	}
	app, err := NewApp(root, www)
	if err != nil {
		return err
	}
	if updates != "" {
		app.cfg.SkipUpdateCheck = updates == "off"
	}
	if path != "" {
		app.cfg.AddToPath = path == "on"
	}
	if admin != "" {
		app.cfg.RunAsAdmin = admin == "on"
	}
	for _, item := range strings.Split(install, ",") {
		if item = strings.TrimSpace(item); item != "" && !contains(app.cfg.PendingInstalls, item) && !app.alreadyInstalled(app.cfg, item) {
			app.cfg.PendingInstalls = append(app.cfg.PendingInstalls, item)
		}
	}
	if err := saveConfig(root, app.cfg); err != nil {
		return err
	}
	cfg := app.config()
	_ = os.MkdirAll(app.abs(cfg.WWWDir), 0o755)
	app.writeShims(cfg)
	for _, w := range app.syncDiscovery(cfg) {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	fmt.Printf("Omni Web Server initialized in %s (projects: %s)\n", root, app.abs(cfg.WWWDir))
	return nil
}

func cmdCleanup(root string) error {
	cfg, _, err := loadConfig(root)
	if err != nil {
		return err
	}
	// Ask a running instance to stop first so files are not in use.
	if c, err := newClient(root); err == nil && c.running() {
		_ = c.call("POST", "/api/quit", nil, nil)
		time.Sleep(3 * time.Second)
	}
	app := &App{root: root, cfg: cfg, versions: map[string]string{}, log: log.New(io.Discard, "", 0)}
	for _, e := range app.Cleanup() {
		fmt.Fprintln(os.Stderr, "warning:", e)
	}
	return nil
}

func cmdHostsApply(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: hosts-apply <source> <hosts-file>")
	}
	b, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	return os.WriteFile(args[1], b, 0o644)
}

type client struct {
	root  string
	base  string
	token string
}

func newClient(root string) (*client, error) {
	cfg, _, err := loadConfig(root)
	if err != nil {
		return nil, err
	}
	conn, ok := readConnection(root)
	if !ok {
		conn.Port = cfg.DashboardPort
	}
	return &client{root: root, base: fmt.Sprintf("http://127.0.0.1:%d", conn.Port), token: conn.Token}, nil
}

var errNotRunning = errors.New("Omni Web Server is not running: start it with `ows.exe start` or the shortcut")

func (c *client) call(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	req.Host = strings.Replace(strings.TrimPrefix(c.base, "http://"), "127.0.0.1", "localhost", 1)
	req.Header.Set(tokenHeader, c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return errNotRunning
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// waitWhileQuitting lets a server that is just stopping finish, so that a new one can start.
func waitWhileQuitting(root string) {
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		c, err := newClient(root)
		var ping struct{ Quitting bool }
		if err != nil || c.call("GET", "/api/ping", nil, &ping) != nil || !ping.Quitting {
			return
		}
	}
}

func (c *client) running() bool { return c.call("GET", "/api/ping", nil, nil) == nil }

func (c *client) state() (*StateView, error) {
	var st StateView
	return &st, c.call("GET", "/api/state", nil, &st)
}

func need(args []string, n int, what string) error {
	if len(args) < n {
		return fmt.Errorf("usage: ows %s", what)
	}
	return nil
}

func (c *client) run(cmd string, args []string) error {
	switch cmd {
	case "start":
		waitWhileQuitting(c.root)
		if !c.running() {
			if err := startBackground(c.root, false, 0); err != nil {
				return err
			}
			started, err := waitForServer(c.root, 30*time.Second)
			if err != nil {
				return err
			}
			c = started
			fmt.Println("Omni Web Server started in the background")
		}
		if err := c.call("POST", "/api/services/all/start", nil, nil); err != nil {
			return err
		}
		return c.printStatus()
	case "stop":
		return c.call("POST", "/api/services/all/stop", nil, nil)
	case "restart":
		svc := "all"
		if len(args) > 0 {
			svc = args[0]
		}
		if err := c.call("POST", "/api/services/"+svc+"/restart", nil, nil); err != nil {
			return err
		}
		return c.printStatus()
	case "quit":
		return c.call("POST", "/api/quit", nil, nil)
	case "status":
		return c.printStatus()
	case "open":
		if !c.running() && desktopExe() == "" {
			return errNotRunning
		}
		conn, _ := readConnection(c.root)
		return openDashboard(conn)
	case "new":
		return c.newProject(args)
	case "sites":
		return c.printSites()
	case "site":
		return c.site(args)
	case "php":
		return c.php(args)
	case "ext":
		return c.ext(args)
	case "ini":
		return c.ini(args)
	case "install":
		if err := need(args, 1, "install apache|mysql|mariadb|postgres|adminer [url]"); err != nil {
			return err
		}
		body := map[string]string{"component": args[0]}
		if len(args) > 1 {
			if strings.HasPrefix(args[1], "http") {
				body["url"] = args[1]
			} else {
				body["version"] = args[1]
			}
		}
		return c.install(body)
	case "db":
		return c.db(args)
	case "tools":
		var tools []devTool
		if err := c.call("GET", "/api/tools", nil, &tools); err != nil {
			return err
		}
		st, err := c.state()
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tTOOL\tSTATUS")
		composer := "not installed (ows install composer)"
		if st.Tools.Composer != "" {
			composer = st.Tools.Composer
			if l := st.Tools.ComposerLatest; l != "" && compareVersions(l, composer) > 0 {
				composer += "  update available: " + l + " (ows install composer)"
			}
		}
		fmt.Fprintf(tw, "composer\tComposer\t%s\n", composer)
		if st.Tools.NodeDefault != "" { // left by an older version
			fmt.Fprintf(tw, "node\tNode.js (bundled)\t%s\n", st.Tools.NodeDefault)
		}
		for _, t := range tools {
			status := "not installed (ows install tool " + t.ID + ")"
			if t.Installed {
				status = "installed: " + t.Path
				if t.Version != "" {
					status += " (" + t.Version + ")"
				}
				if t.Available != "" {
					status += "  update available: " + t.Available + " (ows install toolupdate " + t.ID + ")"
				}
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", t.ID, t.Name, status)
		}
		tw.Flush()
		fmt.Printf("\nOn PATH via %s: %s\n", st.ShimsDir, strings.Join(st.Tools.Shims, ", "))
		return nil
	case "node":
		if len(args) >= 2 && args[0] == "default" {
			return c.call("POST", "/api/node/default", map[string]string{"version": args[1]}, nil)
		}
		st, err := c.state()
		if err != nil {
			return err
		}
		for _, v := range st.Tools.Node {
			mark := " "
			if v == st.Tools.NodeDefault {
				mark = "*"
			}
			fmt.Println(mark, v)
		}
		return nil
	case "share":
		if err := need(args, 1, "share <site> [off]"); err != nil {
			return err
		}
		on := !(len(args) > 1 && args[1] == "off")
		var out struct{ URL string }
		if err := c.call("POST", "/api/sites/"+pathEscape(args[0])+"/share", map[string]bool{"on": on}, &out); err != nil {
			return err
		}
		if on {
			var check struct{ Problems []string }
			if c.call("GET", "/api/sites/"+pathEscape(args[0])+"/share", nil, &check) == nil {
				for _, p := range check.Problems {
					fmt.Fprintln(os.Stderr, "warning:", p)
				}
			}
			fmt.Println(out.URL)
		}
		return nil
	case "hosts":
		return c.call("POST", "/api/hosts/sync", nil, nil)
	case "ssl":
		if len(args) > 0 {
			switch args[0] {
			case "on", "off":
				if err := c.call("POST", "/api/settings", map[string]bool{"ssl": args[0] == "on"}, nil); err != nil {
					return err
				}
			case "trust":
				if err := c.call("POST", "/api/ssl/trust", nil, nil); err != nil {
					return err
				}
				fmt.Println("The Omni Web Server CA is now trusted.")
			default:
				return errors.New("usage: ows ssl [on|off|trust]")
			}
		}
		st, err := c.state()
		if err != nil {
			return err
		}
		s := st.SSL
		switch {
		case !s.Enabled:
			fmt.Println("HTTPS: off")
		case s.Error != "":
			fmt.Println("HTTPS: error:", s.Error)
		default:
			fmt.Printf("HTTPS: on (port %d) - every enabled site is at https://<name>.%s\n", st.Settings.HTTPSPort, st.Settings.TLD)
		}
		if s.CA {
			trust := "NOT trusted yet: run `ows.exe ssl trust`"
			if s.Trusted {
				trust = "trusted"
			}
			fmt.Printf("Local CA: %s (expires %s), %s\n", s.CAPath, s.Expires, trust)
		}
		return nil
	case "dns":
		if len(args) > 0 {
			on := args[0] == "on"
			if !on && args[0] != "off" {
				return errors.New("usage: ows dns [on|off]")
			}
			if err := c.call("POST", "/api/settings", map[string]bool{"wildcard_dns": on}, nil); err != nil {
				return err
			}
		}
		st, err := c.state()
		if err != nil {
			return err
		}
		d := st.DNS
		switch {
		case !d.Enabled:
			fmt.Println("Wildcard DNS: off (sites resolve through the hosts file)")
		case !d.Running:
			fmt.Println("Wildcard DNS: not running:", d.Error)
		default:
			fmt.Printf("Wildcard DNS: answering *.%s on %s\n", st.Settings.TLD, d.Address)
			if d.Active {
				fmt.Printf("Windows sends *.%s lookups here (NRPT rule); the hosts file is not needed.\n", st.Settings.TLD)
			} else if d.Resolver == "nrpt" {
				fmt.Println("The Windows resolver rule is not in place yet: run `ows.exe hosts` and accept the UAC prompt.")
			} else {
				fmt.Printf("Point your resolver at it for *.%s (dnsmasq: server=/%s/127.0.0.1#%d).\n", st.Settings.TLD, st.Settings.TLD, st.Settings.DNSPort)
			}
		}
		return nil
	case "logs":
		if err := need(args, 1, "logs <name> [lines]"); err != nil {
			var names []string
			if e := c.call("GET", "/api/logs", nil, &names); e != nil {
				return e
			}
			fmt.Println(strings.Join(names, "\n"))
			return nil
		}
		lines := "200"
		if len(args) > 1 {
			lines = args[1]
		}
		var out struct{ Text string }
		if err := c.call("GET", "/api/logs/"+args[0]+"?lines="+lines, nil, &out); err != nil {
			return err
		}
		fmt.Print(out.Text)
		return nil
	}
	return fmt.Errorf("unknown command %q (see ows help)", cmd)
}

func (c *client) printStatus() error {
	st, err := c.state()
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SERVICE\tVERSION\tPORT\tSTATE\tPID")
	for _, s := range st.Services {
		state := s.Status.State
		if !s.Installed {
			state = "not installed"
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%d\n", s.Title, s.Version, s.Port, state, s.Status.PID)
	}
	for _, p := range st.PHP {
		def := ""
		if p.Default {
			def = " (default)"
		}
		fmt.Fprintf(tw, "PHP %s%s\t%s\t%d\t%d/%d workers\t\n", p.Minor, def, p.Version, p.Port, p.Running, p.Workers)
	}
	tw.Flush()
	for _, s := range st.Services {
		if s.Status.Error != "" {
			fmt.Printf("\n%s: %s\n", s.Title, s.Status.Error)
		}
	}
	for _, w := range st.Warnings {
		fmt.Println("warning:", w)
	}
	fmt.Println()
	return c.printSites()
}

func (c *client) printSites() error {
	st, err := c.state()
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SITE\tVHOST\tURL\tTYPE\tPHP\tDOCUMENT ROOT")
	for _, s := range st.Sites {
		on := "off"
		if s.Enabled {
			on = "on"
		}
		php := s.PHP
		if s.PHPSetting == "" {
			php += " (default)"
		}
		fmt.Fprintf(tw, "%s\t%s\thttp://%s%s\t%s\t%s\t%s\n", s.Name, on, s.Host, portSuffix(st.Settings.HTTPPort), cmp.Or(s.Framework, "-"), php, s.DocRoot)
	}
	tw.Flush()
	return nil
}

func (c *client) site(args []string) error {
	if err := need(args, 2, "site enable|disable|php|root|add|remove <name> ..."); err != nil {
		return err
	}
	name := args[1]
	patch := map[string]any{}
	switch args[0] {
	case "enable", "on":
		patch["enabled"] = true
	case "disable", "off":
		patch["enabled"] = false
	case "php":
		if err := need(args, 3, "site php <name> <version|default>"); err != nil {
			return err
		}
		v := args[2]
		if v == "default" {
			v = ""
		}
		patch["php"] = v
	case "root":
		if err := need(args, 3, "site root <name> <dir|auto>"); err != nil {
			return err
		}
		v := args[2]
		if v == "auto" {
			v = ""
		}
		patch["docroot"] = v
	case "add":
		if err := need(args, 3, "site add <name> <path> [php]"); err != nil {
			return err
		}
		body := map[string]string{"name": name, "path": args[2]}
		if len(args) > 3 {
			body["php"] = args[3]
		}
		if err := c.call("POST", "/api/sites", body, nil); err != nil {
			return err
		}
		return c.printSites()
	case "remove":
		return c.call("DELETE", "/api/sites/"+pathEscape(name), nil, nil)
	default:
		return fmt.Errorf("unknown site command %q", args[0])
	}
	if err := c.call("PATCH", "/api/sites/"+pathEscape(name), patch, nil); err != nil {
		return err
	}
	return c.printSites()
}

func pathEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "%", "%25"), " ", "%20")
}

func (c *client) php(args []string) error {
	if len(args) == 0 {
		st, err := c.state()
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "VERSION\tBUILD\tDEFAULT\tIN USE\tWORKERS\tPATH")
		for _, p := range st.PHP {
			fmt.Fprintf(tw, "%s\t%s\t%v\t%v\t%d/%d\t%s\n", p.Minor, p.Version, p.Default, p.InUse, p.Running, p.Workers, p.Path)
		}
		return tw.Flush()
	}
	switch args[0] {
	case "available":
		var cat []PHPRelease
		if err := c.call("GET", "/api/php/catalog", nil, &cat); err != nil {
			return err
		}
		for _, r := range cat {
			inst := ""
			if r.Installed != "" {
				inst = "  (installed " + r.Installed + ")"
				if r.Update {
					inst = "  (installed " + r.Installed + ", update available: ows php install " + r.Minor + ")"
				}
			}
			fmt.Printf("%-6s %s%s\n", r.Minor, r.Version, inst)
		}
		return nil
	case "install":
		if err := need(args, 2, "php install <version>"); err != nil {
			return err
		}
		return c.install(map[string]string{"component": "php", "version": args[1]})
	case "default":
		if err := need(args, 2, "php default <version>"); err != nil {
			return err
		}
		return c.call("POST", "/api/php/default", map[string]string{"version": args[1]}, nil)
	case "add":
		if err := need(args, 2, "php add <folder>"); err != nil {
			return err
		}
		return c.call("POST", "/api/php/add", map[string]string{"path": args[1]}, nil)
	case "remove":
		if err := need(args, 2, "php remove <version>"); err != nil {
			return err
		}
		return c.call("DELETE", "/api/php/"+args[1], nil, nil)
	}
	return fmt.Errorf("unknown php command %q", args[0])
}

func (c *client) findPHP(minor string) (*PHPView, error) {
	st, err := c.state()
	if err != nil {
		return nil, err
	}
	for i := range st.PHP {
		if st.PHP[i].Minor == minor {
			return &st.PHP[i], nil
		}
	}
	return nil, fmt.Errorf("PHP %s is not installed", minor)
}

func (c *client) ext(args []string) error {
	if err := need(args, 1, "ext <version> [on|off <ext...>]"); err != nil {
		return err
	}
	if len(args) >= 2 && args[1] == "pecl" {
		p, err := c.findPHP(args[0])
		if err != nil {
			return err
		}
		var avail map[string]string
		if err := c.call("GET", "/api/php/"+args[0]+"/pecl", nil, &avail); err != nil {
			return err
		}
		for _, e := range p.Pecl {
			state := "not downloaded"
			switch {
			case e.Missing:
				state = "MISSING (enabled, DLL gone)"
			case e.Enabled:
				state = "enabled"
			case e.Installed:
				state = "downloaded, off"
			}
			build := "no build for this PHP"
			if r := avail[e.Name]; r != "" {
				build = "build " + r
			}
			fmt.Printf("%-10s %-30s %s\n", e.Name, state, build)
		}
		fmt.Println("\nomni ext " + args[0] + " install <name>   download and enable")
		return nil
	}
	if len(args) >= 3 && args[1] == "install" {
		mode := ""
		if len(args) > 3 && args[3] == "--no-enable" {
			mode = ":download"
		}
		return c.install(map[string]string{"component": "phpext", "version": args[0] + ":" + args[2] + mode})
	}
	if len(args) >= 3 {
		on := args[1] == "on" || args[1] == "enable"
		if !on && args[1] != "off" && args[1] != "disable" {
			return errors.New("use on or off")
		}
		for _, e := range args[2:] {
			if err := c.call("POST", "/api/php/"+args[0]+"/extensions", map[string]any{"name": e, "enabled": on}, nil); err != nil {
				return err
			}
		}
	}
	p, err := c.findPHP(args[0])
	if err != nil {
		return err
	}
	for _, e := range p.Extensions {
		mark := "[ ]"
		if e.Enabled {
			mark = "[x]"
		}
		if e.Builtin {
			mark = "[=]"
		}
		if e.Missing {
			mark = "[!]"
		}
		fmt.Printf("%s %s\n", mark, e.Name)
	}
	fmt.Println("\n[x] enabled  [ ] disabled  [=] built in  [!] enabled but DLL missing (ext <ver> install <name>)")
	for _, w := range p.Warnings {
		fmt.Println("warning:", w)
	}
	return nil
}

func (c *client) ini(args []string) error {
	if err := need(args, 1, "ini <version> [key=value...]"); err != nil {
		return err
	}
	p, err := c.findPHP(args[0])
	if err != nil {
		return err
	}
	ini := map[string]string{}
	for k, v := range p.INI {
		ini[k] = v
	}
	if len(args) > 1 {
		for _, kv := range args[1:] {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				return fmt.Errorf("expected key=value, got %q", kv)
			}
			if v == "" {
				delete(ini, k)
			} else {
				ini[k] = v
			}
		}
		if err := c.call("POST", "/api/php/"+args[0]+"/settings", map[string]any{"ini": ini}, nil); err != nil {
			return err
		}
	}
	for k, v := range p.Defaults {
		if _, ok := ini[k]; !ok {
			fmt.Printf("%s = %s (default)\n", k, v)
		}
	}
	for k, v := range ini {
		fmt.Printf("%s = %s\n", k, v)
	}
	return nil
}

func (c *client) install(body map[string]string) error {
	var t TaskView
	if err := c.call("POST", "/api/install", body, &t); err != nil {
		return err
	}
	return c.waitTask(t)
}

// migrate shows what an import from Laragon/XAMPP will do and runs it after confirmation.
func (c *client) migrate(args []string) error {
	var sources []migrationSource
	if err := c.call("GET", "/api/migrate?fresh=1", nil, &sources); err != nil {
		return err
	}
	if len(sources) == 0 {
		return errors.New("no Laragon or XAMPP installation found")
	}
	kind, root := "", ""
	if len(args) > 0 {
		kind = args[0]
	}
	matches := 0
	for i := 1; i+1 < len(args); i++ {
		if args[i] == "--root" {
			root = args[i+1]
		}
	}
	for _, s := range sources {
		if s.Kind == kind && (root == "" || strings.EqualFold(filepath.Clean(root), s.Root)) {
			matches++
		}
	}
	if matches > 1 {
		return fmt.Errorf("several %s installations found; choose one with --root <folder>", kind)
	}
	for _, s := range sources {
		if kind != "" && (s.Kind != kind || root != "" && !strings.EqualFold(filepath.Clean(root), s.Root)) {
			continue
		}
		fmt.Printf("%s in %s\n  projects (%d): %s\n  databases (%d): %s\n\n", s.Name, s.Root, len(s.Projects), strings.Join(s.Projects, ", "), len(s.Databases), strings.Join(s.Databases, ", "))
		if kind == "" {
			continue
		}
		fmt.Println("This will:")
		for i, step := range s.Steps {
			fmt.Printf("  %d. %s\n", i+1, step)
		}
		body := map[string]any{"kind": kind, "root": s.Root}
		for i := 1; i+1 < len(args); i++ {
			if args[i] == "--password" {
				body["password"] = args[i+1]
			}
		}
		if !hasFlag(args, "--yes") {
			fmt.Print("\nContinue? [y/N] ")
			var answer string
			fmt.Scanln(&answer)
			if !strings.EqualFold(strings.TrimSpace(answer), "y") {
				return errors.New("cancelled")
			}
		}
		var t TaskView
		if err := c.call("POST", "/api/migrate", body, &t); err != nil {
			return err
		}
		return c.waitTask(t)
	}
	if kind != "" {
		return fmt.Errorf("no %s installation found", kind)
	}
	fmt.Println("Run \"ows migrate laragon\" or \"ows migrate xampp\" to import.")
	return nil
}

func (c *client) waitTask(t TaskView) error {
	last := ""
	for {
		if err := c.call("GET", fmt.Sprintf("/api/tasks/%d", t.ID), nil, &t); err != nil {
			return err
		}
		if t.Message != last {
			fmt.Println(t.Message)
			last = t.Message
		}
		switch t.Status {
		case "done":
			return nil
		case "error":
			return errors.New(t.Error)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (c *client) db(args []string) error {
	server := dbMySQL
	if len(args) > 0 && args[0] == "--pgsql" {
		server, args = dbPostgres, args[1:]
	}
	if len(args) == 0 {
		var dbs []string
		if err := c.call("GET", "/api/databases?server="+server, nil, &dbs); err != nil {
			return err
		}
		fmt.Println(strings.Join(dbs, "\n"))
		return nil
	}
	var t TaskView
	switch args[0] {
	case "backups":
		var out struct{ Backups []backupFile }
		if err := c.call("GET", "/api/backups", nil, &out); err != nil {
			return err
		}
		for _, b := range out.Backups {
			fmt.Printf("%s  %.1f MB\n", b.File, float64(b.Size)/1e6)
		}
		return nil
	case "backup":
		if err := c.call("POST", "/api/backups", map[string]string{"server": server, "database": strings.Join(args[1:], "")}, &t); err != nil {
			return err
		}
		return c.waitTask(t)
	}
	if err := need(args, 2, "db create|drop <name> | backup [name] | backups | restore <file>"); err != nil {
		return err
	}
	switch args[0] {
	case "create":
		return c.call("POST", "/api/databases", map[string]string{"server": server, "name": args[1]}, nil)
	case "drop":
		return c.call("DELETE", "/api/databases/"+url.PathEscape(args[1])+"?server="+server, nil, nil)
	case "restore":
		if err := c.call("POST", "/api/backups/restore", map[string]string{"file": args[1]}, &t); err != nil {
			return err
		}
		return c.waitTask(t)
	}
	return fmt.Errorf("unknown db command %q", args[0])
}
