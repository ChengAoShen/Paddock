//go:build !js

package pagetest

import (
	"context"
	"errors"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// phonePaths are the phone's pages of the 0.0.27 redesign.
var phonePaths = []string{"/home", "/board", "/board?view=timeline", "/board?view=columns", "/board?view=needs", "/sessions", "/session/a-lead", "/session/a-backend", "/reports", "/me", "/agents", "/agents?program=claude", "/agents?program=claude&part=more", "/plan", "/devices"}

// broken is a Hub that never answers.
type broken struct{ *sample.Mock }

func (broken) Workspace(context.Context) (*client.Workspace, error) {
	return nil, errors.New("could not reach the hub")
}

func (broken) Session(context.Context, string) (*client.SessionDetail, error) {
	return nil, errors.New("could not reach the hub")
}

func phoneAt(t *testing.T, src client.Source, path string) (*nui.App, func() []string) {
	t.Helper()
	b := &phoneBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{OS: "ios", Phone: true, ShellVersion: "test"})}
	a := nui.New(b, nui.Options{Start: path, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := nuitest.Window(t, a.PhoneView(path), 402, 874) // it checks the view is sound as the test ends
	return a, func() []string { nuitest.Settle(tt); return tt.Texts() }
}

func says(texts []string, want ...string) bool {
	for _, x := range texts {
		for _, w := range want {
			if x == w {
				return true
			}
		}
	}
	return false
}

// While the Hub does not answer every page keeps what it had and says so;
// one that never answered, and a Hub with nothing in it, show no page
// blank.
func TestPhonePagesWithoutTheHub(t *testing.T) {
	nuitest.SetLang(t, "en")
	for _, path := range phonePaths {
		t.Run(path, func(t *testing.T) {
			src := newAwayHub()
			a, texts := phoneAt(t, src, path)
			before := len(texts())
			src.goDown(a)
			if after := texts(); len(after) < before/2 {
				t.Errorf("the Hub gone took the page: %d texts, then %q", before, after)
			}
			if !says(texts(), "Try again") {
				t.Errorf("nothing says the Hub is away: %q", texts())
			}
			_, texts = phoneAt(t, broken{sample.New(false)}, path)
			if got := texts(); len(got) == 0 {
				t.Error("a Hub that never answered: a blank page")
			}
			_, texts = phoneAt(t, &emptyOnlineSource{Mock: sample.New(false)}, path)
			if got := texts(); len(got) == 0 {
				t.Error("an empty Hub: a blank page")
			}
		})
	}
}
