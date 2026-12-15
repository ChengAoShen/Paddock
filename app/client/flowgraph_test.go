package client

import (
	"testing"
	"time"
)

func TestFoldFlowFoldsManyAskers(t *testing.T) {
	w := &Workspace{Flow: &Flow{Windows: map[string][]FlowEdge{}}}
	for i := range 12 {
		w.Flow.Windows["5m"] = append(w.Flow.Windows["5m"], FlowEdge{Session: string(rune('a' + i)), Model: "group/auto", Provider: "p", Upstream: "m", AccountID: "x", Requests: i + 1})
	}
	g := FoldFlow(w, "5m")
	if len(g.Cols[ColAsk]) != maxAskers {
		t.Fatalf("%d askers", len(g.Cols[ColAsk]))
	}
	rest := g.Cols[ColAsk][maxAskers-1]
	if rest.ID != "a:" || rest.Requests != 1+2+3+4+5 {
		t.Errorf("the rest %+v", rest)
	}
}

// Requests no account took (a model nothing in the pool serves, 404) end
// in a box that says so: it was a nameless box that looked served.
func TestFoldFlowUnservedHasAName(t *testing.T) {
	w := &Workspace{Flow: &Flow{Windows: map[string][]FlowEdge{"1h": {
		{Session: "s1", Model: "gpt-5.6-luna", Status: 404, Requests: 6, Errors: 6},
		{Session: "s1", Model: "fakeq/fake-1", Provider: "fakeq", Upstream: "fake-1", AccountID: "key1", Account: "…ify9", Requests: 8},
	}}}}
	g := FoldFlow(w, "1h")
	for _, n := range g.Cols[ColAccount] {
		if n.Label == "" {
			t.Errorf("an account box with no name: %+v", n)
		}
	}
	found := false
	for _, n := range g.Cols[ColAccount] {
		if n.Label == NoAccountLabel && n.Errors == 6 {
			found = true
		}
	}
	if !found {
		t.Errorf("no box for the unserved requests: %+v", g.Cols[ColAccount])
	}
}

// The Secretary Bot's requests are named for it in the flow: its
// conversation is in no list of agents, and they read "Another
// conversation".
func TestFlowNamesTheSecretary(t *testing.T) {
	w := &Workspace{
		Secretary: &Secretary{SecretarySettings: SecretarySettings{Agent: "claude"}, Session: "sec-1"},
		Programs:  []Program{{ID: "claude", Name: "Claude Code", Icon: "claude"}},
		Flow: &Flow{Windows: map[string][]FlowEdge{"1h": {
			{Session: "sec-1", Model: "claude-opus-5-5", Provider: "claude", Upstream: "claude-opus-5-5", AccountID: "a1", Requests: 3},
		}}},
	}
	g := FoldFlow(w, "1h")
	var asker *FlowNode
	if len(g.Cols[ColAsk]) == 1 {
		asker = &g.Cols[ColAsk][0]
	}
	if asker == nil || asker.Label != "Secretary Bot" || asker.Sub != "Claude Code" || asker.Session != "sec-1" {
		t.Fatalf("the asker is %+v", asker)
	}
}

func TestFoldFlowKeepsQuotaWithItsAccount(t *testing.T) {
	now := time.Now()
	w := &Workspace{
		Accounts: []Account{
			{ID: "claude/pool", Provider: "claude", Windows: []QuotaWindow{{Kind: "week", UsedPercent: 69}}},
			{ID: "claude/own", Provider: "claude", Own: true, Windows: []QuotaWindow{{Kind: "5h", UsedPercent: 92}}},
		},
		OwnLogins: []OwnLogin{{Provider: "claude", Account: "claude/own", Pooled: true}},
		Flow: &Flow{Windows: map[string][]FlowEdge{"1h": {
			{Provider: "claude", AccountID: "own", Requests: 1},
			{Provider: "claude", AccountID: "pool", Requests: 1},
		}}},
	}
	for _, period := range []string{"1h", "5m"} {
		g := FoldFlow(w, period)
		for _, account := range w.Accounts {
			n := g.Node("c:" + account.ID)
			if n == nil || n.Account == nil || n.Account.ID != account.ID {
				t.Fatalf("%s: missing account %s: %+v", period, account.ID, n)
			}
			got, ok := TightestQuota(n.Account, now)
			if !ok || got != account.Windows[0] {
				t.Errorf("%s: %s shows %+v, want %+v", period, account.ID, got, account.Windows[0])
			}
		}
	}
}
