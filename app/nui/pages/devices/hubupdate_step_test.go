package devices

import (
	"testing"

	"paddock/app/nui"
)

// The restart step says Paddock restarts, in a few words (no aside on
// the computer: owner, 0.0.22).
func TestStepTextRestarting(t *testing.T) {
	nui.SetLang("en")
	if got, want := stepText(nui.HubUpdateStep{Step: "restarting"}, "Mac mini"), "Paddock is restarting"; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en") })
	if got, want := stepText(nui.HubUpdateStep{Step: "restarting"}, "Mac mini"), "Paddock 正在重启"; got != want {
		t.Errorf("zh: %q, want %q", got, want)
	}
}
