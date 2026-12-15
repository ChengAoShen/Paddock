package remote

import (
	"context"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// Through the relay neither end pings. A session this device sent nothing
// on for relayStale is not used again (the Hub may have dropped it after
// RelayIdle): the next request makes a new one, and gets its answer.
func TestQuietRelaySessionIsReplacedWhenStale(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	c := connect(t, dev, store, rec, relay.RouteRelay, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Get(ctx, "http://agentd/v1/agents", nil); err != nil {
		t.Fatal(err)
	}
	first := c.live()
	old := relayStale
	relayStale = 300 * time.Millisecond
	t.Cleanup(func() { relayStale = old })
	// (an idle keep-alive request stream lasts a minute, relayStale 25)
	c.HTTPClient().CloseIdleConnections()
	time.Sleep(500 * time.Millisecond)
	if err := c.Get(ctx, "http://agentd/v1/agents", nil); err != nil {
		t.Fatal(err)
	}
	if c.live() == first {
		t.Fatal("a stale quiet session was used again")
	}
	// The Hub says the device is online while the relay does.
	waitOnline := func(want bool) {
		deadline := time.Now().Add(5 * time.Second)
		for {
			ds, _ := e.srv.DevicesNow()
			on := false
			for _, d := range ds {
				on = on || d.Online
			}
			if on == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("online %v, want %v", on, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitOnline(true)
}
