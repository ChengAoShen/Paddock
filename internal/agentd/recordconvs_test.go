package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/acp/acptest"
)

// TestRecordConversations writes real-shaped event logs of the fake agent
// for the conversation fold's before/after tests (internal/convfold/testdata/convs,
// internal/convfold): run with PADDOCK_RECORD_CONVS=<dir>. Without it, it
// is skipped.
func TestRecordConversations(t *testing.T) {
	dir := os.Getenv("PADDOCK_RECORD_CONVS")
	if dir == "" {
		t.Skip("set PADDOCK_RECORD_CONVS to record")
	}
	ctx := context.Background()
	save := func(name string, m *Manager, id string) {
		t.Helper()
		evs, err := m.store.ReadEvents(id, 0)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, name+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		enc := json.NewEncoder(f)
		for _, e := range evs {
			_ = enc.Encode(e)
		}
	}
	turn := func(m *Manager, ch <-chan Event, decision string) {
		t.Helper()
		until(t, m, ch, decision, isKind(EventTurnEnd))
	}

	// tools: a worktree, a permission allowed always, a read, a terminal,
	// checkpoints, a plain turn, a restore; then stopped.
	{
		m := newManager(t)
		meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: gitRepo(t), Worktree: true, Model: "fake-large",
			Prompt: &PromptRequest{Text: "work now"}})
		if err != nil {
			t.Fatal(err)
		}
		ch, _ := m.Events(ctx, meta.ID, 0)
		turn(m, ch, "always")
		_ = m.Prompt(ctx, meta.ID, PromptRequest{Text: "hello"})
		turn(m, ch, "")
		if _, err := m.Restore(meta.ID, 1); err != nil {
			t.Fatal(err)
		}
		_ = m.Stop(ctx, meta.ID)
		waitStatus(t, m, meta.ID, StatusStopped)
		save("tools", m, meta.ID)
	}

	// team: a scripted turn with a file written, a sub-agent that runs a
	// tool and talks, a permission rejected and one allowed once.
	{
		m := newManager(t)
		script := acptest.Script(
			acptest.Step{Write: "notes.md", Content: "# Notes\n"},
			acptest.Step{Subagent: "Explore the code", Inner: "Read", Says: "Looking at the handlers.", Result: "found the handler"},
			acptest.Step{Perm: &acptest.Perm{Title: "Edit main.go", Kind: "edit", Tool: "Edit", Paths: []string{"main.go"}, Input: json.RawMessage(`{"file_path":"main.go"}`)}},
			acptest.Step{Perm: &acptest.Perm{Title: "Run tests", Kind: "execute", Tool: "Bash", Input: json.RawMessage(`{"command":"go test ./..."}`)}},
		)
		meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: script}})
		n := 0
		until(t, m, ch, "", func(e Event) bool {
			if e.Kind == EventPermission {
				var a Approval
				_ = json.Unmarshal(e.Data, &a)
				d := "reject"
				if n > 0 {
					d = "once"
				}
				n++
				_ = m.Answer(ctx, a.ID, d)
			}
			return e.Kind == EventTurnEnd
		})
		_ = m.Prompt(ctx, meta.ID, PromptRequest{Text: "thanks"})
		turn(m, ch, "")
		save("team", m, meta.ID)
	}

	// chat: plain turns, the last one queued while one ran.
	{
		m := newManager(t)
		meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "hi there"}})
		turn(m, ch, "")
		for _, p := range []string{"what next?", "and then?"} {
			_ = m.Prompt(ctx, meta.ID, PromptRequest{Text: p})
			turn(m, ch, "")
		}
		save("chat", m, meta.ID)
	}
}
