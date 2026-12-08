package nui_test

import (
	"testing"

	"paddock/app/nui"
)

func TestAgentChoice(t *testing.T) {
	defer nui.SetLang("en")
	nui.SetLang("zh")
	for _, c := range []struct{ value, name, want string }{
		{"xhigh", "Xhigh", "超高"},
		{"high", "High", "高"},
		{"acceptEdits", "Accept Edits", "自动接受编辑"},
		{"bypassPermissions", "bypassPermissions", "绕过权限"},
		{"some-id", "Accept Edits", "自动接受编辑"},
		{"x-custom", "Custom mode", "Custom mode"},
		{"x-custom", "", "x-custom"},
	} {
		if got := nui.AgentChoice(c.value, c.name); got != c.want {
			t.Errorf("zh AgentChoice(%q, %q) = %q, want %q", c.value, c.name, got, c.want)
		}
	}
	nui.SetLang("en")
	if got := nui.AgentChoice("xhigh", "Xhigh"); got != "Xhigh" {
		t.Errorf("en AgentChoice = %q", got)
	}
}
