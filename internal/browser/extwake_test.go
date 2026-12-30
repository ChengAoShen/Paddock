package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeExt is a connected extension that answers cdp and list_tabs and
// records what the bridge sent it.
type fakeExt struct {
	mu   sync.Mutex
	got  []extMsg
	conn *websocket.Conn
}

func (f *fakeExt) count(typ string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, m := range f.got {
		if m.Type == typ {
			n++
		}
	}
	return n
}

func (f *fakeExt) last(typ string) (extMsg, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.got) - 1; i >= 0; i-- {
		if f.got[i].Type == typ {
			return f.got[i], true
		}
	}
	return extMsg{}, false
}

func connectFakeExt(t *testing.T, ctx context.Context, b *Browser, eb *ExtBridge) *fakeExt {
	t.Helper()
	tok, err := b.ExtToken()
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := websocket.Dial(ctx, eb.ExtWSURL()+"?token="+tok, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"chrome-extension://abcdefghijklmnop"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeExt{conn: c}
	go func() {
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var m extMsg
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			f.mu.Lock()
			f.got = append(f.got, m)
			f.mu.Unlock()
			var out extMsg
			switch m.Type {
			case "cdp":
				out = extMsg{Type: "cdp_result", ReqID: m.ReqID, Result: json.RawMessage(`{}`)}
			case "list_tabs":
				out = extMsg{Type: "list_tabs_result", ReqID: m.ReqID}
			default:
				continue
			}
			data, _ = json.Marshal(out)
			_ = c.Write(ctx, websocket.MessageText, data)
		}
	}()
	waitFor(t, eb.Connected)
	return f
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(end) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// checkinOnce is one check-in of the extension's alarm: GET /ext/checkin.
func checkinOnce(t *testing.T, eb *ExtBridge, tok string) bool {
	t.Helper()
	req, _ := http.NewRequest("GET", eb.Endpoint()+"/ext/checkin?token="+tok, nil)
	req.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("check-in: %s", res.Status)
	}
	var ans struct {
		Work bool `json:"work"`
	}
	if err := json.NewDecoder(res.Body).Decode(&ans); err != nil {
		t.Fatal(err)
	}
	return ans.Work
}

// extPort sets b's port so that its bridge listens on a free port.
func extPort(t *testing.T, b *Browser) {
	t.Helper()
	for b.Settings.Port = 0; b.Settings.Port <= 0 || b.ExtPort() != b.Settings.Port+1000; {
		b.Settings.Port = freePort(t) - 1000 // the bridge listens 1000 above
	}
}

// The bridge lets the extension's worker sleep: on connect it sends no
// pings; agents' commands bring pings (so the worker stays between their
// calls); the tab list (the Browser page's status) does not; once agents
// are quiet the pings stop.
func TestExtBridgeKeepsWorkerOnlyForAgents(t *testing.T) {
	defer func(p, k time.Duration) { extPingEvery, extKeepFor = p, k }(extPingEvery, extKeepFor)
	extPingEvery, extKeepFor = 30*time.Millisecond, 400*time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b := New(t.TempDir())
	eb, err := StartExtBridge(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	if b.ExtPaired() {
		t.Fatal("paired before any connection")
	}
	f := connectFakeExt(t, ctx, b, eb)
	if !b.ExtPaired() {
		t.Error("not recorded as paired")
	}
	if _, err := eb.listTabs(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if n := f.count("ping"); n != 0 {
		t.Fatalf("%d pings with no agent command", n)
	}
	if _, err := eb.callExt(ctx, extMsg{Type: "cdp", TabID: "1", Method: "Runtime.evaluate"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return f.count("ping") >= 3 })
	// Once the agents went quiet the pings stop: the count holds still
	// for well over a ping period (a loaded machine may take a while to
	// get there, and a ping in flight may land late).
	time.Sleep(extKeepFor)
	n := f.count("ping")
	for deadline := time.Now().Add(3 * time.Second); ; {
		time.Sleep(10 * extPingEvery)
		m := f.count("ping")
		if m == n {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pings go on after the agents went quiet")
		}
		n = m
	}
	if _, err := eb.callExt(ctx, extMsg{Type: "cdp", TabID: "1", Method: "Page.reload"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return f.count("ping") > n })
}

// The check-in's answer on a fake clock, an hour of the extension's
// minute alarm: no work while idle (60 requests, nothing else), work
// while an agent's call waits and for extKeepFor after agents' commands,
// then none again.
func TestExtCheckinWorkOnFakeClock(t *testing.T) {
	b := New(t.TempDir())
	eb, err := StartExtBridge(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	tok, _ := b.ExtToken()
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	eb.now = func() time.Time { return now }
	for range 60 {
		if checkinOnce(t, eb, tok) {
			t.Fatalf("work at %v while idle", now)
		}
		now = now.Add(extCheckinPeriod)
	}
	if n := eb.Checkins(); n != 60 {
		t.Fatalf("%d check-ins in an idle hour, want 60", n)
	}
	// Without the token there is no answer.
	res, err := http.Get(eb.Endpoint() + "/ext/checkin?token=nope")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("check-in without the token: %s", res.Status)
	}
	// An agent's call waits (it does not wait here: ?wait=0).
	res, err = http.Get(eb.Endpoint() + "/ext/want?wait=0")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	now = now.Add(extCheckinPeriod - time.Second) // the next alarm comes at most a period later
	if !checkinOnce(t, eb, tok) {
		t.Fatal("no work while an agent waits")
	}
	now = now.Add(extWakeWait)
	if checkinOnce(t, eb, tok) {
		t.Fatal("work after the agent's wait ended")
	}
	eb.noteDemand() // agents drove a tab
	now = now.Add(extKeepFor - time.Second)
	if !checkinOnce(t, eb, tok) {
		t.Fatal("no work right after agents' commands: the socket should stay")
	}
	now = now.Add(2 * time.Second)
	if checkinOnce(t, eb, tok) {
		t.Fatal("work after agents went quiet")
	}
}

// A paired extension is silent when nothing was heard from it for minutes:
// not while it checks in, is connected, or has just gone to sleep.
func TestExtSilent(t *testing.T) {
	b := New(t.TempDir())
	eb, err := StartExtBridge(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	tok, _ := b.ExtToken()
	var clock sync.Mutex
	now := time.Now()
	eb.now = func() time.Time { clock.Lock(); defer clock.Unlock(); return now }
	pass := func(d time.Duration) { clock.Lock(); defer clock.Unlock(); now = now.Add(d) }
	silent := func() bool {
		t.Helper()
		res, err := http.Get(eb.Endpoint() + "/ext/state")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var st struct{ Silent bool }
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st.Silent
	}
	if silent() {
		t.Fatal("silent as the bridge starts")
	}
	pass(extSilentAfter + time.Second)
	if !silent() {
		t.Fatal("not silent with no check-in")
	}
	checkinOnce(t, eb, tok)
	if silent() {
		t.Fatal("silent after a check-in")
	}
	f := connectFakeExt(t, t.Context(), b, eb)
	waitFor(t, eb.Connected)
	pass(time.Hour)
	if silent() {
		t.Fatal("silent while connected")
	}
	_ = f.conn.CloseNow()
	waitFor(t, func() bool { return !eb.Connected() })
	if silent() {
		t.Fatal("silent as it goes to sleep")
	}
}

// fakeSleepingExt is the extension asleep: every period its alarm checks
// in, and it connects (and stays) only when the answer is work. It counts
// its check-ins.
func fakeSleepingExt(t *testing.T, ctx context.Context, b *Browser, eb *ExtBridge, period time.Duration) (checks func() int, conns func() int) {
	tok, _ := b.ExtToken()
	var mu sync.Mutex
	nc, nconn := 0, 0
	go func() {
		tick := time.NewTicker(period)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if eb.Connected() {
				continue
			}
			req, _ := http.NewRequestWithContext(ctx, "GET", eb.Endpoint()+"/ext/checkin?token="+tok, nil)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				continue
			}
			var ans struct {
				Work bool `json:"work"`
			}
			_ = json.NewDecoder(res.Body).Decode(&ans)
			res.Body.Close()
			mu.Lock()
			nc++
			mu.Unlock()
			if !ans.Work {
				continue
			}
			c, _, err := websocket.Dial(ctx, eb.ExtWSURL()+"?token="+tok, &websocket.DialOptions{
				HTTPHeader: http.Header{"Origin": []string{"chrome-extension://abcdefghijklmnop"}},
			})
			if err != nil {
				continue
			}
			mu.Lock()
			nconn++
			mu.Unlock()
			go func() {
				defer c.CloseNow()
				for {
					if _, _, err := c.Read(ctx); err != nil {
						return
					}
				}
			}()
		}
	}()
	return func() int { mu.Lock(); defer mu.Unlock(); return nc },
		func() int { mu.Lock(); defer mu.Unlock(); return nconn }
}

// An agent's tool call finds the extension asleep: Ensure tells it that
// it waits, the next check-in says there is work, the extension connects
// and the call goes on. Before the call the check-ins open no socket.
func TestAgentCallWakesSleepingExtension(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b := New(t.TempDir())
	b.Settings.Mode = ModeExtension
	extPort(t, b)
	eb, err := StartExtBridge(b, b.ExtPort())
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	checks, conns := fakeSleepingExt(t, ctx, b, eb, 300*time.Millisecond)
	waitFor(t, func() bool { return checks() >= 3 })
	if conns() != 0 || eb.Connected() {
		t.Fatal("the extension connected with no work")
	}
	agent := New(b.Home) // the agent's `paddock mcp-browser`
	agent.Settings = b.Settings
	var said []string
	start := time.Now()
	if err := agent.EnsureWith(ctx, func(s string) { said = append(said, s) }); err != nil {
		t.Fatalf("Ensure while the extension sleeps: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v, more than a check-in period of the fake", d)
	}
	if conns() != 1 {
		t.Errorf("%d connections, want 1", conns())
	}
	if len(said) != 1 || said[0] != ExtWaiting {
		t.Errorf("the agent was told %q", said)
	}
	// Once it connected, the agent's wait is over: a later check-in (the
	// worker slept again) finds no work.
	tok, _ := b.ExtToken()
	if checkinOnce(t, eb, tok) {
		t.Error("work after the waiting agent got the extension")
	}
}

// With no extension at all, Ensure waits extWakeWait and then says what
// to check.
func TestEnsureGivesUpOnMissingExtension(t *testing.T) {
	defer func(w time.Duration) { extWakeWait = w }(extWakeWait)
	extWakeWait = 1500 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b := New(t.TempDir())
	b.Settings.Mode = ModeExtension
	extPort(t, b)
	eb, err := StartExtBridge(b, b.ExtPort())
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	agent := New(b.Home)
	agent.Settings = b.Settings
	start := time.Now()
	err = agent.Ensure(ctx)
	if !errors.Is(err, errExtAsleep) {
		t.Fatalf("Ensure with no extension: %v", err)
	}
	if time.Since(start) < extWakeWait {
		t.Fatal("gave up before the wait")
	}
	if time.Since(start) > extWakeWait+2*time.Second {
		t.Fatalf("waited %v", time.Since(start))
	}
	for _, w := range []string{"every minute", "chrome://extensions", "paired"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("the error does not say %q: %v", w, err)
		}
	}
}

// After a Hub restart the bridge listens in extension mode without a
// status read (API.Start); in the other mode nothing listens, and a
// switch away from the extension closes it.
func TestAPIStartListensInExtensionMode(t *testing.T) {
	home := t.TempDir()
	b := New(home)
	extPort(t, b)
	if err := b.SaveSettings(b.Settings); err != nil { // dedicated
		t.Fatal(err)
	}
	listens := func() bool {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(b.ExtPort()), time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	a := NewAPI(home)
	a.Start()
	if listens() {
		t.Fatal("a bridge listens in dedicated mode")
	}
	a.Close()
	s := b.Settings
	s.Mode = ModeExtension
	if err := b.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	a = NewAPI(home) // the Hub starts again
	a.Start()
	defer a.Close()
	if !listens() {
		t.Fatal("no bridge after a restart in extension mode")
	}
	mux := http.NewServeMux()
	a.Routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/browser/settings", strings.NewReader(`{"mode":"dedicated"}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if listens() {
		t.Fatal("the bridge listens after the switch to dedicated")
	}
}

// A Resume while the extension sleeps is kept, over a Hub restart too:
// the check-in says there is work, and the extension gets it when it
// connects; once given, it is not given again.
func TestResumeWhileAsleepArrivesOnConnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	home := t.TempDir()
	b := New(home)
	extPort(t, b)
	s := b.Settings
	s.Mode = ModeExtension
	if err := b.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	tok, _ := b.ExtToken()
	a := NewAPI(home)
	a.Start()
	mux := http.NewServeMux()
	a.Routes(mux)
	srv := httptest.NewServer(mux)
	post := func(path string) {
		res, err := http.Post(srv.URL+path, "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %s", path, res.Status)
		}
	}
	post("/v1/browser/stop")
	post("/v1/browser/resume") // the extension sleeps
	eb := a.ensureExtBridge(a.Browser())
	if !checkinOnce(t, eb, tok) {
		t.Fatal("no work while a Resume waits")
	}
	srv.Close()
	a.Close()

	a = NewAPI(home) // the Hub restarts
	a.Start()
	defer a.Close()
	eb = a.ensureExtBridge(a.Browser())
	if !checkinOnce(t, eb, tok) {
		t.Fatal("the waiting Resume was lost in the restart")
	}
	f := connectFakeExt(t, ctx, a.Browser(), eb)
	waitFor(t, func() bool { return f.count("resume") == 1 })
	if f.count("stop") != 0 {
		t.Fatal("a Stop was sent after the Resume")
	}
	if checkinOnce(t, eb, tok) {
		t.Fatal("work after the Resume was given")
	}
	f.conn.CloseNow()
	waitFor(t, func() bool { return !eb.Connected() })
	g := connectFakeExt(t, ctx, a.Browser(), eb)
	time.Sleep(100 * time.Millisecond)
	if g.count("resume") != 0 {
		t.Fatal("the Resume was given twice")
	}
}

// The setting for the border reaches the extension: as it connects, and when
// the app changes it.
func TestOverlaySettingReachesExtension(t *testing.T) {
	b := New(t.TempDir())
	off := false
	if err := b.SaveSettings(Settings{Mode: ModeExtension, ControlOverlay: &off}); err != nil {
		t.Fatal(err)
	}
	eb, err := StartExtBridge(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	f := connectFakeExt(t, t.Context(), b, eb)
	told := func(want bool) {
		t.Helper()
		for range 100 {
			if m, ok := f.last("overlay"); ok && m.Off == want {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("the extension was not told off=%v", want)
	}
	told(true)
	if err := b.SaveSettings(Settings{Mode: ModeExtension}); err != nil {
		t.Fatal(err)
	}
	eb.tellOverlay(false)
	told(false)
}
