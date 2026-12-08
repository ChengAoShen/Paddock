package agents

import (
	"reflect"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

func ids(list [][2]string) []string {
	var out []string
	for _, x := range list {
		out = append(out, x[0])
	}
	return out
}

// The mode and effort lists are the agent's own once it has reported them,
// and the known ones before.
func TestModesAndEffortsFromReported(t *testing.T) {
	nui.SetLang("en")
	claude := client.Program{ID: "claude"}
	if got := ids(effortsOf(claude)); !reflect.DeepEqual(got, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Errorf("claude's efforts before a session = %q", got)
	}
	if got := ids(modesOf(claude, "")); !reflect.DeepEqual(got, []string{"default", "acceptEdits", "plan", "auto", "bypassPermissions"}) {
		t.Errorf("claude's modes before a session = %q", got)
	}
	if got := ids(modesOf(client.Program{ID: "codex"}, "native")); !reflect.DeepEqual(got, []string{"read-only", "auto", "full-access"}) {
		t.Errorf("the built-in Codex driver's modes = %q", got)
	}
	if got := ids(modesOf(client.Program{ID: "codex"}, "")); got[1] != "workspace-write" {
		t.Errorf("the Codex adapter's modes = %q", got)
	}
	reported := client.Program{ID: "x", Reported: &client.AgentReported{
		Modes: []client.ModeOption{{ID: "safe", Name: "Safe"}, {ID: "yolo"}},
		Options: []client.ConfigOption{{ID: "think", Category: "thought_level", Type: "select",
			Choices: []client.ConfigChoice{{Value: "default", Name: "Default"}, {Value: "a", Name: "A little"}, {Value: "b", Name: "A lot"}}}},
	}}
	if got := effortsOf(reported); len(got) != 2 || got[1] != [2]string{"b", "A lot"} {
		t.Errorf("reported efforts = %q", got)
	}
	if got := modesOf(reported, ""); len(got) != 2 || got[0] != [2]string{"safe", "Safe"} || got[1] != [2]string{"yolo", "yolo"} {
		t.Errorf("reported modes = %q", got)
	}
	if got := ids(effortsOf(client.Program{ID: "copilot", Tunable: client.AgentCaps{Efforts: []string{"low", "max"}}})); !reflect.DeepEqual(got, []string{"low", "max"}) {
		t.Errorf("a launch-time effort list = %q", got)
	}
	if len(effortsOf(client.Program{ID: "opencode"})) != 0 || len(modesOf(client.Program{ID: "opencode"}, "")) != 0 {
		t.Error("lists for an agent Paddock knows nothing of")
	}
}

// A draft becomes the defaults in the program's own unit, and reads back.
func TestDraftApply(t *testing.T) {
	nui.SetLang("en")
	claude := client.AgentCaps{Compact: "percent", CompactToggle: true, MaxTurns: true, Budget: true, Dirs: true, Instructions: true}
	cur := client.AgentDefault{Model: "opus", Mode: "plan"}
	d := newDraft(cur, claude)
	if got, err := d.apply(cur, claude, true, true); err != nil || !sameDefault(got, cur) {
		t.Fatalf("an untouched draft changes the defaults: %+v %v", got, err)
	}
	d.compact, d.custom, d.share = "off", true, 72
	d.turns, d.budget = " 40 ", "$2.5"
	d.dirs, d.dir = []string{"/data"}, "/more"
	d.instructions = "  Be brief.\n"
	d.env, d.args = "A=1\n\nB = two words ", "--x\n  --y=1  \n"
	got, err := d.apply(cur, claude, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "opus" || got.Mode != "plan" || got.Compact == nil || got.Compact.Auto == nil || *got.Compact.Auto || got.Compact.At != .72 ||
		got.MaxTurns != 40 || got.BudgetUSD != 2.5 || !reflect.DeepEqual(got.Dirs, []string{"/data", "/more"}) || got.Instructions != "Be brief." ||
		!reflect.DeepEqual(got.Env, map[string]string{"A": "1", "B": " two words"}) || !reflect.DeepEqual(got.Args, []string{"--x", "--y=1"}) {
		t.Fatalf("applied = %+v (compact %+v)", got, got.Compact)
	}
	// It reads back as it was written.
	back := newDraft(got, claude)
	if back.compact != "off" || !back.custom || back.share != 72 || back.turns != "40" || back.budget != "2.5" || !back.advanced || back.env != "A=1\nB= two words" {
		t.Fatalf("read back = %+v", back)
	}
	if again, err := back.apply(got, claude, true, true); err != nil || !sameDefault(again, got) {
		t.Fatalf("a round trip changes the defaults: %+v %v", again, err)
	}

	// Codex takes tokens; what it has no way to take is not written.
	codex := client.AgentCaps{Compact: "tokens", Dirs: true, WebSearch: true}
	d = newDraft(client.AgentDefault{}, codex)
	d.tokens, d.turns, d.budget, d.instructions, d.compact, d.custom = "150k", "9", "3", "ignored", "off", true
	got, err = d.apply(client.AgentDefault{}, codex, true, false)
	if err != nil || got.Compact == nil || got.Compact.Tokens != 150000 || got.Compact.At != 0 || got.Compact.Auto != nil || got.MaxTurns != 0 || got.BudgetUSD != 0 || got.Instructions != "" {
		t.Fatalf("codex = %+v (compact %+v) %v", got, got.Compact, err)
	}
	// Antigravity takes either.
	agy := client.AgentCaps{Compact: "tokens_or_percent"}
	d = newDraft(client.AgentDefault{}, agy)
	d.tokens = "80%"
	if got, err = d.apply(client.AgentDefault{}, agy, false, false); err != nil || got.Compact.At != .8 || got.Compact.Tokens != 0 {
		t.Fatalf("agy share = %+v %v", got.Compact, err)
	}
	if newDraft(got, agy).tokens != "80%" {
		t.Errorf("agy's share reads back as %q", newDraft(got, agy).tokens)
	}
	d.tokens = "700,000"
	if got, err = d.apply(client.AgentDefault{}, agy, false, false); err != nil || got.Compact.Tokens != 700000 {
		t.Fatalf("agy tokens = %+v %v", got.Compact, err)
	}
	// A program with no threshold of Paddock's keeps none.
	d = newDraft(client.AgentDefault{}, client.AgentCaps{})
	d.tokens, d.custom = "5000", true
	if got, err = d.apply(client.AgentDefault{}, client.AgentCaps{}, false, false); err != nil || got.Compact != nil {
		t.Fatalf("no caps = %+v %v", got.Compact, err)
	}

	// What cannot be read is said, not saved.
	for name, edit := range map[string]func(d *draft){
		"tokens": func(d *draft) { d.tokens = "lots" },
		"dir":    func(d *draft) { d.dir = "relative/path" },
		"env":    func(d *draft) { d.env = "NOEQUALS" },
	} {
		d := newDraft(client.AgentDefault{}, codex)
		edit(d)
		if _, err := d.apply(client.AgentDefault{}, codex, true, false); err == nil {
			t.Errorf("%s: a bad value was taken", name)
		}
	}
	d = newDraft(client.AgentDefault{}, claude)
	d.turns = "many"
	if _, err := d.apply(client.AgentDefault{}, claude, true, true); err == nil {
		t.Error("turns: a bad value was taken")
	}
}
