package remote

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// With change signals the Hub reads what a device watches only after a
// signal (and for the safety reads): idle, its watch sleeps; a signal is
// told within watchSettle and a round trip.
func TestWatchSignals(t *testing.T) {
	safe, all := watchSafeEvery, watchSafeAll
	watchSafeEvery, watchSafeAll = 400*time.Millisecond, time.Hour
	t.Cleanup(func() { watchSafeEvery, watchSafeAll = safe, all })
	e := newEnv(t)
	e.srv.UseChanges()
	var mu sync.Mutex
	status, model := "idle", "a"
	serve := func(w http.ResponseWriter, body string) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, body)
	}
	e.srv.Handle(ServiceAgentd, pairing.PermView, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		serve(w, fmt.Sprintf(`[{"id":"s1","status":%q}]`, status))
	}))
	e.srv.Handle(ServiceGateway, pairing.PermView, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		serve(w, fmt.Sprintf(`[{"id":%q}]`, model))
	}))
	dev, store, rec := e.pair(t, pairing.PermView, relay.RouteLAN)
	notices := make(chan Message, 16)
	c := connect(t, dev, store, rec, relay.RouteLAN, func(m Message) {
		if m.T == "notify" {
			notices <- m
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	gets := []BundleGet{{URL: "http://agentd/v1/sessions"}, {URL: "http://gateway/v1/models"}}
	var out BundleResponse
	if err := c.Send(ctx, http.MethodPost, "http://hub/v1/bundle", BundleRequest{Get: gets, Watch: true}, &out); err != nil {
		t.Fatal(err)
	}
	// agentd's answer changes without a signal: not read (its signals
	// cover it); the gateway's is read by the safety reads.
	_, reads0, _ := e.srv.WatchStats()
	mu.Lock()
	status, model = "running", "b"
	mu.Unlock()
	select {
	case m := <-notices:
		if len(m.Parts) != 1 || m.Parts[0].URL != "http://gateway/v1/models" {
			t.Fatalf("told without a signal: %+v", m)
		}
	case <-time.After(3 * watchSafeEvery):
		t.Fatal("the safety read did not tell the gateway's change")
	}
	_, reads1, _ := e.srv.WatchStats()
	if n := reads1 - reads0; n > 4 {
		t.Fatalf("%d reads for one safety read of one answer", n)
	}
	// A signal: agentd's answer is told at once.
	start := time.Now()
	e.srv.Changed()
	select {
	case m := <-notices:
		if len(m.Parts) != 1 || m.Parts[0].URL != "http://agentd/v1/sessions" {
			t.Fatalf("told: %+v", m)
		}
		if took := time.Since(start); took > watchSettle+500*time.Millisecond {
			t.Fatalf("told %v after the signal", took)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a signal's change was not told")
	}
	// Idle (no signal): the watch wakes for the safety reads only.
	w0, _, _ := e.srv.WatchStats()
	time.Sleep(time.Second)
	if w, _, _ := e.srv.WatchStats(); w-w0 > int64(time.Second/watchSafeEvery)+1 {
		t.Fatalf("the watch woke %d times in an idle second (safety reads every %v)", w-w0, watchSafeEvery)
	}
}

// The answers kept for differences are compressed and bounded per
// device; past the bound the least recently kept go, and a change of one
// gone is sent whole (no base). Logs the bytes kept for 1 and 3 devices
// (go test -v -run TestWatchMemory).
func TestWatchMemory(t *testing.T) {
	e := newEnv(t)
	bodies := map[string]string{}
	var mu sync.Mutex
	// Answers as a busy Hub's: 200 sessions (≈80 KB), a snapshot, events,
	// the library, and some small ones; 24 in all.
	list := func(n int, f func(i int) string) string {
		var b strings.Builder
		b.WriteString("[")
		for i := range n {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(f(i))
		}
		b.WriteString("]")
		return b.String()
	}
	bodies["/v1/sessions"] = list(200, func(i int) string {
		return fmt.Sprintf(`{"id":"%08x","agent":"claude","agent_name":"Claude Code","dir":"/Users/me/src/project-%d","status":"idle","title":"Task %d: change the part %d of the app","created":"2026-12-%02dT10:%02d:00Z","model":"opus","effort":"auto"}`, i*2654435761, i%17, i, i*7, i%28+1, i%60)
	})
	bodies["/v1/snapshot"] = list(120, func(i int) string {
		return fmt.Sprintf(`{"team":"team-%d","task":"Task %d","step":%d,"of":%d,"members":["m%d","m%d"],"state":"working"}`, i%9, i, i%5, 5, i, i+1)
	})
	bodies["/v1/events"] = list(150, func(i int) string {
		return fmt.Sprintf(`{"seq":%d,"kind":"status","session":"%08x","at":"2026-12-15T09:%02d:%02dZ"}`, i, i*40503, i%60, i*7%60)
	})
	bodies["/v1/library"] = list(100, func(i int) string {
		return fmt.Sprintf(`{"name":"skill-%d","kind":"skill","about":"Does the thing number %d for the agent when asked","version":"1.%d.0"}`, i, i, i%9)
	})
	for i := range 20 {
		bodies[fmt.Sprintf("/v1/small/%d", i)] = fmt.Sprintf(`{"part":%d,"items":[{"a":1,"b":"two","c":[3,4,5]},{"a":6,"b":"seven"}],"note":"a small answer of a few hundred bytes, %d"}`, i, i)
	}
	e.srv.Handle(ServiceAgentd, pairing.PermView, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, bodies[r.URL.Path])
	}))
	var gets []BundleGet
	raw := 0
	for p, b := range bodies {
		gets = append(gets, BundleGet{URL: "http://agentd" + p})
		raw += len(b) + 1
	}
	before := heap()
	var kept1 int
	for n := 1; n <= 3; n++ {
		dev, store, rec := e.pair(t, pairing.PermView, relay.RouteLAN)
		c := connect(t, dev, store, rec, relay.RouteLAN, nil)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		var out BundleResponse
		err := c.Send(ctx, http.MethodPost, "http://hub/v1/bundle", BundleRequest{Get: gets, Watch: true}, &out)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		_, _, kept := e.srv.WatchStats()
		if n == 1 {
			kept1 = kept
		}
		if kept > n*(watchKeepAll+64<<10) {
			t.Fatalf("%d devices: %d bytes kept", n, kept)
		}
		t.Logf("%d device(s): the watches keep %d bytes (the answers as they are: %d a device, kept so before); heap %+d KB",
			n, kept, raw, (heap()-before)>>10)
	}
	if kept1 > 256<<10 {
		t.Fatalf("one device's watch keeps %d bytes", kept1)
	}
}

func heap() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// keep: past watchKeepAll the least recently kept answer goes; its next
// change is sent whole.
func TestWatchKeepBound(t *testing.T) {
	w := &watchSet{entries: map[string]*watchEntry{}}
	big := func(seed int) []byte {
		// 150 KB of pseudo-random hex: zstd at its fastest leaves it as it is
		var b strings.Builder
		x := uint32(seed*7919 + 1)
		for b.Len() < 150<<10 {
			x ^= x << 13
			x ^= x >> 17
			x ^= x << 5
			fmt.Fprintf(&b, "%08x", x)
		}
		return []byte(b.String())
	}
	a, b, c := &watchEntry{}, &watchEntry{}, &watchEntry{}
	w.entries["a"], w.entries["b"], w.entries["c"] = a, b, c
	w.keep(a, big(1))
	w.keep(b, big(2))
	if a.z == nil || b.z == nil {
		t.Fatal("not kept")
	}
	w.keep(c, big(3))
	if a.z != nil || b.z == nil || c.z == nil {
		t.Fatalf("not the least recently kept that went: a %v b %v c %v", a.z != nil, b.z != nil, c.z != nil)
	}
	if w.kept > watchKeepAll {
		t.Fatalf("%d kept, past %d", w.kept, watchKeepAll)
	}
	if got := b.base(); string(got) != string(big(2)) {
		t.Fatal("a kept answer does not come back as it was")
	}
	if a.base() != nil {
		t.Fatal("an answer let go has a base")
	}
}

// A device on the LAN that goes to the background says so (Client.Away):
// the Hub tells it nothing then, and its next bundle brings what it
// missed.
func TestWatchAwayLAN(t *testing.T) {
	e := newEnv(t)
	e.srv.UseChanges()
	var mu sync.Mutex
	status := "idle"
	e.srv.Handle(ServiceAgentd, pairing.PermView, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `[{"id":"s1","status":%q}]`+"\n", status)
	}))
	dev, store, rec := e.pair(t, pairing.PermView, relay.RouteLAN)
	notices := make(chan Message, 16)
	c := connect(t, dev, store, rec, relay.RouteLAN, func(m Message) {
		if m.T == "notify" {
			notices <- m
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	gets := []BundleGet{{URL: "http://agentd/v1/sessions"}}
	var out BundleResponse
	if err := c.Send(ctx, http.MethodPost, "http://hub/v1/bundle", BundleRequest{Get: gets, Watch: true}, &out); err != nil {
		t.Fatal(err)
	}
	c.Away(true)
	away := func() bool {
		for _, si := range e.srv.Sessions() {
			if _, here := e.srv.watches(si.session); here {
				return false
			}
		}
		return true
	}
	for deadline := time.Now().Add(3 * time.Second); !away(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the Hub did not hear the device went away")
		}
	}
	mu.Lock()
	status = "running"
	mu.Unlock()
	e.srv.Changed()
	select {
	case m := <-notices:
		t.Fatalf("told while away: %+v", m)
	case <-time.After(500 * time.Millisecond):
	}
	c.Away(false)
	if err := c.Send(ctx, http.MethodPost, "http://hub/v1/bundle", BundleRequest{Get: []BundleGet{}, Watch: true}, &out); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-notices:
		if len(m.Parts) != 1 || m.Parts[0].URL != "http://agentd/v1/sessions" {
			t.Fatalf("told when back: %+v", m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the change made while away was not told when back")
	}
}
