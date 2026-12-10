package session

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/app/nui/pages/addagent"
)

// Pictures of the phone's conversation in Chinese (PHONE_SHOTS=dir), at
// 390×844 and 320×568 with an iPhone's insets: the head, the side
// question, the slash menu and the sheets with an input at their foot.
func TestPhoneShots(t *testing.T) {
	dir := os.Getenv("PHONE_SHOTS")
	if dir == "" {
		t.Skip("PHONE_SHOTS not set")
	}
	type step func(t *testing.T, tt *ui.Tester)
	click := func(s string) step {
		return func(t *testing.T, tt *ui.Tester) {
			if err := tt.Click(s); err != nil {
				t.Fatalf("%v in %q", err, tt.Texts())
			}
		}
	}
	menu := func(item string) step {
		return func(t *testing.T, tt *ui.Tester) {
			if addagent.Shown() { // still open from the last size
				return
			}
			if err := tt.Click("更多"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.ChooseMenuItem(item); err != nil {
				t.Fatalf("%v; menu %q", err, tt.Menu())
			}
		}
	}
	cases := []struct {
		name, path string
		bar        bool
		do         []step
	}{
		{"conv", "/session/a-lead", false, nil},
		{"conv-sysbar", "/session/a-lead", true, nil},
		{"conv-longname", "/session/a-backend", false, nil},
		{"side", "/session/a-lead", false, []step{func(t *testing.T, tt *ui.Tester) {
			if tt.HasText("旁支提问") {
				click("旁支提问")(t, tt)
			} else { // under 360 wide it is in the ⋯
				menu("旁支提问")(t, tt)
			}
		}}},
		{"slash", "/session/a-lead", false, []step{func(t *testing.T, tt *ui.Tester) {
			if err := tt.Click("发消息"); err != nil {
				t.Fatal(err)
			}
			tt.Type("/")
		}}},
		{"mention", "/session/a-lead", false, []step{func(t *testing.T, tt *ui.Tester) {
			if err := tt.Click("发消息"); err != nil {
				t.Fatal(err)
			}
			tt.Type("@")
		}}},
		{"secretary", "/session/" + client.MockSecretaryID, false, nil},
		{"review", "/session/a-lead", false, []step{menu("审查…")}},
		{"fork", "/session/a-lead", false, []step{menu("分叉…")}},
		{"goal", "/session/a-backend", false, []step{menu("设定目标…")}},
		{"addagent", "/session/a-lead", false, []step{menu("添加 Agent…")}}, // last: its sheet is the package's
	}
	for _, tc := range cases {
		for _, sz := range [][2]int{{390, 844}, {320, 568}} {
			a, m := newApp(t, tc.path, true)
			if tc.name == "conv-longname" {
				a, m = newAppOn(t, func(m *client.Mock) client.Source {
					return with{m, func(d *client.SessionDetail) { d.Agent.Name = "负责登录与通行密钥的后端工程师" }}
				}, tc.path, true)
			}
			if tc.path == "/session/"+client.MockSecretaryID {
				m.SetSecretary(true)
			}
			nui.SetLang("zh")
			client.SetLanguage("zh", true)
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			view := a.PhoneView(tc.path)
			if tc.bar {
				view = a.PhoneViewBar(tc.path, func([]nui.BarAction) {})
			}
			tt := ui.NewTester(view, sz[0], sz[1])
			tt.SetInsets(47, 0, 34, 0)
			tt.SetScale(2)
			frames(tt, 3)
			for _, s := range tc.do {
				s(t, tt)
				frames(tt, 3)
			}
			nuitest.SavePNG(t, filepath.Join(dir, tc.name+"-"+strconv.Itoa(sz[0])+".png"), tt.Image())
		}
	}
	nui.SetLang("en")
	client.SetLanguage("en", true)
}
