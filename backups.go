package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Backups of single databases, as compressed SQL in backups/sql. One is made by
// hand, once a day ("auto") and before a restore replaces a database ("before").

const (
	backupStamp = "20060102-150405"
	keepAuto    = 7 // per database
	keepBefore  = 3
)

var backupNameRe = regexp.MustCompile(`^([^/\\:]+)_(\d{8}-\d{6})(?:_(auto|before))?(\.sql\.gz|\.pgsql\.gz)$`)

type backupFile struct {
	File     string `json:"file"`
	Database string `json:"database"`
	Server   string `json:"server"` // mysql | pgsql
	Kind     string `json:"kind"`   // "" (by hand) | auto | before
	Time     int64  `json:"time"`
	Size     int64  `json:"size"`
}

func (a *App) backupDir() string { return a.path("backups", "sql") }

func backupName(db, kind, suffix string, at time.Time) string {
	n := url.QueryEscape(db) + "_" + at.Format(backupStamp)
	if kind != "" {
		n += "_" + kind
	}
	return n + suffix
}

func parseBackupName(file string) (b backupFile, ok bool) {
	m := backupNameRe.FindStringSubmatch(file)
	if m == nil {
		return b, false
	}
	db, err := url.QueryUnescape(m[1])
	at, err2 := time.ParseInLocation(backupStamp, m[2], time.Local)
	if err != nil || err2 != nil {
		return b, false
	}
	server := dbMySQL
	if m[4] == ".pgsql.gz" {
		server = dbPostgres
	}
	return backupFile{File: file, Database: db, Server: server, Kind: m[3], Time: at.Unix()}, true
}

// listBackups returns the finished backups, the newest first.
func (a *App) listBackups() []backupFile {
	out := []backupFile{}
	entries, _ := os.ReadDir(a.backupDir())
	for _, e := range entries {
		b, ok := parseBackupName(e.Name())
		if st, err := e.Info(); ok && err == nil && st.Mode().IsRegular() {
			b.Size = st.Size()
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out
}

// findBackup accepts only a name from the list, never a path.
func (a *App) findBackup(file string) (backupFile, error) {
	for _, b := range a.listBackups() {
		if b.File == file {
			return b, nil
		}
	}
	return backupFile{}, apiError{404, "no such backup"}
}

// oldBackups are the files of one kind beyond the newest keep of each database.
func oldBackups(list []backupFile, kind string, keep int) (out []string) {
	n := map[string]int{}
	for _, b := range list { // newest first
		if b.Kind != kind {
			continue
		}
		k := b.Server + "/" + b.Database
		if n[k]++; n[k] > keep {
			out = append(out, b.File)
		}
	}
	return out
}

// tailWriter remembers the end of what goes through it.
type tailWriter struct{ tail []byte }

func (w *tailWriter) Write(p []byte) (int, error) {
	w.tail = append(w.tail, p...)
	if len(w.tail) > 512 {
		w.tail = append([]byte(nil), w.tail[len(w.tail)-512:]...)
	}
	return len(p), nil
}

var errCutOff = errors.New("the backup is incomplete")

func (w *tailWriter) complete(lastWords string) error {
	if !bytes.Contains(w.tail, []byte(lastWords)) {
		return errCutOff
	}
	return nil
}

// dumpDatabase writes one database; the file has its name only once it is complete.
// The caller holds backupMu.
func (a *App) dumpDatabase(s dbServer, db, kind string) (string, error) {
	if err := os.MkdirAll(a.backupDir(), 0o755); err != nil {
		return "", err
	}
	if free := freeBytes(a.root); free > 0 && free < 1<<30 {
		return "", errors.New("less than 1 GB is free on the disk")
	}
	name := backupName(db, kind, s.suffix, time.Now())
	dest := filepath.Join(a.backupDir(), name)
	if exists(dest) {
		return "", errors.New("there is a backup from this second already")
	}
	cmd, done, err := s.dump(db)
	if err != nil {
		return "", err
	}
	defer done()
	f, err := os.Create(dest + ".part")
	if err != nil {
		return "", err
	}
	defer os.Remove(dest + ".part")
	gz := gzip.NewWriter(f)
	end := &tailWriter{}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.MultiWriter(gz, end), &stderr
	err = cmd.Run()
	if err != nil {
		err = fmt.Errorf("%v: %s", err, tailString(strings.TrimSpace(stderr.String()), 500))
	} else {
		err = end.complete(s.complete)
	}
	err = errors.Join(err, gz.Close(), f.Sync(), f.Close())
	if err != nil {
		return "", err
	}
	return name, renameRetry(dest+".part", dest)
}

// checkBackup reads the whole file: a damaged one must not replace anything.
func checkBackup(path, lastWords string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	end := &tailWriter{}
	if _, err := io.Copy(end, gz); err != nil {
		return err
	}
	return end.complete(lastWords)
}

// loadBackup replaces the database with the one in the file.
func (a *App) loadBackup(s dbServer, b backupFile) error {
	f, err := os.Open(filepath.Join(a.backupDir(), b.File))
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	return s.load(b.Database, gz)
}

func quoteDB(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }

// dbRef is one database on one of the servers.
type dbRef struct {
	server dbServer
	name   string
}

// allDatabases lists the databases of every server that runs.
func (a *App) allDatabases() (out []dbRef, err error) {
	for _, s := range a.dbServers() {
		if s.ready() != nil {
			continue
		}
		dbs, e := s.list()
		if e != nil {
			err = errors.Join(err, fmt.Errorf("%s: %v", s.title, e))
		}
		for _, n := range dbs {
			out = append(out, dbRef{s, n})
		}
	}
	return out, err
}

// startBackup backs up one database, or all of them when db is "".
func (a *App) startBackup(server, db string) (*Task, error) {
	title := "Back up all databases"
	var refs []dbRef
	if db == "" {
		var err error
		if refs, err = a.allDatabases(); err != nil {
			return nil, err
		}
		if len(refs) == 0 {
			return nil, badRequest("there are no databases, or their servers are not running")
		}
	} else {
		s, err := a.dbServer(server)
		if err == nil {
			err = s.ready()
		}
		if err != nil {
			return nil, err
		}
		dbs, err := s.list()
		if err != nil {
			return nil, err
		}
		// The name becomes a file name, so it is the server's and not the request's.
		i := slices.Index(dbs, db)
		if i < 0 {
			return nil, apiError{404, "no such database"}
		}
		refs = []dbRef{{s, dbs[i]}}
		title = "Back up " + dbs[i]
	}
	if a.tasks.Busy(title) {
		return nil, badRequest("%s is already running", title)
	}
	return a.tasks.Run(title, func(t *Task) error { return a.backupAll(t, refs, "") }), nil
}

func (a *App) backupAll(t *Task, refs []dbRef, kind string) error {
	a.backupMu.Lock()
	defer a.backupMu.Unlock()
	var names []string
	for _, r := range refs {
		names = append(names, r.name+" ("+r.server.title+")")
	}
	t.SetSteps(names)
	var failed []string
	for i, r := range refs {
		t.StepStatus(i, "running")
		name, err := a.dumpDatabase(r.server, r.name, kind)
		if err != nil {
			t.StepStatus(i, "failed")
			failed = append(failed, names[i]+": "+err.Error())
			continue
		}
		t.AddLog(name)
		t.StepStatus(i, "done")
	}
	a.removeOldBackups()
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	t.Set("Saved in "+a.backupDir(), 1)
	return nil
}

func (a *App) removeOldBackups() {
	list := a.listBackups()
	for _, f := range append(oldBackups(list, "auto", keepAuto), oldBackups(list, "before", keepBefore)...) {
		if err := os.Remove(filepath.Join(a.backupDir(), f)); err != nil {
			a.log.Printf("removing an old backup: %v", err)
		}
	}
}

// startRestore replaces a database with a backup. What was there is backed up
// first and comes back when the restore fails.
func (a *App) startRestore(file string) (*Task, error) {
	b, err := a.findBackup(file)
	if err != nil {
		return nil, err
	}
	s, err := a.dbServer(b.Server)
	if err == nil {
		err = s.ready()
	}
	if err != nil {
		return nil, err
	}
	title := "Restore " + b.Database
	if s.system[strings.ToLower(b.Database)] {
		return nil, badRequest("system databases cannot be restored")
	}
	if a.tasks.Busy(title) {
		return nil, badRequest("%s is already running", title)
	}
	return a.tasks.Run(title, func(t *Task) error {
		a.backupMu.Lock()
		defer a.backupMu.Unlock()
		t.SetSteps([]string{"Check the backup", "Back up what is there now", "Restore"})
		t.StepStatus(0, "running")
		if err := checkBackup(filepath.Join(a.backupDir(), b.File), s.complete); err != nil {
			return fmt.Errorf("nothing was changed: %v", err)
		}
		t.StepStatus(0, "done")
		dbs, err := s.list()
		if err != nil {
			return fmt.Errorf("nothing was changed: %v", err)
		}
		before := ""
		if contains(dbs, b.Database) {
			t.StepStatus(1, "running")
			if before, err = a.dumpDatabase(s, b.Database, "before"); err != nil {
				return fmt.Errorf("nothing was changed: the backup of the current database failed: %v", err)
			}
			t.StepStatus(1, "done")
		} else {
			t.StepStatus(1, "skipped")
		}
		t.StepStatus(2, "running")
		if err := a.loadBackup(s, b); err != nil {
			if before == "" {
				return err
			}
			old, _ := parseBackupName(before)
			if back := a.loadBackup(s, old); back != nil {
				return fmt.Errorf("the restore failed (%v) and so did going back (%v); the database as it was is in %s", err, back, filepath.Join(a.backupDir(), before))
			}
			return fmt.Errorf("the restore failed, so the database is as it was before: %v", err)
		}
		t.StepStatus(2, "done")
		a.removeOldBackups()
		t.Set(b.Database+" is restored", 1)
		return nil
	}), nil
}

func (a *App) deleteBackup(file string) error {
	b, err := a.findBackup(file)
	if err != nil {
		return err
	}
	a.backupMu.Lock()
	defer a.backupMu.Unlock()
	return os.Remove(filepath.Join(a.backupDir(), b.File))
}

// dueBackups are the databases without an automatic backup in the last day.
func dueBackups(refs []dbRef, list []backupFile, now time.Time) (out []dbRef) {
	last := map[string]int64{}
	for _, b := range list {
		if k := b.Server + "/" + b.Database; b.Kind == "auto" && b.Time > last[k] {
			last[k] = b.Time
		}
	}
	for _, r := range refs {
		if now.Unix()-last[r.server.id+"/"+r.name] >= 24*60*60 {
			out = append(out, r)
		}
	}
	return out
}

// backupLoop makes the daily backups, also when the PC is off at night.
func (a *App) backupLoop() {
	wait := 5 * time.Minute
	for {
		select {
		case <-a.quit:
			return
		case <-time.After(wait):
		}
		wait = 30 * time.Minute
		if a.config().SkipDailyBackup || a.tasks.Running() != "" {
			continue
		}
		refs, err := a.allDatabases()
		if err != nil { // the other server still gets its backup
			a.log.Printf("daily backup: %v", err)
		}
		if due := dueBackups(refs, a.listBackups(), time.Now()); len(due) > 0 {
			if t := a.tasks.Run("Daily backup", func(t *Task) error { return a.backupAll(t, due, "auto") }).wait(); t.Status == "error" {
				wait = 6 * time.Hour // do not show the same failure every half an hour
			}
		}
	}
}
