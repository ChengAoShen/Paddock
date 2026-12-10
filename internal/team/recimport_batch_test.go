package team

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeClaudeHistory writes n one-prompt Claude Code sessions under a fake
// home and points the importer at it.
func fakeClaudeHistory(t *testing.T, n int) (home string, ids []string) {
	t.Helper()
	home = t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-tmp-batch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		sid := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		rec := fmt.Sprintf(`{"parentUuid":null,"isSidechain":false,"type":"user","message":{"role":"user","content":"question %d"},"uuid":"u%d","timestamp":"2026-12-01T10:00:00.000Z","cwd":"/tmp/batch","sessionId":"%s"}`+"\n"+
			`{"parentUuid":"u%d","isSidechain":false,"message":{"model":"claude-opus-5-5","id":"m%d","type":"message","role":"assistant","content":[{"type":"text","text":"answer %d"}],"stop_reason":"end_turn"},"type":"assistant","uuid":"a%d","timestamp":"2026-12-01T10:00:01.000Z","sessionId":"%s"}`+"\n",
			i, i, sid, i, i, i, i, sid)
		if err := os.WriteFile(filepath.Join(dir, sid+".jsonl"), []byte(rec), 0o600); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, "claude:"+sid)
	}
	old := historyHome
	historyHome = func() (string, error) { return home, nil }
	t.Cleanup(func() { historyHome = old })
	return home, ids
}

// A hundred-odd conversations are imported ten at a time as separate
// requests: each is its own plan and its own transaction, so what the first
// batches made stays when a later one fails, and none waits on all.
func TestImportInBatches(t *testing.T) {
	e := newEnv(t)
	_, ids := fakeClaudeHistory(t, 25)
	list, err := e.h.Importable(nil, true, 0)
	if err != nil || len(list) != 25 {
		t.Fatalf("listed %d: %v", len(list), err)
	}
	created := 0
	for i := 0; i < len(ids); i += 10 {
		plan, err := e.h.Import(context.Background(), ImportRequest{IDs: ids[i:min(i+10, len(ids))]})
		if err != nil {
			t.Fatal(err)
		}
		created += plan.Created
		if len(plan.Problems) > 0 {
			t.Fatalf("problems: %v", plan.Problems)
		}
	}
	if created != 25 {
		t.Fatalf("created %d, want 25", created)
	}
	// A later batch with an id that is not there reports it, and the ones
	// before stay.
	plan, err := e.h.Import(context.Background(), ImportRequest{IDs: []string{"claude:no-such-session"}})
	if err == nil && !(len(plan.Problems) == 1 && strings.Contains(plan.Problems[0], "not in the agents' histories")) {
		t.Errorf("missing id: %+v", plan)
	}
	again, _ := e.h.Importable(nil, false, 0)
	imported := 0
	for _, c := range again {
		if c.Imported != "" {
			imported++
		}
	}
	if imported != 25 {
		t.Errorf("%d imported listed, want 25", imported)
	}
}

// A batch asked long after the list was read reuses it rather than reading
// every history again, and finds a history made since.
func TestImportBatchReusesScanAndFindsNewer(t *testing.T) {
	e := newEnv(t)
	home, ids := fakeClaudeHistory(t, 3)
	if _, err := e.h.Importable(nil, true, 0); err != nil {
		t.Fatal(err)
	}
	r := e.h.recs()
	r.mu.Lock()
	r.scanAt = r.scanAt.Add(-5 * scanTTL) // older than the list's own, younger than a batch's
	at := r.scanAt
	r.mu.Unlock()
	plan, err := e.h.Import(context.Background(), ImportRequest{IDs: ids[:1]})
	if err != nil || plan.Created != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
	r.mu.Lock()
	reused := r.scanAt.Equal(at)
	r.mu.Unlock()
	if !reused {
		t.Error("the scan was read again for a batch")
	}
	// A history written after the scan is still found (one rescan).
	sid := "00000000-0000-4000-8000-999999999999"
	rec := `{"parentUuid":null,"type":"user","message":{"role":"user","content":"late"},"uuid":"ux","timestamp":"2026-12-01T10:00:00.000Z","cwd":"/tmp/batch","sessionId":"` + sid + `"}` + "\n"
	if err := os.WriteFile(filepath.Join(home, ".claude", "projects", "-tmp-batch", sid+".jsonl"), []byte(rec), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err = e.h.Import(context.Background(), ImportRequest{IDs: []string{"claude:" + sid}})
	if err != nil || plan.Created != 1 {
		t.Fatalf("late history: %+v %v", plan, err)
	}
}
