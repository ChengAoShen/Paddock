//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Secretary Bot as central control on the report page: its goals,
// each opening its card, and its own row, which opens the team it proposes
// (where, who with program and model, the task; 确认 and 取消) and what a
// standing grant let it do. The same on a phone.
func TestSecretaryCentralReportPage(t *testing.T) {
	client.SetLanguage("zh", false)
	t.Cleanup(func() { client.SetLanguage("en", true) })
	for _, v := range []struct {
		name  string
		w, h  int
		phone bool
	}{{"zh-1440", 1440, 900, false}, {"zh-phone", 393, 852, true}} {
		t.Run(v.name, func(t *testing.T) {
			a, b := newApp(t, "/reports")
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			mockOf(t, b).SetSecretary(true)
			dir := os.Getenv("NUI_SHOTS")
			page := func(path, name string, wants ...string) {
				a.Go(path)
				view := a.View
				if v.phone {
					view = a.PhoneView(path)
				}
				tt := ui.NewTesterWith(view, float32(v.w), float32(v.h), ui.TesterOptions{})
				if dir != "" {
					tt.SetScale(2)
				}
				for range 4 {
					tt.Frame()
				}
				for _, want := range wants {
					if !tt.HasText(want) {
						t.Errorf("%s: no %q in %q", path, want, tt.Texts())
					}
				}
				if dir != "" {
					shot(t, tt, name+"-"+v.name)
				}
			}
			page("/reports", "central-reports", "目标", "网页版上线通行密钥登录", "有风险", "秘书 Bot")
			goal := ""
			for _, g := range a.Workspace().Secretary.Goals {
				if g.Title == "网页版上线通行密钥登录" {
					goal = g.ID
				}
			}
			page("/reports/g-"+goal, "central-goal", "网页版上线通行密钥登录", "达成标准：go test ./auth/... 通过，Safari 里按钮能用")
			page("/reports/secretary", "central-secretary", "提议建团队", "负责人: Claude Code · claude-sonnet-5-5", "按你的长期授权自己做了：review 后端")
		})
	}
}

// Settings › Secretary Bot lists the standing grants: off is "Ask me",
// a granted kind shows its allowance (how much the day used is its tip).
func TestSecretaryGrantSettings(t *testing.T) {
	client.SetLanguage("zh", false)
	t.Cleanup(func() { client.SetLanguage("en", true) })
	a, b := newApp(t, "/settings?section=secretary")
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	mockOf(t, b).SetSecretary(true)
	tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
	if os.Getenv("NUI_SHOTS") != "" {
		tt.SetScale(2)
	}
	for range 4 {
		tt.Frame()
	}
	for range 10 {
		if r, ok := tt.Find("它可以自己做的事"); ok && r.Y < 300 {
			break
		}
		tt.Scroll(ui.Point{X: 900, Y: 500}, 0, 300)
		tt.Frame()
		tt.Frame()
	}
	for _, want := range []string{"它可以自己做的事", "启动 Agent", "先问我", "每天最多 5 次"} {
		if !tt.HasText(want) && !containsText(tt, want) {
			t.Errorf("no %q", want)
		}
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "central-grants-zh-1440.png"))
	}
}

// The grant choice has three: 先问我, 允许 (no cap), 每天最多 N 次. Choosing
// 允许 is saved with no cap and shown after, and the cap stays an option.
func TestSecretaryGrantAllow(t *testing.T) {
	client.SetLanguage("zh", false)
	t.Cleanup(func() { client.SetLanguage("en", true) })
	a, b := newApp(t, "/settings?section=secretary")
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	m := mockOf(t, b)
	m.SetSecretary(true)
	tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
	for range 4 {
		tt.Frame()
	}
	for range 10 {
		if r, ok := tt.Find("它可以自己做的事"); ok && r.Y < 300 {
			break
		}
		tt.Scroll(ui.Point{X: 900, Y: 500}, 0, 300)
		tt.Frame()
		tt.Frame()
	}
	// The review row has a cap (5): open it, the three kinds are there.
	if err := tt.Click("每天最多 5 次"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"先问我", "允许", "每天最多 1 次", "每天最多 20 次"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("允许"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := w.Secretary.Grants.Of("review"); got != client.GrantUnlimited {
		t.Fatalf("saved review grant %d, want no cap", got)
	}
	if tt.HasText("每天最多 5 次") || !tt.HasText("允许") {
		t.Errorf("the row does not show 允许 in %q", tt.Texts())
	}
}

func containsText(tt *ui.Tester, s string) bool {
	for _, x := range tt.Texts() {
		if strings.Contains(x, s) {
			return true
		}
	}
	return false
}
