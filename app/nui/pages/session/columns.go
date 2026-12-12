package session

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// On the desktop the conversation area is a row of columns, one
// conversation each, as a scrolling window manager lays out windows: ⌘-click
// or "Open beside" opens one to the right of the focused column, ⌘W closes
// the focused one, ⌥⌘← and ⌥⌘→ move the focus. The route is the focused
// column's conversation, so a plain click anywhere replaces it, as before.
// The columns share the area while each has colMin; past that each is
// colMin wide and the row scrolls sideways. One column is the page as it
// always was.

// colMin is a column's least width: the composer's wide layout (520 and
// up). Two columns share a 1440 window (592 each); a third scrolls.
const colMin = 520

// colState is the window's columns: the conversations open, in order, and
// the focused one's index.
type colState struct {
	ids    []string
	focus  int
	loaded bool
	// reveal scrolls the focused column fully into view in the next frame;
	// shown is the conversation the route showed last: a new one (a click
	// in the sidebar, ⌘K, the board) is revealed whichever column it took.
	reveal bool
	shown  string
	waited int // frames the reveal waited for the row's layout
	scroll ui.ScrollState
	// barDrag is how far the pointer has moved on the scroll bar since it
	// was pressed: a press that stayed put is a click on a segment.
	barDrag float32
}

// colPref is the columns as kept between launches.
type colPref struct {
	IDs   []string `json:"ids"`
	Focus int      `json:"focus"`
}

const colKey = "session.columns"

// columnsOf is an App's columns.
func columnsOf(a *nui.App) *colState {
	return nui.StateOf[colState](a, "session.columns", nil)
}

func init() {
	nui.OpenBeside = openBeside
	nui.CloseColumn = closeSideOrColumn
	nui.RevealColumn = func(a *nui.App) { columnsOf(a).reveal = true }
	nui.SessionColumns = func(a *nui.App) bool { return len(columnsOf(a).ids) > 1 }
	nui.OpenSubAgent = openSubAgent // subview.go
}

// sync makes the route's conversation the focused column's: the column
// that has it takes the focus, or it takes the focused column's place.
// The first time, it reads the columns kept, of conversations the
// workspace still has.
func (cs *colState) sync(a *nui.App, id string) {
	cs.load(a)
	if id != cs.shown {
		cs.shown, cs.reveal = id, true
	}
	switch i := slices.Index(cs.ids, id); {
	case i >= 0:
		if i != cs.focus {
			cs.focus, cs.reveal = i, true
		}
	case len(cs.ids) == 0:
		cs.ids, cs.focus = []string{id}, 0
	default:
		cs.ids[cs.focus] = id
	}
	cs.save(a)
}

// load reads the columns kept, once, before anything changes them (a
// sub-agent's record may be opened from another page: openSubAgent).
func (cs *colState) load(a *nui.App) {
	if !cs.loaded {
		cs.loaded = true
		var pr colPref
		if a.LoadPref(colKey, &pr) {
			w := a.Workspace()
			for _, x := range pr.IDs {
				if w == nil || slices.ContainsFunc(w.Agents, func(ag client.Agent) bool { return ag.ID == x }) {
					cs.ids = append(cs.ids, x)
				}
			}
			cs.focus = min(max(pr.Focus, 0), max(len(cs.ids)-1, 0))
		}
	}
}

func (cs *colState) save(a *nui.App) {
	a.SavePref(colKey, colPref{IDs: cs.ids, Focus: cs.focus})
}

// show makes the focused column's conversation the route's: in place of
// the conversation shown, or after the page shown.
func (cs *colState) show(a *nui.App) {
	path := "/session/" + cs.ids[cs.focus]
	if strings.HasPrefix(a.Router.Path(), "/session/") {
		a.Router.Replace(path)
	} else {
		a.Router.Push(path)
	}
}

// openBeside opens id in a column right of the focused one, or focuses the
// column that has it.
func openBeside(a *nui.App, id string) {
	cs := columnsOf(a)
	cs.load(a)
	switch i := slices.Index(cs.ids, id); {
	case i >= 0:
		cs.focus = i
	case len(cs.ids) == 0:
		cs.ids, cs.focus = []string{id}, 0
	default:
		cs.focus++
		cs.ids = slices.Insert(cs.ids, cs.focus, id)
	}
	cs.reveal = true
	cs.save(a)
	cs.show(a)
}

// closeSideOrColumn is ⌘W: the open side panel closes first, then the
// focused column.
func closeSideOrColumn(a *nui.App) bool {
	if pageStateOf(a).side && strings.HasPrefix(a.Router.Path(), "/session/") {
		closeSide(a)
		return true
	}
	return closeColumn(a)
}

// closeColumn closes the focused column, the next one (or the one before)
// taking the focus; false when one column is all there is, or the
// conversations are not shown.
func closeColumn(a *nui.App) bool {
	cs := columnsOf(a)
	if len(cs.ids) < 2 {
		return false
	}
	return closeColumnOf(a, cs.ids[cs.focus])
}

// closeColumnOf closes the column of conversation id (its header's "Close
// this column"); the focus stays where it was, or goes to the next one.
func closeColumnOf(a *nui.App, id string) bool {
	cs := columnsOf(a)
	i := slices.Index(cs.ids, id)
	if i < 0 || len(cs.ids) < 2 || !strings.HasPrefix(a.Router.Path(), "/session/") {
		return false
	}
	cs.ids = slices.Delete(cs.ids, i, i+1)
	if i < cs.focus {
		cs.focus--
	}
	cs.focus = min(cs.focus, len(cs.ids)-1)
	cs.reveal = true
	cs.save(a)
	cs.show(a)
	return true
}

// move focuses the column by steps from the focused one.
func (cs *colState) move(a *nui.App, by int) {
	i := cs.focus + by
	if i < 0 || i >= len(cs.ids) {
		return
	}
	cs.focus, cs.reveal = i, true
	cs.save(a)
	cs.show(a)
}

// colWidth is the columns' width for n of them in area: their share, at
// least colMin. When they overflow, the first one past the edge shows at
// least a quarter of itself (not a sliver that reads as a border): the
// columns narrow a little for it.
func colWidth(area float32, n int) float32 {
	cw := max((area-float32(n-1)*nui.Gap)/float32(n), colMin)
	if float32(n)*cw+float32(n-1)*nui.Gap <= area+1 {
		return cw
	}
	k := float32(int((area + nui.Gap) / (cw + nui.Gap))) // the columns whole in view
	if rest := area - k*(cw+nui.Gap); k >= 1 && rest < cw/4 {
		cw = (area - k*nui.Gap) / (k + .25)
	}
	return cw
}

// revealX is the row's offset that shows column i (cw wide) whole in a
// view area wide, moved as little as can be from x; false when it shows.
func revealX(x, area, cw float32, i int) (float32, bool) {
	left := float32(i) * (cw + nui.Gap)
	switch {
	case left < x:
		return left, true
	case left+cw > x+area:
		return left + cw - area, true
	}
	return x, false
}

// columns lays out the columns of conversations.
func columns(c *ui.Context, p *nui.Page, cs *colState, w *client.Workspace) {
	if c.Shortcut(ui.Cmd, ui.KeyW) { // the menu's ⌘W, where the menu bar does not take it
		closeSideOrColumn(p.App)
	}
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyLeft) {
		cs.move(p.App, -1)
	}
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyRight) {
		cs.move(p.App, 1)
	}
	// ⌃Tab and ⌃⇧Tab go round the columns.
	if n := len(cs.ids); n > 1 && c.Shortcut(ui.Ctrl, ui.KeyTab) {
		cs.move(p.App, (cs.focus+1)%n-cs.focus)
	}
	if n := len(cs.ids); n > 1 && c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab) {
		cs.move(p.App, (cs.focus+n-1)%n-cs.focus)
	}
	if len(cs.ids) < 2 {
		return // closed this frame: the next shows the one left
	}
	row := ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).Gap(nui.Gap).AlignItems(ui.Stretch)
	area := row.LayoutBounds().W
	if area == 0 {
		ww, _ := c.Size()
		area = ww - nui.NavW - 3*nui.InsetPx
	}
	cw := colWidth(area, len(cs.ids))
	over := float32(len(cs.ids))*cw+float32(len(cs.ids)-1)*nui.Gap > area+1
	if cs.reveal {
		// The row's own offset, set at once: the bar reads and sets the
		// same offset, so the two never disagree (the panel's smooth
		// ScrollIntoView, and a glide begun as the route changed, could
		// stop half way and leave the column out of view). A column just
		// opened is not laid out yet: the offset waits for the row to
		// reach it (a few frames at most).
		x, move := revealX(cs.scroll.X, area, cw, cs.focus)
		switch {
		case !move:
			cs.reveal, cs.waited = false, 0
		case x <= cs.scroll.MaxX+1 || cs.waited >= 10:
			cs.scroll.X = x
			cs.reveal, cs.waited = false, 0
		default:
			cs.waited++
		}
	}
	row.Children(func() {
		// A sideways wheel or swipe scrolls the row (nui.Sideways).
		// The bar under the row (colBar) is its one scroll bar: the toolkit's
		// own thin bar above it showed the same thing twice.
		sc := nui.ScrollX(c, &cs.scroll).Scrollbars(false).Grow(1).MinWidth(0).Gap(nui.Gap).AlignItems(ui.Stretch)
		sc.Children(func() {
			// A column's ⋯ may close one while they are built.
			for i, id := range slices.Clone(cs.ids) {
				convColumn(c.Key(id), p, cs, i, id, cw, w)
			}
		})
		if over {
			colBar(c, p, cs, w, area)
		}
	})
}

// convColumn is one conversation of the row, cw wide: the page's header and
// conversation in a panel. The focused one's header is marked, and has the
// page's keys; a press in another focuses it.
func convColumn(c *ui.Context, p *nui.Page, cs *colState, i int, id string, cw float32, w *client.Workspace) {
	focused := i == cs.focus
	q := *p // the column's own page: its conversation
	q.Rest = id
	if _, _, ok := parseSubColumn(id); ok {
		// A sub-agent's read-only record (subview.go): no composer.
		panel := nui.Panel(c).Width(cw).Shrink(0)
		panel.Children(func() { subRecord(c, &q, id, w) })
		if j := slices.Index(cs.ids, id); !focused && j >= 0 && panel.PressedInside() {
			cs.focus, cs.reveal = j, true
			cs.save(p.App)
			cs.show(p.App)
		}
		return
	}
	d := loadDetail(&q, id)
	panel := nui.Panel(c).Width(cw).Shrink(0)
	var st *state
	panel.Children(func() {
		switch {
		case !d.Ready:
			nui.Loading(c)
			return
		case d.Value == nil:
			nui.Empty(c, nui.T("Conversation not found"), nil)
			return
		}
		st = stateOf(p.App, id)
		shown(c, &q, st, d.Value, w, focused)
		// The changes and the side question go over the conversation: a
		// column has no room beside it. The focused column's show.
		st.sideFly = pageStateOf(p.App).side && focused && !bare(d.Value.Agent)
		st.btwFly = st.btw.open
		st.head.col = "other"
		if focused {
			st.head.col = "focused"
		}
		header(c, &q, st, d.Value, w)
		conversation(c, &q, st, d.Value, w, panel)
	})
	if j := slices.Index(cs.ids, id); !focused && j >= 0 && panel.PressedInside() {
		cs.focus, cs.reveal = j, true
		cs.save(p.App)
		cs.show(p.App)
	}
	if st != nil {
		overlays(c, &q, st, d.Value, w)
		if focused {
			closeSideOnEscape(c, &q, st, d.Value)
			stopOnEscape(c, &q, st, d.Value)
		}
	}
}
