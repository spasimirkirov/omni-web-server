package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBackupNames(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.Local)
	for _, db := range []string{"shop", "my_app", "a_20270102-030405_auto", "блог", "x/../y", `a\b:c`} {
		for _, kind := range []string{"", "auto", "before"} {
			n := backupName(db, kind, at)
			if strings.ContainsAny(n, `/\:`) {
				t.Errorf("%s is not a file name", n)
			}
			if b, ok := parseBackupName(n); !ok || b.Database != db || b.Kind != kind || b.Time != at.Unix() {
				t.Errorf("%s: %+v %v", n, b, ok)
			}
		}
	}
	for _, n := range []string{"shop.sql.gz", "../shop_20270102-030405.sql.gz", "shop_20270102-030405.sql.gz.part"} {
		if _, ok := parseBackupName(n); ok {
			t.Errorf("%s was accepted", n)
		}
	}
	a := &App{root: t.TempDir()}
	if _, err := a.findBackup("../omni.json"); err == nil {
		t.Error("a path was accepted")
	}
}

func TestOldAndDueBackups(t *testing.T) {
	now := time.Now()
	ago := func(h int) int64 { return now.Add(-time.Duration(h) * time.Hour).Unix() }
	list := []backupFile{
		{File: "a1", Database: "a", Kind: "auto", Time: ago(1)}, {File: "a2", Database: "a", Kind: "auto", Time: ago(25)},
		{File: "a3", Database: "a", Kind: "auto", Time: ago(49)}, {File: "hand", Database: "a", Time: ago(99)},
		{File: "b1", Database: "b", Kind: "auto", Time: ago(30)}, {File: "c1", Database: "c", Time: ago(1)},
	}
	if got := oldBackups(list, "auto", 2); !reflect.DeepEqual(got, []string{"a3"}) {
		t.Errorf("old: %v", got)
	}
	if got := dueBackups([]string{"a", "b", "c"}, list, now); !reflect.DeepEqual(got, []string{"b", "c"}) {
		t.Errorf("due: %v", got)
	}
}

func TestCheckBackup(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte(strings.Repeat("INSERT;\n", 5000) + "-- Dump completed on 2027-01-02\n"))
	gz.Close()
	var short bytes.Buffer
	gz = gzip.NewWriter(&short)
	_, _ = gz.Write([]byte("INSERT;\n"))
	gz.Close()
	for name, c := range map[string]struct {
		data []byte
		ok   bool
	}{"whole": {buf.Bytes(), true}, "cut": {buf.Bytes()[:buf.Len()/2], false}, "dump cut": {short.Bytes(), false}, "empty": {nil, false}} {
		p := filepath.Join(t.TempDir(), "x")
		if err := os.WriteFile(p, c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := checkBackup(p); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestShareProblems(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", "APP_DEBUG=false\n")
	write("composer.json", "{}")
	write("public/index.php", "")
	s := Site{Name: "blog", Path: dir, DocRoot: filepath.Join(dir, "public"), Framework: "laravel"}
	if got := shareProblems(s); len(got) != 0 {
		t.Errorf("safe site: %v", got)
	}
	write(".env", "APP_DEBUG=true\n")
	write("public/adminer-5.php", "")
	if got := shareProblems(s); len(got) != 2 {
		t.Errorf("got %v", got)
	}
	s.DocRoot = dir
	if got := strings.Join(shareProblems(s), " "); !strings.Contains(got, "whole project folder") {
		t.Errorf("got %v", got)
	}
}
