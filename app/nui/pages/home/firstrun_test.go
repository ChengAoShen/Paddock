package home

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// bare is the sample with no project and no conversation: a first run.
type bare struct{ *sample.Mock }

func (b bare) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := b.Mock.Workspace(ctx)
	if w != nil {
		w.Projects, w.Tasks, w.Agents, w.Approvals, w.Messages = nil, nil, nil, nil, nil
	}
	return w, err
}

// With an account and no conversation the Overview offers the first task
// (B16), on a computer and a phone: its button opens the New menu. Once
// there is a task the card is gone.
func TestHomeStartsTheFirstTask(t *testing.T) {
	for _, phone := range []bool{false, true} {
		a, _ := nuitest.App(t, bare{sample.New(false)}, "en", "/home")
		view, w, h := a.View, float32(1440), float32(1000)
		if phone {
			view, w, h = a.PhoneView("/home"), 402, 874
		}
		tt := nuitest.Window(t, view, w, h)
		nuitest.Want(t, tt, "Start your first task")
		nuitest.Gone(t, tt, "Add an account first")
		before := len(tt.Texts())
		nuitest.Click(t, tt, "New task")
		if len(tt.Texts()) <= before {
			t.Errorf("phone=%v: New task opened nothing: %q", phone, tt.Texts())
		}
	}
	a, _ := nuitest.App(t, sample.New(false), "en", "/home")
	nuitest.Gone(t, nuitest.Window(t, a.View, 1440, 1000), "Start your first task")
}

// noPool is bare with no account in the pool either.
type noPool struct{ bare }

func (b noPool) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := b.bare.Workspace(ctx)
	if w != nil {
		w.Accounts, w.OwnLogins = nil, nil
	}
	return w, err
}

// With no account in the pool the Overview asks for one first, and its
// button opens Quotas' add sheet.
func TestHomeStartCardAsksForAnAccount(t *testing.T) {
	a, _ := nuitest.App(t, noPool{bare{sample.New(false)}}, "en", "/home")
	tt := nuitest.Window(t, a.View, 1440, 1000)
	nuitest.Want(t, tt, "Add an account first")
	nuitest.Gone(t, tt, "Start your first task")
	for _, x := range tt.AccessAll() { // the card's, not the Secretary's nor the sidebar's
		if x.Name == "Add an account" && x.Role == ui.RoleButton && x.Bounds.X > nui.NavW {
			tt.ClickAt(mid(x.Bounds))
			break
		}
	}
	if got := a.Router.Path(); got != "/quotas" || a.Router.Query("add") == "" {
		t.Errorf("Add an account went to %q", got)
	}
}
