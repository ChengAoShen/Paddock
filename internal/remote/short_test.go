package remote

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/secure"
)

// shortPair pairs a new device with code over only.
func shortPair(t *testing.T, code string, only relay.Route) (*pairing.HubRecord, error) {
	t.Helper()
	dir := t.TempDir()
	dev, _ := pairing.LoadOrCreateDevice(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Pair(ctx, PairOptions{Device: dev, Offer: code, Name: "Short", Platform: "ios", Store: pairing.OpenHubs(dir), Only: []relay.Route{only}})
}

// waitRendezvous waits for the Hub's Watch to open n rendezvous.
func waitRendezvous(t *testing.T, e *env, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for e.rl.Offers() < n {
		if time.Now().After(deadline) {
			t.Fatal("the Hub never opened the offer's rendezvous at the relay")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A short code pairs over the LAN (its address) and over the relay (the
// rendezvous the Hub opened), learning the Hub's keys from the Hub; the
// record then connects as any other. Used, it is refused.
func TestShortCodePairs(t *testing.T) {
	e := newEnv(t)
	for i, route := range []relay.Route{relay.RouteLAN, relay.RouteRelay} {
		off := e.offer(t, pairing.PermApprove)
		code := off.ShortURL(relay.DefaultURL)
		if !strings.Contains(code, "?r=") {
			t.Fatalf("the test relay is not named in %q", code)
		}
		// Every offer's rendezvous is opened before it is used: a LAN
		// pairing used to wait 0.8 s for the browse, which gave the Hub the
		// time; now it is used before the Hub opens it, and never does.
		waitRendezvous(t, e, i+1)
		rec, err := shortPair(t, code, route)
		if err != nil {
			t.Fatalf("%s: %v", route, err)
		}
		if rec.ID != e.hub.ID() || rec.Key != pairing.EncodeKey(e.hub.Noise.Public) || rec.Perm != pairing.PermApprove || rec.RelayToken == "" {
			t.Fatalf("%s: record %+v", route, rec)
		}
		if _, err := shortPair(t, code, route); err == nil {
			t.Fatalf("%s: a used short code paired again", route)
		}
	}
	if list, _ := e.reg.Devices(); len(list) != 2 {
		t.Fatalf("%d devices", len(list))
	}
}

// The long code of the same offer still pairs (phones before 0.0.8), and
// then the short one is used up too: they are one offer.
func TestLongCodeOfAShortOffer(t *testing.T) {
	e := newEnv(t)
	off := e.offer(t, pairing.PermView)
	if _, err := shortPair(t, off.URL(), relay.RouteRelay); err != nil {
		t.Fatal(err)
	}
	if _, err := shortPair(t, off.ShortURL(relay.DefaultURL), relay.RouteLAN); err == nil {
		t.Fatal("the short code paired after its long one")
	}
}

// An expired short code is refused, on the LAN by the Hub and at the
// relay by its rendezvous.
func TestShortCodeExpired(t *testing.T) {
	e := newEnv(t)
	off, err := e.reg.CreateOffer(e.hub, pairing.OfferOptions{TTL: 300 * time.Millisecond, Addrs: []string{e.lan.Addr().String()}, Relay: e.rl.URL()})
	if err != nil {
		t.Fatal(err)
	}
	waitRendezvous(t, e, 1)
	time.Sleep(400 * time.Millisecond)
	for _, route := range []relay.Route{relay.RouteLAN, relay.RouteRelay} {
		if _, err := shortPair(t, off.ShortURL(relay.DefaultURL), route); err == nil {
			t.Fatalf("%s: an expired short code paired", route)
		}
	}
	if list, _ := e.reg.Devices(); len(list) != 0 {
		t.Fatal("a device was registered")
	}
}

// Something else at the code's address (a LAN attacker, a wrong host) is
// refused before the phone sends anything secret: another Hub's keys fail
// the pin; the real Hub's keys, replayed by a host without its private
// key, fail the handshake. The real Hub's offer is untouched.
func TestShortCodeWrongHub(t *testing.T) {
	e := newEnv(t)
	off := e.offer(t, pairing.PermFull)
	impostor, _ := pairing.NewHub("impostor")
	for i, keys := range [][]byte{impostor.Keys(), e.hub.Keys()} {
		ln, err := relay.ListenLAN("127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		tried := make(chan error, 1)
		go func() {
			conn, _, err := ln.Accept()
			if err != nil {
				tried <- err
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err = secure.Server(ctx, conn, secure.ServerConfig{Static: secure.Key(impostor.Noise), Prologue: Prologue(e.hub.ID()), Keys: keys,
				Check: func(secure.Hello) ([]byte, []byte, error) { return make([]byte, 32), nil, nil }})
			tried <- err
		}()
		// The code's pin and seed, with the impostor's address.
		_, err = shortPair(t, shortWith(t, off, ln.Addr().String()), relay.RouteLAN)
		if want := []string{"not the Hub in the code", "rejected by peer"}[i]; err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("impostor %d: %v, want %q", i, err, want)
		}
		ln.Close()
		<-tried
	}
	// The real code still pairs with the real Hub.
	if _, err := shortPair(t, off.ShortURL(relay.DefaultURL), relay.RouteLAN); err != nil {
		t.Fatal(err)
	}
}

// shortWith is off's short code with another address in it.
func shortWith(t *testing.T, off *pairing.Offer, addr string) string {
	t.Helper()
	o := *off
	o.Addrs = []string{addr}
	return o.ShortURL(relay.DefaultURL)
}

// A relay from before short codes: the Hub's rendezvous is refused once
// (not retried), a short code cannot pair through it, and the long code
// of the same offer still does.
func TestShortCodeOldRelay(t *testing.T) {
	e := newEnv(t)
	e.rl.SetOld(true)
	off := e.offer(t, pairing.PermView)
	time.Sleep(300 * time.Millisecond) // a few Watch rounds
	if _, err := shortPair(t, off.ShortURL(relay.DefaultURL), relay.RouteRelay); err == nil {
		t.Fatal("a short code paired through an old relay")
	}
	if _, err := shortPair(t, off.URL(), relay.RouteRelay); err != nil {
		t.Fatal(err)
	}
}
