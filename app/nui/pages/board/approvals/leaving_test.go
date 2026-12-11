package approvals

import (
	"paddock/app/nui"
	"testing"
	"time"

	"paddock/app/client"
)

// An answered card stays away while the workspace still lists it (the Hub
// has not answered yet), and is forgotten once it is gone: it no longer
// came back on the next frame as if the press were lost.
func TestAnsweredCardStaysAway(t *testing.T) {
	a := &nui.App{}
	pageStateOf(a).leaving = map[string]time.Time{"a1": time.Now()}
	w := &client.Workspace{Approvals: []client.Approval{{ID: "a1"}, {ID: "a2"}}}
	if got := Waiting(a, w, nil); len(got) != 1 || got[0].ID != "a2" {
		t.Fatalf("waiting %+v", got)
	}
	if !Leaving(a, "a1") {
		t.Fatal("forgotten while still listed")
	}
	w.Approvals = w.Approvals[1:]
	Waiting(a, w, nil)
	if Leaving(a, "a1") {
		t.Error("kept after the workspace dropped it")
	}
}
