package agents

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A program's page on a phone: every setting a whole row a finger high that
// says its value; no Change buttons. A row's sheet changes it, and stays
// open through a refresh.
func TestPhoneProgram(t *testing.T) {
	for _, w := range []float32{402, 360} {
		src, a, tt := open(t, "en", "/agents?program=claude", w, 874)
		nuitest.Want(t, tt, "Version 2.0.41", "2.0.43 available", "Update", "Also on", "Permissions", "Reasoning effort", "Allowed without asking", "None set", "2 servers", "More")
		if tt.HasExactText("Change") {
			t.Error("a Change button")
		}
		for _, e := range tt.AccessAll() {
			if e.Role != ui.RoleButton && e.Role != ui.RoleMenuButton || e.Bounds.H == 0 || e.Name == nui.T("Sample workspace") {
				continue
			}
			if b := e.Bounds; b.H < nui.PhoneTap || b.X < 0 || b.X+b.W > w {
				t.Errorf("%v wide: %q is %v", w, e.Name, b)
			}
		}
		nuitest.Click(t, tt, "Reasoning effort")
		a.Refresh()
		nuitest.Settle(tt)
		nuitest.Click(t, tt, "Low")
		if got := src.set[len(src.set)-1].Effort; got != "low" {
			t.Errorf("effort saved as %q", got)
		}
		// A rule typed on its sheet is saved once it rests, and said.
		nuitest.Click(t, tt, "Never used", "A tool or rule, such as Edit or Bash(rm *)")
		tt.Type("Bash(rm *)")
		nuitest.Click(t, tt, "Add", "Close")
		nuitest.Want(t, tt, "Bash(rm *)")
	}
}

// The model is chosen on a sheet, and More is a page with the way back.
func TestPhoneProgramModelAndMore(t *testing.T) {
	src, _, tt := open(t, "en", "/agents?program=claude", 402, 874)
	nuitest.Click(t, tt, "Model", "claude-sonnet-5-5")
	if len(src.set) == 0 || src.set[len(src.set)-1].Model == "" {
		t.Fatalf("no model saved: %+v", src.set)
	}
	nuitest.Click(t, tt, "More")
	nuitest.Want(t, tt, "Machine", "Extra environment", "Back")
	nuitest.Click(t, tt, "Back")
	nuitest.Want(t, tt, "Permissions")
	_, _, tt = open(t, "en", "/agents?program=opencode", 402, 874)
	nuitest.Want(t, tt, "Models through", "Quota pool", "Set up")
}
