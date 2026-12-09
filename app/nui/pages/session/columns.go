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

// colMin is a column's least width. Its header and composer take their
// narrow layouts there (under 600 and 520); 460 lets two columns share a
// 1440 window beside the tree.
const colMin = 460

// colState is the window's columns: the conversations open, in order, and
// the focused one's index.
type colState struct {
	ids    []string
	focus  int
	loaded bool
	// reveal scrolls the focused column fully into view in the next frame.
	reveal bool
	scroll ui.ScrollState
}

// colPref is the columns as kept between launches.
type colPref struct {
	IDs   []string `json:"ids"`
	Focus int      `json:"focus"`
}

const colKey = "session.columns"

var colsByApp = map[*nui.App]*colState{}

// columnsOf is an App's columns.
func columnsOf(a *nui.App) *colState {
	cs := colsByApp[a]
	if cs == nil {
		cs = &colState{}
		colsByApp[a] = cs
	}
	return cs
}

func init() {
	nui.OpenBeside = openBeside
	nui.CloseColumn = closeColumn
}

// sync makes the route's conversation the focused column's: the column
// that has it takes the focus, or it takes the focused column's place.
// The first time, it reads the columns kept, of conversations the
// workspace still has.
func (cs *colState) sync(a *nui.App, id string) {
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

// closeColumn closes the focused column, the next one (or the one before)
// taking the focus; false when one column is all there is, or the
// conversations are not shown.
func closeColumn(a *nui.App) bool {
	cs := columnsOf(a)
	if len(cs.ids) < 2 || !strings.HasPrefix(a.Router.Path(), "/session/") {
		return false
	}
	cs.ids = slices.Delete(cs.ids, cs.focus, cs.focus+1)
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

// columns lays out the tree column of the focused conversation and the
// columns beside it.
func columns(c *ui.Context, p *nui.Page, cs *colState, w *client.Workspace) {
	if c.Shortcut(ui.Cmd, ui.KeyW) { // the menu's ⌘W, where the menu bar does not take it
		closeColumn(p.App)
	}
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyLeft) {
		cs.move(p.App, -1)
	}
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyRight) {
		cs.move(p.App, 1)
	}
	if len(cs.ids) < 2 {
		return // closed this frame: the next shows the one left
	}
	fd := loadDetail(p, cs.ids[cs.focus])
	row := ui.Row(c).Grow(1).Gap(nui.Gap).MinHeight(0).AlignItems(ui.Stretch)
	space := row.LayoutBounds().W
	ww, _ := c.Size()
	if space == 0 {
		space = ww - nui.NavW - 3*nui.InsetPx
	}
	bp := nui.BPOf(ww)
	tw := float32(treeW)
	if bp != nui.BPW {
		tw = 208
	}
	if treeRail {
		tw = railW
	}
	treeOn := bp >= nui.BPS && fd.Value != nil && !bare(fd.Value.Agent) && space-tw-nui.Gap >= colMin
	area := space
	if treeOn {
		area -= tw + nui.Gap
	}
	n := float32(len(cs.ids))
	cw := max((area-(n-1)*nui.Gap)/n, colMin)
	row.Children(func() {
		if treeOn {
			treePanel(c, p, fd.Value, w, tw)
		}
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Gap(nui.Gap).AlignItems(ui.Stretch).TrackScroll(&cs.scroll).Children(func() {
			for i, id := range cs.ids {
				convColumn(c.Key(id), p, cs, i, cw, !treeOn, w)
			}
		})
	})
	if sessionID(p) == cs.ids[cs.focus] {
		// Shown on the route's page: a focus moved this frame shows on
		// the next route's, this one's going away.
		cs.reveal = false
	}
}

// convColumn is one conversation of the row, cw wide: the page's header and
// conversation in a panel. The focused one's header is marked, and has the
// page's keys; a press in another focuses it.
func convColumn(c *ui.Context, p *nui.Page, cs *colState, i int, cw float32, treeBtn bool, w *client.Workspace) {
	id := cs.ids[i]
	focused := i == cs.focus
	q := *p // the column's own page: its conversation
	q.Rest = id
	d := loadDetail(&q, id)
	panel := nui.Panel(c).Width(cw).Shrink(0)
	if focused && cs.reveal {
		panel.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &ui.Smooth})
	}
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
		st = stateOf(id)
		shown(c, &q, st, d.Value, w, focused)
		bareOne := bare(d.Value.Agent)
		// The changes and the side question go over the conversation: a
		// column has no room beside it. The focused column's show.
		st.sideFly = side && focused && !bareOne
		st.btwFly = st.btw.open
		if !focused {
			st.treeFly = false
		}
		st.head.col = "other"
		if focused {
			st.head.col = "focused"
		}
		header(c, &q, st, d.Value, w, treeBtn && !bareOne)
		conversation(c, &q, st, d.Value, w)
	})
	if !focused && panel.PressedInside() {
		cs.focus = i
		cs.save(p.App)
		cs.show(p.App)
	}
	if st != nil {
		overlays(c, &q, st, d.Value, w)
		if focused {
			stopOnEscape(c, &q, st, d.Value)
		}
	}
}
