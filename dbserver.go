package main

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
)

// dbServer is what backups, new projects and the Databases tab need from MySQL
// (or MariaDB) and from PostgreSQL.
type dbServer struct {
	id, title string
	suffix    string // of its backup files
	complete  string // the last words of a complete dump
	installed bool
	ready     func() error
	start     func() error
	running   func() bool
	system    map[string]bool
	list      func() ([]string, error)
	create    func(name string) error
	drop      func(name string) error
	// dump is the program that writes a database as SQL, and what to do after it.
	dump func(name string) (*exec.Cmd, func(), error)
	// load replaces the database with what dump wrote.
	load func(name string, r io.Reader) error
	env  func(name string) map[string]string // for .env of Laravel
}

const (
	dbMySQL    = "mysql"
	dbPostgres = "pgsql" // as Laravel and PDO call it
)

// dbServers are the kinds of servers, MySQL first.
func (a *App) dbServers() []dbServer {
	cfg := a.config()
	env := func(kind, user, password string, port int) func(string) map[string]string {
		return func(db string) map[string]string {
			return map[string]string{
				"DB_CONNECTION": kind, // mysql is also right for MariaDB, on every Laravel version
				"DB_HOST":       "127.0.0.1",
				"DB_PORT":       strconv.Itoa(port),
				"DB_DATABASE":   db,
				"DB_USERNAME":   user,
				"DB_PASSWORD":   envQuote(password),
			}
		}
	}
	title := "MySQL"
	if cfg.MySQL.Flavor == "mariadb" {
		title = "MariaDB"
	}
	return []dbServer{{
		id: dbMySQL, title: title, suffix: ".sql.gz", complete: "-- Dump completed",
		installed: installed(a.mysqlBin(cfg)), start: a.StartMySQL, running: a.mysql.Running,
		ready: func() error {
			if !a.mysql.Running() || a.mysqlHold.Load() {
				return badRequest("%s is not running", title)
			}
			return nil
		},
		system: systemDatabases,
		list:   func() ([]string, error) { return a.listDatabases(cfg) },
		create: func(n string) error { return a.createDatabase(cfg, n) },
		drop:   func(n string) error { return a.dropDatabase(cfg, n) },
		dump:   func(n string) (*exec.Cmd, func(), error) { return a.mysqlDumpCmd(cfg, n) },
		load:   func(n string, r io.Reader) error { return a.loadMySQL(cfg, n, r) },
		env:    env(dbMySQL, "root", cfg.MySQL.RootPassword, cfg.MySQL.Port),
	}, {
		id: dbPostgres, title: "PostgreSQL", suffix: ".pgsql.gz", complete: "-- PostgreSQL database dump complete",
		installed: installed(a.postgresBin(cfg)), start: a.postgres.Start, running: a.postgres.Running,
		ready: func() error {
			if !a.postgres.Running() {
				return badRequest("PostgreSQL is not running")
			}
			return nil
		},
		system: postgresSystem,
		list:   func() ([]string, error) { return a.listPostgres(cfg) },
		create: func(n string) error { return a.createPostgres(cfg, n) },
		drop:   func(n string) error { return a.dropPostgres(cfg, n) },
		dump:   func(n string) (*exec.Cmd, func(), error) { return a.postgresDumpCmd(cfg, n) },
		load: func(n string, r io.Reader) error {
			if err := a.dropPostgres(cfg, n); err != nil {
				return err
			}
			_, err := a.psql(cfg, r)
			return err
		},
		env: env(dbPostgres, "postgres", "", cfg.Postgres.Port),
	}}
}

// dbServer finds a server by its id; "" is MySQL.
func (a *App) dbServer(id string) (dbServer, error) {
	for _, s := range a.dbServers() {
		if s.id == id || id == "" {
			return s, nil
		}
	}
	return dbServer{}, badRequest("unknown database server %q (mysql or pgsql)", id)
}

func (a *App) mysqlDumpCmd(cfg *Config, db string) (*exec.Cmd, func(), error) {
	tool := a.mysqlTool(cfg, "mysqldump", "mariadb-dump")
	if tool == "" {
		return nil, nil, errors.New("mysqldump not found")
	}
	args := append(a.mysqlClientArgs(cfg), "--single-transaction", "--routines", "--triggers", "--events", "--hex-blob",
		"--default-character-set=utf8mb4")
	if a.mysqlFlavor(cfg) == "mysql" {
		args = append(args, "--set-gtid-purged=OFF")
	}
	return hiddenCommand(tool, append(args, "--databases", db)...), func() {}, nil
}

func (a *App) loadMySQL(cfg *Config, db string, r io.Reader) error {
	client := a.mysqlTool(cfg, "mysql", "mariadb")
	if client == "" {
		return errors.New("mysql client not found")
	}
	if _, err := a.mysqlExec(cfg, "DROP DATABASE IF EXISTS "+quoteDB(db)); err != nil {
		return err
	}
	return importSQL(client, a.mysqlClientArgs(cfg), r, a.mysqlFlavor(cfg) != "mariadb")
}

// checkNewDatabase refuses a name that a new project cannot use.
func (s dbServer) checkNewDatabase(name string) error {
	if !dbNameRe.MatchString(name) {
		return badRequest("invalid database name")
	}
	if !s.installed {
		return badRequest("%s is not installed: install it on the Overview tab, or create the project without a database", s.title)
	}
	// Checked again when the database is created, in case the server is not up yet.
	if s.running() {
		if dbs, err := s.list(); err == nil && containsFold(dbs, name) {
			return badRequest("a database named %s already exists: choose another name", name)
		}
	}
	return nil
}

// createForProject makes the database of a new project, which must not exist.
func (s dbServer) createForProject(t *Task, name string) error {
	if !s.running() {
		t.Set("Starting "+s.title, -1)
		if err := s.start(); err != nil {
			return fmt.Errorf("starting %s: %v", s.title, err)
		}
	}
	dbs, err := s.list()
	if err != nil {
		return err
	}
	if containsFold(dbs, name) {
		return fmt.Errorf("the database %s already exists: choose another name", name)
	}
	t.Set("Creating the database "+name, -1)
	return s.create(name)
}
