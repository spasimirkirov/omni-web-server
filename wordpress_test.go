package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleWPConfig = "<?php\r\n" +
	"define( 'DB_NAME', 'shop_db' );\r\n" +
	"define( 'DB_HOST', '127.0.0.1:3306' );\r\n" +
	"$table_prefix = 'wp_';\r\n" +
	"define( 'WP_DEBUG', false );\r\n" +
	"// define( 'WP_DEBUG_LOG', true );\r\n" +
	"define( 'WP_MEMORY_LIMIT', getenv('MEM') );\r\n" +
	"/* Add any custom values between this line and the \"stop editing\" line. */\r\n" +
	"\r\n" +
	"/* That's all, stop editing! Happy publishing. */\r\n" +
	"if ( ! defined( 'ABSPATH' ) ) {\r\n" +
	"\tdefine( 'ABSPATH', __DIR__ . '/' );\r\n" +
	"}\r\n" +
	"require_once ABSPATH . 'wp-settings.php';\r\n"

func TestReadWPConstants(t *testing.T) {
	defs := readWPConstants(sampleWPConfig)
	if defs["WP_DEBUG"] != "false" || defs["DB_NAME"] != "'shop_db'" {
		t.Errorf("defs: %v", defs)
	}
	if _, ok := defs["WP_DEBUG_LOG"]; ok {
		t.Error("a commented-out define must not count")
	}
	if v, ok := phpLiteral(defs["DB_NAME"]); !ok || v != "shop_db" {
		t.Errorf("DB_NAME literal %q %v", v, ok)
	}
	if _, ok := phpLiteral(defs["WP_MEMORY_LIMIT"]); ok {
		t.Error("getenv(...) is not a literal")
	}
	if v, _ := phpLiteral(`'it\'s'`); v != "it's" {
		t.Errorf("escaped quote: %q", v)
	}
}

func TestSetWPConstant(t *testing.T) {
	// replace in place
	out, err := setWPConstant(sampleWPConfig, "WP_DEBUG", "true")
	if err != nil || !strings.Contains(out, "define( 'WP_DEBUG', true );\r\n") || strings.Contains(out, "'WP_DEBUG', false") {
		t.Fatalf("replace: %v\n%s", err, out)
	}
	// add before the "stop editing" line, with the file's CRLF line endings
	out, err = setWPConstant(out, "WP_DEBUG_LOG", "true")
	if err != nil {
		t.Fatal(err)
	}
	add := strings.Index(out, "define( 'WP_DEBUG_LOG', true );\r\n")
	stop := strings.Index(out, "/* That's all")
	if add < 0 || add > stop || strings.Count(out, "\ndefine( 'WP_DEBUG_LOG', true );") != 1 {
		t.Fatalf("add:\n%s", out)
	}
	// strings are quoted by the caller
	out, _ = setWPConstant(out, "WP_ENVIRONMENT_TYPE", phpString("local"))
	if !strings.Contains(out, "define( 'WP_ENVIRONMENT_TYPE', 'local' );") {
		t.Errorf("env:\n%s", out)
	}
	// remove takes the whole line
	out, _ = setWPConstant(out, "WP_DEBUG_LOG", "")
	if strings.Contains(out, "\ndefine( 'WP_DEBUG_LOG'") || strings.Contains(out, "\r\n\r\n\r\n") || !strings.Contains(out, "// define( 'WP_DEBUG_LOG', true );\r\n") {
		t.Errorf("remove:\n%s", out)
	}
	// no anchor at all
	if _, err := setWPConstant("<?php\n", "WP_DEBUG", "true"); err == nil {
		t.Error("expected an error without an anchor")
	}
	// fallback anchor: the ABSPATH check
	out, err = setWPConstant("<?php\nif ( !defined('ABSPATH') )\n\tdefine('ABSPATH', __DIR__);\nrequire_once ABSPATH . 'wp-settings.php';\n", "WP_DEBUG", "true")
	if err != nil || strings.Index(out, "'WP_DEBUG'") > strings.Index(out, "if ( !defined") {
		t.Errorf("fallback: %v\n%s", err, out)
	}
}

func TestWPHomeMismatch(t *testing.T) {
	cases := []struct{ home, base, want string }{
		{"http://shop.test", "http://shop.test", ""},
		{"http://shop.test/", "http://shop.test", ""},
		{"HTTP://Shop.Test:80", "http://shop.test", ""},
		{"https://shop.com", "http://shop.test", "http://shop.test"},
		{"http://shop.local/blog/", "https://shop.test", "https://shop.test/blog"},
		{"http://shop.test", "https://shop.test", "https://shop.test"},
		{"not a url", "http://shop.test", ""},
	}
	for _, c := range cases {
		if got := wpHomeMismatch(c.home, c.base); got != c.want {
			t.Errorf("wpHomeMismatch(%q, %q) = %q, want %q", c.home, c.base, got, c.want)
		}
	}
}

func TestWPDBInfoAndHtaccess(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "wp-config.php"), []byte(sampleWPConfig), 0o644)
	if db, prefix, ok := wpDBInfo(dir); !ok || db != "shop_db" || prefix != "wp_" {
		t.Errorf("wpDBInfo: %q %q %v", db, prefix, ok)
	}
	remote := strings.Replace(sampleWPConfig, "127.0.0.1:3306", "db.example.com", 1)
	os.WriteFile(filepath.Join(dir, "wp-config.php"), []byte(remote), 0o644)
	if _, _, ok := wpDBInfo(dir); ok {
		t.Error("a remote database host must be skipped")
	}

	os.WriteFile(filepath.Join(dir, ".htaccess"), []byte("Options -Indexes"), 0o644)
	for i := 0; i < 2; i++ { // second call must not add it again
		if err := ensureWPHtaccess(dir); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".htaccess"))
	if !strings.HasPrefix(string(b), "Options -Indexes\n") || strings.Count(string(b), "# BEGIN WordPress") != 1 {
		t.Errorf(".htaccess:\n%s", b)
	}
}
