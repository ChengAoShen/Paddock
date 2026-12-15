package relay

import (
	"context"
	"net"
	"testing"
	"time"

	"paddock/internal/secure"
)

// lanHub is the fixture's Hub listening on the LAN, answering handshakes.
func lanHub(t *testing.T, f *fixture) string {
	t.Helper()
	ln, err := ListenLAN("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, _, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				s, err := secure.Server(context.Background(), c, secure.ServerConfig{Static: secure.Key(f.hub.Noise)})
				if err == nil {
					p, _ := s.Recv()
					s.Send(p)
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func (f *fixture) handshake(ctx context.Context, conn secure.MsgConn, _ Route) error {
	hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	s, err := secure.Client(hctx, conn, secure.ClientConfig{Static: secure.Key(f.dev.Noise), PeerStatic: f.hub.Noise.Public})
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Send([]byte("x")); err != nil {
		return err
	}
	_, err = s.Recv()
	return err
}

// A known address that answers does not wait for the LAN browse (it took
// 0.8 s on every connect and reconnect, the Hub found or not).
func TestConnectKnownAddressDoesNotWaitForBrowse(t *testing.T) {
	f := setup(t)
	addr := lanHub(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	route, err := Connect(ctx, Target{HubID: f.hub.ID(), Addrs: []string{addr}, BrowseTimeout: 3 * time.Second}, f.handshake)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("connected after %v: it waited for the browse", d)
	}
	if route != RouteLAN {
		t.Fatalf("route %s", route)
	}
}

// With the relay raced, a direct route that answers is still the one
// taken; with none, the relay is.
func TestConnectRaceRelayPrefersDirect(t *testing.T) {
	f := setup(t)
	f.echoSessions(t)
	addr := lanHub(t, f)
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadAddr := dead.Addr().String()
	dead.Close()
	try := func(addrs []string) Route {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		route, err := Connect(ctx, Target{HubID: f.hub.ID(), Addrs: addrs, Relay: f.srv.URL(), Token: f.devToken,
			BrowseTimeout: 50 * time.Millisecond, RaceRelay: true}, f.handshake)
		if err != nil {
			t.Fatal(err)
		}
		return route
	}
	for range 3 {
		if r := try([]string{deadAddr, addr}); r != RouteLAN {
			t.Fatalf("route %s, want lan", r)
		}
	}
	if r := try([]string{deadAddr}); r != RouteRelay {
		t.Fatalf("route %s, want relay", r)
	}
}
