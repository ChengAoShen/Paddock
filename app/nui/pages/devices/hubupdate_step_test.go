package devices

import (
	"testing"

	"paddock/app/nui"
)

// The restart step says it is Paddock that restarts, not the computer.
func TestStepTextRestarting(t *testing.T) {
	nui.SetLang("en")
	if got, want := stepText(nui.HubUpdateStep{Step: "restarting"}, "Mac mini"), "Paddock is restarting (the computer is not)"; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en") })
	if got, want := stepText(nui.HubUpdateStep{Step: "restarting"}, "Mac mini"), "Paddock 正在重启（电脑不会重启）"; got != want {
		t.Errorf("zh: %q, want %q", got, want)
	}
}
