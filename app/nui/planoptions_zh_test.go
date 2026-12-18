package nui_test

import (
	"testing"

	"paddock/app/nui"
)

// Claude Code's answers to its plan show under "The agent offers:" in the
// app's language: Chinese ones use the app's mode names.
func TestPlanOptionsInChinese(t *testing.T) {
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en") })
	for en, want := range map[string]string{
		"Yes, and auto-accept edits":      "可以，之后自动允许编辑",
		"Yes, and bypass permissions":     "可以，之后免审批",
		"Yes, and manually approve edits": "可以，之后每步询问",
		"No, keep planning":               "不，继续规划",
	} {
		if got := nui.T(en); got != want {
			t.Errorf("%q: %q, want %q", en, got, want)
		}
	}
}
