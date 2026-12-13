package graph

// The "＋ New" menu (the owner's design of 2026-12-10): one menu makes
// everything on the Graph. It opens from the toolbar's "＋ New" (or N),
// from the ＋ beside a project region's title (it makes things in that
// project), from the ＋ at a card's bottom right (under that agent) and
// from a right click on the background (there). A search box on top
// filters it; typing a program or a role ("Codex", "reviewer") offers a
// draft of it, which Enter adds.
//
//	New conversation   a project and a program; it starts at once
//	Blank Agent        a draft, its editor open
//	From template      Single · Lead + workers · Executor + advisor · Versions:
//	                   drafts with their lines and roles set
//	New project        open a folder · a new empty folder · clone a git URL

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
)

// newWhere is where the menu makes things.
type newWhere struct {
	kind    string  // "toolbar", "region", "node" or "bg"
	project string  // a region's project id
	parent  string  // a card's agent (or draft): what is made goes under it
	sx, sy  float32 // the point a draft goes to (view units): the click, or the view's centre
}

// newMenu is the Graph's "＋ New" menu: where it opens and for what; the
// menu itself is the shared one.
type newMenu struct {
	m      newmenu.Menu
	x, y   float32 // where it opens, in the view's units
	at     newWhere
	was    bool      // open in the last frame it was drawn
	closed time.Time // when it last closed (the toolbar's button does not open it again at once)
}

// newAsk is the toolbar's "＋ New" asking the Graph to open the menu
// under it (the toolbar is the board's: board/toolbar.go).

// NewButton is the Graph toolbar's "＋ New", at its left, in the accent
// colour: the bar's one New button. iconOnly where the toolbar is narrow. A
// second click closes the menu. It opens the menu in every view: where the
// Graph is not drawn (the timeline, the columns, an empty or all-asleep
// board), NewMenuHost holds it.
func NewButton(c *ui.Context, p *nui.Page, iconOnly bool) ui.Element {
	label := nui.T("New")
	var b ui.Element
	if iconOnly {
		b = nui.Btn(c, "", "plus", nui.BtnPrimary, nui.BtnMd).Width(32).Padding(0).Justify(ui.Center)
	} else {
		b = nui.Btn(c, label, "plus", nui.BtnPrimary, nui.BtnMd).Padding(0, 14)
	}
	b.Label(label).Tooltip(label + " (N)").Shrink(0)
	if b.Clicked() {
		if s := pageStateOf(p.App).menuAt; s != nil && (s.nm.m.IsOpen() || c.Now().Sub(s.nm.closed) < 400*time.Millisecond) {
			s.nm.m.Close()
		} else {
			pageStateOf(p.App).newAsk.on, pageStateOf(p.App).newAsk.r = true, b.Bounds()
			c.Invalidate()
		}
	}
	return b
}

// NewMenuHost holds the "＋ New" menu where the board draws no Graph: the
// timeline, the columns, a board with no tasks or with every agent asleep.
// It is the same menu; a draft made in it opens on the Graph (the board
// goes to the Graph view and selects it there).
func NewMenuHost(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	if w == nil || p.Phone {
		return
	}
	root := ui.Box(c).Absolute().Left(0).Top(0).Size(0, 0)
	s := ui.Local(root, "graph-newmenu", newState)
	if s.epoch != epoch {
		*s = newState()
	}
	s.host = true
	pageStateOf(p.App).menuAt = s
	g := &gview{c: c, p: p, k: nui.Tok(c), w: w, s: s, now: c.Now(), root: root}
	g.canFull = w.Hub.Perm == "" || w.Hub.Perm == "full"
	g.drafts = client.DraftAgents(w)
	s.rootB = root.Bounds()
	root.Children(func() {
		g.newMenuView()
		s.fp.Dialog(c, p, w)
	})
}

// NewButtonWidth is the button's width, for the toolbar's measure.
func NewButtonWidth(c *ui.Context, iconOnly bool) float32 {
	if iconOnly {
		return 32
	}
	w, _ := c.MeasureText(0, ui.Span{Text: nui.T("New"), Size: nui.FSSm, Weight: 600})
	return 14 + 14 + 6 + w + 14
}

// canNew says whether the menu has anything to offer here.
func (g *gview) canNew() bool {
	return !g.p.Phone && g.canFull
}

// openNew opens the menu at (x, y) of the view for at.
func (g *gview) openNew(at newWhere, x, y float32) {
	s := g.s
	if !g.canNew() {
		return
	}
	s.nm.x, s.nm.y, s.nm.at, s.nm.was = x, y, at, true
	s.nm.m.Open()
	s.lastInput = g.now
	s.hoverID = ""
}

// openNewFromToolbar opens the menu under the toolbar's button (or, with
// N, at the view's top left), making things at the view's centre.
func (g *gview) openNewFromToolbar(r ui.Rect) {
	s := g.s
	x, y := float32(16), s.top(false)+8
	if r.W > 0 {
		x, y = r.X-s.rootB.X, r.Y+r.H+6-s.rootB.Y
	}
	g.openNew(newWhere{kind: "toolbar", sx: s.W / 2, sy: (s.H + s.top(false)) / 2}, x, y)
}

// templates are the menu's templates: their key, words and icon.
var templates = []struct{ key, label, hint, icon string }{
	{"single", "Single", "One agent", "person.crop.circle"},
	{"lead", "Lead + workers", "A lead that hands work to two workers", "circle.hexagongrid"},
	{"advised", "Executor + advisor", "An agent and an advisor it consults", "suggest"},
	{"versions", "Versions", "Two agents try the task; a lead keeps the best", "branch"},
}

// roleWords are the words typed for a role, in both languages.
var roleWords = []struct{ role, label, words string }{
	{client.DraftLead, "Add a lead", "lead 主控 负责人"},
	{client.DraftWorker, "Add a member", "member worker 成员 队友"},
	{client.DraftReviewer, "Add a reviewer", "reviewer review 审查 审查人"},
	{client.DraftAdvisor, "Add an advisor", "advisor 顾问"},
}

func roleIcon(role string) string {
	switch role {
	case client.DraftReviewer:
		return "magnifyingglass"
	case client.DraftAdvisor:
		return "suggest"
	case client.DraftLead:
		return "circle.hexagongrid"
	}
	return "person.crop.circle"
}

// installed are the agent programs installed, once each.
func installed(w *client.Workspace) []client.Program {
	var out []client.Program
	seen := map[string]bool{}
	for _, p := range w.Programs {
		if p.Installed && !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	return out
}

// projectAt is the project the menu makes things in: the region's, the
// card's, or the one of the region at its point.
func (g *gview) projectAt(at newWhere) string {
	switch {
	case at.project != "":
		return at.project
	case at.parent != "":
		if a := g.findAgent(at.parent); a != nil {
			if t := findTask(g.w, a.TaskID); t != nil {
				return t.ProjectID
			}
			if d := client.DraftOf(g.w, *a); d != nil {
				return "p:" + nonEmptyStr(d.Repo, d.Dir)
			}
		}
	}
	s := g.s
	if s.L == nil || CurrentPrefs(g.p.App).GroupBy != ByProject {
		return ""
	}
	wx, wy := (at.sx-s.v.tx)/s.v.k, (at.sy-s.v.ty)/s.v.k
	for _, gr := range s.L.Groups {
		if gr.Level == "region" && strings.HasPrefix(gr.Key, "p:") && wx >= gr.X && wx <= gr.X+gr.W && wy >= gr.Y && wy <= gr.Y+gr.H {
			return strings.TrimPrefix(baseKey(gr.Key), "p:")
		}
	}
	return ""
}

// newMenuView draws the menu while it is open: the shared "＋ New" menu
// (nui/newmenu), with the Graph's hooks: what is typed offers a draft
// of it, the ready-made teams, and drafts made where the menu opened.
func (g *gview) newMenuView() {
	c, s := g.c, g.s
	if pageStateOf(g.p.App).newAsk.on {
		pageStateOf(g.p.App).newAsk.on = false
		g.openNewFromToolbar(pageStateOf(g.p.App).newAsk.r)
	}
	nm := &s.nm
	if !nm.m.IsOpen() {
		if nm.was {
			nm.was, nm.closed = false, g.now
		}
		return
	}
	nm.was = true
	s.menuLive = true
	at := nm.at
	h := newmenu.Hooks{Placeholder: nui.T("Search, or type a program or a role"), NoProjects: at.kind == "node",
		Typed: func(q string) []newmenu.Row { return g.typedRows(at, q) }, Templates: func() []newmenu.Row { return g.templateRows(at) },
		Put: func(ds []client.Draft, own bool) {
			if own {
				at.parent, at.project = "", ""
			}
			g.putDrafts(at, ds, "", own)
		},
		Project: g.projectPath(g.projectAt(at))}
	if a := g.findAgent(at.parent); a != nil {
		h.Program = a.Program
	}
	nm.m.SetHooks(h)
	if nm.m.Picker(c, g.p, g.w) {
		return // while the folder picker is over it, the menu waits
	}
	anchor := ui.Box(c.Key("nm-at")).Absolute().Left(nm.x).Top(nm.y).Size(1, 1).IgnoreInput(true)
	nm.m.Popover(c, g.p, g.w, anchor)
}

// typedRows are the rows for what is typed: a program, a role.
func (g *gview) typedRows(at newWhere, q string) []newmenu.Row {
	var rows []newmenu.Row
	for _, pr := range installed(g.w) {
		if strings.Contains(strings.ToLower(pr.Name), q) || strings.Contains(strings.ToLower(pr.ID), q) {
			id := pr.ID
			rows = append(rows, newmenu.Row{Key: "prog:" + id, Logo: pr.Icon, Label: nui.T("Add a {0} agent", pr.Name), Hint: nui.T("A draft of it, its editor open"),
				Run: func() { g.addTyped(at, id, "") }})
		}
	}
	for _, r := range roleWords {
		if strings.Contains(r.words, q) || strings.Contains(strings.ToLower(nui.T(r.label)), q) {
			role := r.role
			rows = append(rows, newmenu.Row{Key: "role:" + role, Icon: roleIcon(role), Label: nui.T(r.label), Hint: nui.T("A draft of it, its editor open"),
				Run: func() { g.addTyped(at, "", role) }})
		}
	}
	return rows
}

// templateRows are the ready-made teams, under "From template".
func (g *gview) templateRows(at newWhere) []newmenu.Row {
	var rows []newmenu.Row
	for _, t := range templates {
		key := t.key
		rows = append(rows, newmenu.Row{Key: "tpl:" + key, Icon: t.icon, Label: nui.T(t.label), Hint: nui.T(t.hint), Group: nui.T("From template"),
			Words: "template team 模板 团队", Run: func() { g.addTemplate(at, key) }})
	}
	return rows
}

// ── Drafts from the menu ──

// spot is where a draft made for at goes: under the card's agent, in the
// region's project, or where the background was clicked (under the lead
// of the open tree there, else a new tree in the project there); placed
// with the world point it is moved to.
func (g *gview) spot(at newWhere) (d client.Draft, prog string, wx, wy float32, placed bool) {
	s := g.s
	switch at.kind {
	case "node":
		if a := g.findAgent(at.parent); a != nil {
			return client.Draft{Parent: a.ID}, a.Program, 0, 0, false
		}
	case "region":
		return client.Draft{Dir: g.projectPath(at.project)}, "", 0, 0, false
	}
	if s.L == nil {
		return
	}
	wx, wy = (at.sx-s.v.tx)/s.v.k, (at.sy-s.v.ty)/s.v.k
	inside := func(gr *Group) bool { return wx >= gr.X && wx <= gr.X+gr.W && wy >= gr.Y && wy <= gr.Y+gr.H }
	for _, gr := range s.L.Groups {
		if gr.Level == "tree" && !gr.Collapsed && gr.TaskID != "" && inside(gr) {
			if lead := g.leadOfTask(gr.TaskID); lead != nil {
				d.Parent, prog = lead.ID, lead.Program
			}
		}
	}
	if d.Parent == "" && CurrentPrefs(g.p.App).GroupBy == ByProject {
		for _, gr := range s.L.Groups {
			if gr.Level == "region" && inside(gr) && strings.HasPrefix(gr.Key, "p:") {
				d.Dir = g.projectPath(strings.TrimPrefix(baseKey(gr.Key), "p:"))
			}
		}
	}
	return d, prog, wx, wy, true
}

// addTyped adds one draft for at: of program (else the one there), in a
// role ("" a member under a parent, a lead under none).
func (g *gview) addTyped(at newWhere, program, role string) {
	d := client.Draft{}
	switch role {
	case client.DraftAdvisor:
		d = client.Draft{Role: client.DraftAdvisor, Mode: "plan", ReadOnly: true, Duty: nui.T("Reads its work and advises; changes nothing.")}
	case client.DraftReviewer:
		d = client.Draft{Role: client.DraftReviewer, ReadOnly: true, Duty: nui.T("Reviews the changes before the work is reported done.")}
	case client.DraftLead:
		d = client.Draft{Role: client.DraftLead, MayDelegate: true}
	}
	g.putDrafts(at, []client.Draft{d}, program, false)
}

// addTemplate adds a template's drafts for at, their lines and roles set:
// the first is the lead of the rest.
func (g *gview) addTemplate(at newWhere, key string) {
	var ds []client.Draft
	switch key {
	case "single":
		ds = []client.Draft{{}}
	case "lead":
		ds = []client.Draft{{Name: nui.T("Lead"), MayDelegate: true, MayMerge: true, Duty: nui.T("Splits the work, hands it out and merges it.")},
			{Name: nui.T("Worker 1")}, {Name: nui.T("Worker 2")}}
	case "advised":
		ds = []client.Draft{{Name: nui.T("Executor")},
			{Name: nui.T("Advisor"), Role: client.DraftAdvisor, Mode: "plan", ReadOnly: true, Duty: nui.T("Reads its work and advises; changes nothing.")}}
	case "versions":
		ds = []client.Draft{{Name: nui.T("Lead"), MayDelegate: true, MayMerge: true, Duty: nui.T("Compares the versions and keeps the best.")},
			{Name: nui.T("Version A"), Duty: nui.T("Tries its own version of the task.")},
			{Name: nui.T("Version B"), Duty: nui.T("Tries its own version of the task.")}}
	default:
		return
	}
	g.putDrafts(at, ds, "", false)
}

// putDrafts makes drafts for at: the first where at says, the rest under
// it; program (else the one there) for those without one. The first is
// selected, its editor open; Undo removes them all.
func (g *gview) putDrafts(at newWhere, ds []client.Draft, program string, own bool) {
	s, w := g.s, g.w
	if len(ds) == 0 || !g.canDraft() {
		return
	}
	base, prog, wx, wy, placed := client.Draft{}, "", float32(0), float32(0), false
	if !own {
		base, prog, wx, wy, placed = g.spot(at)
	}
	if program != "" {
		prog = program
	}
	m := newmenu.DefaultMember(w, prog)
	advisorProg := m.Program
	for _, pr := range w.Programs {
		if pr.ID == "claude" && pr.Installed {
			advisorProg = "claude"
		}
	}
	first := ds[0]
	if first.Parent == "" {
		first.Parent = base.Parent
	}
	if first.Dir == "" && first.Parent == "" {
		first.Dir = base.Dir
	}
	if first.Parent == "" && (first.Role == client.DraftReviewer || first.Role == client.DraftAdvisor || first.Role == client.DraftLead) {
		first.Role = "" // a reviewer or an advisor works for an agent: with none here, a draft of its own
	}
	if first.Parent != "" && first.Role == client.DraftLead {
		first.Role = ""
	}
	ds = append([]client.Draft{first}, ds[1:]...)
	for i := range ds {
		if ds[i].Program == "" {
			ds[i].Program, ds[i].Model, ds[i].Mode, ds[i].Effort, ds[i].Device = m.Program, m.Model, nonEmptyStr(ds[i].Mode, m.Mode), m.Effort, m.Device
			if ds[i].Role == client.DraftAdvisor {
				ds[i].Program, ds[i].Model = advisorProg, ""
			}
		}
	}
	var made []client.Draft
	g.draftDo(func(ctx context.Context, ops client.TeamAPI) error {
		for i, d := range ds {
			if i > 0 {
				d.Parent = made[0].ID
			}
			x, err := ops.PutDraft(ctx, d)
			if err != nil {
				return err
			}
			made = append(made, x)
		}
		return nil
	}, func() {
		if len(made) == 0 {
			return
		}
		if placed && made[0].Parent == "" {
			s.placeAt = &placeT{id: made[0].ID, x: wx, y: wy}
		}
		if s.host {
			// made outside the Graph: open it there
			pageStateOf(g.p.App).selectNext = made[0].ID
			if v := g.p.Query("view"); v == "timeline" || v == "columns" {
				g.boardQuery(map[string]string{"view": ""})
			}
			return
		}
		s.selected, s.ed, s.newDraft = made[0].ID, draftEd{}, made[0].ID
		s.lastInput = time.Now()
		s.editAt = g.now
		var ids []string
		for _, d := range made {
			ids = append(ids, d.ID)
		}
		g.pushUndo(nui.T("Add"), func(g *gview) { g.deleteDrafts(ids) })
	})
}

// deleteDrafts removes drafts, those under the others first (Undo of
// putDrafts).
func (g *gview) deleteDrafts(ids []string) {
	s := g.s
	g.draftDo(func(ctx context.Context, ops client.TeamAPI) error {
		for i := len(ids) - 1; i >= 0; i-- {
			if err := ops.DeleteDraft(ctx, ids[i]); err != nil {
				return err
			}
		}
		return nil
	}, func() {
		for _, id := range ids {
			if s.selected == id {
				s.selected = ""
			}
			if s.ed.id() == id {
				s.ed = draftEd{}
			}
		}
	})
}
