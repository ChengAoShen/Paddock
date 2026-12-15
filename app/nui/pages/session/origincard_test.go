package session

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// Every prompt the person did not type is a folded card that names its
// source, in both languages (client.PromptSource).
func TestOriginCardsNameTheirSource(t *testing.T) {
	origins := []string{"advisor", "review", "team", "task", "approval", "allowance", "goal", "secretary", "other"}
	now := time.Now()
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = false
			d.Items = nil
			for i, o := range origins {
				d.Items = append(d.Items, client.Item{ID: "n" + o, Kind: "notice", Time: now.Add(time.Duration(i-20) * time.Minute),
					Note: &client.Note{Kind: "prompt_" + o, Title: client.PromptSource(o), Detail: "line of " + o + "\nmore"}})
			}
		}}
	}, "/session/a-docs", false)
	want := map[string][]string{
		"en": {"From Advisor", "From Review", "From Teammate", "From Background task", "From Approval", "From Quota", "From Goal", "From Secretary Bot", "From Paddock"},
		"zh": {"来自 顾问", "来自 审查", "来自 队友", "来自 后台任务", "来自 审批", "来自 额度", "来自 目标", "来自 秘书 Bot", "来自 Paddock"},
	}
	for _, lang := range []string{"en", "zh"} {
		nui.SetLang(lang)
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
		tt := ui.NewTester(a.View, 1440, 1400)
		frames(tt, 3)
		for _, s := range want[lang] {
			if !tt.HasText(s) {
				t.Errorf("%s: no %q in %q", lang, s, tt.Texts())
			}
		}
		if tt.HasText("more") {
			t.Errorf("%s: a card is open before it is clicked", lang)
		}
	}
	nui.SetLang("en")
}
