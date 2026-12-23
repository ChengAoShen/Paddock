package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
)

// mcpFile points every session's MCP servers at a file of the test's
// with servers (JSON of the "mcpServers" object), and returns a function
// that writes it again.
func mcpFile(t *testing.T, servers string) func(string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".claude.json")
	old := mcpFileOf
	mcpFileOf = func(Meta, func(string) string) (string, []string) { return path, []string{"mcpServers"} }
	t.Cleanup(func() { mcpFileOf = old })
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		// a later time than the program's start saw, on any file system
		later := time.Now().Add(time.Duration(len(s)) * time.Second)
		_ = os.Chtimes(path, later, later)
	}
	write(`{"numStartups": 1, "mcpServers": ` + servers + `}`)
	return write
}

// mcpLog is what session id's log says: the agent's lines, how many turns
// ended and the MCP servers notices.
func mcpLog(t *testing.T, m *Manager, id string) (said []string, turns int, notices []map[string]any) {
	t.Helper()
	evs, err := m.store.ReadEvents(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		switch e.Kind {
		case EventUpdate:
			var n acp.SessionNotification
			_ = json.Unmarshal(e.Data, &n)
			if n.Update.Kind == acp.UpdateAgentMessage && n.Update.Content != nil {
				said = append(said, n.Update.Content.Text)
			}
		case EventTurnEnd:
			turns++
		case EventNotice:
			var v map[string]any
			_ = json.Unmarshal(e.Data, &v)
			if v["note"] == "mcp" {
				notices = append(notices, v)
			}
		}
	}
	return said, turns, notices
}

// waitTurns waits until session id's log has n turns ended.
func waitTurns(t *testing.T, m *Manager, id string, n int) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, turns, _ := mcpLog(t, m, id); turns >= n {
			return
		}
		if time.Now().After(deadline) {
			said, turns, _ := mcpLog(t, m, id)
			t.Fatalf("%d turns of %d; said %q", turns, n, said)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// pids are the program's process ids it said, in order ("pid" prompts).
func pids(said []string) []string {
	var out []string
	for _, s := range said {
		if p, ok := strings.CutPrefix(s, "pid: "); ok {
			out = append(out, p)
		}
	}
	return out
}

// An idle session whose MCP servers changed starts its program again once,
// before the next prompt, on the same conversation, says so in one line,
// and runs the prompt; with no change after, it is not started again.
func TestMCPChangeRestartsIdleSessionOnce(t *testing.T) {
	write := mcpFile(t, `{"github": {"command": "gh-mcp"}}`)
	m := newManager(t)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Model: "m2"})
	until(t, m, ch, "", isKind(EventReady))
	before, err := m.Session(meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "pid"}); err != nil {
		t.Fatal(err)
	}
	waitTurns(t, m, meta.ID, 1)

	write(`{"numStartups": 2, "mcpServers": {"github": {"command": "gh-mcp"}, "excalidraw": {"url": "https://mcp.excalidraw.com"}}}`)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "pid"}); err != nil {
		t.Fatal(err)
	}
	waitTurns(t, m, meta.ID, 2)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "pid"}); err != nil {
		t.Fatal(err)
	}
	waitTurns(t, m, meta.ID, 3)

	said, _, notices := mcpLog(t, m, meta.ID)
	p := pids(said)
	if len(p) != 3 || p[0] == p[1] || p[1] != p[2] {
		t.Fatalf("pids %q: want a new program for the second prompt only", p)
	}
	if len(notices) != 1 || notices[0]["message"] != "MCP servers updated: excalidraw added" {
		t.Fatalf("notices %v", notices)
	}
	now, err := m.Session(meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	if now.ACPSession == "" || now.ACPSession != before.ACPSession || now.Model != before.Model || now.Mode != before.Mode ||
		now.PermissionMode != before.PermissionMode || now.Status != StatusIdle {
		t.Errorf("after the restart: %+v\nbefore: %+v", now, before)
	}
}

// A session mid-turn is not started again: the turn runs to its end, and
// the program starts again only before the prompt that waited for it.
func TestMCPChangeWaitsForTheTurn(t *testing.T) {
	write := mcpFile(t, `{}`)
	m := newManager(t)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	until(t, m, ch, "", isKind(EventReady))
	ctx := context.Background()
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "pid"}); err != nil {
		t.Fatal(err)
	}
	waitTurns(t, m, meta.ID, 1)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "work"}); err != nil {
		t.Fatal(err)
	}
	var pending Approval
	until(t, m, ch, "", func(e Event) bool {
		if e.Kind == EventPermission {
			_ = json.Unmarshal(e.Data, &pending)
			return true
		}
		return false
	})
	write(`{"mcpServers": {"excalidraw": {"command": "excalidraw-mcp"}}}`)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "pid"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if _, _, notices := mcpLog(t, m, meta.ID); len(notices) != 0 {
		t.Fatalf("restarted mid-turn: %v", notices)
	}
	if s := m.get(meta.ID); s == nil || s.Meta().Status != StatusWaiting && s.Meta().Status != StatusRunning {
		t.Fatalf("the turn did not go on")
	}
	if err := m.Answer(ctx, pending.ID, "allow"); err != nil {
		t.Fatal(err)
	}
	waitTurns(t, m, meta.ID, 3)
	said, _, notices := mcpLog(t, m, meta.ID)
	if p := pids(said); len(p) != 2 || p[0] == p[1] {
		t.Fatalf("pids %q: want the waiting prompt on a new program", p)
	}
	if len(notices) != 1 || notices[0]["message"] != "MCP servers updated: excalidraw added" {
		t.Fatalf("notices %v", notices)
	}
	joined := strings.Join(said, "|")
	if !strings.Contains(joined, "permission: yes") {
		t.Errorf("the turn running when the servers changed did not end as it would: %q", joined)
	}
}

// Without a change to its servers (the file written for something else
// counts as none) the program is never started again.
func TestMCPNoChangeNoRestart(t *testing.T) {
	write := mcpFile(t, `{"github": {"command": "gh-mcp"}}`)
	m := newManager(t)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	until(t, m, ch, "", isKind(EventReady))
	ctx := context.Background()
	for i := range 3 {
		if i == 1 {
			write(`{"numStartups": 7, "tipsHistory": {"x": 1}, "mcpServers": {"github": {"command": "gh-mcp"}}}`)
		}
		if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "pid"}); err != nil {
			t.Fatal(err)
		}
		waitTurns(t, m, meta.ID, i+1)
	}
	said, _, notices := mcpLog(t, m, meta.ID)
	if p := pids(said); len(p) != 3 || p[0] != p[1] || p[1] != p[2] {
		t.Fatalf("pids %q: want one program throughout", p)
	}
	if len(notices) != 0 {
		t.Fatalf("notices %v", notices)
	}
}
