// Package newmenu is the "＋ New" menu every page opens (nui.OpenNew): the
// one way to start work (owner's decision of 2026-12-13). It is not a page: pages and the frame use it,
// and it draws through nui.NewMenuLayer over whatever page shows. The
// board's Graph opens its own copy of the menu at its places (a card, a
// region, the background), which makes drafts where it was opened; it
// shares this package's defaults, templates and starting.
//
//	Add an agent…      (opened for an agent) a teammate under it
//	New conversation   a project and a program; it starts at once
//	Blank Agent        a draft, on the board
//	From template      the saved teams' drafts, on the board
//	New project        open a folder · a new empty folder · clone a git URL
package newmenu

import (
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() { nui.NewMenuLayer = layer }

// Menu is a "＋ New" menu's state: the App's one (OpenNew, drawn by the
// layer over the page), or one a page holds and draws at its own places
// with its own Hooks (the board's Graph).
type Menu struct {
	open    bool
	at      nui.NewAt
	q       string
	hi      int
	pane    string // "" (the list), "conv", "under", "folder", "empty" or "clone"
	proj    string // New conversation: the project's folder
	prog    string // and its program
	prompt  string // its first message (Add an agent: its task)
	m       client.Member
	path    string
	url     string
	git     bool
	busy    bool
	err     string
	fp      nui.FolderPicker
	browsed bool   // 打开文件夹 opened the folder browser once
	asking  bool   // 打开文件夹 waits on this computer's folder dialog
	x       more   // New conversation's More options (more.go)
	made    made   // what a failed Start got done (a retry reuses it)
	rename  string // a template's id while its name is edited in the list
	name    string // and the name
	paste   bool   // "Paste a shared template…" was chosen: read the clipboard
	hooks   Hooks
	only    string // "projects": the list shows only New project's rows
}

// Hooks are what a page's own menu adds to the shared one: the Graph's
// rows for what is typed, its ready-made teams, and how its drafts are
// made (placed where the menu opened, selected, undoable).
type Hooks struct {
	// Placeholder is the search box's ("" Search).
	Placeholder string
	// Typed are rows for the query, shown before the others, unfiltered.
	Typed func(q string) []Row
	// Put makes drafts instead of the menu (own: at the project made,
	// not where the menu opened).
	Put func(ds []client.Draft, own bool)
	// NoProjects leaves out New project (a menu opened on an agent).
	NoProjects bool
	// Project and Program are New conversation's defaults (a folder, a
	// program id; "" the menu's own).
	Project, Program string
}

// Row is a row a page adds to the list.
type Row struct {
	Key, Icon, Logo, Label, Hint, Group, Words string
	Run                                        func()
}

// Open opens a page's own menu at its list; SetHooks then gives it the
// page's hooks every frame it is drawn.
func (s *Menu) Open() { *s = Menu{open: true, fp: s.fp} }

// OpenAt opens a page's own menu for at, as the App's opens (reset): in
// its project, at its pane. The Graph's menus open so.
func (s *Menu) OpenAt(p *nui.Page, at nui.NewAt) {
	hooks := s.hooks
	s.reset(p, at)
	s.hooks = hooks
}

// IsOpen tells whether the menu is open.
func (s *Menu) IsOpen() bool { return s.open }

// Close closes it, unless a start is under way.
func (s *Menu) Close() {
	if !s.busy {
		s.close()
	}
}

// SetHooks gives the menu the page's hooks for this frame.
func (s *Menu) SetHooks(h Hooks) { s.hooks = h }

// Picker draws the folder picker New project opened, and says whether it
// is open (the menu waits under it).
func (s *Menu) Picker(c *ui.Context, p *nui.Page, w *client.Workspace) bool {
	return s.picker(c, p, w)
}

// picker draws the folder picker over the menu. Open a folder is the
// picker itself: closed without a folder, the New menu shows again
// (0.0.23, C10). The typed-path form is only for a Hub whose folders can
// be neither listed nor chosen with this computer's dialog.
func (s *Menu) picker(c *ui.Context, p *nui.Page, w *client.Workspace) bool {
	was := s.fp.IsOpen()
	s.fp.Dialog(c, p, w)
	if was && !s.fp.IsOpen() && s.pane == "folder" && strings.TrimSpace(s.path) == "" && !s.busy {
		s.backToMenu()
	}
	return s.fp.IsOpen()
}

// backToMenu leaves a pane for the menu's list (a folder not chosen).
func (s *Menu) backToMenu() { s.pane, s.err, s.busy, s.browsed, s.asking = "", "", false, false, false }

// Body draws the menu's list or form, in the panel the page gives it.
func (s *Menu) Body(c *ui.Context, p *nui.Page, w *client.Workspace) {
	switch s.pane {
	case "conv":
		s.convPane(c, p, w)
	case "under":
		s.underPane(c, p, w)
	case "folder", "empty", "clone":
		s.projectPane(c, p, w)
	default:
		s.listPane(c, p, w)
	}
}

func menuOf(a *nui.App) *Menu { return nui.StateOf[Menu](a, "newmenu.menu", nil) }

// IsOpen tells whether the menu is open (tests, and pages that hold their
// own shortcuts while it is).
func IsOpen(a *nui.App) bool { return menuOf(a).open }

// layer draws the menu, opening it when asked.
func layer(c *ui.Context, p *nui.Page) {
	s := menuOf(p.App)
	if at, ok := p.App.TakeNewAsk(); ok {
		s.reset(p, at)
	}
	if !s.open {
		return
	}
	w := p.Workspace()
	if w == nil {
		return
	}
	if s.picker(c, p, w) || !s.open {
		return // the menu waits under the folder picker
	}
	body := func() { s.Body(c, p, w) }
	if p.Phone {
		nui.Modal(c.Key("newmenu"), &s.open, nui.T("New"), 420, func() {
			ui.Column(c).Gap(4).Padding(0, 12, 12, 12).Children(body)
		}, nil)
		return
	}
	ww, _ := c.Size()
	x, y := ww/2-160, float32(nui.BarH+nui.InsetPx+8)
	if r := s.at.Anchor; r.W > 0 || r.H > 0 {
		x, y = r.X, r.Y+r.H+4
	}
	x = max(8, min(x, ww-328))
	anchor := ui.Box(c.Key("newmenu-at")).Absolute().Left(x).Top(y).Size(1, 1).IgnoreInput(true)
	s.Popover(c, p, w, anchor)
}

// Popover draws the menu in its glass panel from anchor's top left (a
// 1×1 box where it opens); a press outside closes it, unless a start is
// under way. It reports whether the menu is still open.
func (s *Menu) Popover(c *ui.Context, p *nui.Page, w *client.Workspace, anchor ui.Element) bool {
	open := true
	_, wh := c.Size()
	y := anchor.Bounds().Y
	ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopStart, ui.AnchorTopStart)
		nui.MenuGlass(c, panel.Width(320).Padding(8).MaxHeight(max(wh-y-12, 240))).Label(nui.T("New"))
		// More options make New conversation taller than some windows.
		nui.Scroll(c.Key("newmenu-scroll")).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(4).Children(func() { s.Body(c, p, w) })
		})
	})
	if !open && !s.busy {
		s.open = false
	}
	return s.open
}

// reset opens the menu for at: its form for an agent to work under, else
// the list; a prompt given opens New conversation with it.
func (s *Menu) reset(p *nui.Page, at nui.NewAt) {
	*s = Menu{open: true, at: at, fp: s.fp}
	w := p.Workspace()
	if w == nil {
		return
	}
	if !nui.Can(w, "full") {
		s.open = false
		p.App.Toast(nui.T("Not supported by this data source"))
		return
	}
	switch {
	case at.Parent != "" && s.canUnder(p, w):
		s.setPane(w, "under")
	case at.Prompt != "":
		s.setPane(w, "conv")
	case at.Pane == "projects" && s.canDraft(p):
		s.only = "projects" // the list, New project's rows only
	case at.Pane == "projects":
		s.setPane(w, "folder") // the phone: no list of drafts to pick from
	case at.Pane != "":
		s.setPane(w, at.Pane)
	}
	s.prompt = at.Prompt
}

func (s *Menu) canUnder(p *nui.Page, w *client.Workspace) bool {
	if _, ok := p.App.Backend().Source().(client.TeamAPI); !ok {
		return false
	}
	_, ok := ParentOf(w, s.at.Parent)
	return ok
}

func (s *Menu) canDraft(p *nui.Page) bool {
	if p.Phone {
		return false
	}
	_, ok := p.App.Backend().Source().(client.TeamAPI)
	return ok
}

// setPane opens one of the menu's forms.
func (s *Menu) setPane(w *client.Workspace, pane string) {
	s.pane, s.err, s.busy, s.browsed = pane, "", false, false
	switch pane {
	case "conv":
		s.proj = s.hooks.Project
		if s.proj == "" {
			s.proj = projectPath(w, s.at.Project)
		}
		if s.proj == "" {
			s.proj = DefaultProject(w)
		}
		s.prog = DefaultMember(w, s.hooks.Program).Program
	case "under":
		prog := ""
		if a, ok := ParentOf(w, s.at.Parent); ok {
			prog = a.Program
		}
		s.m = DefaultMember(w, prog)
	}
}

func (s *Menu) close() { s.open, s.busy = false, false }

// row is one row of the list.
type row struct {
	key, icon, logo, label, hint string
	group, words                 string
	run                          func()
}

func rowsOf(rs []Row) []row {
	var out []row
	for _, r := range rs {
		out = append(out, row{key: r.Key, icon: r.Icon, logo: r.Logo, label: r.Label, hint: r.Hint, group: r.Group, words: r.Words, run: r.Run})
	}
	return out
}

func (s *Menu) rows(p *nui.Page, w *client.Workspace) []row {
	var rows []row
	if s.at.Parent != "" && s.canUnder(p, w) {
		name := s.at.Parent
		if a, ok := ParentOf(w, s.at.Parent); ok {
			name = nui.RoleName(a)
		}
		rows = append(rows, row{key: "under", icon: "plus", label: nui.T("Add an agent…"), hint: nui.T("It works under {0} and reports to it", name),
			words: "agent teammate member 队友 成员", run: func() { s.setPane(w, "under") }})
	}
	rows = append(rows, row{key: "conv", icon: "bubble", label: nui.T("New conversation"), hint: nui.T("Pick a project and a program; it starts at once"),
		words: "chat conversation session 对话 会话", run: func() { s.setPane(w, "conv") }})
	if s.canDraft(p) {
		rows = append(rows, row{key: "blank", icon: "plus", label: nui.T("Blank Agent"), hint: nui.T("A draft you set up, then launch"),
			words: "agent draft blank 空白 草稿", run: func() { s.putDrafts(p, w, []client.Draft{{}}) }})
		// The template area: the four ready-made, the person's own, the
		// ones shared with them; a team grows from there.
		tg := nui.T("From template")
		for _, b := range Builtins {
			key := b.Key
			rows = append(rows, row{key: "tpl:" + key, icon: b.Icon, label: nui.T(b.Label), hint: nui.T(b.Hint), group: tg,
				words: "template team 模板 团队", run: func() { s.putDrafts(p, w, BuiltinDrafts(key)) }})
		}
		for _, t := range Templates(p.App) {
			if !t.Team || len(t.Agents) == 0 {
				continue
			}
			tt := t
			hint := TemplateHint(w, t)
			if t.Shared {
				hint = nui.T("Shared") + " · " + hint
			}
			rows = append(rows, row{key: "ctpl:" + t.ID, icon: "stars_2", label: t.Name, hint: hint, group: tg,
				words: "template team saved shared 模板 团队 分享 " + t.Name, run: func() { s.putDrafts(p, w, TemplateDrafts(w, tt)) }})
		}
		rows = append(rows, row{key: "tplpaste", icon: "import", label: nui.T("Paste a shared template…"), hint: nui.T("A template someone sent you"),
			group: tg, words: "template paste import share 模板 粘贴 导入 分享", run: func() { s.paste = true }})
	}
	// A pipeline: stages in order, each handing over by itself (a
	// workflow, started from the conversation's form).
	rows = append(rows, row{key: "pipeline", icon: "arrow.right", label: nui.T("Pipeline (plan → build → review)"), hint: nui.T("Stages in order, each handing over by itself"),
		group: nui.T("Workflow"), words: "pipeline workflow stages flow 流水线 流程", run: func() { s.x.shape = kPipeline; s.setPane(w, "conv") }})
	if s.at.Parent == "" && !s.hooks.NoProjects && s.canDraft(p) {
		first := len(rows)
		if len(Projects(w)) == 0 {
			first = 0 // nothing can start without a project: they come first
		}
		n := len(rows)
		rows = append(rows, row{key: "folder", icon: "folder", label: nui.T("Open a folder…"), hint: nui.T("A folder on the Hub's machine"),
			group: nui.T("New project"), words: "project folder open 项目 文件夹", run: func() { s.setPane(w, "folder") }})
		if _, ok := p.App.Backend().Source().(client.WorkspaceAPI); ok {
			rows = append(rows, row{key: "empty", icon: "plus", label: nui.T("New empty folder…"), hint: nui.T("Optionally a git repository"),
				group: nui.T("New project"), words: "project folder new empty git init 项目 新建", run: func() { s.setPane(w, "empty") }})
			rows = append(rows, row{key: "clone", icon: "arrow.down.circle", label: nui.T("Clone a git URL…"), hint: nui.T("A copy of a repository"),
				group: nui.T("New project"), words: "project clone git url repository 项目 克隆", run: func() { s.setPane(w, "clone") }})
		}
		if first < n {
			added := slices.Clone(rows[n:])
			rows = append(added, rows[:n]...)
		}
	}
	if s.only == "projects" {
		rows = slices.DeleteFunc(rows, func(r row) bool { return r.key != "folder" && r.key != "empty" && r.key != "clone" })
	}
	q := strings.ToLower(strings.TrimSpace(s.q))
	if q == "" {
		return rows
	}
	var out []row
	if s.hooks.Typed != nil && s.canDraft(p) && s.only == "" {
		out = rowsOf(s.hooks.Typed(q))
	}
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r.label+" "+r.group+" "+r.words), q) {
			out = append(out, r)
		}
	}
	return out
}

// listPane is the search box and the rows.
func (s *Menu) listPane(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	rows := s.rows(p, w)
	if s.hi >= len(rows) {
		s.hi = max(0, len(rows)-1)
	}
	run := func(r row) {
		r.run()
		if s.paste {
			s.paste = false
			s.pasteTemplate(c, p)
			return // the list stays, the template in it
		}
		if s.pane == "" && !s.busy && !s.fp.IsOpen() {
			s.close()
		}
	}
	ui.Row(c).Height(32).Padding(0, 8).Gap(6).Radius(nui.RBtn).Background(k.FieldBG).Border(1, k.FieldBorder).AlignItems(ui.Center).Children(func() {
		nui.Icon(c, "magnifyingglass", 14).TextColor(k.Text3)
		ph := nui.T("Search")
		if s.hooks.Placeholder != "" {
			ph = s.hooks.Placeholder
		}
		was := s.q
		in := ui.TextInput(c.Key("newmenu-q"), &s.q).Placeholder(ph).AutoFocus().Grow(1).MinWidth(0).Background(ui.Transparent).
			Border(0, ui.Transparent).Padding(0).FontSize(nui.FSSm).Label(ph)
		if s.q != was {
			s.hi = 0
		}
		if in.Shortcut(0, ui.KeyDown) && len(rows) > 0 {
			s.hi = (s.hi + 1) % len(rows)
		}
		if in.Shortcut(0, ui.KeyUp) && len(rows) > 0 {
			s.hi = (s.hi + len(rows) - 1) % len(rows)
		}
		if in.Submitted() && len(rows) > 0 {
			run(rows[s.hi])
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
		tpl, isTpl := strings.CutPrefix(r.key, "ctpl:")
		if isTpl && s.rename == tpl {
			s.renameRow(c, p)
			continue
		}
		ui.Row(c.Key("newmenu-row:" + r.key)).Gap(2).AlignItems(ui.Center).Children(func() {
			b := ui.ButtonBase(c.Key("newmenu:"+r.key)).Grow(1).MinWidth(0).MinHeight(40).Padding(4, 10).Gap(10).Radius(nui.RBtn).Justify(ui.Start).AlignItems(ui.Center).Label(r.label)
			if b.Hovered() {
				s.hi = i
			}
			if i == s.hi {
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
			})
			if b.Clicked() {
				run(r)
			}
			if isTpl {
				s.templateMenu(c, p, tpl, r.label)
			}
		})
	}
}

// pasteTemplate saves the template on the clipboard among the person's.
func (s *Menu) pasteTemplate(c *ui.Context, p *nui.Page) {
	if _, err := ImportTemplate(p.App, c.Services().ReadClipboard()); err != nil {
		p.App.Toast(err.Error())
		return
	}
	p.App.Toast(nui.T("Template added"))
}

// templateMenu is a saved template's ⋯ in the list: share it, rename it,
// delete it.
func (s *Menu) templateMenu(c *ui.Context, p *nui.Page, id, name string) {
	b := nui.IconBtn(c.Key("newmenu-tplmore:"+id), "more", nui.T("More")+": "+name, 14).Shrink(0)
	if p.Phone {
		b.Size(44, 44) // a finger's target (the list's rows are taller than it)
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		if t, ok := TemplateByID(p.App, id); ok && t.Team {
			if nui.MenuLine(m.Item(nui.T("Copy to share")).ID("share"), "copy", nui.T("Copy to share"), "").Chosen() {
				c.Services().WriteClipboard(ShareCode(t))
				p.App.Toast(nui.T("Copied. Whoever pastes it in ＋ New gets the same team, without your machines or secrets."))
			}
		}
		if nui.MenuLine(m.Item(nui.T("Rename…")).ID("rename"), "rename", nui.T("Rename…"), "").Chosen() {
			s.rename, s.name = id, name
		}
		if nui.MenuLine(m.Item(nui.T("Delete template")).ID("delete").Danger(), "trash", nui.T("Delete template"), "").Chosen() {
			DeleteTemplate(p.App, id)
			if s.x.tpl == id {
				s.x.tpl = ""
			}
			p.App.Toast(nui.T("Template deleted"))
		}
	}, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}))
}

// renameRow is the field that renames the template being renamed.
func (s *Menu) renameRow(c *ui.Context, p *nui.Page) {
	save := func() {
		if RenameTemplate(p.App, s.rename, s.name) {
			s.rename = ""
		}
	}
	ui.Row(c.Key("newmenu-renaming")).Gap(6).Padding(4, 6).AlignItems(ui.Center).Children(func() {
		in := nui.TextBox(c.Key("newmenu-rename"), &s.name, nui.T("Template name")).AutoFocus().Grow(1).MinWidth(0).Label(nui.T("Template name"))
		if in.Submitted() {
			save()
		}
		if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(strings.TrimSpace(s.name) == "").Clicked() {
			save()
		}
		if nui.IconBtn(c, "xmark", nui.T("Cancel"), 12).Clicked() {
			s.rename = ""
		}
	})
}

func (s *Menu) head(c *ui.Context, title string) {
	k := nui.Tok(c)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 0, 4, 0).Children(func() {
		if nui.IconBtn(c, "chevron.left", nui.T("Back"), 12).Clicked() {
			s.pane, s.err = "", ""
		}
		ui.Text(c, title).FontSize(nui.FS).FontWeight(600).TextColor(k.Text).SingleLine()
	})
}

func (s *Menu) errLine(c *ui.Context) {
	if s.err != "" {
		ui.Text(c, s.err).FontSize(nui.FSSm).TextColor(nui.Tok(c).RedFG).Wrap()
	}
}

// convPane: a new conversation, in a project with a program, at once.
func (s *Menu) convPane(c *ui.Context, p *nui.Page, w *client.Workspace) {
	title := nui.T("New conversation")
	if s.x.shapeOf(p.App) == kPipeline && s.x.tpl == "" {
		title = nui.T("Pipeline (plan → build → review)")
	}
	s.head(c, title)
	var progs []nui.Option
	for _, pr := range Installed(w) {
		progs = append(progs, nui.Option{Value: pr.ID, Label: pr.Name})
	}
	ui.Column(c).Gap(6).Padding(0, 4).Children(func() {
		nui.SectLabel(c, nui.T("Project"))
		ProjectField(c, p, w, "newmenu-proj", &s.proj, &s.fp)
		nui.SectLabel(c, nui.T("Agent program"))
		nui.Dropdown(c.Key("newmenu-prog"), &s.prog, progs, nui.DropdownOpts{Field: true})
		nui.SectLabel(c, nui.T("Prompt"))
		nui.TextAreaBox(c.Key("newmenu-prompt"), &s.prompt, nui.T("What should the agent do? You can leave it empty")).MinHeight(64).
			OnPaste(s.x.ats.Paste(c, p.App))
		deadlineField(c, w, &s.x.due)
		s.moreOptions(c, p, w)
		s.errLine(c)
		ui.Row(c).Gap(8).MarginTop(4).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Start"), "play", nui.BtnPrimary, nui.BtnMd).Disabled(s.busy || s.proj == "" || s.prog == "").Clicked() {
				s.startConv(p.App, w, func(id string, err error) { s.done(p, id, err) })
			}
		})
	})
}

// startConv starts New conversation's form; then is given the lead's id
// or an error. A Start again after one that failed part way (its goal not
// set) goes on with the conversation that one made, not a second.
func (s *Menu) startConv(a *nui.App, w *client.Workspace, then func(id string, err error)) {
	l, err := plan(a, w, s.proj, s.prog, s.prompt, &s.x)
	if err != nil {
		s.err = nui.ErrText(err)
		return
	}
	l.made = &s.made
	s.busy, s.err = true, ""
	l.Start(a, then)
}

// underPane: a teammate under the agent the menu was opened for.
func (s *Menu) underPane(c *ui.Context, p *nui.Page, w *client.Workspace) {
	s.head(c, nui.T("Add an agent"))
	name := s.at.Parent
	if a, ok := ParentOf(w, s.at.Parent); ok {
		name = nui.RoleName(a)
	}
	ui.Column(c).Gap(6).Padding(0, 4).Children(func() {
		nui.Faint(c, nui.T("It works under {0} and reports to it", name))
		MemberRow(c, p, w, &s.m)
		nui.SectLabel(c, nui.T("Prompt"))
		nui.TextAreaBox(c.Key("newmenu-task"), &s.prompt, nui.T("What should it do? Say it in a sentence")).MinHeight(64)
		s.errLine(c)
		ui.Row(c).Gap(8).MarginTop(4).Children(func() {
			ui.Spacer(c)
			ok := strings.TrimSpace(s.prompt) != "" && s.m.Program != ""
			if nui.Btn(c, nui.T("Start"), "play", nui.BtnPrimary, nui.BtnMd).Disabled(s.busy || !ok).Clicked() {
				parent := s.at.Parent
				if a, ok := ParentOf(w, parent); ok {
					parent = a.ID
				}
				s.busy, s.err = true, ""
				AddUnder(p.App, parent, s.m, s.prompt, func(id string, err error) { s.done(p, id, err) })
			}
		})
	})
}

// done ends a start: the conversation opens; an error stays in the form.
func (s *Menu) done(p *nui.Page, id string, err error) {
	s.busy = false
	if err != nil {
		s.err = nui.ErrText(err)
		return
	}
	s.close()
	switch {
	case id != "":
		p.Go("/session/" + id)
	case p.Head != "board":
		p.Go("/board") // a pipeline whose first stage has not started yet
	}
}

// projectPane: open a folder, make an empty one, or clone a repository;
// the new project shows on the board with a draft lead in it.
func (s *Menu) projectPane(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	title := map[string]string{"folder": nui.T("Open a folder…"), "empty": nui.T("New empty folder…"), "clone": nui.T("Clone a git URL…")}[s.pane]
	s.head(c, strings.TrimSuffix(title, "…"))
	// 打开文件夹: a folder picked is the project, made at once (no Add to
	// press after it). It asks for the folder straight away, with this
	// computer's own dialog or the Hub's folder browser; no folder, and the
	// New menu shows again (C10). The typed path below is only for where
	// neither can ask. A new empty folder and a clone still need their name
	// or URL.
	picked := func(dir string) {
		s.path, s.open, s.asking = dir, true, false
		if s.pane == "folder" && strings.TrimSpace(dir) != "" {
			s.makeProject(p, w)
		}
	}
	if s.pane == "folder" && !s.browsed {
		s.browsed = true
		s.asking = s.fp.Choose(p, w, "", s.path, picked, s.backToMenu)
	}
	if s.pane == "folder" && (s.asking || s.fp.IsOpen()) {
		return // the dialog or the browser asks; nothing typed under it
	}
	pathRow := func(field func()) {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			field()
			s.fp.Buttons(c, p, w, "", s.path, picked)
		})
	}
	ui.Column(c).Gap(6).Padding(0, 4).Children(func() {
		if s.pane == "clone" {
			nui.SectLabel(c, nui.T("Repository URL"))
			nui.TextBox(c.Key("newmenu-url"), &s.url, "https://github.com/owner/repo.git").Font(nui.Mono).AutoFocus()
			nui.SectLabel(c, nui.T("Into the folder"))
			pathRow(func() {
				nui.TextBox(c.Key("newmenu-path"), &s.path, cloneDest(s.url)).Font(nui.Mono).Grow(1).MinWidth(0)
			})
		} else {
			nui.SectLabel(c, nui.T("Folder"))
			pathRow(func() {
				nui.TextBox(c.Key("newmenu-path"), &s.path, "~/Projects/my-app").Font(nui.Mono).AutoFocus().Grow(1).MinWidth(0)
			})
		}
		if s.pane == "empty" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.T("Initialize a git repository")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1)
				nui.Toggle(c, &s.git).Label(nui.T("Initialize a git repository"))
			})
		}
		nui.Faint(c, nui.T("It shows as a project with a draft agent in it; launch it when it is set up."))
		s.errLine(c)
		ui.Row(c).Gap(8).MarginTop(4).Children(func() {
			ui.Spacer(c)
			verb := map[string]string{"folder": nui.T("Add"), "empty": nui.T("Create"), "clone": nui.T("Clone")}[s.pane]
			ok := strings.TrimSpace(s.path) != "" || s.pane == "clone" && strings.TrimSpace(s.url) != ""
			if nui.Btn(c, verb, "", nui.BtnPrimary, nui.BtnMd).Disabled(s.busy || !ok).Clicked() {
				s.makeProject(p, w)
			}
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

func (s *Menu) makeProject(p *nui.Page, w *client.Workspace) {
	pane, dir, url, git := s.pane, strings.TrimSpace(s.path), strings.TrimSpace(s.url), s.git
	if pane == "clone" && dir == "" {
		dir = cloneDest(url)
	}
	s.busy, s.err = true, ""
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		if pane == "folder" {
			return nil
		}
		pf, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		var err error
		if pane == "empty" {
			dir, err = pf.MakeFolder(ctx, "", dir, git)
		} else {
			dir, err = pf.CloneRepo(ctx, "", url, dir)
		}
		return err
	}, func(err error) {
		s.busy = false
		if err != nil {
			s.err = nui.ErrText(err)
			return
		}
		s.at.Project, s.at.Parent = "", ""
		s.putDrafts(p, w, []client.Draft{{Dir: dir, Name: filepath.Base(dir), MayDelegate: true}})
	})
}

// putDrafts makes drafts where the menu was opened (under its agent, else
// in its project, else the default one), the first the lead of the rest,
// and shows them on the board.
func (s *Menu) putDrafts(p *nui.Page, w *client.Workspace, ds []client.Draft) {
	if len(ds) == 0 {
		return
	}
	if s.hooks.Put != nil {
		// The page makes them where its menu opened; a project just made
		// has its own folder.
		own := ds[0].Dir != ""
		s.hooks.Put(ds, own)
		s.close()
		return
	}
	first := ds[0]
	if first.Dir == "" && first.Parent == "" {
		if a, ok := ParentOf(w, s.at.Parent); ok {
			first.Parent = a.ID
		} else {
			first.Dir = projectPath(w, s.at.Project)
		}
	}
	if first.Dir == "" && first.Parent == "" {
		first.Dir = DefaultProject(w)
	}
	if first.Dir == "" && first.Parent == "" {
		// No project to draft in: pick a folder first (no dead end), then
		// the drafts go there.
		ds[0] = first
		s.fp.Open(p, w, "", "", func(dir string) {
			ds[0].Dir, ds[0].Name = dir, filepath.Base(dir)
			s.putDrafts(p, w, ds)
		})
		return
	}
	ds = append([]client.Draft{first}, ds[1:]...)
	m := DefaultMember(w, "")
	for i := range ds {
		if ds[i].Program == "" {
			ds[i].Program, ds[i].Model, ds[i].Effort, ds[i].Device = m.Program, m.Model, m.Effort, m.Device
			if ds[i].Mode == "" {
				ds[i].Mode = m.Mode
			}
		}
	}
	s.busy = true
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		var lead string
		for i, d := range ds {
			if i > 0 {
				d.Parent = lead
			}
			x, err := ops.PutDraft(ctx, d)
			if err != nil {
				return err
			}
			if i == 0 {
				lead = x.ID
			}
		}
		return nil
	}, func(err error) {
		s.busy = false
		if err != nil {
			s.err = nui.ErrText(err)
			return
		}
		s.close()
		if p.Head != "board" {
			p.Go("/board")
		}
	})
}
