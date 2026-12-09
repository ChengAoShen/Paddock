package nui_test

import (
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/all"
)

// Pictures of the seat picker in a conversation's composer, in Chinese,
// wide and narrow, with its model menu open:
// NUI_SHOTS=dir go test ./nui -run TestSeatComposerShots.
func TestSeatComposerShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, w := range []int{1440, 520} {
		client.Language, client.EnglishRoles = "zh", false
		nui.SetLang("zh")
		b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/session/a-lead", Sync: true})
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTester(a.View, w, 900)
		for range 4 {
			tt.Frame()
		}
		save := func(name string) {
			tt.SetScale(2)
			tt.Frame()
			f, err := os.Create(filepath.Join(dir, name+"-"+strconv.Itoa(w)+".png"))
			if err == nil {
				png.Encode(f, tt.Image())
				f.Close()
			}
			tt.SetScale(1)
			tt.Frame()
		}
		save("composer-seat-zh")
		// The model pill: left of the mode pill (the header says the same
		// words as its label).
		if r, ok := tt.Find("改动前询问"); ok && w > 600 {
			tt.ClickAt(r.X-110, r.Y+r.H/2)
			tt.Frame()
			tt.Frame()
			save("composer-seat-menu-zh")
		}
		a.Close()
		b.Close()
	}
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
}
