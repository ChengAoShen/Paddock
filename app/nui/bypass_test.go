package nui

import "testing"

// Bypass is capitalised as the other modes are, and stays Bypass in
// Chinese, in its pills and its menu's choices.
func TestBypassWord(t *testing.T) {
	SetLang("zh")
	defer SetLang("en")
	if BypassWord != "Bypass" {
		t.Fatalf("%q", BypassWord)
	}
	for k, want := range map[string]string{"Bypass · 30 minutes": "Bypass · 30 分钟", "Bypass · 2 hours": "Bypass · 2 小时",
		"Bypass · until I revoke it": "Bypass · 直到我撤销"} {
		if got := T(k); got != want {
			t.Errorf("%q: %q, want %q", k, got, want)
		}
	}
}
