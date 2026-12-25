package main

import (
	"context"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Terminals open as tabs of a panel docked at the bottom of the main
// window (nui.TerminalDock); a tab can pop out into a window of its own.

// present docks tw as key's tab, shows it and starts its terminal.
func (d *desktopShell) present(key, title string, tw *termWindow, spec termSpec, local []string) {
	tw.key, tw.title = key, title
	if tw.status == "" {
		tw.status = tr("Connecting…", "正在连接…")
	}
	tw.shown = ui.NewSignal(termShown{status: tw.status})
	d.mu.Lock()
	d.terms[key] = tw
	d.dock = append(d.dock, key)
	d.dockActive, d.dockOpen = key, true
	d.mu.Unlock()
	d.changed()
	go tw.run(spec, local)
}

// show brings tw forward: its window, or its tab of the panel.
func (d *desktopShell) show(tw *termWindow) {
	if tw.win != nil {
		tw.win.Show()
		tw.win.Focus()
		return
	}
	d.mu.Lock()
	d.dockActive, d.dockOpen = tw.key, true
	d.mu.Unlock()
	d.changed()
}

// closeTerm closes tw for good: its terminal (one of the Hub's keeps
// running), its tab or window.
func (d *desktopShell) closeTerm(tw *termWindow) {
	d.backToConversation(tw.key)
	tw.mu.Lock()
	tw.closed = true
	term := tw.term
	tw.mu.Unlock()
	if term != nil {
		term.Close()
	}
	d.mu.Lock()
	if d.terms[tw.key] == tw {
		delete(d.terms, tw.key)
	}
	d.popped = slices.DeleteFunc(d.popped, func(k string) bool { return k == tw.key })
	if i := slices.Index(d.dock, tw.key); i >= 0 {
		d.dock = slices.Delete(d.dock, i, i+1)
		if d.dockActive == tw.key {
			d.dockActive = ""
			if len(d.dock) > 0 {
				d.dockActive = d.dock[min(i, len(d.dock)-1)]
			}
		}
	}
	win := tw.win
	d.mu.Unlock()
	if win != nil {
		tw.win = nil
		win.Close()
	}
	tw.closeOnce.Do(func() {
		if tw.onClose != nil {
			go tw.onClose()
		}
	})
	d.changed()
}

// popOut moves a tab into a window of its own.
func (d *desktopShell) popOut(tw *termWindow) {
	d.mu.Lock()
	if i := slices.Index(d.dock, tw.key); i >= 0 {
		d.dock = slices.Delete(d.dock, i, i+1)
		if d.dockActive == tw.key {
			d.dockActive = ""
			if len(d.dock) > 0 {
				d.dockActive = d.dock[min(i, len(d.dock)-1)]
			}
		}
	}
	d.mu.Unlock()
	win := mygo.NewWindow(mygo.WindowOptions{
		Title: tw.title, Width: 960, Height: 600, MinWidth: 480, MinHeight: 300,
		BackgroundColor: "#18181b",
		Content:         ui.View(tw.windowView),
	})
	tw.win = win
	d.mu.Lock()
	d.popped = append(d.popped, tw.key)
	d.mu.Unlock()
	win.OnClose(func(*mygo.CloseEvent) {
		if tw.win == win {
			tw.win = nil
			d.closeTerm(tw)
		}
	})
	d.changed()
}

// dockBack moves a popped-out terminal back into the panel.
func (d *desktopShell) dockBack(tw *termWindow) {
	win := tw.win
	if win == nil {
		return
	}
	tw.win = nil // its window closes without closing the terminal
	d.mu.Lock()
	d.popped = slices.DeleteFunc(d.popped, func(k string) bool { return k == tw.key })
	d.dock = append(d.dock, tw.key)
	d.dockActive, d.dockOpen = tw.key, true
	d.mu.Unlock()
	win.Close()
	d.changed()
}

// closeKey is ⌘W: the focused terminal tab of the panel, else the window
// in front. The main window hides (the Dock icon shows it again), the
// app staying open with its Hub.
func (d *desktopShell) closeKey(w *mygo.Window) {
	if w == nil {
		return
	}
	if w != d.win {
		w.Close()
		return
	}
	if nui.DockFocused() {
		d.mu.Lock()
		tw := d.terms[d.dockActive]
		d.mu.Unlock()
		if tw != nil {
			d.closeTerm(tw)
			return
		}
	}
	// The focused conversation column, while there are several (the menu
	// runs on the main thread, as the frames do).
	if a := nuiApp; a != nil && nui.CloseColumn != nil && nui.CloseColumn(a) {
		a.Update(func() {})
		return
	}
	hideWindow(w)
}

// hideWindow hides w. A window in full screen first leaves it: hiding it
// there leaves its own empty Space, a black screen with nothing to click.
// Leaving is animated, so the hide waits for the window's own report that
// it left (and for three seconds at most, should the report not come).
func hideWindow(w *mygo.Window) {
	if !w.IsFullScreen() {
		w.Hide()
		return
	}
	var once sync.Once
	hide := func() { once.Do(w.Hide) }
	var off func()
	off = w.OnLeaveFullScreen(func() {
		off()
		hide()
	})
	time.AfterFunc(3*time.Second, hide)
	w.SetFullScreen(false)
}

// changed shows the terminals as they are now in the panel.
func (d *desktopShell) changed() {
	if d.update != nil {
		d.update(func() { d.rev.Set(d.rev.Peek() + 1) })
	}
}

// ── nui.TerminalDock ───────────────────────────────────────

func (nuiBackend) DockTabs() []nui.DockTab {
	d := desktop
	if d == nil {
		return nil
	}
	d.rev.Get()
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]nui.DockTab, 0, len(d.dock))
	for _, k := range d.dock {
		if tw := d.terms[k]; tw != nil {
			out = append(out, nui.DockTab{ID: k, Title: tw.title, Active: k == d.dockActive})
		}
	}
	// The ones popped out into windows of their own, after.
	for _, k := range d.popped {
		if tw := d.terms[k]; tw != nil && tw.win != nil {
			out = append(out, nui.DockTab{ID: k, Title: tw.title, Popped: true})
		}
	}
	return out
}

func (nuiBackend) DockOpen() bool {
	if desktop == nil {
		return false
	}
	desktop.rev.Get()
	desktop.mu.Lock()
	defer desktop.mu.Unlock()
	return desktop.dockOpen && len(desktop.dock) > 0
}

func (nuiBackend) SetDockOpen(open bool) {
	if d := desktop; d != nil {
		d.mu.Lock()
		d.dockOpen = open
		d.mu.Unlock()
		d.changed()
	}
}

func (nuiBackend) SelectDockTab(id string) {
	if d := desktop; d != nil {
		d.mu.Lock()
		tw := d.terms[id]
		d.mu.Unlock()
		if tw != nil && tw.win != nil {
			mygo.RunOnMain(func() { d.show(tw) })
			return
		}
		d.mu.Lock()
		d.dockActive, d.dockOpen = id, true
		d.mu.Unlock()
		d.changed()
	}
}

func (nuiBackend) DockView(id string) {
	d := desktop
	if d == nil {
		return
	}
	d.mu.Lock()
	tw := d.terms[id]
	d.mu.Unlock()
	if tw != nil && tw.win == nil {
		tw.body()
	}
}

func (nuiBackend) CloseDockTab(id string) {
	dockDo(id, func(d *desktopShell, tw *termWindow) { d.closeTerm(tw) })
}
func (nuiBackend) PopOutDockTab(id string) {
	dockDo(id, func(d *desktopShell, tw *termWindow) { d.popOut(tw) })
}

// NewDockShell opens one more plain shell in the panel.
func (nuiBackend) NewDockShell() {
	if desktop != nil {
		mygo.RunOnMain(func() { desktop.openSessionTerminal("", "") })
	}
}

func dockDo(id string, fn func(*desktopShell, *termWindow)) {
	d := desktop
	if d == nil {
		return
	}
	d.mu.Lock()
	tw := d.terms[id]
	d.mu.Unlock()
	if tw != nil {
		mygo.RunOnMain(func() { fn(d, tw) })
	}
}

var _ nui.TerminalDock = nuiBackend{}

// backToConversation switches a session whose agent terminal closes back
// to conversation mode, when it is in terminal mode: with its terminal
// gone there is nothing else to talk to it through.
func (d *desktopShell) backToConversation(key string) {
	id, ok := strings.CutSuffix(key, "/agent")
	w := data.cached()
	if !ok || id == "" || w == nil {
		return
	}
	for _, a := range w.Agents {
		if a.ID != id || a.View != client.ViewTerminal {
			continue
		}
		v, ok := data.source().(client.SessionAPI)
		if !ok {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := v.SetView(ctx, id, client.ViewConversation); err != nil {
				log.Printf("terminal: back to conversation: %v", err)
			}
			data.refreshSoon()
		}()
		return
	}
}
