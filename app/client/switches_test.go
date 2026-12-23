package client

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAccountSwitches(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	// newest first, as the gateway serves it
	routes := []gwRoute{
		{Time: at(9), Session: "s1", Provider: "codex", Account: "b@x", Status: 200, Reason: "failover: 1 earlier tries failed"},
		{Time: at(8), Session: "s2", Provider: "claude", Account: "c@x", Status: 200},
		{Time: at(5), Session: "s1", Provider: "codex", Account: "a@x", Status: 429},
		{Time: at(2), Session: "s1", Provider: "codex", Account: "a@x", Status: 200},
		{Time: at(1), Session: "s1", Provider: "codex", Account: "a@x", Status: 200},
	}
	items := []Item{{ID: "i1", Kind: "user", Time: at(0)}, {ID: "i2", Kind: "agent", Time: at(3)}, {ID: "i3", Kind: "agent", Time: at(10)}}
	acct, out := accountSwitches(routes, "s1", items)
	if acct != "codex · b@x" {
		t.Fatalf("account %q", acct)
	}
	if len(out) != 4 || out[2].Kind != "notice" || !strings.Contains(out[2].Text, "a@x → codex · b@x") || !strings.Contains(out[2].Text, "failover") {
		t.Fatalf("items %+v", out)
	}
	routes[0].Tier = "heavy"
	if acct, out2 := accountSwitches(routes, "s1", items); acct != "codex · b@x · Heavy tier" || len(out2) != len(out) {
		t.Fatalf("tiered account %q", acct)
	}
	if acct, out := accountSwitches(routes, "s9", items); acct != "" || len(out) != 3 {
		t.Fatalf("unknown session: %q %d", acct, len(out))
	}
	// A request passed through on the agent's own sign-in names that,
	// not "anthropic".
	own := []gwRoute{{Time: at(4), Session: "s3", Provider: "anthropic", Account: "your own sign-in", Own: true, Status: 200}}
	if acct, _ := accountSwitches(own, "s3", items); acct != ownSignIn {
		t.Fatalf("own sign-in: %q", acct)
	}
	if e := routeEntries(own); e[0].Account != ownSignIn {
		t.Fatalf("routing log: %+v", e[0])
	}
}

// The notice says why the gateway moved the session: the reason it logged
// (used up, an error, the account order); what an account did otherwise
// than asked is said once while it stays the same.
func TestSwitchReasonAndNotices(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	note := []string{"a@x: 1M context: claude-opus-4-6[1m] is on usage credits only on the pro plan; ran with the standard window"}
	routes := []gwRoute{
		{Time: at(4), Session: "s", Provider: "claude", Account: "c@x", Status: 200, Why: "error", SwitchedFrom: "b@x"},
		{Time: at(3), Session: "s", Provider: "claude", Account: "b@x", Status: 200, Why: "used_up", SwitchedFrom: "a@x", Reason: "failover: 1 earlier tries failed"},
		{Time: at(2), Session: "s", Provider: "claude", Account: "a@x", Status: 200, Why: "sticky", Notices: note},
		{Time: at(1), Session: "s", Provider: "claude", Account: "a@x", Status: 200, Why: "order", Notices: note},
	}
	_, out := accountSwitches(routes, "s", nil)
	var texts []string
	for _, it := range out {
		texts = append(texts, it.Text)
	}
	want := []string{note[0], "Switched account: claude · a@x → claude · b@x (used up)", "Switched account: claude · b@x → claude · c@x (it failed)"}
	if strings.Join(texts, "\n") != strings.Join(want, "\n") {
		t.Fatalf("notices:\n%s", strings.Join(texts, "\n"))
	}
}

// A session's use of the pool, from the gateway's per-session usage.
func TestPoolUses(t *testing.T) {
	var l []gwSessionUsage
	if err := json.Unmarshal([]byte(`[{"session":"s","accounts":[{"provider":"claude","account":"x","label":"a@x","requests":3,
		"input_tokens":30,"output_tokens":6,"windows":[{"name":"five_hour","kind":"5h","used_percent":40,"share_percent":10},
		{"name":"seven_day_opus","kind":"week","model":"opus","used_percent":20,"share_percent":2}]}]}]`), &l); err != nil {
		t.Fatal(err)
	}
	u := poolUses(l, "s")
	if len(u) != 1 || u[0].Account != "claude · a@x" || u[0].Requests != 3 || len(u[0].Windows) != 2 ||
		u[0].Windows[0].Share != 10 || u[0].Windows[1].Scope != "Opus" {
		t.Fatalf("%+v", u)
	}
	if poolUses(l, "other") != nil {
		t.Fatal("another session's use")
	}
}

// A request for another model than before is the person's change of
// model, not a change of account (the walk's in-place change from Claude
// to fakeq/fake-1 read "Switched account … (your account order)"); a
// change of account for the same model is still said.
func TestModelChangeIsNoAccountSwitch(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	routes := []gwRoute{
		{Time: at(3), Session: "s", Model: "fakeq/fake-1", Provider: "fakeq", Account: "k2", Status: 200},
		{Time: at(2), Session: "s", Model: "fakeq/fake-1", Provider: "fakeq", Account: "k1", Status: 200, Why: "used_up"},
		{Time: at(1), Session: "s", Model: "claude-opus-5-5", Provider: "claude", Account: "a@x", Status: 200, Why: "order"},
	}
	_, out := accountSwitches(routes, "s", nil)
	if len(out) != 1 || !strings.Contains(out[0].Text, "k1 → fakeq · k2") {
		t.Fatalf("notices %+v, want only the change within fakeq/fake-1", out)
	}
}

// A session whose main conversation and a sub-agent each stay on their
// own account (for their prompt caches) has no switches; a real one,
// which the gateway names, still shows.
func TestNoSwitchBetweenStreams(t *testing.T) {
	now := time.Now()
	var routes []gwRoute
	for i := 0; i < 6; i++ {
		a, as := "a@x", ""
		if i%2 == 1 {
			a, as = "b@x", "sub"
		}
		routes = append([]gwRoute{{Time: now.Add(time.Duration(i) * time.Second), Session: "s", AgentSession: as, Model: "opus", Provider: "claude", Account: a, Status: 200, Why: "sticky"}}, routes...)
	}
	if _, out := accountSwitches(routes, "s", nil); len(out) != 0 {
		t.Fatalf("switches between streams: %+v", out)
	}
	routes = append([]gwRoute{{Time: now.Add(10 * time.Second), Session: "s", Model: "opus", Provider: "claude", Account: "c@x", Status: 200, Why: "used_up", SwitchedFrom: "a@x"}}, routes...)
	if _, out := accountSwitches(routes, "s", nil); len(out) != 1 {
		t.Fatalf("the real switch: %+v", out)
	}
}
