package home

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// With no Secretary Bot, what is typed on the overview starts a
// conversation at once (the default project and program, it as the
// first message) and opens it: no page to fill in first.
func TestOverviewSendStartsConversation(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := client.NewMock(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 1300)
	for range 3 {
		tt.Frame()
	}
	if w := a.Workspace(); w.Secretary != nil && w.Secretary.Enabled {
		t.Fatal("the sample has the Bot on")
	}
	before := len(a.Workspace().Tasks)
	homeState(a).comp.Text = "fix the login bug"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		tt.Frame()
	}
	p := a.Router.Path()
	if !strings.HasPrefix(p, "/session/") || p == "/session/" {
		t.Fatalf("went to %q, want the new conversation", p)
	}
	w := a.Workspace()
	if len(w.Tasks) != before+1 {
		t.Fatalf("tasks %d → %d", before, len(w.Tasks))
	}
	id := strings.TrimPrefix(p, "/session/")
	var task *client.Task
	for i := range w.Tasks {
		if w.Tasks[i].Lead == id {
			task = &w.Tasks[i]
		}
	}
	if task == nil || task.Title != "fix the login bug" {
		t.Fatalf("no task led by %q with the message: %+v", id, task)
	}
	if homeState(a).comp.Text != "" {
		t.Fatalf("the line kept %q", homeState(a).comp.Text)
	}
}
