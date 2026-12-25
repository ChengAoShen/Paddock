package nui_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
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

// relayBackend is a desktop with the relay setting.
type relayBackend struct {
	*nui.SourceBackend
	on bool
}

func (b *relayBackend) RelayEnabled() bool            { return b.on }
func (b *relayBackend) SetRelayEnabled(on bool) error { b.on = on; return nil }
