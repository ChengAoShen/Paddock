package graph

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// noLeadHub answers a new conversation with a task and no lead.
type noLeadHub struct{ *sample.Mock }

func (noLeadHub) CreateTask(context.Context, client.NewTask) (*client.Task, error) {
	return &client.Task{ID: "t-x"}, nil
}

// The Graph's "＋ New" is the shared menu: New conversation has its More
// options, and a start the Hub answers with no lead is an error in the
// form, not a silent close or a jump to "/session/".
func TestGraphNewMenuIsShared(t *testing.T) {
	client.SetLanguage("en", true)
	nui.SetLang("en")
	m := noLeadHub{sample.New(false)}
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)
	pageStateOf(a).prefsNow = defaultPrefs()
	pageStateOf(a).prefsVer++
	tt := ui.NewTester(a.View, 1440, 900)
	var s0 *state
	pageStateOf(a).grab = func(s *state) { s0 = s }
	t.Cleanup(func() { pageStateOf(a).grab = nil })
	frames(tt, 4, 16*time.Millisecond)

	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if s0 == nil || !s0.nm.m.IsOpen() {
		t.Fatal("N opened no menu")
	}
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	if !tt.HasText("More options") {
		t.Fatalf("not the shared menu: %q", tt.Texts())
	}
	if err := tt.Click("Start"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 6, 16*time.Millisecond)
	if !tt.HasText("The Hub did not start the agent") || !s0.nm.m.IsOpen() {
		t.Fatalf("no error shown (open %v): %q", s0.nm.m.IsOpen(), tt.Texts())
	}
	if p := a.Router.Path(); p != "/board" {
		t.Fatalf("went to %q", p)
	}
}
