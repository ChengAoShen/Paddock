package providers

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"paddock/internal/claudebridge"
)

// Which Claude models reach 1M through [1m], on which plans, as Claude
// Code's model-config page tells it.
func TestClaudeLong(t *testing.T) {
	cases := []struct{ model, plan, want string }{
		{"claude-opus-4-6", "max", longIncluded},
		{"claude-opus-4-6[1m]", "team", longIncluded},
		{"claude-opus-4-6", "pro", longCredits},
		{"claude-sonnet-4-6", "max", longCredits},
		{"claude-opus-5-5", "pro", longNative},
		{"claude-opus-4-7", "pro", longNative},
		{"claude-sonnet-5", "pro", longNative},
		{"claude-haiku-5-5", "pro", longNative},
		{"claude-fable-5-2", "pro", longNative},
		{"opus", "pro", longNative},
		{"claude-haiku-4-5-20251001", "max", longNone},
		{"claude-sonnet-4-5", "max", longNone},
	}
	for _, c := range cases {
		if got := claudeLong(c.model, c.plan); got != c.want {
			t.Errorf("%s on %s: %s, want %s", c.model, c.plan, got, c.want)
		}
	}
}

// A 1M context or fast mode the plan does not offer is not asked of
// Claude Code, and the turn says what it ran without.
func TestClaudeIntentFallsBackVisibly(t *testing.T) {
	long, fast, notes := claudeIntent("claude-opus-4-6", "max", true, false)
	if !long || fast || len(notes) != 0 {
		t.Fatalf("opus 4.6 on max: %v %v %q", long, fast, notes)
	}
	long, _, notes = claudeIntent("claude-opus-4-6", "pro", true, false)
	if long || len(notes) != 1 || !strings.Contains(notes[0], "usage credits") {
		t.Fatalf("opus 4.6 on pro: %v %q", long, notes)
	}
	long, _, notes = claudeIntent("claude-opus-5-5", "pro", true, false)
	if long || len(notes) != 0 {
		t.Fatalf("a native 1M model needs no [1m] and no notice: %v %q", long, notes)
	}
	_, fast, notes = claudeIntent("claude-opus-5-5", "max", false, true)
	if !fast || len(notes) != 0 {
		t.Fatalf("fast on opus 5.5: %v %q", fast, notes)
	}
	_, fast, notes = claudeIntent("claude-sonnet-5-5", "max", false, true)
	if fast || len(notes) != 1 || !strings.Contains(notes[0], "standard speed") {
		t.Fatalf("fast on sonnet: %v %q", fast, notes)
	}
	_, fast, notes = claudeIntent("claude-opus-5-5", "free", false, true)
	if fast || len(notes) != 1 {
		t.Fatalf("fast on a free plan: %v %q", fast, notes)
	}
}

// Every level Claude Code documents for --effort passes; other agents'
// words are made Claude Code's.
func TestClaudeEffort(t *testing.T) {
	for in, want := range map[string]string{"low": "low", "medium": "medium", "high": "high", "xhigh": "xhigh", "max": "max",
		"XHigh": "xhigh", "minimal": "low", "none": "low", "ultra": "max", "bogus": "", "": ""} {
		if got := ClaudeEffort(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

// Fast serving and effort are said in the Codex backend's words, whatever
// format the agent spoke: fast is the priority tier, Claude's xhigh and
// max stay, Codex's ultra is max.
func TestCodexIntent(t *testing.T) {
	cases := []struct {
		r            Request
		tier, effort string
	}{
		{Request{Speed: SpeedFast}, "priority", ""},
		{Request{Effort: "xhigh"}, "", "xhigh"},
		{Request{Effort: "max"}, "", "max"},
		{Request{Effort: "ultra"}, "", "max"},
		{Request{Effort: "low", Speed: SpeedFast}, "priority", "low"},
	}
	for _, c := range cases {
		in, err := codexIntent([]byte(`{"model":"x","input":"hi","reasoning":{"effort":"high"}}`), c.r)
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := codexBody(in, "gpt-5.5", nil, true, "s")
		if err != nil {
			t.Fatal(err)
		}
		var b struct {
			Tier      string `json:"service_tier"`
			Reasoning struct {
				Effort string `json:"effort"`
			} `json:"reasoning"`
		}
		_ = json.Unmarshal(out, &b)
		want := c.effort
		if want == "" {
			want = "high"
		}
		if b.Tier != c.tier || b.Reasoning.Effort != want {
			t.Errorf("%+v: tier %q effort %q", c.r, b.Tier, b.Reasoning.Effort)
		}
	}
}

// A Claude window of one model family counts for that family alone.
func TestClaudeWindowModel(t *testing.T) {
	a := &Account{}
	SetClaudeWindows(a, []claudebridge.Limit{{Kind: "seven_day_opus", Used: 100, Status: "rejected"}, {Kind: "five_hour", Used: 10}, {Kind: "seven_day_oauth_apps", Used: 5}})
	w := a.State.Snapshot().Windows
	if w["seven_day_opus"].Model != "opus" || w["five_hour"].Model != "" || w["seven_day_oauth_apps"].Model != "" {
		t.Fatalf("%+v", w)
	}
	if spent, _ := a.State.Spent("claude-opus-4-8"); !spent {
		t.Fatal("opus not held back")
	}
	if spent, _ := a.State.Spent("claude-sonnet-5-5"); spent {
		t.Fatal("sonnet held back by opus's window")
	}
}

// An account's caps name the models whose 1M and fast mode its plan has.
func TestClaudeCaps(t *testing.T) {
	c := claudeCaps([]string{"claude-opus-5-5", "claude-opus-4-6", "claude-sonnet-4-6", "claude-haiku-5-5"}, "max")
	if !slices.Equal(c.Long, []string{"claude-opus-4-6"}) || !slices.Equal(c.LongCredits, []string{"claude-sonnet-4-6"}) ||
		!slices.Equal(c.Fast, []string{"claude-opus-5-5"}) || c.FastNote != "usage credits" {
		t.Fatalf("%+v", c)
	}
	if c := claudeCaps([]string{"claude-opus-5-5"}, "team"); !strings.Contains(c.FastNote, "owner") {
		t.Fatalf("team: %+v", c)
	}
}

func TestNotes(t *testing.T) {
	n := &Notes{}
	ctx := WithNotes(context.Background(), n)
	Note(ctx, "a")
	Note(ctx, "a")
	Note(context.Background(), "dropped")
	if got := n.List(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("%q", got)
	}
}
