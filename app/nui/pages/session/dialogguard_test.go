package session

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The advisor's question dialog keeps what was typed against a click
// outside, and Escape closes it.
func TestAdvisorQuestionKeepsTypedText(t *testing.T) {
	a, _ := newApp(t, "/session/a-retry", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	openAskAdvisor(stateOf(a, "a-retry"))
	tt.Frame()
	tt.Type("Is the mutex needed?")
	tt.Frame()
	tt.ClickAt(5, 500)
	tt.Frame()
	if !tt.HasText("It reads this conversation's work and answers here.") {
		t.Fatalf("a click outside closed the dialog with a question typed: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if tt.HasText("It reads this conversation's work and answers here.") {
		t.Fatalf("Escape did not close it: %q", tt.Texts())
	}
}
