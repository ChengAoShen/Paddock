package remote

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/mux"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/relay/relaytest"
)

type env struct {
	hub    *pairing.Hub
	reg    *pairing.Registry
	srv    *Server
	lan    *relay.LANListener
	rl     *relaytest.Server
	link   *relay.HubLink
	agentd *httptest.Server
	ctx    context.Context
	posts  []string
	mu     sync.Mutex
}

// envWatchEvery is the Hub's WatchEvery in newEnv.
var envWatchEvery = 50 * time.Millisecond

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	e := &env{reg: pairing.OpenRegistry(dir)}
	e.hub, _ = pairing.LoadOrCreateHub(dir)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e.ctx = ctx

	// A stand-in agentd that insists on loopback Host and no Origin, as
	// the real one does.
	e.agentd = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "127.0.0.1") || r.Header.Get("Origin") != "" {
			http.Error(w, "local only", http.StatusForbidden)
			return
		}
		switch {
		case r.URL.Path == "/v1/agents":
			w.Write([]byte(`[{"id":"claude"}]`))
		case strings.HasSuffix(r.URL.Path, "/events"):
			w.Header().Set("Content-Type", "text/event-stream")
			for i := 0; i < 3; i++ {
				io.WriteString(w, "data: event\n\n")
				w.(http.Flusher).Flush()
				time.Sleep(10 * time.Millisecond)
			}
		case r.Method == http.MethodPost:
			e.mu.Lock()
			e.posts = append(e.posts, r.URL.Path)
			e.mu.Unlock()
			w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(e.agentd.Close)

	e.rl = relaytest.New()
	t.Cleanup(e.rl.Close)
	var err error
	e.lan, err = relay.ListenLAN("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e.srv = NewServer(ServerOptions{Hub: e.hub, Registry: e.reg, Relay: e.rl.URL(), WatchEvery: envWatchEvery,
		Addrs: func() []string { return []string{e.lan.Addr().String()} }})
	t.Cleanup(func() { e.srv.Close() })
	e.srv.Proxy(ServiceAgentd, strings.TrimPrefix(e.agentd.URL, "http://"), AgentdPolicy)
	e.srv.HandleStream("echo", pairing.PermFull, func(st *mux.Stream, _ *pairing.PairedDevice) {
		io.Copy(st, st)
		st.Close()
	})
	e.link, _ = relay.NewHubLink(relay.HubOptions{Relay: e.rl.URL(), HubID: e.hub.ID(),
		Token: func() string { return e.hub.IssueToken("hub", pairing.HubTokenTTL) }})
	// The Hub's loops end before the temp dir is removed: Watch reads the
	// registry (and makes its lock file) every 50ms, and a write after
	// RemoveAll began failed the test ("directory not empty").
	var loops sync.WaitGroup
	loops.Go(func() { e.srv.ServeLAN(ctx, e.lan) })
	loops.Go(func() { e.link.Run(ctx) })
	loops.Go(func() { e.srv.ServeRelay(ctx, e.link) })
	loops.Go(func() { e.srv.Watch(ctx) })
	t.Cleanup(func() { cancel(); loops.Wait(); e.srv.Close() })
	deadline := time.Now().Add(5 * time.Second)
	for !e.link.Online() {
		if time.Now().After(deadline) {
			t.Fatal("hub link never came up")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return e
}

func (e *env) offer(t *testing.T, perm pairing.Perm) *pairing.Offer {
	t.Helper()
	off, err := e.reg.CreateOffer(e.hub, pairing.OfferOptions{Perm: perm, Addrs: []string{e.lan.Addr().String()}, Relay: e.rl.URL()})
	if err != nil {
		t.Fatal(err)
	}
	return off
}

func (e *env) pair(t *testing.T, perm pairing.Perm, only relay.Route) (*pairing.Device, *pairing.Hubs, *pairing.HubRecord) {
	t.Helper()
	dir := t.TempDir()
	dev, _ := pairing.LoadOrCreateDevice(dir)
	store := pairing.OpenHubs(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rec, err := Pair(ctx, PairOptions{Device: dev, Offer: e.offer(t, perm).URL(), Name: "Test Phone", Platform: "ios", Store: store, Only: []relay.Route{only}})
	if err != nil {
		t.Fatal(err)
	}
	return dev, store, rec
}

func connect(t *testing.T, dev *pairing.Device, store *pairing.Hubs, rec *pairing.HubRecord, only relay.Route, onMsg func(Message)) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Connect(ctx, ClientOptions{Device: dev, Hub: *rec, Store: store, Only: []relay.Route{only}, OnMessage: onMsg})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func exercise(t *testing.T, e *env, c *Client) {
	t.Helper()
	// Generous: a loaded machine (the whole suite at once) is slow, not hung.
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var agents []map[string]string
	if err := c.Get(ctx, "http://agentd/v1/agents", &agents); err != nil || agents[0]["id"] != "claude" {
		t.Fatalf("agents: %v %v", agents, err)
	}
	// SSE passes through the proxy and the mux.
	resp, err := c.HTTPClient().Get("http://agentd/v1/sessions/s1/events")
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	n := 0
	for sc.Scan() {
		if sc.Text() == "data: event" {
			n++
		}
	}
	resp.Body.Close()
	if n != 3 {
		t.Fatalf("got %d events", n)
	}
	var who struct {
		Device pairing.PairedDevice `json:"device"`
	}
	if err := c.Get(ctx, "http://hub/v1/whoami", &who); err != nil || who.Device.Name != "Test Phone" {
		t.Fatalf("whoami %+v %v", who, err)
	}
}

func TestPairAndUseOverLAN(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermApprove, relay.RouteLAN)
	if rec.Perm != pairing.PermApprove || rec.RelayToken == "" || rec.DeviceID != dev.ID() {
		t.Fatalf("record %+v", rec)
	}
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	if c.Route() != relay.RouteLAN || c.Perm() != pairing.PermApprove {
		t.Fatalf("route %s perm %s", c.Route(), c.Perm())
	}
	exercise(t, e, c)
	ctx := context.Background()
	// Approve permission: answering an approval is allowed...
	if err := c.Send(ctx, "POST", "http://agentd/v1/approvals/a1", map[string]string{"decision": "allow_once"}, nil); err != nil {
		t.Fatal(err)
	}
	// ...starting a task is not, nor raw streams.
	var se *StatusError
	if err := c.Send(ctx, "POST", "http://agentd/v1/sessions", map[string]string{}, nil); !errors.As(err, &se) || se.Code != 403 {
		t.Fatalf("create session with approve perm: %v", err)
	}
	st, err := c.Dial(ctx, "echo")
	if err == nil {
		_, err = st.Read(make([]byte, 1))
	}
	if err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("echo with approve perm: %v", err)
	}
	e.mu.Lock()
	posts := append([]string(nil), e.posts...)
	e.mu.Unlock()
	if len(posts) != 1 || posts[0] != "/v1/approvals/a1" {
		t.Fatalf("posts %v", posts)
	}
	// Raising the permission takes effect on the open session.
	e.reg.SetPerm(dev.ID(), pairing.PermFull)
	time.Sleep(200 * time.Millisecond)
	if err := c.Send(ctx, "POST", "http://agentd/v1/sessions", map[string]string{}, nil); err != nil {
		t.Fatalf("after upgrade: %v", err)
	}
}

// A connected device is online in the Hub's list however long ago it
// connected; its last_seen is kept fresh while connected and written
// when it leaves.
func TestDevicesOnlineWhileConnected(t *testing.T) {
	old := TouchEvery
	TouchEvery = 50 * time.Millisecond
	defer func() { TouchEvery = old }()
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	other, _, _ := e.pair(t, pairing.PermView, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	// as if it connected long ago
	e.reg.Touch(dev.ID(), "lan")
	first, _ := e.reg.Device(dev.ID())
	time.Sleep(200 * time.Millisecond)
	if d, _ := e.reg.Device(dev.ID()); !d.LastSeen.After(first.LastSeen) {
		t.Fatalf("last_seen not refreshed while connected: %v then %v", first.LastSeen, d.LastSeen)
	}
	ds, err := c.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]pairing.PairedDevice{}
	for _, d := range ds {
		seen[d.ID] = d
	}
	if me := seen[dev.ID()]; !me.Online || me.LastRoute != "lan" || time.Since(me.LastSeen) > time.Second {
		t.Fatalf("the asking device: %+v", me)
	}
	if o := seen[other.ID()]; o.Online {
		t.Fatalf("a device not connected is online: %+v", o)
	}
	// Online is never stored.
	if d, _ := e.reg.Device(dev.ID()); d.Online {
		t.Fatal("online stored in the registry")
	}
	c.Close()
	time.Sleep(200 * time.Millisecond)
	if d, _ := e.reg.Device(dev.ID()); time.Since(d.LastSeen) > time.Second {
		t.Fatalf("last_seen not written on leaving: %v", d.LastSeen)
	}
	if list, _ := e.srv.DevicesNow(); len(list) != 2 || list[0].Online || list[1].Online {
		t.Fatalf("after leaving: %+v", list)
	}
}

// Through the link, the gateway refuses with a code and a reason, and a
// request it serves carries which device made it.
func TestGatewayRefusalOverLink(t *testing.T) {
	e := newEnv(t)
	var by []string
	var mu sync.Mutex
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		by = append(by, r.Header.Get("X-Paddock-Device-Name"))
		mu.Unlock()
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(gw.Close)
	e.srv.Proxy(ServiceGateway, strings.TrimPrefix(gw.URL, "http://"), GatewayPolicy)
	dev, store, rec := e.pair(t, pairing.PermApprove, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	ctx := context.Background()
	refused := func(method, path, code string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, method, "http://gateway"+path, strings.NewReader(`{}`))
		res, err := c.HTTPClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 403 || res.Header.Get(RefusalHeader) != code || !strings.HasPrefix(string(b), "refused: ") {
			t.Fatalf("%s %s: %d %q %q", method, path, res.StatusCode, res.Header.Get(RefusalHeader), b)
		}
	}
	refused("POST", "/paddock/providers", "needs_full")
	refused("POST", "/v1/messages", RefusedHubOnly)
	e.reg.SetPerm(dev.ID(), pairing.PermFull)
	time.Sleep(200 * time.Millisecond)
	refused("POST", "/v1/messages", RefusedHubOnly)
	if err := c.Send(ctx, "POST", "http://gateway/paddock/providers", map[string]string{}, nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(by) != 1 || by[0] != "Test+Phone" {
		t.Fatalf("served %q", by)
	}
}

func TestPairAndUseOverRelay(t *testing.T) {
	e := newEnv(t)
	// The relay must only ever see ciphertext: watch every frame for
	// anything the hub or device sends in the clear.
	var leaked sync.Map
	e.rl.DropFrames = func(_ bool, p []byte) bool {
		for _, secret := range []string{"claude", "Test Phone", "data: event", "ls -la", "approval waiting"} {
			if strings.Contains(string(p), secret) {
				leaked.Store(secret, true)
			}
		}
		return false
	}
	defer leaked.Range(func(k, _ any) bool { t.Errorf("relay saw plaintext %q", k); return true })
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	got := make(chan Message, 8)
	c := connect(t, dev, store, rec, relay.RouteRelay, func(m Message) { got <- m })
	if c.Route() != relay.RouteRelay {
		t.Fatalf("route %s", c.Route())
	}
	exercise(t, e, c)
	// Raw stream: a terminal-style byte stream.
	st, err := c.Dial(context.Background(), "echo")
	if err != nil {
		t.Fatal(err)
	}
	payload := strings.Repeat("ls -la\n", 20000)
	go func() { io.WriteString(st, payload); st.(interface{ CloseWrite() error }).CloseWrite() }()
	b, err := io.ReadAll(st)
	if err != nil || string(b) != payload {
		t.Fatalf("echo %d bytes: %v", len(b), err)
	}
	// In-app notification to the connected device.
	n, err := e.srv.Notify(context.Background(), Notification{Title: "Paddock", Body: "1 approval waiting", Need: pairing.PermApprove})
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	timeout := time.After(5 * time.Second)
	for {
		select {
		case m := <-got:
			if m.T == "notify" {
				if m.Body != "1 approval waiting" {
					t.Fatal(m)
				}
				return
			}
		case <-timeout:
			t.Fatal("no notification")
		}
	}
}

func TestPushToOfflineDevice(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermApprove, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	if err := c.RegisterPush(context.Background(), pairing.PushTarget{Platform: "apns", Token: "tok123"}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	time.Sleep(100 * time.Millisecond)
	n, err := e.srv.Notify(context.Background(), Notification{Title: "Paddock", Body: "2 approvals waiting", Badge: 2, Collapse: "approvals"})
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if len(e.rl.Pushes) != 1 || !strings.Contains(string(e.rl.Pushes[0]), "tok123") || !strings.Contains(string(e.rl.Pushes[0]), "2 approvals waiting") {
		t.Fatalf("pushes %s", e.rl.Pushes)
	}
}

func TestRevokeClosesSessionAndRefusesReconnect(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	c := connect(t, dev, store, rec, relay.RouteRelay, nil)
	if err := e.reg.Revoke(dev.ID()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for c.Route() != "" {
		if time.Now().After(deadline) {
			t.Fatal("revoked session still open")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Get(ctx, "http://agentd/v1/agents", nil); err == nil {
		t.Fatal("revoked device reconnected")
	}
	// Over the LAN too (no relay involved): the Hub refuses the handshake.
	r, _ := store.Get("")
	if _, err := Connect(ctx, ClientOptions{Device: dev, Hub: *r, Only: []relay.Route{relay.RouteLAN}}); err == nil {
		t.Fatal("revoked device connected over LAN")
	}
}

// A revocation written in this process, through any Registry of the
// file, reaches the Hub at once: its watch has no tick to wait for
// (WatchEvery an hour), the registry's change signal wakes it.
func TestRevokeHeardWithoutTick(t *testing.T) {
	old := envWatchEvery
	envWatchEvery = time.Hour
	t.Cleanup(func() { envWatchEvery = old })
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	other := pairing.OpenRegistry(filepath.Dir(e.reg.Path())) // the desktop's, say
	if err := other.Revoke(dev.ID()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for c.Route() != "" {
		if time.Now().After(deadline) {
			t.Fatal("revoked session still open")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPairingNeedsTheSecretAndIsOneTime(t *testing.T) {
	e := newEnv(t)
	off := e.offer(t, pairing.PermView)
	dev, _ := pairing.NewDevice("x")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Tamper with the secret: as if someone guessed or half-read the code.
	bad := *off
	bad.Secret = pairing.EncodeKey(make([]byte, 32))
	if _, err := Pair(ctx, PairOptions{Device: dev, Offer: bad.URL(), Only: []relay.Route{relay.RouteLAN}}); err == nil {
		t.Fatal("paired with the wrong secret")
	}
	if list, _ := e.reg.Devices(); len(list) != 0 {
		t.Fatal("device registered without the secret")
	}
	// An unpaired device cannot open a session either.
	if _, err := Connect(ctx, ClientOptions{Device: dev, Hub: pairing.HubRecord{ID: off.HubID, Key: off.HubKey, Addrs: off.Addrs}, Only: []relay.Route{relay.RouteLAN}}); err == nil {
		t.Fatal("unpaired device connected")
	}
	if _, err := Pair(ctx, PairOptions{Device: dev, Offer: off.URL(), Only: []relay.Route{relay.RouteLAN}}); err != nil {
		t.Fatal(err)
	}
	dev2, _ := pairing.NewDevice("y")
	if _, err := Pair(ctx, PairOptions{Device: dev2, Offer: off.URL(), Only: []relay.Route{relay.RouteLAN}}); err == nil {
		t.Fatal("offer used twice")
	}
}

func TestReconnectAfterDrop(t *testing.T) {
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermView, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	for _, si := range e.srv.Sessions() {
		si.session.Close()
	}
	time.Sleep(100 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Get(ctx, "http://agentd/v1/agents", nil); err != nil {
		t.Fatalf("no reconnect: %v", err)
	}
}

func TestLocalClient(t *testing.T) {
	e := newEnv(t)
	c := Local(LocalOptions{Agentd: strings.TrimPrefix(e.agentd.URL, "http://")})
	var agents []map[string]string
	if err := c.Get(context.Background(), "http://agentd/v1/agents", &agents); err != nil || agents[0]["id"] != "claude" {
		t.Fatalf("local get: %v", err)
	}
	if c.Route() != "local" {
		t.Fatal(c.Route())
	}
	if _, err := c.Dial(context.Background(), "nope"); err == nil {
		t.Fatal("unknown local service dialled")
	}
}

// A device that could only reach its Hub through the relay moves to the
// LAN once it can: here the Hub's addresses arrive over the relay session
// (its "addrs" message), and the next probe finds the Hub there.
func TestRelaySessionMovesToLAN(t *testing.T) {
	oldMin, oldDrain := probeMin, probeDrain
	probeMin, probeDrain = 100*time.Millisecond, 200*time.Millisecond
	defer func() { probeMin, probeDrain = oldMin, oldDrain }()
	e := newEnv(t)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	// The device knows no address: only the relay can reach the Hub.
	_ = store.Update(rec.ID, func(h *pairing.HubRecord) { h.Addrs = nil })
	r := *rec
	r.Addrs = nil
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Connect(ctx, ClientOptions{Device: dev, Hub: r, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	deadline := time.Now().Add(8 * time.Second)
	for c.Route() != relay.RouteLAN {
		if time.Now().After(deadline) {
			t.Fatalf("still on %q", c.Route())
		}
		time.Sleep(20 * time.Millisecond)
	}
	before := e.rl.Received()
	if err := c.Get(ctx, "http://agentd/v1/agents", nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(probeDrain + 300*time.Millisecond)
	if err := c.Get(ctx, "http://agentd/v1/agents", nil); err != nil {
		t.Fatal(err)
	}
	// The relay session ended; requests no longer cross the relay (a
	// last CLOSE or ACK may).
	if n := e.rl.Received() - before; n > 6 {
		t.Fatalf("the relay still carried %d messages after the move", n)
	}
}
