package nui

import "testing"

// A program's word for its model is in the page's language; a model id
// stays as it is.
func TestProgramModelName(t *testing.T) {
	SetLang("zh")
	t.Cleanup(func() { SetLang("en") })
	if got := ProgramModelName("Default (recommended)"); got != "默认（推荐）" {
		t.Errorf("got %q", got)
	}
	if got := ProgramModelName("claude-opus-5-5"); got != "claude-opus-5-5" {
		t.Errorf("an id changed: %q", got)
	}
}
