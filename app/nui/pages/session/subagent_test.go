package session

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A sub-agent card is closed at first, with the latest thing its agent did
// or said as one line; it opens to its steps and its final message.
func TestSubAgentCardCollapsedAndOpen(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 5000)
	tt.Frame()
	for _, s := range []string{"Sub-agent · gpt-6.2-sol", "3 tool calls", "The challenge is stored without an expiry; FinishLogin never checks one."} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the closed card: %q", s, tt.Texts())
		}
	}
	if tt.HasText("Search \"expires\" in internal/auth") || tt.HasText("Latest message") {
		t.Fatalf("the card is open before a click: %q", tt.Texts())
	}
	if err := tt.Click("Sub-agent · gpt-6.2-sol"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, s := range []string{"Run git diff main -- internal/auth", "Read internal/auth/passkey.go", "Search \"expires\" in internal/auth", "Latest message"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the open card: %q", s, tt.Texts())
		}
	}

	// A step opens as a tool card does, to its input and output.
	if tt.HasText(" 1 file changed, 88 insertions(+)") {
		t.Fatal("a step is open before a click")
	}
	if err := tt.Click("Run git diff main -- internal/auth"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("git diff main -- internal/auth") || !tt.HasText(" internal/auth/passkey.go | 88 ++++\n 1 file changed, 88 insertions(+)") {
		t.Errorf("the step did not open: %q", tt.Texts())
	}

	// A finished sub-agent's final message is Markdown.
	if err := tt.Click("Sub-agent · Reviewer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, s := range []string{"Final message", "Dark mode contrast is fine"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the finished card: %q", s, tt.Texts())
		}
	}
	if tt.HasText("`.btn-primary`") {
		t.Error("the final message shows its Markdown source")
	}
	if err := tt.Click("Sub-agent · Reviewer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Dark mode contrast is fine") {
		t.Error("the card did not close")
	}
}

// A session Paddock's delegate tool started is a card that opens that
// session; it holds no steps.
func TestSubAgentCardOpensDelegatedSession(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 5000)
	tt.Frame()
	if !tt.HasText("Sub-agent · Backend") || !tt.HasText("Open") {
		t.Fatalf("no delegated card: %q", tt.Texts())
	}
	if err := tt.Click("Sub-agent · Backend"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/a-backend" {
		t.Errorf("went to %q", got)
	}
}

// On a phone a card's rows are a finger tall.
func TestSubAgentCardPhoneRows(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", true)
	tt := ui.NewTester(a.PhoneView("/session/a-lead"), 402, 4000)
	tt.Frame()
	r, ok := tt.Find("Sub-agent · gpt-6.2-sol")
	if !ok {
		t.Fatalf("no card on the phone: %q", tt.Texts())
	}
	if r.H < 44 {
		t.Errorf("header %v high, want 44", r.H)
	}
}
