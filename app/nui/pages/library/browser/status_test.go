package browser

import (
	"testing"

	"paddock/app/nui"
)

// A paired extension that is gone (removed, or Chrome closed) is not
// connected, and there is a way to install it again.
func TestExtensionGone(t *testing.T) {
	st := status{mode: "extension", extPaired: true, extSilent: true}
	if text, tone, install := extStateOf(st); text != nui.T("Not connected") || tone != nui.ToneWarn || !install {
		t.Errorf("%q %v install %v", text, tone, install)
	}
	if text, _ := stateOf(st); text != nui.T("Not connected") {
		t.Errorf("the page says %q", text)
	}
	st.extSilent = false
	if _, _, install := extStateOf(st); install {
		t.Error("Install offered while it sleeps")
	}
}

// An older copy in Chrome can be updated, connected or asleep; not while
// Chrome is closed.
func TestExtensionOutdated(t *testing.T) {
	for _, st := range []status{{extConnected: true}, {}} {
		st.mode, st.extPaired, st.extOutdated = "extension", true, true
		if text, tone, install := extStateOf(st); text != nui.T("Update available") || tone != nui.ToneWarn || install {
			t.Errorf("%q %v install %v", text, tone, install)
		}
	}
	if text, _, _ := extStateOf(status{mode: "extension", extPaired: true, extOutdated: true, extSilent: true}); text != nui.T("Not connected") {
		t.Errorf("gone, it says %q", text)
	}
}
