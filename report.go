package main

import (
	"net/url"
	"os"
	"regexp"
	"strings"
)

// "Report a problem" opens the bug form of the project on GitHub with the
// versions filled in. Nothing is sent from here: the user reads the form in
// the browser and submits it.

const reportPage = "https://github.com/spasimirkirov/omni-web-server/issues/new"

// Windows does not open web addresses longer than about 2,080 characters.
const maxReportURL = 2000

type reportView struct {
	URL string `json:"url"`
	Log string `json:"log"` // shown first; the user decides whether to add it
}

// reportURL is the address of the filled-in form. The field names are the ids
// in .github/ISSUE_TEMPLATE/bug.yml.
func reportURL(system, what string) string {
	build := func(what string) string {
		q := url.Values{"template": {"bug.yml"}, "version": {appVersion}, "windows": {system}}
		if what != "" {
			q.Set("what", what)
		}
		return reportPage + "?" + q.Encode()
	}
	text := []rune(what)
	for len(text) > 0 && len(build(string(text))) > maxReportURL {
		text = text[:len(text)*9/10]
	}
	return build(string(text))
}

var emailRe = regexp.MustCompile(`[\w.+-]+@[\w-]+(\.[\w-]+)+`)

// redact hides what identifies the user, because issues are public.
func redact(text, home string, secrets ...string) string {
	for _, s := range secrets {
		if s != "" {
			text = strings.ReplaceAll(text, s, "***")
		}
	}
	if len(home) > 3 { // not "/" or "C:\"
		for _, h := range []string{home, strings.ReplaceAll(home, `\`, "/"), strings.ReplaceAll(home, `\`, `\\`)} {
			text = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(h)).ReplaceAllLiteralString(text, "<home>")
		}
	}
	return emailRe.ReplaceAllString(text, "<email>")
}

func (a *App) redact(text string) string {
	home, _ := os.UserHomeDir()
	secrets := []string{a.conn.Token}
	if p := a.config().MySQL.RootPassword; p != "root" { // no secret, and part of many log lines
		secrets = append(secrets, p)
	}
	return redact(text, home, secrets...)
}

// report prepares a report, about a failed task when one is given.
func (a *App) report(t *Task) reportView {
	what := ""
	if t != nil {
		if v := t.View(); v.Error != "" {
			what = a.redact(v.Title + " failed:\n\n" + v.Error)
		}
	}
	return reportView{URL: reportURL(systemVersion(), what), Log: a.redact(lastLines(a.path("logs", "omni.log"), 40))}
}

func (a *App) openReport() {
	if err := openURL(a.report(nil).URL); err != nil {
		a.log.Printf("report a problem: %v", err)
	}
}
