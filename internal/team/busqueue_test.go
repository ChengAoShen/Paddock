package team

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

func queueOf(t *testing.T, e *env, id string) (string, bool) {
	t.Helper()
	meta, err := e.m.Session(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, q := range meta.Queue {
		out = append(out, q.Text)
	}
	return strings.Join(out, " | "), meta.QueuePaused
}

// A team message for an agent whose person has a message queued never
// joins that queue: the tray showed the notice in the person's place
// ("[Paddock team] You have a new message." where their words were).
// Running, and paused after a Stop (where it went first and unpaused).
func TestBusNoticeStaysOutOfThePersonsQueue(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &agentd.PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	id := meta.ID
	waitFor(t, "the turn waiting on a permission", 20*time.Second, func() bool { return len(e.m.Approvals()) == 1 })
	if err := e.m.Prompt(ctx, id, agentd.PromptRequest{Text: "mine"}); err != nil {
		t.Fatal(err)
	}
	send := func(text string) {
		if _, err := e.h.Send(store.BusMessage{From: "w", FromName: "后端", To: id, Kind: "report", Text: text}, []string{id}); err != nil {
			t.Fatal(err)
		}
	}

	send("Report (done): one")
	time.Sleep(300 * time.Millisecond) // the nudge is synchronous; a little slack for the queue event
	if q, _ := queueOf(t, e, id); q != "mine" {
		t.Fatalf("while running, the queue became %q", q)
	}

	if err := e.m.StopTurn(ctx, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "idle after Stop", 20*time.Second, func() bool {
		m, err := e.m.Session(id)
		return err == nil && m.Status == agentd.StatusIdle
	})
	send("Report (done): two")
	time.Sleep(300 * time.Millisecond)
	if q, paused := queueOf(t, e, id); q != "mine" || !paused {
		t.Fatalf("paused, the queue became %q (paused %v)", q, paused)
	}
	// The messages are not lost: they go with the person's next prompt.
	if pre := e.h.PromptPrefix(id); !strings.Contains(pre, "Report (done): one") || !strings.Contains(pre, "Report (done): two") {
		t.Fatalf("messages for the next prompt: %q", pre)
	}
}

// notices counts the team notices the agent was prompted with.
func notices(e *env, id string) int {
	n := 0
	for _, ev := range e.h.readLog(id) {
		var p agentd.PromptRecord
		if ev.Kind == agentd.EventPrompt && json.Unmarshal(ev.Data, &p) == nil && strings.HasPrefix(p.Text, "[Paddock team]") {
			n++
		}
	}
	return n
}

// The notice is still delivered: to an agent stopped once with nothing
// queued at once, and to one that was working (nothing queued) once,
// after its turn.
func TestBusNoticeStillDelivered(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	start := func() string {
		meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &agentd.PromptRequest{Text: "work"}})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the turn waiting on a permission", 20*time.Second, func() bool {
			for _, a := range e.m.Approvals() {
				if a.Session == meta.ID {
					return true
				}
			}
			return false
		})
		return meta.ID
	}
	send := func(id, text string) {
		if _, err := e.h.Send(store.BusMessage{From: "w", FromName: "后端", To: id, Kind: "report", Text: text}, []string{id}); err != nil {
			t.Fatal(err)
		}
	}

	stopped := start()
	if err := e.m.StopTurn(ctx, stopped); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "idle after Stop", 20*time.Second, func() bool {
		m, err := e.m.Session(stopped)
		return err == nil && m.Status == agentd.StatusIdle
	})
	send(stopped, "Report (done): after stop")
	waitFor(t, "the notice after a Stop", 20*time.Second, func() bool { return notices(e, stopped) == 1 })

	working := start()
	send(working, "Report (done): while working")
	if q, _ := queueOf(t, e, working); q != "" {
		t.Fatalf("queued while working: %q", q)
	}
	for _, a := range e.m.Approvals() {
		if a.Session == working {
			if err := e.m.Answer(ctx, a.ID, "yes"); err != nil {
				t.Fatal(err)
			}
		}
	}
	waitFor(t, "the notice after the turn", 20*time.Second, func() bool { return notices(e, working) == 1 })
	time.Sleep(500 * time.Millisecond)
	if n := notices(e, working); n != 1 {
		t.Fatalf("notice delivered %d times", n)
	}
}
