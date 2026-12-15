package home

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// TestHomeShots renders the Overview with the Bot on at 1440, 1000 and a
// phone: NUI_SHOTS=<dir> go test ./nui/pages/home -run TestHomeShots.
func TestHomeShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	a, _, _ := botOnHome(t)
	for _, v := range []struct {
		name string
		w, h int
	}{{"1440", 1440, 900}, {"1000", 1000, 800}} {
		tt := ui.NewTester(a.View, v.w, v.h)
		for range 4 {
			tt.Frame()
		}
		nuitest.SavePNG(t, filepath.Join(dir, "home0021-"+v.name+".png"), tt.Image())
	}
	pt := ui.NewTesterWith(a.PhoneView("/home"), 393, 852, ui.TesterOptions{})
	pt.SetScale(2)
	for range 4 {
		pt.Frame()
	}
	nuitest.SavePNG(t, filepath.Join(dir, "home0021-phone.png"), pt.Image())
}

// TestHomeOffShots is the same with the Bot off.
func TestHomeOffShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	m := sample.New(false)
	m.SetSecretary(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	for _, v := range []struct {
		name string
		w, h int
	}{{"1440", 1440, 900}, {"1000", 1000, 800}} {
		tt := ui.NewTester(a.View, v.w, v.h)
		for range 4 {
			tt.Frame()
		}
		nuitest.SavePNG(t, filepath.Join(dir, "home-off-"+v.name+".png"), tt.Image())
	}
	pt := ui.NewTesterWith(a.PhoneView("/home"), 393, 852, ui.TesterOptions{})
	pt.SetScale(2)
	for range 4 {
		pt.Frame()
	}
	nuitest.SavePNG(t, filepath.Join(dir, "home-off-phone.png"), pt.Image())
}
