package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestUpdateItems(t *testing.T) {
	tool := UpdateItem{"tool", "Git for Windows", "2.55", "2.56", "toolupdate", "git"}
	st := StateView{
		Version: "1.0.0",
		Update:  UpdateView{Available: true, Version: "1.1.0"},
		Services: []ServiceView{
			{Name: "apache", Title: "Apache", Installed: true, Version: "2.4.71", Update: "2.4.72"},
			{Name: "mysql", Title: "MySQL", Installed: true, Version: "8.4.13", Update: "8.4.14"},
			{Name: "redis", Title: "Redis", Installed: true},
		},
		PHP:   []PHPView{{Minor: "8.4", Version: "8.4.29", Update: "8.4.30"}, {Minor: "8.3"}},
		Tools: DevToolsView{Composer: "2.9.9", ComposerLatest: "2.10.0"},
	}
	want := []UpdateItem{
		{"app", "Omni Web Server", "1.0.0", "1.1.0", "", ""},
		{"server", "Apache", "2.4.71", "2.4.72", "serviceupdate", "apache"},
		{"server", "MySQL", "8.4.13", "8.4.14", "mysqlupdate", ""},
		{"server", "PHP 8.4", "8.4.29", "8.4.30", "php", "8.4"},
		{"server", "Composer", "2.9.9", "2.10.0", "composer", ""},
		tool,
	}
	got := updateItems(st, []UpdateItem{tool})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if !reflect.DeepEqual(installable(got), want[1:]) {
		t.Fatal("Update all must leave out only Omni Web Server itself")
	}
	// Composer without a known version, or already the latest, is no update.
	for _, v := range []string{"", "installed", "2.10.0", "2.11.0"} {
		if n := len(updateItems(StateView{Tools: DevToolsView{Composer: v, ComposerLatest: "2.10.0"}}, nil)); n != 0 {
			t.Errorf("Composer %q counts as an update", v)
		}
	}
}

// One at a time, and a failed update does not hold back the rest.
func TestUpdateAll(t *testing.T) {
	m := NewTaskManager()
	left := []UpdateItem{
		{"server", "Apache", "1", "2", "serviceupdate", "apache"},
		{"server", "Mailpit", "1", "2", "serviceupdate", "mailpit"},
		{"server", "Redis", "1", "2", "serviceupdate", "redis"},
	}
	var ran []string
	start := func(_, version, _ string) (*Task, error) {
		if m.Busy("child") {
			t.Error("two updates at the same time")
		}
		ran = append(ran, version)
		return m.Run("child", func(*Task) error {
			if version == "apache" {
				left = left[:2] // Redis was updated with its own button
				return errors.New("no network")
			}
			return nil
		}), nil
	}
	v := m.Run("Update all", func(task *Task) error {
		return updateAll(task, func() []UpdateItem { return left }, start)
	}).wait()
	if !reflect.DeepEqual(ran, []string{"apache", "mailpit"}) {
		t.Fatalf("ran %v", ran)
	}
	var steps []string
	for _, s := range v.Steps {
		steps = append(steps, s.Status)
	}
	if strings.Join(steps, " ") != "failed done skipped" || v.Status != "error" || !strings.Contains(v.Error, "Apache: no network") {
		t.Fatalf("%v %s %q", steps, v.Status, v.Error)
	}
}
