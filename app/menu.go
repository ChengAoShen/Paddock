package main

import (
	"os"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

// useDesktopPlugins adds the app's update window (Sparkle-style, signed
// delta updates; phones update through their stores).
func useDesktopPlugins() {
	if isPhone() {
		return
	}
	useUpdateMirror() // dl.paddock.ing, else GitHub (updatemirror.go)
	mygo.Use(updater.Plugin)
	if runtime.GOOS != "darwin" {
		// No menu bar, not even MyGo's default one (see setAppMenu).
		mygo.App.SetMenu(nil)
	}
}

func checkShellUpdate() error {
	if isPhone() {
		return errorString("phones update from the App Store and Google Play")
	}
	updater.CheckForUpdates()
	return nil
}

// setAppMenu is the app's menu. On macOS it is the menu bar: the app menu,
// File, Edit, View and Window. On Windows and Linux the window draws its
// own top bar, so there is no menu bar at all (no strip above it, and none
// on the terminal windows, whose Ctrl keys belong to the terminal): the
// top bar's menu button pops the same menu up, with the conventions of
// those platforms (no app-named menu: Settings and Exit in File, Exit
// last, About and Check for Updates in Help, accelerators read Ctrl), and
// the main window takes the items' shortcuts itself (mainShortcuts).
func setAppMenu(d *desktopShell) {
	mac := runtime.GOOS == "darwin"
	mainShortcuts = nil
	// item is a menu item with a shortcut: accel is the menu's, mods and
	// key the same for the main window when there is no menu bar.
	item := func(label, accel string, mods ui.Modifiers, key ui.Key, run func()) *mygo.MenuItem {
		if !mac && key != ui.KeyUnknown {
			mainShortcuts = append(mainShortcuts, shortcut{mods, key, run})
		}
		return &mygo.MenuItem{Label: label, Accelerator: accel, Click: func(*mygo.MenuItem, *mygo.Window) { run() }}
	}
	nav := func(label string, n int, key ui.Key, path string) *mygo.MenuItem {
		// ⌥⌘ digits: ⌘0, ⌘1, ⌘+ and ⌘− belong to the board canvas's zoom.
		return item(label, "Alt+CmdOrCtrl+"+string(rune('0'+n)), ui.Cmd|ui.Alt, key, func() { d.go_(path) })
	}
	// ⌘N and ⌘K: the frame takes them itself (nui's App.shortcuts), so
	// they are no window shortcut of their own here. ⌘J is the menu's, as
	// ⌘T is: the main window takes it where there is no menu bar.
	start := item(tr("Start Agents…", "启动 Agent…"), "CmdOrCtrl+N", 0, ui.KeyUnknown, func() { d.go_("/new") })
	palette := item(tr("Command Palette", "命令面板"), "CmdOrCtrl+K", 0, ui.KeyUnknown, d.openPalette)
	nextItem := item(tr("Next Conversation Needing Attention", "下一个需要处理的对话"), "CmdOrCtrl+J", ui.Cmd, ui.KeyJ, d.nextAttention)
	shellItem := item(tr("Open Shell", "打开终端"), "CmdOrCtrl+T", ui.Cmd, ui.KeyT, func() { d.openTerminal("") })
	report := &mygo.MenuItem{Label: tr("Report a Problem…", "报告问题…"), Click: func(*mygo.MenuItem, *mygo.Window) { d.go_("/settings?report=1") }}
	settingsItem := item(tr("Settings…", "设置…"), "CmdOrCtrl+,", ui.Cmd, ui.KeyComma, func() { d.go_("/settings") })
	view := &mygo.MenuItem{Label: tr("View", "显示"), Submenu: []*mygo.MenuItem{
		// The sidebar's default order (nui.DefaultNav): its pinned pages,
		// then those in More.
		nav(tr("Overview", "总览"), 1, ui.Key1, "/home"),
		nav(tr("Team Board", "团队看板"), 2, ui.Key2, "/board"),
		nav(tr("Conversations", "对话"), 3, ui.Key3, "/sessions"),
		nav(tr("Schedule", "日程"), 4, ui.Key4, "/schedule"),
		nav(tr("Deliverables", "交付物"), 5, ui.Key5, "/deliverables"),
		nav(tr("Quotas & Routing", "额度与路由"), 6, ui.Key6, "/routing"),
		nav(tr("Extensions", "扩展"), 7, ui.Key7, "/library"),
		nav(tr("Rules", "规则"), 8, ui.Key8, "/rules"),
		nav(tr("Devices", "设备"), 9, ui.Key9, "/devices"),
		nav(tr("Agent Programs", "Agent 程序"), 0, ui.Key0, "/agents"),
		mygo.Separator(),
		{Label: "Save Window Image", Hidden: os.Getenv("PADDOCK_SHOT") == "", Click: func(*mygo.MenuItem, *mygo.Window) { d.saveShot(os.Getenv("PADDOCK_SHOT")) }},
		{Label: "Run Debug Script", Hidden: os.Getenv("PADDOCK_SHOT") == "", Click: func(*mygo.MenuItem, *mygo.Window) { d.runDebugScript(os.Getenv("PADDOCK_SHOT")) }},
	}}
	var items []*mygo.MenuItem
	if mac {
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
			{Label: tr("File", "文件"), Submenu: []*mygo.MenuItem{start, palette, nextItem, shellItem, mygo.Separator(),
				{Label: tr("Close", "关闭"), Accelerator: "CmdOrCtrl+W", Click: func(_ *mygo.MenuItem, w *mygo.Window) { d.closeKey(w) }}}},
			{Role: mygo.RoleEditMenu},
			view,
			{Role: mygo.RoleWindowMenu},
			{Label: tr("Help", "帮助"), Submenu: []*mygo.MenuItem{report}},
		}
	} else {
		if runtime.GOOS == "linux" {
			// Quit's Ctrl+Q (Windows' Exit has none: Alt+F4 closes).
			mainShortcuts = append(mainShortcuts, shortcut{ui.Cmd, ui.KeyQ, mygo.App.Quit})
		}
		// No Edit menu: text inputs cut, copy, paste and undo with their
		// own Ctrl keys.
		items = []*mygo.MenuItem{
			{Label: tr("&File", "文件(&F)"), Submenu: []*mygo.MenuItem{start, palette, nextItem, shellItem, mygo.Separator(), settingsItem, mygo.Separator(), {Role: mygo.RoleQuit, Label: tr("Exit", "退出")}}},
			view,
			{Label: tr("&Help", "帮助(&H)"), Submenu: []*mygo.MenuItem{report, mygo.Separator(), updater.MenuItem(), mygo.Separator(), {Role: mygo.RoleAbout, Label: tr("About Paddock", "关于 Paddock")}}},
		}
	}
	appMenu = mygo.NewMenu(items)
	if mac {
		mygo.App.SetMenu(appMenu)
	}
	shell.onAppMenu = func(x, y int) { appMenu.PopupAt(d.win, x, y) }
}

// shortcut is a key the main window takes itself.
type shortcut struct {
	mods ui.Modifiers
	key  ui.Key
	run  func()
}

// mainShortcuts are the menu's shortcuts on Windows and Linux, which have
// no menu bar to take them: the main window's view declares them
// (withShortcuts).
var mainShortcuts []shortcut

// withShortcuts wraps the main window's view so that it takes
// mainShortcuts wherever the focus is.
func withShortcuts(view func(*ui.Context)) func(*ui.Context) {
	return func(c *ui.Context) {
		for _, s := range mainShortcuts {
			c.OnWindowShortcut(s.mods, s.key, s.run)
		}
		view(c)
	}
}

// appMenu is the app's menu: the menu bar on macOS, the top bar's menu
// button's popup on Windows and Linux.
var appMenu *mygo.Menu

// shellVersion is the app's version from mygo.json, or the fallback for
// a plain go build.
func shellVersion() string {
	if v := mygo.App.Version(); v != "" && v != "0.0.0" {
		return v
	}
	return "1.0.0"
}
