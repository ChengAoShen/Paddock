package board

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

type emptyBoardSource struct {
	*client.Mock
	withProject bool
}

func (s emptyBoardSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	w.Tasks, w.Agents, w.Attention = nil, nil, nil
	if !s.withProject {
		w.Projects = nil
	}
	return w, err
}

// asleepBoardSource is a board whose agents are all asleep: the Graph
// hides them (the owner's default), so it draws no graph.
type asleepBoardSource struct{ *client.Mock }

func (s asleepBoardSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	for i := range w.Agents {
		w.Agents[i].Asleep = true
	}
	w.Attention = nil
	return w, err
}

func newBoardApp(t *testing.T, src client.Source, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	client.SetLanguage("en", true)
	nui.SetLang("en")
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 900)
	for range 5 {
		tt.Frame()
	}
	return a, tt
}

// The empty board's "New task" opens the "＋ New" menu over the board (no
// page of its own), in the board's project.
func TestEmptyBoardNewTaskNavigates(t *testing.T) {
	for _, tc := range []struct {
		name, start, want string
		withProject       bool
	}{
		{"no projects", "/board", "/board", false},
		{"project without tasks", "/board?project=web", "/board?project=web", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newBoardApp(t, emptyBoardSource{client.NewMock(false), tc.withProject}, tc.start)
			if err := tt.Click("New task"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			if got := a.Router.Location(); got != tc.want {
				t.Fatalf("route = %q, want %q", got, tc.want)
			}
			if !tt.HasText("New conversation") {
				t.Fatalf("the menu did not open: %q", tt.Texts())
			}
		})
	}
}

// The toolbar's "＋ New" opens the small "＋ New" menu in every case, never
// the full new-task page: an empty board, a board whose agents are all
// asleep (the Graph draws none), the timeline and the columns.
func TestBoardNewOpensMenuEverywhere(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		src         func() client.Source
	}{
		{"empty board", "/board", func() client.Source { return emptyBoardSource{client.NewMock(false), true} }},
		{"all asleep", "/board", func() client.Source { return asleepBoardSource{client.NewMock(false)} }},
		{"timeline", "/board?view=timeline", func() client.Source { return client.NewMock(false) }},
		{"columns", "/board?view=columns", func() client.Source { return client.NewMock(false) }},
		{"graph", "/board", func() client.Source { return client.NewMock(false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newBoardApp(t, tc.src(), tc.start)
			if err := tt.Click("New"); err != nil {
				t.Fatal(err)
			}
			for range 4 {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			if got := a.Router.Location(); got != tc.start {
				t.Fatalf("\"New\" went to %q, want the menu on %q", got, tc.start)
			}
			for _, s := range []string{"New conversation", "Open a folder…"} {
				if !tt.HasText(s) {
					t.Fatalf("no %q: the \"New\" menu did not open: %q", s, tt.Texts())
				}
			}
		})
	}
}

// A draft the "＋ New" menu makes where the board drew no Graph (no tasks
// yet, every agent asleep, the timeline over sleepers) shows at once, its
// editor open: the board draws the Graph whenever there are drafts.
func TestBoardNewDraftShowsWithoutGraph(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		src         func() client.Source
	}{
		{"empty board", "/board", func() client.Source { return emptyBoardSource{client.NewMock(false), true} }},
		{"all asleep", "/board", func() client.Source { return asleepBoardSource{client.NewMock(false)} }},
		{"timeline, all asleep", "/board?view=timeline", func() client.Source { return asleepBoardSource{client.NewMock(false)} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, tt := newBoardApp(t, tc.src(), tc.start)
			if err := tt.Click("New"); err != nil {
				t.Fatal(err)
			}
			for range 4 {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			if err := tt.Click("Blank Agent"); err != nil {
				t.Fatal(err)
			}
			for range 10 {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			if tt.HasText("All agents are asleep") || tt.HasText("No tasks yet") || !tt.HasText("Launch") {
				t.Fatalf("the new draft is not on the board, its editor open: %q", tt.Texts())
			}
		})
	}
}
