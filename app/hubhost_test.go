//go:build !ios && !android

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"paddock/internal/hubserve"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/remote"
)

// hostHub hosts this computer's Hub as the live source does
// (setHubHosting), in the test's home with remote.json settings, serving
// agentdAddr. offline keeps it off the network: the relay it is set to is
// reported (offers carry it) but not dialed.
func hostHub(t *testing.T, home, settingsJSON, agentdAddr string, offline bool) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(home, "remote.json"), []byte(settingsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	old := hubStart
	hubStart = func(ctx context.Context, o hubserve.Options) (*hubserve.Hub, error) {
		want := o.Relay
		o.Agentd, o.Gateway, o.MDNS = agentdAddr, "127.0.0.1:1", false
		if offline {
			o.Relay = ""
		}
		h, err := old(ctx, o)
		if h != nil {
			h.Relay = want
		}
		return h, err
	}
	setHubHosting(true)
	t.Cleanup(func() { stopHubHosting(); hubStart = old })
}

func fakeAgentd(t *testing.T) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/agents":
			w.Write([]byte(`[{"id":"app-hub-agent"}]`))
		case "/v1/approvals":
			w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return strings.TrimPrefix(s.URL, "http://")
}

func appTestHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("PADDOCK_RELAY", "")
	oldPhone := phoneOS
	phoneOS = false
	t.Cleanup(func() { phoneOS = oldPhone })
	return home
}

// pairFromOffer scans a Devices › Pair a device code as a phone would and
// opens a session, through the only route given.
func pairFromOffer(t *testing.T, url string, only relay.Route) (*remote.Client, *pairing.HubRecord) {
	t.Helper()
	dir := t.TempDir()
	dev, _ := pairing.LoadOrCreateDevice(dir)
	store := pairing.OpenHubs(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rec, err := remote.Pair(ctx, remote.PairOptions{Device: dev, Offer: url, Name: "Test Phone", Platform: "ios", Store: store, Only: []relay.Route{only}})
	if err != nil {
		t.Fatalf("pair via %s: %v", only, err)
	}
	c, err := remote.Connect(ctx, remote.ClientOptions{Device: dev, Hub: *rec, Store: store, Only: []relay.Route{only}})
	if err != nil {
		t.Fatalf("connect via %s: %v", only, err)
	}
	t.Cleanup(func() { c.Close() })
	var agents []map[string]string
	if err := c.Get(ctx, "http://agentd/v1/agents", &agents); err != nil || len(agents) != 1 || agents[0]["id"] != "app-hub-agent" {
		t.Fatalf("agents via %s: %v %v", only, agents, err)
	}
	return c, rec
}

func waitUntil(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func pairedState(t *testing.T, id string) (online bool, route string) {
	t.Helper()
	online, route, listed := pairedListed(t, id)
	if !listed {
		t.Fatalf("device %s not listed", id)
	}
	return online, route
}

// pairedListed is pairedState that says whether the device is listed at
// all (a revoked one leaves the list, 0.0.23).
func pairedListed(t *testing.T, id string) (online bool, route string, listed bool) {
	t.Helper()
	ds, err := localPaired(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.ID == "dev:"+id {
			return d.Online, d.Route, true
		}
	}
	return false, "", false
}

// The app hosts the Hub on "This machine": Devices › Pair a device makes
// a code that pairs over the LAN at once, the list shows the device
// online, revoking takes it off the list, and switching the source away stops
// the Hub (releasing hub.lock).
func TestAppHubLAN(t *testing.T) {
	home := appTestHome(t)
	hostHub(t, home, `{"listen":"127.0.0.1:0","relay":"off"}`, fakeAgentd(t), true)
	sh := &Shell{}
	o, err := sh.CreatePairingOffer("approve")
	if err != nil {
		t.Fatal(err)
	}
	off, err := pairing.ParseOffer(o.URL)
	if err != nil {
		t.Fatal(err)
	}
	if off.Relay != "" || len(off.Addrs) != 1 || !strings.HasPrefix(off.Addrs[0], "127.0.0.1:") {
		t.Fatalf("offer relay %q addrs %v", off.Relay, off.Addrs)
	}
	if i, held := hubserve.Holder(home); !held || i.Owner != "the Paddock app" {
		t.Fatalf("hub.lock: %+v %v", i, held)
	}
	_, rec := pairFromOffer(t, o.URL, relay.RouteLAN)
	waitUntil(t, "device online", 5*time.Second, func() bool { on, r := pairedState(t, rec.DeviceID); return on && r == "lan" })

	if err := sh.RevokeDevice("dev:" + rec.DeviceID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "revoked device off the list", time.Second, func() bool { _, _, listed := pairedListed(t, rec.DeviceID); return !listed })

	setHubHosting(false) // the source switched away from This computer
	waitUntil(t, "hub to stop", 5*time.Second, func() bool { _, held := hubserve.Holder(home); return !held })
	if _, err := sh.CreatePairingOffer("approve"); err == nil {
		t.Fatal("an offer with no Hub running")
	}
}

// When a `paddock hub` already hosts this machine's Hub, the app leaves it
// be: its offers point at that Hub, which completes the pairing.
func TestAppHubCoexists(t *testing.T) {
	home := appTestHome(t)
	cli, err := hubserve.Start(context.Background(), hubserve.Options{Home: home, Listen: "127.0.0.1:0", Agentd: fakeAgentd(t),
		Gateway: "127.0.0.1:1", Owner: "paddock hub"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cli.Close)
	hostHub(t, home, `{"listen":"127.0.0.1:0","relay":"off"}`, "127.0.0.1:1", true)
	o, err := (&Shell{}).CreatePairingOffer("view")
	if err != nil {
		t.Fatal(err)
	}
	if cur, busy, _ := hubHosting.running(); cur != nil || busy == nil || busy.Info.Owner != "paddock hub" {
		t.Fatalf("app hub %v, busy %v", cur, busy)
	}
	off, _ := pairing.ParseOffer(o.URL)
	if want := cli.Addrs(); len(off.Addrs) != 1 || off.Addrs[0] != want[0] {
		t.Fatalf("offer addrs %v, the running hub listens on %v", off.Addrs, want)
	}
	pairFromOffer(t, o.URL, relay.RouteLAN)

	// It exits: the app takes over.
	cli.Close()
	waitUntil(t, "the app to host the Hub", 10*time.Second, func() bool {
		cur, _, _ := hubHosting.ready(time.Second)
		return cur != nil
	})
}

// Against the deployed relay (network; PADDOCK_REAL_RELAY=1): the app's
// Hub with the default relay setting puts the relay in its offer, a device
// pairs and connects through the relay alone, and turning the relay off in
// Settings takes effect without a restart. No push target is registered.
func TestAppHubRealRelay(t *testing.T) {
	if os.Getenv("PADDOCK_REAL_RELAY") == "" {
		t.Skip("set PADDOCK_REAL_RELAY=1 to test against the deployed relay")
	}
	home := appTestHome(t)
	hostHub(t, home, `{"listen":"127.0.0.1:0"}`, fakeAgentd(t), false)
	sh := &Shell{}
	o, err := sh.CreatePairingOffer("approve")
	if err != nil {
		t.Fatal(err)
	}
	if o.Relay != relay.DefaultURL {
		t.Fatalf("offer relay %q", o.Relay)
	}
	t.Logf("offer: relay %s, url %s…", o.Relay, o.URL[:40])
	waitUntil(t, "relay link", 20*time.Second, func() bool { cur, _, _ := hubHosting.running(); return cur != nil && cur.RelayOnline() })
	c, rec := pairFromOffer(t, o.URL, relay.RouteRelay)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rtt, err := c.Ping(ctx)
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "device online via relay", 5*time.Second, func() bool { on, r := pairedState(t, rec.DeviceID); return on && r == "relay" })
	t.Logf("device %s connected via %s, ping %s", rec.DeviceID, c.Route(), rtt)

	if err := sh.SetRelayEnabled(false); err != nil {
		t.Fatal(err)
	}
	o2, err := sh.CreatePairingOffer("approve")
	if err != nil {
		t.Fatal(err)
	}
	if cur, _, _ := hubHosting.running(); o2.Relay != "" || cur == nil || cur.Relay != "" || cur.RelayOnline() {
		t.Fatalf("relay turned off: offer %q, hub %+v", o2.Relay, cur)
	}
}

func TestDisabledHubHostWaitsForKick(t *testing.T) {
	appTestHome(t)
	attempted := make(chan struct{}, 1)
	oldStart := hubStart
	hubStart = func(context.Context, hubserve.Options) (*hubserve.Hub, error) {
		attempted <- struct{}{}
		return nil, nil
	}
	defer func() { hubStart = oldStart }()
	synctest.Test(t, func(t *testing.T) {
		h := &hubHost{kick: make(chan struct{}, 1), changed: make(chan struct{})}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go h.run(ctx)
		synctest.Wait()
		passes := h.done
		time.Sleep(2 * hubHostEvery)
		synctest.Wait()
		if h.done != passes {
			t.Fatalf("disabled supervisor ran %d additional passes", h.done-passes)
		}
		h.mu.Lock()
		h.want = true
		h.mu.Unlock()
		h.poke()
		synctest.Wait()
		select {
		case <-attempted:
		default:
			t.Fatal("kick did not immediately attempt to start hosting")
		}
	})
}

// While the Hub runs as configured, the supervisor reads nothing on a
// timer (it read the settings file every 3 s); a Hub another process
// hosts is tried again less and less often.
func TestHubHostIdleNoTimer(t *testing.T) {
	appTestHome(t)
	oldStart := hubStart
	defer func() { hubStart = oldStart }()
	synctest.Test(t, func(t *testing.T) {
		var busy atomic.Bool
		busy.Store(true)
		var starts atomic.Int32
		hubStart = func(context.Context, hubserve.Options) (*hubserve.Hub, error) {
			starts.Add(1)
			if busy.Load() {
				return nil, &hubserve.BusyError{}
			}
			return &hubserve.Hub{}, nil // runs until closed: its Done never closes
		}
		h := &hubHost{want: true, kick: make(chan struct{}, 1), changed: make(chan struct{})}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go h.run(ctx)
		synctest.Wait()
		// Busy: tries at 0, 3, 9, 21 and 45 s, then every 30 s.
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := starts.Load(); n != 5 {
			t.Fatalf("%d tries in a minute while busy, want 5", n)
		}
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if n := starts.Load(); n < 24 || n > 25 {
			t.Fatalf("%d tries in 11 minutes while busy, want one each 30 s after the first minute", n)
		}
		busy.Store(false)
		time.Sleep(hubHostRetryMax)
		synctest.Wait()
		passes := h.passesDone()
		if cur, _, _ := h.running(); cur == nil {
			t.Fatal("not hosting once the other process left")
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := h.passesDone(); n != passes {
			t.Fatalf("%d passes in an idle hour while hosting", n-passes)
		}
		h.mu.Lock()
		h.cur = nil // the zero Hub cannot be closed
		h.mu.Unlock()
		cancel()
	})
}

func (h *hubHost) passesDone() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.done
}
