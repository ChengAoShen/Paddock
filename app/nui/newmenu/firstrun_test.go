package newmenu

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// bare is the sample with no project and no conversation: a first run.
type bare struct{ *sample.Mock }

func (b bare) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := b.Mock.Workspace(ctx)
	if w != nil {
		w.Projects, w.Tasks, w.Agents, w.Approvals, w.Messages = nil, nil, nil, nil, nil
	}
	return w, err
}

func firstRunApp(t *testing.T, empty bool) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	var src client.Source = sample.New(false)
	if empty {
		src = bare{sample.New(false)}
	}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	return a, tt
}

func frames(tt *ui.Tester) {
	for range 5 {
		tt.Frame()
	}
}

func pageOf(a *nui.App) *nui.Page { return &nui.Page{App: a, Router: a.Router} }

// With no project the menu's project rows come first; with projects the
// conversation rows do. The pipeline row is there, and starts the form
// with the pipeline chosen.
func TestMenuRowOrder(t *testing.T) {
	for _, empty := range []bool{true, false} {
		a, _ := firstRunApp(t, empty)
		s := &Menu{open: true}
		p := pageOf(a)
		w := a.Workspace()
		rows := s.rows(p, w)
		want := "conv"
		if empty {
			want = "folder"
		}
		if rows[0].key != want {
			t.Errorf("empty=%v: first row %q, want %q", empty, rows[0].key, want)
		}
		var pipe *row
		for i := range rows {
			if rows[i].key == "pipeline" {
				pipe = &rows[i]
			}
		}
		if pipe == nil {
			t.Fatalf("empty=%v: no pipeline row", empty)
		}
		pipe.run()
		if s.pane != "conv" || s.x.shape != kPipeline {
			t.Errorf("pipeline row: pane %q shape %q", s.pane, s.x.shape)
		}
	}
}

// Without a project New conversation is not a dead end: the project field
// offers the two folder entries; opening one picks the folder, keeping the
// prompt and program; cancelling the browser changes nothing.
func TestConvPaneNoProjectPicksFolder(t *testing.T) {
	a, tt := firstRunApp(t, true)
	a.OpenNew(nui.NewAt{Prompt: "hello there"})
	frames(tt)
	s := menuOf(a)
	prog := s.prog
	if s.proj != "" || prog == "" {
		t.Fatalf("proj %q prog %q", s.proj, prog)
	}
	if err := tt.Click("Choose a project"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	for _, l := range []string{"Open a folder…", "New empty folder…"} {
		if !tt.HasText(l) {
			t.Fatalf("no %q in the project field: %q", l, tt.Texts())
		}
	}
	// Cancel the browser: nothing changes.
	if err := tt.Click("Open a folder…"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if !s.fp.IsOpen() {
		t.Fatalf("the folder browser did not open: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if s.fp.IsOpen() || s.proj != "" || s.prompt != "hello there" {
		t.Fatalf("after cancel: open %v proj %q prompt %q", s.fp.IsOpen(), s.proj, s.prompt)
	}
	// Choose the folder shown.
	if err := tt.Click("Choose a project"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if err := tt.Click("Open a folder…"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if err := tt.Click("Choose this folder"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt)
	if s.proj == "" || s.prog != prog || s.prompt != "hello there" {
		t.Fatalf("after choosing: proj %q prog %q prompt %q", s.proj, s.prog, s.prompt)
	}
}

// A blank Agent with no project opens the folder browser first.
func TestBlankAgentNoProjectOpensPicker(t *testing.T) {
	a, tt := firstRunApp(t, true)
	a.OpenNew(nui.NewAt{})
	frames(tt)
	s := menuOf(a)
	if s.fp.IsOpen() {
		t.Fatal("open before asked")
	}
	if err := tt.Click("Blank Agent"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt)
	if !s.fp.IsOpen() || !s.open {
		t.Fatalf("picker open %v menu open %v", s.fp.IsOpen(), s.open)
	}
}

// There is no fixed team shape left: New conversation starts one agent
// (a team grows from it); the Pipeline row names its form.
func TestNoShapeChoice(t *testing.T) {
	a, tt := firstRunApp(t, false)
	a.OpenNew(nui.NewAt{Prompt: "x"})
	frames(tt)
	for _, s := range []string{"Solo", "Lead + team", "Team"} {
		if slices.Contains(tt.Texts(), s) {
			t.Errorf("a shape choice %q is still in New conversation: %q", s, tt.Texts())
		}
	}
}

// 打开文件夹: choosing a folder in the browser makes the project at once
// (a draft lead in it, on the board); there is no Add to press after it.
func TestOpenFolderMakesTheProject(t *testing.T) {
	a, tt := firstRunApp(t, false)
	before := len(client.DraftAgents(a.Workspace()))
	a.OpenNew(nui.NewAt{Pane: "folder"})
	frames(tt)
	s := menuOf(a)
	if !s.fp.IsOpen() {
		t.Fatalf("the folder browser did not open: %q", tt.Texts())
	}
	if err := tt.Click("Choose this folder"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt)
	a.Refresh()
	frames(tt)
	if s.open {
		t.Fatalf("the menu stayed open on its form: %q", tt.Texts())
	}
	if n := len(client.DraftAgents(a.Workspace())); n != before+1 {
		t.Fatalf("drafts %d → %d", before, n)
	}
	if p := a.Router.Path(); p != "/board" {
		t.Fatalf("went to %q", p)
	}
}
