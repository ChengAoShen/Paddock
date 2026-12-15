package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// joinBackend pairs with the link pasted in onboarding.
type joinBackend struct {
	*nui.SourceBackend
	joined string
}

func (b *joinBackend) ScanPairingCode() error { return nil }
func (b *joinBackend) PairWith(offer string) (string, error) {
	b.joined = offer
	return "Studio Mac", nil
}

func onboardingApp(t *testing.T) (*nui.App, *joinBackend, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := &joinBackend{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/onboarding", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	return a, b, tt
}

// A computer is used on its own by default; joining a network and the
// sample are the other ways.
func TestOnboardingDefaultsToThisComputer(t *testing.T) {
	a, _, tt := onboardingApp(t)
	for _, s := range []string{"Use this machine", "Join a network", "Look around a sample workspace first"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("On another computer (a Hub)") || tt.HasText("paddock://pair?o=…") {
		t.Fatalf("old wording, or the link field before Join a network: %q", tt.Texts())
	}
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// This machine: one more step, the first task; Skip leaves it.
	if !tt.HasText("Start your first task") {
		t.Fatalf("no first-task step: %q", tt.Texts())
	}
	if err := tt.Click("Skip"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.Settings().Onboarded || a.Router.Path() != "/sessions" {
		t.Fatalf("onboarded %v, path %q", a.Settings().Onboarded, a.Router.Path())
	}
}

// Join a network pairs with the pasted link.
func TestOnboardingJoinsANetwork(t *testing.T) {
	a, b, tt := onboardingApp(t)
	if err := tt.Click("Join a network"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Paste the pairing link from the other machine first.") || b.joined != "" {
		t.Fatalf("started without a link: %q", tt.Texts())
	}
	if err := tt.Click("paddock://pair?o=…"); err != nil {
		t.Fatalf("no link field: %v %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Type("paddock://pair?o=abc")
	tt.Frame()
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if b.joined != "paddock://pair?o=abc" || !a.Settings().Onboarded {
		t.Fatalf("joined %q, onboarded %v", b.joined, a.Settings().Onboarded)
	}
}
