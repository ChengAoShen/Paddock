package client

import (
	"context"
	"encoding/json"
	"testing"
)

// The fold keeps the agent's config options and its own mode current:
// from ready, from the agent's updates and from Paddock's config event.
func TestFoldConfigOptions(t *testing.T) {
	c := newConversation()
	seq := int64(0)
	ev := func(kind, data string) {
		seq++
		c.apply(AgentdEvent{Seq: seq, Kind: kind, Data: json.RawMessage(data)}, func(string) string { return "" })
	}
	ev("ready", `{"models":[{"value":"opus","name":"Opus"}],
		"modes":{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"},{"id":"plan","name":"Plan","description":"Read only"}]},
		"configOptions":[
			{"id":"model","name":"Model","category":"model","type":"select","currentValue":"opus","options":[{"value":"opus","name":"Opus"}]},
			{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"high",
				"options":[{"value":"low","name":"Low"},{"value":"high","name":"High"},{"value":"xhigh","name":"Extra high"}]},
			{"id":"fast","name":"Fast mode","type":"boolean","currentValue":false},
			{"id":"agent","name":"Agent","type":"select","currentValue":"a",
				"options":[{"group":"g","name":"Mine","options":[{"value":"a","name":"A"},{"value":"b","name":"B"}]}]}]}`)
	if len(c.options) != 4 || len(c.modes) != 2 || c.agentMode != "default" {
		t.Fatalf("ready: %+v %+v %q", c.options, c.modes, c.agentMode)
	}
	eff, ok := EffortOption(c.options)
	if !ok || eff.ID != "effort" || eff.Value != "high" || eff.Label() != "High" || len(eff.Choices) != 3 {
		t.Fatalf("effort = %+v", eff)
	}
	other := OtherOptions(c.options)
	if len(other) != 2 || other[0].ID != "fast" || other[0].Type != "boolean" || other[0].On {
		t.Fatalf("other = %+v", other)
	}
	if g := other[1].Choices; len(g) != 2 || g[1].Value != "b" || g[1].Group != "Mine" {
		t.Fatalf("grouped choices = %+v", g)
	}

	// The agent changes one itself.
	ev("update", `{"sessionId":"x","update":{"sessionUpdate":"config_option_update","configOptions":[
		{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"xhigh","options":[{"value":"xhigh","name":"Extra high"}]},
		{"id":"fast","name":"Fast mode","type":"boolean","currentValue":true}]}}`)
	if eff, _ := EffortOption(c.options); eff.Value != "xhigh" || len(c.options) != 2 || !c.options[1].On {
		t.Fatalf("after the agent's update: %+v", c.options)
	}
	ev("update", `{"sessionId":"x","update":{"sessionUpdate":"current_mode_update","currentModeId":"plan"}}`)
	if c.agentMode != "plan" {
		t.Fatalf("agent mode = %q", c.agentMode)
	}
	// Paddock set one (POST /config).
	ev("config", `{"configOptions":[{"id":"fast","name":"Fast mode","type":"boolean","currentValue":false}],"effort":"low"}`)
	if len(c.options) != 1 || c.options[0].On {
		t.Fatalf("after the config event: %+v", c.options)
	}
	// A new agent process starts from what it reports.
	ev("ready", `{}`)
	if len(c.options) != 0 || c.agentMode != "" {
		t.Fatalf("after a restart: %+v %q", c.options, c.agentMode)
	}
}

// The mock reports config options and takes changes to them.
func TestMockConfigOptions(t *testing.T) {
	m := NewMock(false)
	ctx := context.Background()
	w, _ := m.Workspace(ctx)
	var id string
	for _, a := range w.Agents {
		if a.Program == "codex" {
			id = a.ID
			break
		}
	}
	d, err := m.Session(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := EffortOption(d.Options); !ok || len(OtherOptions(d.Options)) != 2 {
		t.Fatalf("mock options = %+v", d.Options)
	}
	if err := m.SetConfig(ctx, id, "collaboration_mode", "plan"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetConfig(ctx, id, "fast-mode", true); err != nil {
		t.Fatal(err)
	}
	if err := m.SetConfig(ctx, id, "reasoning_effort", "high"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetConfig(ctx, id, "reasoning_effort", "nope"); err == nil {
		t.Fatal("an unknown choice was taken")
	}
	if err := m.SetConfig(ctx, id, "model", "gpt-5.1"); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, id)
	got := map[string]ConfigOption{}
	for _, o := range d.Options {
		got[o.ID] = o
	}
	if got["collaboration_mode"].Value != "plan" || !got["fast-mode"].On || got["reasoning_effort"].Value != "high" || d.Agent.Effort != "high" || d.Agent.Model != "gpt-5.1" {
		t.Fatalf("after the changes: %+v %+v", d.Options, d.Agent)
	}
}
