package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwapDir(t *testing.T) {
	root := t.TempDir()
	data, backup := filepath.Join(root, "mysql"), filepath.Join(root, "backup")
	for dir, text := range map[string]string{data: "new", backup: "old", data + ".failed": "older"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "f"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := swapDir(data, backup); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(data, "f")); string(b) != "old" || exists(backup) || exists(data+".failed") {
		t.Fatalf("data %q, backup left %v", b, exists(backup))
	}
	// Without a backup the data must stay.
	if err := swapDir(data, backup); err == nil {
		t.Fatal("no error without a backup")
	}
	if b, _ := os.ReadFile(filepath.Join(data, "f")); string(b) != "old" {
		t.Fatal("the data is gone")
	}
}

func TestListenOnlyOnThisPC(t *testing.T) {
	base := apacheInput{Port: 80, HTTPSPort: 443, Tmp: "/t", Loopback: []string{"127.0.0.1", "[::1]"}}
	conf := renderApacheConf(base)
	for _, want := range []string{"\nListen 127.0.0.1:80\n", "\nListen [::1]:80\n", "\nListen 127.0.0.1:443\n", "\nListen [::1]:443\n"} {
		if !strings.Contains(conf, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(conf, "\nListen 80\n") || strings.Contains(conf, "\nListen 443\n") {
		t.Error("listens on every network")
	}
	base.Loopback = nil
	if conf = renderApacheConf(base); !strings.Contains(conf, "\nListen 80\n") || strings.Contains(conf, "Listen 127.0.0.1") {
		t.Error("LAN access must listen on every network")
	}
}
