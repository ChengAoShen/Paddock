package home

import (
	"fmt"
	"os"
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// TestHomeShots renders the Overview, the Bot on and off, at 1440, 1000 and
// on a phone, in Chinese: NUI_SHOTS=<dir> go test ./nui/pages/home -run TestHomeShots.
func TestHomeShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for name, on := range map[string]bool{"on": true, "off": false} {
		m := sample.New(false)
		m.SetSecretary(on)
		a, _ := nuitest.App(t, m, "zh", "/home")
		for _, w := range []float32{1440, 1000} {
			tt := nuitest.Window(t, a.View, w, 900)
			settled(tt)
			nuitest.Shot(t, tt, dir, fmt.Sprintf("home-%s-%.0f", name, w))
		}
		tt := nuitest.Window(t, a.PhoneView("/home"), 402, 874)
		settled(tt)
		nuitest.Shot(t, tt, dir, "home-"+name+"-phone")
	}
}
