package session

import (
	"context"
	"strings"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// newerPicture is the sample whose image deliverables were written again
// (a new version, the same id) once newer.
type newerPicture struct {
	*sample.Mock
	newer *bool
}

func (n newerPicture) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := n.Mock.Workspace(ctx)
	if err == nil && *n.newer {
		for i := range w.Deliverables {
			w.Deliverables[i].Version++
		}
	}
	return w, err
}

// An image deliverable written again is read again: the conversation's
// picture follows the Deliverables page's.
func TestDeliverablePictureFollowsItsVersion(t *testing.T) {
	newer := false
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { return newerPicture{m, &newer} }, "/session/a-lead", false)
	tt := win(t, a, 1440, 5000)
	keys := func() (out []string) {
		for k, x := range picturesOf(a).m {
			if strings.HasPrefix(k, "dlv:") && x.shown > 0 {
				out = append(out, k)
			}
		}
		return out
	}
	was := keys()
	if len(was) == 0 {
		t.Fatal("no picture of a deliverable shows")
	}
	newer = true
	a.Refresh()
	nuitest.Settle(tt)
	now := keys()
	if len(now) != len(was) || now[0] == was[0] {
		t.Fatalf("a new version kept the old picture: %q, was %q", now, was)
	}
}
