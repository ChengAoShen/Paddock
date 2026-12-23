package session

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// An image deliverable written again (a new version, the same id) is read
// again: the conversation's picture follows the Deliverables page's.
func TestDeliverablePictureFollowsItsVersion(t *testing.T) {
	a, _ := newApp(t, "/board", false)
	p := &nui.Page{App: a}
	w := a.Workspace()
	var d *client.Deliverable
	for i := range w.Deliverables {
		if w.Deliverables[i].Kind == "image" {
			d = &w.Deliverables[i]
		}
	}
	if d == nil {
		t.Skip("the sample has no image deliverable")
	}
	ref := "dlv:" + d.ID
	first := inlineOf(p, ref)
	if again := inlineOf(p, ref); again != first {
		t.Fatal("the same version read twice")
	}
	d.Version++
	if next := inlineOf(p, ref); next == first {
		t.Fatal("a new version kept the old picture")
	}
}
