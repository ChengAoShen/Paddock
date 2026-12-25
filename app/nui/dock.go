package nui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// dockH is the terminal panel's height while the app runs.
)

// dockFocused: a terminal of the panel has the keyboard, so ⌘W closes its
// tab rather than the window.
var dockFocused bool

// DockFocused reports whether a terminal of the panel has the keyboard.
func DockFocused() bool { return dockFocused }

// dockLook is the height the panel was dragged to, for as long as the App
// lasts.
type dockLook struct{ h *ui.Signal[float32] }

// terminalDock is the terminal panel under the page: a strip of tabs over
// the terminal shown, its top edge dragged to resize. Minimized it is a
// slim bar that opens it again; with no terminals it is not there.
func (a *App) terminalDock(td TerminalDock) {
	k := Tok()
	size := ui.Current().Size()
	look := StateOf(a, "dock", func() *dockLook { return &dockLook{ui.NewSignal[float32](300)} })
	bound := func(h float32) float32 { return min(max(h, 140), size.Get().Height*0.75) }
	active := func() string {
		for _, t := range td.DockTabs() {
			if t.Active && td.DockOpen() {
				return t.ID
			}
		}
		return ""
	}
	ui.Show(func() bool { return len(td.DockTabs()) > 0 }, func() {
		Panel().Style(s.NoShrink(true)).Children(func() {
			ui.Show(td.DockOpen, func() {
				// The top edge resizes.
				var from, was float32
				ui.ButtonBase().Style(s.Height(8), s.NoShrink(true), s.Cursor(s.CursorResizeRow)).Label(T("Resize the terminal panel")).Children(func() {
					ui.Box().Style(s.Width(36), s.Height(3), s.Radius(2), s.Margin(3, 0, 0, 0), s.AlignSelf(s.Center), s.Background(k.Text3.Alpha(.35)))
				}).OnPointer(func(ev ui.PointerEvent) {
					switch ev.Kind {
					case ui.PointerPress:
						from, was = ev.Window.Y, bound(look.h.Peek())
					case ui.PointerMove:
						look.h.Set(bound(was - (ev.Window.Y - from)))
					}
				})
			})
			ui.Row().Style(s.Height(34), s.Padding(0, 6, 0, 10), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				Icon("terminal", 13).Style(s.TextColor(k.Text3))
				ui.Row().Style(s.Gap(2), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
					ui.For(td.DockTabs, func(t DockTab) string { return t.ID }, func(t DockTab) { dockTab(td, t, func() bool { return active() == t.ID }) })
					ui.ButtonBase().Style(s.Width(24), s.Height(24), s.Radius(RItem), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text3)).Label(T("New shell")).Tooltip(T("New shell")).
						Children(func() { Icon("plus", 12) }).OnClick(td.NewDockShell)
				})
				ui.Show(func() bool { return active() != "" }, func() {
					IconBtn("open", T("Open in its own window"), 14).OnClick(func() { td.PopOutDockTab(active()) })
				})
				IconBtn(func() string {
					if td.DockOpen() {
						return "chevron.down"
					}
					return "chevron.up"
				}, func() string {
					if td.DockOpen() {
						return T("Minimize")
					}
					return T("Show terminals")
				}, 14).OnClick(func() { td.SetDockOpen(!td.DockOpen()) })
			})
			ui.Show(td.DockOpen, func() {
				// The panel's height less its grip and its strip.
				area := ui.Column().Style(s.Height(func() float32 { return bound(look.h.Get()) - 8 - 34 - 6 - 2 }), s.Radius(8), s.Overflow(s.Clip), s.Margin(0, 6, 6, 6), s.Background(s.Hex("#18181b")))
				ui.Watch(area.FocusWithin, func(on, _ bool) { dockFocused = on })
				ui.OnCleanup(func() { dockFocused = false })
				area.Children(func() {
					ui.DynamicOn(active, func(id string) {
						if id != "" {
							ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() { td.DockView(id) })
						}
					})
				})
			})
		})
	})
}

func dockTab(td TerminalDock, t DockTab, on func() bool) {
	k := Tok()
	tab := ui.ButtonBase().Style(s.Height(26), s.Padding(0, 4, 0, 10), s.Gap(4), s.Radius(RItem), s.MaxWidth(240), s.TextColor(k.Text2), s.Hover(s.Background(k.Hover)),
		s.When(on, s.TextColor(k.Text), s.Background(k.Well), s.Hover(s.Background(k.Well)))).Label(t.Title)
	if t.Popped {
		tab.Tooltip(T("In its own window")).Style(s.TextColor(k.Text3))
	}
	tab.Children(func() {
		if t.Popped {
			Icon("open", 11)
		}
		ui.Text(t.Title).Style(s.FontSize(FSSm), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.ButtonBase().Style(s.Width(18), s.Height(18), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text3), s.Hover(s.Background(k.Hover))).Label(T("Close")).Tooltip(T("Close")).
			Children(func() { Icon("xmark", 10) }).OnClick(func() { td.CloseDockTab(t.ID) })
	}).OnClick(func() { td.SelectDockTab(t.ID) })
}
