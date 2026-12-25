package board

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/pages/board/graph"
)

// The board's own toolbar (canvas.tsx BoardBar): a glass bar inside the
// top of its section: the view switch, the filters and the sort. The
// filters live in the route query and apply to all three views.
//
// Nothing in it may overlap at any width: as the bar narrows, the views
// lose their words, the sort its long name, then the sort shows
// its icon alone, then the filters fold into a ⋯
// menu (on the timeline before its range buttons), then the range becomes
// a dropdown, then the sort folds too.

func views() []nui.SegItem {
	return []nui.SegItem{{Value: "graph", Label: nui.T("Graph"), Icon: "board"}, {Value: "timeline", Label: nui.T("Timeline"), Icon: "chart.bar.xaxis"},
		{Value: "columns", Label: nui.T("Columns"), Icon: "rectangle.split.3x1"}}
}

// statuses are the words the cards say (Agent.Shown): an agent asleep
// reads Idle or Done, and is found by them.
var statuses = [][2]string{{"running", "Running"}, {"waiting", "Waiting for approval"}, {"error", "Error"}, {"idle", "Idle"}, {"done", "Done"}, {"stopped", "Stopped"}}

// filterDef is one of the bar's filters.
type filterDef struct {
	key, title string
	opts       []nui.Option
}

func filterDefs(w *client.Workspace) []filterDef {
	var projects []nui.Option
	for _, pr := range w.Projects {
		projects = append(projects, nui.Option{Value: pr.ID, Label: pr.Name})
	}
	if hasUnsorted(w) {
		projects = append(projects, nui.Option{Value: nui.NoProject, Label: nui.T("Unsorted")})
	}
	var sts []nui.Option
	for _, s := range statuses {
		sts = append(sts, nui.Option{Value: s[0], Label: nui.T(s[1])})
	}
	return []filterDef{
		{"project", nui.T("Project"), projects}, {"status", nui.T("Status"), sts},
		{"agent", nui.T("Agent type"), nui.ProgramOptions(w)}, {"device", nui.T("Machine"), nui.DeviceOptions(w)},
	}
}

// hasUnsorted tells whether any agent belongs to no listed project: the
// project filter then offers Unsorted for them.
func hasUnsorted(w *client.Workspace) bool {
	po := nui.NewBoardProjects(w)
	for _, a := range w.Agents {
		if po.Agent(a) == nui.NoProject {
			return true
		}
	}
	return false
}

// How far the bar folds (kit.Fold), none of it to all.
const (
	foldNone      = iota
	foldViewWords // the views show icons alone
	foldSortShort // the sort says a short word
	foldSortIcon  // the sort shows its icon alone (its name in the tooltip)
	foldFilters   // the filters go into the ⋯ menu
	foldRangeMenu // the timeline's range buttons become one dropdown
	foldSort      // the sort too
)

// toolbar is the bar; narrow: the right panel is a drawer, opened from it;
// hidden are the idle members the graph leaves out.
func (b *boardView) toolbar(narrow func() bool, hidden func() int) {
	p, a := b.p, b.p.App
	defs := nui.PickList(p, filterDefs)
	is := func(view string) func() bool { return func() bool { return b.view.Get() == view } }
	bar := nui.Glass(ui.Box().Style(style.Position(style.Absolute), style.Left(12), style.Right(12), style.Top(barTop), style.Height(barH), style.Padding(0, 8), style.Radius(nui.RBtn+8))).
		Style(style.Background(barBG()), style.ZIndex(12)).Label(nui.T("Board"))
	f := kit.FoldRow(bar, foldSort, func() float32 { return barH }, func(f *kit.Fold) ui.Element {
		at, before := f.At, f.Before
		return ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			nui.SegBar(b.view.Get, views(), nui.SegBarOpts{Label: nui.T("View"), Words: before(foldViewWords)}, func(v string) {
				if v == "graph" {
					v = ""
				}
				b.query(map[string]string{"view": v})
			})
			ui.Show(is("timeline"), func() { ui.Show(at(foldRangeMenu), b.rangeMenu, b.rangeSwitch) })
			sep()
			ui.Show(before(foldFilters), func() {
				b.filterDropdowns(defs, func(d filterDef, choice func()) { choice() })
				ui.Show(func() bool { return b.filters.Get().Any() }, b.clearButton)
				sep()
			})
			ui.DynamicOn(func() int { return min(max(f.Level.Get(), foldViewWords), foldSortIcon) }, func(lv int) {
				ui.Show(before(foldSort), func() { sortDropdown(a, lv) })
			})
			ui.Show(at(foldFilters), func() { b.moreMenu(defs, at(foldSort)) })
			ui.Show(is("graph"), func() { layoutMenu(a, hidden) })
			ui.Spacer().Style(style.MinWidth(0))
			ui.Show(narrow, func() {
				nui.IconBtn("sidebar.right", nui.T("Approvals and team messages"), 16).OnClick(func() { b.st.drawer.Set(true) }).Children(func() {
					n := func() int { return len(b.w().Approvals) }
					ui.Show(func() bool { return n() > 0 }, func() {
						ui.Box().Style(style.Position(style.Absolute), style.Top(-3), style.Right(-5)).Children(func() { nui.Badge(n, 15) })
					})
				})
			})
		})
	})
	ui.WatchFunc(func() struct{} {
		defs.Get()
		b.filters.Get()
		b.view.Get()
		narrow()
		curSort(a)
		b.st.tl.rng.Get()
		return struct{}{}
	}, func(struct{}, struct{}) { bar.Relayout() }, nil)
	ui.WatchFunc(func() string {
		return strings.Join([]string{b.view.Get(), string(curSort(a)), b.st.tl.rng.Get(), nui.BoardQuery(p, nil), nui.Lang()}, "|")
	}, func(_, _ string) { f.Changed() }, func(x, y string) bool { return x == y })
}

func sep() {
	ui.Box().Style(style.Width(1), style.Height(20), style.Background(nui.Tok().Hairline), style.NoShrink(true))
}

// rangeSwitch is the timeline's range, beside the view switch: 自动 (the
// earliest activity to now) and the jumps, 2 hours, today, this week;
// rangeMenu is it as a dropdown, where the bar is short of room. Choosing
// one fits it again.
func (b *boardView) rangeSwitch() {
	var items []nui.SegItem
	for _, r := range tlRanges() {
		it := nui.SegItem{Value: r, Label: rangeWord(r)}
		if r == "" {
			it.Tip = nui.T("From the earliest activity to now")
		}
		items = append(items, it)
	}
	nui.SegBar(b.st.tl.rng.Get, items, nui.SegBarOpts{Label: nui.T("Time range")}, b.st.tl.choose)
}

func (b *boardView) rangeMenu() {
	var opts []nui.Option
	for _, r := range tlRanges() {
		opts = append(opts, nui.Option{Value: r, Label: rangeWord(r)})
	}
	nui.Dropdown(b.st.tl.rng, opts, nui.DropdownOpts{}, b.st.tl.choose).Label(nui.T("Time range")).Tooltip(nui.T("Time range"))
}

// filterDropdowns are the filters' dropdowns, each put by place.
func (b *boardView) filterDropdowns(defs *ui.Memo[[]filterDef], place func(d filterDef, choice func())) {
	title := func(d filterDef) string { return d.key }
	ui.For(func() []filterDef { return slices.Clone(defs.Get()) }, title, func(d filterDef) {
		place(d, func() {
			nui.MultiDropdown(func() []string { f := b.filters.Get(); return *f.Get(d.key) }, d.opts, d.title, nui.DropdownOpts{}, func(vals []string) {
				b.query(map[string]string{d.key: strings.Join(vals, ",")})
			})
		})
	})
}

func (b *boardView) clearButton() {
	k := nui.Tok()
	kit.Well(ui.ButtonBase().Style(style.Width(24), style.Height(24)), 12).Style(style.TextColor(k.Text2), style.NoShrink(true), style.Hover(style.TextColor(k.Text))).
		Label(nui.T("Clear filters")).Tooltip(nui.T("Clear filters")).Children(func() { nui.Icon("xmark", 12) }).
		OnClick(func() { b.query(noFilters) })
}

// sortShort are the sorts' short names, for a narrow toolbar.
var sortShort = map[graph.SortMode]string{graph.SortAttention: "Attention", graph.SortRecent: "Recent", graph.SortName: "Name",
	graph.SortCost: "Cost", graph.SortCreated: "Created", graph.SortManual: "Manual"}

func curSort(a *nui.App) graph.SortMode { return graph.CurrentPrefs(a).Sort }

// sortChoice is the sort's dropdown, choosing the graph's (and so the
// board's) sort.
func sortChoice(a *nui.App, o nui.DropdownOpts) ui.Element {
	return nui.Dropdown(func() string { return string(curSort(a)) }, options(graph.SortModes, graph.SortWords), o, func(v string) {
		graph.SetSort(a, graph.SortMode(v))
	})
}

func sortDropdown(a *nui.App, lv int) {
	name := func() string { return nui.T("Sort") + " · " + nui.T(graph.SortWords[curSort(a)]) }
	ui.DynamicOn(func() graph.SortMode { return curSort(a) }, func(m graph.SortMode) {
		o := nui.DropdownOpts{Icon: "unfold_more", IconOnly: lv >= foldSortIcon}
		if lv >= foldSortShort {
			o.Text = nui.T(sortShort[m])
		}
		sortChoice(a, o).Tooltip(name).Label(nui.T("Sort"))
	})
}

// barButton is a square button of the bar that opens a panel; hot: it says
// something is chosen in it.
func barButton(icon, label string, hot func() bool, open *ui.Signal[bool]) ui.Element {
	k := nui.Tok()
	return nui.Frost(ui.ButtonBase().Style(style.Width(32), style.Height(32), style.Radius(nui.RBtn), style.NoShrink(true))).Label(label).Tooltip(label).
		Style(style.TextColor(k.Text), style.Hover(style.Shadow(style.BoxShadow{Spread: 3, Color: k.AccentGlow})), style.When(hot, style.BorderColor(k.AccentLine), style.TextColor(k.AccentInk))).
		Children(func() { nui.Icon(icon, 15) }).OnClick(func() { open.Set(!open.Peek()) })
}

// choices lays labelled controls out in two columns.
func choices(rows func(row func(label string, control func()))) {
	ui.Box().Style(style.Columns(style.Tracks(style.FitContent(), style.Fr(1))), style.GapX(16), style.GapY(8), style.Align(style.Center), style.JustifyItems(style.Start)).Children(func() {
		rows(func(label string, control func()) {
			ui.Text(label).Style(style.FontSize(nui.FSSm), style.TextColor(nui.Tok().Text2), style.SingleLine(true))
			control()
		})
	})
}

// moreMenu is the ⋯ of a narrow bar: the filters, and the sort when that
// folded too.
func (b *boardView) moreMenu(defs *ui.Memo[[]filterDef], withSort func() bool) {
	open := ui.NewSignal(false)
	any := func() bool { return b.filters.Get().Any() }
	btn := barButton("filter", nui.T("Filters"), any, open)
	btn.Children(func() {
		ui.Show(any, func() {
			nui.Dot(nui.Tok().Accent, 6).Style(style.Position(style.Absolute), style.Top(4), style.Right(4))
		})
	})
	kit.Popover(btn, open, kit.PopoverOpts{Width: -1, Title: nui.T("Filters")}, func(func()) {
		choices(func(row func(string, func())) {
			b.filterDropdowns(defs, func(d filterDef, choice func()) { row(d.title, choice) })
			ui.Show(withSort, func() { row(nui.T("Sort"), func() { sortChoice(b.p.App, nui.DropdownOpts{Icon: "unfold_more"}) }) })
		})
		ui.Show(any, func() {
			ui.Row().Style(style.Justify(style.End)).Children(func() {
				nui.Btn(nui.T("Clear filters"), "xmark", nui.BtnDefault, nui.BtnSm).OnClick(func() { b.query(noFilters) })
			})
		})
	})
}

// ── The graph's layout menu ─────────────────────────────────

func options[T ~string](list []T, words map[T]string) []nui.Option {
	var o []nui.Option
	for _, v := range list {
		o = append(o, nui.Option{Value: string(v), Label: nui.T(words[v])})
	}
	return o
}

// layoutMenu is the graph's layout: grouping, folding, spacing, direction,
// and lay out again (canvas.tsx LayoutMenu).
func layoutMenu(a *nui.App, hidden func() int) {
	open := ui.NewSignal(false)
	pr := func() graph.Prefs { return graph.CurrentPrefs(a) }
	set := func(fn func(p *graph.Prefs, v string)) func(string) {
		return func(v string) { graph.SetPrefs(a, func(p *graph.Prefs) { fn(p, v) }) }
	}
	btn := barButton("square.grid.2x2", nui.T("Layout"), open.Get, open)
	kit.Popover(btn, open, kit.PopoverOpts{Width: -1, Align: style.End, Title: nui.T("Layout")}, func(done func()) {
		choices(func(row func(string, func())) {
			row(nui.T("Group"), func() {
				nui.Dropdown(func() string { return string(pr().GroupBy) }, options(graph.GroupBys, graph.GroupWords), nui.DropdownOpts{}, set(func(p *graph.Prefs, v string) { p.GroupBy = graph.GroupBy(v) }))
			})
			row(nui.T("Folding"), func() {
				nui.Dropdown(func() string { return string(pr().Base) }, options([]graph.FoldBase{"open", "closed", "auto"}, graph.FoldWords), nui.DropdownOpts{}, func(v string) { graph.QuickFold(a, graph.FoldBase(v)) })
			})
			row(nui.T("Spacing"), func() {
				nui.Seg(func() string { return string(pr().Spacing) }, nui.Opts("compact", nui.T("Compact"), "spacious", nui.T("Spacious")), set(func(p *graph.Prefs, v string) { p.Spacing = graph.Spacing(v) }))
			})
			row(nui.T("Direction"), func() {
				nui.Seg(func() string { return string(pr().Dir) }, nui.Opts("lr", nui.T("Left to right"), "tb", nui.T("Top down")), set(func(p *graph.Prefs, v string) { p.Dir = graph.Dir(v) }))
			})
			row(nui.T("Idle"), func() {
				nui.CheckBox(func() bool { return pr().ShowAsleep }, func() string {
					if n := hidden(); n > 0 && !pr().ShowAsleep {
						return nui.T("Show {0} idle members", n)
					}
					return nui.T("Show idle members")
				}, func(on bool) { graph.SetPrefs(a, func(p *graph.Prefs) { p.ShowAsleep = on }) })
			})
			row("", func() {
				nui.Btn(nui.T("Tidy up"), "", nui.BtnDefault, nui.BtnMd).Tooltip(nui.T("Lay out again, forgetting dragged positions")).OnClick(func() {
					graph.Tidy(a)
					done()
				})
			})
		})
	})
}
