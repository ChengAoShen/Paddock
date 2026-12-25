//go:build !js

package pagetest

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

type quotaNudgeSample struct {
	*sample.Mock
	accounts []client.Account
}

func (s quotaNudgeSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err == nil {
		w.Accounts = s.accounts
	}
	return w, err
}

func TestHomeQuotaNudge(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	reset := time.Now().Add(time.Hour)
	window := client.QuotaWindow{Kind: "5h", UsedPercent: 25, ResetAt: reset}
	src := quotaNudgeSample{sample.New(false), []client.Account{
		{ID: "verified", Label: "Verified account", IdleExpiring: true, Windows: []client.QuotaWindow{window}},
		{ID: "unflagged", Label: "Unflagged account", Windows: []client.QuotaWindow{window}},
		{ID: "unknown", Label: "Unknown reset", IdleExpiring: true},
	}}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	line := "Verified account has 75% left (" + nui.ResetText(reset) + ")"
	if !tt.HasText(line) || tt.HasText("Unflagged account has") || tt.HasText("Unknown reset has") {
		t.Fatalf("unexpected quota banner: %q", tt.Texts())
	}

	for _, action := range []struct{ label, path string }{
		{"Open the plan", "/plan"}, // the overview still links /schedule, which leads here
		{"New task", "/home"},      // the ＋ New panel, over the overview
	} {
		if err := tt.Click(action.label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := a.Router.Path(); got != action.path {
			t.Fatalf("%s opened %q", action.label, got)
		}
		if action.label == "New task" {
			tt.Frame()
			if !tt.HasText("What to do") {
				t.Fatalf("New task did not open the menu: %q", tt.Texts())
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
		}
		a.Router.Push("/home")
		tt.Frame()
	}
	if err := tt.Click("Dismiss quota reminder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.Router.Push("/plan")
	tt.Frame()
	a.Router.Push("/home")
	tt.Frame()
	if tt.HasText(line) || !tt.HasText("Secretary Bot") {
		t.Fatalf("unexpected home after dismissal: %q", tt.Texts())
	}
	a.ResetPageStates()
	a.Router.Push("/plan")
	tt.Frame()
	a.Router.Push("/home")
	tt.Frame()
	if !tt.HasText(line) {
		t.Fatal("quota reminder did not return after resetting session state")
	}
}
