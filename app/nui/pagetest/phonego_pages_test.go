//go:build !js

package pagetest

import (
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// A phone paired from the Me tab (or a scanned link) while the welcome
// showed is onboarded (phoneShell.paired saves it): the welcome page then
// leaves for the Overview instead of staying up.
func TestPhoneWelcomeLeavesOnceOnboarded(t *testing.T) {
	nui.SetLang("en")
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/onboarding", Sync: true})
	defer a.Close()
	a.SaveSettings(func(s *nui.Settings) { s.Onboarded = false })
	tt := tester(t, a.PhoneView("/onboarding"), 390, 844)
	for range 3 {
		tt.Frame()
	}
	if tt.HasText("Overview") {
		t.Fatalf("the welcome did not show: %q", tt.Texts())
	}
	a.SaveSettings(func(s *nui.Settings) { s.Onboarded = true })
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("Overview") {
		t.Errorf("the welcome stayed up: %q", tt.Texts())
	}
}
