package main

import (
	"os"
	"path/filepath"
	"strings"
)

// shareProblems is what strangers could see or do on a site once it is public.
func shareProblems(s Site) []string {
	out := []string{}
	env := map[string]string{}
	files := envFilesFor(s.Framework)
	for i := len(files) - 1; i >= 0; i-- { // the first one wins
		for k, v := range readEnvKeys(filepath.Join(s.Path, files[i]), []string{"APP_DEBUG", "APP_ENV"}) {
			env[k] = strings.ToLower(v)
		}
	}
	switch {
	case env["APP_DEBUG"] == "true" || env["APP_DEBUG"] == "1":
		out = append(out, "APP_DEBUG is on: error pages show code, settings and passwords.")
	case s.Framework == "symfony" && (env["APP_ENV"] == "dev" || env["APP_ENV"] == ""):
		out = append(out, "APP_ENV is dev: the Symfony profiler and error pages show code and settings.")
	}
	entries, _ := os.ReadDir(s.DocRoot)
	for _, e := range entries {
		n := strings.ToLower(e.Name())
		switch {
		case strings.HasPrefix(n, "adminer") || strings.HasPrefix(n, "phpmyadmin"):
			out = append(out, e.Name()+" gives access to the databases.")
		case n == "phpinfo.php" || n == "info.php":
			out = append(out, e.Name()+" shows the settings of this PC.")
		case !e.IsDir() && (strings.HasSuffix(n, ".zip") || strings.HasSuffix(n, ".gz") || strings.HasSuffix(n, ".bak") || strings.HasSuffix(n, ".old")):
			out = append(out, e.Name()+" can be downloaded.")
		case !e.IsDir() && n == "composer.json":
			out = append(out, "The whole project folder is public, not only a public folder inside it.")
		}
	}
	if strings.EqualFold(s.Name, "adminer") {
		out = append(out, "Adminer gives access to the databases.")
	}
	return out
}
