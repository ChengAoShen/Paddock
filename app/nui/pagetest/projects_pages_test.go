//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
	"paddock/app/nui/nuitest"
)

// What projects_test.go leaves to the pages: the New menu does not offer a
// project taken off the list, or whose folder is gone, and a phone's board
// shows neither (add newTaskCards and phoneBoard to whereListed again).

func phoneBoard(t *testing.T, m *sample.Mock) *ui.Tester {
	t.Helper()
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.PhoneView("/board"), 402, 2400)
	for range 3 {
		tt.Frame()
	}
	return tt
}

// newTaskCards are the projects the "＋ New" menu's New conversation
// offers.
func newTaskCards(t *testing.T, m *sample.Mock) []string {
	t.Helper()
	a, _ := projectApps(t, m, "/settings", 1440)
	var out []string
	for _, p := range newmenu.Projects(a.Workspace()) {
		out = append(out, p.Name)
	}
	return out
}

// Pictures (zh): the project menu, the confirm and the gone mark at 1440,
// the gone mark on a phone:
// NUI_SHOTS=dir go test ./nui -run TestProjectShots.
func TestProjectShots(t *testing.T) {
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
	m := sample.New(false)
	m.SetProjectFolder("paddock", "gone")
	m.SetProjectFolder("web", "away")
	a, tt := projectApps(t, m, "/settings", 1440)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt.Frame()
	save := func(tt *ui.Tester, name string) {
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, name), tt.Image())
		tt.SetScale(1)
		tt.Frame()
	}
	if err := tt.RightClick("Platform"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	save(tt, "project-menu-zh-1440.png")
	if err := tt.Click("从列表移除…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	save(tt, "project-remove-confirm-zh-1440.png")
	pb := nui.NewSourceBackend(m, nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	pa := nui.New(pb, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(func() { pa.Close(); pb.Close() })
	pa.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	pt := ui.NewTester(pa.PhoneView("/board"), 402, 1400)
	for range 3 {
		pt.Frame()
	}
	save(pt, "project-gone-zh-phone.png")
}
