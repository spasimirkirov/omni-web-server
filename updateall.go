package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// UpdateItem is one line of the Updates tab. "Update all" installs them one at a
// time, each as its own task, so it keeps its steps, its log and its way back.
type UpdateItem struct {
	Group     string `json:"group"` // app | server | tool
	Title     string `json:"title"`
	From      string `json:"from"`
	To        string `json:"to"`
	Component string `json:"component"` // for startInstall; "" for Omni Web Server itself
	Version   string `json:"version"`   // the same
}

func (u UpdateItem) same(v UpdateItem) bool {
	return u.Component == v.Component && u.Version == v.Version
}

// updateItems are the known updates of Omni Web Server, of its parts and of the
// programs on the Tools tab.
func updateItems(st StateView, tools []UpdateItem) []UpdateItem {
	out := []UpdateItem{}
	if st.Update.Available {
		out = append(out, UpdateItem{Group: "app", Title: "Omni Web Server", From: st.Version, To: st.Update.Version})
	}
	for _, s := range st.Services {
		if s.Update == "" || !s.Installed {
			continue
		}
		u := UpdateItem{"server", s.Title, s.Version, s.Update, "serviceupdate", s.Name}
		if s.Name == "mysql" {
			u.Component, u.Version = "mysqlupdate", ""
		}
		out = append(out, u)
	}
	for _, p := range st.PHP {
		if p.Update != "" {
			out = append(out, UpdateItem{"server", "PHP " + p.Minor, p.Version, p.Update, "php", p.Minor})
		}
	}
	cur, latest := st.Tools.Composer, st.Tools.ComposerLatest
	if wingetVersionRe.MatchString(cur) && latest != "" && compareVersions(latest, cur) > 0 {
		out = append(out, UpdateItem{"server", "Composer", cur, latest, "composer", ""})
	}
	return append(out, tools...)
}

// toolUpdates are the newer versions that winget knew at the last check. It
// asks nothing itself: the state is read every few seconds.
func toolUpdates() (out []UpdateItem) {
	pkgs := wingetVersions.known()
	for _, t := range devTools {
		if p, ok := pkgs[t.Winget]; ok && p.Available != "" && p.Available != p.Version && detectTool(t.detect) != "" {
			out = append(out, UpdateItem{"tool", t.Name, p.Version, p.Available, "toolupdate", t.ID})
		}
	}
	return out
}

// installable leaves out Omni Web Server: its installer closes this program.
func installable(items []UpdateItem) (out []UpdateItem) {
	for _, u := range items {
		if u.Component != "" {
			out = append(out, u)
		}
	}
	return out
}

// updateAll goes on after a failed update: the others do not depend on it.
func updateAll(t *Task, pending func() []UpdateItem, start func(component, version, url string) (*Task, error)) error {
	all := pending()
	if len(all) == 0 {
		return errors.New("there are no updates")
	}
	var names []string
	for _, u := range all {
		names = append(names, u.Title+" "+u.To)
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
		if job, err := start(u.Component, u.Version, ""); err != nil {
			msg = err.Error()
		} else if v := job.wait(); v.Status == "error" {
			msg = v.Error
		}
		if msg != "" {
			t.StepStatus(i, "failed")
			t.AddLog(names[i] + ": " + msg)
			failed = append(failed, u.Title+": "+msg)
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
