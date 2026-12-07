package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"os"
)

// useDesktopPlugins adds the shell's update window (Sparkle-style, signed
// delta updates; phones update through their stores).
func useDesktopPlugins() {
	if isPhone() {
		return
	}
	mygo.Use(updater.Plugin)
}

func checkShellUpdate() error {
	if isPhone() {
		return errorString("phones update from the App Store and Google Play")
	}
	updater.CheckForUpdates()
	return nil
}

// setAppMenu is the menu bar: the app, File (new task), View (the pages)
// and Window.
func setAppMenu(d *desktopShell) {
	nav := func(label, accel, path string) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Accelerator: accel, Click: func(*mygo.MenuItem, *mygo.Window) { d.win.Update(func() { d.go_(path) }) }}
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Paddock", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			updater.MenuItem(),
			mygo.Separator(),
			nav("Settings…", "CmdOrCtrl+,", "/settings"),
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleQuit},
		}},
		{Label: "File", Submenu: []*mygo.MenuItem{
			nav("New Task", "CmdOrCtrl+N", "/new"),
			{Label: "Command Palette", Accelerator: "CmdOrCtrl+K", Click: func(*mygo.MenuItem, *mygo.Window) { d.win.Update(func() { d.openPalette() }) }},
			{Label: "Open Shell", Accelerator: "CmdOrCtrl+T", Click: func(*mygo.MenuItem, *mygo.Window) { d.win.Update(func() { d.openTerminal("") }) }},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "View", Submenu: []*mygo.MenuItem{
			nav("Team Board", "CmdOrCtrl+1", "/board"),
			nav("Deliverables", "CmdOrCtrl+2", "/deliverables"),
			nav("Subscriptions & Quotas", "CmdOrCtrl+3", "/quotas"),
			nav("Routing & Groups", "CmdOrCtrl+4", "/routing"),
			nav("Agent Programs", "CmdOrCtrl+5", "/agents"),
			nav("Devices", "CmdOrCtrl+6", "/devices"),
			nav("Library", "CmdOrCtrl+7", "/library"),
			mygo.Separator(),
			{Label: "Reload Pages", Accelerator: "CmdOrCtrl+R", Click: func(*mygo.MenuItem, *mygo.Window) { reloadPages() }},
			{Label: "Save Window Image", Hidden: os.Getenv("PADDOCK_SHOT") == "", Click: func(*mygo.MenuItem, *mygo.Window) { d.saveShot(os.Getenv("PADDOCK_SHOT")) }},
			{Label: "Run Debug Script", Hidden: os.Getenv("PADDOCK_SHOT") == "", Click: func(*mygo.MenuItem, *mygo.Window) { d.runDebugScript(os.Getenv("PADDOCK_SHOT")) }},
		}},
		{Role: mygo.RoleWindowMenu},
	}))
}
