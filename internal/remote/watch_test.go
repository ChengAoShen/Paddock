package remote

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/zdelta"
)

// A watched bundle: the Hub tells the session when an answer changed,
// with the new answer as a difference from the one the device has, and
// says nothing while nothing changes (clocks that move on every read
// aside). An answer too long to carry is named. A device from before (no
// watch) is told nothing.
func TestWatch(t *testing.T) {
	fastWatch(t)
	e := newEnv(t)
	var mu sync.Mutex
	status := "idle"
	long := ""
	e.srv.Handle("w", pairing.PermView, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/sessions":
			var b strings.Builder
			b.WriteString("[")
			for i := range 40 {
				st := "idle"
				if i == 7 {
					st = status
				}
				fmt.Fprintf(&b, `{"id":"s%d","status":%q,"title":"A task of some length %d"},`, i, st, i)
			}
			b.WriteString(`{"id":"end"}]`)
			fmt.Fprintln(w, b.String())
		case "/v1/snapshot":
			fmt.Fprintf(w, `{"built":%q,"agents":[]}`+"\n", time.Now().Format(time.RFC3339Nano))
		case "/v1/big":
			fmt.Fprintf(w, "%q\n", long)
		}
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
	urls := []string{"http://w/v1/sessions", "http://w/v1/snapshot", "http://w/v1/big"}
	var out BundleResponse
	gets := make([]BundleGet, len(urls))
	for i, u := range urls {
		gets[i] = BundleGet{URL: u}
	}
	if err := c.Send(ctx, http.MethodPost, "http://hub/v1/bundle", BundleRequest{Get: gets, Watch: true}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Watch == "" {
		t.Fatal("a watched bundle named no watch")
	}
	have := map[string][]byte{}
	tags := map[string]string{}
	for i, a := range out.Answers {
		have[urls[i]], tags[urls[i]] = a.JSON, a.ETag
		if BundleETag(a.JSON) != a.ETag {
			t.Fatalf("%s: the tag is not of the JSON the device keeps", urls[i])
		}
	}
	// Nothing changes (the snapshot's clock aside): nothing is told.
	select {
	case m := <-notices:
		t.Fatalf("told of no change: %+v", m)
	case <-time.After(watchColdEvery + 2*watchHotEvery):
	}
	// One status changes: a small difference, applied onto what it has.
	mu.Lock()
	status = "running"
	mu.Unlock()
	var m Message
	select {
	case m = <-notices:
	case <-time.After(watchColdEvery + 3*watchHotEvery): // "w" is not among the reads checked every second
		t.Fatal("not told of a change")
	}
	if m.Watch != out.Watch || len(m.Parts) != 1 || m.Parts[0].URL != urls[0] || len(m.Changed) != 0 {
		t.Fatalf("notice: %+v", m)
	}
	p := m.Parts[0]
	if p.Base != tags[urls[0]] || len(p.Z) > 80 {
		t.Fatalf("not a small difference from what the device has: base %q, %d bytes", p.Base, len(p.Z))
	}
	body, err := zdelta.Decode(p.Z, have[urls[0]], 1<<20)
	if err != nil || !strings.Contains(string(body), `"running"`) || BundleETag(body) != p.ETag {
		t.Fatalf("the difference does not make the answer: %v %s", err, body)
	}
	// An answer too long to carry is named (cold: within watchColdEvery,
	// at once after a write through the Hub).
	mu.Lock()
	for len(long) < watchInline*4 {
		long += fmt.Sprintf("%x", time.Now().UnixNano()*int64(len(long)+1))
	}
	mu.Unlock()
	select {
	case m = <-notices:
	case <-time.After(watchColdEvery + 3*watchHotEvery):
		t.Fatal("not told of a long change")
	}
	if len(m.Changed) != 1 || m.Changed[0] != urls[2] {
		t.Fatalf("a long change: %+v", m)
	}
	// and it is not named again until read
	select {
	case m := <-notices:
		t.Fatalf("named twice: %+v", m)
	case <-time.After(watchColdEvery + 2*watchHotEvery):
	}
}

// A device that asks no watch (0.0.21) is told nothing.
func TestWatchNotAsked(t *testing.T) {
	fastWatch(t)
	e := newEnv(t)
	n := 0
	var mu sync.Mutex
	e.srv.Handle("w", pairing.PermView, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		fmt.Fprintf(w, "%d", n)
		mu.Unlock()
	}))
	dev, store, rec := e.pair(t, pairing.PermView, relay.RouteLAN)
	told := make(chan Message, 4)
	c := connect(t, dev, store, rec, relay.RouteLAN, func(m Message) {
		if m.T == "notify" {
			told <- m
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out BundleResponse
	if err := c.Send(ctx, http.MethodPost, "http://hub/v1/bundle", BundleRequest{Get: []BundleGet{{URL: "http://w/x"}}}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Watch != "" {
		t.Fatalf("a watch for a bundle that asked none: %q", out.Watch)
	}
	select {
	case m := <-told:
		t.Fatalf("told: %+v", m)
	case <-time.After(3 * watchHotEvery):
	}
}

func TestWatchSig(t *testing.T) {
	a := watchSig([]byte(`{"built":"2026-01-01T00:00:00Z","nodes":[{"name":"a","last_seen":"x","info":{"load":0.31}}]}`))
	b := watchSig([]byte(`{"built":"2026-01-02T00:00:00Z","nodes":[{"name":"a","last_seen":"y","info":{"load":0.32}}]}`))
	c := watchSig([]byte(`{"built":"2026-01-02T00:00:00Z","nodes":[{"name":"b","last_seen":"y","info":{"load":0.32}}]}`))
	if a != b || a == c {
		t.Fatalf("clocks counted, or a change not: %s %s %s", a, b, c)
	}
}

// fastWatch shortens the watch's checks for a test.
func fastWatch(t *testing.T) {
	hot, cold := watchHotEvery, watchColdEvery
	watchHotEvery, watchColdEvery = 50*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { watchHotEvery, watchColdEvery = hot, cold })
}

// Away: ParkAfter later the relay link is let go and the Hub sees the
// device leave (it tells it nothing); back, the same session goes on
// without a new handshake, and what changed meanwhile is told.
func TestAwayParks(t *testing.T) {
	fastWatch(t)
	old := ParkAfter
	ParkAfter = 100 * time.Millisecond
	t.Cleanup(func() { ParkAfter = old })
	e := newEnv(t)
	var mu sync.Mutex
	n := 0
	e.srv.Handle("w", pairing.PermView, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		fmt.Fprintf(w, "%d", n)
		mu.Unlock()
	}))
	dev, store, rec := e.pair(t, pairing.PermView, relay.RouteRelay)
	told := make(chan Message, 8)
	c := connect(t, dev, store, rec, relay.RouteRelay, func(m Message) {
		if m.T == "notify" {
			told <- m
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var out BundleResponse
	if err := c.Send(ctx, http.MethodPost, "http://hub/v1/bundle", BundleRequest{Get: []BundleGet{{URL: "http://w/x"}}, Watch: true}, &out); err != nil {
		t.Fatal(err)
	}
	ms := c.live()
	c.Away(true)
	peer := pairing.DeviceSubject(rec.DeviceID)
	deadline := time.Now().Add(5 * time.Second)
	for e.link.PeerOnline(peer) {
		if time.Now().After(deadline) {
			t.Fatal("the relay link was not let go")
		}
		time.Sleep(10 * time.Millisecond)
	}
	before := e.rl.Received()
	mu.Lock()
	n = 1
	mu.Unlock()
	time.Sleep(2 * watchColdEvery)
	if got := e.rl.Received() - before; got != 0 {
		t.Fatalf("%d relay messages while away", got)
	}
	c.Away(false)
	select {
	case m := <-told:
		if len(m.Parts) != 1 || string(m.Parts[0].JSON) != "1" && len(m.Parts[0].Z) == 0 {
			t.Fatalf("told: %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not told back in front what changed while away")
	}
	if c.live() != ms {
		t.Fatal("a new session after coming back")
	}
}
