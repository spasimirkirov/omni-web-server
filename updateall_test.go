package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestPendingUpdates(t *testing.T) {
	got := pendingUpdates(StateView{
		Services: []ServiceView{
			{Name: "apache", Title: "Apache", Installed: true, Update: "2.4.72"},
			{Name: "mysql", Title: "MySQL", Installed: true, Update: "8.4.14"},
			{Name: "redis", Title: "Redis", Installed: true},
		},
		PHP: []PHPView{{Minor: "8.4", Update: "8.4.30"}, {Minor: "8.3"}},
	})
	want := []pendingUpdate{
		{"Apache", "2.4.72", "serviceupdate", "apache"},
		{"MySQL", "8.4.14", "mysqlupdate", ""},
		{"PHP 8.4", "8.4.30", "php", "8.4"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

// One at a time, and a failed update does not hold back the rest.
func TestUpdateAll(t *testing.T) {
	m := NewTaskManager()
	left := []pendingUpdate{
		{"Apache", "2", "serviceupdate", "apache"},
		{"Mailpit", "2", "serviceupdate", "mailpit"},
		{"Redis", "2", "serviceupdate", "redis"},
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
		return updateAll(task, func() []pendingUpdate { return left }, start)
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
