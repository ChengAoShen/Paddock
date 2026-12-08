package main

import "testing"

// The app follows the system's languages: the first Chinese or English
// one decides; none of them, English.
func TestOSLanguage(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"zh-Hans-CN", "en-US"}, "zh"},
		{[]string{"en-US", "zh-Hans-US"}, "en"},
		{[]string{"ja-JP", "zh-Hant-TW"}, "zh"},
		{[]string{"de-DE"}, "en"},
		{nil, "en"},
	} {
		if got := osLanguage(c.in); got != c.want {
			t.Errorf("%v: %q, want %q", c.in, got, c.want)
		}
	}
}
