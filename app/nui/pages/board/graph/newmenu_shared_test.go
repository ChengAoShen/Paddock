package graph

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// noLeadHub answers a new conversation with a task and no lead.
type noLeadHub struct{ *sample.Mock }

func (noLeadHub) CreateTask(context.Context, client.NewTask) (*client.Task, error) {
	return &client.Task{ID: "t-x"}, nil
}

// The Graph's "＋ New" is the shared menu: New task has its More
// options, and a start the Hub answers with no lead is an error in the
// form, not a silent close or a jump to "/session/".
func TestGraphNewMenuIsShared(t *testing.T) {
	a, _ := nuitest.App(t, noLeadHub{sample.New(false)}, "en", "/board")
	tt, g := open(t, a, 1440, 900)
	tt.Key(0, ui.KeyN)
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "New task")
	nuitest.Want(t, tt, "More options")
	nuitest.Click(t, tt, "Start")
	nuitest.Want(t, tt, "The Hub did not start the agent")
	if p := a.Router.Path(); p != "/board" || !g.newMenuOpen() {
		t.Fatalf("at %q, menu open %v", p, g.newMenuOpen())
	}
}
