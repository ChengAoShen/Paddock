package nui

import "testing"

// The pool's own refusal is said, not "an error of its own" of the agent
// that hands it on.
func TestPoolRefusalsInPlainWords(t *testing.T) {
	SetLang("zh")
	t.Cleanup(func() { SetLang("en") })
	for s, want := range map[string]string{
		`acp error -32603: API Error: 400 no provider serves model "claude-opus-5-6". No account in the pool serves it: add one on the Quotas page`: "额度池里没有账号能用这个模型。请换个模型，或到额度页添加账号。",
		`acp error -32603: API Error: 400 The sign-in of a@b.c in the pool ended. Sign in again on the Quotas page.`:                                "a@b.c 的登录已失效。请到额度页重新登录，再重发这条消息。",
	} {
		if got, raw := PlainError(s); got != want || raw != s {
			t.Errorf("%q", got)
		}
	}
}
