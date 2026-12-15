package agentd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Copilot CLI ends a cancelled turn with the whole conversation's usage:
// it is not recorded as the turn's. Another program's cancelled turn
// keeps what it reports.
func TestCancelUsageTotalNotRecorded(t *testing.T) {
	for agent, want := range map[string]bool{"copilot": false, "fake": true} {
		m := fakeWith(t, nil)
		a, _ := m.reg.Get("fake")
		a.ID = agent
		m.reg.Add(a)
		ctx := context.Background()
		meta, err := m.Create(ctx, CreateRequest{Agent: agent, Dir: t.TempDir(), Direct: true})
		if err != nil {
			t.Fatal(err)
		}
		waitStatus(t, m, meta.ID, StatusIdle)
		if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "cancelusage"}); err != nil {
			t.Fatal(err)
		}
		waitStatus(t, m, meta.ID, StatusRunning)
		// Running is set before the prompt is sent: a cancel that comes
		// first ends the turn with no usage at all. Wait for the agent
		// to say it has the turn.
		waitUpdateText(t, m, meta.ID, "cancelusage: running")
		if err := m.Cancel(ctx, meta.ID); err != nil {
			t.Fatal(err)
		}
		e := waitEvent(t, m, meta.ID, 0, EventTurnEnd)
		var end map[string]json.RawMessage
		_ = json.Unmarshal(e.Data, &end)
		if string(end["stop_reason"]) != `"cancelled"` {
			t.Fatalf("%s: turn_end = %s", agent, e.Data)
		}
		if _, has := end["usage"]; has != want {
			t.Errorf("%s: usage recorded = %v, want %v: %s", agent, has, want, e.Data)
		}
	}
}

func waitEvent(t *testing.T, m *Manager, id string, since int64, kind string) Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for {
		ch, err := m.Events(ctx, id, since)
		if err != nil {
			t.Fatal(err)
		}
		for e := range ch {
			since = e.Seq
			if e.Kind == kind {
				return e
			}
		}
		if ctx.Err() != nil {
			t.Fatalf("no %s event in session %s", kind, id)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitUpdateText waits for a session update that carries text.
func waitUpdateText(t *testing.T, m *Manager, id, text string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var since int64
	for {
		ch, err := m.Events(ctx, id, since)
		if err != nil {
			t.Fatal(err)
		}
		for e := range ch {
			since = e.Seq
			if e.Kind == EventUpdate && strings.Contains(string(e.Data), text) {
				return
			}
		}
		if ctx.Err() != nil {
			t.Fatalf("no update saying %q in session %s", text, id)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
