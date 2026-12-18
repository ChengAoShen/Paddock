package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

func TestGlobalSleepAllIdleAndGraphHidesAsleep(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)

	// 1. Settings › Agents shows "Sleep N idle" when idle background members
	// exist and clicking it sleeps them cleanly. (The Overview's Running is
	// a number tile in the default layout since 0.0.23: no button there.)
	t.Run("settings sleep all idle", func(t *testing.T) {
		a, _ := newApp(t, "/settings?section=agents")
		tt := ui.NewTester(a.View, 1440, 1400)
		settle(tt)
		before := nui.IdleSleepableCount(a.Workspace())
		if before == 0 {
			t.Fatal("expected at least 1 idle sleepable member in sample workspace")
		}
		if err := tt.Click(nui.T("Sleep {0} idle", before)); err != nil {
			t.Fatalf("missing sleep-all button: %v (texts: %q)", err, tt.Texts())
		}
		settle(tt)
		if after := nui.IdleSleepableCount(a.Workspace()); after != 0 {
			t.Fatalf("expected 0 idle sleepable members after SleepAllIdle, got %d", after)
		}
	})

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
		if !tt.HasText("Show 1 asleep") && !tt.HasText("Show asleep") {
			t.Fatalf("expected Show asleep toggle in Layout menu, got %q", tt.Texts())
		}
		if err := tt.Click("Show 1 asleep"); err != nil {
			if err2 := tt.Click("Show asleep"); err2 != nil {
				t.Fatalf("click show asleep failed: %v / %v", err, err2)
			}
		}
		settle(tt)
		if !graph.CurrentPrefs(a).ShowAsleep {
			t.Fatal("expected ShowAsleep to become true after toggling")
		}
	})
}
