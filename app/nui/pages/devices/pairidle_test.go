package devices

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// ttlBackend makes pairing codes that last ttl.
type ttlBackend struct {
	pairBackend
	ttl time.Duration
	tt  *ui.Tester // whose clock the codes run by
}

func (b *ttlBackend) CreatePairingOffer(perm string) (*nui.PairingOffer, error) {
	b.offers = append(b.offers, perm)
	return &nui.PairingOffer{URL: "paddock://pair?o=EXAMPLE", Expires: b.tt.Now().Add(b.ttl), Perm: perm, Relay: "wss://relay.example"}, nil
}

func ttlApp(t *testing.T, start string, ttl time.Duration) (*nui.App, *ttlBackend, *ui.Tester) {
	t.Helper()
	src := joinedSample{hubSample{Mock: sample.New(false)}}
	b := &ttlBackend{pairBackend: pairBackend{SourceBackend: nui.NewSourceBackend(src, plain)}, ttl: ttl, tt: ui.NewTester(func() {}, 1, 1)}
	a, tt := appOn(t, b, start)
	b.tt = tt
	return a, b, tt
}

// No pairing code is asked of the Hub until the pairing view shows.
func TestPairNoCodeOffScreen(t *testing.T) {
	_, b, tt := ttlApp(t, "/settings", 10*time.Minute)
	tt.Advance(time.Minute)
	if len(b.offers) != 0 {
		t.Fatalf("codes asked for with the pairing view not shown: %v", b.offers)
	}
}

// The code's countdown moves as a drawing: the page makes nothing each
// second while the code shows.
func TestPairCountdownRepaintsOnly(t *testing.T) {
	_, b, tt := ttlApp(t, nui.PhonesPath, 10*time.Minute)
	waitFor(t, tt, "Scan to pair with Studio Mac")
	if len(b.offers) != 1 {
		t.Fatalf("offers %v", b.offers)
	}
	nuitest.Settle(tt)
	n := tt.Stats().Made
	tt.Advance(5 * time.Second)
	if got := tt.Stats().Made - n; got > 0 {
		t.Fatalf("%d elements made in 5 s with the code showing", got)
	}
	if len(b.offers) != 1 {
		t.Fatalf("offers %v", b.offers)
	}
}

// A code that runs out on screen shows Refresh and is not renewed by
// itself; one that ran out while the person was on another page is
// renewed as they come back.
func TestPairExpiredNotRenewedOnScreen(t *testing.T) {
	a, b, tt := ttlApp(t, nui.PhonesPath, 50*time.Millisecond)
	waitFor(t, tt, "Scan to pair with Studio Mac")
	time.Sleep(80 * time.Millisecond)
	nuitest.Settle(tt)
	if !tt.HasText("Refresh") {
		t.Fatalf("no Refresh on a code that ran out: %q", tt.Texts())
	}
	if len(b.offers) != 1 {
		t.Fatalf("a code that ran out on screen was renewed: %v", b.offers)
	}
	a.Go("/settings")
	nuitest.Settle(tt)
	a.Go(nui.PhonesPath)
	nuitest.Settle(tt)
	if len(b.offers) != 2 {
		t.Fatalf("coming back to a code that ran out: offers %v", b.offers)
	}
}
