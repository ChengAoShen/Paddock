package agentd

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
)

// newSteerManager is newManager with a second agent, "steer", that takes
// _session/steering.
func newSteerManager(t *testing.T) *Manager {
	t.Helper()
	m := newManager(t)
	a, _ := m.reg.Get("fake")
	a.ID, a.Name = "steer", "Steer"
	env := map[string]string{acptest.SteerEnv: "1"}
	for k, v := range a.Env {
		env[k] = v
	}
	a.Env = env
	m.reg.Add(a)
	return m
}

// working starts a session of agent whose first turn waits on a
// permission request, so what is sent next finds a turn running.
func working(t *testing.T, m *Manager, agent string) (Meta, <-chan Event) {
	t.Helper()
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: agent, Dir: t.TempDir(), Prompt: &PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventPermission))
	return meta, ch
}

func promptEvent(text string) func(Event) bool {
	return func(e Event) bool {
		var p PromptRecord
		_ = json.Unmarshal(e.Data, &p)
		return e.Kind == EventPrompt && p.Text == text
	}
}

func queueTexts(t *testing.T, m *Manager, id string) string {
	t.Helper()
	meta, err := m.Session(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, q := range meta.Queue {
		out = append(out, q.Text)
	}
	return strings.Join(out, ",")
}

// The ready event and the Meta say whether the agent steers.
func TestSteerCapability(t *testing.T) {
	m := newSteerManager(t)
	for agent, want := range map[string]bool{"fake": false, "steer": true} {
		meta, ch := working(t, m, agent)
		got, _ := m.Session(meta.ID)
		if got.Steer != want {
			t.Errorf("%s: Meta.Steer = %v", agent, got.Steer)
		}
		evs, err := m.store.ReadEvents(meta.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range evs {
			if e.Kind == EventReady {
				var r struct {
					Steer *bool `json:"steer"`
				}
				_ = json.Unmarshal(e.Data, &r)
				found = r.Steer != nil && *r.Steer == want
			}
		}
		if !found {
			t.Errorf("%s: ready event lacks steer=%v", agent, want)
		}
		_ = m.Stop(context.Background(), meta.ID)
		_ = ch
	}
}

// A steered prompt joins the running turn: the agent gets it at once, its
// event is marked steered, and no turn of its own follows.
func TestDeliverSteer(t *testing.T) {
	m := newSteerManager(t)
	ctx := context.Background()
	meta, ch := working(t, m, "steer")
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "look here", Delivery: DeliverSteer}); err != nil {
		t.Fatal(err)
	}
	var steered PromptRecord
	text := until(t, m, ch, "", func(e Event) bool {
		if !promptEvent("look here")(e) {
			return false
		}
		_ = json.Unmarshal(e.Data, &steered)
		return true
	})
	if !steered.Steered || steered.ID == "" {
		t.Errorf("prompt event %+v, want steered", steered)
	}
	if !strings.Contains(text, "steered: look here") {
		t.Errorf("the running turn did not get it: %q", text)
	}
	if q := queueTexts(t, m, meta.ID); q != "" {
		t.Errorf("a steered prompt queued: %s", q)
	}
	appr := m.Approvals()
	if len(appr) != 1 {
		t.Fatalf("the running turn was disturbed: %d approvals", len(appr))
	}
	if err := m.Answer(ctx, appr[0].ID, "no"); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd))
	if got, _ := m.Session(meta.ID); got.Turns != 1 {
		t.Errorf("turns = %d, want the one turn", got.Turns)
	}
	// Idle now: a steer has no turn to join and runs as a prompt.
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "after", Delivery: DeliverSteer}); err != nil {
		t.Fatal(err)
	}
	var after PromptRecord
	until(t, m, ch, "", func(e Event) bool {
		if !promptEvent("after")(e) {
			return false
		}
		_ = json.Unmarshal(e.Data, &after)
		return true
	})
	if after.Steered {
		t.Error("a prompt to an idle agent is marked steered")
	}
	if text := until(t, m, ch, "", isKind(EventTurnEnd)); !strings.Contains(text, "echo: after") {
		t.Errorf("idle steer did not run as a turn: %q", text)
	}
}

// An agent that cannot steer runs a steered prompt next, before what
// already waits.
func TestDeliverSteerUnsupported(t *testing.T) {
	m := newSteerManager(t)
	ctx := context.Background()
	meta, ch := working(t, m, "fake")
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "later"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "sooner", Delivery: DeliverSteer}); err != nil {
		t.Fatal(err)
	}
	if q := queueTexts(t, m, meta.ID); q != "sooner,later" {
		t.Fatalf("queue %s", q)
	}
	if len(m.Approvals()) != 1 {
		t.Error("the running turn was disturbed")
	}
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "x", Delivery: "soon"}); err == nil {
		t.Error("an unknown delivery was taken")
	}
	_ = ch
}

// Stop and send: the turn is interrupted, the prompt runs next, and the
// rest of the queue follows it.
func TestDeliverInterrupt(t *testing.T) {
	m := newSteerManager(t)
	ctx := context.Background()
	meta, ch := working(t, m, "fake")
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "queued"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "urgent", Delivery: DeliverInterrupt}); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd)) // the interrupted turn
	var order []string
	until(t, m, ch, "", func(e Event) bool {
		if e.Kind == EventPrompt {
			var p PromptRecord
			_ = json.Unmarshal(e.Data, &p)
			order = append(order, p.Text)
		}
		return len(order) == 2
	})
	if strings.Join(order, ",") != "urgent,queued" {
		t.Errorf("ran %v, want urgent then queued", order)
	}
	if got, _ := m.Session(meta.ID); got.QueuePaused {
		t.Error("an interrupt paused the queue")
	}
}

// The user's Stop keeps the queue, paused; Resume lets it go on. A plain
// Cancel (workflows, the CLI) still drops it.
func TestStopTurnPausesQueue(t *testing.T) {
	m := newSteerManager(t)
	ctx := context.Background()
	meta, ch := working(t, m, "fake")
	for _, text := range []string{"one", "two"} {
		if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.StopTurn(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	paused := false
	until(t, m, ch, "", func(e Event) bool {
		if e.Kind == EventQueue {
			var q struct {
				Queue  []QueuedPrompt `json:"queue"`
				Paused bool           `json:"paused"`
			}
			_ = json.Unmarshal(e.Data, &q)
			paused = q.Paused && len(q.Queue) == 2
		}
		return e.Kind == EventTurnEnd
	})
	if !paused {
		t.Error("no queue event said paused with both prompts")
	}
	got, _ := m.Session(meta.ID)
	if !got.QueuePaused || got.Status != StatusIdle || queueTexts(t, m, meta.ID) != "one,two" {
		t.Fatalf("after Stop: paused=%v status=%s queue=%s", got.QueuePaused, got.Status, queueTexts(t, m, meta.ID))
	}
	if err := m.ResumeQueue(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", promptEvent("one"))
	until(t, m, ch, "", promptEvent("two"))
	until(t, m, ch, "", isKind(EventTurnEnd))
	if got, _ = m.Session(meta.ID); got.QueuePaused {
		t.Error("still paused after Resume")
	}
}

// A prompt sent to a paused queue runs first and takes the queue along.
func TestSendResumesPausedQueue(t *testing.T) {
	m := newSteerManager(t)
	ctx := context.Background()
	meta, ch := working(t, m, "fake")
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "held"}); err != nil {
		t.Fatal(err)
	}
	if err := m.StopTurn(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd))
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "instead"}); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", promptEvent("instead"))
	until(t, m, ch, "", promptEvent("held"))
}

// Promote and reorder, over the API.
func TestQueueSendAndMove(t *testing.T) {
	m := newSteerManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	r := &Remote{Base: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()
	meta, ch := working(t, m, "steer")
	for _, text := range []string{"a", "b", "c"} {
		if err := r.Prompt(ctx, meta.ID, PromptRequest{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := m.Session(meta.ID)
	id := map[string]string{}
	for _, q := range got.Queue {
		id[q.Text] = q.ID
	}
	if err := r.MoveQueued(ctx, meta.ID, id["c"], 0); err != nil {
		t.Fatal(err)
	}
	if q := queueTexts(t, m, meta.ID); q != "c,a,b" {
		t.Fatalf("after moving c first: %s", q)
	}
	if err := r.MoveQueued(ctx, meta.ID, id["c"], 99); err != nil {
		t.Fatal(err)
	}
	if q := queueTexts(t, m, meta.ID); q != "a,b,c" {
		t.Fatalf("after moving c last: %s", q)
	}
	if err := r.MoveQueued(ctx, meta.ID, "nope", 0); err == nil {
		t.Error("moved a prompt that is not queued")
	}
	if err := r.SendQueued(ctx, meta.ID, "nope", ""); err == nil {
		t.Error("sent a prompt that is not queued")
	}
	// Send now, to an agent that steers: b joins the running turn.
	if err := r.SendQueued(ctx, meta.ID, id["b"], ""); err != nil {
		t.Fatal(err)
	}
	var p PromptRecord
	text := until(t, m, ch, "", func(e Event) bool {
		if !promptEvent("b")(e) {
			return false
		}
		_ = json.Unmarshal(e.Data, &p)
		return true
	})
	if !p.Steered || p.ID != id["b"] || !strings.Contains(text, "steered: b") {
		t.Errorf("send now: %+v, agent said %q", p, text)
	}
	if q := queueTexts(t, m, meta.ID); q != "a,c" {
		t.Fatalf("after sending b: %s", q)
	}
	// Stop and send c: the turn ends, c runs, then a.
	if err := r.SendQueued(ctx, meta.ID, id["c"], DeliverInterrupt); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd))
	until(t, m, ch, "", promptEvent("c"))
	until(t, m, ch, "", promptEvent("a"))
	// The API's cancel with keep_queue pauses; without, it drops.
	meta2, ch2 := working(t, m, "fake")
	if err := r.Prompt(ctx, meta2.ID, PromptRequest{Text: "kept"}); err != nil {
		t.Fatal(err)
	}
	if err := r.StopTurn(ctx, meta2.ID); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch2, "", isKind(EventTurnEnd))
	if got, _ := m.Session(meta2.ID); !got.QueuePaused || len(got.Queue) != 1 {
		t.Fatalf("keep_queue: %+v paused=%v", got.Queue, got.QueuePaused)
	}
	// Send now with nothing running and an agent that cannot steer: it runs.
	if err := r.SendQueued(ctx, meta2.ID, got2ID(t, m, meta2.ID), ""); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch2, "", promptEvent("kept"))
	until(t, m, ch2, "", isKind(EventTurnEnd))
	if err := r.Prompt(ctx, meta2.ID, PromptRequest{Text: "work"}); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch2, "", isKind(EventPermission))
	if err := r.Prompt(ctx, meta2.ID, PromptRequest{Text: "dropped"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Cancel(ctx, meta2.ID); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch2, "", isKind(EventTurnEnd))
	if got, _ := m.Session(meta2.ID); len(got.Queue) != 0 || got.QueuePaused {
		t.Errorf("plain cancel kept the queue: %+v", got.Queue)
	}
}

func got2ID(t *testing.T, m *Manager, id string) string {
	t.Helper()
	meta, _ := m.Session(id)
	if len(meta.Queue) == 0 {
		t.Fatal("nothing queued")
	}
	return meta.Queue[0].ID
}
