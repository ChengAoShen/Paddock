package nui

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"paddock/app/client"
)

// The Hub's refusal is said in plain words, in either language, never
// in the Hub's own ("forbidden: device permission is …").
func TestErrTextRefused(t *testing.T) {
	defer SetLang("en")
	raw := `forbidden: device permission is "full"`
	wrap := func(e *client.RefusedError) error {
		return &url.Error{Op: "Put", URL: "http://gateway/paddock/settings", Err: fmt.Errorf("x: %w", e)}
	}
	for _, tc := range []struct {
		lang string
		e    *client.RefusedError
		want string
	}{
		{"en", &client.RefusedError{Hub: "Mini", Raw: raw}, "Mini does not allow this from another machine"},
		{"zh", &client.RefusedError{Hub: "Mini", Raw: raw}, "Mini 不允许从其他机器执行此操作"},
		{"en", &client.RefusedError{Hub: "Mini", Raw: raw, OldHub: true}, "Update Paddock on Mini to manage subscriptions from here; until then add them on that machine"},
		{"zh", &client.RefusedError{Hub: "Mini", Raw: raw, OldHub: true}, "请先更新 Mini 上的 Paddock 才能在这里管理订阅，在那之前请在那台机器上添加"},
	} {
		SetLang(tc.lang)
		got := ErrText(wrap(tc.e))
		if got != tc.want || strings.Contains(got, "forbidden") {
			t.Errorf("%s: %q", tc.lang, got)
		}
	}
}
