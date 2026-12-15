package hubserve

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/relay/relaytest"
	"paddock/internal/remote"
)

// stand-in agentd: one agent, and n approvals waiting.
func fakeAgentd(t *testing.T, approvals *atomic.Int32) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/agents":
			w.Write([]byte(`[{"id":"hubserve-agent"}]`))
		case "/v1/attention":
			n := int(approvals.Load())
			var rows []string
			for i := range n {
				rows = append(rows, `{"id":"approval:`+strconv.Itoa(i)+`","kind":"approval","sub_kind":"permission","title":"Edit private.go"}`)
			}
			w.Write([]byte("[" + strings.Join(rows, ",") + "]"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return strings.TrimPrefix(s.URL, "http://")
}

func start(t *testing.T, o Options) *Hub {
	t.Helper()
	h, err := Start(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

func pairAndConnect(t *testing.T, home string, h *Hub, perm pairing.Perm, only relay.Route) (*remote.Client, *pairing.HubRecord, chan remote.Message) {
	t.Helper()
	hub, err := pairing.LoadOrCreateHub(home)
	if err != nil {
		t.Fatal(err)
	}
	off, err := pairing.OpenRegistry(home).CreateOffer(hub, pairing.OfferOptions{Perm: perm, Addrs: h.Addrs(), Relay: h.Relay})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dev, _ := pairing.LoadOrCreateDevice(dir)
	store := pairing.OpenHubs(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rec, err := remote.Pair(ctx, remote.PairOptions{Device: dev, Offer: off.URL(), Name: "Test Phone", Platform: "ios", Store: store, Only: []relay.Route{only}})
	if err != nil {
		t.Fatalf("pair via %s: %v", only, err)
	}
	msgs := make(chan remote.Message, 8)
	c, err := remote.Connect(ctx, remote.ClientOptions{Device: dev, Hub: *rec, Store: store, Only: []relay.Route{only},
		OnMessage: func(m remote.Message) {
			select {
			case msgs <- m:
			default:
			}
		}})
	if err != nil {
		t.Fatalf("connect via %s: %v", only, err)
	}
	t.Cleanup(func() { c.Close() })
	if c.Route() != only {
		t.Fatalf("route %s, want %s", c.Route(), only)
	}
	var agents []map[string]string
	if err := c.Get(ctx, "http://agentd/v1/agents", &agents); err != nil || len(agents) != 1 || agents[0]["id"] != "hubserve-agent" {
		t.Fatalf("agents via %s: %v %v", only, agents, err)
	}
	return c, rec, msgs
}

func waitFor(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A Hub pairs a device over the LAN, serves it agentd, tells it about
// approvals, applies a revoke at once, and holds hub.lock while it runs.
func TestHubLAN(t *testing.T) {
	home := t.TempDir()
	var approvals atomic.Int32
	h := start(t, Options{Home: home, Listen: "127.0.0.1:0", Agentd: fakeAgentd(t, &approvals), Gateway: "127.0.0.1:1",
		Owner: "test", ApprovalsEvery: 50 * time.Millisecond})
	if got := h.Addrs(); len(got) != 1 || !strings.HasPrefix(got[0], "127.0.0.1:") {
		t.Fatalf("addrs %v", got)
	}

	// One Hub per home: a second one is busy, and says who holds it.
	_, err := Start(context.Background(), Options{Home: home, Listen: "127.0.0.1:0"})
	var busy *BusyError
	if !errors.As(err, &busy) || busy.Info.Owner != "test" || busy.Info.PID != os.Getpid() {
		t.Fatalf("second hub: %v", err)
	}
	if i, held := Holder(home); !held || i.Owner != "test" {
		t.Fatalf("holder %+v %v", i, held)
	}

	c, rec, msgs := pairAndConnect(t, home, h, pairing.PermApprove, relay.RouteLAN)
	waitFor(t, "session", 5*time.Second, func() bool { return len(h.Server.Sessions()) == 1 })

	approvals.Store(2)
	timeout := time.After(5 * time.Second)
	for got := false; !got; {
		select {
		case m := <-msgs:
			if m.T != "notify" {
				continue
			}
			if m.Body != "2 approvals waiting" {
				t.Fatalf("notify %+v", m)
			}
			got = true
		case <-timeout:
			t.Fatal("no approvals notification")
		}
	}

	if err := pairing.OpenRegistry(home).Revoke(rec.DeviceID); err != nil {
		t.Fatal(err)
	}
	h.Server.Refresh()
	waitFor(t, "revoked session to close", time.Second, func() bool { return len(h.Server.Sessions()) == 0 })
	_ = c

	h.Close()
	if _, held := Holder(home); held {
		t.Fatal("hub.lock still held after Close")
	}
	h2 := start(t, Options{Home: home, Listen: "127.0.0.1:0", Agentd: "127.0.0.1:1", Gateway: "127.0.0.1:1"})
	if h2.ID != h.ID {
		t.Fatal("the same home must keep its Hub identity")
	}
}

// Through a relay (the in-process stand-in): pairing and the session go
// through it with no LAN route, and approvals reach a device that is not
// connected as a push — unless the notification setting is off.
func TestHubRelayAndPush(t *testing.T) {
	home := t.TempDir()
	rl := relaytest.New()
	t.Cleanup(rl.Close)
	var approvals atomic.Int32
	var notify atomic.Bool
	notify.Store(true)
	h := start(t, Options{Home: home, Listen: "127.0.0.1:0", Relay: rl.URL(), Agentd: fakeAgentd(t, &approvals), Gateway: "127.0.0.1:1",
		ApprovalsEvery: 50 * time.Millisecond, Notify: func(kind string) bool { return notify.Load() }})
	waitFor(t, "relay link", 5*time.Second, h.RelayOnline)

	c, rec, _ := pairAndConnect(t, home, h, pairing.PermApprove, relay.RouteRelay)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.RegisterPush(ctx, pairing.PushTarget{Platform: "apns", Token: "test-token", Topic: "ing.paddock.app", Sandbox: true, PreviewKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", Language: "zh"}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	waitFor(t, "session to end", 5*time.Second, func() bool { return len(h.Server.Sessions()) == 0 })
	d, err := pairing.OpenRegistry(home).Device(rec.DeviceID)
	if err != nil || d.Push == nil {
		t.Fatalf("push target not kept: %+v %v", d, err)
	}

	notify.Store(false)
	approvals.Store(1)
	time.Sleep(300 * time.Millisecond)
	if got := rl.PushLog(); len(got) != 0 {
		t.Fatalf("approvals notifications off, pushed %s", got)
	}
	notify.Store(true)
	approvals.Store(2)
	waitFor(t, "push through the relay", 5*time.Second, func() bool { return len(rl.PushLog()) == 1 })
	if p := string(rl.PushLog()[0]); !strings.Contains(p, "2 approvals waiting") || !strings.Contains(p, "test-token") || !strings.Contains(p, `"preview":"`) || strings.Contains(p, "private.go") {
		t.Fatalf("push %s", p)
	}

	// The other kinds: a kind and a count, no badge, gated by their setting.
	notify.Store(false)
	if n, err := h.Notify(ctx, KindDone, 1); n != 0 || err != nil || len(rl.PushLog()) != 1 {
		t.Fatalf("done notifications off: reached %d, %v, pushes %d", n, err, len(rl.PushLog()))
	}
	notify.Store(true)
	if _, err := h.Notify(ctx, KindDone, 3); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "kind push", 5*time.Second, func() bool { return len(rl.PushLog()) == 2 })
	if p := string(rl.PushLog()[1]); !strings.Contains(p, "3 tasks finished") || !strings.Contains(p, `"kind":"done"`) || strings.Contains(p, `"badge":`) && !strings.Contains(p, `"badge":null`) {
		t.Fatalf("push %s", p)
	}
	if n, _ := h.Notify(ctx, KindApprovals, 1); n != 0 {
		t.Fatal("approvals have their own watcher")
	}
}

func TestPushText(t *testing.T) {
	for _, c := range []struct {
		kind string
		n    int
		want string
	}{
		{KindDone, 1, "1 task finished"}, {KindDone, 2, "2 tasks finished"}, {KindErrors, 1, "1 agent stopped with an error"},
		{KindQuota, 1, "A subscription is nearly used up"}, {KindMentions, 4, "4 new messages for you"}, {KindApprovals, 2, "2 approvals waiting"},
	} {
		if got, _, ok := PushText(c.kind, c.n); !ok || got != c.want {
			t.Errorf("PushText(%s, %d) = %q, want %q", c.kind, c.n, got, c.want)
		}
	}
	if _, _, ok := PushText("secrets", 1); ok {
		t.Error("an unknown kind has no text")
	}
}

// Against the deployed relay (network): PADDOCK_REAL_RELAY=1, or a URL.
// A device pairs and opens a session through the relay alone, the Hub
// listening on loopback only. No push target is registered: nothing is
// sent to any phone.
func TestHubRealRelay(t *testing.T) {
	url := os.Getenv("PADDOCK_REAL_RELAY")
	if url == "" {
		t.Skip("set PADDOCK_REAL_RELAY=1 (or a relay URL) to test against the deployed relay")
	}
	if url == "1" {
		url = relay.DefaultURL
	}
	home := t.TempDir()
	var approvals atomic.Int32
	h := start(t, Options{Home: home, Listen: "127.0.0.1:0", Relay: relay.URL(url), Agentd: fakeAgentd(t, &approvals), Gateway: "127.0.0.1:1"})
	waitFor(t, "relay link", 20*time.Second, h.RelayOnline)
	c, _, _ := pairAndConnect(t, home, h, pairing.PermApprove, relay.RouteRelay)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rtt, err := c.Ping(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ss := h.Server.Sessions()
	if len(ss) != 1 || ss[0].Route != relay.RouteRelay {
		t.Fatalf("sessions %+v", ss)
	}
	t.Logf("paired and connected through %s: route %s, ping %s", h.Relay, c.Route(), rtt)
}

// A full device forwards a port of the Hub's own loopback, and of a node
// through the Hub's agentd; lesser devices cannot.
func TestHubForwardsPorts(t *testing.T) {
	// What listens on the "Hub": it answers with what it reads.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	// A stand-in agentd whose node tunnel goes to the same port.
	var tunnelled atomic.Int32
	agentd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/agents":
			w.Write([]byte(`[{"id":"hubserve-agent"}]`))
		case r.URL.Path == "/v1/nodes/gpu/tunnel" && r.Method == "POST" && r.Header.Get("Upgrade") == remote.TunnelUpgrade:
			tunnelled.Add(1)
			up, err := net.Dial("tcp", "127.0.0.1:"+r.URL.Query().Get("port"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			conn, buf, _ := w.(http.Hijacker).Hijack()
			buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + remote.TunnelUpgrade + "\r\n\r\n")
			buf.Flush()
			remote.Pipe(conn, up)
		case strings.HasSuffix(r.URL.Path, "/tunnel"):
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"no node"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer agentd.Close()
	home := t.TempDir()
	h := start(t, Options{Home: home, Listen: "127.0.0.1:0", Agentd: strings.TrimPrefix(agentd.URL, "http://"), Gateway: "127.0.0.1:1", Owner: "test"})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	echo := func(local int) string {
		t.Helper()
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(local), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(10 * time.Second))
		io.WriteString(c, "hello")
		buf := make([]byte, 16)
		n, _ := io.ReadFull(c, buf[:5])
		return string(buf[:n])
	}

	full, _, _ := pairAndConnect(t, home, h, pairing.PermFull, relay.RouteLAN)
	f, err := full.Forward(ctx, remote.ForwardTarget{Host: "127.0.0.1", Port: port})
	if err != nil {
		t.Fatal(err)
	}
	if got := echo(f.Local); got != "hello" {
		t.Fatalf("the hub's port: %q", got)
	}
	nf, err := full.Forward(ctx, remote.ForwardTarget{Node: "gpu", Host: "127.0.0.1", Port: port})
	if err != nil {
		t.Fatal(err)
	}
	if got := echo(nf.Local); got != "hello" || tunnelled.Load() != 1 {
		t.Fatalf("the node's port: %q, %d tunnels", got, tunnelled.Load())
	}
	if _, err := full.Forward(ctx, remote.ForwardTarget{Host: "127.0.0.1", Port: 22}); err == nil {
		t.Fatal("port 22 forwarded")
	}
	// The tunnel itself is the Hub's: no device reaches it through agentd.
	res, err := full.HTTPClient().Post("http://agentd/v1/nodes/gpu/tunnel?port="+strconv.Itoa(port), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden || tunnelled.Load() != 1 {
		t.Fatalf("a device asked agentd for the tunnel: %s, %d tunnels", res.Status, tunnelled.Load())
	}

	view, _, _ := pairAndConnect(t, home, h, pairing.PermView, relay.RouteLAN)
	if _, err := view.Forward(ctx, remote.ForwardTarget{Host: "127.0.0.1", Port: port}); err == nil || !strings.Contains(err.Error(), "full permission") {
		t.Fatalf("a view-only device: %v", err)
	}
}

// The Hub's browser over the link: every device reads its status and the
// small pictures; only a full device gets the viewer's pictures, sends
// input or changes anything.
func TestHubBrowserOverTheLink(t *testing.T) {
	var inputs atomic.Int32
	agentd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/agents":
			w.Write([]byte(`[{"id":"hubserve-agent"}]`))
		case r.URL.Path == "/v1/browser":
			w.Write([]byte(`{"machine":"hub","running":true,"tabs":[{"id":"T1"}]}`))
		case r.URL.Path == "/v1/browser/tabs/T1/shot":
			w.Write([]byte("small"))
		case r.URL.Path == "/v1/browser/tabs/T1/frame":
			w.Header().Set("X-Paddock-Frame", "tag1")
			w.Header().Set("X-Paddock-Width", "1280")
			w.Write([]byte("whole"))
		case r.URL.Path == "/v1/browser/tabs/T1/input" && r.Method == "POST":
			inputs.Add(1)
			w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer agentd.Close()
	home := t.TempDir()
	h := start(t, Options{Home: home, Listen: "127.0.0.1:0", Agentd: strings.TrimPrefix(agentd.URL, "http://"), Gateway: "127.0.0.1:1", Owner: "test"})
	do := func(c *remote.Client, method, path string) (int, string, http.Header) {
		t.Helper()
		req, _ := http.NewRequest(method, "http://agentd"+path, strings.NewReader(`{"events":[{"type":"text","text":"x"}]}`))
		res, err := c.HTTPClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	for _, perm := range []pairing.Perm{pairing.PermView, pairing.PermApprove, pairing.PermFull} {
		c, _, _ := pairAndConnect(t, home, h, perm, relay.RouteLAN)
		full := perm == pairing.PermFull
		if code, body, _ := do(c, "GET", "/v1/browser"); code != 200 || !strings.Contains(body, `"T1"`) {
			t.Errorf("%s: status %d %s", perm, code, body)
		}
		if code, body, _ := do(c, "GET", "/v1/browser/tabs/T1/shot"); code != 200 || body != "small" {
			t.Errorf("%s: shot %d %s", perm, code, body)
		}
		code, body, hdr := do(c, "GET", "/v1/browser/tabs/T1/frame")
		if full && (code != 200 || body != "whole" || hdr.Get("X-Paddock-Frame") != "tag1" || hdr.Get("X-Paddock-Width") != "1280") {
			t.Errorf("full: frame %d %q %v", code, body, hdr)
		}
		if !full && (code != http.StatusForbidden || strings.Contains(body, "whole")) {
			t.Errorf("%s: frame %d %q", perm, code, body)
		}
		before := inputs.Load()
		code, _, _ = do(c, "POST", "/v1/browser/tabs/T1/input")
		if full && (code != 200 || inputs.Load() != before+1) {
			t.Errorf("full: input %d", code)
		}
		if !full && (code != http.StatusForbidden || inputs.Load() != before) {
			t.Errorf("%s: input %d reached the hub's browser", perm, code)
		}
		for _, p := range [][2]string{{"POST", "/v1/browser/open"}, {"PUT", "/v1/browser/settings"}} {
			if code, _, _ := do(c, p[0], p[1]); !full && code != http.StatusForbidden {
				t.Errorf("%s: %s %s: %d", perm, p[0], p[1], code)
			}
		}
	}
}

// What the watcher tells of new Needs-You items: approvals with the
// waiting count and the Needs-You badge, to devices that may answer;
// stops and messages with the count of new ones, keeping the badge.
func TestNeedsYouNotification(t *testing.T) {
	ap := needsYouNotification(KindApprovals, 1, 3, 4, attentionItem{Kind: "approval", SubKind: "question", Agent: "Lead", Title: "Which port?"})
	if ap.Body != "3 approvals waiting" || ap.Badge != 4 || ap.Need != pairing.PermApprove || ap.KeepBadge || ap.Preview == nil {
		t.Fatalf("approvals %+v", ap)
	}
	st := needsYouNotification(KindErrors, 2, 3, 4, attentionItem{Kind: "blocked", Agent: "w", Detail: "limit"})
	if st.Body != "2 agents stopped with an error" || !st.KeepBadge || st.Badge != 0 || st.Need != "" {
		t.Fatalf("errors %+v", st)
	}
	for kind, want := range map[string]string{"approval": KindApprovals, "blocked": KindErrors, "message": KindMentions, "review": "", "deadline_risk": ""} {
		if got := attentionKind(attentionItem{Kind: kind}); got != want {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
	if (attentionItem{Kind: "message"}).needsYou() || (attentionItem{Kind: "review"}).needsYou() || !(attentionItem{Kind: "blocked"}).needsYou() {
		t.Error("the badge counts what waits on the person only")
	}
}
