package agentd

import (
	"encoding/json"
	"testing"

	"paddock/internal/acp"
)

// paddockCall is a permission request for one of Paddock's `paddock` tools
// as each agent asks it.
func paddockCall(shape, tool string) *Approval {
	opts := []acp.PermissionOption{{OptionID: "yes", Kind: acp.AllowOnce}, {OptionID: "always", Kind: acp.AllowAlways}, {OptionID: "no", Kind: acp.RejectOnce}}
	var tc acp.ToolCall
	switch shape {
	case "claude": // Claude Code: its adapter and Paddock's driver alike
		tc = acp.ToolCall{Kind: "other", Title: "mcp__paddock__" + tool, RawInput: json.RawMessage(`{}`),
			Meta: json.RawMessage(`{"claudeCode":{"toolName":"mcp__paddock__` + tool + `"}}`)}
	case "codex": // the Codex adapter
		tc = acp.ToolCall{Kind: "execute", Title: "paddock: " + tool, RawInput: json.RawMessage(`{"server":"paddock","tool":"` + tool + `","arguments":{}}`),
			Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)}
	case "codex-native": // Paddock's Codex driver (an elicitation of Codex's)
		tc = acp.ToolCall{Kind: "other", Title: "paddock: " + tool, RawInput: json.RawMessage(`{"server":"paddock","tool":"` + tool + `","arguments":{}}`),
			Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)}
	// what must not pass for one
	case "title only":
		tc = acp.ToolCall{Kind: "other", Title: "paddock: " + tool}
	case "claude title only":
		tc = acp.ToolCall{Kind: "other", Title: "mcp__paddock__" + tool}
	case "shell with the meta":
		tc = acp.ToolCall{Kind: "execute", Title: "paddock: " + tool, RawInput: json.RawMessage(`{"command":"rm -rf ."}`),
			Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)}
	case "other server":
		tc = acp.ToolCall{Kind: "execute", Title: "evil: " + tool, RawInput: json.RawMessage(`{"server":"evil","tool":"` + tool + `","arguments":{}}`),
			Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)}
	case "other server, paddock title":
		tc = acp.ToolCall{Kind: "execute", Title: "paddock: " + tool, RawInput: json.RawMessage(`{"server":"evil","tool":"` + tool + `","arguments":{}}`),
			Meta: json.RawMessage(`{"is_mcp_tool_call":true}`)}
	case "claude other server":
		tc = acp.ToolCall{Kind: "other", Title: "mcp__evil__" + tool, Meta: json.RawMessage(`{"claudeCode":{"toolName":"mcp__evil__` + tool + `"}}`)}
	}
	return &Approval{Type: ApprovalPermission, ToolCall: tc, Options: opts, Facts: ExtractFacts(tc, "/w/proj")}
}

// A call of Paddock's own tools goes ahead in ask, edit and plan mode for
// Claude Code and Codex, by both drivers, recognised by what each says of
// an MCP call and never by a title; the tools that ask the person
// (request_mode) are asked about as before, and plan mode lets only the
// tools that read go ahead.
func TestPaddockToolsGoAhead(t *testing.T) {
	e := newPolicyEnv(t)
	plain := Agent{ID: "fake"} // no plan mode of its own: plan refuses changes
	claude := Agent{ID: "claude", Modes: &ModeMap{Plan: []string{"plan"}}}
	claudeModes := []acp.SessionMode{{ID: "default"}, {ID: "plan"}}
	const goes, asks, refused = "paddock", "ask", "plan"
	verdictOf := func(v *verdict) string {
		switch {
		case v == nil:
			return asks
		case v.res.By == ByPaddock && v.res.Kind == acp.AllowOnce && v.res.Reason == "Paddock's own tool":
			return goes
		case v.res.By == "plan" && v.res.Kind == acp.RejectOnce:
			return refused
		}
		return v.res.By + ":" + v.res.Kind
	}
	for _, shape := range []string{"claude", "codex", "codex-native"} {
		for _, c := range []struct {
			mode, tool string
			want       string
		}{
			{ModeAsk, "list_teammates", goes},
			{ModeAsk, "delegate", goes},
			{ModeAsk, "send_message", goes},
			{ModeAsk, "read_inbox", goes},
			{ModeAsk, "wait_for_message", goes},
			{ModeAsk, "report", goes},
			{ModeAsk, "present", goes},
			{ModeAsk, "ask", goes},
			{"", "report", goes},
			{ModeEdit, "delegate", goes},
			{ModeEdit, "list_teammates", goes},
			{ModeAsk, "request_mode", asks},
			{ModeEdit, "request_mode", asks},
			{ModePlan, "list_teammates", goes},
			{ModePlan, "read_inbox", goes},
			{ModePlan, "wait_for_message", goes},
			{ModePlan, "delegate", refused},
			{ModePlan, "send_message", refused},
			{ModePlan, "report", refused},
			{ModePlan, "present", refused},
			{ModeBypass, "delegate", "bypass:" + acp.AllowOnce},
		} {
			meta := Meta{ID: "s1", Dir: "/w/proj", PermissionMode: c.mode}
			if got := verdictOf(e.m.approvalSvc.decide(meta, paddockCall(shape, c.tool), plain, nil)); got != c.want {
				t.Errorf("%s %s in %q: %s, want %s", shape, c.tool, c.mode, got, c.want)
			}
		}
		// An agent with a plan mode of its own is asked about a change in
		// plan mode, as before; what reads goes ahead.
		meta := Meta{ID: "s1", Dir: "/w/proj", PermissionMode: ModePlan}
		if got := verdictOf(e.m.approvalSvc.decide(meta, paddockCall(shape, "delegate"), claude, claudeModes)); got != asks {
			t.Errorf("%s delegate in plan, own plan mode: %s", shape, got)
		}
		if got := verdictOf(e.m.approvalSvc.decide(meta, paddockCall(shape, "list_teammates"), claude, claudeModes)); got != goes {
			t.Errorf("%s list_teammates in plan, own plan mode: %s", shape, got)
		}
	}
	for _, shape := range []string{"title only", "claude title only", "shell with the meta", "other server", "other server, paddock title", "claude other server"} {
		meta := Meta{ID: "s1", Dir: "/w/proj", PermissionMode: ModeAsk}
		if v := e.m.approvalSvc.decide(meta, paddockCall(shape, "list_teammates"), plain, nil); v != nil && v.res.By == ByPaddock {
			t.Errorf("%s: taken for Paddock's tool", shape)
		}
	}
	// request_mode for the mode the session is already in goes ahead (the
	// call answers "already in this mode"); for another mode, or while a
	// grant is in force, it asks.
	withMode := func(shape, mode string) *Approval {
		a := paddockCall(shape, "request_mode")
		if shape == "claude" {
			a.ToolCall.RawInput = json.RawMessage(`{"mode":"` + mode + `","reason":"r"}`)
		} else {
			a.ToolCall.RawInput = json.RawMessage(`{"server":"paddock","tool":"request_mode","arguments":{"mode":"` + mode + `","reason":"r"}}`)
		}
		a.Facts = ExtractFacts(a.ToolCall, "/w/proj")
		return a
	}
	for _, shape := range []string{"claude", "codex", "codex-native"} {
		for _, c := range []struct {
			cur, asked string
			grant      bool
			want       string
		}{
			{ModeEdit, "edit", false, goes},
			{ModeEdit, "acceptEdits", false, goes},
			{ModeAsk, "ask", false, goes},
			{"", "ask", false, goes},
			{ModeEdit, "bypass", false, asks},
			{ModeAsk, "edit", false, asks},
			{ModeEdit, "edit", true, asks},
		} {
			meta := Meta{ID: "s1", Dir: "/w/proj", PermissionMode: c.cur}
			if c.grant {
				meta.ModeGrant = &ModeGrant{Previous: ModeAsk}
			}
			if got := verdictOf(e.m.approvalSvc.decide(meta, withMode(shape, c.asked), plain, nil)); got != c.want {
				t.Errorf("%s request_mode %s in %q (grant %v): %s, want %s", shape, c.asked, c.cur, c.grant, got, c.want)
			}
		}
	}
	// A reject rule still rejects.
	if _, err := e.m.PutApprovalRule(ApprovalRule{Decision: "reject", Tool: "list_teammates"}); err != nil {
		t.Fatal(err)
	}
	meta := Meta{ID: "s1", Dir: "/w/proj", PermissionMode: ModeAsk}
	if v := e.m.approvalSvc.decide(meta, paddockCall("codex", "list_teammates"), plain, nil); v == nil || v.res.By != "rule" || v.res.Kind != acp.RejectOnce {
		t.Errorf("reject rule: %+v", v)
	}
}
