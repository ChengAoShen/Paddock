package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

// fakePlan is a MiniMax-shaped token plan upstream: left is the 5-hour
// window's percent left; hits counts the usage reads; slow holds each
// read that long.
type fakePlan struct {
	left atomic.Int64
	hits atomic.Int64
	slow time.Duration
}

func (f *fakePlan) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		if f.slow > 0 {
			select {
			case <-time.After(f.slow):
			case <-r.Context().Done():
			}
		}
		end := time.Now().Add(2 * time.Hour).Truncate(time.Hour).UnixMilli()
		fmt.Fprintf(w, `{"model_remains":[{"model_name":"general","start_time":%d,"end_time":%d,"current_interval_remaining_percent":%d,"current_interval_status":1}],
			"base_resp":{"status_code":0,"status_msg":"success"}}`, end-5*3600*1000, end, f.left.Load())
	}))
	t.Cleanup(srv.Close)
	return srv
}

func planProvider(id, base string) config.Provider {
	return config.Provider{ID: id, Preset: "minimax", Keys: []string{"sk-test-key-" + id},
		Endpoints: map[string]string{"chat": base + "/v1", "anthropic": base + "/anthropic"}}
}

func planGateway(t *testing.T, ps ...config.Provider) *Gateway {
	t.Helper()
	f := false
	g, errs := New(&config.Config{Discover: &f, Providers: ps}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	return g
}

// setClock makes pool.Now return *at for the test.
func setClock(t *testing.T, at *time.Time) {
	old := pool.Now
	pool.Now = func() time.Time { return *at }
	t.Cleanup(func() { pool.Now = old })
}

func statusOf(t *testing.T, g *Gateway) AccountStatus {
	t.Helper()
	s := g.Snapshot()
	if len(s.Providers) == 0 || len(s.Providers[0].Accounts) == 0 {
		t.Fatalf("no account: %+v", s)
	}
	return s.Providers[0].Accounts[0]
}

// After a restart the windows last read are shown at once, marked stale
// with the time they were read, until the first read of this run; a read
// that finds the same windows writes nothing, one that finds others does.
func TestRestartShowsLastWindows(t *testing.T) {
	plan := &fakePlan{}
	plan.left.Store(70)
	up := plan.serve(t)
	clock := time.Now()
	setClock(t, &clock)
	state := filepath.Join(t.TempDir(), "state.json")

	g1 := planGateway(t, planProvider("mm", up.URL))
	g1.PollUsage(context.Background())
	read := clock
	if a := statusOf(t, g1); len(a.Windows) != 1 || a.Stale {
		t.Fatalf("first run: %+v", a)
	}
	if err := g1.SaveState(state); err != nil { // the save on the way out
		t.Fatal(err)
	}

	clock = clock.Add(3 * time.Minute)
	g2 := planGateway(t, planProvider("mm", up.URL))
	if err := g2.LoadState(state); err != nil {
		t.Fatal(err)
	}
	a := statusOf(t, g2)
	if len(a.Windows) != 1 || a.Windows["interval"].UsedPercent != 30 || !a.Stale || !a.Updated.Equal(read) {
		t.Fatalf("after the restart, before a read: stale %v updated %v (read %v) windows %+v", a.Stale, a.Updated, read, a.Windows)
	}
	g2.PollUsage(context.Background())
	if a := statusOf(t, g2); a.Stale || !a.Updated.Equal(clock) {
		t.Fatalf("read, still stale: %+v", a)
	}

	// the periodic save: the same windows read again change no byte
	before, _ := os.ReadFile(state)
	clock = clock.Add(UsageEvery)
	g2.PollUsage(context.Background())
	if err := g2.saveState(state, true); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(state); !bytes.Equal(before, after) {
		t.Fatalf("a read that changed nothing wrote the state:\n%s\n%s", before, after)
	}
	plan.left.Store(40)
	g2.PollUsage(context.Background())
	if err := g2.saveState(state, true); err != nil {
		t.Fatal(err)
	}
	var saved map[string]pool.Snapshot
	b, _ := os.ReadFile(state)
	json.Unmarshal(b, &saved)
	for _, s := range saved {
		if s.Windows["interval"].UsedPercent != 60 || !s.Updated.Equal(clock) {
			t.Fatalf("a changed read not saved with its time: %+v", s)
		}
	}
}

// A cooldown or a used-up window whose time has passed is over, whatever
// the last read said: the status reckons with the clock.
func TestExpiredRestIsOver(t *testing.T) {
	clock := time.Now()
	setClock(t, &clock)
	g := planGateway(t, planProvider("mm", "http://127.0.0.1:9"))
	acct := g.provs()[0].Accounts()[0]
	acct.State.Fail(pool.FailRate, clock.Add(time.Minute))
	acct.State.SetWindow("weekly", pool.Window{Kind: pool.KindWeek, Minutes: 7 * 24 * 60, UsedPercent: 100, ResetAt: clock.Add(2 * time.Minute)})
	if a := statusOf(t, g); a.RestUntil.IsZero() {
		t.Fatalf("not resting: %+v", a)
	}
	clock = clock.Add(90 * time.Second)
	if a := statusOf(t, g); !a.RestUntil.Equal(clock.Add(30*time.Second)) || a.RestWhy != pool.FailQuota.String() {
		t.Fatalf("the cooldown over, the week used up: %v %q", a.RestUntil, a.RestWhy)
	}
	clock = clock.Add(time.Minute)
	if a := statusOf(t, g); !a.RestUntil.IsZero() {
		t.Fatalf("resting after every reset passed: %v %q", a.RestUntil, a.RestWhy)
	}
}

// Every provider's first read starts at once, a little apart: a slow
// vendor does not hold back the others' (it held each later one up to 20
// seconds after a start).
func TestFirstReadsStartTogether(t *testing.T) {
	slow, fast := &fakePlan{slow: 3 * time.Second}, &fakePlan{}
	slow.left.Store(50)
	fast.left.Store(80)
	g := planGateway(t, planProvider("slow", slow.serve(t).URL), planProvider("fast", fast.serve(t).URL))
	if g.provs()[0].ID() != "slow" {
		t.Fatal("the slow vendor is not read first")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	state := filepath.Join(t.TempDir(), "state.json")
	go func() { g.Run(ctx, state); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for fast.hits.Load() == 0 || len(g.provider("fast").Accounts()[0].State.Snapshot().Windows) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the fast vendor's first read waited for the slow one")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if slow.hits.Load() != 1 {
		t.Fatalf("the slow vendor was read %d times", slow.hits.Load())
	}
	cancel()
	<-done
}

// The page asks for a read when it opens: one starts when what it would
// show is older than UsageEvery, not when it is fresh, not while one runs.
func TestPageAsksForARead(t *testing.T) {
	plan := &fakePlan{}
	plan.left.Store(70)
	clock := time.Now()
	setClock(t, &clock)
	g := planGateway(t, planProvider("mm", plan.serve(t).URL))
	h := g.Handler()
	ask := func() bool {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/paddock/usage/refresh", nil))
		var out struct{ Reading bool }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != 200 || err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return out.Reading
	}
	waitHits := func(n int64) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); plan.hits.Load() < n; {
			if time.Now().After(deadline) {
				t.Fatalf("%d reads, want %d", plan.hits.Load(), n)
			}
			time.Sleep(10 * time.Millisecond)
		}
		g.pollMu.Lock() // the read is over
		g.pollMu.Unlock()
	}
	if !ask() {
		t.Fatal("never read, yet no read")
	}
	waitHits(1)
	clock = clock.Add(time.Minute)
	if ask() {
		t.Fatal("fresh, yet read again")
	}
	clock = clock.Add(UsageEvery)
	if !ask() {
		t.Fatal("old, yet no read")
	}
	waitHits(2)
	if ask() {
		t.Fatal("read twice within refreshGap")
	}
}

// The Refresh button forces a read: fresh data is read again, an account
// that could not be read is tried again, but not twice within forceGap.
func TestRefreshButtonForcesARead(t *testing.T) {
	plan := &fakePlan{}
	plan.left.Store(70)
	clock := time.Now()
	setClock(t, &clock)
	g := planGateway(t, planProvider("mm", plan.serve(t).URL))
	h := g.Handler()
	ask := func(q string) bool {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/paddock/usage/refresh"+q, nil))
		var out struct{ Reading bool }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != 200 || err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return out.Reading
	}
	wait := func(n int64) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); plan.hits.Load() < n; {
			if time.Now().After(deadline) {
				t.Fatalf("%d reads, want %d", plan.hits.Load(), n)
			}
			time.Sleep(10 * time.Millisecond)
		}
		g.pollMu.Lock()
		g.pollMu.Unlock()
	}
	if !ask("") {
		t.Fatal("no first read")
	}
	wait(1)
	clock = clock.Add(time.Minute) // fresh: the page's own ask reads nothing
	if ask("") {
		t.Fatal("fresh data was read again without the button")
	}
	if !ask("?force=1") {
		t.Fatal("the button did not read fresh data again")
	}
	wait(2)
	if ask("?force=1") {
		t.Fatal("two forced reads within forceGap")
	}
	clock = clock.Add(forceGap + time.Second)
	if !ask("?force=1") {
		t.Fatal("no forced read after forceGap")
	}
	wait(3)
}
