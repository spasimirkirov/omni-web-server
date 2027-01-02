package main

import (
	"strings"
	"testing"
)

func TestPickPostgres(t *testing.T) {
	link := func(v string) string {
		return `<a href="https://get.enterprisedb.com/postgresql/postgresql-` + v + `-windows-x64-binaries.zip.sha256">checksum</a>`
	}
	page := link("19.0-4") + link("18.9-4") + link("18.10-1") + link("18.10-2") + link("17.12-4")
	if got := pickPostgres(page, "18"); got != "https://get.enterprisedb.com/postgresql/postgresql-18.10-2-windows-x64-binaries.zip" {
		t.Errorf("got %s", got)
	}
	if v := versionInURL(pickPostgres(page, "18")); v != "18.10" {
		t.Errorf("version %s", v)
	}
	if got := pickPostgres(page, "1"); got != "" {
		t.Errorf("version 1 found %s", got)
	}
}

func TestPostgresConf(t *testing.T) {
	a := &App{root: t.TempDir(), versions: map[string]string{}}
	cfg := &Config{Postgres: PostgresConfig{Port: 5433}}
	conf := a.renderPostgresConf(cfg)
	if !strings.Contains(conf, "port = 5433\n") || !strings.Contains(conf, "127.0.0.1") || strings.Contains(conf, "synchronous_commit") {
		t.Error(conf)
	}
	if !strings.HasSuffix(conf, "include_if_exists 'custom.conf'\n") {
		t.Error("the user's own settings must come last")
	}
	cfg.Tuning.FastDB = true
	if !strings.Contains(a.renderPostgresConf(cfg), "synchronous_commit = off") {
		t.Error("Fast dev database does nothing")
	}
}

func TestPostgresNames(t *testing.T) {
	a := &App{root: t.TempDir()}
	for _, n := range []string{"postgres", "Template1", `a"b`, "a;b", "", strings.Repeat("x", 64)} {
		if a.createPostgres(&Config{}, n) == nil {
			t.Errorf("%q was accepted", n)
		}
	}
	if quoteIdent(`a"b`) != `"a""b"` {
		t.Error("quoting")
	}
}

func TestUnusedInArchive(t *testing.T) {
	for n, skip := range map[string]bool{
		"pgsql/pgAdmin 4/python/python.exe": true, "pgsql/doc/x.html": true,
		"pgsql/bin/postgres.exe": false, "pgsql/share/postgres.bki": false, "php/doc/x": false,
	} {
		if unusedInArchive.MatchString(n) != skip {
			t.Errorf("%s: skip = %v", n, !skip)
		}
	}
}

func TestDBServerEnv(t *testing.T) {
	a := &App{root: t.TempDir(), cfg: &Config{MySQL: MySQLConfig{Port: 3306, RootPassword: "a b"}, Postgres: PostgresConfig{Port: 5432}}}
	a.mysql, a.postgres = NewProc(ProcSpec{}), NewProc(ProcSpec{})
	my, err := a.dbServer("")
	if err != nil || my.id != dbMySQL || my.env("shop")["DB_PASSWORD"] != `"a b"` {
		t.Errorf("%v %v", my.env("shop"), err)
	}
	pg, err := a.dbServer("pgsql")
	if e := pg.env("shop"); err != nil || e["DB_CONNECTION"] != "pgsql" || e["DB_PORT"] != "5432" || e["DB_USERNAME"] != "postgres" {
		t.Errorf("%v %v", e, err)
	}
	if _, err := a.dbServer("oracle"); err == nil {
		t.Error("an unknown server was accepted")
	}
	if pg.ready() == nil || pg.checkNewDatabase("shop") == nil {
		t.Error("PostgreSQL is not installed here")
	}
}
