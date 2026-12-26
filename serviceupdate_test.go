package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersionInURL(t *testing.T) {
	for u, want := range map[string]string{
		"https://github.com/axllent/mailpit/releases/download/v1.35.1/mailpit-windows-amd64.zip":                     "1.35.1",
		"https://github.com/redis-windows/redis-windows/releases/download/8.12.2/Redis-8.12.2-Windows-x64-msys2.zip": "8.12.2",
		"https://www.apachelounge.com/download/VS18/binaries/httpd-2.4.72-260617-Win64-VS18.zip":                     "2.4.72",
		"https://example.com/9.9.9/httpd-2.4.72.zip":                                                                 "2.4.72",
		"https://example.com/latest.zip":                                                                             "",
	} {
		if got := versionInURL(u); got != want {
			t.Errorf("%s: %q, want %q", u, got, want)
		}
	}
}

// On Windows a file cannot be replaced while another program reads it.
func TestWriteWhileRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "omni.json")
	if err := writeFileAtomic(p, []byte("old")); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(200 * time.Millisecond); f.Close() }()
	if err := writeFileAtomic(p, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("got %q", b)
	}
}

// The installer ends the program, so it must not run beside other work.
func TestUpdateWaitsForOtherTasks(t *testing.T) {
	a := &App{cfg: &Config{}, tasks: NewTaskManager()}
	a.upd = UpdateView{Available: true, CanInstall: true, Version: "9.9.9"}
	end := make(chan struct{})
	a.tasks.Run("Update the database server", func(*Task) error { <-end; return nil })
	_, err := a.startUpdate()
	close(end)
	if err == nil || !strings.Contains(err.Error(), "Update the database server") {
		t.Fatalf("got %v", err)
	}
}

func TestInstallStaysInItsFolder(t *testing.T) {
	a := &App{root: t.TempDir()}
	for _, name := range []string{"php-../../8.4.1", `php-..\8.4.1`, "a/b", "c:x"} {
		if _, err := a.installZip(&Task{}, "http://127.0.0.1:1/x.zip", "", "", "php", name, "x"); err == nil || !strings.Contains(err.Error(), "invalid folder") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
