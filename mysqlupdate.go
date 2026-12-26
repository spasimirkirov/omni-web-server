package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Updating MySQL or MariaDB within its series (8.4.6 -> 8.4.13). The new
// server upgrades the data folder in place, so the folder is copied first.
// When the new server does not start, the copy and the old server come back.

// failMySQLUpdate makes the check of the new server fail, for the test of the
// way back (scripts/test-components.ps1). Development copies only.
var failMySQLUpdate = devCopy && os.Getenv("OMNI_TEST_FAIL_MYSQL") != ""

// refreshMySQLLatest looks up the newest release of the installed series.
func (a *App) refreshMySQLLatest() {
	cfg := a.config()
	if !a.mysqlUpdatable(cfg) {
		return
	}
	latest := ""
	if a.mysqlFlavor(cfg) == "mariadb" {
		_, _, latest, _ = mariadbLatest(minorOf(a.mysqlVersion(cfg)))
	} else if strings.HasPrefix(a.mysqlVersion(cfg), "8.4.") {
		latest = latestMySQLVersion()
	}
	a.mu.Lock()
	a.mysqlLatest = latest
	a.mu.Unlock()
}

// mysqlUpdatable: a server that Omni Web Server downloaded itself.
func (a *App) mysqlUpdatable(cfg *Config) bool {
	return runtime.GOOS == "windows" && cfg.MySQL.Bin == "" && cfg.MySQL.Dir != "" &&
		strings.EqualFold(filepath.Dir(a.abs(cfg.MySQL.Dir)), a.path("bin", "mysql")) && installed(a.mysqlBin(cfg))
}

// mysqlUpdate is the version to offer, "" when there is none.
func (a *App) mysqlUpdate(cfg *Config) string {
	a.mu.Lock()
	latest := a.mysqlLatest
	a.mu.Unlock()
	cur := a.mysqlVersion(cfg)
	if latest == "" || cur == "" || minorOf(latest) != minorOf(cur) || compareVersions(latest, cur) <= 0 || !a.mysqlUpdatable(cfg) {
		return ""
	}
	return latest
}

func dirSize(dir string) (total int64, err error) {
	err = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			st, err := d.Info()
			if err != nil {
				return err
			}
			total += st.Size()
		}
		return nil
	})
	return total, err
}

func (a *App) updateMySQL(t *Task) error {
	old := a.config()
	if !a.mysqlUpdatable(old) {
		return errors.New("only a MySQL or MariaDB that Omni Web Server installed can be updated from here")
	}
	flavor, from := a.mysqlFlavor(old), a.mysqlVersion(old)
	data := a.mysqlDataDir(old)
	if st, err := os.Lstat(data); err != nil {
		return err
	} else if !st.IsDir() {
		return fmt.Errorf("%s is a link; move the data folder back before updating", data)
	}

	t.SetSteps([]string{"Download the new version", "Stop the database", "Back up the data", "Start the new version", "Check it"})
	step := func(i int, fn func() error) error {
		t.StepStatus(i, "running")
		if err := fn(); err != nil {
			t.StepStatus(i, "failed")
			return err
		}
		t.StepStatus(i, "done")
		return nil
	}

	// The old server goes on working during the download.
	var dir, to string
	if err := step(0, func() (err error) {
		dir, to, err = a.downloadMySQL(t, flavor, minorOf(from), from)
		return err
	}); err != nil {
		return err
	}

	size, err := dirSize(data)
	if err != nil {
		return err
	}
	if free := freeBytes(a.root); free < size+size/5+500<<20 {
		return fmt.Errorf("not enough disk space for the backup: it needs %.1f GB, %.1f GB are free", float64(size+size/5+500<<20)/1e9, float64(free)/1e9)
	}

	// From here nobody else may start the server, or the copy would be damaged.
	a.mysqlHold.Store(true)
	defer a.mysqlHold.Store(false)
	wasRunning := a.mysql.Running()
	restart := func() error {
		a.mysqlHold.Store(false)
		return a.StartMySQL()
	}
	if err := step(1, func() error { return a.StopMySQL() }); err != nil {
		return err
	}

	backup := a.path("backups", fmt.Sprintf("%s-%s-%s", flavor, from, time.Now().Format("20060102-150405")))
	if err := step(2, func() error {
		// Named .part until it is complete.
		if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
			return err
		}
		if _, err := copyTree(data, backup+".part", func(n int) { t.Set(fmt.Sprintf("Back up the data: %d files", n), -1) }); err != nil {
			return err
		}
		want, err := dirSize(data)
		if err != nil {
			return err
		}
		if n, err := dirSize(backup + ".part"); err != nil || n != want {
			return fmt.Errorf("the backup is incomplete (%d of %d bytes): %v", n, want, err)
		}
		return os.Rename(backup+".part", backup)
	}); err != nil {
		_ = os.RemoveAll(backup + ".part")
		if wasRunning {
			_ = restart()
		}
		return fmt.Errorf("nothing was changed: the backup failed: %v", err)
	}

	use := func(c MySQLConfig) error {
		defer a.forgetVersion("mysql") // after the change, or the old one is remembered again
		return a.update(func(cfg *Config) error {
			cfg.MySQL.Dir, cfg.MySQL.Bin, cfg.MySQL.Flavor = c.Dir, c.Bin, c.Flavor
			return nil
		})
	}
	err = step(3, func() error {
		if err := use(MySQLConfig{Dir: a.rel(dir), Flavor: flavor}); err != nil {
			return err
		}
		return restart()
	})
	if err == nil {
		err = step(4, func() error { return a.checkMySQL(to) })
	}
	if err != nil {
		a.log.Printf("mysql update to %s failed, going back to %s: %v", to, from, err)
		t.Set("Going back to "+from, -1)
		if back := a.revertMySQL(data, backup, func() error { return use(old.MySQL) }); back != nil {
			return fmt.Errorf("%s %s did not work (%v) and going back failed: %v. Your data is in %s", flavor, to, err, back, backup)
		}
		if wasRunning {
			if back := restart(); back != nil {
				return fmt.Errorf("%s %s did not work (%v); %s is back, but it did not start: %v", flavor, to, err, from, back)
			}
		}
		return fmt.Errorf("%s %s did not work, so %s is back with your data: %v", flavor, to, from, err)
	}
	if !wasRunning {
		_ = a.StopMySQL()
	}
	t.Set(fmt.Sprintf("Version %s works. The data as it was before is in %s; delete that folder when you no longer need it.", to, backup), 1)
	return nil
}

// revertMySQL puts the copied data and the old server back. The data that the
// new server touched is only removed once the copy is in its place.
func (a *App) revertMySQL(data, backup string, useOld func() error) error {
	a.mysqlHold.Store(true)
	defer a.mysqlHold.Store(false)
	if err := a.StopMySQL(); err != nil {
		return err
	}
	if err := swapDir(data, backup); err != nil {
		return err
	}
	return useOld()
}

// swapDir replaces data with backup.
func swapDir(data, backup string) error {
	failed := data + ".failed"
	if err := os.RemoveAll(failed); err != nil {
		return err
	}
	// Windows may hold files a moment longer than their process lives.
	var err error
	for i := 0; i < 20; i++ {
		if err = os.Rename(data, failed); err == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	if err := os.Rename(backup, data); err != nil {
		_ = os.Rename(failed, data)
		return err
	}
	return os.RemoveAll(failed)
}

// checkMySQL: the new server answers with the expected version and can read
// the databases.
func (a *App) checkMySQL(version string) error {
	if failMySQLUpdate {
		return errors.New("failed for a test")
	}
	cfg := a.config()
	out, err := a.mysqlExec(cfg, "SELECT VERSION()")
	if err != nil {
		if strings.Contains(err.Error(), "Access denied") {
			// The root password was changed elsewhere; the server itself runs.
			return nil
		}
		return err
	}
	if !strings.HasPrefix(strings.TrimSpace(out), version) {
		return fmt.Errorf("it answers as version %s", strings.TrimSpace(out))
	}
	_, err = a.mysqlExec(cfg, "SELECT COUNT(*) FROM information_schema.tables")
	return err
}
