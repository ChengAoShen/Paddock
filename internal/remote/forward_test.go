package remote

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// echoServer listens on loopback and answers every connection with what
// it reads, prefixed by name.
func echoServer(t *testing.T, name string) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						if _, werr := c.Write(append([]byte(name+":"), buf[:n]...)); werr != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// say writes msg to the forward's local port and reads the answer.
func say(t *testing.T, local int, msg string) (string, error) {
	t.Helper()
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(local), 5*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, msg); err != nil {
		return "", err
	}
	buf := make([]byte, 4096)
	n, err := c.Read(buf)
	return string(buf[:n]), err
}

func TestCheckForward(t *testing.T) {
	for _, tc := range []struct {
		perm  pairing.Perm
		t     ForwardTarget
		allow []int
		want  string // "" allowed, else part of the refusal
	}{
		{pairing.PermFull, ForwardTarget{Host: "127.0.0.1", Port: 3000}, nil, ""},
		{pairing.PermFull, ForwardTarget{Host: "localhost", Port: 8080}, nil, ""},
		{pairing.PermFull, ForwardTarget{Host: "::1", Port: 5173}, nil, ""},
		{pairing.PermFull, ForwardTarget{Host: "[::1]", Port: 5173, Node: "gpu"}, nil, ""},
		{pairing.PermApprove, ForwardTarget{Host: "127.0.0.1", Port: 3000}, nil, "full permission"},
		{pairing.PermView, ForwardTarget{Host: "127.0.0.1", Port: 3000}, nil, "full permission"},
		{pairing.PermFull, ForwardTarget{Host: "192.168.1.10", Port: 3000}, nil, "localhost"},
		{pairing.PermFull, ForwardTarget{Host: "example.com", Port: 443}, []int{443}, "localhost"},
		{pairing.PermFull, ForwardTarget{Host: "127.0.0.2", Port: 3000}, nil, "localhost"},
		{pairing.PermFull, ForwardTarget{Host: "0.0.0.0", Port: 3000}, nil, "localhost"},
		{pairing.PermFull, ForwardTarget{Host: "", Port: 3000}, nil, "localhost"},
		{pairing.PermFull, ForwardTarget{Host: "127.0.0.1", Port: 22}, nil, "below 1024"},
		{pairing.PermFull, ForwardTarget{Host: "127.0.0.1", Port: 80}, []int{443}, "below 1024"},
		{pairing.PermFull, ForwardTarget{Host: "127.0.0.1", Port: 80}, []int{80, 443}, ""},
		{pairing.PermFull, ForwardTarget{Host: "127.0.0.1", Port: 0}, nil, "no port"},
		{pairing.PermFull, ForwardTarget{Host: "127.0.0.1", Port: 70000}, nil, "no port"},
	} {
		err := CheckForward(tc.perm, tc.t, tc.allow)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s as %s (allow %v): refused: %v", tc.t, tc.perm, tc.allow, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s as %s (allow %v): %v, want a refusal about %q", tc.t, tc.perm, tc.allow, err, tc.want)
		}
	}
	t.Setenv("PADDOCK_FORWARD_PORTS", "80, 443,x,99999")
	if got := ForwardPorts(); len(got) != 2 || got[0] != 80 || got[1] != 443 {
		t.Errorf("PADDOCK_FORWARD_PORTS: %v", got)
	}
}

// A port of the Hub's loopback, and of a node's (relayed by the Hub),
// reached through a listener on the device's loopback, over the
// encrypted link.
func TestForwardEndToEnd(t *testing.T) {
	e := newEnv(t)
	hubPort, nodePort := echoServer(t, "hub"), echoServer(t, "node")
	var mu sync.Mutex
	var asked []ForwardTarget
	e.srv.HandleStream(ServiceForward, pairing.PermFull, ForwardService(ForwardOptions{
		// The "node" is this process too: what matters is that the Hub
		// relays, with the target it was asked for.
		DialNode: func(ctx context.Context, ft ForwardTarget) (net.Conn, error) {
			mu.Lock()
			asked = append(asked, ft)
			mu.Unlock()
			if ft.Node != "gpu" {
				return nil, errors.New("no node " + ft.Node)
			}
			var d net.Dialer
			return d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(ft.Port)))
		},
	}))
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	f, err := c.Forward(ctx, ForwardTarget{Host: "localhost", Port: hubPort})
	if err != nil {
		t.Fatal(err)
	}
	if f.Local == 0 || f.Local == hubPort || f.Port != hubPort {
		t.Fatalf("forward %+v", f)
	}
	if got, err := say(t, f.Local, "ping"); err != nil || got != "hub:ping" {
		t.Fatalf("through the forward: %q %v", got, err)
	}
	// More than one connection, and bytes both ways more than once.
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(f.Local))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	buf := make([]byte, 64)
	for _, m := range []string{"one", "two"} {
		io.WriteString(conn, m)
		n, err := conn.Read(buf)
		if err != nil || string(buf[:n]) != "hub:"+m {
			t.Fatalf("second connection: %q %v", buf[:n], err)
		}
	}
	// The same target again is the same forward.
	if again, err := c.Forward(ctx, ForwardTarget{Host: "localhost", Port: hubPort}); err != nil || again.Local != f.Local {
		t.Fatalf("not reused: %+v %v", again, err)
	}

	// A node's port: relayed by the Hub.
	nf, err := c.Forward(ctx, ForwardTarget{Node: "gpu", Port: nodePort})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := say(t, nf.Local, "ping"); err != nil || got != "node:ping" {
		t.Fatalf("through the node forward: %q %v", got, err)
	}
	mu.Lock()
	if len(asked) != 1 || asked[0] != (ForwardTarget{Node: "gpu", Host: "127.0.0.1", Port: nodePort}) {
		t.Errorf("the hub relayed %+v", asked)
	}
	mu.Unlock()

	list := c.Forwards()
	if len(list) != 2 || list[0].Local != f.Local || list[1].Local != nf.Local || list[0].Conns != 1 {
		t.Fatalf("forwards %+v", list)
	}

	// What the policy refuses is refused when the forward is asked for.
	for target, want := range map[ForwardTarget]string{
		{Host: "10.0.0.5", Port: 3000}:   "localhost",
		{Host: "127.0.0.1", Port: 22}:    "below 1024",
		{Host: "127.0.0.1", Port: 0}:     "no port",
		{Host: "evil.example", Port: 80}: "localhost",
	} {
		if _, err := c.Forward(ctx, target); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want a refusal about %q", target, err, want)
		}
	}
	if len(c.Forwards()) != 2 {
		t.Errorf("a refused forward is listed: %+v", c.Forwards())
	}

	// Closing ends the listener and its open connections.
	if err := c.CloseForward(f.Local); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(buf); err == nil {
		t.Error("the open connection outlived its forward")
	}
	if _, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(f.Local), time.Second); err == nil {
		t.Error("the closed forward still listens")
	}
	if err := c.CloseForward(f.Local); err == nil {
		t.Error("closing twice succeeded")
	}
	if list := c.Forwards(); len(list) != 1 || list[0].Local != nf.Local {
		t.Fatalf("forwards after closing one: %+v", list)
	}
	// The source moving elsewhere closes them all, the connection kept.
	c.CloseForwards()
	if _, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(nf.Local), time.Second); err == nil {
		t.Error("a forward outlived CloseForwards")
	}
	if len(c.Forwards()) != 0 {
		t.Errorf("forwards after CloseForwards: %+v", c.Forwards())
	}
	again, err := c.Forward(ctx, ForwardTarget{Host: "localhost", Port: hubPort})
	if err != nil {
		t.Fatal(err)
	}
	// Closing the client (the app quits) ends the rest.
	c.Close()
	if _, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(again.Local), time.Second); err == nil {
		t.Error("a forward outlived its client")
	}
}

// The Hub refuses a low port unless it lists it, and refuses devices
// with less than full permission whatever they ask for.
func TestForwardPolicyOnTheHub(t *testing.T) {
	e := newEnv(t)
	port := echoServer(t, "hub")
	var dialled []string
	var mu sync.Mutex
	e.srv.HandleStream(ServiceForward, pairing.PermFull, ForwardService(ForwardOptions{
		AllowPorts: []int{443},
		// Low ports cannot be listened on in a test: 443 goes to the echo.
		Dial: func(ctx context.Context, addr string) (net.Conn, error) {
			mu.Lock()
			dialled = append(dialled, addr)
			mu.Unlock()
			var d net.Dialer
			return d.DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(port))
		},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	full := connect(t, dev, store, rec, relay.RouteLAN, nil)
	if _, err := full.Forward(ctx, ForwardTarget{Host: "127.0.0.1", Port: 80}); err == nil || !strings.Contains(err.Error(), "below 1024") {
		t.Fatalf("port 80, not listed: %v", err)
	}
	f, err := full.Forward(ctx, ForwardTarget{Host: "127.0.0.1", Port: 443})
	if err != nil {
		t.Fatalf("port 443, listed: %v", err)
	}
	if got, err := say(t, f.Local, "tls"); err != nil || got != "hub:tls" {
		t.Fatalf("through the listed low port: %q %v", got, err)
	}
	// A node's port on a Hub that cannot reach nodes' ports.
	if _, err := full.Forward(ctx, ForwardTarget{Node: "gpu", Host: "127.0.0.1", Port: 3000}); err == nil || !strings.Contains(err.Error(), "nodes") {
		t.Fatalf("node forward without DialNode: %v", err)
	}
	// A device that skips the client's own check is refused by the Hub:
	// the stream is reset before anything is dialled.
	mu.Lock()
	before := len(dialled)
	mu.Unlock()
	for _, bad := range []ForwardTarget{{Host: "10.1.2.3", Port: 3000}, {Host: "127.0.0.1", Port: 22}, {Host: "localhost.evil.example", Port: 3000}} {
		if _, err := full.openForward(ctx, bad, false); err == nil {
			t.Errorf("the hub connected to %s", bad)
		}
	}
	mu.Lock()
	if len(dialled) != before {
		t.Errorf("the hub dialled for a refused forward: %v", dialled[before:])
	}
	mu.Unlock()

	for _, perm := range []pairing.Perm{pairing.PermView, pairing.PermApprove} {
		dev, store, rec := e.pair(t, perm, relay.RouteLAN)
		c := connect(t, dev, store, rec, relay.RouteLAN, nil)
		if _, err := c.Forward(ctx, ForwardTarget{Host: "127.0.0.1", Port: port}); err == nil || !strings.Contains(err.Error(), "full permission") {
			t.Errorf("%s device: %v", perm, err)
		}
		if _, err := c.openForward(ctx, ForwardTarget{Host: "127.0.0.1", Port: port}, false); err == nil {
			t.Errorf("%s device opened a forward stream", perm)
		}
		if len(c.Forwards()) != 0 {
			t.Errorf("%s device has forwards: %+v", perm, c.Forwards())
		}
	}
}

// A Hub from before port forwarding says so, instead of a bare reset.
func TestForwardOlderHub(t *testing.T) {
	e := newEnv(t) // no forward service registered
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Forward(ctx, ForwardTarget{Host: "127.0.0.1", Port: 3000}); !errors.Is(err, ErrNoForward) {
		t.Fatalf("want ErrNoForward, got %v", err)
	}
	if len(c.Forwards()) != 0 {
		t.Fatalf("forwards %+v", c.Forwards())
	}
}

// On the Hub machine itself its own ports need no forward.
func TestForwardLocalClient(t *testing.T) {
	c := Local(LocalOptions{})
	if _, err := c.Forward(context.Background(), ForwardTarget{Host: "127.0.0.1", Port: 3000}); err == nil || !strings.Contains(err.Error(), "this machine") {
		t.Fatalf("local forward of a local port: %v", err)
	}
	if _, err := c.Forward(context.Background(), ForwardTarget{Node: "gpu", Host: "192.168.0.9", Port: 3000}); err == nil || !strings.Contains(err.Error(), "localhost") {
		t.Fatalf("local forward to another host: %v", err)
	}
}

// DialForward: one connection to a port of the Hub's machine, under the
// forwarding policy, with no listener on this side.
func TestDialForward(t *testing.T) {
	e := newEnv(t)
	port := echoServer(t, "hub")
	e.srv.HandleStream(ServiceForward, pairing.PermFull, ForwardService(ForwardOptions{}))
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := c.DialForward(ctx, ForwardTarget{Port: port})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(conn, "ping")
	buf := make([]byte, 64)
	if n, err := conn.Read(buf); err != nil || string(buf[:n]) != "hub:ping" {
		t.Fatalf("through DialForward: %q %v", buf[:n], err)
	}
	if len(c.Forwards()) != 0 {
		t.Errorf("DialForward left a forward: %+v", c.Forwards())
	}
	// The connection outlives the context it was made with (a node's link
	// to the Hub is made with a deadline, then lasts).
	short, stop := context.WithTimeout(ctx, 10*time.Second)
	long, err := c.DialForward(short, ForwardTarget{Port: port})
	stop()
	if err != nil {
		t.Fatal(err)
	}
	defer long.Close()
	_ = long.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(long, "later")
	if n, err := long.Read(buf); err != nil || string(buf[:n]) != "hub:later" {
		t.Fatalf("after its context ended: %q %v", buf[:n], err)
	}
	if _, err := c.DialForward(ctx, ForwardTarget{Host: "10.0.0.5", Port: port}); err == nil || !strings.Contains(err.Error(), "localhost") {
		t.Errorf("another host: %v", err)
	}
	if _, err := c.DialForward(ctx, ForwardTarget{Port: 22}); err == nil || !strings.Contains(err.Error(), "below 1024") {
		t.Errorf("a low port: %v", err)
	}
}
