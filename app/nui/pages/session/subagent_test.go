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
	// A member of the team, not one of the program's sub-agents.
	if !tt.HasText("Member · Backend") || !tt.HasText("Open") || tt.HasText("Sub-agent · Backend") {
		t.Fatalf("no delegated card: %q", tt.Texts())
	}
	if err := tt.Click("Member · Backend"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/a-backend" {
		t.Errorf("went to %q", got)
	}
}

// ⌘-click on a member's card opens its conversation beside this one.
func TestMemberCardCmdClickOpensBeside(t *testing.T) {
	a, _ := newAppOn(t, idle, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 5000)
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("Member · Backend")
	if !ok {
		t.Fatalf("no card: %q", tt.Texts())
	}
	tt.ClickAtWith(ui.Cmd, r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 3)
	wantCols(t, a, "a-backend", "a-lead", "a-backend")
}

// A sub-agent the program runs itself has no conversation of its own: its
// row in the sidebar opens its parent's (in place of the one shown) with
// its read-only record beside; ⌘-click keeps the one shown and opens the
// parent and the record right of it.
func TestSidebarSubAgentOpensParentAtCard(t *testing.T) {
	a, tt := colApp(t, "/session/a-backend")
	r := navRowAt(t, tt, "Explore")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 10)
	cs := columnsOf(a)
	if len(cs.ids) != 2 || cs.ids[0] != "a-lead" || subColumnOf(a) != "a-lead" || cs.focus != 1 {
		t.Fatalf("columns %v focused %d, want a-lead and Explore's record", cs.ids, cs.focus)
	}
	if !tt.HasText("Read internal/auth/handlers.go") || !tt.HasText("Opened by Coordinator · read-only") {
		t.Fatalf("the record does not show its steps: %q", tt.Texts())
	}

	a, tt = colApp(t, "/session/a-backend")
	r = navRowAt(t, tt, "Explore")
	tt.ClickAtWith(ui.Cmd, r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 10)
	cs = columnsOf(a)
	if len(cs.ids) != 3 || cs.ids[0] != "a-backend" || cs.ids[1] != "a-lead" || subColumnOf(a) != "a-lead" {
		t.Fatalf("⌘-click: columns %v", cs.ids)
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

// On the desktop a click on an in-program sub-agent's card opens its
// record in a column beside the parent: "Opened by … · read-only", its
// steps and message, no composer.
func TestSubAgentRecordBeside(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 5000)
	frames(tt, 2)
	if err := tt.Click("Sub-agent · gpt-6.2-sol"); err != nil { // opens in place
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(columnsOf(a).ids) != 1 {
		t.Fatalf("a plain click opened a column: %v", columnsOf(a).ids)
	}
	if err := tt.Click("Open its record beside"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	frames(tt, 4)
	cs := columnsOf(a)
	if len(cs.ids) != 2 || cs.ids[0] != "a-lead" {
		t.Fatalf("columns %v", cs.ids)
	}
	if parent, _, ok := parseSubColumn(cs.ids[1]); !ok || parent != "a-lead" {
		t.Fatalf("the second column is not the sub-agent's record: %v", cs.ids)
	}
	for _, s := range []string{"Opened by Coordinator · read-only", "Run git diff main -- internal/auth", "Latest message"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the record: %q", s, tt.Texts())
		}
	}
	n := 0
	for _, x := range tt.AccessAll() {
		if x.Name == "Send a message" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d composers, want the parent's alone", n)
	}
	// Ids round-trip, odd characters and all.
	if p, it, ok := parseSubColumn(subColumnID("a~b/c", "x y")); !ok || p != "a~b/c" || it != "x y" {
		t.Errorf("round trip: %q %q %v", p, it, ok)
	}
	if _, _, ok := parseSubColumn("a-lead"); ok {
		t.Error("a conversation's id read as a sub-agent's")
	}
}
