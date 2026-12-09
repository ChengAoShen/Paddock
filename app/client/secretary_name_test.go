package client

import "testing"

// The Hub names the secretary in English; the live source gives the
// pages its name in their language, as the sample does.
func TestSecretaryNameFollowsLanguage(t *testing.T) {
	setLang("zh")
	defer setLang("en")
	if got := zh("Secretary Bot"); got != "秘书 Bot" {
		t.Fatalf("zh name = %q", got)
	}
}
