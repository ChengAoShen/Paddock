package nui

import "testing"

// Bypass is capitalised as the other modes are, and is 免审批 in Chinese,
// in its pills and its menu's choices.
func TestBypassWord(t *testing.T) {
	SetLang("zh")
	defer SetLang("en")
	if BypassWord != "Bypass" {
		t.Fatalf("%q", BypassWord)
	}
	if Bypass() != "免审批" {
		t.Fatalf("Bypass() = %q", Bypass())
	}
	for k, want := range map[string]string{"Bypass · 30 minutes": "免审批 · 30 分钟", "Bypass · 2 hours": "免审批 · 2 小时",
		"Bypass · until I revoke it": "免审批 · 直到我撤销", "Revoke bypass": "撤销免审批", "Bypass permissions": "免审批"} {
		if got := T(k); got != want {
			t.Errorf("%q: %q, want %q", k, got, want)
		}
	}
}
