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

// The 1M chip's tooltip says which models the plan includes it for, and
// which only on usage credits, which the pool does not spend.
func TestLongTip(t *testing.T) {
	nui.SetLang("en")
	a := client.Account{Long: []string{"claude-opus-4-6"}, LongCredits: []string{"claude-sonnet-4-6"}}
	want := "Included for claude-opus-4-6\nOn usage credits only for claude-sonnet-4-6: the pool runs it with the standard window"
	if got := longTip(a); got != want {
		t.Fatalf("%q", got)
	}
	if longTip(client.Account{}) != "" {
		t.Fatal("a plan with no 1M variant")
	}
}
