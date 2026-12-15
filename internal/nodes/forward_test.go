package nodes

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"paddock/internal/nodes/sshtest"
	"paddock/internal/remote"
)

// echoPort listens on loopback and answers what it reads, prefixed.
func echoPort(t *testing.T) int {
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
				buf := make([]byte, 1024)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						c.Write(append([]byte("echo:"), buf[:n]...))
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

func roundTrip(t *testing.T, c net.Conn, msg string) string {
	t.Helper()
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, msg); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1024)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(buf[:n])
}

// tunnels checks the Hub's connections to a loopback port of node name:
// directly, through the agentd route, and as a forward of the Hub
// machine's own desktop (remote.Local).
func tunnels(t *testing.T, hub *hubEnv, name string) {
	t.Helper()
	port := echoPort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	c, err := hub.h.DialLoopback(ctx, name, "localhost", port)
	if err != nil {
		t.Fatal(err)
	}
	if got := roundTrip(t, c, "a"); got != "echo:a" {
		t.Fatalf("DialLoopback: %q", got)
	}
	for host, want := range map[string]string{"192.168.1.20": "localhost", "example.com": "localhost", "0.0.0.0": "localhost"} {
		if _, err := hub.h.DialLoopback(ctx, name, host, port); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("DialLoopback to %s: %v", host, err)
		}
	}
	if _, err := hub.h.DialLoopback(ctx, name, "127.0.0.1", 0); err == nil {
		t.Error("port 0 dialled")
	}
	if _, err := hub.h.DialLoopback(ctx, "nope", "127.0.0.1", port); err == nil || !strings.Contains(err.Error(), "no node") {
		t.Errorf("unknown node: %v", err)
	}
	// Nothing listens there: the failure comes back, not a dead connection.
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := closed.Addr().(*net.TCPAddr).Port
	closed.Close()
	if c, err := hub.h.DialLoopback(ctx, name, "127.0.0.1", dead); err == nil {
		c.Close()
		t.Error("connected to a port nothing listens on")
	}

	api := httptest.NewServer(hub.m.Handler())
	defer api.Close()
	addr := strings.TrimPrefix(api.URL, "http://")
	c, err = remote.DialNodeTunnel(ctx, addr, remote.ForwardTarget{Node: name, Host: "127.0.0.1", Port: port})
	if err != nil {
		t.Fatal(err)
	}
	if got := roundTrip(t, c, "b"); got != "echo:b" {
		t.Fatalf("the tunnel route: %q", got)
	}
	if _, err := remote.DialNodeTunnel(ctx, addr, remote.ForwardTarget{Node: name, Host: "10.0.0.1", Port: port}); err == nil || !strings.Contains(err.Error(), "localhost") {
		t.Errorf("the tunnel route to another host: %v", err)
	}
	if _, err := remote.DialNodeTunnel(ctx, addr, remote.ForwardTarget{Node: "nope", Host: "127.0.0.1", Port: port}); err == nil || !strings.Contains(err.Error(), "no node") {
		t.Errorf("the tunnel route to an unknown node: %v", err)
	}
	// Without the upgrade it is no tunnel.
	res, err := http.Post(api.URL+"/v1/nodes/"+name+"/tunnel?port="+strconv.Itoa(port), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode < 400 {
		t.Errorf("a plain POST to the tunnel: %s", res.Status)
	}

	// The Hub machine's own desktop: a listener here, to the node's port.
	local := remote.Local(remote.LocalOptions{Agentd: addr})
	defer local.Close()
	f, err := local.Forward(ctx, remote.ForwardTarget{Node: name, Host: "127.0.0.1", Port: port})
	if err != nil {
		t.Fatal(err)
	}
	lc, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(f.Local))
	if err != nil {
		t.Fatal(err)
	}
	if got := roundTrip(t, lc, "c"); got != "echo:c" {
		t.Fatalf("the local forward: %q", got)
	}
}

func TestTunnelToSSHNode(t *testing.T) {
	node := startNode(t)
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	dir := sshSetup(t, "Work-Station", srv, priv)
	hub := startHub(t, dir, node.port())
	_, err = hub.h.AddSSHPassword(context.Background(), "Work-Station", "", "", "")
	var uh *UnknownHostError
	if !errors.As(err, &uh) {
		t.Fatalf("want unknown host first: %v", err)
	}
	if _, err := hub.h.AddSSHPassword(context.Background(), "Work-Station", "", uh.Fingerprint, ""); err != nil {
		t.Fatal(err)
	}
	tunnels(t, hub, "work-station")
}

func TestTunnelToDialInNode(t *testing.T) {
	node := startNode(t)
	hub := startHub(t, t.TempDir(), 0)
	ln, err := hub.h.ListenNodes("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	code, _, err := hub.h.Invite("")
	if err != nil {
		t.Fatal(err)
	}
	jc, err := Join(ctx, node.home, ln.Addr().String(), code, "Lab Box")
	if err != nil {
		t.Fatal(err)
	}
	go node.n.RunDialIn(ctx, jc)
	waitFor(t, "dial-in node online", func() bool {
		n := hub.h.node("lab-box")
		return n != nil && n.status().Status == StatusOnline
	})
	tunnels(t, hub, "lab-box")

	// An offline node says so.
	cancel()
	waitFor(t, "dial-in node offline", func() bool { return hub.h.node("lab-box").status().Status != StatusOnline })
	if _, err := hub.h.DialLoopback(context.Background(), "lab-box", "127.0.0.1", 3000); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("offline node: %v", err)
	}
}
