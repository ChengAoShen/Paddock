package nui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSidebarShots renders the sidebar of U2 in Chinese at 1440 and 1000:
// expanded at the top, scrolled down to the project tree, and with the
// Hub gone (Devices' red dot). The Secretary Bot is on, as it is by
// default. NUI_SHOTS=<dir> go test ./nui -run TestSidebarShots.
func TestSidebarShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, w := range []int{1440, 1000} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			src := newAwayHub()
			src.SetSecretary(true)
			a := awayApp(t, src, "/board", "zh")
			tt := ui.NewTester(a.View, w, 900)
			tt.SetScale(2)
			frames(tt, 4)
			if _, rail := tt.Find("工作"); !rail {
				a.ToggleNav() // narrow windows start on the rail: expand it
				frames(tt, 4)
			}
			shot(t, tt, filepath.Join(dir, fmt.Sprintf("u2-sidebar-zh-%d.png", w)))
			// Over the project tree, which scrolls under the fixed places.
			tt.Wheel(110, 720, 0, 800)
			frames(tt, 4)
			shot(t, tt, filepath.Join(dir, fmt.Sprintf("u2-sidebar-scrolled-zh-%d.png", w)))
			tt.Wheel(110, 720, 0, -2000)
			src.goDown(a)
			frames(tt, 4)
			shot(t, tt, filepath.Join(dir, fmt.Sprintf("u2-sidebar-hub-offline-zh-%d.png", w)))
		})
	}
}
