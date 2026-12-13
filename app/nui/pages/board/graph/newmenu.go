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
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/newtask"
)

// newWhere is where the menu makes things.
type newWhere struct {
	kind    string  // "toolbar", "region", "node" or "bg"
	project string  // a region's project id
	parent  string  // a card's agent (or draft): what is made goes under it
	sx, sy  float32 // the point a draft goes to (view units): the click, or the view's centre
}

// newMenu is the menu's state.
type newMenu struct {
	open   bool
	x, y   float32 // where it opens, in the view's units
	at     newWhere
	q      string
	hi     int    // the row Enter takes
	pane   string // "" (the list), "conv", "folder", "empty" or "clone"
	proj   string // New conversation: the project's folder
	prog   string // and its program
	path   string // a folder (New project)
	url    string // a repository (Clone)
	git    bool   // New empty folder: git init it
	busy   bool
	err    string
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
		if s := pageStateOf(p.App).menuAt; s != nil && (s.nm.open || c.Now().Sub(s.nm.closed) < 400*time.Millisecond) {
			s.nm.open = false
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
	s.nm = newMenu{open: true, x: x, y: y, at: at, closed: s.nm.closed}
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

// nmRow is one row of the menu.
type nmRow struct {
	key, icon, logo, label, hint string
	group                        string // its heading
	words                        string // more words it is found by
	run                          func()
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

// nmRows are the menu's rows for its query.
func (g *gview) nmRows() []nmRow {
	s, w := g.s, g.w
	at := s.nm.at
	q := strings.ToLower(strings.TrimSpace(s.nm.q))
	drafts := g.canDraft()
	var rows []nmRow
	if q != "" && drafts {
		// what is typed: a program, a role
		for _, pr := range installed(w) {
			if strings.Contains(strings.ToLower(pr.Name), q) || strings.Contains(strings.ToLower(pr.ID), q) {
				id := pr.ID
				rows = append(rows, nmRow{key: "prog:" + id, logo: pr.Icon, label: nui.T("Add a {0} agent", pr.Name), hint: nui.T("A draft of it, its editor open"),
					run: func() { g.addTyped(at, id, "") }})
			}
		}
		for _, r := range roleWords {
			if strings.Contains(r.words, q) || strings.Contains(strings.ToLower(nui.T(r.label)), q) {
				role := r.role
				rows = append(rows, nmRow{key: "role:" + role, icon: roleIcon(role), label: nui.T(r.label), hint: nui.T("A draft of it, its editor open"),
					run: func() { g.addTyped(at, "", role) }})
			}
		}
	}
	var base []nmRow
	base = append(base, nmRow{key: "conv", icon: "bubble", label: nui.T("New conversation"), hint: nui.T("Pick a project and a program; it starts at once"),
		words: "chat conversation session 对话 会话", run: func() { g.nmPane("conv") }})
	if drafts {
		base = append(base, nmRow{key: "blank", icon: "plus", label: nui.T("Blank Agent"), hint: nui.T("A draft you set up, then launch"),
			words: "agent draft blank 空白 草稿", run: func() { g.addTyped(at, "", "") }})
		for _, t := range templates {
			key := t.key
			base = append(base, nmRow{key: "tpl:" + key, icon: t.icon, label: nui.T(t.label), hint: nui.T(t.hint), group: nui.T("From template"),
				words: "template team 模板 团队", run: func() { g.addTemplate(at, key) }})
		}
		base = append(base, g.customTemplateRows(at)...)
	}
	if at.kind != "node" {
		base = append(base, nmRow{key: "folder", icon: "folder", label: nui.T("Open a folder…"), hint: nui.T("A folder on the Hub's machine"),
			group: nui.T("New project"), words: "project folder open 项目 文件夹", run: func() { g.nmPane("folder") }})
		if _, ok := g.p.App.Backend().Source().(client.WorkspaceAPI); ok {
			base = append(base, nmRow{key: "empty", icon: "plus", label: nui.T("New empty folder…"), hint: nui.T("Optionally a git repository"),
				group: nui.T("New project"), words: "project folder new empty git init 项目 新建", run: func() { g.nmPane("empty") }})
			base = append(base, nmRow{key: "clone", icon: "arrow.down.circle", label: nui.T("Clone a git URL…"), hint: nui.T("A copy of a repository"),
				group: nui.T("New project"), words: "project clone git url repository 项目 克隆", run: func() { g.nmPane("clone") }})
		}
	}
	for _, r := range base {
		if q == "" || strings.Contains(strings.ToLower(r.label+" "+r.group+" "+r.words), q) {
			rows = append(rows, r)
		}
	}
	return rows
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

// nmPane opens one of the menu's forms.
func (g *gview) nmPane(pane string) {
	nm := &g.s.nm
	nm.pane, nm.err, nm.busy = pane, "", false
	if pane == "conv" {
		nm.proj = g.projectPath(g.projectAt(nm.at))
		if nm.proj == "" {
			for _, p := range g.w.Projects {
				if p.Path != "" && !p.Gone && !p.Away {
					nm.proj = p.Path
					break
				}
			}
		}
		prog := ""
		if a := g.findAgent(nm.at.parent); a != nil {
			prog = a.Program
		}
		nm.prog = newtask.DefaultMember(g.w, prog).Program
	}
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

// newMenuView draws the menu while it is open.
func (g *gview) newMenuView() {
	c, s := g.c, g.s
	if pageStateOf(g.p.App).newAsk.on {
		pageStateOf(g.p.App).newAsk.on = false
		g.openNewFromToolbar(pageStateOf(g.p.App).newAsk.r)
	}
	nm := &s.nm
	if !nm.open || s.fp.IsOpen() {
		return // while the folder picker is over it, the menu waits
	}
	s.menuLive = true
	anchor := ui.Box(c.Key("nm-at")).Absolute().Left(nm.x).Top(nm.y).Size(1, 1).IgnoreInput(true)
	open := true
	ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopStart, ui.AnchorTopStart)
		nui.MenuGlass(c, panel.Width(320).Padding(8).Gap(4)).Label(nui.T("New"))
		switch nm.pane {
		case "conv":
			g.convPane()
		case "folder", "empty", "clone":
			g.projectPane()
		default:
			g.listPane()
		}
	})
	if !open {
		nm.open, nm.closed = false, g.now
	}
}

// listPane is the search box and the rows.
func (g *gview) listPane() {
	c, k, s := g.c, g.k, g.s
	nm := &s.nm
	rows := g.nmRows()
	if nm.hi >= len(rows) {
		nm.hi = max(0, len(rows)-1)
	}
	box := ui.Row(c).Height(32).Padding(0, 8).Gap(6).Radius(nui.RBtn).Background(k.FieldBG).Border(1, k.FieldBorder).AlignItems(ui.Center)
	box.Children(func() {
		nui.Icon(c, "magnifyingglass", 14).TextColor(k.Text3)
		ph := nui.T("Search, or type a program or a role")
		was := nm.q
		in := ui.TextInput(c.Key("nm-q"), &nm.q).Placeholder(ph).AutoFocus().Grow(1).MinWidth(0).Background(ui.Transparent).
			Border(0, ui.Transparent).Padding(0).FontSize(nui.FSSm).Label(ph)
		if nm.q != was {
			nm.hi = 0
		}
		if in.Shortcut(0, ui.KeyDown) && len(rows) > 0 {
			nm.hi = (nm.hi + 1) % len(rows)
		}
		if in.Shortcut(0, ui.KeyUp) && len(rows) > 0 {
			nm.hi = (nm.hi + len(rows) - 1) % len(rows)
		}
		if in.Submitted() && len(rows) > 0 {
			g.runRow(rows[nm.hi])
		}
	})
	if len(rows) == 0 {
		nui.Faint(c, nui.T("No matches")).Padding(8, 10)
		return
	}
	group := ""
	for i, r := range rows {
		if r.group != group {
			group = r.group
			if group != "" {
				ui.Text(c, group).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).Padding(8, 10, 2, 10)
			}
		}
		b := ui.ButtonBase(c.Key("nm:"+r.key)).MinHeight(40).Padding(4, 10).Gap(10).Radius(nui.RBtn).Justify(ui.Start).AlignItems(ui.Center).Label(r.label)
		if b.Hovered() {
			nm.hi = i
		}
		if i == nm.hi {
			b.Background(k.Hover)
		}
		b.Children(func() {
			if r.logo != "" {
				nui.Logo(c, r.logo, r.label, 16)
			} else {
				nui.Icon(c, r.icon, 16).TextColor(k.Text2)
			}
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, r.label).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text).SingleLine()
				if r.hint != "" {
					ui.Text(c, r.hint).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
				}
			})
			if i == nm.hi && len(rows) > 1 {
				ui.Text(c, "↵").FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
			}
		})
		if b.Clicked() {
			g.runRow(r)
		}
	}
}

// runRow does a row: a form opens in the menu, anything else closes it.
func (g *gview) runRow(r nmRow) {
	nm := &g.s.nm
	r.run()
	if nm.pane == "" {
		nm.open, nm.closed = false, g.now
	}
}

// paneHead is a form's title, with the way back to the list.
func (g *gview) paneHead(title string) {
	c, k := g.c, g.k
	ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 0, 4, 0).Children(func() {
		if nui.IconBtn(c, "chevron.left", nui.T("Back"), 12).Clicked() {
			g.s.nm.pane, g.s.nm.err = "", ""
		}
		ui.Text(c, title).FontSize(nui.FS).FontWeight(600).TextColor(k.Text).SingleLine()
	})
}

func (g *gview) paneErr() {
	if e := g.s.nm.err; e != "" {
		ui.Text(g.c, e).FontSize(nui.FSSm).TextColor(g.k.RedFG).Wrap()
	}
}

// convPane: a new conversation, in a project with a program, at once.
func (g *gview) convPane() {
	c, w := g.c, g.w
	nm := &g.s.nm
	g.paneHead(nui.T("New conversation"))
	var projs []nui.Option
	for _, p := range w.Projects {
		if p.Path != "" && !p.Gone && !p.Away {
			projs = append(projs, nui.Option{Value: p.Path, Label: p.Name, Hint: p.Path})
		}
	}
	var progs []nui.Option
	for _, p := range installed(w) {
		progs = append(progs, nui.Option{Value: p.ID, Label: p.Name})
	}
	ui.Column(c).Gap(6).Padding(0, 4).Children(func() {
		nui.SectLabel(c, nui.T("Project"))
		nui.Dropdown(c.Key("nm-proj"), &nm.proj, projs, nui.DropdownOpts{Field: true, Placeholder: nui.T("Choose a project")})
		nui.SectLabel(c, nui.T("Agent program"))
		nui.Dropdown(c.Key("nm-prog"), &nm.prog, progs, nui.DropdownOpts{Field: true})
		g.paneErr()
		ui.Row(c).Gap(8).MarginTop(4).Children(func() {
			ui.Spacer(c)
			b := nui.Btn(c, nui.T("Start"), "play", nui.BtnPrimary, nui.BtnMd).Disabled(nm.busy || nm.proj == "" || nm.prog == "")
			if b.Clicked() {
				g.startConversation(nm.proj, nm.prog)
			}
		})
	})
}

// startConversation starts one agent in a project, idle for the person's
// first message, and opens it.
func (g *gview) startConversation(dir, prog string) {
	nm, p := &g.s.nm, g.p
	nm.busy, nm.err = true, ""
	m := newtask.DefaultMember(g.w, prog)
	m.Role = client.RoleLead
	var lead string
	p.App.Do(func(ctx context.Context, src client.Source) error {
		t, err := src.CreateTask(ctx, client.NewTask{ProjectPath: dir, Template: "solo", Members: []client.Member{m}})
		if err == nil && t != nil {
			lead = t.Lead
		}
		if err != nil {
			p.App.Update(func() { nm.busy, nm.err = false, nui.ErrText(err) })
		}
		return err
	}, func() {
		nm.busy, nm.open, nm.closed = false, false, g.now
		if lead != "" {
			p.Go("/session/" + lead)
		}
	})
}

// projectPane: open a folder, make an empty one, or clone a repository;
// the new project shows as a region with a draft lead in it, its editor
// open.
func (g *gview) projectPane() {
	c, k := g.c, g.k
	nm := &g.s.nm
	title := map[string]string{"folder": nui.T("Open a folder…"), "empty": nui.T("New empty folder…"), "clone": nui.T("Clone a git URL…")}[nm.pane]
	g.paneHead(strings.TrimSuffix(title, "…"))
	ui.Column(c).Gap(6).Padding(0, 4).Children(func() {
		if nm.pane == "clone" {
			nui.SectLabel(c, nui.T("Repository URL"))
			nui.TextBox(c.Key("nm-url"), &nm.url, "https://github.com/owner/repo.git").Font(nui.Mono).AutoFocus()
			nui.SectLabel(c, nui.T("Into the folder"))
			g.pathRow(func() { nui.TextBox(c.Key("nm-path"), &nm.path, cloneDest(nm.url)).Font(nui.Mono).Grow(1).MinWidth(0) })
		} else {
			nui.SectLabel(c, nui.T("Folder"))
			g.pathRow(func() {
				nui.TextBox(c.Key("nm-path"), &nm.path, "~/Projects/my-app").Font(nui.Mono).AutoFocus().Tooltip(nui.T("A folder on the Hub's machine")).Grow(1).MinWidth(0)
			})
		}
		if nm.pane == "empty" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.T("Initialize a git repository")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1)
				nui.Toggle(c, &nm.git).Label(nui.T("Initialize a git repository"))
			})
		}
		nui.Faint(c, nui.T("It shows as a project with a draft agent in it; launch it when it is set up."))
		g.paneErr()
		ui.Row(c).Gap(8).MarginTop(4).Children(func() {
			ui.Spacer(c)
			verb := map[string]string{"folder": nui.T("Add"), "empty": nui.T("Create"), "clone": nui.T("Clone")}[nm.pane]
			ok := strings.TrimSpace(nm.path) != "" || nm.pane == "clone" && strings.TrimSpace(nm.url) != ""
			if nui.Btn(c, verb, "", nui.BtnPrimary, nui.BtnMd).Disabled(nm.busy || !ok).Clicked() {
				g.makeProject()
			}
		})
	})
}

// pathRow is the project form's folder field with the folder picker
// beside it (the Hub's machine: the project is made there). A folder
// chosen comes back to the menu, which waited under the picker.
func (g *gview) pathRow(field func()) {
	c, s := g.c, g.s
	nm := &s.nm
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		field()
		s.fp.Buttons(c, g.p, g.w, "", nm.path, func(dir string) {
			nm.path, nm.open = dir, true
		})
	})
}

// cloneDest is the folder a clone goes to when none is given: the
// repository's name under ~/Projects.
func cloneDest(url string) string {
	name := strings.TrimSuffix(path.Base(strings.TrimRight(strings.TrimSpace(url), "/")), ".git")
	if name == "" || name == "." || name == "/" {
		name = "repo"
	}
	return "~/Projects/" + name
}

// makeProject does the project form: the folder made or cloned when
// asked, then a draft lead in it.
func (g *gview) makeProject() {
	nm, p := &g.s.nm, g.p
	pane := nm.pane
	dir := strings.TrimSpace(nm.path)
	url := strings.TrimSpace(nm.url)
	if pane == "clone" && dir == "" {
		dir = cloneDest(url)
	}
	git := nm.git
	at := nm.at
	nm.busy, nm.err = true, ""
	p.App.Do(func(ctx context.Context, src client.Source) error {
		var err error
		switch pane {
		case "empty", "clone":
			pf, ok := src.(client.WorkspaceAPI)
			if !ok {
				err = errUnsupported
			} else if pane == "empty" {
				dir, err = pf.MakeFolder(ctx, "", dir, git)
			} else {
				dir, err = pf.CloneRepo(ctx, "", url, dir)
			}
		}
		if err != nil {
			p.App.Update(func() { nm.busy, nm.err = false, nui.ErrText(err) })
		}
		return err
	}, func() {
		nm.busy, nm.open, nm.closed = false, false, g.now
		at.parent, at.project = "", ""
		name := filepath.Base(dir)
		g.putDrafts(at, []client.Draft{{Dir: dir, Name: name, MayDelegate: true}}, "", true)
	})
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
	m := newtask.DefaultMember(w, prog)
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
