package nui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// A folded project says the most urgent state of the agents in it, as a
// folded agent does; open, its rows say theirs.
func TestFoldedProjectShowsState(t *testing.T) {
	SetLang("en")
	b := NewSourceBackend(sample.New(false), Platform{Sample: true, ShellVersion: "test"})
	a := New(b, Options{Start: "/settings", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	w := a.Workspace()
	id := ""
	for _, p := range w.Projects {
		if slices.ContainsFunc(w.Agents, func(ag client.Agent) bool { return ProjectOf(w, ag) == p.ID }) {
			id = p.ID
			break
		}
	}
	mark := func() StateKind {
		for _, r := range ui.Untrack(func() []treeRow { return a.treeRows(w) }) {
			if r.Kind == rowProject && r.ID == id {
				return r.Mark
			}
		}
		t.Fatal("no row for the project")
		return 0
	}
	// Its agents all in one status, but the first.
	set := func(first, rest client.Status) {
		c := *w // the tree is kept for a workspace
		c.Agents = slices.Clone(w.Agents)
		w = &c
		n := 0
		for i := range w.Agents {
			if ag := &w.Agents[i]; ProjectOf(w, *ag) == id {
				ag.Background, ag.Waiting, ag.State, ag.Asleep, ag.Status = false, 0, "", false, rest
				if n == 0 {
					ag.Status = first
				}
				n++
			}
		}
	}
	if m := mark(); m != MarkNone {
		t.Errorf("open, it says %v too", m)
	}
	a.nav.setFold("p:"+id, false)
	want := func(why string) {
		t.Helper()
		var m StateKind
		for _, ag := range w.Agents {
			if ProjectOf(w, ag) == id {
				m = max(m, ui.Untrack(func() StateKind { return a.MarkOf(ag) }))
			}
		}
		if got := mark(); got != m || m == MarkNone {
			t.Errorf("%s: %v, want %v", why, got, m)
		}
	}
	want("the sample's")
	for _, st := range []client.Status{client.StatusError, client.StatusRunning, client.StatusStopped} {
		set(st, client.StatusStopped)
		want(string(st))
	}
	set(client.StatusError, client.StatusRunning)
	if m := mark(); m != MarkError {
		t.Errorf("an error beside work: %v", m)
	}
	set(client.StatusRunning, client.StatusRunning) // one of them has something unread
	if m := mark(); m != MarkUnread {
		t.Errorf("unread beside work: %v", m)
	}
}
