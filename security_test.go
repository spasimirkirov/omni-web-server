package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPrivateProjects(t *testing.T) {
	got := privateProjects("C:/www", []Site{
		{Path: "C:/www/blog", DocRoot: "C:/www/blog/public"},
		{Path: "C:/www/plain", DocRoot: "C:/www/plain"},
		{Path: "D:/shop", DocRoot: "D:/shop/public"}, // not on http://localhost/
		{Path: "C:/www/gone", DocRoot: "C:/www/gone/public", Missing: true},
	})
	want := []privateProject{{"C:/www/blog", "C:/www/blog/public"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	conf := renderApacheConf(apacheInput{WWW: "C:/www", Private: got, Vhosts: []apacheVhost{{Name: "blog", Host: "blog.test", DocRoot: "C:/www/blog/public"}}})
	closed, open := strings.Index(conf, `<Directory "C:/www/blog">`), strings.Index(conf, `<Directory "C:/www/blog/public">`)
	if closed < 0 || open < closed || strings.Count(conf, `<Directory "C:/www/blog">`) != 1 {
		t.Fatal(conf)
	}
}

// Before 1.9.4 running as administrator was the default, so it is switched off
// once; a choice made after that stays.
func TestAdminReset(t *testing.T) {
	for _, c := range []struct {
		json string
		want bool
	}{{`{"run_as_admin":true}`, false}, {`{"run_as_admin":true,"admin_reset":true}`, true}} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, configFile), []byte(c.json), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := loadConfig(dir)
		if err != nil || cfg.RunAsAdmin != c.want || !cfg.AdminReset {
			t.Errorf("%s: %v %v %v", c.json, cfg.RunAsAdmin, cfg.AdminReset, err)
		}
	}
}

func TestApacheSHA256(t *testing.T) {
	a, b := strings.Repeat("A", 64), strings.Repeat("b", 64)
	sums := "SHA1-Checksum for: httpd-2.zip:\r\n123\r\n\r\nSHA256-Checksum for: other.zip:\r\n" + b + "\r\n\r\nSHA256-Checksum for: httpd-2.zip:\r\n" + a + "\r\n"
	if got := apacheSHA256(sums, "httpd-2.zip"); got != strings.ToLower(a) {
		t.Errorf("got %q", got)
	}
	if got := apacheSHA256(sums, "missing.zip"); got != "" {
		t.Errorf("got %q", got)
	}
}
