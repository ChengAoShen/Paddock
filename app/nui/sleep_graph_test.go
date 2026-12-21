package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

func TestGraphHidesIdleMembers(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)

	// 2. Graph hides sleeping/stopped agents by default and reveals them via Layout -> Show asleep.
	t.Run("graph hides asleep by default", func(t *testing.T) {
		a, _ := newApp(t, "/board")
		tt := ui.NewTester(a.View, 1440, 900)
		settle(tt)
		if graph.CurrentPrefs(a).ShowAsleep {
			t.Fatal("ShowAsleep should default to false")
		}
		// Open Layout popover and verify Show asleep option is present with count.
		if err := tt.Click("Layout"); err != nil {
			t.Fatalf("open layout menu: %v", err)
		}
		settle(tt)
		if !tt.HasText("Show 1 idle members") && !tt.HasText("Show idle members") {
			t.Fatalf("expected Show asleep toggle in Layout menu, got %q", tt.Texts())
		}
		if err := tt.Click("Show 1 idle members"); err != nil {
			if err2 := tt.Click("Show idle members"); err2 != nil {
				t.Fatalf("click show asleep failed: %v / %v", err, err2)
			}
		}
		settle(tt)
		if !graph.CurrentPrefs(a).ShowAsleep {
			t.Fatal("expected ShowAsleep to become true after toggling")
		}
	})
}
