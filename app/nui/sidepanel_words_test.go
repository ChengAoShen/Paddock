package nui

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The Chrome side panel's approval card says what the app's card says
// (internal/browser/ext/i18n.js, the ap* and mode* keys): each English
// string is the app's, and its Chinese is the app's Chinese for it.
func TestSidePanelApprovalWords(t *testing.T) {
	raw, err := os.ReadFile("../../internal/browser/ext/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	zhAt, enAt := strings.Index(src, "const ZH = {"), strings.Index(src, "const EN = {")
	if zhAt < 0 || enAt < 0 {
		t.Fatal("i18n.js has no ZH or EN table")
	}
	read := func(s string) map[string]string {
		out := map[string]string{}
		for _, m := range regexp.MustCompile(`(?m)^\s*((?:ap|mode)[A-Z]\w*): '([^']*)',`).FindAllStringSubmatch(s, -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	var zh, en map[string]string
	if zhAt < enAt {
		zh, en = read(src[zhAt:enAt]), read(src[enAt:])
	} else {
		en, zh = read(src[enAt:zhAt]), read(src[zhAt:])
	}
	if len(en) < 10 {
		t.Fatalf("only %d approval strings in i18n.js", len(en))
	}
	SetLang("zh")
	defer SetLang("en")
	for k, e := range en {
		if zh[k] == "" {
			t.Errorf("%s has no Chinese", k)
			continue
		}
		if got := T(e); got == e {
			t.Errorf("%s: the app has no %q", k, e)
		} else if got != zh[k] {
			t.Errorf("%s: the panel says %q, the app %q", k, zh[k], got)
		}
	}
}
