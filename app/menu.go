package main

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// useDesktopPlugins adds the app's update window (Sparkle-style, signed
// delta updates; phones update through their stores).
func useDesktopPlugins() {
	if isPhone() {
		return
	}
	useUpdateMirror() // dl.paddock.ing, else GitHub (updatemirror.go)
	// Hourly, not the plugin's daily: a release is fixed and followed
	// within hours, and a day's wait left people a version behind (and so
	// on the whole archive, with no delta from theirs). The feed is a
	// small JSON on the mirror's CDN.
	mygo.Use(updater.New(updater.Options{Interval: updateEvery}))
	if runtime.GOOS != "darwin" {
		// No menu bar, not even MyGo's default one (see setAppMenu).
		mygo.App.SetMenu(nil)
	}
}

// updateEvery is how often the app looks for a new release.
const updateEvery = time.Hour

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
// top bar's ☰ draws the same menu in the window, with the conventions of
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
	start := item(tr("New…", "新建…"), "CmdOrCtrl+N", 0, ui.KeyUnknown, func() { d.openNew() })
	palette := item(tr("Command Palette", "命令面板"), "CmdOrCtrl+K", 0, ui.KeyUnknown, d.openPalette)
	nextItem := item(tr("Next Conversation Needing Attention", "下一个需要处理的对话"), "CmdOrCtrl+J", ui.Cmd, ui.KeyJ, d.nextAttention)
	shellItem := item(tr("Open Shell", "打开终端"), "CmdOrCtrl+T", ui.Cmd, ui.KeyT, func() { d.openTerminal("") })
	report := &mygo.MenuItem{Label: tr("Report a Problem…", "报告问题…"), Click: func(*mygo.MenuItem, *mygo.Window) { d.go_("/settings?report=1") }}
	settingsItem := item(tr("Settings…", "设置…"), "CmdOrCtrl+,", ui.Cmd, ui.KeyComma, func() { d.go_("/settings") })
	var pages []*mygo.MenuItem
	for _, v := range viewPages {
		if v.n < 0 { // no digit left for it
			path := v.path
			pages = append(pages, &mygo.MenuItem{Label: tr(v.en, v.zh), Click: func(*mygo.MenuItem, *mygo.Window) { d.go_(path) }})
			continue
		}
		pages = append(pages, nav(tr(v.en, v.zh), v.n, ui.Key0+ui.Key(v.n), v.path))
	}
	view := &mygo.MenuItem{Label: tr("View", "显示"), Submenu: append(pages, []*mygo.MenuItem{
		// viewPages, by their ⌥⌘ digit.
		mygo.Separator(),
		{Label: "Save Window Image", Hidden: os.Getenv("PADDOCK_SHOT") == "", Click: func(*mygo.MenuItem, *mygo.Window) { d.saveShot(os.Getenv("PADDOCK_SHOT")) }},
		{Label: "Run Debug Script", Hidden: os.Getenv("PADDOCK_SHOT") == "", Click: func(*mygo.MenuItem, *mygo.Window) { d.runDebugScript(os.Getenv("PADDOCK_SHOT")) }},
	}...)}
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
	if mac {
		appMenu = mygo.NewMenu(items)
		mygo.App.SetMenu(appMenu)
		return
	}
	// The top bar's ☰ draws these items in the window (nui.AppMenu), not
	// as a system popup: that looked of another app, and on Linux a GTK
	// popup's nested loop held the main thread.
	appMenuItems = drawnMenu(d, items)
}

// drawnMenu is a menu's items as the window draws them: the same labels
// (without their &-mnemonics), shortcuts and actions; hidden items and
// the system's roles it does not run (About on Windows and Linux) left
// out, as the system's menu leaves them out.
func drawnMenu(d *desktopShell, items []*mygo.MenuItem) []nui.AppMenuItem {
	var out []nui.AppMenuItem
	for _, it := range items {
		switch {
		case it.Hidden:
		case it.Type == mygo.MenuItemSeparator:
			if len(out) > 0 && !out[len(out)-1].Sep {
				out = append(out, nui.AppMenuItem{Sep: true})
			}
		case it.Submenu != nil:
			out = append(out, nui.AppMenuItem{Label: plainLabel(it.Label), Sub: drawnMenu(d, it.Submenu)})
		case it.Role == mygo.RoleQuit:
			keys := ""
			if runtime.GOOS == "linux" {
				keys = "Ctrl+Q"
			}
			out = append(out, nui.AppMenuItem{Label: plainLabel(it.Label), Keys: keys, Run: mygo.App.Quit})
		case it.Role != "" || it.Click == nil:
		default:
			click := it.Click
			x := it
			out = append(out, nui.AppMenuItem{Label: plainLabel(it.Label), Keys: accelText(it.Accelerator), Run: func() { click(x, d.win) }})
		}
	}
	if n := len(out); n > 0 && out[n-1].Sep {
		out = out[:n-1]
	}
	return out
}

// plainLabel is a label without its &-mnemonic: "&File" is File,
// "文件(&F)" is 文件.
func plainLabel(s string) string {
	if i := strings.Index(s, "(&"); i >= 0 && strings.HasSuffix(s, ")") {
		return s[:i]
	}
	return strings.Replace(s, "&", "", 1)
}

// accelText is an accelerator as Windows and Linux write it:
// "Alt+CmdOrCtrl+1" is Ctrl+Alt+1.
func accelText(a string) string {
	if a == "" {
		return ""
	}
	parts := strings.Split(a, "+")
	key := parts[len(parts)-1]
	var mods []string
	for _, m := range []struct{ in, out string }{{"CmdOrCtrl", "Ctrl"}, {"Ctrl", "Ctrl"}, {"Alt", "Alt"}, {"Shift", "Shift"}} {
		for _, p := range parts[:len(parts)-1] {
			if p == m.in && !slices.Contains(mods, m.out) {
				mods = append(mods, m.out)
			}
		}
	}
	return strings.Join(append(mods, key), "+")
}

// viewPage is a View menu entry: a page and its ⌥⌘ digit.
type viewPage struct {
	en, zh string
	n      int
	path   string
}

// viewPages are the View menu's pages. The digits are the ones they had
// before the sidebar's Work and Resources groups (0.0.19), so a hand
// that knows ⌥⌘7 for Extensions and ⌥⌘0 for Agent Programs still finds
// them; Routing, new as an entry of its own, takes Rules' former 8.
var viewPages = []viewPage{
	{"Overview", "总览", 1, "/home"},
	{"Reports", "汇报", -1, "/reports"}, // the ten digits are taken
	{"Team Board", "团队看板", 2, "/board"},
	{"Conversations", "对话", 3, "/sessions"},
	{"Plan", "计划", 4, "/plan"},
	{"Deliverables", "交付物", 5, "/deliverables"},
	{"Quotas", "额度", 6, "/quotas"},
	{"Extensions", "扩展", 7, "/library"},
	{"Routing", "路由", 8, "/routing"},
	{"Devices", "设备", 9, "/devices"},
	{"Agent Programs", "Agent 程序", 0, "/agents"},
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

// appMenu is the app's menu bar on macOS; appMenuItems the same menu as
// the top bar's ☰ draws it on Windows and Linux.
var (
	appMenu      *mygo.Menu
	appMenuItems []nui.AppMenuItem
)

// shellVersion is the app's version from mygo.json, or the fallback for
// a plain go build.
func shellVersion() string {
	if v := mygo.App.Version(); v != "" && v != "0.0.0" {
		return v
	}
	return "1.0.0"
}
