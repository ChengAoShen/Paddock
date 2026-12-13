package nui_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// TestFloatShots renders what floats over a page instead of unfolding in
// it (SPEC §0.3, §4), in Chinese at 1440: the quotas page before and after
// an account's card is clicked, the routing page, and the conversation's
// ⋯ menu. NUI_SHOTS=<dir> go test ./nui -run TestFloatShots.
func TestFloatShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	frames := func(tt *ui.Tester) {
		for range 4 {
			tt.Frame()
		}
	}
	open := func(t *testing.T, path string) *ui.Tester {
		a, _ := newApp(t, path)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTester(a.View, 1440, 900)
		tt.SetScale(2)
		frames(tt)
		return tt
	}
	t.Run("quotas", func(t *testing.T) {
		tt := open(t, "/quotas")
		shot(t, tt, filepath.Join(dir, "u1-quotas-zh-1440.png"))
		if err := tt.Click("Claude Max"); err != nil {
			t.Fatal(err)
		}
		frames(tt)
		shot(t, tt, filepath.Join(dir, "u1-quotas-detail-zh-1440.png"))
	})
	t.Run("routing", func(t *testing.T) {
		tt := open(t, "/routing")
		shot(t, tt, filepath.Join(dir, "u1-routing-zh-1440.png"))
	})
	t.Run("session-options", func(t *testing.T) {
		tt := open(t, "/session/a-backend")
		if err := tt.Click("Agent 选项"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		frames(tt)
		shot(t, tt, filepath.Join(dir, "u1-session-options-zh-1440.png"))
	})
}
