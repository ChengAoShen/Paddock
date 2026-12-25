package newmenu

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

// bare is the sample with no project and no conversation: a first run.
type bare struct{ *sample.Mock }

func (b bare) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := b.Mock.Workspace(ctx)
	if w != nil {
		w.Projects, w.Tasks, w.Agents, w.Approvals, w.Messages = nil, nil, nil, nil, nil
	}
	return w, err
}

func emptyApp(t *testing.T, empty bool) *nui.App {
	t.Helper()
	var src client.Source = sample.New(false)
	if empty {
		src = bare{sample.New(false)}
	}
	a, _ := nuitest.App(t, src, "en", "/settings")
	return a
}

// menuApp is an App in a window, with no project when empty, its menu
// opened at at.
func menuApp(t *testing.T, empty bool, at nui.NewAt) (*nui.App, *ui.Tester) {
	t.Helper()
	a := emptyApp(t, empty)
	tt := nuitest.Window(t, a.View, 1440, 900)
	a.OpenNew(at)
	nuitest.Settle(tt)
	return a, tt
}

// pageOf is a page of a, shown in a window of its own.
func pageOf(t *testing.T, a *nui.App) *nui.Page {
	t.Helper()
	var page *nui.Page
	nui.Register(nui.PageDef{Head: "bare", Title: "Bare", View: func(p *nui.Page) { page = p }})
	was := a.Router.Path()
	a.Go("/bare")
	nuitest.Window(t, a.View, 900, 700)
	a.Go(was)
	return page
}

func menuShows(tt *ui.Tester) bool {
	return slices.ContainsFunc(tt.AccessAll(), func(x ui.AccessInfo) bool { return x.Name == "New" && x.Role != ui.RoleButton })
}

const browser = "Choose this folder" // the folder browser's button

// graphList is the panel as the Graph opens it: its list, drafts made
// counted.
func graphList(t *testing.T, empty bool) (*menu, *[]client.Draft) {
	t.Helper()
	var made []client.Draft
	m := newMenu(pageOf(t, emptyApp(t, empty)), nui.NewAt{}, Hooks{Put: func(ds []client.Draft, _ bool) { made = append(made, ds...) }}, func() {})
	return m, &made
}

// The Graph's list: with no project the project rows come first, with
// projects a new task does; its task and pipeline rows open the form, a
// blank agent is a draft. No other place offers drafts.
func TestGraphList(t *testing.T) {
	for _, empty := range []bool{true, false} {
		m, made := graphList(t, empty)
		rows := m.rows()
		want := "task"
		if empty {
			want = "folder"
		}
		if m.pane.Peek() != paneList || rows[0].Key != want {
			t.Errorf("empty=%v: pane %q, first row %q, want %q", empty, m.pane.Peek(), rows[0].Key, want)
		}
		row := func(key string) Row {
			i := slices.IndexFunc(rows, func(r Row) bool { return r.Key == key })
			if i < 0 {
				t.Fatalf("empty=%v: no %s row", empty, key)
			}
			return rows[i]
		}
		for _, c := range []struct{ key, shape string }{{"pipeline", kPipeline}, {"task", kSolo}} {
			row(c.key).Run()
			if m.pane.Peek() != paneTask || m.x.shape() != c.shape {
				t.Errorf("%s row: pane %q shape %q", c.key, m.pane.Peek(), m.x.shape())
			}
		}
		row("blank").Run()
		if len(*made) != 1 {
			t.Errorf("a blank agent made %d drafts", len(*made))
		}
	}
	_, tt := menuApp(t, false, nui.NewAt{})
	nuitest.Want(t, tt, "New task", "New project", "Use a template", "What to do", "How", "Start")
	nuitest.Gone(t, tt, "Blank Agent")
}

// kept says that the form still holds what was typed.
func kept(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	if !slices.ContainsFunc(tt.AccessAll(), func(x ui.AccessInfo) bool { return x.Value == text }) {
		t.Fatalf("%q is gone: %q", text, tt.Texts())
	}
}

// Without a project a task is not a dead end: the ways to one show in the
// form; opening a folder picks it, keeping the prompt and program;
// cancelling the browser changes nothing.
func TestTaskWithNoProject(t *testing.T) {
	_, tt := menuApp(t, true, nui.NewAt{Prompt: "hello there"})
	kept(t, tt, "hello there")
	nuitest.Want(t, tt, "Claude Code", "Open a folder…", "New empty folder…", "Clone a git URL…")
	nuitest.Click(t, tt, "Open a folder…")
	nuitest.Want(t, tt, browser)
	if menuShows(tt) {
		t.Error("the panel shows over its folder browser")
	}
	nuitest.Click(t, tt, "Cancel")
	nuitest.Gone(t, tt, browser, "~/Projects/my-app")
	nuitest.Want(t, tt, "Open a folder…") // nothing changed
	kept(t, tt, "hello there")
	nuitest.Click(t, tt, "Open a folder…", browser)
	nuitest.Gone(t, tt, browser, "Open a folder…")
	kept(t, tt, "hello there")
}

// With projects, the ways to a new one are at the end of the project field
// and unfold under it: a folder made is the task's, what was typed stays.
func TestNewProjectInTheTask(t *testing.T) {
	_, tt := menuApp(t, false, nui.NewAt{Prompt: "hello there"})
	for _, x := range tt.AccessAll() {
		if x.Name == "Project" { // the label over the field
			tt.ClickAt(ui.Point{X: x.Bounds.X + 40, Y: x.Bounds.Y + x.Bounds.H + 20})
		}
	}
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "New empty folder…")
	nuitest.Want(t, tt, "Folder", "Initialize a git repository", "Create", "What to do")
	tt.Type("~/Projects/fresh")
	nuitest.Settle(tt)
	tt.Key(0, ui.KeyEnter)
	nuitest.Settle(tt)
	nuitest.Gone(t, tt, "Initialize a git repository")
	nuitest.Want(t, tt, "fresh")
	kept(t, tt, "hello there")
	nuitest.Click(t, tt, "Start")
	if menuShows(tt) {
		t.Errorf("not started: %q", tt.Texts())
	}
}

// The sidebar's ＋ is New project alone: three ways, no tabs; a folder
// chosen goes on to the task in it, the browser closed goes back.
func TestNewProjectAlone(t *testing.T) {
	a, tt := menuApp(t, false, nui.NewAt{Pane: nui.NewProjectPane, Anchor: ui.Rect{X: 300, Y: 200, W: 80, H: 24}})
	nuitest.Want(t, tt, "New project", "Open a folder…", "New empty folder…", "Clone a git URL…")
	nuitest.Gone(t, tt, "New task", "Use a template", "What to do", browser)
	nuitest.Click(t, tt, "Open a folder…")
	nuitest.Want(t, tt, browser)
	nuitest.Click(t, tt, "Cancel")
	nuitest.Want(t, tt, "Open a folder…", "Clone a git URL…") // the ways (0.0.23, C10)
	nuitest.Gone(t, tt, browser, "Repository URL", "~/Projects/my-app")
	nuitest.Click(t, tt, "Clone a git URL…")
	nuitest.Want(t, tt, "Repository URL", "Into the folder")
	nuitest.Click(t, tt, "Open a folder…", browser)
	nuitest.Want(t, tt, "New task", "What to do", "Start")
	nuitest.Gone(t, tt, browser)
	if p, n := a.Router.Path(), len(client.DraftAgents(a.Workspace())); p != "/settings" || n != 0 {
		t.Errorf("at %s with %d drafts", p, n)
	}
}

// The panel is beside the button that opened it, in the window, from its
// first frame: under it, or over it where the window has no room (a "＋" at
// the sidebar's bottom). With no button it is at the top, in the middle.
// It keeps the edge by its button however much of it unfolds.
func TestMenuBesideItsButton(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/settings")
	for _, high := range []float32{900, 640} {
		tt := nuitest.Window(t, a.View, 1440, high)
		for _, c := range []struct {
			name string
			at   ui.Rect
		}{
			{"high", ui.Rect{X: 220, Y: 100, W: 22, H: 22}},
			{"in the middle", ui.Rect{X: 220, Y: 340, W: 22, H: 22}},
			{"at the bottom", ui.Rect{X: 220, Y: high - 40, W: 22, H: 22}},
			{"at the right", ui.Rect{X: 1400, Y: 60, W: 30, H: 26}},
			{"none", ui.Rect{}},
		} {
			a.OpenNew(nui.NewAt{Anchor: c.at})
			tt.Frame()
			first, ok := tt.AccessNamed("New")
			for _, x := range tt.AccessAll() {
				if x.Name == "New" && x.Role != ui.RoleButton {
					first, ok = x, true
				}
			}
			if !ok {
				t.Fatalf("%v %s: not open in its first frame", high, c.name)
			}
			r := first.UnclippedBounds
			in := func(r ui.Rect) bool { return r.X >= 0 && r.Y >= 0 && r.X+r.W <= 1440 && r.Y+r.H <= high }
			if !in(r) || r.W != 400 || r.H < 100 {
				t.Errorf("%v %s: %v is not in the window", high, c.name, r)
			}
			under := r.Y - (c.at.Y + c.at.H)
			if c.at.W == 0 {
				if r.X != 520 || r.Y > 90 {
					t.Errorf("%s: at %v", c.name, r)
				}
			} else {
				if gap := max(under, c.at.Y-(r.Y+r.H)); gap < 0 || gap > 10 {
					t.Errorf("%v %s: %v is not beside %v", high, c.name, r, c.at)
				}
				if r.X > c.at.X || r.X+r.W < c.at.X+c.at.W {
					t.Errorf("%v %s: %v is not over or under %v", high, c.name, r, c.at)
				}
			}
			now := func() ui.Rect {
				for _, x := range tt.AccessAll() {
					if x.Name == "New" && x.Role != ui.RoleButton {
						return x.UnclippedBounds
					}
				}
				return ui.Rect{}
			}
			nuitest.Settle(tt)
			if now() != r {
				t.Errorf("%v %s: it moved from %v to %v", high, c.name, r, now())
			}
			more, _ := tt.AccessNamed("More options")
			tt.Focus("More options")
			tt.Key(0, ui.KeyEnter)
			nuitest.Settle(tt)
			big := now()
			if !in(big) || big.H < r.H || big.X != r.X || under >= 0 && big.Y != r.Y || under < 0 && big.Y+big.H != r.Y+r.H {
				t.Errorf("%v %s: unfolded (%v), it went from %v to %v", high, c.name, more.Name, r, big)
			}
			tt.Key(0, ui.KeyEscape)
			nuitest.Settle(tt)
			if now().W != 0 {
				t.Fatalf("%v %s: Escape did not close it", high, c.name)
			}
		}
	}
}

// The panel by the keys: it opens on what to do, ⌘⏎ starts it.
func TestPanelKeys(t *testing.T) {
	a, tt := menuApp(t, false, nui.NewAt{})
	tt.Type("write the docs")
	nuitest.Settle(tt)
	kept(t, tt, "write the docs")
	tt.Key(ui.Cmd, ui.KeyEnter)
	nuitest.Settle(tt)
	if p := a.Router.Path(); !strings.HasPrefix(p, "/session/") || menuShows(tt) {
		t.Errorf("⌘⏎ did not start it: at %s", p)
	}
}

// The panel's panes, for a person to look at (NUI_SHOTS), and a read with
// nothing new makes nothing in them.
func TestMenuPanes(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	btn := ui.Rect{X: 1330, Y: 10, W: 80, H: 32}
	for _, c := range []struct {
		name   string
		at     nui.NewAt
		clicks []string
		w, h   float32
		dark   bool
	}{
		{"task", nui.NewAt{Anchor: btn}, nil, 1440, 900, false},
		{"task-dark", nui.NewAt{Anchor: btn}, []string{"More options"}, 1440, 900, true},
		{"task-more", nui.NewAt{Anchor: btn}, []string{"More options"}, 1440, 900, false},
		{"task-1000", nui.NewAt{Anchor: ui.Rect{X: 948, Y: 10, W: 32, H: 32}}, []string{"More options"}, 1000, 700, false},
		{"task-clone", nui.NewAt{Anchor: btn}, []string{"New project", "Clone a git URL…"}, 1440, 900, false},
		{"template", nui.NewAt{Anchor: btn}, []string{"Use a template"}, 1440, 900, false},
		{"template-dark", nui.NewAt{Anchor: btn}, []string{"Use a template"}, 1440, 900, true},
		{"project", nui.NewAt{Pane: nui.NewProjectPane, Anchor: ui.Rect{X: 210, Y: 480, W: 16, H: 16}}, []string{"New empty folder…"}, 1440, 900, false},
		{"under", nui.NewAt{Parent: "a-backend", Anchor: btn}, nil, 1440, 900, false},
	} {
		a, _ := nuitest.App(t, sample.New(false), "zh", "/settings")
		SaveTemplate(a, "后端三人组", []TemplateAgent{{Member: client.Member{Program: "claude"}, Name: "负责人"}, {Member: client.Member{Program: "codex"}, Name: "后端"}}, nil)
		if c.dark {
			a.SaveSettings(func(x *nui.Settings) { x.Theme = "dark" })
		}
		tt := nuitest.Window(t, a.View, c.w, c.h)
		a.OpenNew(c.at)
		nuitest.Settle(tt)
		for _, x := range c.clicks {
			nuitest.Click(t, tt, nui.T(x))
		}
		nuitest.Shot(t, tt, dir, "newmenu-"+c.name)
		was := tt.Stats().Made
		a.Refresh()
		nuitest.Settle(tt)
		if n := tt.Stats().Made - was; n != 0 {
			t.Errorf("%s: a read with nothing new made %d elements", c.name, n)
		}
		if u := tt.Untracked(); len(u) != 0 {
			t.Errorf("%s: read once: %v", c.name, u)
		}
	}
	a, _ := nuitest.App(t, sample.New(false), "zh", "/me", nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.PhoneView("/me"), 402, 874)
	a.OpenNew(nui.NewAt{})
	nuitest.Settle(tt)
	nuitest.Shot(t, tt, dir, "newmenu-phone")
	nuitest.Click(t, tt, nui.T("Use a template"))
	nuitest.Shot(t, tt, dir, "newmenu-phone-template")
}

// Onboarding's first task: the form starts a conversation, with a way to
// get a project when there is none.
func TestFirstTask(t *testing.T) {
	var started string
	nui.Register(nui.PageDef{Head: "first", Title: "First", View: func(p *nui.Page) {
		NewFirstTask(p).Draw(func(id string) { started = id })
	}})
	a, _ := nuitest.App(t, bare{sample.New(false)}, "en", "/first")
	tt := nuitest.Window(t, a.View, 900, 700)
	b, _ := tt.AccessByRole(ui.RoleButton, "Start")
	if !b.Disabled {
		t.Error("Start with no project")
	}
	nuitest.Click(t, tt, "Open a folder…", browser, "Start")
	if started == "" {
		t.Fatalf("nothing started: %q", tt.Texts())
	}
}
