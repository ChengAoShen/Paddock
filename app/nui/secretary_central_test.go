package nui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Secretary Bot as central control on the report page: its goals
// first, and a team it proposes as a card that says where, who (each
// program and model) and the task, with 确认 and 取消; and a line for
// what a standing grant let it do. The same on a phone.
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
			view := a.View
			if v.phone {
				view = a.PhoneView("/reports")
			}
			tt := ui.NewTesterWith(view, v.w, v.h, ui.TesterOptions{})
			dir := os.Getenv("NUI_SHOTS")
			if dir != "" {
				tt.SetScale(2)
			}
			for range 4 {
				tt.Frame()
			}
			for _, want := range []string{"目标", "网页版上线通行密钥登录", "有风险", "提议建团队", "主控: Claude Code · claude-sonnet-5-5", "按你的长期授权自己做了：review 后端"} {
				if !tt.HasText(want) {
					t.Errorf("no %q", want)
				}
			}
			if dir == "" {
				return
			}
			shot(t, tt, filepath.Join(dir, "central-goals-"+v.name+".png"))
			// Down to the team it proposes.
			for range 40 {
				r, ok := tt.Find("提议建团队")
				if ok && r.Y > 80 && r.Y < float32(v.h)/3 {
					break
				}
				tt.Scroll(float32(v.w)/2, float32(v.h)/2, 0, 250)
				tt.Frame()
				tt.Frame()
			}
			shot(t, tt, filepath.Join(dir, "central-team-proposal-"+v.name+".png"))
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
		tt.Scroll(900, 500, 0, 300)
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

func containsText(tt *ui.Tester, s string) bool {
	for _, x := range tt.Texts() {
		if strings.Contains(x, s) {
			return true
		}
	}
	return false
}
