package agentcfg

import "testing"

func TestDefaultsRoundTripAndFill(t *testing.T) {
	e := sandbox(t)
	d, err := LoadDefaults(e)
	if err != nil || len(d) != 0 {
		t.Fatal(d, err)
	}
	d["claude"] = Default{Model: "opus", Mode: "default"}
	d["codex"] = Default{Model: "gpt-6.2-sol", Effort: "high"}
	d["empty"] = Default{}
	if err := d.Save(e); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDefaults(e)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["claude"].Model != "opus" || got["codex"].Effort != "high" {
		t.Fatalf("%+v", got)
	}
	// the caller's choice wins; gaps take the default
	m, mode, eff := got.Fill("codex", "", "read-only", "")
	if m != "gpt-6.2-sol" || mode != "read-only" || eff != "high" {
		t.Fatal(m, mode, eff)
	}
	if m, _, _ := got.Fill("claude", "haiku", "", ""); m != "haiku" {
		t.Fatal(m)
	}
	if m, mode, eff := got.Fill("agy", "", "", ""); m != "" || mode != "" || eff != "" {
		t.Fatal("an agent without defaults got some")
	}
}
