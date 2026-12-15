package nui_test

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

// The projects' filter is in the Projects head's own row, before its ＋,
// in the sidebar and in the rail's panel: it had a row of its own.
// NAV_SHOTS=<dir> saves the pictures.
func TestProjectFilterInHeadRow(t *testing.T) {
	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/library/browser", Sync: true})
	defer a.Close()
	a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	check := func(where string) {
		t.Helper()
		var filter, plus ui.Rect
		for _, e := range tt.AccessAll() {
			switch e.Name {
			case nui.T("Filter the projects"):
				if e.Role != ui.RoleText && filter.W == 0 {
					filter = e.Bounds
				}
			case nui.T("Start agents in a project"):
				if plus.W == 0 {
					plus = e.Bounds
				}
			}
		}
		if filter.W == 0 || plus.W == 0 {
			t.Fatalf("%s: filter %v, ＋ %v: %q", where, filter, plus, tt.Texts())
		}
		mid := filter.Y + filter.H/2
		if mid < plus.Y || mid > plus.Y+plus.H || filter.X+filter.W > plus.X {
			t.Errorf("%s: the filter %v is not in the row of the ＋ %v, before it", where, filter, plus)
		}
	}
	check("sidebar")
	dir := os.Getenv("NAV_SHOTS")
	if dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "filter-sidebar-zh.png"), tt.Image())
	}
	a.ToggleNav() // the rail
	tt.Frame()
	if err := tt.Click(nui.T("Projects")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	check("the rail's panel")
	if dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "filter-rail-zh.png"), tt.Image())
	}
}

// The filter is a magnifying glass beside the ＋ until clicked; it opens
// into a box, and Escape folds it back.
func TestProjectFilterFolds(t *testing.T) {
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/library/browser", Sync: true})
	defer a.Close()
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	width := func() float32 {
		for _, e := range tt.AccessAll() {
			if e.Name == "Filter the projects" && e.Role != ui.RoleText {
				return e.Bounds.W
			}
		}
		return 0
	}
	if w := width(); w == 0 || w > 20 {
		t.Fatalf("folded: the filter is %v wide, want a 16 px glass", w)
	}
	if err := tt.Click("Filter the projects"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if w := width(); w <= 40 {
		t.Fatalf("clicked: the filter is %v wide, want an open box", w)
	}
	tt.Type("pad")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if w := width(); w == 0 || w > 20 {
		t.Fatalf("after Escape: the filter is %v wide, want the glass", w)
	}
}
