package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"paddock/internal/nodes"
)

// The choice to run agents for a Hub is saved and read back, and only
// for that Hub does the node run (nodeWanted): any other source stops it
// first (thisNodeLeave), a phone never runs one.
func TestThisNodeSetting(t *testing.T) {
	dir := t.TempDir()
	st := &settingsStore{s: Settings{Source: "hub", Hub: "hub-a"}}
	st.load(dir)
	st.update(func(s *Settings) { s.Source, s.Hub, s.NodeOf = "hub", "hub-a", "hub-a" })
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || !strings.Contains(string(b), `"node_of": "hub-a"`) {
		t.Fatalf("settings.json %s %v", b, err)
	}
	again := &settingsStore{}
	again.load(dir)
	if got := again.get(); got.NodeOf != "hub-a" || got.Hub != "hub-a" {
		t.Fatalf("read back %+v", got)
	}
	for _, tc := range []struct {
		kind, hub string
		phone     bool
		want      bool
	}{{"hub", "hub-a", false, true}, {"hub", "hub-b", false, false}, {"live", "hub-a", false, false}, {"mock", "hub-a", false, false}, {"hub", "hub-a", true, false}} {
		old := phoneOS
		phoneOS = tc.phone
		s := again.get()
		s.Hub = tc.hub
		if got := nodeWanted(tc.kind, s); got != tc.want {
			t.Errorf("%s %s phone=%v: runs %v, want %v", tc.kind, tc.hub, tc.phone, got, tc.want)
		}
		phoneOS = old
	}
	// Off: nothing saved for it.
	again.update(func(s *Settings) { s.NodeOf = "" })
	if b, _ := os.ReadFile(filepath.Join(dir, "settings.json")); strings.Contains(string(b), "node_of") {
		t.Fatalf("settings.json after off: %s", b)
	}
}

// The node's watcher tells of each connect and drop as it happens, and
// wakes for nothing in between (it polled every second); it ends when the
// node stops here, telling of the drop, or calls gone when the Hub
// removed it.
func TestThisNodeWatchNoTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		up := false
		ch := make(chan struct{})
		changed := func() <-chan struct{} { mu.Lock(); defer mu.Unlock(); return ch }
		connected := func() bool { mu.Lock(); defer mu.Unlock(); return up }
		set := func(v bool) {
			mu.Lock()
			up = v
			close(ch)
			ch = make(chan struct{})
			mu.Unlock()
		}
		l := &nodes.Local{}
		n := &thisNodeState{local: l}
		done, stopped := make(chan struct{}), make(chan struct{})
		var tells, gone atomic.Int32
		ended := make(chan struct{})
		go func() {
			n.watchNode(l, done, stopped, changed, connected, func() { gone.Add(1) }, func() { tells.Add(1) })
			close(ended)
		}()
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := tells.Load(); n != 0 {
			t.Fatalf("%d tells with no change", n)
		}
		set(true)
		synctest.Wait()
		set(false)
		synctest.Wait()
		set(true)
		synctest.Wait()
		if n := tells.Load(); n != 3 {
			t.Fatalf("%d tells for 3 changes", n)
		}
		mu.Lock()
		up = false // dropped as it stopped
		mu.Unlock()
		close(stopped)
		<-ended
		if tells.Load() != 4 || gone.Load() != 0 {
			t.Fatalf("stopping here: %d tells, gone %d", tells.Load(), gone.Load())
		}
	})
	synctest.Test(t, func(t *testing.T) {
		l := &nodes.Local{}
		n := &thisNodeState{local: l}
		done := make(chan struct{})
		var gone atomic.Int32
		ch := make(chan struct{})
		ended := make(chan struct{})
		go func() {
			n.watchNode(l, done, make(chan struct{}), func() <-chan struct{} { return ch }, func() bool { return false }, func() { gone.Add(1) }, func() {})
			close(ended)
		}()
		synctest.Wait()
		close(done)
		<-ended
		if n := gone.Load(); n != 1 {
			t.Fatalf("removed by the Hub: gone %d", n)
		}
	})
}
