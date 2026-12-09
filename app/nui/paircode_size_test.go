// The website demo (js/wasm) has no pairing.
//go:build !js

package nui

import (
	"testing"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// The short code is a version 5 code (37 modules) at level Q whose mark
// covers at most 7% of it; the long one, plain, is far denser.
func TestPairCodeSize(t *testing.T) {
	dir := t.TempDir()
	h, err := pairing.LoadOrCreateHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	off, err := pairing.OpenRegistry(dir).CreateOffer(h, pairing.OfferOptions{Relay: relay.DefaultURL,
		Addrs: []string{"192.168.1.23:3537", "100.101.102.103:3537"}})
	if err != nil {
		t.Fatal(err)
	}
	q := pairModules(off.ShortURL(relay.DefaultURL))
	if q.n != 37 || q.mark == 0 || float64(q.mark*q.mark)/float64(q.n*q.n) > .04 {
		t.Fatalf("short code: %d modules, mark %d", q.n, q.mark)
	}
	long := pairModules(off.URL())
	if long.mark != 0 || long.n < 77 {
		t.Fatalf("long code: %d modules, mark %d", long.n, long.mark)
	}
	t.Logf("short %d chars: %d modules; long %d chars: %d modules", len(off.ShortURL(relay.DefaultURL)), q.n, len(off.URL()), long.n)
}
