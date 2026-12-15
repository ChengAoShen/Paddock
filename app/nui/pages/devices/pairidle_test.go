package devices

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// ttlBackend makes pairing codes that last ttl.
type ttlBackend struct {
	pairBackend
	ttl time.Duration
}

func (b *ttlBackend) CreatePairingOffer(perm string) (*nui.PairingOffer, error) {
	b.offers = append(b.offers, perm)
	return &nui.PairingOffer{URL: "paddock://pair?o=EXAMPLE", Expires: time.Now().Add(b.ttl), Perm: perm, Relay: "wss://relay.example"}, nil
}

func ttlApp(t *testing.T, start string, ttl time.Duration) (*nui.App, *ttlBackend, *ui.Tester, *int) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	src := joinedSample{hubSample{Mock: sample.New(false)}}
	b := &ttlBackend{pairBackend: pairBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})}, ttl: ttl}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	builds := new(int)
	tt := ui.NewTester(func(c *ui.Context) { *builds++; a.View(c) }, 1440, 1400)
	tt.Frame()
	tt.Frame()
	return a, b, tt, builds
}

// No pairing code is asked of the Hub until the pairing view shows.
func TestPairNoCodeOffScreen(t *testing.T) {
	_, b, tt, _ := ttlApp(t, "/board", 10*time.Minute)
	tt.Advance(time.Minute)
	if len(b.offers) != 0 {
		t.Fatalf("codes asked for with the pairing view not shown: %v", b.offers)
	}
}

// The code's countdown moves as a drawing: the page does not build each
// second while the code shows.
func TestPairCountdownRepaintsOnly(t *testing.T) {
	_, b, tt, builds := ttlApp(t, nui.PhonesPath, 10*time.Minute)
	waitFor(t, tt, "Scan to pair with Studio Mac")
	if len(b.offers) != 1 {
		t.Fatalf("offers %v", b.offers)
	}
	tt.Frame()
	n := *builds
	tt.Advance(5 * time.Second)
	if got := *builds - n; got > 0 {
		t.Fatalf("%d builds in 5 s with the code showing", got)
	}
	if len(b.offers) != 1 {
		t.Fatalf("offers %v", b.offers)
	}
}

// A code that runs out on screen shows Refresh and is not renewed by
// itself; one that ran out while the person was on another page is
// renewed as they come back.
func TestPairExpiredNotRenewedOnScreen(t *testing.T) {
	a, b, tt, _ := ttlApp(t, nui.PhonesPath, 50*time.Millisecond)
	waitFor(t, tt, "Scan to pair with Studio Mac")
	time.Sleep(80 * time.Millisecond)
	for range 5 {
		tt.Frame()
	}
	if !tt.HasText("Refresh") {
		t.Fatalf("no Refresh on a code that ran out: %q", tt.Texts())
	}
	if len(b.offers) != 1 {
		t.Fatalf("a code that ran out on screen was renewed: %v", b.offers)
	}
	a.Go("/board")
	for range 3 {
		tt.Frame()
	}
	a.Go(nui.PhonesPath)
	for range 3 {
		tt.Frame()
	}
	if len(b.offers) != 2 {
		t.Fatalf("coming back to a code that ran out: offers %v", b.offers)
	}
}
