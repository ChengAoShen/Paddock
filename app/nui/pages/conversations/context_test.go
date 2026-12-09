package conversations_test

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/conversations"
)

func shotTo(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// A right-click on a conversation's row opens the menu its "⋯" opens: one
// builder (App.NodeMenu) serves both, in the list and in the sidebar.
func TestRowRightClickMenu(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		client.Language, client.EnglishRoles = lang, true
		b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/sessions", Sync: true})
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
		tt := ui.NewTester(a.View, 1440, 900)
		for range 3 {
			tt.Frame()
		}
		// The list's row is a button named after its texts (the sidebar's
		// is at the left edge); right-click it.
		title := "Claude Code Test runner"
		name := "Test runner"
		if lang == "zh" {
			title, name = "Claude Code 跑测试", "跑测试"
		}
		var at *ui.AccessInfo
		for _, x := range tt.AccessAll() {
			if x.Bounds.X > 200 && strings.HasPrefix(x.Name, title) {
				x := x
				at = &x
				break
			}
		}
		if at == nil {
			t.Fatalf("%s: no row for %q: %q", lang, title, tt.Texts())
		}
		tt.RightClickAt(at.Bounds.X+at.Bounds.W/3, at.Bounds.Y+at.Bounds.H/2)
		tt.Frame()
		menu := tt.Menu()
		if len(menu) == 0 {
			t.Fatalf("%s: right-click opened no menu", lang)
		}
		for _, want := range []string{nui.T("Rename…"), nui.T("Export…")} {
			if !slices.Contains(menu, want) {
				t.Errorf("%s: no %q in %q", lang, want, menu)
			}
		}
		tt.SetScale(2)
		tt.Frame()
		shotTo(t, tt, "conversations-menu-"+lang+".png")
		tt.CloseMenu()
		tt.Frame()
		for _, x := range tt.AccessAll() {
			if x.Bounds.X < 200 && strings.Contains(x.Name, name) {
				tt.RightClickAt(x.Bounds.X+x.Bounds.W/3, x.Bounds.Y+x.Bounds.H/2)
				break
			}
		}
		tt.Frame()
		if m := tt.Menu(); !slices.Contains(m, nui.T("Rename…")) {
			t.Errorf("%s: the sidebar menu is %q", lang, m)
		}
		shotTo(t, tt, "sidebar-menu-"+lang+".png")
		// An inbox row (above the list) has the menu too.
		tt.CloseMenu()
		tt.Frame()
		for _, x := range tt.AccessAll() {
			if strings.HasPrefix(x.Name, nui.T("Open")+" ") && x.Bounds.Y < 400 {
				tt.RightClickAt(x.Bounds.X+x.Bounds.W/3, x.Bounds.Y+x.Bounds.H/2)
				break
			}
		}
		tt.Frame()
		if m := tt.Menu(); !slices.Contains(m, nui.T("Rename…")) {
			t.Errorf("%s: the inbox row's menu is %q", lang, m)
		}
		shotTo(t, tt, "inbox-menu-"+lang+".png")
		a.Close()
		b.Close()
	}
}
