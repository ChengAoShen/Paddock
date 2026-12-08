package nodes

import "testing"

func TestLocalLabel(t *testing.T) {
	h := &Hub{opts: HubOptions{Home: t.TempDir()}}
	def := h.localLabel()
	if def == "" {
		t.Fatal("no default name")
	}
	if err := h.SetLabel("local", "  Studio Mac "); err != nil {
		t.Fatal(err)
	}
	if got := h.localLabel(); got != "Studio Mac" {
		t.Fatalf("label %q", got)
	}
	if err := h.SetLabel("local", ""); err != nil {
		t.Fatal(err)
	}
	if got := h.localLabel(); got != def {
		t.Fatalf("reset to %q, want %q", got, def)
	}
	if err := h.SetLabel("nope", "x"); err == nil {
		t.Fatal("unknown node must fail")
	}
}
