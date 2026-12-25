//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// Pictures of the clean dialog in Chinese, wide and narrow:
// NUI_SHOTS=dir go test ./nui -run TestCleanWorktreesShots.
func TestCleanWorktreesShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	defer func() {
		nui.SetLang("en")
		client.SetLanguage("en", true)
	}()
	for _, w := range []int{1440, 1000, 520} {
		_, a, tt := cleanApp(t, w)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt.Frame()
		if err := tt.Click("删除 审查 的副本"); err != nil {
			_ = tt.Click("删除 Security review 的副本")
		}
		tt.Frame()
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "clean-dialog-zh-"+strconv.Itoa(w)+".png"), tt.Image())
	}
}
