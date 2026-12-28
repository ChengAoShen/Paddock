package agentd

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"
)

func waitEnded(t *testing.T, m *Manager, id string, want ...string) Meta {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if x, err := m.Session(id); err == nil {
			for _, w := range want {
				if x.Status == w && m.get(id) == nil == final(w) {
					return x
				}
			}
		}
	}
	x, _ := m.Session(id)
	t.Fatalf("status %s, want %v", x.Status, want)
	return x
}

// lastQueue is the queue as the log last tells it.
func lastQueue(t *testing.T, m *Manager, id string) (texts string, paused bool) {
	t.Helper()
	evs, err := m.store.ReadEvents(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.Kind != EventQueue {
			continue
		}
		var q struct {
			Queue  []QueuedPrompt
			Paused bool
		}
		_ = json.Unmarshal(e.Data, &q)
		texts, paused = "", q.Paused
		for _, p := range q.Queue {
			texts += p.Text + ";"
		}
	}
	return texts, paused
}

// What was sent while a start failed is kept, shown paused, can be taken
// back, and goes to the agent, first, once the conversation starts.
func TestFailedStartKeepsMessages(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	m := newManager(t)
	good, _ := m.reg.Get("fake")
	bad := good
	bad.Command, bad.Args = "sh", []string{"-c", "sleep 1; echo 'no' >&2; exit 1"}
	m.reg.Add(bad)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []PromptRequest{{Text: "release it", ID: "p1"}, {Text: "never mind", ID: "p2"}, {Text: "[Paddock review] a note"}} {
		if err := m.Prompt(ctx, meta.ID, r); err != nil {
			t.Fatal(err)
		}
	}
	waitEnded(t, m, meta.ID, StatusError, StatusExited)
	if q, paused := lastQueue(t, m, meta.ID); q != "release it;never mind;" || !paused {
		t.Fatalf("kept %q, paused %v", q, paused)
	}
	if err := m.Unqueue(ctx, meta.ID, "p2"); err != nil {
		t.Fatal(err)
	}
	if q, _ := lastQueue(t, m, meta.ID); q != "release it;" {
		t.Fatalf("after one was taken back: %q", q)
	}
	// a second failed start loses nothing either
	if _, err := m.Resume(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	waitEnded(t, m, meta.ID, StatusError, StatusExited)
	if q, _ := lastQueue(t, m, meta.ID); q != "release it;" {
		t.Fatalf("after a second failed start: %q", q)
	}
	m.reg.Add(good)
	if err := m.ResumeQueue(ctx, meta.ID); err != nil { // the tray's button
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		evs, _ := m.store.ReadEvents(meta.ID, 0)
		n := 0
		for _, e := range evs {
			if e.Kind == EventPrompt && strings.Contains(string(e.Data), "release it") {
				n++
			}
		}
		if n == 1 {
			break
		}
		if n > 1 || time.Now().After(end) {
			t.Fatalf("the message reached the agent %d times", n)
		}
	}
	if len(m.store.kept(meta.ID)) != 0 {
		t.Error("still kept after it was sent")
	}
}

// A start that takes long says a system prompt may hold it, once; one that
// does not says nothing.
func TestSlowStartSaysWhy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	was, mac := slowStart, macPrompts
	slowStart, macPrompts = 200*time.Millisecond, true
	defer func() { slowStart, macPrompts = was, mac }()
	m := newManager(t)
	m.reg.Add(Agent{ID: "slow", Name: "Slow", Command: "sh", Args: []string{"-c", "sleep 1; exit 1"}})
	m.reg.Add(Agent{ID: "quick", Name: "Quick", Command: "sh", Args: []string{"-c", "exit 1"}})
	for id, want := range map[string]int{"slow": 1, "quick": 0} {
		meta, err := m.Create(context.Background(), CreateRequest{Agent: id, Dir: t.TempDir(), Direct: true})
		if err != nil {
			t.Fatal(err)
		}
		waitEnded(t, m, meta.ID, StatusError, StatusExited)
		time.Sleep(300 * time.Millisecond)
		evs, _ := m.store.ReadEvents(meta.ID, 0)
		n := 0
		for _, e := range evs {
			if e.Kind == EventNotice && strings.Contains(string(e.Data), NoteSlowStart) {
				n++
			}
		}
		if n != want {
			t.Errorf("%s: told %d times, want %d", id, n, want)
		}
	}
}
