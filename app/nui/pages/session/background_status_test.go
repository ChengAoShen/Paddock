package session

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// bgSource is an idle agent (its turn is over) with a background task.
func bgSource(status string) func(*sample.Mock) client.Source {
	return func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy, d.Agent.Status = false, client.StatusIdle
			d.Tasks = []client.BackgroundTask{{ID: "k1", Title: "npm run dev", Status: status, Started: time.Now()}}
		}}
	}
}

// When the turn is over but a background task runs, the composer's working
// line says so with the task, and the round button stays Send, not Stop.
func TestBackgroundTaskWorkingLine(t *testing.T) {
	a, _ := newAppOn(t, bgSource(client.TaskRunning), "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Running in the background · npm run dev") {
		t.Fatalf("no working line: %q", tt.Texts())
	}
	if _, ok := tt.Find("Stop"); ok {
		t.Error("Stop while only a background task runs")
	}
	if _, ok := tt.Find("Send"); !ok {
		t.Errorf("no Send button: %q", tt.Texts())
	}
}

// An ended task shows no line.
func TestBackgroundTaskEndedNoLine(t *testing.T) {
	a, _ := newAppOn(t, bgSource(client.TaskDone), "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if tt.HasText("Running in the background") {
		t.Fatalf("a finished task is shown as running: %q", tt.Texts())
	}
}
