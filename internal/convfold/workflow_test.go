package convfold

import (
	"encoding/json"
	"testing"
	"time"
)

// foldLog applies events to c in order: an "update" is its update, the
// others their data.
type foldLog struct {
	t   *testing.T
	c   *conversation
	seq int64
	t0  time.Time
}

func newFoldLog(t *testing.T) *foldLog {
	return &foldLog{t: t, c: newConversation(), t0: time.Date(2026, 12, 13, 22, 0, 0, 0, time.UTC)}
}

func (l *foldLog) ev(sec int, kind string, data any) {
	l.seq++
	d, _ := json.Marshal(data)
	if kind == "update" {
		d, _ = json.Marshal(map[string]any{"update": data})
	}
	l.c.apply(AgentdEvent{Seq: l.seq, Time: l.t0.Add(time.Duration(sec) * time.Second), Kind: kind, Data: d}, nil)
}

// askedCall is a call as Claude Code's adapter shows a background agent's:
// a tool_call when its permission is asked, the permission, its answer by
// the mode, and nothing more.
func (l *foldLog) askedCall(sec int, id, cmd string) {
	l.ev(sec, "update", map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "status": "pending", "title": cmd, "kind": "execute",
		"rawInput": map[string]any{"command": cmd}, "_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}}})
	l.ev(sec, "permission", map[string]any{"id": "p" + id, "tool_call": map[string]any{"toolCallId": id, "title": cmd, "kind": "execute", "status": "pending"}})
	l.ev(sec, "resolved", map[string]any{"id": "p" + id, "outcome": "selected", "kind": "allow_once", "auto": true, "by": "bypass"})
}

func (l *foldLog) tools() []*Item {
	var out []*Item
	for i := range l.c.items {
		if it := &l.c.items[i]; it.Kind == "tool" {
			out = append(out, it)
		}
	}
	return out
}

// The owner's conversation (session 1476dad014fb): a Workflow ran in the
// background and each of its agents' commands stayed a row of its own,
// "waiting" for ever, never folding. Now they are steps of the Workflow's
// card, ended; a call nothing ends is ended with its turn; the call the
// live turn runs stays running.
func TestWorkflowStepsFoldAndEnd(t *testing.T) {
	l := newFoldLog(t)
	l.ev(0, "prompt", map[string]any{"text": "batch 2"})
	l.ev(1, "update", map[string]any{"sessionUpdate": "tool_call", "toolCallId": "wf", "status": "pending", "title": "Workflow",
		"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Workflow"}}})
	l.ev(2, "update", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "wf", "status": "completed",
		"_meta":     map[string]any{"claudeCode": map[string]any{"toolName": "Workflow"}},
		"rawOutput": "Workflow launched in background. Task ID: w8u8wwoq1\nSummary: 0.0.20 batch 2: conversation page\nRun ID: wf_f595ba6b-977\n"})
	// The turn's own command, never told its end.
	l.ev(3, "update", map[string]any{"sessionUpdate": "tool_call", "toolCallId": "lost", "status": "pending", "title": "git log", "kind": "execute",
		"_meta": map[string]any{"claudeCode": map[string]any{"toolName": "Bash"}}})
	l.ev(4, "turn_end", map[string]any{"stop_reason": "end_turn"})
	for i := 0; i < 5; i++ {
		l.askedCall(10+i, "s"+string(rune('a'+i)), "cd /p/.claude/worktrees/wf_f595ba6b-977-1/app && go test ./...")
	}
	// Another agent's command, between turns, not in the run's worktree.
	l.askedCall(20, "bg", "git status")

	tools := l.tools()
	if len(tools) != 2 || tools[0].Tool.ID != "lost" || tools[1].Tool.ID != "bg" {
		ids := []string{}
		for _, it := range tools {
			ids = append(ids, it.Tool.ID)
		}
		t.Fatalf("tool rows %v: want lost, bg (the run's steps under its card)", ids)
	}
	if tc := tools[0].Tool; tc.Status != "completed" || tc.Ended != "turn" {
		t.Errorf("lost: %s/%q, want ended with its turn", tc.Status, tc.Ended)
	}
	if tc := tools[1].Tool; tc.Status != "completed" || tc.Ended != "background" {
		t.Errorf("bg: %s/%q, want ended once let run between turns", tc.Status, tc.Ended)
	}
	var card *SubAgentRef
	for _, it := range l.c.items {
		if it.Sub != nil && it.Sub.ToolCall == "wf" {
			card = it.Sub
		}
	}
	if card == nil || !card.Workflow || card.Task != "0.0.20 batch 2: conversation page" || len(card.Steps) != 5 {
		t.Fatalf("workflow card %+v", card)
	}
	for _, s := range card.Steps {
		if s.Status != "completed" || s.Ended != "background" {
			t.Errorf("step %s: %s/%q, want ended", s.ID, s.Status, s.Ended)
		}
	}

	// In a running turn a command runs on until its end is told, unless
	// the Hub ends it.
	l.ev(30, "prompt", map[string]any{"text": "go on"})
	l.ev(31, "update", map[string]any{"sessionUpdate": "tool_call", "toolCallId": "run", "status": "pending", "title": "go vet", "kind": "execute"})
	l.ev(31, "permission", map[string]any{"id": "prun", "tool_call": map[string]any{"toolCallId": "run", "title": "go vet"}})
	l.ev(31, "resolved", map[string]any{"id": "prun", "outcome": "selected", "kind": "allow_once", "auto": true, "by": "bypass"})
	l.ev(32, "update", map[string]any{"sessionUpdate": "tool_call", "toolCallId": "hub", "status": "pending", "title": "ls", "kind": "execute"})
	l.ev(33, "update", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "hub", "status": "completed",
		"_meta": map[string]any{"paddock": map[string]any{"ended": "background"}}})
	tools = l.tools()
	if tc := tools[len(tools)-2].Tool; tc.ID != "run" || tc.Status != "pending" || tc.Ended != "" {
		t.Errorf("the live turn's command: %+v, want still running", tc)
	}
	if tc := tools[len(tools)-1].Tool; tc.ID != "hub" || tc.Status != "completed" || tc.Ended != "background" {
		t.Errorf("ended by the Hub: %+v", tc)
	}
	// Its own end comes after all, a failure: that is what it shows.
	l.ev(34, "update", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "hub", "status": "failed"})
	if tc := l.tools()[len(tools)-1].Tool; tc.Status != "failed" || tc.Ended != "" {
		t.Errorf("a real end after the Hub's: %s/%q, want failed, not ended", tc.Status, tc.Ended)
	}
}
