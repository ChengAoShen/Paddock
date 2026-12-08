package nui_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// hubMock is the mock as a Hub the phone is paired with.
type hubMock struct{ *client.Mock }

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
	client.Language, client.EnglishRoles = "en", true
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
	a, b := pairPhone(t, client.NewEmpty(), "/board")
	tt := phoneTester(a, "/board")
	for _, s := range []string{"Pair with your computer", "On the computer open Devices › Phones, then scan its code", "Scan code", "Paste a link instead"} {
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
	a, _ := pairPhone(t, hubMock{client.NewMock(false)}, "/board")
	tt := phoneTester(a, "/board")
	if tt.HasText("Pair with your computer") || tt.HasText("Scan code") {
		t.Fatalf("a paired board has the card: %q", tt.Texts())
	}
	a, _ = pairPhone(t, client.NewMock(false), "/board")
	tt = phoneTester(a, "/board")
	if !tt.HasText("Pair with your computer") {
		t.Fatalf("the sample board has no card: %q", tt.Texts())
	}
}

// Me leads with the Hub group: the card with no Hub, the Hub and the
// scan row with one.
func TestPhoneMeLeadsWithHub(t *testing.T) {
	a, b := pairPhone(t, client.NewEmpty(), "/me")
	tt := phoneTester(a, "/me")
	texts := tt.Texts()
	if len(texts) < 2 || !tt.HasText("Hub") || !tt.HasText("Pair with your computer") || !tt.HasText("Scan code") {
		t.Fatalf("unpaired Me: %q", texts)
	}
	if tt.HasText("Scan another Hub's code") {
		t.Fatalf("scan another with no Hub: %q", texts)
	}
	idx := func(s string) int {
		for i, x := range tt.Texts() {
			if x == s {
				return i
			}
		}
		return -1
	}
	if idx("Hub") < 0 || idx("Hub") > idx("Devices") || idx("Pair with your computer") > idx("Devices") {
		t.Fatalf("Hub group is not first: %q", tt.Texts())
	}

	a, b = pairPhone(t, hubMock{client.NewMock(false)}, "/me")
	tt = phoneTester(a, "/me")
	if !tt.HasText("Hub") || !tt.HasText("Studio Mac") || !tt.HasText("Connected") || !tt.HasText("Scan another Hub's code") {
		t.Fatalf("paired Me: %q", tt.Texts())
	}
	if tt.HasText("Pair with your computer") {
		t.Fatalf("card on a paired Me: %q", tt.Texts())
	}
	if idx("Hub") > idx("Devices") || idx("Scan another Hub's code") > idx("Devices") {
		t.Fatalf("Hub group is not first: %q", tt.Texts())
	}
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
}

// The sample chip leads to Me, whose first item is the pairing card.
func TestPhoneSampleChipLeadsToPairing(t *testing.T) {
	a, _ := pairPhone(t, client.NewMock(false), "/board")
	tt := phoneTester(a, "/board")
	if err := tt.Click("Sample workspace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Me") || !tt.HasText("Pair with your computer") || !tt.HasText("Scan code") {
		t.Fatalf("%q", tt.Texts())
	}
}
