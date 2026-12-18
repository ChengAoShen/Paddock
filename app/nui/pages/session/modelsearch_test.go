package session

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The model menu's search finds a model by the words the menu shows it
// with: "Sonnet 5.5" finds claude-sonnet-5-5, "GPT 6.2" gpt-6.2-sol
// (TODO-整修 (git history): the search found only one program's Sonnet).
func TestModelSearchByWords(t *testing.T) {
	for _, c := range []struct{ q, want string }{{"Sonnet 5.5", "claude-sonnet-5-5"}, {"GPT 6.2", "gpt-6.2-sol"}} {
		a, _ := newApp(t, "/session/a-backend", false)
		tt := ui.NewTester(a.View, 1440, 900)
		frames(tt, 3)
		if err := tt.Click("Codex · gpt-6.2-sol"); err != nil {
			t.Fatalf("no model pill: %v in %q", err, tt.Texts())
		}
		frames(tt, 2)
		tt.Type(c.q)
		frames(tt, 2)
		n := 0
		for _, x := range tt.Texts() {
			if x == c.want {
				n++
			}
		}
		if n == 0 || tt.HasText("No matches") {
			t.Errorf("%q: no %s in %q", c.q, c.want, tt.Texts())
		}
	}
}
