package browser

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGroupName(t *testing.T) {
	snap := []byte(`{"projects":[{"ID":"p","Name":"Shop"}],"tasks":[{"ID":"t1","ProjectID":"p"},{"ID":"t2","ProjectID":"p"},{"ID":"t3"}],
		"agents":[{"ID":"a","Name":"负责人","TaskID":"t1"},{"ID":"b","Name":"负责人","TaskID":"t2"},{"ID":"c","Name":"Docs","TaskID":"t3"}]}`)
	for sid, want := range map[string]string{"a": "Shop · 负责人", "b": "Shop · 负责人 2", "c": "Paddock · Docs", "0123456789": "Paddock · 012345"} {
		if got := groupNameIn(snap, sid); got != want {
			t.Errorf("%s: %q, want %q", sid, got, want)
		}
	}
}

// A conversation sees its own tabs and the shared ones; one it works on is
// its own from then, and out of the others' reach.
func TestTabOwners(t *testing.T) {
	eb := &ExtBridge{b: New(t.TempDir()), owners: map[string]string{}, subs: map[string]map[*eventQueue]struct{}{}}
	tabs := []TabInfo{{ID: "1", Owner: "A"}, {ID: "2"}, {ID: "3"}}
	eb.opening = []string{"B"}
	eb.tabOpened(&tabs[2]) // an extension that names no owner
	eb.learnOwners(tabs)
	ids := func(sid string) (s string) {
		for _, x := range usable(tabs, sid) {
			s += x.ID
		}
		return
	}
	if ids("A") != "12" || ids("B") != "23" || ids("") != "123" {
		t.Fatalf("A %s, B %s, all %s", ids("A"), ids("B"), ids(""))
	}
	q, off := eb.subscribe("*")
	defer off()
	eb.claim(t.Context(), "A", "2")
	eb.claim(t.Context(), "B", "2") // too late
	if eb.mayUse("B", "2") || !eb.mayUse("A", "2") || !eb.mayUse("", "2") {
		t.Error("the shared tab is not A's alone")
	}
	if len(q.items) != 1 || q.items[0].Owner != "A" {
		t.Errorf("the others were told %+v", q.items)
	}
	if claims("Runtime.evaluate") || !claims("Page.navigate") || !claims("Input.dispatchMouseEvent") {
		t.Error("claims: reading a page takes it, or working on it does not")
	}
}

// Thousands of events at once reach a client, all and in order.
func TestEventQueueDropsNothing(t *testing.T) {
	q := &eventQueue{more: make(chan struct{}, 1)}
	done := make(chan struct{})
	n := 0
	go q.each(done, func(m extMsg) {
		if int(m.X) != n {
			t.Errorf("event %v came at %d", m.X, n)
		}
		if n++; n == 5000 {
			close(done)
		}
	})
	for i := range 5000 {
		q.push(extMsg{X: float64(i)})
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("events were lost")
	}
}

func TestCallWatch(t *testing.T) {
	defer func(d, s time.Duration) { callBound, stopBounds = d, s }(callBound, stopBounds)
	callBound, stopBounds = 80*time.Millisecond, 20*time.Millisecond
	var mu sync.Mutex
	var out []string
	resets := 0
	w := newCallWatch(func(b []byte) error { mu.Lock(); out = append(out, string(b)); mu.Unlock(); return nil }, func() { mu.Lock(); resets++; mu.Unlock() })
	call := func(id string) {
		w.sent([]byte(`{"jsonrpc":"2.0","id":` + id + `,"method":"tools/call","params":{"name":"browser_click"}}`))
	}
	call("1")
	if w.answered([]byte(`{"id":1,"result":{}}`)) {
		t.Error("an answer in time was dropped")
	}
	call("2") // never answered
	call("3") // stopped by the person: no answer of ours, tools afresh
	w.sent([]byte(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":3}}`))
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(out) != 1 || !strings.Contains(out[0], `"id":2`) || !strings.Contains(out[0], "stopped waiting") || resets != 2 {
		t.Errorf("said %q, reset %d times", out, resets)
	}
	if !w.answered([]byte(`{"id":2,"result":{}}`)) {
		t.Error("a late answer was passed on")
	}
	if d := boundOf("browser_wait_for", map[string]any{"time": 60.0}); d != callBound+time.Minute {
		t.Errorf("a wait of a minute is bound at %v", d)
	}
}

// The folder Chrome loads the extension from follows the release as the Hub
// starts; a home that never had one gets none.
func TestStartRefreshesExtensionFolder(t *testing.T) {
	home := t.TempDir()
	b := New(home)
	if err := b.SaveSettings(Settings{Mode: ModeExtension, Port: 23656}); err != nil {
		t.Fatal(err)
	}
	a := NewAPI(home)
	defer a.stopExtBridge()
	a.Start()
	manifest := filepath.Join(b.ExtensionDir(), "manifest.json")
	if _, err := os.Stat(manifest); err == nil {
		t.Error("a folder nobody asked for")
	}
	if _, err := b.EnsureExtension(); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(manifest, []byte(`{"version":"0.0.26"}`), 0o600)
	a.Start()
	if raw, _ := os.ReadFile(manifest); !strings.Contains(string(raw), ExtVersion()) || ExtVersion() == "" {
		t.Errorf("still the old one: %s", raw)
	}
}
