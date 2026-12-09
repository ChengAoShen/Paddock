package nui_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/all"
)

// Pictures of the Agent programs and Library pages on the sample, in
// Chinese, wide and narrow: NUI_SHOTS=dir go test ./nui -run TestAgentsLibraryShots.
func TestAgentsLibraryShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	defer func() {
		nui.SetLang("en")
		client.Language, client.EnglishRoles = "en", true
	}()
	for _, page := range []string{"agents", "library"} {
		for _, w := range []int{1440, 1000} {
			client.Language, client.EnglishRoles = "zh", false
			nui.SetLang("zh")
			b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: "/" + page, Sync: true})
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			tt := ui.NewTester(a.View, w, 1000)
			for range 4 {
				tt.Frame()
			}
			tt.SetScale(2)
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, page+"-zh-"+strconv.Itoa(w)+".png"), tt.Image())
			a.Close()
			b.Close()
		}
	}
}
