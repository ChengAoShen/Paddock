// Package newmenu is the ＋ New panel every page opens (nui.OpenNew): the
// one way to start work (the owner's design of 2026-12-23). It is not a
// page: it draws through nui.NewMenuLayer over whatever page shows. Three
// tabs:
//
//	New task      a project, what to do, how (one agent, a lead with
//	              members, versions, an advisor, a pipeline), the program
//	              and model, the rest under More; one Start
//	New project   open a folder · a new empty folder · clone a git URL; it
//	              goes on to the task, in that project
//	Template      the ready-made, the person's own and a pasted one; one
//	              chosen fills the task
//
// Opened for an agent it adds one under it. The board's Graph opens a list
// at its places instead (a card, a region, the background), with Show and
// its Hooks, which makes drafts there too: drafts are only the Graph's.
//
// The panel is in menu.go, its tabs in forms.go, the task's options in
// more.go, the ways to a new project in projfield.go, the Graph's list in
// list.go.
package newmenu

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.NewMenuLayer = func(p *nui.Page, at nui.NewAt, done func()) { Show(p, at, Hooks{}, done) }
}

// Hooks are what the Graph adds: its list, with rows for what is typed, and
// how its drafts are made (placed where the menu opened, selected,
// undoable).
type Hooks struct {
	// Placeholder is the search box's ("" Search).
	Placeholder string
	// Typed are rows for the query, shown before the others, unfiltered.
	Typed func(q string) []Row
	// Put makes drafts (own: at the project made, not where the menu
	// opened). With it the panel is the list; without it, the tabs.
	Put func(ds []client.Draft, own bool)
	// NoProjects leaves out New project (a menu opened on an agent).
	NoProjects bool
	// Project and Program are a new task's defaults (a folder, a program
	// id; "" the panel's own).
	Project, Program string
}

// The panes: the tabs, Add an agent, and the Graph's list.
const (
	paneTask     = "task"
	paneProject  = "project"
	paneTemplate = "template"
	paneUnder    = "under"
	paneList     = "list"
)

// menu is the panel while it is open.
type menu struct {
	p     *nui.Page
	at    nui.NewAt
	hooks Hooks
	close func()

	pane   *ui.Signal[string]
	only   *ui.Signal[bool]   // New project alone, no tabs, until there is one
	query  *ui.Signal[string] // the Graph's list
	proj   *ui.Signal[string] // the task's project, its folder
	prompt *ui.Signal[string] // what to do
	called *ui.Signal[string] // the agent's name, "" none given
	member *ui.Signal[client.Member]
	x      *moreForm // how, and More (more.go)
	np     *newProject
	busy   *ui.Signal[bool]
	err    *ui.Signal[string]
	rename *ui.Signal[string] // a template's id while its name is edited
	name   *ui.Signal[string] // and the name
	made   made               // what a failed Start got done (a retry reuses it)
}

// newMenu makes the panel for at.
func newMenu(p *nui.Page, at nui.NewAt, h Hooks, done func()) *menu {
	m := &menu{p: p, at: at, hooks: h, close: done}
	w := ui.Untrack(p.Workspace)
	pane, only := paneTask, false
	switch {
	case at.Parent != "" && m.canUnder(w):
		pane = paneUnder
	case h.Put != nil:
		pane = paneList
	case at.Pane == nui.NewProjectPane && !p.Phone:
		pane, only = paneProject, true
	}
	m.pane, m.only, m.query = ui.NewSignal(pane), ui.NewSignal(only), ui.NewSignal("")
	m.proj, m.prompt = ui.NewSignal(m.defaultProject(w)), ui.NewSignal(at.Prompt)
	member := DefaultMember(w, h.Program)
	if pane == paneUnder {
		a, _ := ParentOf(w, at.Parent)
		member = DefaultMember(w, a.Program)
	}
	m.member, m.called = ui.NewSignal(member), ui.NewSignal("")
	m.busy, m.err = ui.NewSignal(false), ui.NewSignal("")
	m.np, m.x = newNewProject(p, m.useProject), newMoreForm(p.App)
	m.rename, m.name = ui.NewSignal(""), ui.NewSignal("")
	return m
}

// Show makes the panel at's button opened, beside it: in the shared
// floating panel on a computer, in a sheet on a phone. It is made as it
// opens and forgotten as it closes; done closes it, and runs when the
// person does. A press outside does not close it while a start is under
// way, and it waits, hidden, under the folder browser.
func Show(p *nui.Page, at nui.NewAt, h Hooks, done func()) { newMenu(p, at, h, done).show() }

func (m *menu) working() bool { return m.busy.Get() || m.np.busy.Get() }

func (m *menu) show() {
	shown := ui.NewSignal(true)
	ui.Watch(shown.Get, func(on, _ bool) {
		switch {
		case on || m.np.fp.IsOpen():
		case ui.Untrack(m.working):
			shown.Set(true)
		default:
			m.close()
		}
	})
	ui.Watch(m.np.fp.IsOpen, func(on, was bool) {
		if on || was {
			shown.Set(!on)
		}
	})
	ui.Watch(func() bool { return nui.Can(m.p.Workspace(), "full") }, func(can, _ bool) {
		if !can {
			m.p.App.Toast(nui.T("Not supported by this data source"))
			m.close()
		}
	})
	if m.p.Phone {
		nui.Modal(shown, nui.T("New"), 420, func(func()) {
			ui.Column().Style(s.Gap(8), s.Padding(0, 12, 12, 12)).Children(m.body)
		}, nil, nui.Busy(m.working))
		return
	}
	side, room := m.room()
	width := float32(400)
	if m.hooks.Put != nil {
		width = 320
	}
	nui.Popover(m.anchor(), shown, nui.PopoverOpts{Width: width, Side: side, MaxHeight: room, Title: nui.T("New"), Bare: true}, func(func()) {
		ui.Column().Style(s.Gap(8), s.Padding(12), s.LineHeight(1.3)).Children(m.body)
	})
}

// roomy is the height the panel wants for the task's form.
const roomy = 480

// room is the side of its button the panel opens on, and the height it has
// there: it stays on that side however its parts unfold, and scrolls when
// they are taller, so that nothing jumps.
func (m *menu) room() (ui.Side, func() float32) {
	size, r := ui.Current().Size(), m.at.Anchor
	if r.W == 0 && r.H == 0 {
		r = noButton
	}
	const edge = 14 // what the shared panel keeps from its button and the window
	below := func() float32 { return size.Get().Height - r.Y - r.H - edge }
	if b := ui.Untrack(below); b >= roomy || b >= r.Y-edge {
		return ui.SideBottom, below
	}
	return ui.SideTop, func() float32 { return r.Y - edge }
}

// noButton is the line at the top of the window, in the middle, that the
// panel opens under when no button opened it (⌘N, the palette).
var noButton = ui.Rect{Y: nui.BarH + nui.InsetPx + 1, W: 400, H: 1}

// anchor stands where the button that opened the panel is, which may be in
// another part of the window or gone with its own menu: a box of its size
// that takes no input.
func (m *menu) anchor() ui.Element {
	size, r := ui.Current().Size(), m.at.Anchor
	left := func() float32 { return r.X }
	if r.W == 0 && r.H == 0 {
		r = noButton
		left = func() float32 { return (size.Get().Width - r.W) / 2 }
	}
	return ui.Box().Style(s.Position(s.Absolute), s.Left(left), s.Top(r.Y), s.Width(r.W), s.Height(r.H)).PassThrough(true)
}

// tabs are the panel's three; a phone starts tasks, it makes no projects.
func (m *menu) tabs() []nui.Option {
	l := nui.Opts(paneTask, nui.T("New task"), paneProject, nui.T("New project"), paneTemplate, nui.T("Use a template"))
	if m.p.Phone {
		return []nui.Option{l[0], l[2]}
	}
	return l
}

func (m *menu) body() {
	head := func() string {
		switch pane := m.pane.Get(); {
		case pane == paneUnder:
			return nui.T("Add an agent")
		case m.hooks.Put != nil && pane == paneTask:
			return nui.T("New task")
		case m.hooks.Put != nil && pane == paneProject || m.only.Get():
			return nui.T("New project")
		}
		return ""
	}
	ui.Show(func() bool { return head() != "" }, func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinHeight(24)).Children(func() {
			if m.hooks.Put != nil {
				nui.IconBtn("chevron.left", nui.T("Back"), 12).OnClick(func() { m.open(paneList) })
			}
			ui.Text(head).Style(s.FontSize(nui.FS), s.FontWeight(600), s.TextColor(nui.Tok().Text), s.SingleLine(true))
		})
	})
	if m.hooks.Put == nil && ui.Untrack(m.pane.Get) != paneUnder {
		ui.Show(func() bool { return !m.only.Get() }, func() { kit.SegmentedFull(m.pane.Get, m.tabs(), m.open) })
	}
	ui.DynamicOn(m.pane.Get, func(pane string) {
		gap := float32(6)
		if m.p.Phone && pane == paneUnder {
			gap = 5 // Start stays over the keyboard of the smallest phone
		}
		ui.Column().Style(s.Gap(gap), s.MinWidth(0)).Children(func() {
			switch pane {
			case paneUnder:
				m.underPane()
			case paneProject:
				m.projectPane()
			case paneTemplate:
				m.templatePane()
			case paneList:
				m.listPane()
			default:
				m.taskPane()
			}
		})
	})
}

func (m *menu) canUnder(w *client.Workspace) bool {
	if _, ok := m.p.App.Backend().Source().(client.TeamAPI); !ok {
		return false
	}
	_, ok := ParentOf(w, m.at.Parent)
	return ok
}

func (m *menu) defaultProject(w *client.Workspace) string {
	if m.hooks.Project != "" {
		return m.hooks.Project
	}
	if dir := projectPath(w, m.at.Project); dir != "" {
		return dir
	}
	return DefaultProject(w)
}

// open goes to a pane. What the others hold stays.
func (m *menu) open(pane string) {
	m.err.Set("")
	m.np.fold()
	m.pane.Set(pane)
}

// useProject takes a new project's folder: it is the task's, whose form
// shows. From the Graph's list it is a draft in the project, there.
func (m *menu) useProject(dir string) {
	if m.hooks.Put != nil && m.pane.Peek() == paneProject {
		m.putDrafts([]client.Draft{{Dir: dir, Name: filepath.Base(dir), MayDelegate: true}})
		return
	}
	m.proj.Set(dir)
	m.only.Set(false)
	m.pane.Set(paneTask)
}

// startConv starts the task's form; then is given the lead's id or an
// error. A Start again after one that failed part way (its goal not set)
// goes on with the conversation that one made, not a second.
func (m *menu) startConv(then func(id string, err error)) {
	l, err := plan(m.p.App, m.p.Workspace(), m.proj.Peek(), m.agent(), m.prompt.Peek(), m.x.get())
	if err != nil {
		m.err.Set(nui.ErrText(err))
		return
	}
	l.made = &m.made
	m.busy.Set(true)
	m.err.Set("")
	l.Start(m.p.App, then)
}

// agent is the form's agent, by the name typed.
func (m *menu) agent() client.Member {
	a := m.member.Peek()
	a.Name = strings.TrimSpace(m.called.Peek())
	return a
}

func (m *menu) startUnder() {
	parent := m.at.Parent
	if a, ok := ParentOf(m.p.Workspace(), parent); ok {
		parent = a.ID
	}
	m.busy.Set(true)
	m.err.Set("")
	AddUnder(m.p.App, parent, m.agent(), m.prompt.Peek(), m.started)
}

// started ends a start: the conversation opens; an error stays in the form.
func (m *menu) started(id string, err error) {
	m.busy.Set(false)
	if err != nil {
		m.err.Set(nui.ErrText(err))
		return
	}
	m.close()
	switch {
	case id != "":
		m.p.Go("/session/" + id)
	case m.p.Head != "board":
		m.p.Go("/board") // a pipeline whose first stage has not started yet
	}
}

// putDrafts makes drafts where the Graph opened the menu; a project just
// made has its own folder.
func (m *menu) putDrafts(ds []client.Draft) {
	m.hooks.Put(ds, ds[0].Dir != "")
	m.close()
}
