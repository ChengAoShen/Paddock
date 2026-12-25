package nui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A SegBar shows what its value says, sets what is clicked, shows a count
// while there is one, and its icons alone where there is no room for words.
func TestSegBar(t *testing.T) {
	v, n, words := ui.NewSignal("a"), ui.NewSignal(0), ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Row().Children(func() {
			SegBar(v.Get, []SegItem{{Value: "a", Label: "First", Icon: "board"}, {Value: "b", Label: "Second", Icon: "filter", Count: n.Get}},
				SegBarOpts{Label: "Views", Words: words.Get}, v.Set)
		})
	}, 400, 60)
	defer tt.Close()
	wide, _ := tt.Find("Views")
	if err := tt.Click("Second"); err != nil || v.Peek() != "b" {
		t.Fatalf("%v, chose %q", err, v.Peek())
	}
	n.Set(3)
	tt.Frame()
	if !tt.HasExactText("3") {
		t.Errorf("no count: %q", tt.Texts())
	}
	words.Set(false)
	tt.Frame()
	if short, _ := tt.Find("Views"); short.W >= wide.W {
		t.Errorf("icons alone %v wide, with words %v", short.W, wide.W)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("read once: %q", u)
	}
}
