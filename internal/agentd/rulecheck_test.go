package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
)

// The rule check a program's PreToolUse hook asks (Claude Code under its
// own acceptEdits or bypassPermissions): a reject rule refuses, shown as a
// request a rule answered; an allow rule allows nothing more than the
// mode does (the check says only "not refused").
func TestRuleCheckRejectsOnly(t *testing.T) {
	e := newPolicyEnv(t)
	meta, ch := e.start(t, CreateRequest{Agent: "fake", Mode: "bypass"})
	if _, err := e.m.PutApprovalRule(ApprovalRule{Decision: "reject", Command: "rm *"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.PutApprovalRule(ApprovalRule{Decision: "allow", Command: "ls *"}); err != nil {
		t.Fatal(err)
	}
	s := e.m.get(meta.ID)
	bash := func(cmd string) acp.RuleCheckRequest {
		in, _ := json.Marshal(map[string]string{"command": cmd})
		return acp.RuleCheckRequest{SessionID: meta.ACPSession, ToolCall: acp.ToolCall{ToolCallID: "t-" + cmd, Title: cmd, Kind: "execute", RawInput: in}}
	}
	res, err := s.RuleCheck(context.Background(), bash("rm -rf build"))
	if err != nil || !res.Reject || res.Rule == "" {
		t.Fatalf("rm: %+v %v", res, err)
	}
	ev := nextEvent(t, ch, isKind(EventResolved))
	var r Resolution
	_ = json.Unmarshal(ev.Data, &r)
	if r.By != "rule" || r.Kind != acp.RejectOnce || !r.Auto {
		t.Errorf("resolution %+v", r)
	}
	for _, cmd := range []string{"ls -la", "make"} {
		if res, err := s.RuleCheck(context.Background(), bash(cmd)); err != nil || res.Reject || !res.Reach {
			t.Errorf("%s: %+v %v", cmd, res, err)
		}
	}
}

// Codex runs its own edit and bypass modes through the pool, unless a
// reject rule could reach the session: then Paddock enforces them, decided
// again when a rule is added or removed. Claude Code asks from its hook,
// so it keeps its own modes, unless its settings turn hooks off.
func TestCodexEnforcedWhenARejectRuleCouldReach(t *testing.T) {
	e := newPolicyEnv(t)
	var codex, claude Agent
	for _, a := range Builtins() {
		switch a.ID {
		case "codex":
			codex = a
		case "claude":
			claude = a
		}
	}
	dir := t.TempDir()
	meta := Meta{ID: "s1", Agent: "codex", Dir: dir, Gateway: true, PermissionMode: ModeAsk}
	codex = withModeEnforcement(codex, meta)
	if e.m.mustEnforce(codex, meta) {
		t.Fatal("enforced with no rule")
	}
	put := func(r ApprovalRule) string {
		t.Helper()
		r.Decision = "reject"
		saved, err := e.m.PutApprovalRule(r)
		if err != nil {
			t.Fatal(err)
		}
		return saved.ID
	}
	// rules whose scope leaves the session out
	put(ApprovalRule{Agent: "kimi", Command: "rm *"})
	put(ApprovalRule{Project: "/elsewhere/proj", Command: "rm *"})
	put(ApprovalRule{Session: "other", Command: "rm *"})
	if e.m.mustEnforce(codex, meta) {
		t.Fatal("enforced for rules that can't reach it")
	}

	// a live session follows a rule as it is added and removed
	s := &Session{m: e.m, agent: codex, meta: meta}
	e.m.mu.Lock()
	e.m.live[meta.ID] = s
	e.m.mu.Unlock()
	t.Cleanup(func() {
		e.m.mu.Lock()
		delete(e.m.live, meta.ID)
		e.m.mu.Unlock()
	})
	cavail := []acp.SessionMode{{ID: "read-only"}, {ID: "auto"}, {ID: "agent"}, {ID: "full-access"}}
	if agentModeFor(s.modeAgent(), ModeBypass, cavail) != "full-access" {
		t.Fatal("not its own bypass")
	}
	id := put(ApprovalRule{Agent: "codex", Command: "rm *"})
	if !s.enforce.Load() || agentModeFor(s.modeAgent(), ModeBypass, cavail) != "read-only" || agentModeFor(s.modeAgent(), ModeAuto, cavail) != "read-only" {
		t.Fatal("not enforced once a rule could reach it")
	}
	if err := e.m.DeleteApprovalRule(id); err != nil {
		t.Fatal(err)
	}
	if s.enforce.Load() {
		t.Fatal("still enforced with the rule gone")
	}

	put(ApprovalRule{Command: "rm *"})
	cm := Meta{ID: "s2", Agent: "claude", Dir: dir, Gateway: true}
	if e.m.mustEnforce(withModeEnforcement(claude, cm), cm) {
		t.Error("Claude Code enforced: its hook asks")
	}
	cm.Settings = &agentcfg.Settings{HooksOff: true}
	if !e.m.mustEnforce(withModeEnforcement(claude, cm), cm) {
		t.Error("Claude Code with hooks off not enforced")
	}
}

// Hooks turned off in the person's or the project's own Claude Code
// settings (only read) count as the session's: Paddock enforces. Droid
// run direct is enforced too; Devin, whose asking mode is read-only, is
// left its own modes.
func TestEnforcedWhenHooksOffOrDirect(t *testing.T) {
	e := newPolicyEnv(t)
	agents := map[string]Agent{}
	for _, a := range Builtins() {
		agents[a.ID] = a
	}
	if _, err := e.m.PutApprovalRule(ApprovalRule{Decision: "reject", Command: "rm *"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	cm := Meta{ID: "s1", Agent: "claude", Dir: dir, Gateway: true}
	claude := withModeEnforcement(agents["claude"], cm)
	if e.m.mustEnforce(claude, cm) {
		t.Fatal("enforced with hooks on")
	}
	for _, f := range []string{"settings.json", "settings.local.json"} {
		p := filepath.Join(dir, ".claude", f)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(`{"disableAllHooks": true}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if !e.m.mustEnforce(claude, cm) {
			t.Errorf("project %s turns hooks off: not enforced", f)
		}
		_ = os.Remove(p)
	}
	// never the person's own: a settings folder of the test's
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	user := agentcfg.Find("claude").Files(agentcfg.System()).Config
	if !strings.HasPrefix(user, os.Getenv("CLAUDE_CONFIG_DIR")) {
		t.Fatalf("settings at %s, outside the test's folder", user)
	}
	if err := os.WriteFile(user, []byte(`{"disableAllHooks": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !e.m.mustEnforce(claude, cm) {
		t.Error("the person's settings turn hooks off: not enforced")
	}

	dm := Meta{ID: "s2", Agent: "droid", Dir: dir, PermissionMode: ModeBypass}
	if !e.m.mustEnforce(agents["droid"], dm) {
		t.Error("Droid direct not enforced")
	}
	dm.Agent = "devin"
	if e.m.mustEnforce(agents["devin"], dm) {
		t.Error("Devin enforced: its ask is read-only")
	}
}
