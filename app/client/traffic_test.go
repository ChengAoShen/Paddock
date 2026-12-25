package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"paddock/internal/convfold"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/relay/relaytest"
	"paddock/internal/remote"
)

// The relay traffic harness: a phone (this package's Live over a remote
// client) reaches a Hub (remote.Server with a stand-in agentd and gateway)
// through an in-memory relay that counts what it receives, each message a
// billed request of the real relay's Durable Object. Everything runs in a
// synctest bubble, so an hour passes in a moment and the counts are those
// of the real timers.
//
// TRAFFIC_REPORT=1 prints what each scenario cost and the requests the
// phone made.

// trafficHub is the stand-in agentd and gateway.
type trafficHub struct {
	mu       sync.Mutex
	requests map[string]int
	sessions []AgentdMeta
	// events per session, and the streams following them.
	events map[string][]AgentdEvent
	subs   map[string]map[chan AgentdEvent]struct{}
	seq    int64
	// rawOnly plays a Hub before 0.0.22: no folded stream, the app
	// follows the raw events (TRAFFIC_RAW=1).
	rawOnly bool
	// sent counts the bytes of the conversations' streams (raw or folded).
	sent atomic.Int64
	// watchReads counts the Hub's own reads of what it watches.
	watchReads int
	// changed is agentd's change signal (agentd.Manager.OnChange): every
	// event but the streamed text; nil plays a Hub whose agentd is
	// another process (TRAFFIC_POLLHUB=1).
	changed func()
	// more is an agent program added since (another device installed it).
	more []AgentdAgent
}

func newTrafficHub() *trafficHub {
	f := &trafficHub{requests: map[string]int{}, events: map[string][]AgentdEvent{}, subs: map[string]map[chan AgentdEvent]struct{}{},
		rawOnly: os.Getenv("TRAFFIC_RAW") != ""}
	t0 := time.Now().Add(-time.Hour)
	for i := range 8 {
		id := fmt.Sprintf("s%d", i+1)
		f.sessions = append(f.sessions, AgentdMeta{ID: id, Agent: "claude", AgentName: "Claude Code", Dir: "/Users/me/src/app",
			Repo: "/Users/me/src/app", Branch: "paddock/" + id, Model: "opus", Status: "idle", Title: "Task " + id,
			Created: t0, Updated: t0.Add(time.Duration(i) * time.Minute)})
		for range 40 {
			f.addLocked(id, "update", chunk("Earlier work on "+id+". "))
		}
	}
	return f
}

func chunk(text string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk",
		"content": map[string]any{"type": "text", "text": text}}})
	return b
}

func (f *trafficHub) addLocked(id, kind string, data json.RawMessage) AgentdEvent {
	f.seq++
	e := AgentdEvent{Seq: f.seq, Time: time.Now(), Session: id, Kind: kind, Data: data}
	f.events[id] = append(f.events[id], e)
	if f.changed != nil && kind != "update" && kind != "terminal_output" {
		f.changed()
	}
	for ch := range f.subs[id] {
		select {
		case ch <- e:
		default:
		}
	}
	return e
}

// emit logs an event of a session and streams it to its followers.
func (f *trafficHub) emit(id, kind string, data json.RawMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addLocked(id, kind, data)
}

// setStatus changes a session's status, as agentd does with an event.
func (f *trafficHub) setStatus(id, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.sessions {
		if f.sessions[i].ID == id {
			f.sessions[i].Status, f.sessions[i].Updated = status, time.Now()
		}
	}
	b, _ := json.Marshal(map[string]string{"status": status})
	f.addLocked(id, "status", b)
}

func (f *trafficHub) count(svc string, r *http.Request) {
	p := r.URL.Path
	f.mu.Lock()
	defer f.mu.Unlock()
	// one line per kind of request, not per session
	for _, s := range f.sessions {
		p = strings.ReplaceAll(p, "/"+s.ID+"/", "/{id}/")
		if strings.HasSuffix(p, "/"+s.ID) {
			p = strings.TrimSuffix(p, s.ID) + "{id}"
		}
	}
	if r.Header.Get(remote.WatchHeader) != "" {
		f.watchReads++ // the Hub's own, on its machine
	} else {
		f.requests[r.Method+" "+svc+p]++
		if os.Getenv("TRAFFIC_TRACE") != "" {
			fmt.Printf("   %s request %s %s%s\n", time.Now().Format("15:04:05.000"), r.Method, svc, r.URL)
		}
	}
}

func (f *trafficHub) resetCounts() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.requests
	f.requests = map[string]int{}
	return r
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (f *trafficHub) agentd() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.count("agentd", r)
		p := r.URL.Path
		switch {
		case p == "/v1/agents":
			f.mu.Lock()
			more := f.more
			f.mu.Unlock()
			writeJSON(w, append([]AgentdAgent{{ID: "claude", Name: "Claude Code", Installed: true}, {ID: "codex", Name: "Codex", Installed: true}}, more...))
		case p == "/v1/sessions":
			f.mu.Lock()
			s := append([]AgentdMeta(nil), f.sessions...)
			f.mu.Unlock()
			writeJSON(w, s)
		case p == "/v1/approvals", p == "/v1/attention", p == "/v1/drafts", p == "/v1/teams", p == "/v1/events",
			p == "/v1/library", p == "/v1/workflows/runs":
			writeJSON(w, []any{})
		case p == "/v1/conversations/hidden":
			writeJSON(w, map[string]any{"ids": []string{}})
		case p == "/v1/defaults":
			writeJSON(w, map[string]any{})
		case p == "/v1/nodes":
			writeJSON(w, []map[string]any{{"name": "hub", "kind": "hub", "online": true}})
		case p == "/v1/snapshot":
			f.mu.Lock()
			n := len(f.sessions)
			f.mu.Unlock()
			writeJSON(w, map[string]any{"version": 2, "built": time.Now(), "projects": []any{}, "tasks": []any{}, "agents": make([]any, 0, n),
				"attention": []any{}, "needs_you": 0}) // a 0.0.22 Hub's: the Needs-You queue in it
		case p == "/v1/settings/timezone":
			writeJSON(w, map[string]string{"tz": "Asia/Shanghai"})
		case strings.HasSuffix(p, "/events"):
			f.stream(w, r, strings.TrimSuffix(strings.TrimPrefix(p, "/v1/sessions/"), "/events"))
		case strings.HasSuffix(p, "/items") && !f.rawOnly:
			f.items(w, r, strings.TrimSuffix(strings.TrimPrefix(p, "/v1/sessions/"), "/items"))
		case strings.HasSuffix(p, "/usage"):
			writeJSON(w, map[string]any{"input_tokens": 1000, "output_tokens": 200})
		case strings.HasSuffix(p, "/checkpoints"):
			writeJSON(w, []any{})
		default:
			http.NotFound(w, r)
		}
	})
}

// stream serves a session's events as agentd does: the log since the
// asked seq, then each new one as it comes, flushed at once.
func (f *trafficHub) stream(w http.ResponseWriter, r *http.Request, id string) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	ch := make(chan AgentdEvent, 1024)
	f.mu.Lock()
	var backlog []AgentdEvent
	for _, e := range f.events[id] {
		if e.Seq > since {
			backlog = append(backlog, e)
		}
	}
	last := since
	if len(backlog) > 0 {
		last = backlog[len(backlog)-1].Seq
	}
	if f.subs[id] == nil {
		f.subs[id] = map[chan AgentdEvent]struct{}{}
	}
	f.subs[id][ch] = struct{}{}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		delete(f.subs[id], ch)
		f.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Paddock-Backlog", strconv.FormatInt(last, 10))
	w.WriteHeader(http.StatusOK)
	fl := w.(http.Flusher)
	write := func(e AgentdEvent) bool {
		b, _ := json.Marshal(e)
		n, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, b)
		f.sent.Add(int64(n))
		return err == nil
	}
	for _, e := range backlog {
		if !write(e) {
			return
		}
	}
	fl.Flush()
	for {
		select {
		case e := <-ch:
			if !write(e) {
				return
			}
			if len(ch) == 0 {
				fl.Flush()
			}
		case <-r.Context().Done():
			return
		}
	}
}

// items serves a session's folded stream as a 0.0.22 Hub does
// (convfold.Serve over its log and what comes).
func (f *trafficHub) items(w http.ResponseWriter, r *http.Request, id string) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	ch := make(chan AgentdEvent, 4096)
	f.mu.Lock()
	var last int64
	for _, e := range f.events[id] {
		ch <- e
		last = e.Seq
	}
	if f.subs[id] == nil {
		f.subs[id] = map[chan AgentdEvent]struct{}{}
	}
	f.subs[id][ch] = struct{}{}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		delete(f.subs[id], ch)
		f.mu.Unlock()
	}()
	convfold.Serve(countingWriter{w, &f.sent}, r, ch, last, since, r.URL.Query().Get("lang"))
}

// countingWriter counts what a stream writes.
type countingWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c countingWriter) Write(b []byte) (int, error) {
	c.n.Add(int64(len(b)))
	return c.ResponseWriter.Write(b)
}

func (c countingWriter) Flush() { c.ResponseWriter.(http.Flusher).Flush() }

func (f *trafficHub) gateway() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.count("gateway", r)
		switch r.URL.Path {
		case "/paddock/status":
			writeJSON(w, GatewayStatus{Providers: []GatewayProvider{}, Groups: []Group{}, CostUSD: 1.5})
		case "/paddock/routes":
			writeJSON(w, []any{})
		case "/paddock/flow":
			writeJSON(w, map[string]any{"now": time.Now()})
		case "/v1/models":
			writeJSON(w, map[string]any{"data": []any{}})
		default:
			http.NotFound(w, r)
		}
	})
}

// trafficRig is a Hub, the relay and a phone on it.
type trafficRig struct {
	t      *testing.T
	rl     *relaytest.Server
	fake   *trafficHub
	live   *Live
	client *remote.Client
	srv    *remote.Server
	stop   func()
	// hubBefore is the messages from the Hub when a count began.
	hubBefore int64
	// bytesBefore is the bytes the relay received when a count began.
	bytesBefore int64
	// wakeBefore and readsBefore are the Hub's watch wakeups and reads
	// when a count began.
	wakeBefore, readsBefore int64
	// shown gets the workspaces the page is told of.
	shown chan *Workspace
	// asleep loses the Hub's notices, as a sleeping computer does.
	asleep *atomic.Bool
}

// tempDir is a folder removed once the rig stops (t.TempDir's cleanup
// raced the phone's last writes of its Hub record).
func tempDir(t *testing.T) string {
	d, err := os.MkdirTemp("", "traffic")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// freshForeground puts the app in front with a wake channel of the
// running bubble (a channel of another may not be used in it).
func freshForeground() {
	fgMu.Lock()
	fgWake = make(chan struct{})
	fgMu.Unlock()
	foreground.Store(true)
}

func newTrafficRig(t *testing.T) *trafficRig {
	dir := tempDir(t)
	rl := relaytest.NewMem()
	if os.Getenv("TRAFFIC_TRACE") != "" {
		t0 := time.Now()
		rl.Trace = func(fromHub bool, p []byte) {
			who := "phone"
			if fromHub {
				who = "hub  "
			}
			fmt.Printf("   %s %10s %s %5d bytes kind %d\n", time.Now().Format("15:04:05.000"), time.Since(t0).Round(time.Millisecond), who, len(p), traceKind(fromHub, p))
		}
	}
	relay.SetDialClient(rl.HTTPClient)
	hub, err := pairing.LoadOrCreateHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	reg := pairing.OpenRegistry(dir)
	fake := newTrafficHub()
	srv := remote.NewServer(remote.ServerOptions{Hub: hub, Registry: reg, Relay: rl.URL()})
	srv.Handle(remote.ServiceAgentd, pairing.PermView, remote.AgentdPolicy, fake.agentd())
	srv.Handle(remote.ServiceGateway, pairing.PermView, nil, fake.gateway())
	if os.Getenv("TRAFFIC_POLLHUB") == "" {
		srv.UseChanges()
		fake.changed = srv.Changed
	}
	link, err := relay.NewHubLink(relay.HubOptions{Relay: rl.URL(), HubID: hub.ID(),
		Token: func() string { return hub.IssueToken("hub", pairing.HubTokenTTL) }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var loops sync.WaitGroup
	loops.Go(func() { link.Run(ctx) })
	loops.Go(func() { srv.ServeRelay(ctx, link) })
	for !link.Online() {
		time.Sleep(10 * time.Millisecond)
	}

	pdir := tempDir(t)
	dev, _ := pairing.LoadOrCreateDevice(pdir)
	store := pairing.OpenHubs(pdir)
	off, err := reg.CreateOffer(hub, pairing.OfferOptions{Perm: pairing.PermFull, Relay: rl.URL()})
	if err != nil {
		t.Fatal(err)
	}
	only := []relay.Route{relay.RouteRelay}
	rec, err := remote.Pair(ctx, remote.PairOptions{Device: dev, Offer: off.URL(), Name: "iPhone", Platform: "ios", Store: store, Only: only})
	if err != nil {
		t.Fatal(err)
	}
	var live *Live
	var liveMu sync.Mutex
	asleep := &atomic.Bool{}
	c, err := remote.Connect(ctx, remote.ClientOptions{Device: dev, Hub: *rec, Store: store, Only: only,
		OnMessage: func(m remote.Message) {
			// as app/remote.go hands the Hub's notices to its source
			liveMu.Lock()
			l := live
			liveMu.Unlock()
			if os.Getenv("TRAFFIC_TRACE") != "" && m.T == "notify" {
				var urls []string
				for _, p := range m.Parts {
					urls = append(urls, fmt.Sprintf("%s (%d+%d bytes, base %q)", p.URL, len(p.Z), len(p.JSON), p.Base))
				}
				fmt.Printf("   %s notice %s: %v changed %v\n", time.Now().Format("15:04:05.000"), m.Watch, urls, m.Changed)
			}
			if l != nil && m.T == "notify" && m.Watch != "" && !asleep.Load() {
				l.HubNotice(noticeOf(m))
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	liveMu.Lock()
	live = NewHub(HubOptions{Name: "Hub", Transport: c.HTTPClient().Transport,
		Gateway: "http://" + remote.ServiceGateway, Agentd: "http://" + remote.ServiceAgentd,
		Bundle: bundleBase, Away: c.Away,
		Link: func() (string, string) { return string(c.Route()), string(c.Perm()) },
		HubSelf: func(ctx context.Context) (string, string, error) {
			w, err := c.Whoami(ctx)
			if err != nil {
				return "", "", err
			}
			return w.Hub.Release, w.Hub.Build, nil
		}})
	liveMu.Unlock()
	r := &trafficRig{t: t, rl: rl, fake: fake, live: live, client: c, srv: srv, asleep: asleep, shown: make(chan *Workspace, 1)}
	r.stop = func() {
		live.Close()
		c.Close()
		srv.Close()
		cancel()
		loops.Wait()
		rl.Close()
		relay.SetDialClient(nil)
	}
	return r
}

// traceKind is a relayed channel frame's kind (1 data, 2 ack, 3 close,
// 4 caps, 5 batch); 0 for others.
func traceKind(fromHub bool, p []byte) int {
	if fromHub {
		if len(p) < 2 || p[0] != 1 || len(p) < 2+int(p[1]) {
			return 0
		}
		p = p[2+int(p[1]):]
	}
	if len(p) < 9 {
		return 0
	}
	return int(p[8])
}

// noticeOf is a Hub's notify message as a source takes it (app/remote.go).
func noticeOf(m remote.Message) HubNotice {
	n := HubNotice{Watch: m.Watch, Changed: m.Changed}
	for _, p := range m.Parts {
		n.Parts = append(n.Parts, NoticePart{URL: p.URL, ETag: p.ETag, Status: p.Status, Type: p.Type, Header: p.Header, Base: p.Base, Z: p.Z, JSON: p.JSON})
	}
	return n
}

// page follows the changes as the app's pages do: the workspace comes
// with its change; an open conversation is read again on each of its own.
func (r *trafficRig) page(ctx context.Context, open string) {
	changes := r.live.Changes(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case ch := <-changes:
			if ch.Kind == "session" && ch.SessionID == open {
				_, _ = r.live.Session(ctx, open)
			}
			if ch.Kind == "workspace" && ch.Workspace != nil {
				select {
				case r.shown <- ch.Workspace:
				default:
				}
			}
		}
	}
}

// bubble runs f in a synctest bubble, where an hour passes in a moment;
// with TRAFFIC_REALTIME=1 on the real clock instead (the app before
// 0.0.22 held locks across requests, which a bubble cannot wait out).
func bubble(t *testing.T, f func(t *testing.T)) {
	if os.Getenv("TRAFFIC_REALTIME") != "" {
		freshForeground()
		f(t)
		return
	}
	synctest.Test(t, f)
}

// wait is synctest.Wait in a bubble.
func wait() {
	if os.Getenv("TRAFFIC_REALTIME") == "" {
		synctest.Wait()
	}
}

// measure lets d pass and returns the messages the relay received.
func (r *trafficRig) measure(d time.Duration) int64 {
	before := r.rl.Received()
	r.hubBefore, r.bytesBefore = r.rl.FromHub(), r.rl.Bytes()
	r.wakeBefore, r.readsBefore, _ = r.srv.WatchStats()
	time.Sleep(d)
	wait()
	return r.rl.Received() - before
}

func (r *trafficRig) report(name string, msgs int64, d time.Duration) {
	reqs := r.fake.resetCounts()
	if os.Getenv("TRAFFIC_REPORT") == "" {
		return
	}
	var keys []string
	total := 0
	for k, n := range reqs {
		keys = append(keys, k)
		total += n
	}
	sort.Slice(keys, func(i, j int) bool { return reqs[keys[i]] > reqs[keys[j]] })
	fromHub := r.rl.FromHub() - r.hubBefore
	fmt.Printf("== %s: %d relay messages, %d bytes in %v (%.1f a minute; %d from the Hub, %d from the phone), %d requests, %d token expiries\n",
		name, msgs, r.rl.Bytes()-r.bytesBefore, d, float64(msgs)/d.Minutes(), fromHub, msgs-fromHub, total, r.rl.Expired())
	wakes, reads, kept := r.srv.WatchStats()
	fmt.Printf("   the Hub's watch: %d wakeups, %d reads of its own; %d bytes kept\n", wakes-r.wakeBefore, reads-r.readsBefore, kept)
	for _, k := range keys {
		fmt.Printf("   %5d  %s\n", reqs[k], k)
	}
}

// settle lets the first reads finish and forgets their count.
func (r *trafficRig) settle() {
	time.Sleep(30 * time.Second)
	wait()
}

// Relay traffic targets (0.0.22, push not poll), for a Hub of this
// release; a regression fails here. Messages are billed requests of the
// relay's Durable Object; bytes are what they carried.
const (
	targetIdleFront      = 20 // an idle hour, app in front
	targetIdleBackground = 15 // an idle hour, a computer's app in the background
	targetIdlePhone      = 7  // an idle hour, a phone in the background
	targetStreamPerMin   = 40 // a minute of a streaming reply
	targetStreamApproval = 60 // the same with an approval every 10 s (was 135)
	// the same in a conversation not on screen: its status changes only
	targetStreamElsewhere = 8
	// a change on the Hub shows after its signal settles (300 ms) and one
	// message; back in front within one round trip
	targetChangeShown = 500 * time.Millisecond
	// without signals (agentd another process): the Hub's check every second
	targetChangeShownPolled = 1500 * time.Millisecond
	targetBackShown         = 200 * time.Millisecond
	// bytes
	targetIdleFrontBytes = 12 << 10
	targetStreamBytes    = 10 << 10
	// the Hub, a watching device idle in front for an hour, agentd's
	// signals coming: its watch wakes for the safety reads only (60 an
	// hour), and keeps at most this for the device
	targetIdleWakeups = 80
	targetWatchKept   = 512 << 10
)

// pushHub says the Hub under test watches reads and pushes (this
// release's), so the targets apply.
func pushHub() bool { return bundleBase != "" && os.Getenv("TRAFFIC_RAW") == "" }

// TestRelayTrafficIdle: a phone in front, on the overview, connected
// through the relay for an hour while nothing happens on the Hub; then
// one change; then a computer's app an hour in the background, and a
// phone's.
func TestRelayTrafficIdle(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		freshForeground()
		r := newTrafficRig(t)
		defer r.stop()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go r.page(ctx, "")
		connect := r.measure(30 * time.Second)
		r.report("connect and first read", connect, 30*time.Second)
		n := r.measure(time.Hour)
		nBytes := r.rl.Bytes() - r.bytesBefore
		wakes, _, kept := r.srv.WatchStats()
		wakes -= r.wakeBefore
		r.report("idle hour, app in front", n, time.Hour)

		// One change on the Hub, app in front: how soon the page shows it.
		changed := r.shownAfter(func() { r.fake.setStatus("s3", "running") }, "s3", StatusRunning)
		r.measure(time.Minute) // settles
		r.fake.resetCounts()
		if os.Getenv("TRAFFIC_REPORT") != "" {
			fmt.Printf("== a change on the Hub shown after %v on the relay's clock (network time aside)\n", changed)
		}

		SetForeground(false)
		bg := r.measure(time.Hour)
		r.report("idle hour, app in the background (a computer)", bg, time.Hour)

		// A phone: in the background it reads nothing. Meanwhile an agent
		// starts working; back in front the page shows it (the cached
		// workspace at once, this when the read is in).
		SetForeground(true)
		r.measure(time.Minute)
		StopWhenAway(true)
		defer StopWhenAway(false)
		SetForeground(false)
		r.fake.resetCounts()
		before := r.rl.Received()
		r.hubBefore, r.bytesBefore = r.rl.FromHub(), r.rl.Bytes()
		time.Sleep(30 * time.Minute)
		r.fake.setStatus("s2", "running")
		time.Sleep(30 * time.Minute)
		wait()
		phone := r.rl.Received() - before
		r.report("idle hour, phone in the background", phone, time.Hour)
		took := r.shownAfter(func() { SetForeground(true) }, "s2", StatusRunning)
		if os.Getenv("TRAFFIC_REPORT") != "" {
			fmt.Printf("== back in front after an hour: the change shown after %v on the relay's clock (network time aside)\n", took)
		}
		cancel()
		if pushHub() {
			if n > targetIdleFront {
				t.Errorf("an idle hour in front took %d relay messages; want at most %d", n, targetIdleFront)
			}
			if nBytes > targetIdleFrontBytes {
				t.Errorf("an idle hour in front took %d bytes; want at most %d", nBytes, targetIdleFrontBytes)
			}
			if bg > targetIdleBackground {
				t.Errorf("an idle hour in the background took %d relay messages; want at most %d", bg, targetIdleBackground)
			}
			if os.Getenv("TRAFFIC_POLLHUB") == "" && wakes > targetIdleWakeups {
				t.Errorf("the Hub's watch woke %d times in an idle hour; want at most %d", wakes, targetIdleWakeups)
			}
			if kept > targetWatchKept {
				t.Errorf("the Hub's watch keeps %d bytes for one device; want at most %d", kept, targetWatchKept)
			}
			want := targetChangeShown
			if os.Getenv("TRAFFIC_POLLHUB") != "" {
				want = targetChangeShownPolled
			}
			if changed > want {
				t.Errorf("a change on the Hub showed after %v; want within %v", changed, want)
			}
		} else if n >= 300 {
			t.Errorf("an idle hour in front took %d relay messages; want under 300", n)
		}
		if phone > targetIdlePhone {
			t.Errorf("a phone in the background for an hour cost %d relay messages; want at most %d", phone, targetIdlePhone)
		}
		if took > targetBackShown {
			t.Errorf("back in front, the change showed after %v; want within %v", took, targetBackShown)
		}
		if n := r.rl.Expired(); n != 0 {
			t.Errorf("the relay closed %d links for an expired token", n)
		}
	})
	freshForeground()
}

// shownAfter does do and returns how long until the page shows agent id
// with status.
func (r *trafficRig) shownAfter(do func(), id string, status Status) time.Duration {
	for len(r.shown) > 0 {
		<-r.shown
	}
	start := time.Now()
	do()
	for w := range r.shown {
		if slices.ContainsFunc(w.Agents, func(a Agent) bool { return a.ID == id && a.Status == status }) {
			break
		}
	}
	return time.Since(start)
}

// TestRelayTrafficStreaming: a phone with a conversation open while the
// agent writes its reply (10 events a second for a minute, a tool call
// every 10 seconds), then the turn ends.
func TestRelayTrafficStreaming(t *testing.T) {
	n, b := streamMinute(t, false)
	switch {
	case pushHub() && n*60/65 > targetStreamPerMin:
		t.Errorf("a minute of a streaming reply took %d relay messages in 65 s; want at most %d a minute", n, targetStreamPerMin)
	case pushHub() && b > targetStreamBytes:
		t.Errorf("a minute of a streaming reply took %d bytes; want at most %d", b, targetStreamBytes)
	case n > 100*65/60 && bundleBase != "":
		t.Errorf("a minute of a streaming reply took %d relay messages; want under 100 a minute", n)
	}
}

// TestRelayTrafficStreamingApprovals: the same, but each tool call asks
// for permission and is answered a second later (status events, each a
// read of the workspace).
func TestRelayTrafficStreamingApprovals(t *testing.T) {
	n, _ := streamMinute(t, true)
	if pushHub() && n > targetStreamApproval {
		t.Errorf("a minute of a streaming reply with approvals took %d relay messages; want at most %d", n, targetStreamApproval)
	} else if n > 200 {
		t.Errorf("a minute of a streaming reply with approvals took %d relay messages", n)
	}
}

func streamMinute(t *testing.T, approvals bool) (n, bytes int64) {
	return streamMinuteOn(t, approvals, "s1")
}

// TestRelayTrafficStreamingElsewhere: the same reply streaming while
// the phone shows the overview, the conversation opened once and left
// two minutes before: its stream goes only to a conversation on screen,
// so the phone hears of the status changes and nothing more.
func TestRelayTrafficStreamingElsewhere(t *testing.T) {
	n, _ := streamMinuteOn(t, false, "")
	if pushHub() && n > targetStreamElsewhere {
		t.Errorf("a reply streaming in a conversation not on screen took %d relay messages; want at most %d", n, targetStreamElsewhere)
	}
}

// streamMinuteOn is streamMinute with the page on open ("" the overview,
// s1 having been opened before).
func streamMinuteOn(t *testing.T, approvals bool, open string) (n, bytes int64) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	bubble(t, func(t *testing.T) {
		freshForeground()
		r := newTrafficRig(t)
		defer r.stop()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go r.page(ctx, open)
		_, _ = r.live.Session(ctx, "s1")
		r.settle()
		if open == "" {
			time.Sleep(2 * time.Minute) // left: no page reads it
			wait()
		}
		r.fake.resetCounts()
		before := r.rl.Received()
		r.hubBefore, r.bytesBefore = r.rl.FromHub(), r.rl.Bytes()
		sentBefore := r.fake.sent.Load()
		r.fake.setStatus("s1", "running")
		for i := range 600 {
			time.Sleep(100 * time.Millisecond)
			r.fake.emit("s1", "update", chunk("word "))
			call := "t" + strconv.Itoa(i/100)
			switch i % 100 {
			case 50:
				r.fake.emit("s1", "update", json.RawMessage(`{"update":{"sessionUpdate":"tool_call","toolCallId":"`+call+`","title":"Edit file","status":"pending"}}`))
				if approvals {
					r.fake.emit("s1", "permission", json.RawMessage(`{"id":"p`+call+`","title":"Edit file"}`))
					r.fake.setStatus("s1", "waiting")
				}
			case 60:
				if approvals {
					r.fake.emit("s1", "resolved", json.RawMessage(`{"id":"p`+call+`","outcome":"allow"}`))
					r.fake.setStatus("s1", "running")
				}
				r.fake.emit("s1", "update", json.RawMessage(`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"`+call+`","status":"completed"}}`))
			}
		}
		r.fake.emit("s1", "turn_end", json.RawMessage(`{"stop_reason":"end_turn"}`))
		r.fake.setStatus("s1", "idle")
		time.Sleep(5 * time.Second)
		wait()
		n, bytes = r.rl.Received()-before, r.rl.Bytes()-r.bytesBefore
		name := "a minute of a streaming reply, conversation open"
		if open == "" {
			name = "a minute of a streaming reply, conversation not on screen"
		}
		if approvals {
			name += ", an approval every 10 s"
		}
		r.report(name, n, 65*time.Second)
		if os.Getenv("TRAFFIC_REPORT") != "" {
			fmt.Printf("   the conversation's stream: %d bytes\n", r.fake.sent.Load()-sentBefore)
		}
		cancel()
	})
	freshForeground()
	return n, bytes
}

// bundleBase is the Hub's bundling service; "" plays a Hub without
// bundles (TRAFFIC_NOBUNDLE=1).
var bundleBase = func() string {
	if os.Getenv("TRAFFIC_NOBUNDLE") != "" {
		return ""
	}
	return "http://" + remote.ServiceHub
}()

// TestRelayTrafficStreamingBackground: a phone with a conversation
// streaming goes to the background: its stream stops at once (nothing
// more comes from the Hub but the stream's end and the link's own
// frames), and it lets its relay link go ParkAfter later.
func TestRelayTrafficStreamingBackground(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	var n, b int64
	bubble(t, func(t *testing.T) {
		freshForeground()
		StopWhenAway(true)
		defer StopWhenAway(false)
		r := newTrafficRig(t)
		defer r.stop()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go r.page(ctx, "s1")
		_, _ = r.live.Session(ctx, "s1")
		r.settle()
		r.fake.setStatus("s1", "running")
		emit := func(d time.Duration) {
			for range int(d / (100 * time.Millisecond)) {
				time.Sleep(100 * time.Millisecond)
				r.fake.emit("s1", "update", chunk("word "))
			}
		}
		emit(10 * time.Second)
		wait()
		SetForeground(false)
		before := r.rl.Received()
		r.hubBefore, r.bytesBefore = r.rl.FromHub(), r.rl.Bytes()
		sentBefore := r.fake.sent.Load()
		emit(time.Minute)
		wait()
		n, b = r.rl.Received()-before, r.rl.Bytes()-r.bytesBefore
		r.report("the first background minute, a reply streaming", n, time.Minute)
		if os.Getenv("TRAFFIC_REPORT") != "" {
			fmt.Printf("   the conversation's stream: %d bytes\n", r.fake.sent.Load()-sentBefore)
		}
		cancel()
	})
	freshForeground()
	if n > 6 || b > 2<<10 {
		t.Errorf("the first background minute cost %d relay messages, %d bytes; want the stream stopped at once", n, b)
	}
}
