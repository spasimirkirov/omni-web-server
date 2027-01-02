package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Update check: once a day Omni Web Server asks GitHub for the newest release
// and, when it is newer than this build, shows a banner in the dashboard and an
// entry in the tray menu. "Update now" downloads the Setup.exe of that release,
// compares its checksum with the one GitHub gives and runs it with /UPDATE: it
// stops this server, replaces the programs and starts everything again.

const releasesPage = "https://github.com/spasimirkirov/omni-web-server/releases"

// Variables only so that scripts/test-installer.ps1 can build a copy that finds
// a newer version on the test machine (go build -ldflags -X).
var (
	releasesAPI  = "https://api.github.com/repos/spasimirkirov/omni-web-server/releases?per_page=20"
	releaseFiles = "https://github.com/spasimirkirov/omni-web-server/releases/download/"
	updateFrom   = appVersion
)

type UpdateView struct {
	Enabled    bool   `json:"enabled"`
	Available  bool   `json:"available"`
	Version    string `json:"version,omitempty"`
	URL        string `json:"url,omitempty"`
	CanInstall bool   `json:"can_install"` // "Update now" works; otherwise only the link
	Notes      string `json:"notes,omitempty"`
	Checked    string `json:"checked,omitempty"`
	Error      string `json:"error,omitempty"`

	setup ghAsset
}

type ghAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"` // "sha256:<hex>", computed by GitHub
}

type ghRelease struct {
	Tag        string    `json:"tag_name"`
	URL        string    `json:"html_url"`
	Body       string    `json:"body"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Assets     []ghAsset `json:"assets"`
}

// parseVersion turns "v1.2.3" or "1.2.3-beta" into [1 2 3]; ok is false for
// anything else.
func parseVersion(s string) (v [3]int, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func versionNewer(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// newestRelease picks the highest version among published releases. While the
// project is in development every release is a pre-release, so those count.
func newestRelease(rels []ghRelease) (ghRelease, [3]int, bool) {
	var best ghRelease
	var bestV [3]int
	found := false
	for _, r := range rels {
		v, ok := parseVersion(r.Tag)
		if r.Draft || !ok {
			continue
		}
		if !found || versionNewer(v, bestV) {
			best, bestV, found = r, v, true
		}
	}
	return best, bestV, found
}

func (a *App) updateView() UpdateView {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := a.upd
	v.Enabled = !a.cfg.SkipUpdateCheck
	return v
}

// checkUpdate asks GitHub for the newest release and records the result.
func (a *App) checkUpdate() UpdateView {
	v := UpdateView{Checked: time.Now().Format(time.RFC3339)}
	if err := a.fetchUpdate(&v); err != nil {
		v.Error = err.Error()
	}
	a.mu.Lock()
	notify := v.Available && a.updNotified != v.Version
	if notify {
		a.updNotified = v.Version
	}
	a.upd = v
	a.mu.Unlock()
	if notify {
		a.trayBalloon("Omni Web Server "+v.Version+" is available", "Open Omni Web Server and choose Update now.", false)
	}
	return a.updateView()
}

func (a *App) fetchUpdate(v *UpdateView) error {
	resp, err := httpGet(releasesAPI, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var rels []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rels); err != nil {
		return fmt.Errorf("reading the release list: %v", err)
	}
	cur, ok := parseVersion(updateFrom)
	r, latest, found := newestRelease(rels)
	if !ok || !found || !versionNewer(latest, cur) {
		return nil
	}
	v.Available = true
	v.Version = strings.TrimPrefix(r.Tag, "v")
	v.URL = r.URL
	if v.URL == "" {
		v.URL = releasesPage
	}
	v.setup = setupAsset(r)
	v.CanInstall = v.setup.URL != "" && a.installedBySetup()
	v.Notes = r.Body
	if len(v.Notes) > 1500 {
		v.Notes = v.Notes[:1500] + "…"
	}
	return nil
}

// checkEverything looks for newer versions of all that the Updates tab lists.
func (a *App) checkEverything() UpdateView {
	var wg sync.WaitGroup
	if runtime.GOOS == "windows" {
		wg.Go(func() { _, _ = phpCatalog() })
		wg.Go(a.refreshLatest)
		wg.Go(checkTools)
	}
	v := a.checkUpdate()
	wg.Wait()
	return v
}

// updateLoop checks shortly after start and then once a day.
func (a *App) updateLoop() {
	wait := 15 * time.Second
	for {
		select {
		case <-a.quit:
			return
		case <-time.After(wait):
		}
		wait = 24 * time.Hour
		if !a.config().SkipUpdateCheck {
			a.checkEverything() // nothing is ever installed here
		}
	}
}

// setupAsset is the installer of a release. Only a file of this project with a
// checksum counts; an empty one means that the user has to download it.
func setupAsset(r ghRelease) ghAsset {
	want := "OmniWebServer-" + strings.TrimPrefix(r.Tag, "v") + "-Setup.exe"
	for _, f := range r.Assets {
		if f.Name == want && f.URL == releaseFiles+r.Tag+"/"+want && len(strings.TrimPrefix(f.Digest, "sha256:")) == 64 {
			return f
		}
	}
	return ghAsset{}
}

// installedBySetup: not the portable zip or a build from source, which have
// nothing the installer could update.
func (a *App) installedBySetup() bool {
	exe, err := os.Executable()
	return err == nil && runtime.GOOS == "windows" && !devCopy &&
		strings.EqualFold(filepath.Dir(exe), filepath.Clean(a.root)) && exists(a.path("uninstall.exe"))
}

const selfUpdateTitle = "Update to version "

// startUpdate installs the release found by the last check.
func (a *App) startUpdate() (*Task, error) {
	v := a.updateView()
	if !v.Available || !v.CanInstall {
		return nil, badRequest("there is no update that can be installed from here")
	}
	title := selfUpdateTitle + v.Version
	// The installer ends this program, which would cut off the other work,
	// such as the copy of the databases.
	if other := a.tasks.Running(); other == title {
		return nil, badRequest("%s is already running", title)
	} else if other != "" {
		return nil, badRequest("wait until this is finished, then update: %s", other)
	}
	return a.tasks.Run(title, func(t *Task) error {
		sum := strings.TrimPrefix(v.setup.Digest, "sha256:")
		file, err := a.download(t, v.setup.URL, "", sum)
		if err != nil {
			return err
		}
		t.Set("Waiting for your permission in the Windows prompt", -1)
		a.log.Printf("updating from %s to %s", appVersion, v.Version)
		if err := a.runSetup(file, sum); err != nil {
			return err
		}
		t.Set("Installing. Omni Web Server closes and opens again by itself.", -1)
		select {
		case <-a.quitting: // by the installer
			return nil
		case <-time.After(3 * time.Minute):
			return errors.New("the installer did not finish; download it and run it yourself: " + v.URL)
		}
	}), nil
}

// removeOldSetups deletes the installers of earlier updates.
func (a *App) removeOldSetups() {
	old, _ := filepath.Glob(a.path("tmp", "downloads", "OmniWebServer-*-Setup.exe"))
	for _, f := range old {
		_ = os.Remove(f)
	}
}
