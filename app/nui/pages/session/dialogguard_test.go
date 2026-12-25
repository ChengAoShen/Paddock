package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui/nuitest"
)

// The advisor's question dialog keeps what was typed against a click
// outside, and Escape closes it.
func TestAdvisorQuestionKeepsTypedText(t *testing.T) {
	a, _ := newApp(t, "/session/a-retry", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	nuitest.Click(t, tt, "The advisor asked for changes", "Ask the advisor…")
	tt.Type("Is the mutex needed?")
	tt.Frame()
	tt.ClickAt(ui.Point{X: 5, Y: 500})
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
