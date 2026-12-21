package nui

import (
	"github.com/egoist/mygo/ui"
)

// A phone's sheets close with a swipe down, as the system's do: the bar at
// their top drew a handle that nothing took. The top of each sheet (the
// dialogs PhoneSheet makes, and the drawn menus phoneMenuSheet makes) is a
// handle over the panel's edge: the panel follows the finger down, and
// past gripClose, or flung down, the sheet closes; short of it, it goes
// back. What scrolls in the sheet keeps its own drags: only the top edge
// is the handle.

const (
	gripH     = 20  // the handle's height, over the panel's top edge (above a menu's first row)
	gripClose = 90  // how far down a drag closes the sheet
	gripFling = 700 // how fast down (pt/s) a shorter drag still closes it
)

type gripState struct {
	y, vy  float32 // how far down the panel is, and how fast it went
	moving bool
}

// sheetCloser is what closes the dialog GuardDialog is building, nil when
// it may not close now (Busy, Locked) or none is being built.
var sheetCloser func()

// menuClose asks the drawn menu shown to close (menuCloser does it).
var menuClose bool

// SheetGrip makes the top edge of a phone sheet's panel the handle that
// closes it with close (nil: the panel follows but goes back).
func SheetGrip(c *ui.Context, panel ui.Element, close func()) {
	ww, _ := c.Size()
	zone := ui.Box(c).AttachTo(panel, ui.AnchorTopStart, ui.AnchorTopStart).Width(ww).Height(gripH).Label(T("Drag down to close"))
	st := ui.Local(zone, "sheet-grip", func() gripState { return gripState{} })
	if _, dy, ok := zone.Dragged(); ok {
		if dy != 0 {
			st.moving = true
			st.y = max(0, st.y+dy)
			_, st.vy = zone.DragVelocity()
		}
	} else if st.moving {
		far, fast := st.y > gripClose, st.vy > gripFling && st.y > 12
		*st = gripState{}
		if (far || fast) && close != nil {
			close()
		}
		c.Invalidate()
	}
	if st.y > 0 {
		panel.Translate(0, st.y)
	}
}

// menuCloser closes the drawn menu a swipe let go of: a menu button of its
// own with nothing in it opens, which closes the menu shown (a window
// shows one), and closes itself at once, having no items. The toolkit
// gives no other way to close a menu from inside it.
func menuCloser(c *ui.Context) {
	open := menuClose
	b := ui.Box(c).Size(0, 0).Opacity(0).Shrink(0)
	b.PopoverMenuButton(func(*ui.Menu) {}, ui.PopoverMenuButtonOptions{Open: &open})
	if menuClose {
		menuClose = false
		c.Invalidate()
	}
}
