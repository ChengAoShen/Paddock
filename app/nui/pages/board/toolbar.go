package board

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/pages/board/graph"
)

// The board's own toolbar (canvas.tsx BoardBar): a glass bar inside the
// top of its section, the view switch on the left, the filters and the
// sort in the middle, New team on the right. The filters live in the
// route query and apply to all three views.
//
// Nothing in it may overlap at any width: as the bar narrows, the views
// lose their words, the sort its long name, then the sort and New team
// show their icons alone one after the other, then the filters fold into
// a ⋯ menu (on the timeline before its range buttons), then the range
// becomes a dropdown, then the sort folds too.

var views = []struct{ id, label, icon string }{
	{"graph", "Graph", "board"}, {"timeline", "Timeline", "chart.bar.xaxis"}, {"columns", "Columns", "rectangle.split.3x1"},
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
	var projects, programs, devices []nui.Option
	for _, pr := range w.Projects {
		projects = append(projects, nui.Option{Value: pr.ID, Label: pr.Name})
	}
	if hasUnsorted(w) {
		projects = append(projects, nui.Option{Value: nui.NoProject, Label: nui.T("Unsorted")})
	}
	seen := map[string]bool{}
	for _, a := range w.Agents {
		if !seen[a.Program] {
			seen[a.Program] = true
			programs = append(programs, nui.Option{Value: a.Program, Label: a.ProgramName})
		}
	}
	seenD := map[string]bool{}
	addD := func(d string) {
		if d != "" && !seenD[d] {
			seenD[d] = true
			devices = append(devices, nui.MachineOption(w, d))
		}
	}
	for _, a := range w.Agents {
		if a.Device != "" {
			addD(a.Device)
		} else {
			addD(w.Hub.Name)
		}
	}
	for _, d := range w.Devices {
		if d.Kind != "phone" && d.Kind != "desktop" {
			addD(d.Name)
		}
	}
	var sts []nui.Option
	for _, s := range statuses {
		sts = append(sts, nui.Option{Value: s[0], Label: nui.T(s[1])})
	}
	return []filterDef{
		{"project", nui.T("Project"), projects}, {"status", nui.T("Status"), sts},
		{"agent", nui.T("Agent type"), programs}, {"device", nui.T("Machine"), devices},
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

// foldSlack is the room kept in hand when a fold is chosen.
const foldSlack = 24

// fold is how far the bar folds, 0 (none of it) to 7.
type fold int

const (
	foldNone      fold = iota
	foldViewWords      // the views show icons alone
	foldSortShort      // the sort says a short word
	foldSortIcon       // the sort shows its icon alone (its name in the tooltip)
	foldIcons          // New team shows its icon alone too
	foldFilters        // the filters go into the ⋯ menu
	foldRangeMenu      // the timeline's range buttons become one dropdown
	foldSort           // the sort too
)

func toolbar(c *ui.Context, p *nui.Page, w *client.Workspace, f nui.BoardFilters, viewName string, drawerBtn bool, hiddenAsleep int) {
	k := nui.Tok(c)
	bar := nui.Glass(c, ui.Row(c).Absolute().Left(12).Right(12).Top(barTop).Height(barH).Padding(0, 8).Gap(8).Radius(nui.RBtn+8)).
		Background(over(k.GlassBG, k.WindowTint)).Label(nui.T("Board")).ZIndex(12)
	avail := bar.Bounds().W - 18
	if avail <= 0 {
		winW, _ := c.Size()
		avail = winW - nui.NavW - nui.AsideW - 70
	}
	defs := filterDefs(w)
	lv := chooseFold(p.App, c, defs, f, viewName, drawerBtn, newHere(w, viewName), avail)
	bar.Children(func() {
		if newHere(w, viewName) {
			// the Graph's "＋ New" menu (graph/newmenu.go), at the bar's left
			graph.NewButton(c, p, lv >= foldIcons)
			sep(c)
		}
		viewSwitch(c, p, viewName, lv >= foldViewWords)
		if viewName == "timeline" {
			rangeSwitch(c, p, lv >= foldRangeMenu)
		}
		sep(c)
		if lv < foldFilters {
			for _, d := range defs {
				filterDropdown(c, p, f, d)
			}
			if f.Any() {
				clearBtn(c, p)
			}
			sep(c)
		}
		if lv < foldSort {
			sortDropdown(p.App, c, lv)
		}
		if lv >= foldFilters {
			moreMenu(c, p, f, defs, lv >= foldSort)
		}
		if viewName == "graph" {
			layoutMenu(p.App, c, hiddenAsleep)
		}
		ui.Spacer(c).MinWidth(0)
		if !newHere(w, viewName) {
			// the Graph's "＋ New" at the left is the bar's one New button
			newTeam(c, p, f, lv >= foldIcons)
		}
		if drawerBtn {
			n := len(w.Approvals)
			b := nui.IconBtn(c, "sidebar.right", nui.T("Approvals and team messages"), 16)
			b.Children(func() {
				if n > 0 {
					nui.Badge(c, n, 15).Absolute().Top(-3).Right(-5)
				}
			})
			if b.Clicked() {
				pageStateOf(p.App).st.drawer = true
			}
		}
	})
}

// chooseFold measures the bar at each fold and takes the first that fits.
func chooseFold(a *nui.App, c *ui.Context, defs []filterDef, f nui.BoardFilters, viewName string, drawerBtn, newBtn bool, avail float32) fold {
	tw := func(s string, size float32, weight int) float32 {
		x, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
		return x
	}
	dd := func(s string) float32 { return tw(s, nui.FS, 400) + 12 + 6 + 12 + 8 + 2 }
	sortLabel := graph.SortWords[curSort(a)]
	width := func(lv fold) float32 {
		var n int
		var sum float32
		item := func(x float32) { sum += x; n++ }
		// The views.
		vw := float32(4 + 2*2 + 2)
		for _, v := range views {
			if lv >= foldViewWords {
				vw += 10 + 15 + 10
			} else {
				vw += 12 + 15 + 6 + tw(nui.T(v.label), nui.FSSm, 600) + 12
			}
		}
		if newBtn {
			item(graph.NewButtonWidth(c, lv >= foldIcons))
			item(1)
		}
		item(vw)
		if viewName == "timeline" {
			if lv >= foldRangeMenu {
				item(dd(rangeWord(pageStateOf(a).st.tl.rng)))
			} else {
				rw := float32(4 + 2*3)
				for _, r := range tlRanges() {
					rw += 10 + tw(rangeWord(r), nui.FSSm, 600) + 10
				}
				item(rw)
			}
		}
		item(1)
		if lv < foldFilters {
			for _, d := range defs {
				vals := *f.Get(d.key)
				text := d.title
				if len(vals) == 1 {
					for _, o := range d.opts {
						if o.Value == vals[0] {
							text = o.Label
						}
					}
				} else if len(vals) > 1 {
					text = nui.T("{0} selected", len(vals))
				}
				item(min(240, dd(text)))
			}
			if f.Any() {
				item(24)
			}
			item(1)
		}
		switch {
		case lv >= foldSort:
		case lv >= foldSortIcon:
			item(12 + 13 + 6 + 12 + 10 + 2)
		case lv >= foldSortShort:
			item(13 + 6 + dd(nui.T(sortShort[curSort(a)])))
		default:
			item(min(240, 13+6+dd(nui.T(sortLabel))))
		}
		if lv >= foldFilters {
			item(32)
		}
		if viewName == "graph" {
			item(32)
		}
		switch {
		case newBtn:
		case lv >= foldIcons:
			item(32)
		default:
			item(14 + 14 + 6 + tw(nui.T("New"), nui.FSSm, 600) + 14)
		}
		if drawerBtn {
			item(30)
		}
		return sum + float32(n-1)*8
	}
	for lv := foldNone; lv < foldSort; lv++ {
		// The measure runs a little short of the laid-out bar (borders, the
		// text's own rounding): keep that much in hand rather than truncate.
		if width(lv)+foldSlack <= avail {
			return lv
		}
	}
	return foldSort
}

// newHere says whether the bar has the Graph's "＋ New": with full
// permission, in every view (graph.NewMenuHost holds its menu where no
// Graph is drawn).
func newHere(w *client.Workspace, viewName string) bool {
	return nui.Can(w, "full")
}

func sep(c *ui.Context) {
	ui.Box(c).Size(1, 20).Background(nui.Tok(c).Hairline).Shrink(0)
}

func viewSwitch(c *ui.Context, p *nui.Page, cur string, iconsOnly bool) {
	k := nui.Tok(c)
	nui.Frost(c, ui.Row(c).Height(32).Padding(2).Gap(2).Radius(10).Shrink(0)).Label(nui.T("View")).Children(func() {
		for _, v := range views {
			v := v
			on := v.id == cur
			b := ui.ButtonBase(c.Key(v.id)).Height(26).Padding(0, 12).Gap(6).Radius(nui.RTab).Label(nui.T(v.label)).Tooltip(nui.T(v.label))
			if iconsOnly {
				b.Padding(0, 10)
			}
			if on {
				b.Background(k.SegOn).Shadow(0, 1, 3, 0, k.SegOnShadow).TextColor(k.Text)
			} else {
				b.TextColor(k.Text2)
				if b.Hovered() {
					b.Background(k.Hover)
				}
			}
			b.Children(func() {
				nui.Icon(c, v.icon, 15)
				if !iconsOnly {
					t := ui.Text(c, nui.T(v.label)).FontSize(nui.FSSm).SingleLine()
					if on {
						t.FontWeight(600)
					}
				}
			})
			if b.Clicked() && !on {
				id := v.id
				if id == "graph" {
					id = ""
				}
				p.Go(nui.BoardQuery(p, map[string]string{"view": id}))
			}
		}
	})
}

// rangeSwitch is the timeline's range, beside the view switch: 自动 (the
// earliest activity to now) and the jumps, 2 hours, today, this week; a
// dropdown when the bar is short of room. Choosing one fits it again.
func rangeSwitch(c *ui.Context, p *nui.Page, menu bool) {
	k := nui.Tok(c)
	ts := &pageStateOf(p.App).st.tl
	choose := func(r string) { ts.rng, ts.ppm, ts.scroll.X = r, 0, 0 }
	tip := func(r string) string {
		if r == "" {
			return nui.T("From the earliest activity to now")
		}
		return rangeWord(r)
	}
	if menu {
		var opts []nui.Option
		for _, r := range tlRanges() {
			opts = append(opts, nui.Option{Value: r, Label: rangeWord(r)})
		}
		v := ts.rng
		if nui.Dropdown(c.Key("rng"), &v, opts, nui.DropdownOpts{}).Label(nui.T("Time range")).Tooltip(nui.T("Time range")).Changed() {
			choose(v)
		}
		return
	}
	nui.Frost(c, ui.Row(c).Height(32).Padding(2).Gap(2).Radius(10).Shrink(0)).Label(nui.T("Time range")).Children(func() {
		for _, r := range tlRanges() {
			r := r
			on := ts.rng == r
			b := ui.ButtonBase(c.Key("rng"+r)).Height(26).Padding(0, 10).Radius(nui.RTab).Label(rangeWord(r)).Tooltip(tip(r))
			if on {
				b.Background(k.SegOn).Shadow(0, 1, 3, 0, k.SegOnShadow).TextColor(k.Text)
			} else {
				b.TextColor(k.Text2)
				if b.Hovered() {
					b.Background(k.Hover)
				}
			}
			b.Children(func() {
				t := ui.Text(c, rangeWord(r)).FontSize(nui.FSSm).SingleLine()
				if on {
					t.FontWeight(600)
				}
			})
			if b.Clicked() && !on {
				choose(r)
			}
		}
	})
}

func filterDropdown(c *ui.Context, p *nui.Page, f nui.BoardFilters, d filterDef) {
	vals := append([]string(nil), *f.Get(d.key)...)
	if nui.MultiDropdown(c.Key(d.key), &vals, d.opts, d.title, nui.DropdownOpts{}).Changed() {
		p.Go(nui.BoardQuery(p, map[string]string{d.key: join(vals)}))
	}
}

func join(vals []string) string {
	s := ""
	for i, v := range vals {
		if i > 0 {
			s += ","
		}
		s += v
	}
	return s
}

func clearBtn(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	b := kit.Well(c, ui.ButtonBase(c).Size(24, 24), 12).TextColor(k.Text2).Center().Shrink(0).
		Label(nui.T("Clear filters")).Tooltip(nui.T("Clear filters"))
	if b.Hovered() {
		b.TextColor(k.Text)
	}
	b.Children(func() { nui.Icon(c, "xmark", 12) })
	if b.Clicked() {
		p.Go(nui.BoardQuery(p, map[string]string{"project": "", "status": "", "agent": "", "device": ""}))
	}
}

// sortShort are the sorts' short names, for a narrow toolbar.
var sortShort = map[graph.SortMode]string{graph.SortAttention: "Attention", graph.SortRecent: "Recent", graph.SortName: "Name",
	graph.SortCost: "Cost", graph.SortCreated: "Created"}

func curSort(a *nui.App) graph.SortMode { return graph.CurrentPrefs(a).Sort }

func sortOptions() []nui.Option {
	var opts []nui.Option
	for _, m := range graph.SortModes {
		opts = append(opts, nui.Option{Value: string(m), Label: nui.T(graph.SortWords[m])})
	}
	return opts
}

// sortChoice is the sort's dropdown, choosing the graph's (and so the
// board's) sort.
func sortChoice(a *nui.App, c *ui.Context, o nui.DropdownOpts) ui.Element {
	v := string(curSort(a))
	d := nui.Dropdown(c.Key("sort"), &v, sortOptions(), o)
	if d.Changed() {
		graph.SetPrefs(a, func(p *graph.Prefs) { p.Sort = graph.SortMode(v) })
	}
	return d
}

func sortDropdown(a *nui.App, c *ui.Context, lv fold) {
	// Past the short word the sort keeps it, and truncates where the bar
	// is short of room (the bar's measure runs wide: an icon alone was
	// chosen with room to spare); its whole name is its tooltip.
	o := nui.DropdownOpts{Icon: "unfold_more", Label: ""}
	if lv >= foldSortShort {
		o.Text = nui.T(sortShort[curSort(a)])
	}
	// Counted at its icon, it shows its icon: the short word cut to
	// "Attent…" read as a fault (English, 1440 wide).
	if lv >= foldSortIcon {
		o.IconOnly = true
	}
	sortChoice(a, c, o).Tooltip(nui.T("Sort") + " · " + nui.T(graph.SortWords[curSort(a)])).Label(nui.T("Sort")).MinWidth(0).Shrink(1)
}

// moreMenu is the ⋯ of a narrow bar: the filters, and the sort when that
// folded too, in a glass popover.
func moreMenu(c *ui.Context, p *nui.Page, f nui.BoardFilters, defs []filterDef, withSort bool) {
	k := nui.Tok(c)
	b := nui.Frost(c, ui.ButtonBase(c).Size(32, 32).Radius(nui.RBtn).Center().Shrink(0)).Label(nui.T("Filters")).Tooltip(nui.T("Filters"))
	if f.Any() {
		b.BorderColor(k.AccentLine).TextColor(k.AccentInk)
	} else {
		b.TextColor(k.Text2)
	}
	if b.Hovered() {
		b.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	b.Children(func() {
		nui.Icon(c, "filter", 15)
		n := 0
		for _, key := range nui.BoardFilterKeys {
			n += len(*f.Get(key))
		}
		if n > 0 {
			nui.Dot(c, k.Accent, 6).Absolute().Top(4).Right(4)
		}
	})
	if b.Clicked() {
		pageStateOf(p.App).st.more = !pageStateOf(p.App).st.more
	}
	ui.PopoverBase(c, b, &pageStateOf(p.App).st.more, func(panel ui.Element) {
		nui.Glass(c, panel.Margin(8, 0, 0, 0).Padding(16).Gap(8).Radius(nui.RTile)).Background(k.SheetBG.Alpha(.97))
		grid := func(label string, ctl func()) {
			ui.Row(c.Key(label)).Gap(16).Children(func() {
				ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text2).Width(96).SingleLine()
				ctl()
			})
		}
		for _, d := range defs {
			d := d
			grid(d.title, func() { filterDropdown(c, p, f, d) })
		}
		if f.Any() {
			ui.Row(c).Children(func() {
				ui.Spacer(c)
				if nui.Btn(c, nui.T("Clear filters"), "xmark", nui.BtnDefault, nui.BtnSm).Clicked() {
					p.Go(nui.BoardQuery(p, map[string]string{"project": "", "status": "", "agent": "", "device": ""}))
				}
			})
		}
		if withSort {
			grid(nui.T("Sort"), func() {
				sortChoice(p.App, c, nui.DropdownOpts{Icon: "unfold_more"})
			})
		}
	})
}

func newTeam(c *ui.Context, p *nui.Page, f nui.BoardFilters, iconOnly bool) {
	label := nui.T("New")
	var b ui.Element
	if iconOnly {
		b = nui.Btn(c, "", "plus", nui.BtnPrimary, nui.BtnMd).Width(32).Padding(0).Justify(ui.Center).Label(label).Tooltip(label)
	} else {
		b = nui.Btn(c, label, "plus", nui.BtnPrimary, nui.BtnMd).Padding(0, 14)
	}
	if b.Clicked() {
		at := nui.NewAt{Anchor: b.Bounds()}
		if len(f.Project) == 1 {
			at.Project = f.Project[0]
		}
		p.App.OpenNew(at)
	}
}

// ── The graph's layout menu ─────────────────────────────────

func opts[T ~string](list []T, words map[T]string) []nui.Option {
	var o []nui.Option
	for _, v := range list {
		o = append(o, nui.Option{Value: string(v), Label: nui.T(words[v])})
	}
	return o
}

// layoutMenu is the graph's layout, in a glass popover: grouping,
// folding, spacing, direction, and lay out again (canvas.tsx LayoutMenu).
func layoutMenu(a *nui.App, c *ui.Context, hiddenAsleep int) {
	k := nui.Tok(c)
	b := nui.Frost(c, ui.ButtonBase(c).Size(32, 32).Radius(nui.RBtn).Center().Shrink(0)).Label(nui.T("Layout")).Tooltip(nui.T("Layout"))
	b.TextColor(k.Text)
	if pageStateOf(a).layoutOpen {
		b.BorderColor(k.AccentLine)
	} else if b.Hovered() {
		b.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	b.Children(func() { nui.Icon(c, "square.grid.2x2", 15) })
	if b.Clicked() {
		pageStateOf(a).layoutOpen = !pageStateOf(a).layoutOpen
	}
	pr := graph.CurrentPrefs(a)
	ui.PopoverBase(c, b, &pageStateOf(a).layoutOpen, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomRight, ui.AnchorTopRight)
		nui.Glass(c, panel.Margin(8, 0, 0, 0).Padding(16).Radius(nui.RTile)).Background(k.SheetBG.Alpha(.97))
		ui.Grid(c).Columns(2).GapX(16).GapY(8).AlignItems(ui.Center).Children(func() {
			label := func(s string) { ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine() }
			label(nui.T("Group"))
			group := string(pr.GroupBy)
			if nui.Dropdown(c.Key("group"), &group, opts(graph.GroupBys, graph.GroupWords), nui.DropdownOpts{}).Changed() {
				graph.SetPrefs(a, func(p *graph.Prefs) { p.GroupBy = graph.GroupBy(group) })
			}
			label(nui.T("Folding"))
			base := string(pr.Base)
			if nui.Dropdown(c.Key("fold"), &base, opts([]graph.FoldBase{"open", "closed", "auto"}, graph.FoldWords), nui.DropdownOpts{}).Changed() {
				graph.QuickFold(a, graph.FoldBase(base))
			}
			label(nui.T("Spacing"))
			spacing := string(pr.Spacing)
			if nui.Seg(c.Key("spacing"), &spacing, nui.Opts("compact", nui.T("Compact"), "spacious", nui.T("Spacious"))).Changed() {
				graph.SetPrefs(a, func(p *graph.Prefs) { p.Spacing = graph.Spacing(spacing) })
			}
			label(nui.T("Direction"))
			dir := string(pr.Dir)
			if nui.Seg(c.Key("dir"), &dir, nui.Opts("lr", nui.T("Left to right"), "tb", nui.T("Top down"))).Changed() {
				graph.SetPrefs(a, func(p *graph.Prefs) { p.Dir = graph.Dir(dir) })
			}
			label(nui.T("Idle"))
			showAsleep := pr.ShowAsleep
			asleepLabel := nui.T("Show idle members")
			if !showAsleep && hiddenAsleep > 0 {
				asleepLabel = nui.T("Show {0} idle members", hiddenAsleep)
			}
			if nui.CheckBox(c.Key("show-asleep"), &showAsleep, asleepLabel).Changed() {
				graph.SetPrefs(a, func(p *graph.Prefs) { p.ShowAsleep = showAsleep })
			}
			ui.Box(c)
			if nui.Btn(c, nui.T("Tidy up"), "", nui.BtnDefault, nui.BtnMd).Tooltip(nui.T("Lay out again, forgetting dragged positions")).
				AlignSelf(ui.Start).Clicked() {
				graph.Tidy(a)
				pageStateOf(a).layoutOpen = false
			}
		})
	})
}
