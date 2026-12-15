package nodes

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/agentd"
)

// A node in process (the desktop app's "Also run agents on this
// computer"): it joins with a code through its dialer, comes online,
// starts again from its saved join without a code, goes offline when
// closed, and is told to shut down when the Hub removes it with stop.
func TestLocalNode(t *testing.T) {
	hub := startHub(t, t.TempDir(), 0)
	ln, err := hub.h.ListenNodes("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	// The address the node is given is not dialled: its dialer reaches the
	// Hub (the app's goes over its device link).
	var dials atomic.Int32
	dial := func(ctx context.Context, addr string) (net.Conn, error) {
		dials.Add(1)
		if addr != "hub.invalid:3538" {
			t.Errorf("dialled %q", addr)
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", ln.Addr().String())
	}
	home := settledDir(t)
	set := func(o *agentd.Options) { o.Registry = fakeRegistry(t, home) }
	ctx := context.Background()
	if _, err := StartLocal(ctx, LocalOptions{Home: home, Hub: "hub.invalid", Dial: dial, Agentd: set}); err == nil {
		t.Fatal("started without joining or a code")
	}
	code, _, err := hub.h.Invite("")
	if err != nil {
		t.Fatal(err)
	}
	l, err := StartLocal(ctx, LocalOptions{Home: home, Hub: "hub.invalid", Code: code, Name: "My Desk", Dial: dial, Agentd: set})
	if err != nil {
		t.Fatal(err)
	}
	// ConnChanged tells of the connection (the app's watcher waits on it).
	for changed := l.ConnChanged(); !l.Connected(); changed = l.ConnChanged() {
		select {
		case <-changed:
		case <-time.After(10 * time.Second):
			t.Fatal("ConnChanged told of no connection")
		}
	}
	if l.Join.Name != "my-desk" {
		t.Fatalf("joined as %q", l.Join.Name)
	}
	online := func() bool {
		n := hub.h.node("my-desk")
		return n != nil && n.status().Status == StatusOnline
	}
	waitFor(t, "the node online", func() bool { return online() && l.Connected() })
	dropped := l.ConnChanged()
	l.Close()
	waitFor(t, "the node offline", func() bool { return !online() })
	select {
	case <-dropped:
	case <-time.After(10 * time.Second):
		t.Fatal("ConnChanged told of no drop")
	}
	select {
	case <-l.Stopped():
	default:
		t.Fatal("not Stopped after Close")
	}

	// Again at the next launch: node.json, no code.
	l, err = StartLocal(ctx, LocalOptions{Home: home, Hub: "hub.invalid", Dial: dial, Agentd: set})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	waitFor(t, "the node online again", online)
	if dials.Load() < 3 {
		t.Errorf("%d dials", dials.Load())
	}
	// Turned off: the Hub forgets it and tells it to stop.
	if err := hub.h.Remove(ctx, "my-desk", true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the shutdown", func() bool {
		select {
		case <-l.Done():
			return true
		default:
			return false
		}
	})
	if hub.h.node("my-desk") != nil {
		t.Fatal("still a node of the Hub")
	}
}

// GET /v1/nodes/invite says whether, and on which port, machines join;
// the invite itself carries the port too.
func TestInviteRoute(t *testing.T) {
	hub := startHub(t, t.TempDir(), 0)
	api := httptest.NewServer(hub.m.Handler())
	defer api.Close()
	type where struct {
		Code   string `json:"code"`
		Listen string `json:"listen"`
		Port   int    `json:"port"`
	}
	call := func(method string) where {
		t.Helper()
		req, _ := http.NewRequest(method, api.URL+"/v1/nodes/invite", strings.NewReader(`{"name":"desk"}`))
		res, err := api.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var w where
		if err := json.NewDecoder(res.Body).Decode(&w); err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %d %v", method, res.StatusCode, err)
		}
		return w
	}
	if w := call("GET"); w.Port != 0 || w.Listen != "" {
		t.Fatalf("no dial-in listener yet: %+v", w)
	}
	ln, err := hub.h.ListenNodes("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if w := call("GET"); w.Port != port || w.Code != "" {
		t.Fatalf("where machines join: %+v, want port %d and no code", w, port)
	}
	if w := call("POST"); w.Port != port || w.Code == "" {
		t.Fatalf("an invite: %+v", w)
	}
}
