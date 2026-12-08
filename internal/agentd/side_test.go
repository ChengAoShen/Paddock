package agentd

import (
	"encoding/json"
	"testing"

	"paddock/internal/acp"
)

// Every request of a side thread is answered without the person: what
// only reads goes ahead, the rest is refused (a write, a command that
// writes, anything the guard flags, a mode, a question); without a reject
// option the request is cancelled.
func TestDecideSide(t *testing.T) {
	opts := []acp.PermissionOption{{OptionID: "yes", Kind: acp.AllowOnce}, {OptionID: "always", Kind: acp.AllowAlways}, {OptionID: "no", Kind: acp.RejectOnce}}
	facts := func(kind string, input any) Facts {
		raw, _ := json.Marshal(input)
		return ExtractFacts(acp.ToolCall{Kind: kind, Title: kind, RawInput: raw}, "/w")
	}
	for _, c := range []struct {
		name string
		a    Approval
		want string
	}{
		{"read", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("read", map[string]any{"file_path": "/w/a.go"})}, "yes"},
		{"search", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("search", map[string]any{"pattern": "x"})}, "yes"},
		{"git log", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("execute", map[string]any{"command": "git log -3"})}, "yes"},
		{"edit", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("edit", map[string]any{"file_path": "/w/a.go", "new_string": "x"})}, "no"},
		{"rm", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("execute", map[string]any{"command": "rm -rf build"})}, "no"},
		{"flagged read", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("read", map[string]any{"file_path": "/w/.env"}),
			Danger: []GuardHit{{Check: "secrets"}}}, "no"},
		{"mode", Approval{Type: ApprovalMode, Options: opts, Mode: &ModeRequest{Mode: ModeEdit}}, "no"},
		{"question", Approval{Type: ApprovalQuestion, Options: []acp.PermissionOption{{OptionID: "a", Kind: acp.AllowOnce}}}, "cancelled"},
	} {
		v := decideSide(&c.a)
		got := v.outcome.OptionID
		if v.outcome.Outcome != "selected" {
			got = v.outcome.Outcome
		}
		if got != c.want || !v.res.Auto || v.res.By != "side" {
			t.Errorf("%s: %s %+v, want %s", c.name, got, v.res, c.want)
		}
	}
}
