package agentd

import (
	"encoding/json"
	"testing"

	"paddock/internal/acp"
)

// In ask mode a read of the session's own scratchpad (outside the
// worktree) goes ahead; another session's, a write there and any path with
// .. ask.
func TestAskModeReadsOwnScratchpad(t *testing.T) {
	e := newPolicyEnv(t)
	ws := "/w/proj"
	opts := []acp.PermissionOption{{OptionID: "yes", Kind: acp.AllowOnce}, {OptionID: "no", Kind: acp.RejectOnce}}
	meta := Meta{ID: "s1", Dir: ws, PermissionMode: ModeAsk, ACPSession: "sess-1"}
	own := "/private/tmp/claude-501/-w-proj/sess-1/scratchpad"
	call := func(kind string, input any) *Approval {
		raw, _ := json.Marshal(input)
		tc := acp.ToolCall{Kind: kind, Title: kind, RawInput: raw}
		return &Approval{Type: ApprovalPermission, ToolCall: tc, Options: opts, Facts: ExtractFacts(tc, ws)}
	}
	for _, c := range []struct {
		name string
		a    *Approval
		want bool
	}{
		{"read own", call("read", map[string]any{"file_path": own + "/notes.md"}), true},
		{"read own deep", call("read", map[string]any{"file_path": own + "/a/b.txt"}), true},
		{"read other session's", call("read", map[string]any{"file_path": "/private/tmp/claude-501/-w-proj/sess-2/scratchpad/notes.md"}), false},
		{"read its tasks, not the scratchpad", call("read", map[string]any{"file_path": "/private/tmp/claude-501/-w-proj/sess-1/tasks/x.output"}), false},
		{"read through ..", call("read", map[string]any{"file_path": own + "/../../sess-2/scratchpad/n.md"}), false},
		{"read elsewhere in tmp", call("read", map[string]any{"file_path": "/private/tmp/other/n.md"}), false},
		{"edit own", call("edit", map[string]any{"file_path": own + "/n.md", "new_string": "x"}), false},
	} {
		v := e.m.approvalSvc.decide(meta, c.a, Agent{ID: "fake"}, nil)
		got := v != nil && v.res.Auto && v.res.By == "read_only"
		if got != c.want {
			t.Errorf("%s: auto=%v, want %v (%+v)", c.name, got, c.want, v)
		}
	}
	// A session that has no id of its own for it has no scratchpad.
	meta.ACPSession = ""
	v := e.m.approvalSvc.decide(meta, call("read", map[string]any{"file_path": own + "/n.md"}), Agent{ID: "fake"}, nil)
	if v != nil && v.res.Auto {
		t.Errorf("no session id: auto %+v", v)
	}
}
