package session

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
// the focused one's index while the conversations are not shown (the route
// says it when they are).
type colState struct {
	ids    *ui.Signal[[]string]
	focus  int
	loaded bool
	// reveal scrolls the focused column fully into view: counted, as each
	// ask is one.
	reveal *ui.Signal[int]
	scroll *ui.ScrollState
}

// colPref is the columns as kept between launches.
type colPref struct {
	IDs   []string `json:"ids"`
	Focus int      `json:"focus"`
}

const colKey = "session.columns"

// columnsOf is an App's columns.
func columnsOf(a *nui.App) *colState {
	return nui.StateOf(a, "session.columns", func() *colState {
		return &colState{ids: ui.NewSignalFunc([]string(nil), slices.Equal), reveal: ui.NewSignal(0), scroll: ui.NewScrollState()}
	})
}

func init() {
	nui.OpenBeside = openBeside
	nui.CloseColumn = closeSideOrColumn
	nui.RevealColumn = func(a *nui.App) { columnsOf(a).show(a) }
	nui.SessionColumns = func(a *nui.App) bool { return len(columnsOf(a).ids.Peek()) > 1 }
	nui.OpenSubAgent = openSubAgent // subview.go
}

// sync takes the route's conversation.
func (cs *colState) sync(a *nui.App, id string) {
	cs.load(a)
	ids, focus := withColumn(cs.ids.Peek(), cs.focus, id)
	cs.focus = focus
	cs.ids.Set(ids)
	cs.save(a)
	cs.show(a)
}

// load reads the columns kept, once, before anything changes them (a
// sub-agent's record may be opened from another page: openSubAgent): those
// of conversations the workspace still has.
func (cs *colState) load(a *nui.App) {
	if cs.loaded {
		return
	}
	cs.loaded = true
	var pr colPref
	if a.LoadPref(colKey, &pr) {
		w := a.Workspace()
		ids := slices.DeleteFunc(slices.Clone(pr.IDs), func(x string) bool {
			_, ok := agentOf(w, x)
			return w != nil && !ok
		})
		cs.ids.Set(ids)
		cs.focus = min(max(pr.Focus, 0), max(len(ids)-1, 0))
	}
}

func (cs *colState) save(a *nui.App) {
	a.SavePref(colKey, colPref{IDs: cs.ids.Peek(), Focus: cs.focus})
}

func (cs *colState) show(*nui.App) { cs.reveal.Update(func(n int) int { return n + 1 }) }

// openBeside opens id in a column right of the focused one, or focuses the
// column that has it.
func openBeside(a *nui.App, id string) {
	cs := columnsOf(a)
	cs.load(a)
	ids, focus := cs.ids.Peek(), cs.focus
	switch i := slices.Index(ids, id); {
	case i >= 0:
		focus = i
	case len(ids) == 0:
		ids, focus = []string{id}, 0
	default:
		focus++
		ids = slices.Insert(slices.Clone(ids), focus, id)
	}
	cs.set(a, ids, focus)
}

// closeSideOrColumn is ⌘W: the open side panel closes first, then the
// focused column.
func closeSideOrColumn(a *nui.App) bool {
	if panelsOf(a).side.Peek() != "" && onSessions(a) {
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
	if ids := cs.ids.Peek(); len(ids) > 1 {
		return closeColumnOf(a, ids[cs.focus])
	}
	return false
}

// closeColumnOf closes the column of conversation id (its header's "Close
// this column"); the focus stays where it was, or goes to the next one.
func closeColumnOf(a *nui.App, id string) bool {
	cs := columnsOf(a)
	ids, focus := cs.ids.Peek(), cs.focus
	i := slices.Index(ids, id)
	if i < 0 || len(ids) < 2 || !onSessions(a) {
		return false
	}
	ids = slices.Delete(slices.Clone(ids), i, i+1)
	if i < focus {
		focus--
	}
	cs.set(a, ids, min(focus, len(ids)-1))
	return true
}

// move focuses the column by steps from the focused one; around, past
// either end.
func (cs *colState) move(a *nui.App, by int, around bool) {
	ids := cs.ids.Peek()
	n, i := len(ids), cs.focus+by
	if around && n > 0 {
		i = (i + n) % n
	}
	if i >= 0 && i < n {
		cs.set(a, ids, i)
	}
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

// columns shows the conversations: one, the page as it always was, or
// several in a row that scrolls sideways past their least width.
func columns(p *nui.Page) {
	cs, app := columnsOf(p.App), p.App
	v := &colView{p: p, cs: cs}
	own := sessionID(p)
	v.here = ui.NewMemo(func() string {
		rest, ok := strings.CutPrefix(app.Router.Path(), "/session/")
		if !ok || !p.Route.Active() {
			return ""
		}
		id, _, _ := strings.Cut(rest, "/")
		return id
	})
	ui.Watch(v.here.Get, func(id, _ string) {
		if id != "" {
			cs.sync(app, id)
		}
	})
	last := []string{own}
	v.ids = ui.NewMemoFunc(func() []string {
		ids := cs.ids.Get()
		if id := v.here.Get(); id != "" {
			last, _ = withColumn(ids, cs.focus, id)
		}
		return last
	}, slices.Equal)
	many := func() bool { return len(v.ids.Get()) > 1 }
	ui.Show(many, v.keys)
	// One column with its side panel open: ⌘W closes that, not the window.
	ui.Show(func() bool { return !many() && !p.Phone && v.here.Get() != "" && panelsOf(app).side.Get() != "" }, func() {
		ui.Shortcut(ui.Cmd, ui.KeyW, func() { closeSideOrColumn(app) })
	})
	row := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Gap(nui.Gap), s.Align(s.Stretch))
	v.area = p.Room(row, -2*nui.PageSide-2)
	v.revealed()
	row.Children(func() {
		// A sideways wheel or swipe scrolls the row (nui.Sideways). The bar
		// under the row (colBar) is its one scroll bar: the toolkit's own
		// thin bar above it showed the same thing twice.
		nui.ScrollX(cs.scroll).Scrollbars(false).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Gap(nui.Gap), s.Align(s.Stretch)).Children(func() {
			ui.For(v.ids, func(id string) string { return id }, v.column)
		})
		ui.Show(func() bool { n := len(v.ids.Get()); return n > 1 && v.whole(n) > v.area()+1 }, v.bar)
	})
}

// withColumn is the columns with the route's conversation id the focused one's:
// the column that has it takes the focus, or it takes the focused column's
// place.
func withColumn(ids []string, focus int, id string) ([]string, int) {
	if i := slices.Index(ids, id); i >= 0 || id == "" {
		return ids, max(i, 0)
	}
	if len(ids) == 0 {
		return []string{id}, 0
	}
	focus = min(max(focus, 0), len(ids)-1)
	ids = slices.Clone(ids)
	ids[focus] = id
	return ids, focus
}

// set changes the columns and goes to the focused one's conversation: in
// place of the conversation shown, or after the page shown.
func (cs *colState) set(a *nui.App, ids []string, focus int) {
	cs.focus = focus
	cs.ids.Set(ids)
	cs.save(a)
	cs.show(a)
	path := "/session/" + ids[focus]
	if onSessions(a) {
		a.Router.Replace(path)
	} else {
		a.Router.Push(path)
	}
}

// onSessions: the window shows conversations.
func onSessions(a *nui.App) bool {
	return strings.HasPrefix(ui.Untrack(a.Router.Path), "/session/")
}

// colView is the row of columns as the page shows it.
type colView struct {
	p    *nui.Page
	cs   *colState
	here *ui.Memo[string]   // the route's conversation, "" while the page is hidden
	ids  *ui.Memo[[]string] // the columns; as they were while the page is hidden
	area func() float32     // the row's width
}

// keys are the row's while it has more than one column.
func (v *colView) keys() {
	a, cs := v.p.App, v.cs
	key := func(mods ui.Modifiers, k ui.Key, do func()) { ui.Shortcut(mods, k, do) }
	key(ui.Cmd, ui.KeyW, func() { closeSideOrColumn(a) }) // the menu's ⌘W, where the menu bar does not take it
	key(ui.Cmd|ui.Alt, ui.KeyLeft, func() { cs.move(a, -1, false) })
	key(ui.Cmd|ui.Alt, ui.KeyRight, func() { cs.move(a, 1, false) })
	// ⌃Tab and ⌃⇧Tab go round the columns.
	key(ui.Ctrl, ui.KeyTab, func() { cs.move(a, 1, true) })
	key(ui.Ctrl|ui.Shift, ui.KeyTab, func() { cs.move(a, -1, true) })
}

// width is each column's, whole that of n of them with their gaps.
func (v *colView) width() float32 {
	if n := len(v.ids.Get()); n > 1 {
		return colWidth(v.area(), n)
	}
	return v.area()
}

func (v *colView) whole(n int) float32 {
	return float32(n)*colWidth(v.area(), n) + float32(n-1)*nui.Gap
}

// revealed scrolls the row to the focused column as it is asked for: the
// row's own offset, set at once, so that the bar, which reads and sets the
// same offset, never disagrees.
func (v *colView) revealed() {
	ui.WatchFunc(func() int { v.width(); return v.cs.reveal.Get() }, func(int, int) {
		i := slices.Index(v.ids.Peek(), v.here.Peek())
		if i < 0 {
			return
		}
		x := v.cs.scroll.X()
		if to, _, ok := v.cs.scroll.Target(); ok {
			x = to
		}
		if to, move := revealX(x, ui.Untrack(v.area), ui.Untrack(v.width), i); move {
			v.cs.scroll.ScrollTo(to, 0)
		}
	}, nil)
}

// column is one conversation of the row. The focused one has the page's
// keys; a press in another focuses it.
func (v *colView) column(id string) {
	q := *v.p // the column's own page: its conversation
	q.Rest = id
	focused := func() bool { return v.here.Get() == id }
	alone := func() bool { return len(v.ids.Get()) < 2 }
	col := ui.Column().Style(s.Width(v.width), s.NoShrink(true), s.MinHeight(0), s.Align(s.Stretch))
	col.OnPressInside(func() {
		if i := slices.Index(v.ids.Peek(), id); i >= 0 && v.here.Peek() != id && len(v.ids.Peek()) > 1 {
			v.cs.set(v.p.App, v.ids.Peek(), i)
		}
	})
	col.Children(func() {
		if _, _, ok := parseSubColumn(id); ok {
			// A sub-agent's read-only record (subview.go): no composer.
			nui.Panel().Style(s.Grow(1), s.MinWidth(0)).Children(func() { subRecord(&q, id, focused, alone) })
			return
		}
		openConversation(&q, id, focused, alone)
	})
}
