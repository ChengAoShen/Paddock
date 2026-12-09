package agentd

import (
	"context"
	"sync/atomic"
	"testing"
)

// Close (the app quitting: localhost.Services.Close) stops each live
// session as a Stop does: recorded stopped, and the next agentd on the
// same home resumes it, its conversation going on.
func TestCloseLeavesSessionsResumable(t *testing.T) {
	var held atomic.Bool
	m, restart := holdGatewayAt(t, t.TempDir(), 0, &held)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd))
	m.Close()

	m2 := restart()
	if got, err := m2.Session(meta.ID); err != nil || got.Status != StatusStopped {
		t.Fatalf("after Close and a new start: %+v %v; want stopped", got.Status, err)
	}
	if _, err := m2.Resume(ctx, meta.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}
	evs, _ := m2.store.ReadEvents(meta.ID, 0)
	ch2, err := m2.Events(ctx, meta.ID, evs[len(evs)-1].Seq)
	if err != nil {
		t.Fatal(err)
	}
	if err := m2.Prompt(ctx, meta.ID, PromptRequest{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	if text := until(t, m2, ch2, "", isKind(EventTurnEnd)); text != "echo: again" {
		t.Fatalf("after resuming: %q", text)
	}
}
