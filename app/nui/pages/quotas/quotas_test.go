package quotas

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// The sessions on an account are named by their agent and name; an id
// the workspace no longer has stays an id.
func TestSessionsTip(t *testing.T) {
	w := &client.Workspace{Agents: []client.Agent{{ID: "a1", ProgramName: "Claude Code", Name: "Lead"}}}
	if got, want := sessionsTip(w, []string{"a1", "gone"}), "Claude Code · Lead\ngone"; got != want {
		t.Fatalf("%q want %q", got, want)
	}
}

// The own sign-in's tooltip names the program and the machine the pool
// runs on.
func TestOwnTip(t *testing.T) {
	defer nui.SetLang("en")
	w := &client.Workspace{Hub: client.HubInfo{Name: "Mini"}}
	nui.SetLang("en")
	if got, want := ownTip(w, client.Account{Kind: "claude"}), "This is Claude Code's own sign-in on Mini. Using Claude Code outside Paddock uses up the same quota."; got != want {
		t.Fatalf("%q", got)
	}
	nui.SetLang("zh")
	if got, want := ownTip(w, client.Account{Kind: "codex"}), "这是 Mini 上 Codex 自己的登录。在 Paddock 之外使用 Codex，消耗的是同一份额度。"; got != want {
		t.Fatalf("%q", got)
	}
}

// The 1M chip's tooltip says which models the plan includes it for, and
// which only on usage credits, which the pool does not spend.
func TestLongTip(t *testing.T) {
	nui.SetLang("en")
	a := client.Account{Long: []string{"claude-opus-4-6"}, LongCredits: []string{"claude-sonnet-4-6"}}
	want := "Included for claude-opus-4-6\nUsage credits only for claude-sonnet-4-6, so the pool uses the standard window"
	if got := longTip(a); got != want {
		t.Fatalf("%q", got)
	}
	if longTip(client.Account{}) != "" {
		t.Fatal("a plan with no 1M variant")
	}
}
