//go:build !js

package pagetest

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// hubMock is the mock as a Hub the phone is paired with.
type hubMock struct{ *sample.Mock }

func (h hubMock) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Source = "hub"
		cp.Hub.Name = "Studio Mac"
		cp.Hub.Online = true
		w = &cp
	}
	return w, err
}

// scanBackend counts the scans a phone starts.
type scanBackend struct {
	*nui.SourceBackend
	scans  atomic.Int32
	joined string
}

func (b *scanBackend) ScanPairingCode() error { b.scans.Add(1); return nil }
func (b *scanBackend) PairWith(o string) (string, error) {
	b.joined = o
	return "Studio Mac", nil
}

func pairPhone(t *testing.T, src client.Source, start string) (*nui.App, *scanBackend) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := &scanBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{OS: "ios", Phone: true, ShellVersion: "test"})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

// A phone with no Hub leads its Board with the card, and its button
// starts the scanner.
func TestPhoneBoardUnpairedShowsPairCard(t *testing.T) {
	a, b := pairPhone(t, sample.NewEmpty(), "/board")
	tt := phoneTester(a, "/board")
	for _, s := range []string{"Pair with your Hub", "On the Hub's machine open Devices › Phones, then scan the code", "Scan code", "Paste a link instead"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Scan code"); err != nil {
		t.Fatal(err)
	}
	// The scan starts off the frame's goroutine: give it time on a busy
	// machine, not a count of frames.
	for end := time.Now().Add(5 * time.Second); b.scans.Load() == 0 && time.Now().Before(end); {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if b.scans.Load() != 1 {
		t.Fatalf("scans %d", b.scans.Load())
	}
	// The link is the other way.
	if err := tt.Click("Paste a link instead"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("paddock://pair?o=…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("paddock://pair?o=abc")
	tt.Frame()
	if err := tt.Click("Pair"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if b.joined != "paddock://pair?o=abc" {
		t.Fatalf("joined %q", b.joined)
	}
}

// The sample shows the card too; a paired phone's Board has none.
func TestPhoneBoardPairedHasNoCard(t *testing.T) {
	a, _ := pairPhone(t, hubMock{sample.New(false)}, "/board")
	tt := phoneTester(a, "/board")
	if tt.HasText("Pair with your Hub") || tt.HasText("Scan code") {
		t.Fatalf("a paired board has the card: %q", tt.Texts())
	}
	a, _ = pairPhone(t, sample.New(false), "/board")
	tt = phoneTester(a, "/board")
	if !tt.HasText("Pair with your Hub") {
		t.Fatalf("the sample board has no card: %q", tt.Texts())
	}
}

// Me leads with the card with no Hub; with one, the Hub is on the devices'
// row, and pairing with another is that page's.
func TestPhoneMePairs(t *testing.T) {
	a, _ := pairPhone(t, sample.NewEmpty(), "/me")
	tt := phoneTester(a, "/me")
	card, ok := tt.Find("Pair with your Hub")
	row, ok2 := tt.Find("Devices")
	if !ok || !ok2 || card.Y > row.Y || !tt.HasText("Scan code") {
		t.Fatalf("unpaired Me does not lead with the card: %q", tt.Texts())
	}

	a, b := pairPhone(t, hubMock{sample.New(false)}, "/me")
	withHubs := &hubsBackend{scanBackend: b}
	a = nui.New(withHubs, nui.Options{Start: "/me", Sync: true})
	t.Cleanup(a.Close)
	tt = phoneTester(a, "/me")
	if !tt.HasText("Studio Mac connected") || tt.HasText("Pair with your Hub") {
		t.Fatalf("paired Me: %q", tt.Texts())
	}
	if err := tt.Click("Devices"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if err := tt.Click("Scan another Hub's code"); err != nil {
		t.Fatal(err)
	}
	// The scan starts off the frame's goroutine: give it time on a busy
	// machine, not a count of frames.
	for end := time.Now().Add(5 * time.Second); b.scans.Load() == 0 && time.Now().Before(end); {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if b.scans.Load() != 1 {
		t.Fatalf("scans %d", b.scans.Load())
	}
	if !tt.HasText("Paste a link instead") {
		t.Errorf("no way to paste a link: %q", tt.Texts())
	}
}

// hubsBackend is a phone's that knows the Hub it paired with.
type hubsBackend struct{ *scanBackend }

func (hubsBackend) Hubs() ([]nui.HubSummary, error) {
	return []nui.HubSummary{{ID: "h1", Name: "Studio Mac", Perm: "full", Current: true}}, nil
}
func (hubsBackend) UseHub(string) error    { return nil }
func (hubsBackend) ForgetHub(string) error { return nil }

// The sample chip leads to Me, whose first item is the pairing card.
func TestPhoneSampleChipLeadsToPairing(t *testing.T) {
	a, _ := pairPhone(t, sample.New(false), "/sessions")
	tt := phoneTester(a, "/sessions")
	if err := tt.Click("Sample workspace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Me") || !tt.HasText("Pair with your Hub") || !tt.HasText("Scan code") {
		t.Fatalf("%q", tt.Texts())
	}
}
