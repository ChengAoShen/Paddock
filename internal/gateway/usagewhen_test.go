package gateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/providers"
)

// fakeUsage is a provider whose usage reads are counted, not sent: each
// account's read sets its 5-hour window to used[id] (10 when not set).
type fakeUsage struct {
	id, kind string
	accts    []*providers.Account
	mu       sync.Mutex
	used     map[string]float64
	all      int            // PollUsage calls
	one      map[string]int // PollAccountUsage calls by account
}

func newFakeUsage(id, kind string, ids ...string) *fakeUsage {
	f := &fakeUsage{id: id, kind: kind, used: map[string]float64{}, one: map[string]int{}}
	for _, a := range ids {
		f.accts = append(f.accts, &providers.Account{ID: a, Label: a})
	}
	return f
}

func (f *fakeUsage) ID() string                                 { return f.id }
func (f *fakeUsage) Kind() string                               { return f.kind }
func (f *fakeUsage) Accounts() []*providers.Account             { return f.accts }
func (f *fakeUsage) Models(context.Context) []string            { return []string{"m"} }
func (f *fakeUsage) Formats(string) []providers.Format          { return nil }
func (f *fakeUsage) Observe(*providers.Account, *http.Response) {}
func (f *fakeUsage) Build(context.Context, *providers.Account, providers.Request) (*http.Request, error) {
	return nil, errors.New("not sent")
}

func (f *fakeUsage) set(a *providers.Account) {
	f.mu.Lock()
	u, ok := f.used[a.ID]
	f.mu.Unlock()
	if !ok {
		u = 10
	}
	a.State.SetWindow("five_hour", pool.Window{Kind: pool.Kind5h, Minutes: 300, UsedPercent: u, ResetAt: pool.Now().Add(4 * time.Hour)})
}

func (f *fakeUsage) PollUsage(context.Context) error {
	f.mu.Lock()
	f.all++
	f.mu.Unlock()
	for _, a := range f.accts {
		f.set(a)
	}
	return nil
}

func (f *fakeUsage) PollAccountUsage(_ context.Context, id string) error {
	f.mu.Lock()
	f.one[id]++
	f.mu.Unlock()
	for _, a := range f.accts {
		if a.ID == id {
			f.set(a)
		}
	}
	return nil
}

func (f *fakeUsage) counts() (all int, one map[string]int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	one = map[string]int{}
	for k, v := range f.one {
		one[k] = v
	}
	return f.all, one
}

// usageGateway is a gateway with f as its only provider.
func usageGateway(t *testing.T, f *fakeUsage) *Gateway {
	t.Helper()
	off := false
	g, errs := New(&config.Config{Discover: &off}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	g.providers = append(g.providers, f)
	g.byID[f.ID()] = f
	return g
}

// running starts g.Run in the bubble; the returned func stops it.
func running(t *testing.T, g *Gateway) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	state := filepath.Join(t.TempDir(), "state.json")
	go func() { g.Run(ctx, state); close(done) }()
	synctest.Wait()
	return func() { cancel(); <-done }
}

func postG(t *testing.T, g *Gateway, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	return rec
}

// Nobody looks and no turn runs: every account is read once at start,
// then once per IdleUsageEvery, not every five minutes.
func TestIdleReadsSeldom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeUsage("c", "claude", "a", "b")
		g := usageGateway(t, f)
		stop := running(t, g)
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		stop()
		all, one := f.counts()
		if want := 1 + int(3*time.Hour/IdleUsageEvery); all > want || all < want-1 {
			t.Fatalf("%d reads in 3 hours idle, want about %d", all, want)
		}
		if len(one) != 0 {
			t.Fatalf("single reads with nothing asking: %v", one)
		}
	})
}

// While a client looks (the Quotas page or an account chip, saying so
// every minute), every account is read every UsageEvery; once it stops,
// reads fall back to IdleUsageEvery. Looking again after a while reads at
// once.
func TestWatchedReadsEveryFiveMinutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeUsage("c", "claude", "a")
		g := usageGateway(t, f)
		stop := running(t, g)
		defer stop()
		for range 30 { // 30 minutes on screen
			postG(t, g, "/paddock/usage/refresh", "")
			time.Sleep(time.Minute)
			synctest.Wait()
		}
		all, _ := f.counts()
		if want := 1 + int(30*time.Minute/UsageEvery); all < want-1 || all > want {
			t.Fatalf("%d reads in 30 minutes watched, want about %d", all, want)
		}
		time.Sleep(time.Hour) // nobody looks
		synctest.Wait()
		after, _ := f.counts()
		if n := after - all; n > int(time.Hour/IdleUsageEvery)+1 {
			t.Fatalf("%d reads in the hour after looking stopped", n)
		}
		time.Sleep(10 * time.Minute)
		before, _ := f.counts()
		rec := postG(t, g, "/paddock/usage/refresh", "")
		synctest.Wait()
		if now, _ := f.counts(); now != before+1 || !strings.Contains(rec.Body.String(), `"reading":true`) {
			t.Fatalf("looking again at old numbers: %d reads, %s", now-before, rec.Body)
		}
	})
}

// A turn on an account ends: that account alone is read, a moment after;
// another turn's end soon after reads nothing more.
func TestTurnEndReadsThatAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeUsage("c", "claude", "a", "b")
		g := usageGateway(t, f)
		stop := running(t, g)
		defer stop()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		postG(t, g, "/paddock/direct/turned", `{"kind":"claude","account":"c/a"}`)
		time.Sleep(turnReadLag + time.Second)
		synctest.Wait()
		if _, one := f.counts(); one["a"] != 1 || one["b"] != 0 {
			t.Fatalf("after a's turn: %v", one)
		}
		time.Sleep(time.Minute)
		postG(t, g, "/paddock/direct/turned", `{"kind":"claude","account":"c/a"}`)
		time.Sleep(turnReadLag + time.Second)
		synctest.Wait()
		if _, one := f.counts(); one["a"] != 1 {
			t.Fatalf("read again within turnReadGap: %v", one)
		}
		time.Sleep(turnReadGap)
		postG(t, g, "/paddock/direct/turned", `{"kind":"claude","account":"c/a"}`)
		time.Sleep(turnReadLag + time.Second)
		synctest.Wait()
		if _, one := f.counts(); one["a"] != 2 {
			t.Fatalf("not read after turnReadGap: %v", one)
		}
	})
}

// A direct session ran out on a: before the next account is picked, the
// others not read lately are read, so the pick does not move to one that
// ran out meanwhile (b, at 10 % when last read, now used up): it moves to
// c.
func TestSwitchReadsBeforeItPicks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeUsage("c", "claude", "a", "b", "x")
		g := usageGateway(t, f)
		stop := running(t, g)
		defer stop()
		f.mu.Lock()
		f.used["a"], f.used["b"], f.used["x"] = 5, 100, 60
		f.mu.Unlock()
		// what the Hub knows, read 20 minutes ago: b least used
		for _, a := range f.accts {
			a.State.SetWindow("five_hour", pool.Window{Kind: pool.Kind5h, Minutes: 300, UsedPercent: map[string]float64{"a": 5, "b": 10, "x": 60}[a.ID], ResetAt: pool.Now().Add(4 * time.Hour)})
		}
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		if d := g.directPick("claude", "m", []string{"c/a"}, true); d.Next != "c/b" {
			t.Fatalf("before: next %q", d.Next)
		}
		postG(t, g, "/paddock/direct/spent", `{"kind":"claude","account":"c/a"}`)
		d := g.directPick("claude", "m", []string{"c/a"}, false)
		if d.Next != "c/x" {
			t.Fatalf("moved to %q, want c/x", d.Next)
		}
		if _, one := f.counts(); one["a"] != 0 || one["b"] != 1 || one["x"] != 1 {
			t.Fatalf("reads: %v", one)
		}
	})
}
