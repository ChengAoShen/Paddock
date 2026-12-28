package nui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// A folded project says that something in it works; open, its rows say it.
func TestFoldedProjectShowsWork(t *testing.T) {
	SetLang("en")
	b := NewSourceBackend(sample.New(false), Platform{Sample: true, ShellVersion: "test"})
	a := New(b, Options{Start: "/settings", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	w := a.Workspace()
	marks := func() (works, idle int) {
		for _, r := range ui.Untrack(func() []treeRow { return a.treeRows(w) }) {
			if r.Kind != rowProject {
				continue
			}
			busy := slices.ContainsFunc(w.Agents, func(ag client.Agent) bool {
				return ProjectOf(w, ag) == r.ID && ui.Untrack(func() StateKind { return a.MarkOf(ag) }) == MarkWorking
			})
			switch {
			case r.Mark == MarkWorking && !busy:
				t.Errorf("%s works with nothing working in it", r.Name)
			case r.Mark == MarkWorking:
				works++
			case !r.Open && busy:
				t.Errorf("%s, folded, does not say it works", r.Name)
			default:
				idle++
			}
		}
		return
	}
	if n, _ := marks(); n != 0 {
		t.Errorf("%d open projects say it too", n)
	}
	for _, p := range w.Projects {
		a.nav.setFold("p:"+p.ID, false)
	}
	tt.Frame()
	if n, _ := marks(); n == 0 {
		t.Error("no folded project says that it works")
	}
}
