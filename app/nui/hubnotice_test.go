package nui_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// awayHub is the sample as a paired Hub that stops answering while down
// is set; Retry counts the Try again presses.
type awayHub struct {
	*sample.Mock
	down atomic.Bool
	// poolDown: the Hub answers, its pool (gateway) does not.
	poolDown atomic.Bool
	retried  atomic.Int32
	ch       chan client.Change
}

func newAwayHub() *awayHub {
	return &awayHub{Mock: sample.New(false), ch: make(chan client.Change, 8)}
}

func (h *awayHub) Changes(ctx context.Context) <-chan client.Change { return h.ch }

// goDown stops the Hub answering, and the app reads the workspace again
// as the watcher's change makes it do: here, on the test's goroutine (the
// change itself reaches the app from the backend's goroutine, which the
// frames do not wait for: the notice was there after 3 frames, or not).
func (h *awayHub) goDown(a *nui.App) {
	h.down.Store(true)
	a.Refresh()
}

func (h *awayHub) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Source, cp.Hub.Name = "hub", "Studio Mac"
	cp.Hub.Online = !h.down.Load()
	if h.poolDown.Load() {
		cp.Hub.Gateway = false
	}
	return &cp, err
}

func (h *awayHub) Retry() { h.retried.Add(1) }

func (h *awayHub) StreamFile(context.Context, string, string) (*http.Response, error) {
	return nil, errors.New("away")
}

func (h *awayHub) Diagnose(context.Context, string) (string, error) { return "", nil }

func frames(tt *ui.Tester, n int) {
	for range n {
		tt.Frame()
	}
}

func awayApp(t *testing.T, src *awayHub, start, lang string) *nui.App {
	t.Helper()
	nui.SetLang(lang)
	t.Cleanup(func() { nui.SetLang("en") })
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(src, nui.Platform{ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	return a
}

// A Hub that stops answering: every page says so in one line with when
// it last answered and Try again, which asks the source to read it now;
// once it answers the line goes.
func TestHubUnreachableNotice(t *testing.T) {
	src := newAwayHub()
	a := awayApp(t, src, "/sessions", "en")
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	if tt.HasText("Cannot reach Studio Mac") {
		t.Fatal("the notice while the Hub answers")
	}
	src.goDown(a)
	frames(tt, 3)
	if !tt.HasText("Cannot reach Studio Mac") || !a.HubUnreachable() {
		t.Fatalf("no notice: %q", tt.Texts())
	}
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if src.retried.Load() != 1 {
		t.Fatalf("Try again retried %d times", src.retried.Load())
	}
	for _, path := range []string{"/quotas", "/settings"} {
		a.Go(path)
		frames(tt, 3)
		if !tt.HasText("Cannot reach Studio Mac") {
			t.Fatalf("%s: no notice", path)
		}
	}
	src.down.Store(false)
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if tt.HasText("Cannot reach Studio Mac") {
		t.Fatal("the notice after the Hub is back")
	}
}

// Pictures of the notice: NUI_SHOTS=<dir> go test ./nui -run
// TestHubUnreachableShots.
func TestHubUnreachableShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, v := range []struct {
		name string
		w, h int
	}{{"wide", 1440, 900}, {"narrow", 520, 900}} {
		src := newAwayHub()
		a := awayApp(t, src, "/sessions", "zh")
		tt := ui.NewTester(a.View, v.w, v.h)
		tt.SetScale(2)
		frames(tt, 3)
		src.goDown(a)
		frames(tt, 4)
		shot(t, tt, filepath.Join(dir, "hub-unreachable-zh-"+v.name+".png"))
	}
	src := newAwayHub()
	a := awayApp(t, src, "/sessions", "zh")
	tt := ui.NewTester(a.PhoneView("/sessions"), 402, 874)
	tt.SetScale(2)
	frames(tt, 3)
	src.goDown(a)
	frames(tt, 4)
	shot(t, tt, filepath.Join(dir, "hub-unreachable-zh-phone.png"))
}
