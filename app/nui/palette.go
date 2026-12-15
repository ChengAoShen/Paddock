package nui

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The command palette (⌘K, pages/palette.tsx): actions, the pages, the
// tasks and the sessions by name, and the messages of every conversation
// by their text (the source's full-text search, as Conversations
// searches). Up and Down choose, Enter runs, Escape closes.
//
// MyGo's ui/command palette has no icons, groups or rows of two lines, so
// the palette is drawn here.

type paletteState struct {
	open  bool
	query string
	sel   int
	last  string // the query sel was chosen for
}

// OpenPalette opens the palette (⌘K, the menu bar's Command Palette).
func (a *App) OpenPalette() { a.palette = paletteState{open: true} }

type paletteItem struct {
	group                  string
	icon, logo, name       string
	label, sub, hint, snip string
	to                     string
	run                    func()
}

// palettePages are the pages the palette goes to, with their icons: at
// /<head>, or at path when it is set.
var palettePages = []struct{ head, icon, path string }{
	{"reports", "task_alt", ""}, {"board", "board", ""}, {"sessions", "bubble", ""}, {"deliverables", "photo.on.rectangle", ""}, {"routing", "chart", ""},
	{"agents", "cpu", ""}, {"devices", "device", ""}, {"library", "books.vertical", ""}, {"settings", "gearshape", ""},
}

// paletteScope reads a scope typed before the query: '@' the agents, '#'
// the projects, '>' the actions; 0 for none.
func paletteScope(query string) (scope byte, q string) {
	q = strings.TrimSpace(query)
	if q != "" && strings.ContainsRune("@#>", rune(q[0])) {
		return q[0], strings.TrimSpace(q[1:])
	}
	return 0, q
}

func (a *App) paletteItems() []paletteItem {
	scope, typed := paletteScope(a.palette.query)
	q := strings.ToLower(typed)
	match := func(s ...string) bool {
		return q == "" || strings.Contains(strings.ToLower(strings.Join(s, " ")), q)
	}
	var items []paletteItem
	add := func(it paletteItem) {
		if match(it.label, it.sub, it.hint) {
			items = append(items, it)
		}
	}
	w := a.Workspace()
	switch scope {
	case '>':
		return a.paletteActions(match)
	case '#':
		if w != nil {
			for _, p := range w.Projects {
				add(paletteItem{group: T("Projects"), icon: "folder", label: p.Name, sub: p.Path, to: "/board?project=" + p.ID})
			}
		}
		return items
	case '@':
		if w != nil {
			items = a.paletteAgents(w, match)
		}
		return items
	}
	if q == "" && w != nil {
		// Nothing typed: the conversations of late first.
		items = append(items, a.paletteRecent(w)...)
	}
	items = append(items, a.paletteActions(match)...)
	// Pages.
	for _, p := range palettePages {
		to, label := "/"+p.head, TitleOf(p.head)
		if p.path != "" {
			to = p.path
		}
		if p.head == "browser" {
			label = T("Browser") // inside Extensions, no page of its own
		}
		add(paletteItem{group: T("Go to"), icon: p.icon, label: label, to: to})
	}
	if w == nil {
		return items
	}
	if q == "" {
		return items // the tasks, conversations and projects when searched for
	}
	for _, p := range w.Projects {
		add(paletteItem{group: T("Projects"), icon: "folder", label: p.Name, sub: p.Path, to: "/board?project=" + p.ID})
	}
	for _, t := range w.Tasks {
		if t.Lead == "" {
			continue
		}
		sub := ""
		for _, p := range w.Projects {
			if p.ID == t.ProjectID {
				sub = p.Name
			}
		}
		add(paletteItem{group: T("Tasks"), icon: "list.bullet", label: t.Title, sub: sub, to: "/session/" + t.Lead})
	}
	items = append(items, a.paletteAgents(w, match)...)
	// Messages: the full-text search of the conversations, for a query
	// of two characters or more.
	if len([]rune(q)) >= 2 {
		// searched for when the typing pauses; a newer search cancels
		// an older one still going on
		query := a.Settle("palette.q", strings.TrimSpace(a.palette.query), SearchDelay)
		d := LoadLatest(a, "palette:msgs", "palette:msgs:"+query, func(ctx context.Context, s client.Source) ([]client.ConversationRow, error) {
			cv, ok := s.(client.WorkspaceAPI)
			if !ok || len([]rune(query)) < 2 {
				return nil, nil
			}
			return cv.List(ctx, client.ConvFilter{Archived: "all", Limit: 50}, query)
		})
		n := 0
		for _, r := range d.Value {
			if r.Snippet == "" || n >= 12 {
				continue
			}
			n++
			label := r.Title
			if r.ParentID != "" || r.Origin != "" || label == "" {
				label = r.Name + " · " + r.Title
			}
			items = append(items, paletteItem{group: T("Messages"), logo: r.Icon, name: r.ProgramName, label: label, snip: r.Snippet, to: "/session/" + r.ID})
		}
	}
	return items
}

// paletteAgents are the conversations, then the sub-agents the programs
// run (their parent's conversation, at their card).
func (a *App) paletteAgents(w *client.Workspace, match func(...string) bool) []paletteItem {
	var items []paletteItem
	for _, sub := range []bool{false, true} {
		for _, ag := range w.Agents {
			if InProgram(ag) != sub {
				continue
			}
			if it := a.paletteAgent(w, ag); match(it.label, it.sub, it.hint) {
				items = append(items, it)
			}
		}
	}
	return append(items, a.paletteEnded(w, match)...)
}

// paletteEnded are the sub-agents that ended, eight of the latest: no
// list keeps them but the Graph (client.Workspace.EndedSubs). Each opens
// its record beside its parent, as any sub-agent does (OpenAgent).
func (a *App) paletteEnded(w *client.Workspace, match func(...string) bool) []paletteItem {
	ended := slices.Clone(w.EndedSubs)
	sort.SliceStable(ended, func(i, j int) bool { return ended[i].Updated.After(ended[j].Updated) })
	var items []paletteItem
	for _, ag := range ended {
		if len(items) >= 8 {
			break
		}
		if !InProgram(ag) {
			continue
		}
		it := a.paletteAgent(w, ag)
		it.group, it.hint = T("Ended sub-agents"), AgoText(ag.Updated)
		if match(it.label, it.sub, it.hint) {
			items = append(items, it)
		}
	}
	return items
}

// paletteActions are the palette's actions.
func (a *App) paletteActions(match func(...string) bool) []paletteItem {
	var items []paletteItem
	add := func(it paletteItem) {
		if match(it.label, it.sub, it.hint) {
			items = append(items, it)
		}
	}
	acts := T("Actions")
	add(paletteItem{group: acts, icon: "plus", label: T("New…"), hint: "⌘N", run: func() { a.OpenNew(NewAt{}) }})
	add(paletteItem{group: acts, icon: "bell", label: T("Next conversation needing attention"), hint: "⌘J", run: a.NextAttention})
	if a.CanReclaimMembers() && Can(a.Workspace(), "full") {
		add(paletteItem{group: acts, icon: "moon", label: T("Sleep all idle agents"), run: a.SleepAllIdle})
	}
	add(paletteItem{group: acts, icon: "import", label: T("Import conversations from other agents"), to: "/sessions?import=1"})
	if ok, _ := a.CanPairPhone(); ok {
		add(paletteItem{group: acts, icon: "qrcode", label: T("Pair your phone"), run: a.OpenPairPhone})
	}
	sidebar := T("Hide sidebar")
	if a.nav.collapsed {
		sidebar = T("Show sidebar")
	}
	add(paletteItem{group: acts, icon: "sidebar.left", label: sidebar, hint: "⌥⌘S", run: a.ToggleNav})
	if term, ok := a.b.(Terminals); ok {
		add(paletteItem{group: acts, icon: "terminal", label: T("Open Shell"), run: func() { go func() { _ = term.OpenTerminal("") }() }})
	}
	dark := T("Dark")
	theme := "dark"
	if a.themeKey != "" && strings.HasSuffix(a.themeKey, "/dark") {
		dark, theme = T("Light"), "light"
	}
	add(paletteItem{group: acts, icon: "moon", label: T("Appearance") + ": " + dark, run: func() {
		a.SaveSettings(func(s *Settings) { s.Theme = theme })
	}})
	add(paletteItem{group: acts, icon: "magnifyingglass", label: T("Filter the projects"), hint: "⌘⇧F", run: a.FilterTree})
	add(paletteItem{group: acts, icon: "forum", label: T("Report a problem…"), to: "/settings?report=1"})
	return items
}

// paletteAgent is an agent's row: its conversation, or for a sub-agent its
// program runs, its parent's at its card.
func (a *App) paletteAgent(w *client.Workspace, ag client.Agent) paletteItem {
	sub := ag.ProgramName
	for _, t := range w.Tasks {
		if t.ID == ag.TaskID {
			sub = t.Title + " · " + ag.ProgramName
		}
	}
	it := paletteItem{group: T("Conversations"), logo: ag.Icon, name: ag.ProgramName, label: RoleName(ag), sub: sub, hint: ag.Model, to: "/session/" + ag.ID}
	if InProgram(ag) {
		// Its record beside its parent, or its parent at its card
		// (OpenAgent: the one way to open an agent).
		it.group, it.to = T("Sub-agents"), ""
		for _, p := range w.Agents {
			if p.ID == ag.ParentID {
				it.sub = T("Sub-agent of {0}", RoleName(p))
			}
		}
		it.run = func() { OpenAgent(a, ag, false) }
	}
	return it
}

// paletteRecent are the eight conversations updated last.
func (a *App) paletteRecent(w *client.Workspace) []paletteItem {
	var ags []client.Agent
	for _, ag := range w.Agents {
		if !IsHistory(ag) && !InProgram(ag) && !ag.Planned {
			ags = append(ags, ag)
		}
	}
	sort.SliceStable(ags, func(i, j int) bool { return ags[i].Updated.After(ags[j].Updated) })
	var out []paletteItem
	for _, ag := range ags[:min(len(ags), 8)] {
		it := a.paletteAgent(w, ag)
		it.group, it.hint = T("Recent"), AgoText(ag.Updated)
		out = append(out, it)
	}
	return out
}

func (a *App) paletteView(c *ui.Context) {
	if !a.palette.open {
		return
	}
	k := Tok(c)
	items := a.paletteItems()
	if len(items) > 60 {
		items = items[:60]
	}
	if a.palette.last != a.palette.query {
		a.palette.sel, a.palette.last = 0, a.palette.query
	}
	if a.palette.sel >= len(items) {
		a.palette.sel = max(len(items)-1, 0)
	}
	choose := func(it paletteItem) {
		a.palette.open = false
		if it.run != nil {
			it.run()
		}
		if it.to != "" {
			a.Go(it.to)
		}
	}
	var picked *paletteItem
	GuardDialog(c, &a.palette.open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim).AlignItems(ui.Start).Justify(ui.Start).PaddingTop(80)
		bg := k.SheetBG.Alpha(.97)
		panel.Width(600).MaxWidthPercent(94).MaxHeight(500).Padding(8).Gap(6).Radius(16).Background(bg).Border(1, k.Hairline).
			Shadow(0, 20, 60, 0, ui.RGBA(0, 0, 0, .2)).Margin(0, ui.Auto).Label(T("Search"))
		ui.Row(c).Height(40).Padding(0, 10).Gap(8).Radius(RTile).Background(k.Well).Children(func() {
			Icon(c, "magnifyingglass", 15).TextColor(k.Text3)
			in := ui.TextInput(c, &a.palette.query).Placeholder(T("Search · @ Agent · # Project · > Action")).AutoFocus().Grow(1).
				Background(ui.Transparent).Border(0, ui.Transparent)
			if in.Shortcut(0, ui.KeyDown) && a.palette.sel < len(items)-1 {
				a.palette.sel++
			}
			if in.Shortcut(0, ui.KeyUp) && a.palette.sel > 0 {
				a.palette.sel--
			}
			if in.Submitted() && a.palette.sel < len(items) {
				it := items[a.palette.sel]
				picked = &it
			}
		})
		Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(1).Children(func() {
				if len(items) == 0 {
					ui.Text(c, T("No matches")).FontSize(FSSm).TextColor(k.Text3).Padding(10)
				}
				last := ""
				for i, it := range items {
					if it.group != last {
						last = it.group
						SectLabel(c.Key("g:"+it.group), it.group).Padding(8, 10, 4, 10)
					}
					row := ui.ButtonBase(c.Key(it.group+"|"+it.to+"|"+it.label)).MinHeight(34).Padding(5, 10).Gap(10).Radius(RBtn).Justify(ui.Start)
					if i == a.palette.sel {
						row.Background(k.AccentSoft)
					} else if row.Hovered() {
						row.Background(k.Hover)
					}
					row.Children(func() {
						if it.logo != "" {
							Mark(c, it.logo, it.name, 18)
						} else {
							Icon(c, it.icon, 15).TextColor(k.Text2)
						}
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Row(c).Gap(8).Children(func() {
								ui.Text(c, it.label).TextColor(k.Text).SingleLine().Shrink(1)
								if it.sub != "" {
									Faint(c, it.sub).SingleLine().Shrink(2)
								}
							})
							if it.snip != "" {
								Highlight(c, it.snip, strings.TrimSpace(a.palette.query), ui.Span{Size: FSXs, Color: k.Text2}).SingleLine()
							}
						})
						if it.hint != "" {
							Faint(c, it.hint).SingleLine().Shrink(0)
						}
					})
					if row.Clicked() {
						it := it
						picked = &it
					}
				}
			})
		})
	})
	if picked != nil {
		choose(*picked)
	}
	if !a.palette.open {
		a.palette.query = ""
	}
}
