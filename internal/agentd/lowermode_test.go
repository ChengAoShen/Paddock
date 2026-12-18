package agentd

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

// The owner's decisions of 2026-12-18 (docs/权限与通讯.md): in auto and
// bypass an agent's request for a lower mode asks nobody; with plan on a
// read inside the workspace goes ahead and an allow rule lets nothing
// that changes things run.

func TestLowersMode(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{ModeBypass, ModeEdit, true}, {ModeBypass, ModeAuto, true}, {ModeBypass, ModeAsk, true}, {ModeBypass, ModePlan, true},
		{ModeAuto, ModeEdit, true}, {ModeAuto, ModePlan, true}, {ModeAuto, ModeBypass, false}, {ModeAuto, ModeAuto, false},
		{ModeEdit, ModeAsk, false}, {ModeAsk, ModePlan, false}, {ModePlan, ModeAsk, false}, {ModeBypass, "", false},
		{"bypassPermissions", "default", true}, // the programs' own ids
	} {
		if got := lowersMode(c.from, NormalizeMode(c.to)); got != c.want {
			t.Errorf("lowersMode(%s, %s) = %v", c.from, c.to, got)
		}
	}
}

func TestLowerModeAsksNobody(t *testing.T) {
	e := newPolicyEnv(t)
	ctx := context.Background()
	never := func(a Approval) *AnswerRequest {
		t.Errorf("asked: %+v", a.Mode)
		return &AnswerRequest{Decision: "reject"}
	}
	// Claude Code's own EnterPlanMode under bypass: switched at once.
	meta, ch := e.start(t, CreateRequest{Agent: "cc", Mode: "bypass", Pool: true})
	enter := acptest.Perm{Title: "Enter plan mode?", Kind: "switch_mode", Tool: "EnterPlanMode",
		Options: []acp.PermissionOption{{OptionID: "yes", Name: "Yes, enter plan mode", Kind: acp.AllowOnce}, {OptionID: "no", Name: "No", Kind: acp.RejectOnce}}}
	text, res := turn(t, e.m, ch, meta.ID, permStep(enter), never)
	if !strings.Contains(text, "perm: yes") || len(res) != 1 || !res[0].Auto || res[0].By != "lower_mode" {
		t.Fatalf("enter plan under bypass: %q %+v", text, res)
	}
	if pm := e.m.get(meta.ID).Meta().PermissionMode; pm != ModePlan {
		t.Errorf("mode after: %s", pm)
	}

	// request_mode under auto for edit: approved at once, a grant as an
	// approval would be.
	am, _ := e.start(t, CreateRequest{Agent: "fake", Mode: "auto"})
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	out, err := e.m.RequestMode(rctx, am.ID, ModeAskRequest{Mode: "edit", Reason: "careful now"})
	cancel()
	if err != nil || !out.Approved || out.Mode != ModeEdit {
		t.Fatalf("lower request: %+v %v", out, err)
	}
	if mm := e.m.get(am.ID).Meta(); mm.PermissionMode != ModeEdit || mm.ModeGrant == nil || mm.ModeGrant.Previous != ModeAuto {
		t.Errorf("after: %s %+v", mm.PermissionMode, mm.ModeGrant)
	}

	// Going higher still asks: from edit to auto waits on the person.
	rctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
	out, err = e.m.RequestMode(rctx, am.ID, ModeAskRequest{Mode: "auto"})
	cancel()
	if err == nil || out.Approved {
		t.Errorf("higher request was not asked: %+v %v", out, err)
	}
}

func TestPlanReadsAndAllowRules(t *testing.T) {
	e := newPolicyEnv(t)
	if _, err := e.m.PutApprovalRule(ApprovalRule{Decision: "allow", Command: "make release*"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.PutApprovalRule(ApprovalRule{Decision: "reject", Command: "git push*"}); err != nil {
		t.Fatal(err)
	}
	meta, ch := e.start(t, CreateRequest{Agent: "cc", Mode: "plan", Pool: true})
	// A read inside the workspace the program asks about goes ahead.
	in := filepath.Join(meta.Dir, "a.go")
	raw, _ := json.Marshal(map[string]string{"file_path": in})
	read := acptest.Perm{Title: "Read a.go", Kind: "read", Tool: "Read", Input: raw, Paths: []string{in}}
	text, res := turn(t, e.m, ch, meta.ID, permStep(read), func(a Approval) *AnswerRequest {
		t.Error("a read was asked")
		return &AnswerRequest{Decision: "reject"}
	})
	if !strings.Contains(text, "perm: yes") || len(res) != 1 || res[0].By != "read_only" {
		t.Fatalf("read: %q %+v", text, res)
	}
	// An allow rule does not let a command run under plan: it is asked.
	asked := false
	text, _ = turn(t, e.m, ch, meta.ID, permStep(bashPerm("make release")), func(Approval) *AnswerRequest {
		asked = true
		return &AnswerRequest{Decision: "reject"}
	})
	if !asked || !strings.Contains(text, "perm: no") {
		t.Errorf("allow rule under plan: asked=%v %q", asked, text)
	}
	// A reject rule refuses as in every mode.
	text, res = turn(t, e.m, ch, meta.ID, permStep(bashPerm("git push origin main")), nil)
	if !strings.Contains(text, "perm: no") || len(res) != 1 || res[0].By != "rule" {
		t.Errorf("reject rule under plan: %q %+v", text, res)
	}
	// Out of plan the allow rule answers again.
	if _, err := e.m.SetMode(context.Background(), meta.ID, ModeSetRequest{Mode: "ask"}); err != nil {
		t.Fatal(err)
	}
	text, res = turn(t, e.m, ch, meta.ID, permStep(bashPerm("make release")), nil)
	if !strings.Contains(text, "perm: yes") || len(res) != 1 || res[0].By != "rule" {
		t.Errorf("allow rule in ask: %q %+v", text, res)
	}
}
