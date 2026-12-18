package team

import "testing"

func TestDefaultLeadName(t *testing.T) {
	if got := defaultLeadName("zh"); got != "负责人" {
		t.Errorf("zh = %q", got)
	}
	if got := defaultLeadName("en"); got != "lead" {
		t.Errorf("en = %q", got)
	}
	if got := defaultLeadName(""); got != "lead" {
		t.Errorf("unset = %q", got)
	}
	for _, n := range []string{"lead", "Lead", "负责人", "主控"} {
		if !systemLeadName(n) {
			t.Errorf("%q not a system lead name", n)
		}
	}
	if systemLeadName("后端") {
		t.Error("后端 taken for a system lead name")
	}
}
