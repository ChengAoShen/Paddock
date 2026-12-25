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

// Pictures of both sheets in Chinese:
// NUI_SHOTS=dir go test ./nui -run TestProjectSheetShots.
func TestProjectSheetShots(t *testing.T) {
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
	for _, w := range []int{1440, 1000, 393} {
		_, a, tt := wtApp(t, w)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt.Frame()
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "project-worktrees-zh-"+strconv.Itoa(w)+".png"), tt.Image())
		tt.SetScale(1)
		a.OpenVersions("t-dark", "深色模式")
		tt.Frame()
		tt.Frame()
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "versions-zh-"+strconv.Itoa(w)+".png"), tt.Image())
	}
}
