package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay/relaytest"
	"paddock/internal/secure"
)

type fixture struct {
	srv  *relaytest.Server
	hub  *pairing.Hub
	link *HubLink
	dev  *pairing.Device
}

func setup(t *testing.T) *fixture {
	t.Helper()
	srv := relaytest.New()
	t.Cleanup(srv.Close)
	hub, _ := pairing.NewHub("hub")
	link, err := NewHubLink(HubOptions{Relay: srv.URL(), HubID: hub.ID(),
		Token: func() string { return hub.IssueToken("hub", pairing.HubTokenTTL) }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go link.Run(ctx)
	waitFor(t, link.Online)
	dev, _ := pairing.NewDevice("phone")
	return &fixture{srv: srv, hub: hub, link: link, dev: dev}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (f *fixture) devToken() string {
	return f.hub.IssueToken(pairing.DeviceSubject(f.dev.ID()), time.Hour)
}

// echoSessions runs a Noise responder on every relay session and echoes.
func (f *fixture) echoSessions(t *testing.T) { f.echoSessionsUntil(context.Background()) }

// echoSessionsUntil is echoSessions until ctx ends.
func (f *fixture) echoSessionsUntil(ctx context.Context) {
	go func() {
		for {
			pc, err := f.link.Accept(ctx)
			if err != nil {
				return
			}
			go func() {
				s, err := secure.Server(context.Background(), pc, secure.ServerConfig{Static: secure.Key(f.hub.Noise)})
				if err != nil {
					return
				}
				for {
					p, err := s.Recv()
					if err != nil {
						return
					}
					if s.Send(p) != nil {
						return
					}
				}
			}()
		}
	}()
}

func (f *fixture) dial(t *testing.T) (*DeviceConn, *secure.Session) {
	t.Helper()
	dc, err := DialDevice(context.Background(), DeviceOptions{Relay: f.srv.URL(), HubID: f.hub.ID(), Token: f.devToken})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := secure.Client(ctx, dc, secure.ClientConfig{Static: secure.Key(f.dev.Noise), PeerStatic: f.hub.Noise.Public})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return dc, s
}

func roundTrip(t *testing.T, s *secure.Session, msg []byte) {
	t.Helper()
	if err := s.Send(msg); err != nil {
		t.Fatal(err)
	}
	p, err := s.Recv()
	if err != nil || !bytes.Equal(p, msg) {
		t.Fatalf("echo: %v", err)
	}
}

func TestRelaySessionAndReconnect(t *testing.T) {
	f := setup(t)
	f.echoSessions(t)
	dc, s := f.dial(t)
	roundTrip(t, s, []byte("hello"))
	// The network drops both links; the session carries on after both
	// sides reconnect and resend.
	f.srv.DropAll()
	for i := 0; i < 20; i++ {
		roundTrip(t, s, []byte(fmt.Sprintf("after drop %d", i)))
	}
	waitFor(t, dc.Online)
	waitFor(t, func() bool { return f.link.PeerOnline(pairing.DeviceSubject(f.dev.ID())) })
}

func TestRelayLossyLinkIsLossless(t *testing.T) {
	old := resendAfterNs.Swap(int64(100 * time.Millisecond))
	defer resendAfterNs.Store(old)
	f := setup(t)
	var dropped, seen atomic.Int32
	f.srv.DropFrames = func(toHub bool, p []byte) bool {
		// Every fourth message, and some more at random: with batching
		// there are few messages, and each must be able to go missing.
		if seen.Add(1)%4 == 3 || rand.IntN(8) == 0 {
			dropped.Add(1)
			return true
		}
		return false
	}
	f.echoSessions(t)
	// The handshake itself may be lost; retry until it gets through.
	var s *secure.Session
	for try := 0; s == nil; try++ {
		dc, err := DialDevice(context.Background(), DeviceOptions{Relay: f.srv.URL(), HubID: f.hub.ID(), Token: f.devToken})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		s, err = secure.Client(ctx, dc, secure.ClientConfig{Static: secure.Key(f.dev.Noise), PeerStatic: f.hub.Noise.Public})
		cancel()
		if try > 3 {
			t.Fatal("handshake never got through", err)
		}
	}
	defer s.Close()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			if err := s.Send([]byte{byte(i)}); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for i := 0; i < 40; i++ {
		p, err := s.Recv()
		if err != nil || p[0] != byte(i) {
			t.Fatalf("msg %d: %v %v", i, p, err)
		}
	}
	wg.Wait()
	if dropped.Load() == 0 {
		t.Fatal("test dropped nothing")
	}
}

func TestRelayBuffersForOfflineHub(t *testing.T) {
	f := setup(t)
	// Device connects before the hub accepts: the first frame waits in
	// the room (here: in the hub link's accept queue) and is answered
	// once the hub starts serving.
	dc, err := DialDevice(context.Background(), DeviceOptions{Relay: f.srv.URL(), HubID: f.hub.ID(), Token: f.devToken})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := secure.Client(ctx, dc, secure.ClientConfig{Static: secure.Key(f.dev.Noise), PeerStatic: f.hub.Noise.Public})
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	f.echoSessions(t)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRelayRejectsBadTokens(t *testing.T) {
	f := setup(t)
	other, _ := pairing.NewHub("other")
	_, err := DialDevice(context.Background(), DeviceOptions{Relay: f.srv.URL(), HubID: f.hub.ID(),
		Token: func() string { return other.IssueToken("dev:x", time.Hour) }})
	if err == nil {
		t.Fatal("token from another hub accepted")
	}
	_, err = DialDevice(context.Background(), DeviceOptions{Relay: f.srv.URL(), HubID: f.hub.ID(),
		Token: func() string { return f.hub.IssueToken("hub", time.Minute) }})
	if err == nil {
		t.Fatal("hub token accepted on the device endpoint")
	}
}

func TestPushAndRevoke(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := f.link.Push(ctx, Push{To: []PushTarget{{Platform: "apns", Token: "abc"}}, Title: "Paddock", Body: "2 approvals waiting"})
	if err != nil || len(res) != 1 || !res[0].OK {
		t.Fatal(res, err)
	}
	f.echoSessions(t)
	dc, _ := f.dial(t)
	if err := f.link.Revoke(ctx, pairing.DeviceSubject(f.dev.ID()), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// The relay drops the device and refuses it from now on.
	select {
	case <-dc.done:
	case <-time.After(5 * time.Second):
		t.Fatal("revoked device still connected")
	}
	if _, err := DialDevice(ctx, DeviceOptions{Relay: f.srv.URL(), HubID: f.hub.ID(), Token: f.devToken}); err == nil {
		t.Fatal("revoked device reconnected")
	}
}

func TestConnectPrefersDirectThenRelay(t *testing.T) {
	f := setup(t)
	f.echoSessions(t)
	ln, err := ListenLAN("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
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
	// A dead port that refuses connections.
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadAddr := dead.Addr().String()
	dead.Close()
	// Something that is not our hub.
	impostor, _ := pairing.NewHub("impostor")
	ln2, _ := ListenLAN("127.0.0.1:0")
	defer ln2.Close()
	go func() {
		c, _, err := ln2.Accept()
		if err == nil {
			secure.Server(context.Background(), c, secure.ServerConfig{Static: secure.Key(impostor.Noise)})
		}
	}()

	try := func(addrs []string) Route {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		route, err := Connect(ctx, Target{HubID: f.hub.ID(), Addrs: addrs, Relay: f.srv.URL(), Token: f.devToken, BrowseTimeout: 50 * time.Millisecond},
			func(ctx context.Context, conn secure.MsgConn, r Route) error {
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
			})
		if err != nil {
			t.Fatal(err)
		}
		return route
	}
	if r := try([]string{deadAddr, ln2.Addr().String(), ln.Addr().String()}); r != RouteLAN {
		t.Fatalf("route %s, want lan", r)
	}
	if r := try([]string{deadAddr, ln2.Addr().String()}); r != RouteRelay {
		t.Fatalf("route %s, want relay", r)
	}
}

func TestRoomURL(t *testing.T) {
	u, err := RoomURL("https://relay.example.com/", "abc", "hub")
	if err != nil || u != "wss://relay.example.com/v1/rooms/abc/hub" {
		t.Fatal(u, err)
	}
	if _, err := RoomURL("ftp://x", "a", "hub"); err == nil {
		t.Fatal("ftp accepted")
	}
	if RouteFor("100.101.1.2:1") != RoutePrivate || RouteFor("192.168.0.2:1") != RouteLAN {
		t.Fatal("RouteFor")
	}
}

// Only the relay's refusal ends a link for good: a network error whose
// addresses happen to hold "401" or "403" is retried like any other.
func TestPermanentIsTheRelaysRefusalOnly(t *testing.T) {
	reset := &net.OpError{Op: "read", Net: "tcp",
		Source: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 61403},
		Addr:   &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 54010}, Err: errors.New("connection reset by peer")}
	if permanent(fmt.Errorf("failed to get reader: %w", reset)) {
		t.Fatalf("%v taken for a refusal", reset)
	}
	srv := relaytest.New()
	defer srv.Close()
	hub, _ := pairing.NewHub("hub")
	_, err := DialDevice(context.Background(), DeviceOptions{Relay: srv.URL(), HubID: hub.ID(), Token: func() string { return "dev:bad" }})
	if err == nil || !permanent(err) {
		t.Fatalf("a bad token: %v, permanent %v", err, err != nil && permanent(err))
	}
}
