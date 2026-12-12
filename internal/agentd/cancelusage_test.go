package agentd

import (
	"context"
	"encoding/json"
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
