package client

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFoldFlowFromTraffic(t *testing.T) {
	now := time.Now()
	w := &seed(now).ws
	g := FoldFlow(w, "1h")
	if g.Configured || g.Requests == 0 {
		t.Fatalf("1h: configured %v, %d requests", g.Configured, g.Requests)
	}
	// Who asked: the conversation, named and with its program.
	be := g.Node("a:a-backend")
	if be == nil || be.Label != "Backend" || be.Sub != "Codex" || be.Session != "a-backend" {
		t.Fatalf("backend asker %+v", be)
	}
	// The automatic group first among the routes.
	if r := g.Cols[ColRoute][0]; !r.Automatic || !strings.HasPrefix(r.ID, "r:group/") {
		t.Errorf("first route %+v", r)
	}
	auto := g.Node("r:group/auto")
	if auto == nil || !auto.Automatic || auto.Group != "auto" {
		t.Fatalf("auto %+v", auto)
	}
	// Each node's requests are what its links carry in and out.
	for _, col := range []int{ColRoute, ColModel} {
		for _, n := range g.Cols[col] {
			in, out := 0, 0
			for _, l := range g.Links {
				if l.Refused {
					continue
				}
				if l.To == n.ID {
					in += l.Requests
				}
				if l.From == n.ID {
					out += l.Requests
				}
			}
			if in != n.Requests || out != n.Requests {
				t.Errorf("%s: %d requests, %d in, %d out", n.ID, n.Requests, in, out)
			}
		}
	}
	// group/auto's link to opus counts its heavy tier.
	var tiered, refused *FlowLink
	for i, l := range g.Links {
		if l.From == "r:group/auto" && l.To == "m:claude-opus-5-5" {
			tiered = &g.Links[i]
		}
		if l.Refused && l.To == "c:kimi/code" {
			refused = &g.Links[i]
		}
	}
	if tiered == nil || tiered.Tiers["heavy"] == 0 || tiered.Icon != "claude" {
		t.Errorf("auto → opus %+v", tiered)
	}
	if refused == nil || !slices.Equal(refused.Reasons, []string{"used up"}) {
		t.Errorf("kimi refusal %+v", refused)
	}
	// The used-up account is drawn, resting.
	kimi := g.Node("c:kimi/code")
	if kimi == nil || kimi.Account == nil || !Resting(kimi.Account, now) || kimi.Refused == 0 {
		t.Errorf("kimi %+v", kimi)
	}
	// Accounts not used in the window are there, after, faint.
	if last := g.Cols[ColAccount][len(g.Cols[ColAccount])-1]; !last.Faint {
		t.Errorf("last account %+v", last)
	}
	// The decisions through a node, newest first.
	ds := Decisions(w, "r:group/auto", 3)
	if len(ds) != 3 || ds[0].Decision == "" || !ds[0].Time.After(ds[2].Time) {
		t.Errorf("decisions %+v", ds)
	}
	if ds := Decisions(w, "c:claude/max", 2); len(ds) != 2 || ds[0].AccountID != "max" {
		t.Errorf("account decisions %+v", ds)
	}
}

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

func TestFoldFlowFromConfiguration(t *testing.T) {
	w := &seed(time.Now()).ws
	w.Flow = nil
	g := FoldFlow(w, "5m")
	if !g.Configured || g.Requests != 0 || len(g.Links) == 0 {
		t.Fatalf("configured %v, %d requests, %d links", g.Configured, g.Requests, len(g.Links))
	}
	for c := range g.Cols {
		if len(g.Cols[c]) == 0 {
			t.Errorf("column %d empty", c)
		}
		for _, n := range g.Cols[c] {
			if !n.Faint {
				t.Errorf("%s not faint", n.ID)
			}
		}
	}
	// Codex asks group/coding by default; group/auto shows with its picks.
	if g.Node("a:prog:opencode") == nil || g.Node("r:group/cheap") == nil || g.Node("r:group/auto") == nil || g.Node("m:claude-haiku-5-5") == nil {
		t.Errorf("nodes %v", g.Cols)
	}
	for _, l := range g.Links {
		if g.Node(l.From) == nil || g.Node(l.To) == nil {
			t.Errorf("dangling link %+v", l)
		}
	}
	// No accounts, no programs: nothing, and no panic.
	empty := FoldFlow(&Workspace{}, "5m")
	if !empty.Configured || len(empty.Links) != 0 {
		t.Errorf("empty %+v", empty)
	}
}

func TestStepFlowCountsTheMocksRequests(t *testing.T) {
	now := time.Now()
	f := mockFlow(now)
	before := FoldFlow(&Workspace{Flow: f}, "5m").Requests
	stepFlow(f, 5, now)
	if after := FoldFlow(&Workspace{Flow: f}, "5m").Requests; after != before+1 {
		t.Errorf("%d → %d", before, after)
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
