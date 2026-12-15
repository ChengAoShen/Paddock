package permmode

import "testing"

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"ask": Ask, "Default": Ask, "每步询问": Ask, "改动前询问": Ask, "read-only": Ask,
		"acceptEdits": Edit, "workspace-write": Edit, "自动允许编辑": Edit,
		"plan": Plan, "只读规划": Plan,
		"auto": Auto, "自动": Auto,
		"bypassPermissions": Bypass, "免审批": Bypass, "agent-full-access": Bypass, "full-auto": Bypass,
		"turbo": "", "": "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
	if !Within(Edit, Bypass) || Within(Bypass, Edit) || !Within(Ask, "") || Within(Auto, "") || Within("x", Bypass) {
		t.Error("Within")
	}
}
