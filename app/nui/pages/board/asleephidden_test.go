package board

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/pages/board/graph"
)

// someAsleepSource puts one team's agents to sleep: the graph leaves them
// out and says how many, with Show beside it.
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

func TestGraphSaysAsleepHidden(t *testing.T) {
	a, tt := newBoardApp(t, someAsleepSource{sample.New(false)}, "/board")
	graph.SetPrefs(a, func(p *graph.Prefs) { p.ShowAsleep = false })
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("asleep hidden") {
		t.Fatal("the graph does not say that agents asleep are hidden")
	}
	if err := tt.Click("Show"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if !graph.CurrentPrefs(a).ShowAsleep {
		t.Error("Show did not show the agents asleep")
	}
	if tt.HasText("asleep hidden") {
		t.Error("the note stays once they show")
	}
}
