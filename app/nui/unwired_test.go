package nui_test

import (
	"errors"
	"testing"

	"paddock/app/nui"
)

// agentd refusing an unwired program reads as one plain line in Chinese.
func TestUnwiredErrText(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	err := errors.New("agentd: OpenCode is not wired to the quota pool yet: wire it on the Agent programs page, or choose its own sign-in")
	if got := nui.ErrText(err); got != "OpenCode 还没有接入额度池：在 Agent 程序页接入，或选择用它自己的登录" {
		t.Fatalf("zh: %q", got)
	}
	nui.SetLang("en")
	if got := nui.ErrText(err); got != err.Error() {
		t.Fatalf("en: %q", got)
	}
}
