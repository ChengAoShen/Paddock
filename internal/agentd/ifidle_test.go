package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// A note of Paddock's sent IfIdle never joins the person's queue: refused
// while a turn runs, while their message waits and while the queue is
// paused (where a plain prompt goes first and unpauses it); taken once
// the agent has nothing to do.
func TestIfIdleNeverJoinsThePersonsQueue(t *testing.T) {
	m := newSteerManager(t)
	ctx := context.Background()
	meta, ch := working(t, m, "fake")
	note := PromptRequest{Text: "[Paddock team] You have a new message.", IfIdle: true}

	if err := m.Prompt(ctx, meta.ID, note); !errors.Is(err, ErrNotIdle) {
		t.Fatalf("while a turn runs: %v", err)
	}
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "mine"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Prompt(ctx, meta.ID, note); !errors.Is(err, ErrNotIdle) {
		t.Fatalf("with the person's message waiting: %v", err)
	}
	if err := m.StopTurn(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd))
	if err := m.Prompt(ctx, meta.ID, note); !errors.Is(err, ErrNotIdle) {
		t.Fatalf("with the queue paused: %v", err)
	}
	got, _ := m.Session(meta.ID)
	if q := queueTexts(t, m, meta.ID); q != "mine" || !got.QueuePaused {
		t.Fatalf("person's queue changed: %q paused=%v", q, got.QueuePaused)
	}

	// Taken back by the person: nothing waits, nothing runs.
	if err := m.Unqueue(ctx, meta.ID, got.Queue[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := m.Prompt(ctx, meta.ID, note); err != nil {
		t.Fatalf("idle: %v", err)
	}
	until(t, m, ch, "", func(e Event) bool {
		return promptEvent(note.Text)(e) && func() bool {
			var p PromptRecord
			_ = json.Unmarshal(e.Data, &p)
			return p.Origin == OriginTeam
		}()
	})
}
