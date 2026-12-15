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
		v := decideGranted(Meta{SideOf: "p"}, GrantsOf(Meta{SideOf: "p"}), &c.a)
		got := v.outcome.OptionID
		if v.outcome.Outcome != "selected" {
			got = v.outcome.Outcome
		}
		if got != c.want || !v.res.Auto || v.res.By != "side" {
			t.Errorf("%s: %s %+v, want %s", c.name, got, v.res, c.want)
		}
	}
}

// Every request of the secretary is answered without the person: its own
// paddock tools, reads and edits inside its folder go ahead; commands that
// write, edits elsewhere, anything the guard flags and any mode request
// are refused.
func TestDecideSecretary(t *testing.T) {
	opts := []acp.PermissionOption{{OptionID: "yes", Kind: acp.AllowOnce}, {OptionID: "always", Kind: acp.AllowAlways}, {OptionID: "no", Kind: acp.RejectOnce}}
	meta := Meta{Dir: "/home/secretary", Role: RoleSecretary}
	facts := func(kind string, input any) Facts {
		raw, _ := json.Marshal(input)
		return ExtractFacts(acp.ToolCall{Kind: kind, Title: kind, RawInput: raw}, meta.Dir)
	}
	tool := Facts{Tool: "mcp__paddock__overview", Kind: "other", Title: "mcp__paddock__overview"}
	for _, c := range []struct {
		name string
		a    Approval
		want string
	}{
		{"its tool", Approval{Type: ApprovalPermission, Options: opts, Facts: tool}, "yes"},
		{"codex mcp call", Approval{Type: ApprovalPermission, Options: opts, ToolCall: acp.ToolCall{Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)},
			Facts: Facts{Kind: "execute", Title: "paddock: overview"}}, "yes"},
		{"codex mcp call as it comes", func() Approval {
			tc := acp.ToolCall{Kind: "execute", Title: "paddock: overview", RawInput: json.RawMessage(`{"server":"paddock","tool":"overview","arguments":{}}`),
				Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)}
			return Approval{Type: ApprovalPermission, Options: opts, ToolCall: tc, Facts: ExtractFacts(tc, meta.Dir)}
		}(), "yes"},
		{"codex shell named like the tool", func() Approval {
			tc := acp.ToolCall{Kind: "execute", Title: "paddock: overview", RawInput: json.RawMessage(`{"command":"paddock: overview"}`),
				Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)}
			return Approval{Type: ApprovalPermission, Options: opts, ToolCall: tc, Facts: ExtractFacts(tc, meta.Dir)}
		}(), "no"},
		{"codex other server", Approval{Type: ApprovalPermission, Options: opts, ToolCall: acp.ToolCall{Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)},
			Facts: Facts{Kind: "execute", Title: "evil: overview"}}, "no"},
		{"codex shell titled paddock", Approval{Type: ApprovalPermission, Options: opts,
			Facts: Facts{Kind: "execute", Title: "paddock: rm -rf /", Command: "rm -rf /"}}, "no"},
		{"codex shell with a forged meta", Approval{Type: ApprovalPermission, Options: opts, ToolCall: acp.ToolCall{Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)},
			Facts: Facts{Kind: "execute", Title: "paddock: x", Command: "rm -rf /"}}, "no"},
		{"read", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("read", map[string]any{"file_path": "/x/a.go"})}, "yes"},
		{"its notes", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("edit", map[string]any{"file_path": "/home/secretary/NOTES.md", "new_string": "x"})}, "yes"},
		{"edit elsewhere", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("edit", map[string]any{"file_path": "/x/a.go", "new_string": "x"})}, "no"},
		{"rm", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("execute", map[string]any{"command": "rm -rf build"})}, "no"},
		{"paddock command", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("execute", map[string]any{"command": "paddock team start x"})}, "no"},
		{"flagged tool", Approval{Type: ApprovalPermission, Options: opts, Facts: tool, Danger: []GuardHit{{Check: "x"}}}, "no"},
		{"mode", Approval{Type: ApprovalMode, Options: opts, Mode: &ModeRequest{Mode: ModeBypass}}, "no"},
	} {
		v := decideGranted(meta, GrantsOf(meta), &c.a)
		got := v.outcome.OptionID
		if v.outcome.Outcome != "selected" {
			got = v.outcome.Outcome
		}
		if got != c.want || !v.res.Auto || v.res.By != RoleSecretary {
			t.Errorf("%s: %s %+v, want %s", c.name, got, v.res, c.want)
		}
	}
}

// Every request of an advisor is answered without the person: reads and
// read-only commands inside its folder go ahead; every edit (even inside),
// every command that writes, anything outside, a fetch, a paddock tool,
// anything the guard flags, a mode request and a question are refused.
func TestDecideAdvisor(t *testing.T) {
	opts := []acp.PermissionOption{{OptionID: "yes", Kind: acp.AllowOnce}, {OptionID: "always", Kind: acp.AllowAlways}, {OptionID: "no", Kind: acp.RejectOnce}}
	meta := Meta{Dir: "/w/team", Role: RoleAdvisor}
	facts := func(kind string, input any) Facts {
		raw, _ := json.Marshal(input)
		return ExtractFacts(acp.ToolCall{Kind: kind, Title: kind, RawInput: raw}, meta.Dir)
	}
	for _, c := range []struct {
		name string
		a    Approval
		want string
	}{
		{"read inside", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("read", map[string]any{"file_path": "/w/team/a.go"})}, "yes"},
		{"search", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("search", map[string]any{"pattern": "x"})}, "yes"},
		{"git diff", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("execute", map[string]any{"command": "git diff --stat"})}, "yes"},
		{"read outside", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("read", map[string]any{"file_path": "/etc/passwd"})}, "no"},
		{"edit inside", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("edit", map[string]any{"file_path": "/w/team/a.go", "new_string": "x"})}, "no"},
		{"write command", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("execute", map[string]any{"command": "go test ./... > out.txt"})}, "no"},
		{"rm", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("execute", map[string]any{"command": "rm -rf build"})}, "no"},
		{"fetch", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("fetch", map[string]any{"url": "https://example.com"})}, "no"},
		{"paddock tool", Approval{Type: ApprovalPermission, Options: opts, Facts: Facts{Tool: "mcp__paddock__report", Kind: "other", Title: "mcp__paddock__report"}}, "no"},
		{"flagged read", Approval{Type: ApprovalPermission, Options: opts, Facts: facts("read", map[string]any{"file_path": "/w/team/.env"}),
			Danger: []GuardHit{{Check: "secrets"}}}, "no"},
		{"mode", Approval{Type: ApprovalMode, Options: opts, Mode: &ModeRequest{Mode: ModeBypass}}, "no"},
		{"question", Approval{Type: ApprovalQuestion, Options: []acp.PermissionOption{{OptionID: "a", Kind: acp.AllowOnce}}}, "cancelled"},
	} {
		v := decideGranted(meta, GrantsOf(meta), &c.a)
		got := v.outcome.OptionID
		if v.outcome.Outcome != "selected" {
			got = v.outcome.Outcome
		}
		if got != c.want || !v.res.Auto || v.res.By != RoleAdvisor {
			t.Errorf("%s: %s %+v, want %s", c.name, got, v.res, c.want)
		}
	}
}
