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

var backupNameRe = regexp.MustCompile(`^([^/\\:]+)_(\d{8}-\d{6})(?:_(auto|before))?\.sql\.gz$`)

type backupFile struct {
	File     string `json:"file"`
	Database string `json:"database"`
	Kind     string `json:"kind"` // "" (by hand) | auto | before
	Time     int64  `json:"time"`
	Size     int64  `json:"size"`
}

func (a *App) backupDir() string { return a.path("backups", "sql") }

func backupName(db, kind string, at time.Time) string {
	n := url.QueryEscape(db) + "_" + at.Format(backupStamp)
	if kind != "" {
		n += "_" + kind
	}
	return n + ".sql.gz"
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
	return backupFile{File: file, Database: db, Kind: m[3], Time: at.Unix()}, true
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
		if n[b.Database]++; n[b.Database] > keep {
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

func (w *tailWriter) complete() error {
	if !bytes.Contains(w.tail, []byte("-- Dump completed")) {
		return errCutOff
	}
	return nil
}

// dumpDatabase writes one database; the file has its name only once it is complete.
// The caller holds backupMu.
func (a *App) dumpDatabase(db, kind string) (string, error) {
	cfg := a.config()
	tool := a.mysqlTool(cfg, "mysqldump", "mariadb-dump")
	if tool == "" {
		return "", errors.New("mysqldump not found")
	}
	if err := os.MkdirAll(a.backupDir(), 0o755); err != nil {
		return "", err
	}
	if free := freeBytes(a.root); free > 0 && free < 1<<30 {
		return "", errors.New("less than 1 GB is free on the disk")
	}
	name := backupName(db, kind, time.Now())
	dest := filepath.Join(a.backupDir(), name)
	if exists(dest) {
		return "", errors.New("there is a backup from this second already")
	}
	f, err := os.Create(dest + ".part")
	if err != nil {
		return "", err
	}
	defer os.Remove(dest + ".part")
	gz := gzip.NewWriter(f)
	end := &tailWriter{}
	args := append(a.mysqlClientArgs(cfg), "--single-transaction", "--routines", "--triggers", "--events", "--hex-blob",
		"--default-character-set=utf8mb4")
	if a.mysqlFlavor(cfg) == "mysql" {
		args = append(args, "--set-gtid-purged=OFF")
	}
	cmd := hiddenCommand(tool, append(args, "--databases", db)...)
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.MultiWriter(gz, end), &stderr
	err = cmd.Run()
	if err != nil {
		err = fmt.Errorf("%v: %s", err, tailString(strings.TrimSpace(stderr.String()), 500))
	} else {
		err = end.complete()
	}
	err = errors.Join(err, gz.Close(), f.Sync(), f.Close())
	if err != nil {
		return "", err
	}
	return name, renameRetry(dest+".part", dest)
}

// checkBackup reads the whole file: a damaged one must not replace anything.
func checkBackup(path string) error {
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
	return end.complete()
}

// loadBackup replaces the database with the one in the file.
func (a *App) loadBackup(b backupFile) error {
	cfg := a.config()
	client := a.mysqlTool(cfg, "mysql", "mariadb")
	if client == "" {
		return errors.New("mysql client not found")
	}
	f, err := os.Open(filepath.Join(a.backupDir(), b.File))
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	if _, err := a.mysqlExec(cfg, "DROP DATABASE IF EXISTS "+quoteDB(b.Database)); err != nil {
		return err
	}
	return importSQL(client, a.mysqlClientArgs(cfg), gz, a.mysqlFlavor(cfg) != "mariadb")
}

func quoteDB(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }

func (a *App) needMySQL() error {
	if !a.mysql.Running() || a.mysqlHold.Load() {
		return badRequest("MySQL is not running")
	}
	return nil
}

// startBackup backs up one database, or all of them when db is "".
func (a *App) startBackup(db string) (*Task, error) {
	if err := a.needMySQL(); err != nil {
		return nil, err
	}
	dbs, err := a.listDatabases(a.config())
	if err != nil {
		return nil, err
	}
	title := "Back up all databases"
	if db != "" {
		// The name becomes a file name, so it is the server's and not the request's.
		i := slices.Index(dbs, db)
		if i < 0 {
			return nil, apiError{404, "no such database"}
		}
		dbs = dbs[i : i+1]
		title = "Back up " + dbs[0]
	}
	if len(dbs) == 0 {
		return nil, badRequest("there are no databases")
	}
	if a.tasks.Busy(title) {
		return nil, badRequest("%s is already running", title)
	}
	return a.tasks.Run(title, func(t *Task) error { return a.backupAll(t, dbs, "") }), nil
}

func (a *App) backupAll(t *Task, dbs []string, kind string) error {
	a.backupMu.Lock()
	defer a.backupMu.Unlock()
	t.SetSteps(dbs)
	var failed []string
	for i, db := range dbs {
		t.StepStatus(i, "running")
		name, err := a.dumpDatabase(db, kind)
		if err != nil {
			t.StepStatus(i, "failed")
			failed = append(failed, db+": "+err.Error())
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
	if err := a.needMySQL(); err != nil {
		return nil, err
	}
	b, err := a.findBackup(file)
	if err != nil {
		return nil, err
	}
	title := "Restore " + b.Database
	if systemDatabases[strings.ToLower(b.Database)] {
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
		if err := checkBackup(filepath.Join(a.backupDir(), b.File)); err != nil {
			return fmt.Errorf("nothing was changed: %v", err)
		}
		t.StepStatus(0, "done")
		dbs, err := a.listDatabases(a.config())
		if err != nil {
			return fmt.Errorf("nothing was changed: %v", err)
		}
		before := ""
		if contains(dbs, b.Database) {
			t.StepStatus(1, "running")
			if before, err = a.dumpDatabase(b.Database, "before"); err != nil {
				return fmt.Errorf("nothing was changed: the backup of the current database failed: %v", err)
			}
			t.StepStatus(1, "done")
		} else {
			t.StepStatus(1, "skipped")
		}
		t.StepStatus(2, "running")
		if err := a.loadBackup(b); err != nil {
			if before == "" {
				return err
			}
			old, _ := parseBackupName(before)
			if back := a.loadBackup(old); back != nil {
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
func dueBackups(dbs []string, list []backupFile, now time.Time) (out []string) {
	last := map[string]int64{}
	for _, b := range list {
		if b.Kind == "auto" && b.Time > last[b.Database] {
			last[b.Database] = b.Time
		}
	}
	for _, db := range dbs {
		if now.Unix()-last[db] >= 24*60*60 {
			out = append(out, db)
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
		if a.config().SkipDailyBackup || a.needMySQL() != nil || a.tasks.Running() != "" {
			continue
		}
		dbs, err := a.listDatabases(a.config())
		if err != nil {
			a.log.Printf("daily backup: %v", err)
			continue
		}
		if due := dueBackups(dbs, a.listBackups(), time.Now()); len(due) > 0 {
			if t := a.tasks.Run("Daily backup", func(t *Task) error { return a.backupAll(t, due, "auto") }).wait(); t.Status == "error" {
				wait = 6 * time.Hour // do not show the same failure every half an hour
			}
		}
	}
}
