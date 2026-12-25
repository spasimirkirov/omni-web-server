package main

import "runtime"

// "Start with Windows": the HKCU Run value the installer writes, shown and
// switched from the dashboard. Windows Defender has been seen to quarantine
// owsw.exe (an unsigned program without a console window that starts at
// sign-in matches its machine-learning heuristics); it then deletes the exe,
// the Start menu shortcut and the Run value together, so the dashboard says so.

const autorunName = "OmniWebServer"

type AutorunView struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`           // the Run value exists
	Disabled  bool   `json:"disabled_by_user"`  // switched off in Task Manager > Startup apps
	Command   string `json:"command,omitempty"` // what the Run value starts
	Exe       string `json:"exe"`               // owsw.exe
	ExeExists bool   `json:"exe_exists"`        // false: deleted, most likely by antivirus
	Stale     bool   `json:"stale,omitempty"`   // the Run value points at another program
}

func (a *App) autorunExe() string { return a.path("owsw.exe") }

func (a *App) autorunCommand() string { return `"` + a.autorunExe() + `" serve --no-browser` }

func (a *App) autorunView() AutorunView {
	v := AutorunView{Supported: runtime.GOOS == "windows", Exe: a.autorunExe(), ExeExists: exists(a.autorunExe())}
	if !v.Supported {
		return v
	}
	v.Command, v.Enabled, v.Disabled = readAutorun(autorunName)
	v.Stale = v.Enabled && v.Command != a.autorunCommand()
	return v
}

func (a *App) setAutorun(on bool) error {
	if runtime.GOOS != "windows" {
		return badRequest("starting with Windows exists only on Windows")
	}
	if !on {
		return deleteAutorun(autorunName)
	}
	if !exists(a.autorunExe()) {
		return badRequest("%s is missing (most likely removed by Windows Defender or another antivirus): restore it from Windows Security > Protection history, or reinstall Omni Web Server, then try again", a.autorunExe())
	}
	return writeAutorun(autorunName, a.autorunCommand())
}
