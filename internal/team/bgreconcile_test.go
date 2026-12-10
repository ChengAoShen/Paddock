package team

import (
	"context"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// A background sub-agent left running after its task's end never reached
// the Hub (or its agent's process restarted) is ended by the reconcile,
// after a grace period; one whose agent is unknown stops too.
func TestReconcileBackgroundSubagents(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.h.db.PutSession(store.Session{ID: meta.ID + ":tc1", Parent: meta.ID, Kind: store.KindSubagent, Origin: "background", Status: "running", ToolCall: "tc1", Agent: "fake"})
	e.h.db.PutSession(store.Session{ID: "gone:tc2", Parent: "gone", Kind: store.KindSubagent, Origin: "background", Status: "running", Agent: "fake"})
	e.h.db.PutSession(store.Session{ID: meta.ID + ":tc3", Parent: meta.ID, Kind: store.KindSubagent, Status: "running", Agent: "fake"}) // a foreground one: its turn's

	if got := e.h.reconcileBackground(ctx, time.Now()); len(got) != 0 {
		t.Fatalf("within the grace period: ended %v", got)
	}
	got := e.h.reconcileBackground(ctx, time.Now().Add(2*time.Minute))
	if len(got) != 2 {
		t.Fatalf("ended %v, want the two background ones", got)
	}
	for _, id := range []string{meta.ID + ":tc1", "gone:tc2"} {
		if s, _ := e.h.db.Session(id); s.Status != "stopped" {
			t.Errorf("%s: %q", id, s.Status)
		}
	}
	if s, _ := e.h.db.Session(meta.ID + ":tc3"); s.Status != "running" {
		t.Errorf("foreground sub-agent touched: %q", s.Status)
	}
}
