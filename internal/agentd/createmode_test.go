package agentd

import (
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
)

// A session made with one of Paddock's modes (the New task page sends
// ask, edit, plan or bypass for every agent, whatever its program) starts
// in it, the program put in its own mode through the same tables a
// switch in a running conversation uses; an old client's program ids and
// auto_approve are still taken.
func TestCreateWithPaddockModes(t *testing.T) {
	e := newPolicyEnv(t)
	a, _ := e.m.reg.Get("fake")
	cx := a
	cx.ID, cx.Name, cx.Modes = "cx", "CX", Builtins()[1].Modes
	cx.Env = map[string]string{}
	for k, v := range a.Env {
		cx.Env[k] = v
	}
	cx.Env[acptest.ModesEnv] = "read-only,workspace-write,agent,agent-full-access"
	e.m.reg.Add(cx)
	for _, c := range []struct {
		agent, mode, pm, own string
	}{
		// The fake program: Paddock's mode in force, whatever its own.
		{"fake", "ask", ModeAsk, ""}, {"fake", "edit", ModeEdit, ""}, {"fake", "plan", ModePlan, ""}, {"fake", "bypass", ModeBypass, ""},
		// Claude Code's table: edit and bypass are Paddock's to enforce.
		{"cc", "ask", ModeAsk, "default"}, {"cc", "edit", ModeEdit, "default"}, {"cc", "plan", ModePlan, "plan"}, {"cc", "bypass", ModeBypass, "default"},
		// Codex's: it stays in read-only, planning is its option.
		{"cx", "ask", ModeAsk, "read-only"}, {"cx", "edit", ModeEdit, "read-only"}, {"cx", "plan", ModePlan, "read-only"}, {"cx", "bypass", ModeBypass, "read-only"},
		// An old client's ids.
		{"cc", "acceptEdits", ModeEdit, "default"}, {"cc", "bypassPermissions", ModeBypass, "default"},
		{"cx", "full-access", ModeBypass, "read-only"}, {"fake", "auto-edit", ModeEdit, ""}, {"fake", "edits", ModeEdit, ""},
	} {
		meta, _ := e.start(t, CreateRequest{Agent: c.agent, Mode: c.mode, Pool: true}) // through the gateway: Paddock enforces edit and bypass
		if meta.PermissionMode != c.pm || c.own != "" && meta.Mode != c.own {
			t.Errorf("%s %q: paddock %q, own %q; want %q, %q", c.agent, c.mode, meta.PermissionMode, meta.Mode, c.pm, c.own)
		}
	}

	// Bypass at creation is the conversation's bypass until revoked: a
	// command goes ahead by itself.
	meta, ch := e.start(t, CreateRequest{Agent: "fake", Mode: "bypass"})
	text, res := turn(t, e.m, ch, meta.ID, permStep(bashPerm("make all")), nil)
	if !strings.Contains(text, "perm: yes") || len(res) == 0 || res[0].By != "bypass" {
		t.Fatalf("bypass at creation: %q %+v", text, res)
	}
	// An old client's page-wide "full auto": auto_approve still answers.
	meta, ch = e.start(t, CreateRequest{Agent: "fake", AutoApprove: true})
	text, res = turn(t, e.m, ch, meta.ID, permStep(bashPerm("make all")), nil)
	if !strings.Contains(text, "perm: yes") || len(res) == 0 || res[0].By != "auto_approve" {
		t.Fatalf("auto_approve: %q %+v", text, res)
	}
}
