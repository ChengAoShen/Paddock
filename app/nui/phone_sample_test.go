package nui_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// phoneBackend is a phone's backend over one source: it notes the source
// chosen and pairs with nothing.
type phoneBackend struct {
	*nui.SourceBackend
	chose string
}

func (b *phoneBackend) SetSource(kind string) error     { b.chose = kind; return nil }
func (b *phoneBackend) ScanPairingCode() error          { return nil }
func (b *phoneBackend) PairWith(string) (string, error) { return "", nil }

func newPhone(t *testing.T, src client.Source, sample bool, start string) (*nui.App, *phoneBackend) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := &phoneBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{OS: "ios", Phone: true, Sample: sample, ShellVersion: "test"})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

// phoneTester draws at 2x only for NUI_SHOTS: the rasterizer's work is
// most of these tests' time.
func phoneTester(a *nui.App, path string) *ui.Tester {
	tt := ui.NewTesterWith(a.PhoneView(path), 402, 874, ui.TesterOptions{})
	if os.Getenv("NUI_SHOTS") != "" {
		tt.SetScale(2)
	}
	for range 3 {
		tt.Frame()
	}
	return tt
}

// A phone with no Hub (Platform.Sample) offers the sample in onboarding
// and on the Me tab; a paired one (no Sample) does not.
func TestPhoneUnpairedOffersSample(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	for _, offered := range []bool{true, false} {
		a, b := newPhone(t, sample.NewEmpty(), offered, "/onboarding")
		tt := phoneTester(a, "/onboarding")
		if err := tt.Click("Continue"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if got := tt.HasText("Look around first"); got != offered {
			t.Fatalf("sample %v: onboarding offers it: %v (%q)", offered, got, tt.Texts())
		}
		if !tt.HasText("Pair with a Hub") {
			t.Fatalf("no pairing in onboarding: %q", tt.Texts())
		}
		if offered && dir != "" {
			shot(t, tt, filepath.Join(dir, "phone-onboarding-sample.png"))
		}

		me := phoneTester(a, "/me")
		if got := me.HasText("Try the sample"); got != offered {
			t.Fatalf("sample %v: Me offers it: %v (%q)", offered, got, me.Texts())
		}
		if offered {
			if dir != "" {
				shot(t, me, filepath.Join(dir, "phone-me-sample-offer.png"))
			}
			me.SetSize(402, 1200) // the Me page scrolls; the offer is below its rows
			me.Frame()
			if err := me.Click("Try the sample"); err != nil {
				t.Fatal(err)
			}
			if b.chose != "mock" {
				t.Fatalf("chose %q", b.chose)
			}
		}
	}
}

// In the sample a phone says so on every tab, and the Me tab leads out.
func TestPhoneSampleSaysSo(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	a, b := newPhone(t, sample.New(false), true, "/board")
	// The Board keeps it in its filter sheet (SPEC §3); the other tabs
	// say it in a chip.
	board := phoneTester(a, "/sessions")
	if !board.HasText("Sample workspace") {
		t.Fatalf("no sample pill on Conversations: %q", board.Texts())
	}
	me := phoneTester(a, "/me")
	if !me.HasText("Leave the sample") {
		t.Fatalf("no way out of the sample: %q", me.Texts())
	}
	if dir != "" {
		shot(t, board, filepath.Join(dir, "phone-board-sample.png"))
		shot(t, me, filepath.Join(dir, "phone-me-in-sample.png"))
	}
	if err := me.Click("Leave the sample"); err != nil {
		t.Fatal(err)
	}
	if b.chose != "hub" {
		t.Fatalf("chose %q", b.chose)
	}
}

// relayBackend is a desktop with the relay setting.
type relayBackend struct {
	*nui.SourceBackend
	on bool
}

func (b *relayBackend) RelayEnabled() bool            { return b.on }
func (b *relayBackend) SetRelayEnabled(on bool) error { b.on = on; return nil }

// Devices › Phones shows the relay, on by default.
func TestDevicesRelay(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := &relayBackend{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"}), on: true}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/devices?area=phones", Sync: true})
	t.Cleanup(a.Close)
	for _, lang := range []string{"en", "zh"} {
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
		tt := ui.NewTesterWith(a.View, 1440, 1800, ui.TesterOptions{})
		if os.Getenv("NUI_SHOTS") != "" {
			tt.SetScale(2)
		}
		for range 4 {
			tt.Frame()
		}
		want := nui.T("Use the relay when the phone is not on the same network")
		if !tt.HasText(want) {
			t.Fatalf("no %q: %q", want, tt.Texts())
		}
		if dir := os.Getenv("NUI_SHOTS"); dir != "" {
			shot(t, tt, filepath.Join(dir, "devices-relay-"+lang+".png"))
		}
	}
}
