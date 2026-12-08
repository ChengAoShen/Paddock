package nui

import "github.com/egoist/mygo/ui"

// dockH is the terminal panel's height while the app runs; dockDrag is a
// resize under way.
var (
	dockH    float32 = 300
	dockDrag dragState
	// dockFocused: a terminal of the panel has the keyboard (as of the
	// last frame), so ⌘W closes its tab rather than the window.
	dockFocused bool
)

// DockFocused reports whether a terminal of the panel has the keyboard.
func DockFocused() bool { return dockFocused }

type dragState struct {
	on     bool
	y0, h0 float32
}

// terminalDock is the terminal panel under the page: a strip of tabs over
// the terminal shown, its top edge dragged to resize. Minimized it is a
// slim bar that opens it again; with no terminals it is not there.
func (a *App) terminalDock(c *ui.Context, td TerminalDock) {
	tabs := td.DockTabs()
	dockFocused = false
	if len(tabs) == 0 {
		return
	}
	k := Tok(c)
	open := td.DockOpen()
	_, winH := c.Size()
	h := min(max(dockH, 140), winH*0.75)
	p := Panel(c).Shrink(0).Gap(0)
	if open {
		p.Height(h)
	}
	p.Children(func() {
		if open {
			// The top edge resizes. The edge moves with the pointer, so
			// the drag is measured in the window, from where it began.
			grip := ui.Box(c).Height(8).Shrink(0).Cursor(ui.CursorResizeRow).Label(T("Resize"))
			grip.Children(func() {
				ui.Box(c).Width(36).Height(3).Radius(2).Margin(3, 0, 0, 0).AlignSelf(ui.Center).Background(k.Text3.Alpha(.35))
			})
			if grip.Pressed() {
				_, py, _ := grip.PointerPosition()
				gy := grip.Bounds().Y + py
				if !dockDrag.on {
					dockDrag = dragState{on: true, y0: gy, h0: h}
				}
				dockH = min(max(dockDrag.h0-(gy-dockDrag.y0), 140), winH*0.75)
			} else {
				dockDrag.on = false
			}
		}
		ui.Row(c).Height(34).Padding(0, 6, 0, 10).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			Icon(c, "terminal", 13).TextColor(k.Text3)
			ui.Row(c).Gap(2).Grow(1).MinWidth(0).Clip().Children(func() {
				for _, t := range tabs {
					t := t
					on := t.Active && open
					tab := ui.ButtonBase(c.Key("t:"+t.ID)).Height(26).Padding(0, 4, 0, 10).Gap(4).Radius(RItem).MaxWidth(240).Label(t.Title)
					if t.Popped {
						tab.Tooltip(T("In its own window"))
					}
					if on {
						tab.Background(k.Well)
					} else if tab.Hovered() {
						tab.Background(k.Hover)
					}
					tab.Children(func() {
						col := k.Text2
						if on {
							col = k.Text
						}
						if t.Popped {
							col = k.Text3
							Icon(c, "open", 11).TextColor(k.Text3)
						}
						ui.Text(c, t.Title).FontSize(FSSm).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
						x := ui.ButtonBase(c).Size(18, 18).Radius(4).Center().TextColor(k.Text3).Label(T("Close")).Tooltip(T("Close"))
						if x.Hovered() {
							x.Background(k.Hover)
						}
						x.Children(func() { Icon(c, "xmark", 10) })
						if x.Clicked() {
							td.CloseDockTab(t.ID)
						}
					})
					if tab.Clicked() {
						td.SelectDockTab(t.ID)
					}
				}
				nb := ui.ButtonBase(c).Size(24, 24).Radius(RItem).Center().TextColor(k.Text3).Label(T("New shell")).Tooltip(T("New shell"))
				nb.Children(func() { Icon(c, "plus", 12) })
				if nb.Clicked() {
					td.NewDockShell()
				}
			})
			if open {
				for _, t := range tabs {
					if t.Active {
						id := t.ID
						if IconBtn(c, "open", T("Open in its own window"), 14).Clicked() {
							td.PopOutDockTab(id)
						}
					}
				}
			}
			icon, label := "chevron.down", T("Minimize")
			if !open {
				icon, label = "chevron.up", T("Show terminals")
			}
			if IconBtn(c, icon, label, 14).Clicked() {
				td.SetDockOpen(!open)
			}
		})
		if open {
			area := ui.Column(c).Grow(1).MinHeight(0).Radius(8).Clip().Margin(0, 6, 6, 6).Background(ui.Hex("#18181b"))
			dockFocused = area.FocusWithin()
			area.Children(func() {
				for _, t := range tabs {
					if t.Active {
						ui.Column(c.Key("v:" + t.ID)).Grow(1).MinHeight(0).Children(func() { td.DockView(c, t.ID) })
					}
				}
			})
		}
	})
}
