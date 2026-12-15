package sample

import (
	"context"
	"testing"

	"paddock/app/client"
)

// The mock reports config options and takes changes to them.
func TestMockConfigOptions(t *testing.T) {
	m := New(false)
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
	if _, ok := client.EffortOption(d.Options); !ok || len(client.OtherOptions(d.Options)) != 2 {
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
	got := map[string]client.ConfigOption{}
	for _, o := range d.Options {
		got[o.ID] = o
	}
	if got["collaboration_mode"].Value != "plan" || !got["fast-mode"].On || got["reasoning_effort"].Value != "high" || d.Agent.Effort != "high" || d.Agent.Model != "gpt-5.1" {
		t.Fatalf("after the changes: %+v %+v", d.Options, d.Agent)
	}
}
