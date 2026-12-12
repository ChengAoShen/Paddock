package nui

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The Overview is a grid of widgets the person arranges (PLAN-整修 2.3):
// one to three columns on a computer, one on a phone, each widget a card
// of the same shell (title, count, body, "Open full page"). Pages register
// the kinds of widget (RegisterWidget); the layout is stored in
// Settings.HomeGrid, a computer's and a phone's apart.
//
// Sizes say how much a widget shows: small, medium and large show more
// rows; a full-column widget also grows to the column's height (the
// Secretary Bot takes a whole column so). Heights are never fixed: a body
// shows its rows, the card is as tall as they are.
//
// Columns fold: at two columns the third is stacked under the second, at
// one everything is stacked in order. The phone has its own list.

// WidgetSize is how much a widget shows.
type WidgetSize string

const (
	WidgetSmall  WidgetSize = "small"
	WidgetMedium WidgetSize = "medium"
	WidgetLarge  WidgetSize = "large"
	WidgetFull   WidgetSize = "full"
)

// Rows is how many rows a body of this size lists.
func (s WidgetSize) Rows() int {
	switch s {
	case WidgetSmall:
		return 2
	case WidgetLarge:
		return 10
	case WidgetFull:
		return 20
	}
	return 5
}

// WidgetDef is a kind of widget.
type WidgetDef struct {
	Kind  string
	Title func() string // in the views' language
	// Route is its full page ("Open full page"); "" shows no link.
	Route func(w *client.Workspace) string
	// Count is the number beside its title; nil or 0 shows none.
	Count func(w *client.Workspace) int
	// Body builds what it shows. A body with nothing to show says so in
	// one sentence (WidgetEmpty), never an empty box.
	Body func(c *ui.Context, p *Page, w *client.Workspace, size WidgetSize)
	// Height, when set, is the body's height at a size: for bodies that
	// fill their box (the board's graph and timeline) rather than list
	// rows. In edit mode such a body is a placeholder of that height, so
	// the card under the pointer takes a dragged widget.
	Height func(size WidgetSize) float32
	// Idle, when set and true, makes a full-column widget as tall as what
	// it shows instead (the Secretary Bot while it is off or has said
	// nothing): the column under it holds the widgets after it.
	Idle func(p *Page, w *client.Workspace) bool
}

// GridPreset is a layout offered in edit mode, applied in one click
// (after a confirmation: it replaces the side being arranged).
type GridPreset struct {
	Title  func() string
	Layout GridLayout
}

// ApplyPreset is stored with the side being arranged (the phone's or the
// computer's) replaced by the preset's; the other side is left as stored.
func ApplyPreset(stored string, pre GridLayout, phone bool) string {
	var g GridLayout
	if stored != "" {
		_ = json.Unmarshal([]byte(stored), &g)
	}
	if phone {
		g.Phone = slices.Clone(pre.Phone)
	} else {
		g.Desktop = cloneCols(pre.Desktop)
	}
	return g.String()
}

var widgetDefs []WidgetDef

// RegisterWidget adds a kind of widget (from a page package's init); a
// kind registered again replaces the first.
func RegisterWidget(d WidgetDef) {
	if i := slices.IndexFunc(widgetDefs, func(o WidgetDef) bool { return o.Kind == d.Kind }); i >= 0 {
		widgetDefs[i] = d
		return
	}
	widgetDefs = append(widgetDefs, d)
}

// WidgetKinds are the registered kinds, in registration order.
func WidgetKinds() []string {
	kinds := make([]string, len(widgetDefs))
	for i, d := range widgetDefs {
		kinds[i] = d.Kind
	}
	return kinds
}

func widgetDef(kind string) (WidgetDef, bool) {
	i := slices.IndexFunc(widgetDefs, func(o WidgetDef) bool { return o.Kind == kind })
	if i < 0 {
		return WidgetDef{}, false
	}
	return widgetDefs[i], true
}

// GridItem is one widget in a layout.
type GridItem struct {
	Kind string     `json:"kind"`
	Size WidgetSize `json:"size"`
}

// GridLayout is Settings.HomeGrid: the computer's three columns and the
// phone's list. A nil list was never arranged (the default is used); an
// empty one was emptied. Kinds this build does not know are kept (a newer
// build's) and not shown.
type GridLayout struct {
	V       int          `json:"v"`
	Desktop [][]GridItem `json:"desktop"`
	Phone   []GridItem   `json:"phone"`
}

const gridVersion = 1

// GridColumns is how many columns the grid has in a window this wide.
func GridColumns(window float32, phone bool) int {
	switch {
	case phone || window < 900:
		return 1
	case window < 1300:
		return 2
	}
	return 3
}

// ParseGrid reads Settings.HomeGrid, filling what was never arranged from
// def. Repeated kinds keep their first place.
func ParseGrid(stored string, def GridLayout) GridLayout {
	var g GridLayout
	if stored != "" {
		_ = json.Unmarshal([]byte(stored), &g)
	}
	if g.Desktop == nil {
		g.Desktop = cloneCols(def.Desktop)
	}
	if g.Phone == nil {
		g.Phone = slices.Clone(def.Phone)
	}
	for len(g.Desktop) < 3 {
		g.Desktop = append(g.Desktop, []GridItem{})
	}
	seen := map[string]bool{}
	for ci, col := range g.Desktop {
		g.Desktop[ci] = slices.DeleteFunc(col, func(it GridItem) bool { d := seen[it.Kind]; seen[it.Kind] = true; return d })
	}
	seen = map[string]bool{}
	g.Phone = slices.DeleteFunc(g.Phone, func(it GridItem) bool { d := seen[it.Kind]; seen[it.Kind] = true; return d })
	g.V = gridVersion
	return g
}

// String is the layout as stored.
func (g GridLayout) String() string {
	g.V = gridVersion
	b, _ := json.Marshal(g)
	return string(b)
}

func cloneCols(cols [][]GridItem) [][]GridItem {
	out := make([][]GridItem, len(cols))
	for i, c := range cols {
		out[i] = slices.Clone(c)
		if out[i] == nil {
			out[i] = []GridItem{}
		}
	}
	return out
}

// gridPos is a widget's place in the stored columns (a phone's list is
// column 0).
type gridPos struct{ col, i int }

// gridDrag is the value a widget drags in edit mode.
type gridDrag gridPos

type gridState struct {
	editing bool
	// preset is the preset waiting for its confirmation (-1: none).
	preset  int
	confirm bool
	// shown is how many columns the window shows (GridColumns).
	shown int
}

// WidgetGrid is the Overview's grid. def is the layout before the person
// arranged one (derived from older settings by the caller).
//
// presets are offered in edit mode.
func WidgetGrid(c *ui.Context, p *Page, w *client.Workspace, def GridLayout, presets ...GridPreset) ui.Element {
	st := StateOf(p.App, "widgetgrid", func() *gridState { return &gridState{preset: -1} })
	g := ParseGrid(p.App.Settings().HomeGrid, def)
	cols := g.Desktop
	if p.Phone {
		cols = [][]GridItem{g.Phone}
	}
	save := func(next [][]GridItem) {
		if p.Phone {
			g.Phone = next[0]
		} else {
			g.Desktop = next
		}
		s := g.String()
		p.App.SaveSettings(func(set *Settings) { set.HomeGrid = s })
	}
	window := WindowRoom()
	if window == 0 {
		window = PageRoom() + 300
	}
	n := GridColumns(window, p.Phone)
	st.shown = n
	// Which stored columns each shown column holds.
	groups := [][]int{{0}, {1}, {2}}
	switch {
	case p.Phone:
		groups = [][]int{{0}}
	case n == 2:
		groups = [][]int{{0}, {1, 2}}
	case n == 1:
		groups = [][]int{{0, 1, 2}}
	}
	return ui.Column(c).Gap(12).Children(func() {
		gridBar(c, p, st, cols, save, presets)
		presetConfirm(c, p, st, presets)
		ui.Row(c).Gap(14).AlignItems(ui.Stretch).Children(func() {
			for gi, group := range groups {
				col := ui.Column(c.Key(fmt.Sprint("col", gi))).Gap(12).Grow(1).Width(0).MinWidth(0)
				col.Children(func() {
					for _, ci := range group {
						for i, it := range cols[ci] {
							d, ok := widgetDef(it.Kind)
							if !ok {
								continue // a newer build's kind: kept, not shown
							}
							widgetCard(c.Key(it.Kind), p, w, st, d, it, gridPos{ci, i}, cols, save)
						}
					}
					if st.editing {
						last := group[len(group)-1]
						dropEnd(c, cols, last, save)
					}
				})
			}
		})
	})
}

// gridBar is the line over the grid: edit, and in edit mode add a
// widget, reset, done.
func gridBar(c *ui.Context, p *Page, st *gridState, cols [][]GridItem, save func([][]GridItem), presets []GridPreset) {
	ui.Row(c).Gap(6).Children(func() {
		ui.Spacer(c)
		if !st.editing {
			if Btn(c, T("Edit overview"), "edit", BtnGhost, BtnSm).Clicked() {
				st.editing = true
			}
			return
		}
		var missing []string
		for _, k := range WidgetKinds() {
			if !slices.ContainsFunc(cols, func(col []GridItem) bool {
				return slices.ContainsFunc(col, func(it GridItem) bool { return it.Kind == k })
			}) {
				missing = append(missing, k)
			}
		}
		add := Btn(c, T("Add widget"), "plus", BtnDefault, BtnSm).Disabled(len(missing) == 0)
		if len(missing) > 0 {
			add.PopoverMenuButton(func(m *ui.Menu) {
				for _, k := range missing {
					d, _ := widgetDef(k)
					if m.Item(d.Title()).Chosen() {
						next := cloneCols(cols)
						// Into the shortest column.
						best := 0
						for ci := range next {
							if len(next[ci]) < len(next[best]) {
								best = ci
							}
						}
						next[best] = append(next[best], GridItem{k, WidgetMedium})
						save(next)
					}
				}
			}, MenuLook(c))
		}
		if len(presets) > 0 {
			Btn(c, T("Presets"), "", BtnDefault, BtnSm).PopoverMenuButton(func(m *ui.Menu) {
				for i, pre := range presets {
					if m.Item(pre.Title()).Chosen() {
						st.preset, st.confirm = i, true
					}
				}
			}, MenuLook(c))
		}
		if Btn(c, T("Reset to default"), "", BtnDefault, BtnSm).Clicked() {
			p.App.SaveSettings(func(set *Settings) {
				g := ParseGrid(set.HomeGrid, GridLayout{})
				if p.Phone {
					g.Phone = nil
				} else {
					g.Desktop = nil
				}
				set.HomeGrid = g.String()
				if g.Desktop == nil && g.Phone == nil {
					set.HomeGrid = ""
				}
			})
		}
		if Btn(c, T("Done"), "", BtnPrimary, BtnSm).Clicked() {
			st.editing = false
		}
	})
}

// presetConfirm asks before a preset replaces the arranged grid.
func presetConfirm(c *ui.Context, p *Page, st *gridState, presets []GridPreset) {
	if st.preset < 0 || st.preset >= len(presets) {
		st.confirm = false
		return
	}
	pre := presets[st.preset]
	SheetDialog(c.Key("preset-confirm"), &st.confirm, T("Use the layout \"{0}\"?", pre.Title()), 420, func() {
		Note(c, T("It replaces the widgets arranged here. The other device keeps its own."))
	}, func() {
		if Btn(c, T("Cancel"), "", BtnDefault, BtnMd).Clicked() {
			st.confirm = false
		}
		if Btn(c, T("Use this layout"), "", BtnPrimary, BtnMd).Clicked() {
			phone := p.Phone
			p.App.SaveSettings(func(set *Settings) { set.HomeGrid = ApplyPreset(set.HomeGrid, pre.Layout, phone) })
			st.confirm = false
		}
	})
	if !st.confirm {
		st.preset = -1
	}
}

// moveWidget moves the widget at from to before to (to.i may be the
// column's length: its end).
func moveWidget(cols [][]GridItem, from, to gridPos) [][]GridItem {
	next := cloneCols(cols)
	if from.col >= len(next) || from.i >= len(next[from.col]) || to.col >= len(next) {
		return next
	}
	it := next[from.col][from.i]
	next[from.col] = slices.Delete(next[from.col], from.i, from.i+1)
	if from.col == to.col && from.i < to.i {
		to.i--
	}
	to.i = max(0, min(to.i, len(next[to.col])))
	next[to.col] = slices.Insert(next[to.col], to.i, it)
	return next
}

// dropEnd takes a widget dropped at the end of a column.
func dropEnd(c *ui.Context, cols [][]GridItem, col int, save func([][]GridItem)) {
	k := Tok(c)
	z := ui.Column(c.Key(fmt.Sprint("end", col))).MinHeight(56).Grow(1).Radius(RCard).Border(1, k.Hairline).
		Justify(ui.Center).AlignItems(ui.Center)
	if _, over := ui.DragOver[gridDrag](z); over {
		z.Border(2, k.Accent)
	}
	if from, ok := ui.Drop[gridDrag](z); ok {
		save(moveWidget(cols, gridPos(from), gridPos{col, len(cols[col])}))
	}
	z.Children(func() { Faint(c, T("Drop here")) })
}

// widgetCard is one widget in its shell.
func widgetCard(c *ui.Context, p *Page, w *client.Workspace, st *gridState, d WidgetDef, it GridItem, pos gridPos, cols [][]GridItem, save func([][]GridItem)) {
	k := Tok(c)
	size := it.Size
	if size == "" {
		size = WidgetMedium
	}
	card := Card(c).Padding(12).Gap(8).MinWidth(0)
	if size == WidgetFull && (d.Idle == nil || !d.Idle(p, w)) {
		card.Grow(1).MinHeight(360)
	}
	if st.editing {
		if _, over := ui.DragOver[gridDrag](card); over {
			card.Shadow(0, 0, 0, 2, k.Accent)
		}
		if from, ok := ui.Drop[gridDrag](card); ok && gridPos(from) != pos {
			save(moveWidget(cols, gridPos(from), pos))
		}
	}
	card.Children(func() {
		ui.Row(c).Gap(7).Children(func() {
			if st.editing {
				h := ui.Box(c).TextColor(k.Text3).Tooltip(T("Drag to move")).Drag(gridDrag(pos))
				if h.Dragging() {
					card.Opacity(.5)
				}
				h.Children(func() { Icon(c, "drag", 16) })
			}
			CardTitle(c, d.Title()).SingleLine().Shrink(1).MinWidth(0)
			if d.Count != nil {
				Count(c, d.Count(w))
			}
			ui.Spacer(c)
			if st.editing {
				widgetEditControls(c, p, st, it, pos, cols, save)
			}
		})
		body := ui.Column(c).Gap(6).Grow(1).MinWidth(0)
		if d.Height != nil {
			body.Height(d.Height(size)).Shrink(0).Clip()
			if st.editing {
				body.Radius(RTile).Background(k.Well).Justify(ui.Center).AlignItems(ui.Center).
					Children(func() { Faint(c, d.Title()) })
				return
			}
		}
		body.Children(func() { d.Body(c, p, w, size) })
		if d.Route != nil && !st.editing {
			if route := d.Route(w); route != "" {
				ui.Row(c).Children(func() {
					if Btn(c, T("Open full page"), "", BtnGhost, BtnSm).MarginLeft(-10).TextColor(Tok(c).Accent).Clicked() {
						p.Go(route)
					}
				})
			}
		}
	})
}

// widgetEditControls are a widget's size and its menu in edit mode: the
// menu moves it without dragging (up, down, to a column) and removes it.
func widgetEditControls(c *ui.Context, p *Page, st *gridState, it GridItem, pos gridPos, cols [][]GridItem, save func([][]GridItem)) {
	size := string(it.Size)
	if size == "" {
		size = string(WidgetMedium)
	}
	if Dropdown(c, &size, Opts("small", T("Small"), "medium", T("Medium"), "large", T("Large"), "full", T("Full column")), DropdownOpts{Small: true}).Changed() {
		next := cloneCols(cols)
		next[pos.col][pos.i].Size = WidgetSize(size)
		save(next)
	}
	IconBtn(c, "more", T("More"), 14).PopoverMenuButton(func(m *ui.Menu) {
		if pos.i > 0 && m.Item(T("Move up")).Chosen() {
			save(moveWidget(cols, pos, gridPos{pos.col, pos.i - 1}))
		}
		if pos.i+1 < len(cols[pos.col]) && m.Item(T("Move down")).Chosen() {
			save(moveWidget(cols, pos, gridPos{pos.col, pos.i + 2}))
		}
		if !p.Phone {
			for ci := range cols {
				// Only the columns the window shows (at two, the third is
				// stacked under the second: no column of its own).
				if ci >= max(st.shown, 1) {
					break
				}
				if ci != pos.col && m.Item(T("Move to column {0}", ci+1)).Chosen() {
					save(moveWidget(cols, pos, gridPos{ci, len(cols[ci])}))
				}
			}
		}
		if m.Item(T("Remove")).Chosen() {
			next := cloneCols(cols)
			next[pos.col] = slices.Delete(next[pos.col], pos.i, pos.i+1)
			save(next)
		}
	}, MenuLook(c))
}

// WidgetEmpty is a widget's one sentence when it has nothing to show.
func WidgetEmpty(c *ui.Context, s string) ui.Element { return Note(c, s) }

// Note is a small line in the second label color: a card's quiet line.
func Note(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(FSSm).TextColor(Tok(c).Text2)
}

// CardTitle is a card's title (the Overview's widgets and cards).
func CardTitle(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(FSH2).Bold().TextColor(Tok(c).Text)
}
