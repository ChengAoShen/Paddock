package secure

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"
)

func key(t *testing.T) Key {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return Key{Private: k.Bytes(), Public: k.PublicKey().Bytes()}
}

var prologue = []byte("paddock-test")

type result struct {
	s   *Session
	err error
}

// handshake runs both sides over a and b and returns both results.
func handshake(t *testing.T, a, b MsgConn, cc ClientConfig, sc ServerConfig) (*Session, error, *Session, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch := make(chan result, 1)
	go func() { s, err := Server(ctx, b, sc); ch <- result{s, err} }()
	cs, cerr := Client(ctx, a, cc)
	r := <-ch
	return cs, cerr, r.s, r.err
}

func TestIKRoundTrip(t *testing.T) {
	hub, dev := key(t), key(t)
	a, b := Pipe()
	var seen Hello
	cs, cerr, ss, serr := handshake(t, a, b,
		ClientConfig{Static: dev, PeerStatic: hub.Public, Prologue: prologue, Payload: []byte("hi")},
		ServerConfig{Static: hub, Prologue: prologue, Check: func(h Hello) ([]byte, []byte, error) {
			seen = h
			return nil, []byte("welcome"), nil
		}})
	if cerr != nil || serr != nil {
		t.Fatal(cerr, serr)
	}
	if seen.Mode != ModeIK || !bytes.Equal(seen.PeerStatic, dev.Public) || string(seen.Payload) != "hi" {
		t.Fatalf("hello %+v", seen)
	}
	if string(cs.Reply()) != "welcome" || !bytes.Equal(cs.HandshakeHash(), ss.HandshakeHash()) {
		t.Fatal("reply or binding mismatch")
	}
	for i := 0; i < 3; i++ {
		if err := cs.Send([]byte("ping")); err != nil {
			t.Fatal(err)
		}
		if p, err := ss.Recv(); err != nil || string(p) != "ping" {
			t.Fatal(p, err)
		}
		if err := ss.Send([]byte("pong")); err != nil {
			t.Fatal(err)
		}
		if p, err := cs.Recv(); err != nil || string(p) != "pong" {
			t.Fatal(p, err)
		}
	}
	big := bytes.Repeat([]byte{7}, MaxPayload)
	if err := cs.Send(big); err != nil {
		t.Fatal(err)
	}
	if p, err := ss.Recv(); err != nil || !bytes.Equal(p, big) {
		t.Fatal("max payload", err)
	}
	if err := cs.Send(make([]byte, MaxPayload+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatal("oversize accepted")
	}
}

func TestWrongHubKey(t *testing.T) {
	hub, impostor, dev := key(t), key(t), key(t)
	a, b := Pipe()
	// The device expects hub, but an impostor answers.
	_, cerr, _, serr := handshake(t, a, b,
		ClientConfig{Static: dev, PeerStatic: hub.Public, Prologue: prologue},
		ServerConfig{Static: impostor, Prologue: prologue})
	if cerr == nil || serr == nil {
		t.Fatalf("handshake with wrong hub key succeeded: %v %v", cerr, serr)
	}
}

func TestPrologueMismatch(t *testing.T) {
	hub, dev := key(t), key(t)
	a, b := Pipe()
	_, cerr, _, serr := handshake(t, a, b,
		ClientConfig{Static: dev, PeerStatic: hub.Public, Prologue: []byte("x")},
		ServerConfig{Static: hub, Prologue: []byte("y")})
	if cerr == nil || serr == nil {
		t.Fatal("prologue mismatch accepted")
	}
}

func TestUnknownDeviceRejected(t *testing.T) {
	hub, dev := key(t), key(t)
	a, b := Pipe()
	_, cerr, _, serr := handshake(t, a, b,
		ClientConfig{Static: dev, PeerStatic: hub.Public, Prologue: prologue},
		ServerConfig{Static: hub, Prologue: prologue, Check: func(Hello) ([]byte, []byte, error) {
			return nil, nil, errors.New("unknown device")
		}})
	if serr == nil || !errors.Is(cerr, ErrRejected) {
		t.Fatalf("client %v server %v", cerr, serr)
	}
}

func TestPairingPSK(t *testing.T) {
	hub, dev := key(t), key(t)
	secret := bytes.Repeat([]byte{1}, 32)
	check := func(h Hello) ([]byte, []byte, error) {
		if h.Mode != ModePairing || string(h.Payload) != "offer-1" {
			return nil, nil, errors.New("bad")
		}
		return secret, nil, nil
	}
	a, b := Pipe()
	cs, cerr, ss, serr := handshake(t, a, b,
		ClientConfig{Static: dev, PeerStatic: hub.Public, PSK: secret, Prologue: prologue, Payload: []byte("offer-1")},
		ServerConfig{Static: hub, Prologue: prologue, Check: check})
	if cerr != nil || serr != nil {
		t.Fatal(cerr, serr)
	}
	cs.Send([]byte("pair me"))
	if p, err := ss.Recv(); err != nil || string(p) != "pair me" {
		t.Fatal(p, err)
	}

	// Someone who did not see the code guesses the secret: the hub's
	// message 2 cannot be read, so the client fails; even a client that
	// pressed on could not produce a transport message the hub accepts.
	a, b = Pipe()
	_, cerr, ss, serr = handshake(t, a, b,
		ClientConfig{Static: dev, PeerStatic: hub.Public, PSK: bytes.Repeat([]byte{2}, 32), Prologue: prologue, Payload: []byte("offer-1")},
		ServerConfig{Static: hub, Prologue: prologue, Check: check})
	if cerr == nil {
		t.Fatal("wrong PSK accepted by client")
	}
	if serr == nil {
		a.WriteMsg(bytes.Repeat([]byte{9}, 40))
		if _, err := ss.Recv(); !errors.Is(err, ErrDecrypt) && err == nil {
			t.Fatal("hub accepted traffic from a wrong-PSK client")
		}
	}
}

// tap sits between the client and the network and lets a test drop, copy
// or alter messages after the handshake.
type tap struct {
	MsgConn
	mu     sync.Mutex
	sent   [][]byte
	mutate func(p []byte) []byte
}

func (t *tap) WriteMsg(p []byte) error {
	t.mu.Lock()
	t.sent = append(t.sent, append([]byte(nil), p...))
	m := t.mutate
	t.mu.Unlock()
	if m != nil {
		if p = m(append([]byte(nil), p...)); p == nil {
			return nil // dropped (or held back by the test)
		}
	}
	return t.MsgConn.WriteMsg(p)
}

func paired(t *testing.T) (*Session, *Session, *tap, MsgConn) {
	hub, dev := key(t), key(t)
	a, b := Pipe()
	tp := &tap{MsgConn: a}
	cs, cerr, ss, serr := handshake(t, tp, b,
		ClientConfig{Static: dev, PeerStatic: hub.Public, Prologue: prologue, RekeyEvery: 4},
		ServerConfig{Static: hub, Prologue: prologue, RekeyEvery: 4})
	if cerr != nil || serr != nil {
		t.Fatal(cerr, serr)
	}
	return cs, ss, tp, a
}

func TestTamperedMessageKillsSession(t *testing.T) {
	cs, ss, tp, _ := paired(t)
	tp.mutate = func(p []byte) []byte { p[3] ^= 0x40; return p }
	cs.Send([]byte("transfer $5"))
	if _, err := ss.Recv(); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("tampered message: %v", err)
	}
	if err := ss.Send([]byte("x")); err == nil {
		t.Fatal("session survived tampering")
	}
}

func TestReplayRejected(t *testing.T) {
	cs, ss, tp, raw := paired(t)
	cs.Send([]byte("approve 1"))
	if _, err := ss.Recv(); err != nil {
		t.Fatal(err)
	}
	tp.mu.Lock()
	replay := tp.sent[len(tp.sent)-1]
	tp.mu.Unlock()
	raw.WriteMsg(replay)
	if _, err := ss.Recv(); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("replay: %v", err)
	}
}

func TestReorderRejected(t *testing.T) {
	cs, ss, tp, raw := paired(t)
	var held []byte
	tp.mutate = func(p []byte) []byte {
		if held == nil {
			held = p
			return nil // swallowed: written below out of order
		}
		return p
	}
	cs.Send([]byte("one"))
	tp.mutate = nil
	cs.Send([]byte("two"))
	raw.WriteMsg(held) // "one" arrives after "two"
	if _, err := ss.Recv(); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("reorder: %v", err)
	}
}

func TestRekeyLockstep(t *testing.T) {
	cs, ss, _, _ := paired(t)
	for i := 0; i < 50; i++ {
		msg := []byte{byte(i)}
		if err := cs.Send(msg); err != nil {
			t.Fatal(err)
		}
		if p, err := ss.Recv(); err != nil || p[0] != byte(i) {
			t.Fatalf("msg %d: %v", i, err)
		}
		if err := ss.Send(msg); err != nil {
			t.Fatal(err)
		}
		if p, err := cs.Recv(); err != nil || p[0] != byte(i) {
			t.Fatalf("reply %d: %v", i, err)
		}
	}
}

func TestOverTCPStream(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	hub, dev := key(t), key(t)
	done := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		s, err := Server(context.Background(), Stream(c), ServerConfig{Static: hub, Prologue: prologue})
		if err != nil {
			done <- err
			return
		}
		for {
			p, err := s.Recv()
			if err != nil {
				done <- nil
				return
			}
			s.Send(p)
		}
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s, err := Client(context.Background(), Stream(c), ClientConfig{Static: dev, PeerStatic: hub.Public, Prologue: prologue})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 1, 1000, MaxPayload} {
		msg := bytes.Repeat([]byte{byte(n)}, n)
		s.Send(msg)
		p, err := s.Recv()
		if err != nil || !bytes.Equal(p, msg) {
			t.Fatalf("echo %d: %v", n, err)
		}
	}
	s.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestHandshakeTimeout(t *testing.T) {
	hub, dev := key(t), key(t)
	a, _ := Pipe() // nobody answers
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := Client(ctx, a, ClientConfig{Static: dev, PeerStatic: hub.Public}); err == nil {
		t.Fatal("handshake did not time out")
	}
}

// A handshake that succeeded keeps its connection when the context it ran
// under ends just after: callers bound only the handshake with it (the Hub
// cancels at once, devices on return). The watcher that closed the
// connection on a timeout could still pick the ended context once fn had
// returned, and the new session's first read failed (relay: EOF and
// connection reset in the remote tests under load). One P makes the
// watcher run late, as a loaded machine does.
func TestHandshakeContextEndingAfterSuccess(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	hub, dev := key(t), key(t)
	for i := 0; i < 200; i++ {
		a, b := Pipe()
		ch := make(chan result, 1)
		go func() {
			ctx, cancel := context.WithCancel(context.Background())
			s, err := Server(ctx, b, ServerConfig{Static: hub})
			cancel()
			ch <- result{s, err}
		}()
		ctx, cancel := context.WithCancel(context.Background())
		cs, err := Client(ctx, a, ClientConfig{Static: dev, PeerStatic: hub.Public})
		cancel()
		r := <-ch
		if err != nil || r.err != nil {
			t.Fatalf("handshake %d: client %v, server %v", i, err, r.err)
		}
		// Let a late watcher run before the sessions are used.
		runtime.Gosched()
		time.Sleep(time.Millisecond)
		if err := cs.Send([]byte("ping")); err != nil {
			t.Fatalf("round %d: client send: %v", i, err)
		}
		if p, err := r.s.Recv(); err != nil || string(p) != "ping" {
			t.Fatalf("round %d: server got %q, %v", i, p, err)
		}
		if err := r.s.Send([]byte("pong")); err != nil {
			t.Fatalf("round %d: server send: %v", i, err)
		}
		if p, err := cs.Recv(); err != nil || string(p) != "pong" {
			t.Fatalf("round %d: client got %q, %v", i, p, err)
		}
		cs.Close()
		r.s.Close()
	}
}

// A device may ask for the Hub's keys first and then handshake on the
// same connection; the Hub answers only once, and not at all without Keys.
func TestFetchKeysThenHandshake(t *testing.T) {
	hub, dev := key(t), key(t)
	a, b := Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch := make(chan result, 1)
	sc := ServerConfig{Static: hub, Prologue: prologue, Keys: []byte("statement"),
		Check: func(Hello) ([]byte, []byte, error) { return nil, nil, nil }}
	go func() { s, err := Server(ctx, b, sc); ch <- result{s, err} }()
	got, err := FetchKeys(ctx, a)
	if err != nil || string(got) != "statement" {
		t.Fatal(string(got), err)
	}
	if _, err := Client(ctx, a, ClientConfig{Static: dev, PeerStatic: hub.Public, Prologue: prologue}); err != nil {
		t.Fatal(err)
	}
	if r := <-ch; r.err != nil {
		t.Fatal(r.err)
	}

	// Asked twice, the second request is taken as message 1 and refused.
	a, b = Pipe()
	go func() { s, err := Server(ctx, b, sc); ch <- result{s, err} }()
	if _, err := FetchKeys(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := FetchKeys(ctx, a); err == nil {
		t.Fatal("keys answered twice")
	}
	<-ch

	// A Hub without Keys refuses the request.
	a, b = Pipe()
	sc.Keys = nil
	go func() { s, err := Server(ctx, b, sc); ch <- result{s, err} }()
	if _, err := FetchKeys(ctx, a); err == nil {
		t.Fatal("keys from a Hub without any")
	}
	if r := <-ch; r.err == nil {
		t.Fatal("the Hub went on")
	}
}
