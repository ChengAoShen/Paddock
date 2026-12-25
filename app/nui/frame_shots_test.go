package nui_test

import (
	"os"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Pictures of the frame, its menus and dialogs, on the sample workspace, to
// compare with another version's: NUI_SHOTS=dir go test ./nui -run
// TestFrameShots.
func TestFrameShots(t *testing.T) {
	if os.Getenv("NUI_SHOTS") == "" {
		t.Skip("NUI_SHOTS not set")
	}
	type scene struct {
		name, start string
		w, h        float32
		dark        bool
		do          func(a *nui.App, tt *ui.Tester)
	}
	must := func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	for _, x := range []scene{
		{"1200", "/settings", 1200, 800, false, nil},
		{"1000", "/settings", 1000, 700, false, nil},
		{"800", "/settings", 800, 700, false, nil},
		{"dark", "/home", 1440, 900, true, nil},
		{"session", "/session/a-retry-adv", 1440, 900, false, nil},
		{"session-dark", "/session/a-retry-adv", 1300, 900, true, nil},
		{"board", "/board", 1440, 900, false, nil},
		{"palette", "/settings", 1440, 900, false, func(a *nui.App, tt *ui.Tester) { a.OpenPalette() }},
		{"toast", "/settings", 1440, 900, false, func(a *nui.App, tt *ui.Tester) { a.ToastAction("Something was saved", "Open", func() {}) }},
		{"rename", "/settings", 1440, 900, false, func(a *nui.App, tt *ui.Tester) {
			a.OpenNodeDialog(nui.TreeNode{ID: "a-retry-adv", Name: "Advisor"}, "rename")
		}},
		{"move", "/settings", 1440, 900, true, func(a *nui.App, tt *ui.Tester) {
			a.OpenNodeDialog(nui.TreeNode{ID: "a-retry-adv", Name: "Advisor"}, "move")
		}},
		{"delete", "/settings", 1440, 900, false, func(a *nui.App, tt *ui.Tester) {
			a.OpenNodeDialog(nui.TreeNode{ID: "a-retry-adv", Name: "Advisor"}, "delete")
		}},
		{"export", "/settings", 1440, 900, false, func(a *nui.App, tt *ui.Tester) {
			a.OpenNodeDialog(nui.TreeNode{ID: "a-retry-adv", Name: "Advisor"}, "export")
		}},
		{"nodemenu", "/settings", 1440, 1200, false, func(a *nui.App, tt *ui.Tester) { must(tt.RightClick("Backend")) }},
		{"navmenu", "/settings", 1440, 900, false, func(a *nui.App, tt *ui.Tester) { must(tt.RightClick("Reports")) }},
		{"crumb", "/session/a-retry-adv", 1440, 900, false, func(a *nui.App, tt *ui.Tester) { must(tt.Click("Show who is around Research")) }},
		{"filter", "/settings", 1440, 900, false, func(a *nui.App, tt *ui.Tester) { a.FilterTree(); tt.Frame(); tt.Frame(); tt.Type("retr") }},
		{"rail", "/settings", 1440, 900, false, func(a *nui.App, tt *ui.Tester) { a.ToggleNav(); tt.Frame(); must(tt.Click("Projects")) }},
	} {
		t.Run(x.name, func(t *testing.T) {
			a, _ := newApp(t, x.start)
			if x.dark {
				a.SaveSettings(func(s *nui.Settings) { s.Theme = "dark" })
			}
			tt := ui.NewTester(a.View, x.w, x.h)
			for range 4 {
				tt.Frame()
			}
			if x.do != nil {
				x.do(a, tt)
				for range 4 {
					tt.Frame()
				}
			}
			shot(t, tt, ""+x.name)
		})
	}
	for _, path := range []string{"/home", "/board", "/session/a-retry-adv", "/settings"} {
		a, _ := newApp(t, "/home")
		tt := ui.NewTester(a.PhoneView(path), 390, 844)
		tt.SetInsets(47, 0, 83, 0)
		for range 4 {
			tt.Frame()
		}
		name := "phone" + strings.ReplaceAll(path, "/", "_")
		shot(t, tt, name)
		if path == "/home" {
			a.OpenNodeDialog(nui.TreeNode{ID: "a-retry-adv", Name: "Advisor"}, "delete")
			for range 4 {
				tt.Frame()
			}
			shot(t, tt, name+"-dialog")
		}
	}
}

// Pictures of the shared widgets, light and dark (NUI_SHOTS).
func TestWidgetShots(t *testing.T) {
	if os.Getenv("NUI_SHOTS") == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, dark := range []bool{false, true} {
		a, _ := newApp(t, "/home")
		name := "widgets"
		if dark {
			a.SaveSettings(func(s *nui.Settings) { s.Theme = "dark" })
			name += "-dark"
		}
		a.Router.Replace("/widgets")
		tt := ui.NewTester(a.View, 1440, 1100)
		for range 4 {
			tt.Frame()
		}
		shot(t, tt, name)
	}
}

func init() { nui.Register(nui.PageDef{Head: "widgets", View: widgetsPage}) }

var wv = struct {
	a, b, c, txt, area  string
	on, off, chk, unchk bool
	multi               []string
}{a: "x", b: "y", c: "opus", on: true, chk: true, txt: "typed", multi: []string{"x", "y"}}

func widgetsPage(p *nui.Page) {
	k := nui.Tok()
	opts := nui.Opts("x", "One", "y", "Two", "z", "Three")
	nui.PageHead("Widgets", "A line under", func() { nui.Btn("Action", "plus", nui.BtnPrimary, nui.BtnMd) })
	row := func(fn func()) { ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(6, 0)).Children(fn) }
	for _, sz := range []nui.BtnSize{nui.BtnMd, nui.BtnSm, nui.BtnXs} {
		row(func() {
			for _, kd := range []nui.BtnKind{nui.BtnDefault, nui.BtnPrimary, nui.BtnGhost, nui.BtnDanger} {
				nui.Btn("Save it", "check", kd, sz)
				nui.Btn("Plain", "", kd, sz).Disabled(true)
			}
			nui.IconBtn("gearshape", "Settings", 16)
		})
	}
	row(func() {
		nui.Seg(wv.a, opts, func(string) {})
		nui.Dropdown(wv.b, opts, nui.DropdownOpts{Label: "Show"}, func(string) {})
		nui.Dropdown(wv.b, opts, nui.DropdownOpts{Small: true, Icon: "folder"}, func(string) {})
		nui.Dropdown(wv.txt, opts, nui.DropdownOpts{Field: true, Width: 200, Placeholder: "Pick"}, func(string) {})
		nui.MultiDropdown(func() []string { return wv.multi }, opts, "Status", nui.DropdownOpts{}, nil)
		nui.Toggle(wv.on, func(bool) {})
		nui.Toggle(wv.off, func(bool) {})
		nui.CheckBox(wv.chk, "chk", func(bool) {})
		nui.CheckBox(wv.unchk, "unchk", func(bool) {})
	})
	row(func() {
		nui.TextBox(ui.NewSignal(wv.txt), "Name").Style(s.Width(200))
		nui.TextBox(ui.NewSignal(wv.area), "Empty").Style(s.Width(200))
		nui.SearchField(ui.NewSignal(wv.txt), "Search").Style(s.Width(220))
		nui.TextAreaBox(ui.NewSignal(wv.area), "Area").Style(s.Width(200))
		nui.ModelPicker(wv.area, []client.ModelInfo(nil), "", 220, func(string) {})
	})
	row(func() {
		nui.Badge(7, 18)
		nui.Badge(12, 16)
		nui.Badge(3, 15)
		nui.Count(5)
		nui.Chip("plan", "Max")
		nui.GoldChip("New")
		for _, tn := range []nui.Tone{nui.ToneGray, nui.ToneOK, nui.ToneWarn, nui.ToneError, nui.ToneAccent, nui.ToneGold} {
			nui.Pill("Pill", tn)
		}
		for _, st := range []client.Status{client.StatusWaiting, client.StatusError, client.StatusStopped, client.StatusIdle} {
			nui.Status(st, "")
		}
		nui.Mark("claude", "Claude", 22)
		nui.Logo("openai", "OpenAI", 18)
		nui.Logo("nope", "Nope", 18)
		nui.SecretaryAvatar(22)
		nui.SecretaryAvatar(28)
	})
	nui.CardList(func() {
		nui.SettingRow("A setting", "What it does", func() { nui.Toggle(wv.on, func(bool) {}) })
		nui.SettingRowTip("With a tip", "", "The tip", func() { nui.Toggle(wv.off, func(bool) {}) })
		nui.SettingRow("Plain", "", nil)
	})
	row(func() {
		nui.ErrorText("It broke")
		nui.CodeBox("paddock pair")
		nui.Notice("A notice").Style(s.Width(200))
		nui.FillBar(.4, k.Green, 6).Style(s.Width(120))
		nui.LoadBar(func() float64 { return 85 }).Style(s.Width(120))
	})
	nui.FieldRow("Label", func() { nui.Btn("Control", "", nui.BtnDefault, nui.BtnMd) })
	acc := client.Account{Windows: []client.QuotaWindow{{Kind: "5h", UsedPercent: 30}, {Kind: "weekly", UsedPercent: 100}, {Kind: "balance", Balance: 12.5}}}
	ui.Column().Style(s.Width(500)).Children(func() { nui.QuotaBars(acc, false) })
	nui.GroupHead("Group head")
	nui.SectLabel("Sect label")
	nui.Faint("Faint")
	nui.Muted("Muted")
	nui.Empty("Nothing here", func() { nui.Muted("Do something") })
}
