package board

import (
	"testing"

	"paddock/app/nui"
)

// The board's menus say what INTERFACE.md's 用词表 says.
func TestBoardMenusUseTheVocabulary(t *testing.T) {
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en") })
	for en, want := range map[string]string{
		"Attach under…":                  "移到…下面",
		"Put under another agent":        "移到另一个 Agent 下面",
		"Detach from team":               "移出为新任务",
		"Split out as its own tree…":     "移出为新任务…",
		"Automate after…":                "做完后自动…",
		"New rule for when it finishes…": "做完后自动…",
		"Add an agent under it…":         "添加 Agent…",
		"Close all idle":                 "休眠所有空闲",
		"Put all idle to sleep":          "休眠所有空闲",
		"Open in terminal":               "打开终端",
		"Fork…":                          "分叉…",
	} {
		if got := nui.T(en); got != want {
			t.Errorf("%q says %q, want %q", en, got, want)
		}
	}
}
