package agentd

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestQueueListedAndRemoved(t *testing.T) {
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	r := &Remote{Base: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	meta, err := r.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := r.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	// The turn waits on a permission request, so what follows queues.
	until(t, r, ch, "", isKind(EventPermission))
	for _, req := range []PromptRequest{{Text: "one", Files: []string{"a.txt"}}, {Text: "two"}} {
		if err := r.Prompt(ctx, meta.ID, req); err != nil {
			t.Fatal(err)
		}
	}
	until(t, r, ch, "", func(e Event) bool {
		var q struct {
			Queue []QueuedPrompt `json:"queue"`
		}
		_ = json.Unmarshal(e.Data, &q)
		return e.Kind == EventQueue && len(q.Queue) == 2
	})
	got, err := m.Session(meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Queue) != 2 || got.Queue[0].Text != "one" || got.Queue[1].Text != "two" || got.Queue[0].Files != 1 || got.Queue[0].ID == "" || got.Queue[0].Time.IsZero() {
		t.Fatalf("queue %+v", got.Queue)
	}
	if err := r.Unqueue(ctx, meta.ID, "nope"); err == nil {
		t.Error("removing an unknown prompt succeeded")
	}
	if err := r.Unqueue(ctx, meta.ID, got.Queue[0].ID); err != nil {
		t.Fatal(err)
	}
	got, _ = m.Session(meta.ID)
	if len(got.Queue) != 1 || got.Queue[0].Text != "two" {
		t.Fatalf("after removal: %+v", got.Queue)
	}
	// The running turn is untouched; answering lets it end, then "two" runs.
	appr := m.Approvals()
	if len(appr) != 1 {
		t.Fatal("running turn disturbed")
	}
	if err := m.Answer(ctx, appr[0].ID, "yes"); err != nil {
		t.Fatal(err)
	}
	until(t, r, ch, "yes", func(e Event) bool {
		return e.Kind == EventPrompt && strings.Contains(string(e.Data), `"two"`)
	})
	until(t, r, ch, "yes", isKind(EventTurnEnd))
	if got, _ = m.Session(meta.ID); len(got.Queue) != 0 {
		t.Errorf("queue left: %+v", got.Queue)
	}
}

func TestCancelClearsQueue(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := m.Events(ctx, meta.ID, 0)
	until(t, m, ch, "", isKind(EventPermission))
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "later"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Cancel(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd))
	if got, _ := m.Session(meta.ID); len(got.Queue) != 0 {
		t.Errorf("queue after cancel: %+v", got.Queue)
	}
}

// A message sent to an idle agent goes straight to its turn: no queue
// event carries it (the tray above the composer would flash it), while one
// sent during a turn is still listed.
func TestIdleSendIsNotQueued(t *testing.T) {
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	r := &Remote{Base: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	meta, err := r.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := r.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	until(t, r, ch, "yes", isKind(EventTurnEnd))
	listed := func(e Event) bool {
		var q struct {
			Queue []QueuedPrompt `json:"queue"`
		}
		_ = json.Unmarshal(e.Data, &q)
		return e.Kind == EventQueue && len(q.Queue) > 0
	}
	// The queue events after the first turn: none may list the prompt.
	if err := r.Prompt(ctx, meta.ID, PromptRequest{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatal("event stream ended")
			}
			if listed(e) {
				t.Fatalf("an idle agent's message was queued: %s", e.Data)
			}
			if e.Kind == EventPrompt && strings.Contains(string(e.Data), `"again"`) {
				return
			}
		case <-time.After(15 * time.Second):
			t.Fatal("the prompt never reached its turn")
		}
	}
}

func TestAdvisorPromptKeepsQueuePaused(t *testing.T) {
	s := &Session{m: newManager(t), paused: true, queue: []PromptRecord{{ID: "person", Text: "my prompt"}}}
	if err := s.enqueue(PromptRecord{ID: "advisor", Text: "[Paddock review] Please revise", Origin: "advisor"}, false); err != nil {
		t.Fatal(err)
	}
	if !s.paused || s.queue[0].ID != "person" {
		t.Fatalf("advisor prompt changed the paused queue: paused=%v, queue=%+v", s.paused, s.queue)
	}
}
