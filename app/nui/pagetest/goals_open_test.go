//go:build !js

package pagetest

import (
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A goal in the Overview's Secretary widget opens the reports, where its
// whole card is.
func TestGoalOnTheOverviewOpensReports(t *testing.T) {
	m := sample.New(false)
	m.SetSecretary(true)
	a, _ := nuitest.App(t, m, "en", "/home", nui.Platform{Sample: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.View, 1440, 1000)
	nuitest.Click(t, tt, "Passkey sign-in ships on web")
	if p := a.Router.Path(); p != "/reports" {
		t.Errorf("the goal opened %s", p)
	}
}
