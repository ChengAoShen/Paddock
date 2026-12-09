//go:build !ios && !android

package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/internal/hubserve"
	"paddock/internal/pairing"
)

// A Hub that disappears never freezes the app joined to it: with the Hub
// gone in each of the ways a real one goes (its process gone: connection
// refused; its machine asleep: nothing answers; a Hub that takes the
// connection and never says a word), every frame of Settings and Devices
// returns at once, the app connected to it before or starting while it
// is gone. The owner's 0.0.6 froze on Settings › Devices: the page asked
// for the forwarded ports under the device link's lock, which the link
// held for as long as it tried to reach the Hub.
func TestNoFreezeHubGone(t *testing.T) {
	for _, way := range []string{"refused", "blackhole", "silent"} {
		for _, start := range []string{"was connected", "starts while gone"} {
			t.Run(way+"/"+start, func(t *testing.T) { hubGone(t, way, start == "was connected") })
		}
	}
}

func hubGone(t *testing.T, way string, connected bool) {
	appTestHome(t)
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true

	// The Hub on another machine, paired with this one with full
	// permission, as the app's Devices page pairs.
	hubHome := t.TempDir()
	h, err := hubserve.Start(context.Background(), hubserve.Options{Home: hubHome, Listen: "127.0.0.1:0",
		Agentd: answeringAgentd(t), Gateway: "127.0.0.1:1", Owner: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	hub, err := pairing.LoadOrCreateHub(hubHome)
	if err != nil {
		t.Fatal(err)
	}
	off, err := pairing.OpenRegistry(hubHome).CreateOffer(hub, pairing.OfferOptions{Perm: pairing.PermFull, Addrs: h.Addrs()})
	if err != nil {
		t.Fatal(err)
	}
	oldDir := link.dir
	link.dir = t.TempDir()
	t.Cleanup(func() {
		link.close()
		link.dir = oldDir
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rec, err := link.pair(ctx, off.URL(), false)
	if err != nil && strings.Contains(err.Error(), "reset by peer") {
		rec, err = link.pair(ctx, off.URL(), false) // a loopback reset, now and then
	}
	if err != nil {
		t.Fatal(err)
	}
	oldSettings := settings.get()
	t.Cleanup(func() { settings.update(func(s *Settings) { *s = oldSettings }) })
	settings.update(func(s *Settings) { s.Source, s.Hub = "hub", rec.ID })

	// Where the Hub was is now: its port closed, an address that drops
	// every packet, or a listener that takes connections and says nothing.
	gone := func() {
		h.Close()
		var addr string
		switch way {
		case "refused":
			return
		case "blackhole":
			addr = "192.0.2.1:3537" // TEST-NET-1: nothing answers there
		case "silent":
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			held := make(chan net.Conn, 64)
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					held <- c
				}
			}()
			t.Cleanup(func() {
				ln.Close()
				for len(held) > 0 {
					(<-held).Close()
				}
			})
			addr = ln.Addr().String()
		}
		if err := link.hubs().Update(rec.ID, func(r *pairing.HubRecord) { r.Addrs = []string{addr} }); err != nil {
			t.Fatal(err)
		}
	}

	t.Cleanup(func() { settings.update(func(s *Settings) { s.Source = "mock" }); data.use("mock") })
	warmUp(t)

	// The app as the window runs it: reads in the background, their
	// results applied between frames.
	if connected {
		data.use("hub")
	}
	a := nui.New(nuiBackend{}, nui.Options{Start: "/settings"})
	t.Cleanup(a.Close)
	queue := make(chan func(), 4096)
	a.Attach(func(fn func()) { queue <- fn })
	tt := ui.NewTester(a.View, 1440, 1000)

	const budget = 100 * time.Millisecond
	frame := func(what string) {
		t.Helper()
		done := make(chan time.Duration, 1)
		go func() {
			start := time.Now()
			for drained := false; !drained; {
				select {
				case fn := <-queue:
					fn()
				default:
					drained = true
				}
			}
			tt.Frame()
			done <- time.Since(start)
		}()
		select {
		case <-done:
			return
		case <-time.After(budget):
		}
		// Where the frame waits, while it waits.
		stuck := frameStack()
		select {
		case d := <-done:
			t.Fatalf("%s: a frame took %v; it waited in:\n%s", what, d.Round(time.Millisecond), stuck)
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: a frame did not return in 5s; it waits in:\n%s", what, frameStack())
		}
	}
	// framesUntil draws frames until ok, as a window does while it is up.
	framesUntil := func(what string, d time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(d); !ok(); {
			if time.Now().After(end) {
				t.Fatalf("timed out waiting for %s", what)
			}
			frame(what)
			time.Sleep(15 * time.Millisecond)
		}
	}
	if connected {
		framesUntil("the Hub to answer", 15*time.Second, func() bool { w := a.Workspace(); return w != nil && w.Hub.Online })
		gone()
	} else {
		gone()
		data.use("hub")
		framesUntil("the first read", 45*time.Second, func() bool { return a.Workspace() != nil })
	}
	run := func(path string, d time.Duration) {
		t.Helper()
		a.Go(path)
		for i, end := 0, time.Now().Add(d); time.Now().Before(end); i++ {
			if i%20 == 0 {
				// Something asks the Hub now and then, as the app's
				// conversations and notifications do.
				data.refreshSoon()
			}
			frame(path)
			if t.Failed() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
	run("/settings", time.Second)
	run("/devices", time.Second)
	run("/devices?area=machines", 3*time.Second)

	// What it shows: the line that names the Hub it cannot reach.
	framesUntil("the Hub to be called unreachable", 45*time.Second, a.HubUnreachable)
	frame("devices")
	if !tt.HasText("Cannot reach " + hub.Name) {
		t.Errorf("no line names the Hub; the page says %q", tt.Texts())
	}
}

// answeringAgentd is an agentd with no sessions, enough for the workspace
// to call the Hub online.
func answeringAgentd(t *testing.T) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/agents":
			w.Write([]byte(`[{"id":"claude","name":"Claude Code","installed":true}]`))
		case "/v1/sessions", "/v1/approvals", "/v1/nodes":
			w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return strings.TrimPrefix(s.URL, "http://")
}

// frameStack is the stack of the goroutine drawing a frame.
func frameStack() string {
	buf := make([]byte, 8<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "(*Tester).Frame") {
			out = append(out, g)
		}
	}
	return strings.Join(out, "\n\n")
}

// warmUp draws Settings and Devices once on the sample, so that fonts and
// first layouts are not counted against the frames measured.
func warmUp(t *testing.T) {
	b := nui.NewSourceBackend(client.NewMock(true), nui.Platform{Sample: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	defer a.Close()
	tt := ui.NewTester(a.View, 1440, 1000)
	for _, p := range []string{"/settings", "/devices", "/devices?area=machines", "/settings"} {
		a.Go(p)
		tt.Frame()
		tt.Frame()
	}
}
