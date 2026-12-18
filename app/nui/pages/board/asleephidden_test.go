package board

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/pages/board/graph"
)

// someAsleepSource puts one team's agents to sleep: a team all asleep is
// not hidden, it goes to the folded Stopped region (0.0.23, C5: a stopped
// project never vanishes).
type someAsleepSource struct{ *sample.Mock }

func (s someAsleepSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err != nil || len(w.Tasks) < 2 {
		return w, err
	}
	sleepy := w.Tasks[len(w.Tasks)-1].ID
	for i := range w.Agents {
		if w.Agents[i].TaskID == sleepy {
			w.Agents[i].Asleep, w.Agents[i].Status = true, client.StatusStopped
		}
	}
	w.Attention = nil
	return w, err
}

func TestGraphKeepsStoppedTeam(t *testing.T) {
	a, tt := newBoardApp(t, someAsleepSource{sample.New(false)}, "/board")
	graph.SetPrefs(a, func(p *graph.Prefs) { p.ShowAsleep = false })
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("Stopped") {
		t.Fatal("a team all asleep is not in the Stopped region")
	}
	if tt.HasText("asleep hidden") {
		t.Error("a team all asleep is counted as hidden")
	}
}
