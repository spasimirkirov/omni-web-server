package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// WordPress settings from the dashboard. wp-config.php constants are edited
// here in Go (no PHP or database needed). Database options go through WP-CLI,
// which Omni downloads on first use into bin/wp-cli (and exposes as the "wp" shim).

const wpCLIBase = "https://raw.githubusercontent.com/wp-cli/builds/gh-pages/phar/wp-cli.phar"

func (a *App) wpCLIPhar() string { return a.path("bin", "wp-cli", "wp-cli.phar") }

func (a *App) installWPCLI(t *Task) error {
	t.Set("Downloading WP-CLI", -1)
	sum, err := fetchText(wpCLIBase + ".sha256")
	if err != nil {
		return err
	}
	fields := strings.Fields(sum)
	if len(fields) == 0 {
		return errors.New("unexpected wp-cli.phar.sha256")
	}
	file, err := a.download(t, wpCLIBase, "", fields[0])
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.wpCLIPhar()), 0o755); err != nil {
		return err
	}
	if err := os.Rename(file, a.wpCLIPhar()); err != nil {
		return err
	}
	a.writeShims(a.config())
	t.Set("WP-CLI installed", 1)
	return nil
}

// ---- wp-config.php ----

// wpConst is a wp-config.php constant the dashboard manages.
type wpConst struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"` // bool | select
	Options []string `json:"options,omitempty"`
	Default string   `json:"default"` // WordPress' behaviour when the constant is not defined
	Hint    string   `json:"hint"`
}

var wpConsts = []wpConst{
	{Name: "WP_DEBUG", Label: "Debug mode", Kind: "bool", Default: "false",
		Hint: "Shows PHP notices and warnings. On for development; plugins with sloppy code get noisy."},
	{Name: "WP_DEBUG_LOG", Label: "Write errors to debug.log", Kind: "bool", Default: "false",
		Hint: "Needs debug mode. Errors go to wp-content/debug.log, so they don't break pages or AJAX responses."},
	{Name: "WP_DEBUG_DISPLAY", Label: "Show errors in the page", Kind: "bool", Default: "true",
		Hint: "Needs debug mode. Turn it off together with debug.log when notices break the layout or JSON."},
	{Name: "SCRIPT_DEBUG", Label: "Unminified core CSS/JS", Kind: "bool", Default: "false",
		Hint: "Loads the readable versions of WordPress' own scripts. Slower, but you can step through them."},
	{Name: "WP_ENVIRONMENT_TYPE", Label: "Environment", Kind: "select", Options: []string{"local", "development", "staging", "production"}, Default: "production",
		Hint: "\"local\" lets plugins switch off things like payments, e-mails to customers or CDN offloading. Also allows application passwords over plain HTTP."},
	{Name: "WP_MEMORY_LIMIT", Label: "Memory limit", Kind: "select", Options: []string{"64M", "128M", "256M", "512M", "1024M"}, Default: "40M",
		Hint: "For page builders and WooCommerce that run out of memory. Cannot exceed PHP's own memory_limit (PHP tab)."},
	{Name: "AUTOMATIC_UPDATER_DISABLED", Label: "Disable automatic updates", Kind: "bool", Default: "false",
		Hint: "Keeps core, plugins and themes at the versions you run in production. Update by hand when you choose to."},
	{Name: "DISALLOW_FILE_EDIT", Label: "Disable the file editor", Kind: "bool", Default: "false",
		Hint: "Removes Appearance > Theme File Editor, so changes go through your code editor and git."},
}

func findWPConst(name string) *wpConst {
	for i := range wpConsts {
		if wpConsts[i].Name == name {
			return &wpConsts[i]
		}
	}
	return nil
}

// define( 'NAME', value ); on its own line, not commented out.
var wpDefineRe = regexp.MustCompile(`(?m)^[ \t]*define\s*\(\s*['"]([A-Za-z_][A-Za-z0-9_]*)['"]\s*,\s*(.*?)\s*\)\s*;[^\r\n]*`)

var wpTablePrefixRe = regexp.MustCompile(`(?m)^[ \t]*\$table_prefix\s*=\s*['"]([^'"]*)['"]\s*;`)

// wpConfigPath is wp-config.php in the project or, as WordPress allows, one folder up.
func wpConfigPath(dir string) string {
	if p := filepath.Join(dir, "wp-config.php"); exists(p) {
		return p
	}
	if p := filepath.Join(filepath.Dir(dir), "wp-config.php"); exists(p) && !exists(filepath.Join(filepath.Dir(dir), "wp-settings.php")) {
		return p
	}
	return ""
}

// readWPConstants returns the raw PHP value of every define() in the file.
func readWPConstants(src string) map[string]string {
	out := map[string]string{}
	for _, m := range wpDefineRe.FindAllStringSubmatch(src, -1) {
		if _, dup := out[m[1]]; !dup {
			out[m[1]] = m[2]
		}
	}
	return out
}

// phpLiteral turns a raw PHP literal into its value: 'x' -> x, true -> true.
// Anything else (expressions, getenv(...)) is returned as it is, with ok false.
func phpLiteral(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && (raw[0] == '\'' || raw[0] == '"') && raw[len(raw)-1] == raw[0] {
		inner := raw[1 : len(raw)-1]
		if raw[0] == '\'' {
			inner = strings.NewReplacer(`\'`, `'`, `\\`, `\`).Replace(inner)
		}
		return inner, true
	}
	switch l := strings.ToLower(raw); l {
	case "true", "false":
		return l, true
	}
	if regexp.MustCompile(`^-?[0-9]+$`).MatchString(raw) {
		return raw, true
	}
	return raw, false
}

// setWPConstant sets (raw != "") or removes (raw == "") a define() in wp-config.php source.
func setWPConstant(src, name, raw string) (string, error) {
	nl := "\n"
	if strings.Contains(src, "\r\n") {
		nl = "\r\n"
	}
	line := ""
	if raw != "" {
		line = fmt.Sprintf("define( '%s', %s );", name, raw)
	}
	found := false
	out := wpDefineRe.ReplaceAllStringFunc(src, func(m string) string {
		if wpDefineRe.FindStringSubmatch(m)[1] != name {
			return m
		}
		if found || raw == "" {
			found = true
			return "\x00drop\x00"
		}
		found = true
		indent := m[:len(m)-len(strings.TrimLeft(m, " \t"))]
		return indent + line
	})
	if found {
		// drop the emptied lines entirely
		out = strings.ReplaceAll(out, "\x00drop\x00"+nl, "")
		out = strings.ReplaceAll(out, "\x00drop\x00", "")
		return out, nil
	}
	if raw == "" {
		return src, nil
	}
	// New constant: before the "stop editing" comment, or before WordPress is loaded.
	anchors := []*regexp.Regexp{
		regexp.MustCompile(`(?m)^.*That's all, stop editing!.*$`),
		regexp.MustCompile(`(?m)^[ \t]*if\s*\(\s*!\s*defined\s*\(\s*['"]ABSPATH['"]\s*\)\s*\)`),
		regexp.MustCompile(`(?m)^.*wp-settings\.php.*$`),
	}
	for _, re := range anchors {
		if loc := re.FindStringIndex(src); loc != nil {
			return src[:loc[0]] + line + nl + src[loc[0]:], nil
		}
	}
	return "", errors.New("wp-config.php has no place to add constants (no \"stop editing\" line and no wp-settings.php include)")
}

// WPConfigValue is one managed constant as the dashboard shows it.
type WPConfigValue struct {
	wpConst
	Value   string `json:"value"`   // effective value ("" for a select = WordPress' default)
	Defined bool   `json:"defined"` // present in wp-config.php
	Custom  bool   `json:"custom"`  // defined with an expression the dashboard does not edit
	Raw     string `json:"raw,omitempty"`
}

// ---- WP-CLI ----

const wpMarker = "@@OMNI@@"

// wpScript runs inside WordPress (wp eval-file). The action and input come in
// through the environment, so nothing (such as a password) ends up on a command line.
const wpScript = `<?php
$act = getenv('OMNI_WP_ACTION');
$in = json_decode(getenv('OMNI_WP_INPUT') ?: '{}', true);
$out = array();
switch ($act) {
case 'info':
	$admins = array();
	foreach (get_users(array('role' => 'administrator', 'number' => 50)) as $u) { $admins[] = $u->user_login; }
	$out = array(
		'version' => get_bloginfo('version'),
		'home' => get_option('home'),
		'siteurl' => get_option('siteurl'),
		'blogname' => get_option('blogname'),
		'blog_public' => (string) get_option('blog_public'),
		'permalink' => (string) get_option('permalink_structure'),
		'admins' => $admins,
		'multisite' => is_multisite(),
	);
	break;
case 'options':
	if (isset($in['blogname'])) { update_option('blogname', $in['blogname']); }
	if (isset($in['blog_public'])) { update_option('blog_public', $in['blog_public'] ? '1' : '0'); }
	if (isset($in['permalink'])) {
		global $wp_rewrite;
		$wp_rewrite->set_permalink_structure($in['permalink']);
		flush_rewrite_rules(false);
	}
	break;
case 'password':
	$u = get_user_by('login', $in['user']);
	if (!$u) { fwrite(STDERR, 'No user named ' . $in['user'] . "\n"); exit(1); }
	wp_set_password($in['password'], $u->ID);
	break;
case 'urls':
	update_option('home', $in['home']);
	update_option('siteurl', $in['siteurl']);
	wp_cache_flush();
	break;
case 'flush':
	global $wpdb;
	wp_cache_flush();
	$n = $wpdb->query("DELETE FROM {$wpdb->options} WHERE option_name LIKE '\\_transient\\_%' OR option_name LIKE '\\_site\\_transient\\_%'");
	flush_rewrite_rules(false);
	$out = array('transients' => (int) $n);
	break;
default:
	fwrite(STDERR, "unknown action\n");
	exit(1);
}
echo "\n` + wpMarker + `" . json_encode($out);
`

// wpArgs is the PHP command line that runs WP-CLI for a site.
func (a *App) wpArgs(s Site, args ...string) (string, []string, error) {
	cfg := a.config()
	p, ok := cfg.PHP[s.PHP]
	if !ok || a.phpCLI(p) == "" {
		return "", nil, fmt.Errorf("PHP %s is not installed", s.PHP)
	}
	if !exists(a.wpCLIPhar()) {
		return "", nil, apiError{409, "WP-CLI is not installed yet"}
	}
	full := append([]string{"-c", a.phpIniPath(s.PHP), a.wpCLIPhar(), "--path=" + s.Path, "--no-color"}, args...)
	return a.phpCLI(p), full, nil
}

// wpReady starts MySQL and switches on the PHP extensions WordPress needs.
func (a *App) wpReady(t *Task, s Site) error {
	if !a.mysql.Running() {
		t.Set("Starting MySQL", -1)
		if err := a.StartMySQL(); err != nil {
			return fmt.Errorf("starting MySQL: %v", err)
		}
	}
	return a.ensureProjectExtensions(t, s.PHP, "wordpress")
}

// wpEval runs one action of wpScript and returns its JSON output.
func (a *App) wpEval(s Site, action string, input any, plugins bool) (map[string]any, error) {
	script := a.path("tmp", "omni-wp.php")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		return nil, err
	}
	if _, err := writeIfChanged(script, []byte(wpScript)); err != nil {
		return nil, err
	}
	args := []string{"eval-file", script}
	if !plugins {
		// A broken plugin or theme must not stop the dashboard from reading or repairing the site.
		args = append(args, "--skip-plugins", "--skip-themes")
	}
	php, full, err := a.wpArgs(s, args...)
	if err != nil {
		return nil, err
	}
	in, _ := json.Marshal(input)
	cmd := hiddenCommand(php, full...)
	cmd.Dir = s.Path
	cmd.Env = append(a.toolEnv(s.PHP), "OMNI_WP_ACTION="+action, "OMNI_WP_INPUT="+string(in))
	out, err := runWithTimeout(cmd, 90*time.Second)
	text := string(out)
	i := strings.LastIndex(text, wpMarker)
	if err != nil || i < 0 {
		msg := strings.TrimSpace(ansiRe.ReplaceAllString(text, ""))
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return nil, fmt.Errorf("WP-CLI: %s", tailString(msg, 600))
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(text[i+len(wpMarker):])), &res); err != nil {
		res = map[string]any{} // json_encode(array()) is "[]"
	}
	return res, nil
}

// runWithTimeout returns the combined output and kills the process when it takes too long.
func runWithTimeout(cmd *exec.Cmd, d time.Duration) ([]byte, error) {
	var buf strings.Builder
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return []byte(buf.String()), err
	case <-time.After(d):
		_ = cmd.Process.Kill()
		<-done
		return []byte(buf.String()), fmt.Errorf("timed out after %s", d)
	}
}

// ---- dashboard view and actions ----

type WPView struct {
	Site      string          `json:"site"`
	ConfigErr string          `json:"config_error,omitempty"`
	Config    []WPConfigValue `json:"config"`
	WPCLI     bool            `json:"wpcli"`
	Error     string          `json:"error,omitempty"` // WP-CLI could not read the site
	Version   string          `json:"version,omitempty"`
	Home      string          `json:"home,omitempty"`
	SiteURL   string          `json:"siteurl,omitempty"`
	WantURL   string          `json:"want_url"`
	MoveTo    string          `json:"move_to,omitempty"` // home points elsewhere: the local address it should have
	URLFixed  bool            `json:"url_from_config"`   // WP_HOME / WP_SITEURL in wp-config.php
	Blogname  string          `json:"blogname,omitempty"`
	Public    bool            `json:"public"`
	Permalink string          `json:"permalink"`
	Admins    []string        `json:"admins,omitempty"`
	Multisite bool            `json:"multisite"`
	DebugLog  string          `json:"debug_log,omitempty"` // size, when wp-content/debug.log exists
}

func (a *App) wpSite(name string) (Site, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.sites {
		if s.Name == name {
			if s.Framework != "wordpress" {
				return s, badRequest("%s is not a WordPress site", name)
			}
			if s.Missing {
				return s, badRequest("the project folder of %s is missing", name)
			}
			return s, nil
		}
	}
	return Site{}, apiError{404, "no such site"}
}

func (a *App) wordpressView(name string) (WPView, error) {
	s, err := a.wpSite(name)
	if err != nil {
		return WPView{}, err
	}
	cfg := a.config()
	v := WPView{Site: name, WantURL: siteBaseURL(cfg, s.Host), WPCLI: exists(a.wpCLIPhar())}
	cfgPath := wpConfigPath(s.Path)
	if cfgPath == "" {
		v.ConfigErr = "wp-config.php not found"
	} else if b, err := os.ReadFile(cfgPath); err != nil {
		v.ConfigErr = err.Error()
	} else {
		defs := readWPConstants(string(b))
		for _, c := range wpConsts {
			cv := WPConfigValue{wpConst: c}
			if raw, ok := defs[c.Name]; ok {
				cv.Defined = true
				val, lit := phpLiteral(raw)
				if lit {
					cv.Value = val
				} else {
					cv.Custom, cv.Raw = true, raw
				}
			}
			if c.Kind == "bool" && cv.Value == "" && !cv.Custom {
				cv.Value = c.Default
			}
			v.Config = append(v.Config, cv)
		}
		_, h := defs["WP_HOME"]
		_, su := defs["WP_SITEURL"]
		v.URLFixed = h || su
	}
	if st, err := os.Stat(filepath.Join(s.Path, "wp-content", "debug.log")); err == nil {
		v.DebugLog = fmt.Sprintf("%.1f MB", float64(st.Size())/(1<<20))
	}
	if !v.WPCLI {
		return v, nil
	}
	if err := a.wpReady(&Task{}, s); err != nil {
		v.Error = err.Error()
		return v, nil
	}
	info, err := a.wpEval(s, "info", nil, false)
	if err != nil {
		v.Error = err.Error()
		return v, nil
	}
	str := func(k string) string { x, _ := info[k].(string); return x }
	v.Version, v.Home, v.SiteURL, v.Blogname = str("version"), str("home"), str("siteurl"), str("blogname")
	v.MoveTo = wpHomeMismatch(v.Home, v.WantURL)
	v.Public = str("blog_public") != "0"
	v.Permalink = str("permalink")
	v.Multisite, _ = info["multisite"].(bool)
	if list, ok := info["admins"].([]any); ok {
		for _, x := range list {
			if u, ok := x.(string); ok {
				v.Admins = append(v.Admins, u)
			}
		}
	}
	return v, nil
}

// wpSetConfig writes the given constants ("" removes one) to wp-config.php.
func (a *App) wpSetConfig(name string, vals map[string]string) error {
	s, err := a.wpSite(name)
	if err != nil {
		return err
	}
	path := wpConfigPath(s.Path)
	if path == "" {
		return badRequest("wp-config.php not found")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	src := string(b)
	for k, v := range vals {
		c := findWPConst(k)
		if c == nil {
			return badRequest("%s cannot be changed here", k)
		}
		raw := ""
		switch {
		case c.Kind == "bool" && (v == "true" || v == "false"):
			raw = v
		case c.Kind == "select" && v == "":
		case c.Kind == "select" && contains(c.Options, v):
			raw = phpString(v)
		default:
			return badRequest("invalid value for %s", k)
		}
		if src, err = setWPConstant(src, k, raw); err != nil {
			return err
		}
	}
	if src == string(b) {
		return nil
	}
	st, _ := os.Stat(path)
	return os.WriteFile(path, []byte(src), st.Mode().Perm())
}

// wpHtaccess is what WordPress itself writes for pretty permalinks.
const wpHtaccess = `# BEGIN WordPress
<IfModule mod_rewrite.c>
RewriteEngine On
RewriteRule .* - [E=HTTP_AUTHORIZATION:%{HTTP:Authorization}]
RewriteBase /
RewriteRule ^index\.php$ - [L]
RewriteCond %{REQUEST_FILENAME} !-f
RewriteCond %{REQUEST_FILENAME} !-d
RewriteRule . /index.php [L]
</IfModule>
# END WordPress
`

// ensureWPHtaccess adds the WordPress block to .htaccess when it is missing
// (WP-CLI cannot tell that Apache has mod_rewrite, so it never writes it).
func ensureWPHtaccess(docroot string) error {
	p := filepath.Join(docroot, ".htaccess")
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if strings.Contains(string(b), "# BEGIN WordPress") {
		return nil
	}
	s := string(b)
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	if s != "" {
		s += "\n"
	}
	return os.WriteFile(p, []byte(s+wpHtaccess), 0o644)
}

var wpPermalinks = []string{"", "/%postname%/", "/%year%/%monthnum%/%postname%/", "/%year%/%monthnum%/%day%/%postname%/", "/%category%/%postname%/", "/archives/%post_id%"}

// wpSetOptions changes the site title, search engine visibility and permalinks.
func (a *App) wpSetOptions(name string, in map[string]any) error {
	s, err := a.wpSite(name)
	if err != nil {
		return err
	}
	opts := map[string]any{}
	if v, ok := in["blogname"].(string); ok {
		opts["blogname"] = strings.TrimSpace(v)
	}
	if v, ok := in["public"].(bool); ok {
		opts["blog_public"] = v
	}
	if v, ok := in["permalink"].(string); ok {
		if !contains(wpPermalinks, v) {
			return badRequest("unknown permalink structure")
		}
		opts["permalink"] = v
		if v != "" {
			if err := ensureWPHtaccess(s.DocRoot); err != nil {
				return err
			}
		}
	}
	if len(opts) == 0 {
		return nil
	}
	if err := a.wpReady(&Task{}, s); err != nil {
		return err
	}
	_, err = a.wpEval(s, "options", opts, false)
	return err
}

func (a *App) wpSetPassword(name, user, pw string) error {
	s, err := a.wpSite(name)
	if err != nil {
		return err
	}
	if user == "" || len(pw) < 6 {
		return badRequest("choose a user and a password of at least 6 characters")
	}
	if err := a.wpReady(&Task{}, s); err != nil {
		return err
	}
	_, err = a.wpEval(s, "password", map[string]string{"user": user, "password": pw}, false)
	return err
}

// wpFlush empties the object cache and transients and rebuilds the rewrite rules.
// Plugins are loaded, so their rewrite rules and cache drop-ins take part.
func (a *App) wpFlush(name string) (int, error) {
	s, err := a.wpSite(name)
	if err != nil {
		return 0, err
	}
	if err := a.wpReady(&Task{}, s); err != nil {
		return 0, err
	}
	res, err := a.wpEval(s, "flush", nil, true)
	if err != nil {
		return 0, err
	}
	n, _ := res["transients"].(float64)
	return int(n), nil
}

func trimURL(u string) string { return strings.TrimRight(strings.TrimSpace(u), "/") }

// urlPath is the path of a URL without the trailing slash ("" for the root).
func urlPath(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil {
		return ""
	}
	return trimURL(p.Path)
}

// startWPFixURL moves the site to its local address: search-replace in every
// table (serialized data included), then home/siteurl and the wp-config.php
// constants. from is the old address; "" means the current home URL.
func (a *App) startWPFixURL(name, from string) (*Task, error) {
	s, err := a.wpSite(name)
	if err != nil {
		return nil, err
	}
	title := "WordPress address: " + name
	if a.tasks.Busy(title) {
		return nil, badRequest("already running")
	}
	return a.tasks.Run(title, func(t *Task) error {
		t.SetSteps([]string{"Get WP-CLI", "Read the current address", "Replace the old address in the database", "Set home and siteurl", "Update wp-config.php", "Flush caches"})
		step := 0
		next := func(status string) { t.StepStatus(step, status); step++ }
		t.StepStatus(0, "running")
		if !exists(a.wpCLIPhar()) {
			if err := a.installWPCLI(t); err != nil {
				return err
			}
			next("done")
		} else {
			next("skipped")
		}
		t.StepStatus(step, "running")
		if err := a.wpReady(t, s); err != nil {
			return err
		}
		info, err := a.wpEval(s, "info", nil, false)
		if err != nil {
			return err
		}
		if m, _ := info["multisite"].(bool); m {
			return errors.New("this is a multisite network: change its domains with wp search-replace --network and wp site commands")
		}
		home, _ := info["home"].(string)
		siteurl, _ := info["siteurl"].(string)
		to := siteBaseURL(a.config(), s.Host)
		if from = trimURL(from); from == "" {
			from = trimURL(home)
		}
		if _, err := url.Parse(from); err != nil || !strings.Contains(from, "://") {
			return fmt.Errorf("%q is not a URL", from)
		}
		// Only the scheme, host and port change; a WordPress in a subfolder keeps its paths.
		newHome, newSite := to+urlPath(home), to+urlPath(siteurl)
		t.AddLog(fmt.Sprintf("%s -> %s", from, newHome))
		next("done")

		t.StepStatus(step, "running")
		if from != trimURL(newHome) {
			php, base, err := a.wpArgs(s)
			if err != nil {
				return err
			}
			env := a.toolEnv(s.PHP)
			pairs := [][2]string{{from, trimURL(newHome)}}
			// Block editor and page builders store URLs JSON-escaped (https:\/\/...).
			if esc := strings.ReplaceAll(from, "/", `\/`); esc != from {
				pairs = append(pairs, [2]string{esc, strings.ReplaceAll(trimURL(newHome), "/", `\/`)})
			}
			for _, p := range pairs {
				args := append(append([]string{}, base...), "search-replace", p[0], p[1], "--all-tables-with-prefix", "--skip-columns=guid", "--report-changed-only", "--skip-plugins", "--skip-themes")
				if err := a.runLogged(t, "wp search-replace "+p[0]+" "+p[1], s.Path, env, php, args...); err != nil {
					return err
				}
			}
			next("done")
		} else {
			next("skipped")
		}

		t.StepStatus(step, "running")
		if _, err := a.wpEval(s, "urls", map[string]string{"home": newHome, "siteurl": newSite}, false); err != nil {
			return err
		}
		next("done")

		t.StepStatus(step, "running")
		changed := false
		if p := wpConfigPath(s.Path); p != "" {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			src := string(b)
			defs := readWPConstants(src)
			for k, v := range map[string]string{"WP_HOME": newHome, "WP_SITEURL": newSite} {
				if _, ok := defs[k]; ok {
					if src, err = setWPConstant(src, k, phpString(v)); err != nil {
						return err
					}
					changed = true
				}
			}
			if changed {
				st, _ := os.Stat(p)
				if err := os.WriteFile(p, []byte(src), st.Mode().Perm()); err != nil {
					return err
				}
			}
		}
		if changed {
			next("done")
		} else {
			next("skipped")
		}

		t.StepStatus(step, "running")
		if _, err := a.wpEval(s, "flush", nil, false); err != nil {
			t.AddLog("Flushing caches: " + err.Error())
			next("failed")
		} else {
			next("done")
		}
		a.forgetWPURL(name)
		t.SetURL(newHome + "/")
		t.Set("The site now lives at "+newHome, 1)
		return nil
	}), nil
}

// ---- address check for the Overview tab ----

// wpURLCheck is the last home URL read from a WordPress site's database.
type wpURLCheck struct {
	at       time.Time
	base     string
	mismatch []envURL
}

const wpURLCheckEvery = 60 * time.Second

var wpLocalDBHost = regexp.MustCompile(`^(localhost|127\.0\.0\.1|::1|\[::1\])(:\d+)?$`)

// wpDBInfo reads the database name and table prefix of a local database from wp-config.php.
func wpDBInfo(dir string) (db, prefix string, ok bool) {
	p := wpConfigPath(dir)
	if p == "" {
		return "", "", false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", "", false
	}
	defs := readWPConstants(string(b))
	db, ok1 := phpLiteral(defs["DB_NAME"])
	host, ok2 := phpLiteral(defs["DB_HOST"])
	m := wpTablePrefixRe.FindStringSubmatch(string(b))
	if !ok1 || !ok2 || m == nil || !wpLocalDBHost.MatchString(strings.ToLower(host)) || !dbNameRe.MatchString(db) || !regexp.MustCompile(`^[A-Za-z0-9_]{0,32}$`).MatchString(m[1]) {
		return "", "", false
	}
	return db, m[1], true
}

// wpHomeMismatch compares home with the site's local address. Only scheme,
// host and port count: a WordPress in a subfolder keeps its path.
func wpHomeMismatch(home, base string) string {
	cur, err := url.Parse(strings.TrimSpace(home))
	if err != nil || cur.Host == "" {
		return ""
	}
	exp, _ := url.Parse(base)
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return defaultPort(u.Scheme)
	}
	if strings.EqualFold(cur.Scheme, exp.Scheme) && strings.EqualFold(cur.Hostname(), exp.Hostname()) && port(cur) == port(exp) {
		return ""
	}
	return base + urlPath(home)
}

// wpURLMismatchLocked returns the cached result for a site (a.mu held).
func (a *App) wpURLMismatchLocked(s Site, base string) []envURL {
	c, ok := a.wpURLs[s.Name]
	if !ok || c.base != base {
		return nil
	}
	return c.mismatch
}

func (a *App) forgetWPURL(name string) {
	a.mu.Lock()
	delete(a.wpURLs, name)
	a.mu.Unlock()
}

// refreshWPURLs re-reads home from the databases of WordPress sites whose
// cached value is stale, in the background. The next Apply shows the result.
func (a *App) refreshWPURLs(cfg *Config, sites []Site) {
	if !a.mysql.Running() {
		return
	}
	a.mu.Lock()
	if a.wpChecking {
		a.mu.Unlock()
		return
	}
	if a.wpURLs == nil {
		a.wpURLs = map[string]wpURLCheck{}
	}
	var todo []Site
	for _, s := range sites {
		if s.Framework != "wordpress" || s.Missing {
			continue
		}
		c, ok := a.wpURLs[s.Name]
		if !ok || c.base != siteBaseURL(cfg, s.Host) || time.Since(c.at) > wpURLCheckEvery {
			todo = append(todo, s)
		}
	}
	if len(todo) == 0 {
		a.mu.Unlock()
		return
	}
	a.wpChecking = true
	a.mu.Unlock()
	go func() {
		defer func() { a.mu.Lock(); a.wpChecking = false; a.mu.Unlock() }()
		for _, s := range todo {
			base := siteBaseURL(cfg, s.Host)
			res := wpURLCheck{at: time.Now(), base: base}
			if db, prefix, ok := wpDBInfo(s.Path); ok {
				out, err := a.mysqlExec(cfg, fmt.Sprintf("SELECT option_value FROM `%s`.`%soptions` WHERE option_name = 'home'", db, prefix))
				if home := strings.TrimSpace(out); err == nil && home != "" {
					if want := wpHomeMismatch(home, base); want != "" {
						res.mismatch = []envURL{{File: "database", Key: "home", Value: home, Want: want}}
					}
				}
			}
			a.mu.Lock()
			a.wpURLs[s.Name] = res
			a.mu.Unlock()
		}
	}()
}
