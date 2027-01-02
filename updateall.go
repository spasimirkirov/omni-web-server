package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// "Update all": every update on the Overview tab, one at a time. Each one runs
// as its own task, so it keeps its steps, its log and its way back.

type pendingUpdate struct {
	title, to          string
	component, version string // for startInstall
}

func (u pendingUpdate) same(v pendingUpdate) bool {
	return u.component == v.component && u.version == v.version
}

// pendingUpdates are the updates that the Overview tab offers.
func pendingUpdates(st StateView) (out []pendingUpdate) {
	for _, s := range st.Services {
		if s.Update == "" || !s.Installed {
			continue
		}
		u := pendingUpdate{title: s.Title, to: s.Update, component: "serviceupdate", version: s.Name}
		if s.Name == "mysql" {
			u.component, u.version = "mysqlupdate", ""
		}
		out = append(out, u)
	}
	for _, p := range st.PHP {
		if p.Update != "" {
			out = append(out, pendingUpdate{title: "PHP " + p.Minor, to: p.Update, component: "php", version: p.Minor})
		}
	}
	return out
}

// updateAll goes on after a failed update: the others do not depend on it.
func updateAll(t *Task, pending func() []pendingUpdate, start func(component, version, url string) (*Task, error)) error {
	all := pending()
	if len(all) == 0 {
		return errors.New("there are no updates")
	}
	var names []string
	for _, u := range all {
		names = append(names, u.title+" "+u.to)
	}
	t.SetSteps(names)
	done := 0
	var failed []string
	for i, u := range all {
		// Its own button may have been used in the meantime.
		still := false
		for _, v := range pending() {
			still = still || u.same(v)
		}
		if !still {
			t.StepStatus(i, "skipped")
			continue
		}
		t.StepStatus(i, "running")
		msg := ""
		if job, err := start(u.component, u.version, ""); err != nil {
			msg = err.Error()
		} else if v := job.wait(); v.Status == "error" {
			msg = v.Error
		}
		if msg != "" {
			t.StepStatus(i, "failed")
			t.AddLog(names[i] + ": " + msg)
			failed = append(failed, u.title+": "+msg)
			continue
		}
		t.StepStatus(i, "done")
		t.AddLog(names[i] + ": updated")
		done++
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d of %d updates failed. %s", len(failed), len(all), strings.Join(failed, "; "))
	}
	t.Set(fmt.Sprintf("Updates installed: %d", done), 1)
	return nil
}

// wait returns the task once it has ended.
func (t *Task) wait() TaskView {
	for {
		if v := t.View(); v.Status != "running" {
			return v
		}
		time.Sleep(200 * time.Millisecond)
	}
}
