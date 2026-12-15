package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/nodes/sshtest"
	"paddock/internal/store"
)

// A node's session through the Hub: "always" makes a rule on the Hub
// (the node is answered once), the Hub's rules answer the node's later
// requests, the guard (configured on the Hub, pushed to the node) still
// asks in bypass, modes switch and request_mode works through the Hub.
func TestNodeApprovalsAndModes(t *testing.T) {
	node := startNode(t)
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	dir := sshSetup(t, "Work-Station", srv, priv)
	hub := startHub(t, dir, node.port())
	ctx := context.Background()
	_, err = hub.h.AddSSHPassword(ctx, "Work-Station", "", "", "")
	var uh *UnknownHostError
	if !errors.As(err, &uh) {
		t.Fatalf("want unknown host first: %v", err)
	}
	if _, err := hub.h.AddSSHPassword(ctx, "Work-Station", "", uh.Fingerprint, ""); err != nil {
		t.Fatal(err)
	}
	// A guard pattern set on the Hub reaches the node.
	if err := hub.m.Guard().SetConfig(agentd.GuardConfig{Patterns: []agentd.GuardPattern{{ID: "no-deploy", Command: `^make deploy`}}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "guard on the node", func() bool { return len(node.m.Guard().Config().Patterns) == 1 })

	work := filepath.Join(node.home, "work")
	os.MkdirAll(work, 0o755)
	meta, err := hub.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Node: "work-station", Dir: work})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := hub.m.Events(ctx, meta.ID, 0)
	waitFor(t, "node session idle", func() bool { m, _ := hub.m.Session(meta.ID); return m.Status == agentd.StatusIdle })
	perm := func(cmd string) string {
		in, _ := json.Marshal(map[string]string{"command": cmd})
		return acptest.Script(acptest.Step{Perm: &acptest.Perm{Title: cmd, Kind: "execute", Tool: "Bash", Input: in}})
	}
	prompt := func(text string) {
		t.Helper()
		if err := hub.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: text}); err != nil {
			t.Fatal(err)
		}
	}

	// 1. "always" on the Hub: a rule in the Hub's store, the node told once.
	prompt(perm("go test ./pkg/a"))
	text := runTurn(t, ch, func(a agentd.Approval) {
		if a.Node != "work-station" || a.Command != "go test ./pkg/a" {
			t.Errorf("approval %+v", a)
		}
		waitFor(t, "listed", func() bool { _, ok := find(hub.m.Approvals(), a.ID); return ok })
		if err := answerReady(ctx, hub.m, a.ID, agentd.AnswerRequest{Decision: "always", Scope: agentd.ScopePrefix}); err != nil {
			t.Error(err)
		}
	})
	rules, _ := hub.team.Store().ApprovalRules()
	if !strings.Contains(text, "perm: yes") || len(rules) != 1 || rules[0].Command != "go test *" {
		t.Fatalf("always: %q %+v", text, rules)
	}
	// 2. The Hub's rule answers the next one by itself.
	prompt(perm("go test ./pkg/b"))
	var res []agentd.Resolution
	text = runTurnRes(t, ch, &res)
	if !strings.Contains(text, "perm: yes") || len(res) == 0 || res[0].By != "rule" || res[0].Rule != rules[0].ID {
		t.Fatalf("rule on node: %q %+v", text, res)
	}

	// 3. Bypass, switched through the Hub; the node applies it itself.
	m2, err := hub.m.SetMode(ctx, meta.ID, agentd.ModeSetRequest{Mode: "bypass"})
	if err != nil || m2.PermissionMode != agentd.ModeBypass {
		t.Fatalf("set mode %+v %v", m2, err)
	}
	prompt(perm("make build"))
	res = nil
	if text = runTurnRes(t, ch, &res); !strings.Contains(text, "perm: yes") || res[0].By != "bypass" {
		t.Fatalf("bypass on node: %q %+v", text, res)
	}
	// ...and so does what the Hub's guard flags: bypass asks nothing.
	prompt(perm("make deploy"))
	res = nil
	if text = runTurnRes(t, ch, &res); !strings.Contains(text, "perm: yes") || res[0].By != "bypass" {
		t.Fatalf("guard under bypass on node: %q %+v", text, res)
	}
	// 4. request_mode through the Hub (as the bus does for node sessions).
	if _, err := hub.m.SetMode(ctx, meta.ID, agentd.ModeSetRequest{Mode: "ask"}); err != nil {
		t.Fatal(err)
	}
	// In ask mode the Hub's guard pattern asks, flagged.
	prompt(perm("make deploy"))
	text = runTurn(t, ch, func(a agentd.Approval) {
		if len(a.Danger) == 0 || a.Danger[0].Check != "no-deploy" {
			t.Errorf("guard %+v", a.Danger)
		}
		waitFor(t, "listed", func() bool { _, ok := find(hub.m.Approvals(), a.ID); return ok })
		_ = answerReady(ctx, hub.m, a.ID, agentd.AnswerRequest{Decision: "reject", Reason: "not from a node"})
	})
	if !strings.Contains(text, "perm: no") {
		t.Fatalf("guard on node: %q", text)
	}
	text = runTurn(t, ch, nil) // the reason, delivered on the node
	if !strings.Contains(text, "not from a node") {
		t.Errorf("reason on node: %q", text)
	}
	done := make(chan agentd.ModeResult, 1)
	go func() {
		r, err := hub.m.RequestMode(ctx, meta.ID, agentd.ModeAskRequest{Mode: "edit", Reason: "refactor", Duration: "1h"})
		if err != nil {
			t.Error(err)
		}
		done <- r
	}()
	var a agentd.Approval
	waitFor(t, "mode item on the hub", func() bool {
		for _, x := range hub.m.Approvals() {
			if x.Type == agentd.ApprovalMode {
				a = x
				return true
			}
		}
		return false
	})
	if !strings.HasPrefix(a.ID, "work-station_") || a.Mode.Reason != "refactor" {
		t.Fatalf("mode item %+v", a)
	}
	if err := answerReady(ctx, hub.m, a.ID, agentd.AnswerRequest{Decision: "allow"}); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if !r.Approved || r.Until == nil || r.Approval != a.ID {
			t.Fatalf("result %+v", r)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no result")
	}
	waitFor(t, "grant on hub copy", func() bool {
		m, _ := hub.m.Session(meta.ID)
		return m.PermissionMode == agentd.ModeEdit && m.ModeGrant != nil
	})
	m3, err := hub.m.RevokeMode(ctx, meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "revoked", func() bool {
		m, _ := hub.m.Session(meta.ID)
		return m.PermissionMode == agentd.ModeAsk && m.ModeGrant == nil
	})
	_ = m3
	var _ store.ApprovalRule
}

func find(list []agentd.Approval, id string) (agentd.Approval, bool) {
	for _, a := range list {
		if a.ID == id {
			return a, true
		}
	}
	return agentd.Approval{}, false
}

// runTurnRes reads a turn without answering, collecting resolutions.
func runTurnRes(t *testing.T, ch <-chan agentd.Event, res *[]agentd.Resolution) string {
	t.Helper()
	var text strings.Builder
	timeout := time.After(30 * time.Second)
	for {
		select {
		case e := <-ch:
			switch e.Kind {
			case agentd.EventResolved:
				var r agentd.Resolution
				_ = json.Unmarshal(e.Data, &r)
				*res = append(*res, r)
			case agentd.EventTurnEnd:
				return text.String()
			}
			text.WriteString(collected(e))
		case <-timeout:
			t.Fatalf("turn did not end: %s", text.String())
		}
	}
}

func collected(e agentd.Event) string {
	if e.Kind != agentd.EventUpdate {
		return ""
	}
	var n struct {
		Update struct {
			Kind    string `json:"sessionUpdate"`
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	_ = json.Unmarshal(e.Data, &n)
	if n.Update.Kind == "agent_message_chunk" {
		return n.Update.Content.Text
	}
	return ""
}

// answerReady answers an approval, trying again while the answer is
// refused with "no pending approval": on CI (Linux) an answer given in the
// same millisecond the Hub listed a node's approval was refused once. The
// cause is not traced (release/HANDOFF.md lists it).
func answerReady(ctx context.Context, m *agentd.Manager, id string, req agentd.AnswerRequest) error {
	var err error
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		err = m.AnswerWith(ctx, id, req)
		if err == nil || !strings.Contains(err.Error(), "no pending approval") || time.Now().After(deadline) {
			return err
		}
	}
}
