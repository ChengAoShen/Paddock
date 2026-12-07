package main

import (
	"os"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

// useDesktopPlugins adds the app's update window (Sparkle-style, signed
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

// setAppMenu is the menu bar. On macOS: the app menu, File, Edit, View and
// Window. On Windows and Linux, whose conventions differ, there is no
// app-named menu: Settings and Exit go in File (Exit last), About and Check
// for Updates in Help, and accelerators read Ctrl. There the window hides
// its title bar, so the bar has no room (Windows opens it from Alt or F10,
// Linux hides it): the top bar's menu button pops the same menu up.
func setAppMenu(d *desktopShell) {
	nav := func(label, accel, path string) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Accelerator: accel, Click: func(*mygo.MenuItem, *mygo.Window) { d.go_(path) }}
	}
	start := nav(tr("Start Agents…", "启动 Agent…"), "CmdOrCtrl+N", "/new")
	palette := &mygo.MenuItem{Label: tr("Command Palette", "命令面板"), Accelerator: "CmdOrCtrl+K", Click: func(*mygo.MenuItem, *mygo.Window) { d.openPalette() }}
	shellItem := &mygo.MenuItem{Label: tr("Open Shell", "打开终端"), Accelerator: "CmdOrCtrl+T", Click: func(*mygo.MenuItem, *mygo.Window) { d.openTerminal("") }}
	settingsItem := nav(tr("Settings…", "设置…"), "CmdOrCtrl+,", "/settings")
	view := &mygo.MenuItem{Label: tr("View", "显示"), Submenu: []*mygo.MenuItem{
		// ⌥⌘ digits: ⌘0, ⌘1, ⌘+ and ⌘− belong to the board canvas's zoom.
		nav(tr("Team Board", "团队看板"), "Alt+CmdOrCtrl+1", "/board"),
		nav(tr("Conversations", "对话"), "Alt+CmdOrCtrl+2", "/sessions"),
		nav(tr("Deliverables", "交付物"), "Alt+CmdOrCtrl+3", "/deliverables"),
		nav(tr("Subscriptions & Quotas", "订阅与额度"), "Alt+CmdOrCtrl+4", "/quotas"),
		nav(tr("Routing & Groups", "路由与分组"), "Alt+CmdOrCtrl+5", "/routing"),
		nav(tr("Agent Programs", "Agent 程序"), "Alt+CmdOrCtrl+6", "/agents"),
		nav(tr("Devices", "设备"), "Alt+CmdOrCtrl+7", "/devices"),
		nav(tr("Library", "资料库"), "Alt+CmdOrCtrl+8", "/library"),
		mygo.Separator(),
		{Label: "Save Window Image", Hidden: os.Getenv("PADDOCK_SHOT") == "", Click: func(*mygo.MenuItem, *mygo.Window) { d.saveShot(os.Getenv("PADDOCK_SHOT")) }},
		{Label: "Run Debug Script", Hidden: os.Getenv("PADDOCK_SHOT") == "", Click: func(*mygo.MenuItem, *mygo.Window) { d.runDebugScript(os.Getenv("PADDOCK_SHOT")) }},
	}}
	var items []*mygo.MenuItem
	if runtime.GOOS == "darwin" {
		items = []*mygo.MenuItem{
			{Label: "Paddock", Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				updater.MenuItem(),
				mygo.Separator(),
				settingsItem,
				mygo.Separator(),
				{Role: mygo.RoleHide},
				{Role: mygo.RoleQuit},
			}},
			{Label: tr("File", "文件"), Submenu: []*mygo.MenuItem{start, palette, shellItem}},
			{Role: mygo.RoleEditMenu},
			view,
			{Role: mygo.RoleWindowMenu},
		}
	} else {
		items = []*mygo.MenuItem{
			{Label: tr("&File", "文件(&F)"), Submenu: []*mygo.MenuItem{start, palette, shellItem, mygo.Separator(), settingsItem, mygo.Separator(), {Role: mygo.RoleQuit, Label: tr("Exit", "退出")}}},
			{Role: mygo.RoleEditMenu},
			view,
			{Label: tr("&Help", "帮助(&H)"), Submenu: []*mygo.MenuItem{updater.MenuItem(), mygo.Separator(), {Role: mygo.RoleAbout, Label: tr("About Paddock", "关于 Paddock")}}},
		}
	}
	appMenu = mygo.NewMenu(items)
	mygo.App.SetMenu(appMenu)
	shell.onAppMenu = func(x, y int) { appMenu.PopupAt(d.win, x, y) }
}

// appMenu is the menu bar's menu, which the top bar's menu button shows on
// Windows and Linux.
var appMenu *mygo.Menu

// shellVersion is the app's version from mygo.json, or the fallback for
// a plain go build.
func shellVersion() string {
	if v := mygo.App.Version(); v != "" && v != "0.0.0" {
		return v
	}
	return "1.0.0"
}
