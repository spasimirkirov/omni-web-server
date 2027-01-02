package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Node.js per project. A project follows the Node.js of the PC unless a version
// is chosen for it here or in its .nvmrc / .node-version. Those versions live in
// bin/nodes and are used only by the project: its terminal, queue and scheduler.

const nodeDist = "https://nodejs.org/dist/"

var nodeMajorRe = regexp.MustCompile(`^[1-9]\d?$`)

// nodeLTS are the names a .nvmrc may use, as in "lts/hydrogen".
var nodeLTS = map[string]string{"gallium": "16", "hydrogen": "18", "iron": "20", "jod": "22", "krypton": "24", "lithium": "26"}

// wantedNode is the major version that a version file asks for, "" when it
// names none ("node", "lts/*") or there is no file.
func wantedNode(dir string) string {
	for _, f := range []string{".nvmrc", ".node-version"} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil || len(b) > 1024 {
			continue
		}
		v := strings.ToLower(strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(b)), "\n", 2)[0]))
		if name, ok := strings.CutPrefix(v, "lts/"); ok {
			return nodeLTS[name]
		}
		major, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), ".")
		if nodeMajorRe.MatchString(major) {
			return major
		}
		return ""
	}
	return ""
}

// projectNode is the newest installed version of a major, and its folder.
func (a *App) projectNode(major string) (version, dir string) {
	if major == "" {
		return "", ""
	}
	found, _ := filepath.Glob(a.path("bin", "nodes", "node-v"+major+".*", exeName("node")))
	for _, f := range found {
		if v := versionRe.FindString(filepath.Base(filepath.Dir(f))); v != "" && (version == "" || compareVersions(v, version) > 0) {
			version, dir = v, filepath.Dir(f)
		}
	}
	return version, dir
}

// firstOnPath returns env with a folder in front of PATH; "" changes nothing.
func firstOnPath(env []string, dir string) []string {
	if dir == "" {
		return env
	}
	out := make([]string, 0, len(env))
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok && strings.EqualFold(k, "PATH") {
			e = k + "=" + dir + string(os.PathListSeparator) + v
		}
		out = append(out, e)
	}
	return out
}

type nodeRelease struct {
	Version string   `json:"version"`
	Files   []string `json:"files"`
}

// newestNodes are the newest Windows builds, by major version.
func newestNodes(list []nodeRelease) map[string]string {
	out := map[string]string{}
	for _, r := range list {
		v := strings.TrimPrefix(r.Version, "v")
		major, _, _ := strings.Cut(v, ".")
		if strings.Contains(v, "-") || !nodeMajorRe.MatchString(major) || !contains(r.Files, "win-x64-zip") {
			continue
		}
		if out[major] == "" || compareVersions(v, out[major]) > 0 {
			out[major] = v
		}
	}
	return out
}

var nodeList struct {
	sync.Mutex
	at  time.Time
	all map[string]string
}

func nodeReleases() (map[string]string, error) {
	nodeList.Lock()
	defer nodeList.Unlock()
	if nodeList.all != nil && time.Since(nodeList.at) < time.Hour {
		return nodeList.all, nil
	}
	body, err := fetchText(nodeDist + "index.json")
	if err != nil {
		return nil, err
	}
	var list []nodeRelease
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		return nil, err
	}
	nodeList.all, nodeList.at = newestNodes(list), time.Now()
	return nodeList.all, nil
}

// nodeMajors are the versions to choose from, the newest first: the even ones,
// which get long-term support, and the newest when it is odd.
func nodeMajors(all map[string]string) []string {
	var n []int
	for m := range all {
		if i, _ := strconv.Atoi(m); i >= 14 {
			n = append(n, i)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(n)))
	out := []string{}
	for i, m := range n {
		if i == 0 || m%2 == 0 {
			out = append(out, strconv.Itoa(m))
		}
	}
	return out
}

// sumFor finds a file in a SHASUMS256.txt.
func sumFor(sums, file string) string {
	for _, l := range strings.Split(sums, "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[1] == file && len(f[0]) == 64 {
			return f[0]
		}
	}
	return ""
}

func (a *App) installProjectNode(t *Task, major string) error {
	if runtime.GOOS != "windows" {
		return errors.New("only on Windows; use a version manager such as nvm here")
	}
	t.Set("Looking up Node.js "+major, -1)
	all, err := nodeReleases()
	if err != nil {
		return err
	}
	v := all[major]
	if v == "" {
		return fmt.Errorf("there is no Node.js %s for Windows", major)
	}
	if have, _ := a.projectNode(major); have == v {
		t.Set("Node.js "+v+" is already installed", 1)
		return nil
	}
	name := "node-v" + v + "-win-x64"
	sums, err := fetchText(nodeDist + "v" + v + "/SHASUMS256.txt")
	if err != nil {
		return err
	}
	sha := sumFor(sums, name+".zip")
	if sha == "" {
		return errors.New("nodejs.org gives no SHA-256 for " + name)
	}
	if _, err := a.installZip(t, nodeDist+"v"+v+"/"+name+".zip", "", sha, "nodes", name, exeName("node")); err != nil {
		return err
	}
	t.Set("Node.js "+v+" is ready. Open a new terminal from the project to use it.", 1)
	return a.Apply(false) // the project list shows it, and its queue uses it
}
