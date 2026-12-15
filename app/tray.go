//go:build !ios && !android && !js

package main

import (
	_ "embed"
	"fmt"
	"log"
	"paddock/app/nui"
	"runtime"
	"sync/atomic"

	"github.com/egoist/mygo"
)

// The icon in the macOS menu bar and the Windows / Linux notification
// area: what the team is doing at a glance, approvals waiting (the count
// beside the icon on macOS), and the way back to the window, which ⌘W
// only hides.

//go:embed resources/tray.png
var trayIcon []byte

// trayTemplate is the mark alone, in the image's alpha: macOS draws a
// template by its alpha only, in the menu bar's own colour, and the
// notification areas' icon (the mark on a white tile) showed there as a
// blank tile.
//
//go:embed resources/tray_template.png
var trayTemplate []byte

func (d *desktopShell) startTray() {
	icon, template := trayIcon, false
	if runtime.GOOS == "darwin" {
		icon, template = trayTemplate, true
	}
	t, err := mygo.NewTray(mygo.TrayOptions{ID: "paddock", Icon: icon, IconIsTemplate: template, ToolTip: "Paddock"})
	if err != nil {
		log.Printf("tray: %v", err)
		return
	}
	last := ""
	refresh := func() {
		w := data.cached()
		running, waiting, approvals := trayCounts(w)
		key := fmt.Sprint(running, waiting, approvals, uiLanguage())
		if key == last {
			return
		}
		last = key
		title := ""
		if approvals > 0 {
			title = fmt.Sprint(approvals)
		}
		t.SetTitle(title)
		t.SetToolTip(fmt.Sprintf(tr("Paddock: %d running, %d waiting", "Paddock：%d 个进行中，%d 个等待"), running, waiting))
		t.SetMenu(d.trayMenu(running, waiting, approvals))
	}
	refresh()
	trayWatch(mygo.RunOnMain, refresh)
}

// trayWatch has refresh run (on the main thread, through onMain) after
// the workspace, the settings (the language) or the source changes: the
// tray follows the changes rather than a timer, and a quiet app wakes for
// nothing. A conversation's own changes (EventSession, many a second
// while a reply streams) change no count. Changes that come while a
// refresh waits fold into it.
func trayWatch(onMain func(func()), refresh func()) (stop func()) {
	var queued atomic.Bool
	return nuiBackend{}.Subscribe(func(e nui.Event) {
		if e.Kind == nui.EventSession || queued.Swap(true) {
			return
		}
		go onMain(func() {
			queued.Store(false)
			refresh()
		})
	})
}

func (d *desktopShell) trayMenu(running, waiting, approvals int) *mygo.Menu {
	show := func(path string) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) {
			d.win.Show()
			d.win.Focus()
			if path != "" {
				d.go_(path)
			}
		}
	}
	appr := tr("Needs you", "需要你")
	if approvals > 0 {
		appr = fmt.Sprintf(tr("Needs you (%d)", "需要你（%d）"), approvals)
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: fmt.Sprintf(tr("%d running · %d waiting", "%d 个进行中 · %d 个等待"), running, waiting), Disabled: true},
		mygo.Separator(),
		{Label: tr("Show Paddock", "显示 Paddock"), Click: show("")},
		{Label: appr, Click: show(nui.NeedsYouPath)},
		{Label: tr("Open Shell", "打开终端"), Click: func(*mygo.MenuItem, *mygo.Window) {
			d.win.Show()
			d.win.Focus()
			d.openTerminal("")
		}},
		{Label: tr("Settings…", "设置…"), Click: show("/settings")},
		mygo.Separator(),
		loginMenuItem(),
		{Role: mygo.RoleQuit, Label: tr("Quit Paddock", "退出 Paddock")},
	})
}

// loginMenuItem turns opening at login on and off: the app then starts
// with its window closed (startsInBackground), so the Hub and this
// machine's agents are there after a restart.
func loginMenuItem() *mygo.MenuItem {
	return &mygo.MenuItem{Type: mygo.MenuItemCheckbox, Label: tr("Open at Login", "登录时打开"), Checked: mygo.App.OpenAtLogin(),
		Click: func(*mygo.MenuItem, *mygo.Window) {
			if err := mygo.App.SetOpenAtLogin(!mygo.App.OpenAtLogin()); err != nil {
				log.Printf("open at login: %v", err)
			}
		}}
}
