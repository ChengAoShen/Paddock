package nui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// An old /new link is built on more frames than one before the main
// thread runs what it asked: it leaves the link once, back to the page it
// came from, not past it.
func TestLegacyNewLinkLeavesOnce(t *testing.T) {
	SetLang("en")
	b := NewSourceBackend(client.NewMock(false), Platform{Sample: true, ShellVersion: "test"})
	a := New(b, Options{Start: "/home"})
	t.Cleanup(func() { a.Close(); b.Close() })
	var queued []func()
	a.Attach(func(fn func()) { queued = append(queued, fn) })
	tt := ui.NewTester(a.View, 1200, 900)
	a.Router.Push("/settings")
	tt.Frame()
	a.Router.Push("/new?prompt=hi")
	tt.Frame()
	tt.Frame()
	for len(queued) > 0 {
		fn := queued[0]
		queued = queued[1:]
		fn()
	}
	if p := a.Router.Path(); p != "/settings" {
		t.Fatalf("left to %q, want the page the link came from", p)
	}
	at, ok := a.TakeNewAsk()
	if !ok || at.Prompt != "hi" {
		t.Fatalf("menu asked %v %+v", ok, at)
	}
}
