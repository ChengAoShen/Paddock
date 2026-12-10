package graph

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui/nuitest"
)

// The sample lead's dev server, running in the background, is a small
// card under the lead with how long it runs and its last output line; its
// menu stops it, and once stopped it stays a moment, faint.
func TestGraphBackgroundTask(t *testing.T) {
	_, m, tt, s0 := newAdvisorApp(t)
	var n *Node
	for _, x := range s0.L.Nodes {
		if x.Agent != nil && x.Agent.BgTask == "bg-dev" {
			n = x
		}
	}
	if n == nil || n.Agent.ParentID != "a-lead" || n.Kind != KindSub {
		t.Fatalf("no background task card under the lead: %+v", n)
	}
	s0.v = viewT{k: 1.6, tx: s0.W/2 - (n.X+n.W/2)*1.6, ty: s0.H/2 - (n.Y+n.H/2)*1.6}
	s0.userView = true
	frames(tt, 3, 16*time.Millisecond)
	found := false
	for _, s := range tt.Texts() {
		found = found || strings.HasPrefix(s, "Running for") && strings.Contains(s, "page reload")
	}
	if !tt.HasText("Start the web dev server") || !found {
		t.Fatalf("no task line in %q", tt.Texts())
	}
	if dir := os.Getenv("PADDOCK_SHOTS"); dir != "" {
		frames(tt, 30, 20*time.Millisecond)
		nuitest.SavePNG(t, filepath.Join(dir, "graph-background-task.png"), tt.Image())
	}
	rightClickCard(t, tt, s0, n.ID)
	if err := tt.ChooseMenuItem("Stop"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	frames(tt, 4, 16*time.Millisecond)
	d, _ := m.Session(t.Context(), "a-lead")
	for _, x := range d.Tasks {
		if x.ID == "bg-dev" && x.Status != client.TaskStopped {
			t.Fatalf("not stopped: %+v", x)
		}
	}
	if x := s0.L.ByID[n.ID]; x == nil || !x.Agent.Ended {
		t.Fatalf("the stopped task does not stay a moment, faint: %+v", x)
	}
}
