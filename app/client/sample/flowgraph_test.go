package sample

import (
	"slices"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
)

func TestFoldFlowFromTraffic(t *testing.T) {
	now := time.Now()
	w := &seed(now).ws
	g := client.FoldFlow(w, "1h")
	if g.Configured || g.Requests == 0 {
		t.Fatalf("1h: configured %v, %d requests", g.Configured, g.Requests)
	}
	// Who asked: the conversation, named and with its program.
	be := g.Node("a:a-backend")
	if be == nil || be.Label != "Backend" || be.Sub != "Codex" || be.Session != "a-backend" {
		t.Fatalf("backend asker %+v", be)
	}
	// The automatic group first among the routes.
	if r := g.Cols[client.ColRoute][0]; !r.Automatic || !strings.HasPrefix(r.ID, "r:group/") {
		t.Errorf("first route %+v", r)
	}
	auto := g.Node("r:group/auto")
	if auto == nil || !auto.Automatic || auto.Group != "auto" {
		t.Fatalf("auto %+v", auto)
	}
	// Each node's requests are what its links carry in and out.
	for _, col := range []int{client.ColRoute, client.ColModel} {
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
	var tiered, refused *client.FlowLink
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
	if kimi == nil || kimi.Account == nil || !client.Resting(kimi.Account, now) || kimi.Refused == 0 {
		t.Errorf("kimi %+v", kimi)
	}
	// Accounts not used in the window are there, after, faint.
	if last := g.Cols[client.ColAccount][len(g.Cols[client.ColAccount])-1]; !last.Faint {
		t.Errorf("last account %+v", last)
	}
	// The decisions through a node, newest first.
	ds := client.Decisions(w, "r:group/auto", 3)
	if len(ds) != 3 || ds[0].Decision == "" || !ds[0].Time.After(ds[2].Time) {
		t.Errorf("decisions %+v", ds)
	}
	if ds := client.Decisions(w, "c:claude/max", 2); len(ds) != 2 || ds[0].AccountID != "max" {
		t.Errorf("account decisions %+v", ds)
	}
}

func TestFoldFlowFromConfiguration(t *testing.T) {
	w := &seed(time.Now()).ws
	w.Flow = nil
	g := client.FoldFlow(w, "5m")
	if !g.Configured || g.Requests != 0 || len(g.Links) == 0 {
		t.Fatalf("configured %v, %d requests, %d links", g.Configured, g.Requests, len(g.Links))
	}
	// A direct conversation is drawn as it is (it runs): its asker and
	// its account are not faint; the rest is the setup's.
	direct := map[string]bool{}
	for _, l := range g.Links {
		if l.Direct {
			direct[l.From], direct[l.To] = true, true
		}
	}
	if !direct["a:a-backend"] || !direct["c:codex/pro"] {
		t.Errorf("the direct conversation is not drawn: %v", g.Links)
	}
	for c := range g.Cols {
		if len(g.Cols[c]) == 0 {
			t.Errorf("column %d empty", c)
		}
		for _, n := range g.Cols[c] {
			if !n.Faint && !direct[n.ID] {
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
	empty := client.FoldFlow(&client.Workspace{}, "5m")
	if !empty.Configured || len(empty.Links) != 0 {
		t.Errorf("empty %+v", empty)
	}
}

func TestStepFlowCountsTheMocksRequests(t *testing.T) {
	now := time.Now()
	f := mockFlow(now)
	before := client.FoldFlow(&client.Workspace{Flow: f}, "5m").Requests
	stepFlow(f, 5, now)
	if after := client.FoldFlow(&client.Workspace{Flow: f}, "5m").Requests; after != before+1 {
		t.Errorf("%d → %d", before, after)
	}
}
