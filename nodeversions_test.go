package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWantedNode(t *testing.T) {
	for text, want := range map[string]string{
		"v18.20.1\n": "18", "22": "22", "20.x": "20", "lts/hydrogen": "18", "lts/Iron\r\n": "20",
		"lts/*": "", "node": "", "": "", "../../x": "", "180": "", "24\nnonsense": "24",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".nvmrc"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := wantedNode(dir); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if got := wantedNode(t.TempDir()); got != "" {
		t.Errorf("no file: %q", got)
	}
}

func TestProjectNode(t *testing.T) {
	a := &App{root: t.TempDir()}
	for _, v := range []string{"2.5.0", "22.9.0", "22.24.0", "20.1.0"} {
		dir := a.path("bin", "nodes", "node-v"+v+"-win-x64")
		_ = os.MkdirAll(dir, 0o755)
		if err := os.WriteFile(filepath.Join(dir, exeName("node")), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if v, dir := a.projectNode("22"); v != "22.24.0" || !strings.HasSuffix(dir, "node-v22.24.0-win-x64") {
		t.Errorf("got %s in %s", v, dir)
	}
	if v, _ := a.projectNode("18"); v != "" {
		t.Errorf("18 is not installed: %s", v)
	}
	sep := string(os.PathListSeparator)
	if got := firstOnPath([]string{"A=1", "Path=x"}, "n"); !reflect.DeepEqual(got, []string{"A=1", "Path=n" + sep + "x"}) {
		t.Errorf("PATH: %v", got)
	}
}

func TestNodeReleases(t *testing.T) {
	zip := []string{"win-x64-zip"}
	all := newestNodes([]nodeRelease{{"v27.0.0-alpha.0", zip}, {"v25.9.0", zip}, {"v24.9.0", zip}, {"v24.24.0", zip}, {"v23.1.0", zip}, {"v22.1.0", nil}, {"v4.0.0", zip}})
	if !reflect.DeepEqual(all, map[string]string{"25": "25.9.0", "24": "24.24.0", "23": "23.1.0", "4": "4.0.0"}) {
		t.Errorf("newest: %v", all)
	}
	if got := nodeMajors(all); !reflect.DeepEqual(got, []string{"25", "24"}) {
		t.Errorf("majors: %v", got)
	}
	sum := strings.Repeat("a", 64)
	if got := sumFor(strings.Repeat("b", 64)+"  win-x64/node.exe\n"+sum+"  n.zip\n", "n.zip"); got != sum {
		t.Errorf("sum %q", got)
	}
}
