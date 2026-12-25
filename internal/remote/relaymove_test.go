package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/relay/relaytest"
)

// moveRelay puts the Hub on a new relay, as a Hub restarted with another
// relay does: its link there served, devices told (SetRelay). Its link to
// the relay it left stays served (ServeOldRelay's part, here the env's
// ServeRelay) until that relay goes down.
func (e *env) moveRelay(t *testing.T) *relaytest.Server {
	t.Helper()
	rl := relaytest.New()
	t.Cleanup(rl.Close)
	link, err := relay.NewHubLink(relay.HubOptions{Relay: rl.URL(), HubID: e.hub.ID(),
		Token: func() string { return e.hub.IssueToken("hub", pairing.HubTokenTTL) }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	var loops sync.WaitGroup
	loops.Go(func() { link.Run(ctx) })
	loops.Go(func() { e.srv.ServeRelay(ctx, link) })
	t.Cleanup(func() { cancel(); loops.Wait() })
	waitUntil(t, "the new relay link", link.Online)
	e.srv.SetRelay(rl.URL())
	return rl
}

// down takes a relay away: no new connections, and those it had cut.
func down(rl *relaytest.Server) {
	rl.Close()
	rl.DropAll()
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited for %s", what)
		}
	}
}

func storedRelay(t *testing.T, store *pairing.Hubs, id string) string {
	t.Helper()
	h, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return h.Relay
}

// A device connected through the relay follows the Hub to its new relay at
// once, and goes on there once the old one is gone.
func TestConnectedDeviceFollowsRelayChange(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	c := connect(t, dev, store, rec, relay.RouteRelay, nil)
	if c.Via() != e.rl.URL() {
		t.Fatalf("via %q", c.Via())
	}
	rl2 := e.moveRelay(t)
	waitUntil(t, "the session to move to the new relay", func() bool { return c.Via() == rl2.URL() })
	if got := storedRelay(t, store, rec.ID); got != rl2.URL() {
		t.Fatalf("stored relay %q", got)
	}
	down(e.rl)
	exercise(t, e, c)
	// a drop now reconnects through the new relay
	for _, si := range e.srv.Sessions() {
		si.session.Close()
	}
	time.Sleep(100 * time.Millisecond)
	exercise(t, e, c)
	if c.Route() != relay.RouteRelay || c.Via() != rl2.URL() {
		t.Fatalf("route %s via %q", c.Route(), c.Via())
	}
}

// A device away while the Hub moved knows only the old relay: the Hub,
// still there for a while, tells it the new one, and it moves.
func TestDeviceAwayFollowsHubThroughOldRelay(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	rl2 := e.moveRelay(t) // the device is not connected
	if got := storedRelay(t, store, rec.ID); got != e.rl.URL() {
		t.Fatalf("stored relay %q", got)
	}
	c := connect(t, dev, store, rec, relay.RouteRelay, nil)
	waitUntil(t, "the session to move to the new relay", func() bool { return c.Via() == rl2.URL() })
	if got := storedRelay(t, store, rec.ID); got != rl2.URL() {
		t.Fatalf("stored relay %q", got)
	}
	// the old connection's last messages (its closing) may still be on
	// their way: count from when the old relay is quiet
	before := e.rl.Received()
	quiet := time.Now()
	waitUntil(t, "the old relay to be quiet", func() bool {
		if n := e.rl.Received(); n != before {
			before, quiet = n, time.Now()
		}
		return time.Since(quiet) > 300*time.Millisecond
	})
	exercise(t, e, c)
	if n := e.rl.Received() - before; n > 0 {
		t.Fatalf("the old relay carried %d messages after the move", n)
	}
	down(e.rl)
	exercise(t, e, c)
	// later, with the old relay long gone, it connects through the new one
	rec2, _ := store.Get(rec.ID)
	c2 := connect(t, dev, store, rec2, relay.RouteRelay, nil)
	if c2.Via() != rl2.URL() {
		t.Fatalf("via %q", c2.Via())
	}
	exercise(t, e, c2)
}

// Past the old relay's grace, a device on the Hub's network finds it there
// and learns the new relay.
func TestHubOnLANTellsTheNewRelay(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	rl2 := e.moveRelay(t)
	down(e.rl)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	waitUntil(t, "the new relay to be saved", func() bool { return storedRelay(t, store, rec.ID) == rl2.URL() })
	if c.Route() != relay.RouteLAN {
		t.Fatalf("route %s", c.Route())
	}
	// and away from home, the relay it learned works
	rec2, _ := store.Get(rec.ID)
	exercise(t, e, connect(t, dev, store, rec2, relay.RouteRelay, nil))
}

// A Hub turning its relay off tells its devices: they forget it.
func TestRelayOffIsTold(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	got := make(chan Message, 8)
	connect(t, dev, store, rec, relay.RouteLAN, func(m Message) { got <- m })
	e.srv.SetRelay("")
	waitUntil(t, "the relay to be forgotten", func() bool { return storedRelay(t, store, rec.ID) == "" })
	for {
		select {
		case m := <-got:
			if m.T == "addrs" && m.Relay == RelayOff {
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no addrs message saying the relay is off")
		}
	}
}

// A device that reaches its Hub by no route is told what to do.
func TestUnreachableHints(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	try := func(relayURL string, addrs []string) *UnreachableError {
		t.Helper()
		r := *rec
		r.Relay, r.Addrs = relayURL, addrs
		_ = store.Update(rec.ID, func(h *pairing.HubRecord) { h.Relay, h.Addrs = relayURL, addrs })
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := Connect(ctx, ClientOptions{Device: dev, Hub: r, Store: store, HandshakeTimeout: 300 * time.Millisecond,
			Only: []relay.Route{relay.RouteRelay}})
		var ue *UnreachableError
		if !errors.As(err, &ue) {
			t.Fatalf("error %T %v", err, err)
		}
		if !strings.Contains(err.Error(), "could not reach the hub") && !strings.Contains(err.Error(), "no way to reach") {
			t.Fatalf("message %q", err)
		}
		return ue
	}
	// a relay the Hub is not on (it moved, and no longer serves this one)
	empty := relaytest.New()
	t.Cleanup(empty.Close)
	if ue := try(empty.URL(), nil); ue.Hint != HintHubAway || ue.Relay != empty.URL() {
		t.Fatalf("hint %q relay %q", ue.Hint, ue.Relay)
	}
	// a relay that is gone
	gone := relaytest.New()
	gone.Close()
	if ue := try(gone.URL(), nil); ue.Hint != HintOffline {
		t.Fatalf("hint %q", ue.Hint)
	}
	// no route at all
	if ue := try("", nil); ue.Hint != HintRepair {
		t.Fatalf("hint %q", ue.Hint)
	}
}

func TestOldRelays(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	read := func(cur string, at time.Time) []string {
		t.Helper()
		olds, err := OldRelays(home, cur, at)
		if err != nil {
			t.Fatal(err)
		}
		var urls []string
		for _, o := range olds {
			urls = append(urls, o.URL)
		}
		return urls
	}
	if got := read("wss://a", now); got != nil {
		t.Fatalf("first start %q", got)
	}
	if got := read("wss://a", now); got != nil {
		t.Fatalf("same relay %q", got)
	}
	if got := read("wss://b", now); len(got) != 1 || got[0] != "wss://a" {
		t.Fatalf("moved %q", got)
	}
	if got := read("wss://c", now.Add(time.Hour)); len(got) != 2 {
		t.Fatalf("moved again %q", got)
	}
	// back to a relay it left: that one is no longer old
	if got := read("wss://a", now.Add(2*time.Hour)); len(got) != 2 || got[0] != "wss://b" || got[1] != "wss://c" {
		t.Fatalf("back %q", got)
	}
	// turned off: nothing is kept serving
	if got := read("", now.Add(3*time.Hour)); got != nil {
		t.Fatalf("off %q", got)
	}
	// past the grace, every old relay is let go
	read("wss://d", now.Add(4*time.Hour))
	if got := read("wss://d", now.Add(OldRelayKeep+5*time.Hour)); got != nil {
		t.Fatalf("past the grace %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, MovesFile)); err != nil {
		t.Fatal(err)
	}
}
