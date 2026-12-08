package nui_test

import (
	"strings"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// A session says plainly how it reaches its models, and a direct one
// that the pool does not count its usage.
func TestRouteLabel(t *testing.T) {
	nui.SetLang("en")
	for _, c := range []struct {
		a    client.Agent
		want string
	}{
		{client.Agent{Program: "claude", ProgramName: "Claude Code"}, "Quota pool"},
		{client.Agent{Program: "claude", ProgramName: "Claude Code", Direct: true}, "Direct (Claude sign-in)"},
		{client.Agent{Program: "codex", Only: "codex"}, "ChatGPT accounts only"},
		{client.Agent{Program: "qwen", ProgramName: "Qwen Code", Direct: true}, "Direct (Qwen Code sign-in)"},
	} {
		if got := nui.RouteLabel(c.a); got != c.want {
			t.Errorf("%+v: %q, want %q", c.a, got, c.want)
		}
	}
	if tip := nui.RouteTip(client.Agent{Program: "claude", Direct: true}); !strings.Contains(tip, "does not count its usage per session") {
		t.Errorf("direct tip %q", tip)
	}
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := nui.RouteLabel(client.Agent{Program: "claude", Direct: true}); got != "直连（Claude 登录）" {
		t.Errorf("zh: %q", got)
	}
}
