package agentd

import (
	"context"
	"encoding/json"
	"testing"

	"paddock/internal/acp"
)

// toolUpdate is a tool_call or tool_call_update as the adapter sends it.
func toolUpdate(t *testing.T, fields map[string]any) acp.SessionNotification {
	t.Helper()
	raw, _ := json.Marshal(fields)
	var u acp.SessionUpdate
	if err := json.Unmarshal(raw, &u); err != nil {
		t.Fatal(err)
	}
	return acp.SessionNotification{Update: u}
}

// endedCalls are the calls Paddock ended, by id, with why.
func endedCalls(t *testing.T, s *Session) map[string]string {
	t.Helper()
	past, _, _, err := s.subscribe(0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range past {
		if e.Kind != EventUpdate {
			continue
		}
		var n struct {
			Update struct {
				ID     string `json:"toolCallId"`
				Status string `json:"status"`
				Meta   struct {
					Paddock struct {
						Ended string `json:"ended"`
					} `json:"paddock"`
				} `json:"_meta"`
			} `json:"update"`
		}
		_ = json.Unmarshal(e.Data, &n)
		if n.Update.Meta.Paddock.Ended != "" {
			if n.Update.Status != "completed" {
				t.Errorf("%s ended with status %q", n.Update.ID, n.Update.Status)
			}
			out[n.Update.ID] = n.Update.Meta.Paddock.Ended
		}
	}
	return out
}

func bashCall(id, cmd string, meta map[string]any) map[string]any {
	if meta == nil {
		meta = map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}}
	}
	return map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "status": "pending", "title": cmd,
		"kind": "execute", "rawInput": map[string]any{"command": cmd}, "_meta": meta}
}

// Claude Code's adapter shows a workflow agent's tool call when its
// permission is asked and never sends its end (owner's log: 680 of 1874
// calls stayed "pending"). Paddock ends such a call once it may run, ends
// at the turn's end what the turn left open, and ends the steps of a
// sub-agent call with it; a call still running in the live turn, and one
// still waiting for its answer, stay as they are.
func TestOpenCallsEnded(t *testing.T) {
	m := newManager(t)
	meta, err := m.Create(context.Background(), CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	s := m.get(meta.ID)
	ask := func(id string) { s.askingCall(id, 1) }
	answer := func(id string) { s.askingCall(id, -1) }

	s.mu.Lock()
	s.beginTurnLocked()
	s.mu.Unlock()
	// The turn starts a workflow, which answers with its run id.
	s.SessionUpdate(toolUpdate(t, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "wf", "status": "pending",
		"title": "Workflow", "_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Workflow"}}}))
	s.SessionUpdate(toolUpdate(t, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "wf", "status": "completed",
		"rawOutput": "Workflow launched in background. Task ID: w1\nRun ID: wf_f595ba6b-977\n"}))
	// One of its agents asks to run a command in its worktree, in the turn.
	s.SessionUpdate(toolUpdate(t, bashCall("wfstep", "cd /p/.claude/worktrees/wf_f595ba6b-977-1 && go test ./...", nil)))
	ask("wfstep")
	// The turn's own command, asked and answered: it runs on.
	s.SessionUpdate(toolUpdate(t, bashCall("live", "go vet ./...", nil)))
	ask("live")
	answer("live")
	// A sub-agent and its step.
	s.SessionUpdate(toolUpdate(t, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "task", "status": "pending",
		"title": "Task", "_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Agent"}}}))
	s.SessionUpdate(toolUpdate(t, bashCall("child", "ls", map[string]any{"claudeCode": map[string]any{"toolName": "Bash", "parentToolUseId": "task"}})))
	// A command waiting for the person.
	s.SessionUpdate(toolUpdate(t, bashCall("asking", "rm -rf build", nil)))
	ask("asking")

	answer("wfstep")
	if got := endedCalls(t, s); got["wfstep"] != EndedBackground || got["live"] != "" || got["child"] != "" {
		t.Fatalf("after the workflow step's answer: %v (want wfstep ended, live and child running)", got)
	}
	// The sub-agent ends: its step ends with it.
	s.SessionUpdate(toolUpdate(t, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "task", "status": "completed", "rawOutput": "all done"}))
	if got := endedCalls(t, s)["child"]; got != EndedParent {
		t.Fatalf("child = %q, want ended with its parent", got)
	}

	s.mu.Lock()
	s.endTurnLocked()
	s.mu.Unlock()
	s.endTurnCalls()
	got := endedCalls(t, s)
	if got["live"] != EndedTurn {
		t.Errorf("live = %q, want ended with the turn", got["live"])
	}
	if got["asking"] != "" {
		t.Errorf("a call waiting for its answer was ended: %q", got["asking"])
	}
	if got["wf"] != "" || got["task"] != "" {
		t.Errorf("a call that ended itself was ended again: %v", got)
	}

	// Between turns a background agent's call is asked: it ends once answered.
	s.SessionUpdate(toolUpdate(t, bashCall("bg", "git status", nil)))
	ask("bg")
	if endedCalls(t, s)["bg"] != "" {
		t.Fatal("bg ended while asking")
	}
	answer("bg")
	if got := endedCalls(t, s)["bg"]; got != EndedBackground {
		t.Fatalf("bg = %q, want ended once answered", got)
	}
	// Its real end, if one comes after all, changes nothing.
	n := len(endedCalls(t, s))
	s.SessionUpdate(toolUpdate(t, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "bg", "status": "completed"}))
	s.endTurnCalls()
	if len(endedCalls(t, s)) != n {
		t.Fatal("a call was ended twice")
	}
}
