package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// handlerTransport serves requests in process: host "agentd" or
// "gateway" of the fake (synctest allows no real network).
type handlerTransport map[string]http.Handler

func (t handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	h := t[r.URL.Host]
	if h == nil {
		return nil, fmt.Errorf("no host %s", r.URL.Host)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec.Result(), nil
}

// This machine's workspace with agentd's change signals (the desktop app
// hosting agentd): read after a signal, every localSafety in front, and
// not at all while hidden but after a signal; shown, read at once.
func TestLocalLiveSignals(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		freshForeground()
		fake := newTrafficHub()
		var mu sync.Mutex
		var fns []func(string)
		signal := func() {
			mu.Lock()
			defer mu.Unlock()
			for _, fn := range fns {
				fn("event")
			}
		}
		fake.changed = signal
		before := os.Getenv("TRAFFIC_NOSIGNALS") != "" // as before 0.0.22: no signals
		hc := &http.Client{Transport: handlerTransport{"agentd": fake.agentd(), "gateway": fake.gateway()}}
		o := LiveOptions{Agentd: "http://agentd", Gateway: "http://gateway", HTTP: hc,
			Changes: func(fn func(string)) func() {
				mu.Lock()
				fns = append(fns, fn)
				mu.Unlock()
				return func() {}
			}}
		if before {
			o.Changes = nil
		}
		l := NewLive(o)
		defer l.Close()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		shown := make(chan *Workspace, 4)
		changes := l.Changes(ctx)
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case ch := <-changes:
					if ch.Kind == "workspace" && ch.Workspace != nil {
						select {
						case shown <- ch.Workspace:
						default:
						}
					}
				}
			}
		}()
		reads := func() int {
			n := 0
			for k, c := range fake.resetCounts() {
				if k == "GET agentd/v1/sessions" {
					n += c
				}
			}
			return n
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		reads()
		time.Sleep(time.Hour)
		synctest.Wait()
		front := reads()
		// a change: read soon
		for len(shown) > 0 {
			<-shown
		}
		start := time.Now()
		fake.setStatus("s3", "running")
		for w := range shown {
			if slices.ContainsFunc(w.Agents, func(a Agent) bool { return a.ID == "s3" && a.Status == StatusRunning }) {
				break
			}
		}
		took := time.Since(start)
		time.Sleep(time.Minute)
		synctest.Wait()
		reads()
		SetForeground(false)
		time.Sleep(time.Hour)
		synctest.Wait()
		hidden := reads()
		fake.setStatus("s4", "running")
		time.Sleep(wakeGapHidden + time.Second)
		synctest.Wait()
		afterSignal := reads()
		for len(shown) > 0 {
			<-shown
		}
		fake.setStatus("s5", "running") // read when shown (the gap not yet passed)
		synctest.Wait()
		start = time.Now()
		SetForeground(true)
		for w := range shown {
			if slices.ContainsFunc(w.Agents, func(a Agent) bool { return a.ID == "s5" && a.Status == StatusRunning }) {
				break
			}
		}
		back := time.Since(start)
		cancel()
		l.Close()
		synctest.Wait()
		if os.Getenv("TRAFFIC_REPORT") != "" {
			fmt.Printf("== this machine, agentd's signals: %d reads in an idle hour in front, %d hidden; a change shown after %v; %d read for a signal while hidden; shown again after %v\n",
				front, hidden, took, afterSignal, back)
		}
		if before {
			return
		}
		if front > 14 {
			t.Errorf("%d reads in an idle hour in front; want at most 14 (every %v)", front, localSafety)
		}
		if hidden != 0 {
			t.Errorf("%d reads in an hour hidden", hidden)
		}
		if afterSignal != 1 {
			t.Errorf("%d reads after a signal while hidden; want 1", afterSignal)
		}
		if took > time.Second || back > time.Second {
			t.Errorf("a change shown after %v, back in front after %v", took, back)
		}
	})
	freshForeground() // a channel of no bubble for the tests after
}
