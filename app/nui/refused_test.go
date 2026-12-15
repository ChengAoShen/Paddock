package nui

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"paddock/app/client"
)

// The Hub's refusal is said in plain words, in either language, never
// in the Hub's own ("refused: …").
func TestErrTextRefused(t *testing.T) {
	defer SetLang("en")
	raw := "refused: PUT /paddock/settings needs full permission on this Hub, and this device has approve"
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
	} {
		SetLang(tc.lang)
		got := ErrText(wrap(tc.e))
		if got != tc.want || strings.Contains(got, "refused:") {
			t.Errorf("%s: %q", tc.lang, got)
		}
	}
}
