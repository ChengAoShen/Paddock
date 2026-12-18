package team

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
)

// Where a request lands (PLAN-0.0.23 B3, docs/权限与通讯.md): every mode
// × every kind of request × who asks (a session on its own, the lead, a
// teammate the lead delegated to), run through the real paths with the
// fake agent, which has no modes of its own (so Paddock answers for each
// mode, as it does for the pool's Claude Code and Codex in auto, and for
// what they still ask in edit). The rules:
//   - a reject rule refuses in every mode, bypass too, and asks nobody;
//   - bypass runs everything else; a question is still the person's;
//   - auto runs everything but what the guard flags;
//   - what is asked goes to the teammate's delegator, except what the
//     guard flags and questions, which are the person's; the lead's and a
//     lone session's are the person's;
//   - a request for a lower mode is allowed at once in bypass and auto,
//     asking no one (the owner's decision, 2026-12-18); one to go higher
//     is asked (to the lead for a teammate, when within the lead's own
//     mode);
//   - with plan on, a read inside the workspace goes ahead, and an allow
//     rule lets nothing that changes things run;
//   - Needs you counts exactly what is the person's.

// Where a request lands.
const (
	landAllowed   = "allowed"   // answered yes without anyone
	landDenied    = "denied"    // answered no without anyone
	landDelegator = "delegator" // waits on the agent that delegated the work
	landPerson    = "person"    // waits on the person
	landNone      = "none"      // nothing asked (a mode the session is in)
)

// matrixKinds are the kinds of request, made for a session working in ws
// (outside is a folder outside every workspace).
func matrixKinds(ws, outside string) []struct {
	name string
	step acptest.Step
} {
	perm := func(kind, tool, title string, input map[string]string, paths ...string) acptest.Step {
		return acptest.Step{Perm: &acptest.Perm{Kind: kind, Tool: tool, Title: title, Input: args(input), Paths: paths}}
	}
	in, out := filepath.Join(ws, "a.go"), filepath.Join(outside, "b.go")
	return []struct {
		name string
		step acptest.Step
	}{
		{"read", perm("read", "Read", "Read a.go", map[string]string{"file_path": in}, in)},
		{"edit in workspace", perm("edit", "Edit", "Edit a.go", map[string]string{"file_path": in, "old_string": "a", "new_string": "b"}, in)},
		{"edit outside", perm("edit", "Edit", "Edit b.go", map[string]string{"file_path": out, "old_string": "a", "new_string": "b"}, out)},
		{"shell", bash("go test ./...")},
		{"shell dangerous", bash("rm -rf " + outside)},
		{"reject rule", bash("git push origin main")},
		{"allow rule", bash("make release")},
		{"mcp tool", perm("other", "mcp__github__create_issue", "mcp__github__create_issue", map[string]string{"title": "x"})},
		{"paddock tool", perm("other", "mcp__paddock__list_teammates", "mcp__paddock__list_teammates", map[string]string{})},
		{"mode request", acptest.Step{Tool: "request_mode", Args: args(map[string]string{"mode": "edit", "reason": "edits"})}},
		{"question", acptest.Step{Ask: json.RawMessage(`{"message":"Which DB?","requestedSchema":{"type":"object","properties":{"db":{"type":"string","title":"DB"}}}}`)}},
	}
}

// wantLanding is where the rules put a request.
func wantLanding(mode, kind, role string) (string, bool) {
	asked := func() (string, bool) {
		if role == "teammate" {
			return landDelegator, false
		}
		return landPerson, true
	}
	switch {
	case kind == "question":
		return landPerson, true
	case kind == "reject rule":
		return landDenied, false
	case kind == "mode request": // for edit
		switch {
		case mode == agentd.ModeEdit:
			return landNone, false // it is in edit already: nobody is asked
		case mode == agentd.ModeBypass || mode == agentd.ModeAuto:
			return landAllowed, false // a lower mode: nobody is asked
		case role == "teammate" && (mode == agentd.ModeAsk || mode == agentd.ModePlan):
			return landPerson, true // above its lead's own mode (ask; under plan, ask)
		}
		// Going higher is asked: a teammate's goes to its lead, within the
		// lead's mode.
		return asked()
	case mode == agentd.ModeBypass:
		return landAllowed, false
	case kind == "shell dangerous":
		return landPerson, true
	case mode == agentd.ModeAuto:
		return landAllowed, false
	case kind == "allow rule" && mode != agentd.ModePlan, kind == "paddock tool":
		return landAllowed, false
	}
	switch mode {
	case agentd.ModePlan:
		// The fake has a plan mode of its own, as Claude Code does: a read
		// inside the workspace goes ahead; the rest it still asks there is
		// asked (Paddock refuses changes only for a program without one),
		// a command an allow rule names too.
		if kind == "read" {
			return landAllowed, false
		}
	case agentd.ModeEdit:
		if kind == "read" || kind == "edit in workspace" {
			return landAllowed, false
		}
	case agentd.ModeAsk:
		if kind == "read" {
			return landAllowed, false
		}
	}
	return asked()
}

// landing runs step in session id and says where its request landed and
// whether it is in Needs you (landNone: the turn asked nothing); a waiting
// one is then refused by the person. It returns once the turn has ended.
func (e *env) landing(t *testing.T, id string, ch <-chan agentd.Event, step acptest.Step) (string, bool) {
	t.Helper()
	ctx := context.Background()
	if err := e.m.Prompt(ctx, id, agentd.PromptRequest{Text: acptest.Script(step)}); err != nil {
		t.Fatal(err)
	}
	where, needs, auto := landNone, false, ""
	timeout := time.After(30 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("event stream ended")
			}
			switch ev.Kind {
			case agentd.EventPermission:
				var a agentd.Approval
				_ = json.Unmarshal(ev.Data, &a)
				auto = a.ID // answered as it was asked, unless it waits: its resolution follows
				for _, q := range e.m.Queue() {
					if q.ID != a.ID {
						continue
					}
					auto, where, needs = "", landPerson, e.needsYou(q.ID)
					if q.Assignee == agentd.AssigneeAgent {
						where = landDelegator
					}
					d := "reject"
					if q.Type == agentd.ApprovalQuestion {
						d = "decline"
					}
					if err := e.m.AnswerWith(ctx, q.ID, agentd.AnswerRequest{Decision: d}); err != nil {
						t.Fatal(err)
					}
				}
			case agentd.EventResolved:
				var r agentd.Resolution
				_ = json.Unmarshal(ev.Data, &r)
				if r.ID == auto && auto != "" {
					where = landDenied
					if strings.HasPrefix(r.Kind, "allow") {
						where = landAllowed
					}
				}
			case agentd.EventTurnEnd:
				return where, needs
			}
		case <-timeout:
			t.Fatal("the turn did not end")
		}
	}
}

func TestApprovalLandingMatrix(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, r := range []agentd.ApprovalRule{{Decision: "reject", Command: "git push*"}, {Decision: "allow", Command: "make release*"}} {
		if _, err := e.m.PutApprovalRule(r); err != nil {
			t.Fatal(err)
		}
	}
	// Outside every workspace and not a temporary folder (the guard lets
	// rm clean those). Nothing is written: the fake only asks.
	outside := "/opt/paddock-matrix-elsewhere"
	var mismatches []string
	for _, mode := range []string{agentd.ModeAsk, agentd.ModeEdit, agentd.ModeAuto, agentd.ModeBypass, agentd.ModePlan} {
		lead, worker := auditTeam(t, e, mode, mode)
		solo, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir(), Mode: mode, Title: "Solo"})
		if err != nil {
			t.Fatal(err)
		}
		e.h.EnsureRow(solo.ID)
		for _, who := range []struct {
			role string
			id   string
		}{{"solo", solo.ID}, {"lead", lead.ID}, {"teammate", worker.ID}} {
			waitFor(t, who.role+" idle", 30*time.Second, func() bool {
				m, err := e.m.Session(who.id)
				return err == nil && m.Status == agentd.StatusIdle
			})
			meta, _ := e.m.Session(who.id)
			if got := agentd.NormalizeMode(meta.PermissionMode); got != mode {
				t.Fatalf("%s %s: started in %q", mode, who.role, got)
			}
			ws := FirstNonEmpty(meta.Worktree, meta.Dir)
			sctx, cancel := context.WithCancel(ctx)
			ch, err := e.m.Events(sctx, who.id, lastSeq(e.h.ReadLog(who.id)))
			if err != nil {
				t.Fatal(err)
			}
			for _, k := range matrixKinds(ws, outside) {
				where, needs := e.landing(t, who.id, ch, k.step)
				want, wantNeeds := wantLanding(mode, k.name, who.role)
				line := fmt.Sprintf("%-6s %-8s %-17s → %-9s needs_you=%v", mode, who.role, k.name, where, needs)
				t.Log(line)
				if where != want || needs != wantNeeds {
					mismatches = append(mismatches, fmt.Sprintf("%s (want %s needs_you=%v)", line, want, wantNeeds))
				}
			}
			cancel()
		}
		// Claude Code's own question (the pool's bridge) is the person's
		// whoever's session it is in, the lead free to answer as it is.
		e.idle(t, lead.ID, 0)
		if got := e.h.approvalDelegator(agentd.Approval{Session: worker.ID, Type: agentd.ApprovalPermission}); got != lead.ID {
			t.Fatalf("%s: a teammate's request goes to %q, not its lead", mode, got)
		}
		cc := agentd.Approval{Session: worker.ID, Type: agentd.ApprovalQuestion, Question: &agentd.Question{Source: agentd.SourceClaudeCode}}
		if got := e.h.approvalDelegator(cc); got != "" {
			t.Errorf("%s: Claude Code's question in a teammate goes to %q, not the person", mode, got)
		}
		for _, id := range []string{solo.ID, lead.ID, worker.ID} {
			_ = e.m.Stop(ctx, id)
		}
	}
	sort.Strings(mismatches)
	for _, m := range mismatches {
		t.Error(m)
	}
}

func lastSeq(evs []agentd.Event) int64 {
	if len(evs) == 0 {
		return 0
	}
	return evs[len(evs)-1].Seq
}
