//go:build !js

package pagetest

import (
	"strings"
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
		// The line at the graph's foot says how many and shows them;
		// shown, it hides them again. Every team's lead stays either way.
		hiddenLine := false
		for _, x := range tt.Texts() {
			if strings.HasSuffix(x, " idle members hidden") {
				hiddenLine = true
			}
		}
		if !hiddenLine {
			t.Fatalf("no idle members line: %q", tt.Texts())
		}
		if err := tt.Click("Show"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if !graph.CurrentPrefs(a).ShowAsleep || !tt.HasText("Idle members shown") {
			t.Fatal("Show did not show the idle members")
		}
		if err := tt.Click("Hide"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if graph.CurrentPrefs(a).ShowAsleep {
			t.Fatal("Hide did not hide them")
		}
	})
}
