package board

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

type emptyBoardSource struct {
	*sample.Mock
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
type asleepBoardSource struct{ *sample.Mock }

func (s asleepBoardSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	for i := range w.Agents {
		w.Agents[i].Asleep = true
	}
	w.Attention = nil
	return w, err
}

// The empty board's New task opens the ＋ New panel over the board (no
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
			a, tt := boardAt(t, emptyBoardSource{sample.New(false), tc.withProject}, "en", tc.start, 1440)
			nuitest.Click(t, tt, "New task")
			if got := a.Router.Location(); got != tc.want {
				t.Fatalf("route = %q, want %q", got, tc.want)
			}
			if !tt.HasText("What to do") {
				t.Fatalf("the menu did not open: %q", tt.Texts())
			}
		})
	}
}

// Where every agent is asleep, N still makes a draft on the Graph, which
// shows at once, its editor open.
func TestBoardNewDraftOverSleepers(t *testing.T) {
	_, tt := boardAt(t, asleepBoardSource{sample.New(false)}, "en", "/board", 1440)
	tt.Key(0, ui.KeyN)
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Blank Agent")
	if tt.HasText("All agents are asleep") || !tt.HasText("Launch") {
		t.Fatalf("the new draft is not on the board, its editor open: %q", tt.Texts())
	}
}

// lookOnly is a source this device may only look at.
type lookOnly struct{ client.Source }

func (s lookOnly) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Source.Workspace(ctx)
	if w != nil {
		w.Hub.Perm = "view"
	}
	return w, err
}

// A device that may only look gets no New on the board, which answered with
// an error (B2): not in the top bar, not on an empty board.
func TestBoardViewOnlyHasNoNew(t *testing.T) {
	for _, start := range []string{"/board", "/board?view=timeline", "/board?view=columns"} {
		_, tt := boardAt(t, lookOnly{sample.New(false)}, "en", start, 1440)
		if tt.HasExactText("New") {
			t.Errorf("%s: a New button: %q", start, tt.Texts())
		}
	}
	_, tt := boardAt(t, lookOnly{emptyBoardSource{sample.New(false), true}}, "en", "/board", 1440)
	nuitest.Want(t, tt, "No tasks yet")
	if tt.HasExactText("New") || tt.HasExactText("New task") {
		t.Errorf("empty: a New button: %q", tt.Texts())
	}
}
