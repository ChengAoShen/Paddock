package nui

import (
	"context"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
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
	open  *ui.Signal[bool]
	query *ui.Signal[string]
}

func (p *paletteState) init() { p.open, p.query = ui.NewSignal(false), ui.NewSignal("") }

// OpenPalette opens the palette (⌘K, the menu bar's Command Palette).
func (a *App) OpenPalette() {
	a.palette.query.Set("")
	a.palette.open.Set(true)
}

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

// paletteItems are the rows for what is typed; found are the
// conversations whose messages have it.
func (a *App) paletteItems(found []client.ConversationRow) []paletteItem {
	scope, typed := paletteScope(a.palette.query.Get())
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
		n := 0
		for _, r := range found {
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
	add(paletteItem{group: acts, icon: "plus", label: T("New…"), hint: KeysText("⌘N"), run: func() { a.OpenNew(NewAt{}) }})
	add(paletteItem{group: acts, icon: "bell", label: T("Next conversation needing attention"), hint: KeysText("⌘J"), run: a.NextAttention})
	add(paletteItem{group: acts, icon: "import", label: T("Import conversations from other agents"), to: "/sessions?import=1"})
	if ok, _ := a.CanPairPhone(); ok {
		add(paletteItem{group: acts, icon: "qrcode", label: T("Pair your phone"), run: a.OpenPairPhone})
	}
	sidebar := T("Hide sidebar")
	if a.nav.collapsed.Get() {
		sidebar = T("Show sidebar")
	}
	add(paletteItem{group: acts, icon: "sidebar.left", label: sidebar, hint: KeysText("⌥⌘S"), run: a.ToggleNav})
	if term, ok := a.b.(Terminals); ok {
		add(paletteItem{group: acts, icon: "terminal", label: T("Open Shell"), run: func() { go func() { _ = term.OpenTerminal("") }() }})
	}
	dark := T("Dark")
	theme := "dark"
	if ui.Current().Theme().Dark {
		dark, theme = T("Light"), "light"
	}
	add(paletteItem{group: acts, icon: "moon", label: T("Appearance") + ": " + dark, run: func() {
		a.SaveSettings(func(s *Settings) { s.Theme = theme })
	}})
	add(paletteItem{group: acts, icon: "magnifyingglass", label: T("Filter the projects"), hint: KeysText("⌘⇧F"), run: a.FilterTree})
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

func (it paletteItem) key() string { return it.group + "|" + it.to + "|" + it.label }

// paletteView is the palette over the frame, while it is open.
func (a *App) paletteView() {
	open, query := a.palette.open, a.palette.query
	GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		k := Tok()
		// Messages: the full-text search of the conversations, for a query
		// of two characters or more, once the typing pauses; a newer search
		// cancels an older one still going on.
		settled := Settled(a, query.Get, SearchDelay)
		found := LoadLatest(a, func() (string, Fetch[[]client.ConversationRow]) {
			scope, q := paletteScope(settled.Get())
			if scope != 0 || len([]rune(q)) < 2 {
				return "", nil
			}
			return "palette:msgs:" + q, func(ctx context.Context, s client.Source) ([]client.ConversationRow, error) {
				cv, ok := s.(client.WorkspaceAPI)
				if !ok {
					return nil, nil
				}
				return cv.List(ctx, client.ConvFilter{Archived: "all", Limit: 50}, q)
			}
		})
		// The rows, the first of a group headed: what they run is new on
		// every read, and no change of theirs.
		items := ui.NewMemoFunc(func() []paletteItem {
			all := a.paletteItems(found.Value())
			return all[:min(len(all), 60)]
		}, func(x, y []paletteItem) bool { return slices.EqualFunc(x, y, paletteItem.Equal) })
		cursor := NewListCursor(query, func() int { return len(items.Get()) }, false)
		chosen := func() string {
			if l := items.Get(); len(l) > 0 {
				return l[cursor.At()].key()
			}
			return ""
		}
		run := func(it paletteItem) {
			done()
			if it.run != nil {
				it.run()
			}
			if it.to != "" {
				a.Go(it.to)
			}
		}
		backdrop.Style(style.Background(k.Scrim), style.Align(style.Center), style.Justify(style.Start), style.Padding(80, 0, 0, 0))
		panel.Style(style.Width(600), style.MaxWidth(style.Percent(94)), style.MaxHeight(500), style.Padding(8), style.Gap(6), style.Radius(16), style.Background(k.SheetBG.Alpha(.97)),
			style.BorderWidth(1), style.BorderColor(k.Hairline), style.Shadow(style.BoxShadow{Y: 20, Blur: 60, Color: style.RGBA(0, 0, 0, .2)})).Label(T("Search"))
		ui.Row().Style(style.Height(40), style.Padding(0, 10), style.Gap(8), style.Radius(RTile), style.Background(k.Well), style.NoShrink(true)).Children(func() {
			Icon("magnifyingglass", 15).Style(style.TextColor(k.Text3))
			cursor.Input(T("Search · @ Agent · # Project · > Action"), func(at int) { run(items.Peek()[at]) }).Style(style.Padding(0, 10))
		})
		Scroll().Style(style.Shrink(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Gap(1)).Children(func() {
				ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
					ui.Text(T("No matches")).Style(style.FontSize(FSSm), style.TextColor(k.Text3), style.Padding(10))
				})
				type headed struct {
					paletteItem
					first bool
				}
				rows := ui.NewMemoFunc(func() []headed {
					var out []headed
					last := ""
					for _, it := range items.Get() {
						out = append(out, headed{it, it.group != last})
						last = it.group
					}
					return out
				}, func(x, y []headed) bool {
					return slices.EqualFunc(x, y, func(x, y headed) bool { return x.first == y.first && x.Equal(y.paletteItem) })
				})
				ui.For(rows, func(r headed) string { return r.key() }, func(r headed) {
					if r.first {
						SectLabel(r.group).Style(style.Padding(8, 10, 4, 10))
					}
					on := func() bool { return chosen() == r.key() }
					row := a.paletteRow(r.paletteItem, on).OnClick(func() { run(r.paletteItem) })
					ui.Watch(on, func(on, _ bool) {
						if on {
							row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
				})
			})
		})
	})
}

// Equal compares what the rows show, not what they run.
func (it paletteItem) Equal(o paletteItem) bool {
	it.run, o.run = nil, nil
	return reflect.DeepEqual(it, o)
}

func (a *App) paletteRow(it paletteItem, on func() bool) ui.Element {
	k := Tok()
	return ui.ButtonBase().Style(style.MinHeight(34), style.Padding(5, 10), style.Gap(10), style.Radius(RBtn), style.Justify(style.Start), style.Hover(style.Background(k.Hover)),
		style.When(on, style.Background(k.AccentSoft), style.Hover(style.Background(k.AccentSoft)))).Children(func() {
		if it.logo != "" {
			Mark(it.logo, it.name, 18)
		} else {
			Icon(it.icon, 15).Style(style.TextColor(k.Text2))
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Text(it.label).Style(style.TextColor(k.Text), style.SingleLine(true), style.Shrink(1))
				if it.sub != "" {
					Faint(it.sub).Style(style.SingleLine(true), style.Shrink(2))
				}
			})
			if it.snip != "" {
				Highlight(it.snip, func() string { return strings.TrimSpace(a.palette.query.Get()) }, style.Of(style.FontSize(FSXs), style.TextColor(k.Text2))).Style(style.SingleLine(true))
			}
		})
		if it.hint != "" {
			Faint(it.hint).Style(style.SingleLine(true), style.NoShrink(true))
		}
	})
}
