package client

import "testing"

func TestEffortInForce(t *testing.T) {
	o := ConfigOption{ID: "effort", Category: "thought_level", Value: "default", Choices: []ConfigChoice{
		{Value: "default", Name: "Default"}, {Value: "low", Name: "Low"}, {Value: "high", Name: "High"}}}
	if l := EffortLevels(o); len(l) != 2 || l[0].Value != "low" {
		t.Fatalf("levels %+v", l)
	}
	if c, ok := EffortInForce(o, "", "high"); !ok || c.Name != "High" {
		t.Fatalf("from the defaults: %+v %v", c, ok)
	}
	if c, ok := EffortInForce(o, "low", "high"); !ok || c.Value != "low" {
		t.Fatalf("started with: %+v %v", c, ok)
	}
	if c, ok := EffortInForce(o, "default", ""); ok {
		t.Fatalf("nothing is known, got %+v", c)
	}
	o.Value = "high"
	if c, ok := EffortInForce(o, "low", ""); !ok || c.Value != "high" {
		t.Fatalf("reported wins: %+v", c)
	}
}
