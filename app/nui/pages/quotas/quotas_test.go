package quotas

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/quotaview"
)

// The sessions on an account are named by their agent and name; an id
// the workspace no longer has stays an id.
func TestSessionsTip(t *testing.T) {
	w := &client.Workspace{Agents: []client.Agent{{ID: "a1", ProgramName: "Claude Code", Name: "Lead"}}}
	if got, want := quotaview.SessionsTip(w, []string{"a1", "gone"}), "Claude Code · Lead\ngone"; got != want {
		t.Fatalf("%q want %q", got, want)
	}
}

// The 1M chip's tooltip says which models the plan includes it for, and
// which only on usage credits, which the pool does not spend.
func TestLongTip(t *testing.T) {
	nui.SetLang("en")
	a := client.Account{Long: []string{"claude-opus-4-6"}, LongCredits: []string{"claude-sonnet-4-6"}}
	want := "Included for claude-opus-4-6\nUsage credits only for claude-sonnet-4-6, so the pool uses the standard window"
	if got := quotaview.LongTip(a); got != want {
		t.Fatalf("%q", got)
	}
	if quotaview.LongTip(client.Account{}) != "" {
		t.Fatal("a plan with no 1M variant")
	}
}

// A resting card says why in the language of the page: the pool's failure
// kinds are mapped, an unknown reason is left as it came.
func TestRestReason(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	for in, want := range map[string]string{"weekly limit reached": "额度已用完", "quota": "额度已用完", "something new": "something new"} {
		if got := quotaview.RestReason(in); got != want {
			t.Fatalf("%q: %q want %q", in, got, want)
		}
	}
}
