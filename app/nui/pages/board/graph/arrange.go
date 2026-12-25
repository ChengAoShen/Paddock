package graph

// The person's own order of the projects and tasks ("自己排"): a project
// moved by its head and a task by its title among the others, with a mark
// where it lands, or by the head's menu (Move earlier, Move later). Moving
// one makes the order the person's: the sort goes to Manual, and the order
// is kept with the preferences. (A card dragged moves by itself, from its
// automatic place: node_actions.go.)

import (
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// moveT is a region or a tree being moved: tree "" is the region itself.
type moveT struct {
	on           bool
	region, tree string
	title        string
	at           ui.Point // the pointer, in the canvas
	drop         dropT
	ok           bool // it would land somewhere
}

// partOf is the region and tree (Place's keys) of a group.
func (g *gview) partOf(key string) (region, tree string) {
	if strings.HasPrefix(key, "t:") {
		return g.s.lay.Peek().Place.regionOfTree(key)
	}
	return key, ""
}

// dragGroup has a press on head move its group, key, among the others; a
// finger pans, as everywhere.
func (g *gview) dragGroup(head ui.Element, key string) {
	s := g.s
	var from ui.Point
	pressed, touch := false, false
	head.OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			s.noClick, s.at, s.clicks = false, e.Window, e.Clicks
			pressed, touch, from = e.Button == 0, e.Pointer == ui.PointerTouch, e.Window
			if pressed {
				s.lastInput = g.now()
				g.unhover()
			}
		case ui.PointerMove:
			if !pressed || !s.noClick && math.Hypot(float64(e.Window.X-from.X), float64(e.Window.Y-from.Y)) <= 4 {
				return
			}
			s.noClick, s.lastInput = true, g.now()
			if touch {
				g.pan(e.Window.X-s.at.X, e.Window.Y-s.at.Y)
				s.at = e.Window
				return
			}
			g.moveOver(key, e.Window)
		default:
			pressed = false
			m := s.move.Peek()
			s.move.Set(moveT{})
			if m.on && m.ok && e.Kind == ui.PointerRelease {
				g.rearrange(func(pl *Place) { pl.move(m.region, m.tree, m.drop) }, nil)
			}
		}
	})
}

// moveOver has the group key follow the pointer, at p in the window, and
// finds where it would land.
func (g *gview) moveOver(key string, p ui.Point) {
	s, L := g.s, g.s.lay.Peek()
	m := moveT{on: true}
	m.region, m.tree = g.partOf(key)
	if gr := L.GroupByKey[key]; gr != nil {
		m.title = gr.Title
	}
	b := g.root.Bounds()
	m.at = ui.Point{X: p.X - b.X, Y: p.Y - b.Y}
	x, y := g.worldAt(m.at.X, m.at.Y)
	gap := spacingOf(CurrentPrefs(g.p.App).Spacing)
	if m.tree == "" {
		m.drop, m.ok = L.dropRegion(m.region, x, y, gap.region), true
	} else {
		m.drop, m.ok = L.dropTree(m.region, m.tree, x, y, gap.tree)
	}
	s.move.Set(m)
}

// landing is the mark where what is moved lands, in the world.
func (g *gview) landing() {
	m := g.s.move
	mark := func() Rect { return m.Get().drop.mark }
	ui.Show(func() bool { return m.Get().ok }, func() {
		thick := func(v float32) float32 { return max(v, 4/g.kq.Get()) }
		kit.Fill(atWorld(ui.Box(), func() (float32, float32) { return mark().X, mark().Y }), g.k.Accent, 99).
			Style(style.Width(func() float32 { return thick(mark().W) }), style.Height(func() float32 { return thick(mark().H) }), style.ZIndex(zRegionHead+1)).
			Label(nui.T("It goes here")).IgnoreInput(true)
	})
}

// movingChip is what is moved, by the pointer.
func (g *gview) movingChip() {
	m := g.s.move
	ui.Show(func() bool { return m.Get().on }, func() {
		denseGlass(ui.Row().Style(style.Position(style.Absolute), style.Left(func() float32 { return max(8, min(m.Get().at.X+14, g.size.Get().Width-240)) }), style.Top(func() float32 { return m.Get().at.Y + 10 }),
			style.Height(30), style.Padding(0, 12), style.Radius(nui.RBtn), style.Align(style.Center), style.ZIndex(30), style.MaxWidth(232))).IgnoreInput(true).Children(func() {
			ui.Text(func() string { return m.Get().title }).Style(one, style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(g.k.Text))
		})
		ui.Shortcut(0, ui.KeyEscape, func() { m.Set(moveT{}) })
	})
}

// rearrange gives the regions and trees another order, from now on the
// person's own; also changes what goes with it. The view stays, and what
// is not moved stays where it can. ⌘Z takes it back.
func (g *gview) rearrange(change func(pl *Place), also func(p *Prefs)) {
	was := g.s.place
	if was == nil {
		return
	}
	pl := was.clone()
	change(pl)
	if also == nil && pl.arranged(nil).same(was.arranged(nil)) {
		return
	}
	pr := CurrentPrefs(g.p.App)
	by := pr.GroupBy
	old, sort, pins := pr.Manual[by], pr.Sort, pr.PinTop
	g.keepPlace(pl)
	SetPrefs(g.p.App, func(p *Prefs) {
		p.Sort = SortManual
		p.Manual[by] = pl.arranged(old)
		if also != nil {
			also(p)
		}
	})
	g.pushUndo(nui.T("Move"), func(g *gview) {
		g.keepPlace(was)
		SetPrefs(g.p.App, func(p *Prefs) {
			p.Sort, p.PinTop = sort, pins
			if p.Manual[by] = old; old == nil {
				delete(p.Manual, by)
			}
		})
	})
}

// keepPlace has the next layout take pl, whatever else asks for another.
func (g *gview) keepPlace(pl *Place) {
	s := g.s
	s.place, s.keepPlace, s.still = pl, true, true
	s.arrangedAt, s.lastInput = g.now(), g.now()
}

// fold opens or folds a region, a tree or a part of one: what is under it
// in its column moves, nothing else does, and the view stays.
func (g *gview) fold(key string, open bool) {
	s := g.s
	s.still, s.arrangedAt, s.lastInput = true, g.now(), g.now()
	setFold(g.p.App, key, open)
}

// foldRegion folds a region by its head. A head that stood under the
// toolbar, its region's top out of sight, takes its strip with it there:
// it stays under the pointer.
func (g *gview) foldRegion(key string, stuck bool) {
	if el := g.s.heads[key]; stuck && el.Valid() {
		r, b := el.Bounds(), g.root.Bounds()
		k := g.s.view.Peek().k
		g.s.hold = &holdT{id: "sum:" + key, x: r.X - b.X - 16*k, y: r.Y - b.Y + r.H/2}
	}
	g.fold("g:"+key, false)
}

// headMenu is the menu of a region's or a tree's head: its place, its fold.
func (g *gview) headMenu(m *nui.Menu, key string) {
	g.s.menus++
	ui.OnCleanup(func() { g.s.menus-- })
	g.moveItems(m, key)
	m.Separator()
	base := baseKey(key)
	pin := nui.T("Pin to top")
	if slices.Contains(CurrentPrefs(g.p.App).PinTop, base) {
		pin = nui.T("Unpin")
	}
	m.Item(pin).OnClick(func() { g.act("pin", base) })
	gr := g.s.lay.Peek().GroupByKey[key]
	switch {
	case gr == nil:
	case gr.Collapsed:
		m.Item(nui.T("Expand")).OnClick(func() { g.fold("g:"+base, true) })
	default:
		m.Item(nui.T("Collapse")).OnClick(func() { g.fold("g:"+base, false) })
	}
}

// moveItems are Move earlier and Move later of a group.
func (g *gview) moveItems(m *nui.Menu, key string) {
	region, tree := g.partOf(key)
	for _, x := range []struct {
		label string
		by    int
	}{{"Move earlier", -1}, {"Move later", 1}} {
		m.Item(nui.T(x.label)).Disabled(!g.s.place.clone().step(region, tree, x.by, false)).OnClick(func() {
			g.rearrange(func(pl *Place) { pl.step(region, tree, x.by, true) }, nil)
		})
	}
}

// moreButton is the ⋯ at the end of a head: it shows under the pointer and
// while the keys are in the head, and is always there for them.
func (g *gview) moreButton(head ui.Element, key string, hovered *ui.Signal[bool], fs func() float32) {
	open := ui.NewSignal(false)
	away := func() bool { return !hovered.Get() && !open.Get() && !head.FocusWithin() }
	side := times(fs, 1.8)
	b := ui.ButtonBase().Style(style.Height(side), style.Width(side), style.NoShrink(true), style.Radius(6), style.TextColor(g.k.Text2), style.Hover(style.Background(g.k.Hover), style.TextColor(g.k.Text)),
		style.When(away, style.Width(0), style.Opacity(0), style.Overflow(style.Clip))).Label(nui.T("More")).Children(func() { icon("more", fs) })
	nui.MenuButton(b, func(m *nui.Menu) { g.headMenu(m, key) }, nui.MenuOpts{Placement: ui.Placement{Align: style.Start}, Open: open})
}

// soloTree is the tree (Group.Key) agent id makes alone, "" when it is in
// one with a title.
func (g *gview) soloTree(id string) string {
	for _, gr := range g.s.lay.Peek().Groups {
		if gr.Solo && slices.ContainsFunc(gr.Agents, func(a *client.Agent) bool { return a.ID == id }) {
			return gr.Key
		}
	}
	return ""
}
