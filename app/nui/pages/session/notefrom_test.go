package session

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A review sent back names its reviewer, and a rule's message the rule:
// neither is "the advisor" nor the secretary's "what newly needs you".
func TestNoteNamesWhoSentIt(t *testing.T) {
	now := time.Now()
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = false
			d.Items = []client.Item{
				{ID: "u1", Kind: "user", Time: now.Add(-3 * time.Minute), Text: "[Paddock review] Findings of lead's review of uncommitted changes:\n\nThe test is missing.\n\nAddress what needs changing; say briefly what you changed and what you leave, and why."},
				{ID: "u2", Kind: "user", Time: now.Add(-2 * time.Minute), Text: "[Paddock brief] From the rule \"w8 接力\" (wr_1 · agent 1)\n\nThe helper finished: carry on."},
				{ID: "u3", Kind: "user", Time: now.Add(-1 * time.Minute), Text: "[Paddock brief] New since the last brief:\n- an approval"},
			}
		}}
	}, "/session/a-docs", false)
	for _, lang := range []string{"en", "zh"} {
		nui.SetLang(lang)
		client.SetLanguage(lang, true)
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
		tt := ui.NewTester(a.View, 1440, 900)
		frames(tt, 3)
		want := []string{"Review by Lead", "Rule · w8 接力", "Paddock: what newly needs you"}
		if lang == "zh" {
			want = []string{"负责人 的审查", "规则 · w8 接力", "Paddock：新的待你处理事项"}
		}
		for _, s := range want {
			if !tt.HasText(s) {
				t.Errorf("%s: no %q in %q", lang, s, tt.Texts())
			}
		}
		for _, s := range tt.Texts() {
			if strings.Contains(s, "advisor") || strings.Contains(s, "顾问") {
				t.Errorf("%s: labelled the advisor's: %q", lang, s)
			}
		}
		if dir := os.Getenv("NUI_SHOTS"); dir != "" {
			for _, w := range []int{1440, 1000} {
				tt := ui.NewTester(a.View, w, 900)
				tt.SetScale(2)
				frames(tt, 3)
				nuitest.SavePNG(t, filepath.Join(dir, "notes-"+lang+"-"+strconv.Itoa(w)+".png"), tt.Image())
			}
		}
	}
	nui.SetLang("en")
	client.SetLanguage("en", true)
}
