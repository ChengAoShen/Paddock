package session

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A sub-agent card is closed at first, with the latest thing its agent did
// or said as one line; it opens to its steps and its final message.
func TestSubAgentCardCollapsedAndOpen(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 5000)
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
	tt := window(t, a.View, 1440, 5000)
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
	tt := window(t, a.View, 1440, 5000)
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("Member · Backend")
	if !ok {
		t.Fatalf("no card: %q", tt.Texts())
	}
	cmdClickAt(tt, ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	frames(tt, 3)
	wantCols(t, a, "a-backend", "a-lead", "a-backend")
}

// A sub-agent the program runs itself has a conversation of its own,
// which the Hub reads from the program: its row in the sidebar opens its
// parent's (in place of the one shown) with its conversation beside,
// read-only (its task, what it did and said, no composer); ⌘-click keeps
// the one shown and opens the parent and the sub-agent right of it.
func TestSidebarSubAgentOpensParentAtCard(t *testing.T) {
	a, tt := colApp(t, "/session/a-backend")
	r := navRowAt(t, tt, "Explore")
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	frames(tt, 10)
	cs := columnsOf(a)
	if len(cs.ids.Peek()) != 2 || cs.ids.Peek()[0] != "a-lead" || cs.ids.Peek()[1] != "a-explore" || cs.focus != 1 {
		t.Fatalf("columns %v focused %d, want a-lead and Explore's conversation", cs.ids.Peek(), cs.focus)
	}
	for _, s := range []string{"Opened by Coordinator · read-only", "Map the sign-in flow: routes, handlers, session cookies, tests. Report the files involved and where a passkey path would plug in. Do not edit anything.",
		"Search \"signin\" in web/src", "Ran a command · Read 2 files · Searched once", "A passkey path fits beside login in handlers.go: begin and finish handlers that end in the same sessions.Create",
		"Read only. Coordinator runs this sub-agent; write to Coordinator to change its work."} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in its conversation: %q", s, tt.Texts())
		}
	}

	a, tt = colApp(t, "/session/a-backend")
	r = navRowAt(t, tt, "Explore")
	cmdClickAt(tt, ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	frames(tt, 10)
	cs = columnsOf(a)
	if len(cs.ids.Peek()) != 3 || cs.ids.Peek()[0] != "a-backend" || cs.ids.Peek()[1] != "a-lead" || cs.ids.Peek()[2] != "a-explore" {
		t.Fatalf("⌘-click: columns %v", cs.ids.Peek())
	}
}

// On a phone a card's rows are a finger tall.
func TestSubAgentCardPhoneRows(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", true)
	tt := window(t, a.PhoneView("/session/a-lead"), 402, 4000)
	tt.Frame()
	r, ok := tt.Find("Sub-agent · gpt-6.2-sol")
	if !ok {
		t.Fatalf("no card on the phone: %q", tt.Texts())
	}
	if r.H < 44 {
		t.Errorf("header %v high, want 44", r.H)
	}
}

// On the desktop the card of an in-program sub-agent opens in place (a
// quick look); its "Open its own conversation" opens the sub-agent's own
// conversation in a column beside the parent: "Opened by … · read-only",
// all it did and said, no composer.
func TestSubAgentRecordBeside(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 5000)
	frames(tt, 2)
	if err := tt.Click("Sub-agent · Explore"); err != nil { // opens in place
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(columnsOf(a).ids.Peek()) != 1 {
		t.Fatalf("a plain click opened a column: %v", columnsOf(a).ids.Peek())
	}
	if err := tt.Click("Open its own conversation"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	frames(tt, 4)
	cs := columnsOf(a)
	if len(cs.ids.Peek()) != 2 || cs.ids.Peek()[0] != "a-lead" || cs.ids.Peek()[1] != "a-explore" {
		t.Fatalf("columns %v", cs.ids.Peek())
	}
	for _, s := range []string{"Opened by Coordinator · read-only", "The form posts to /auth/login. Following it to the Go side.", "Ran a command · Read 2 files · Searched once"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in its conversation: %q", s, tt.Texts())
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
	// A card with no sub-agent id (a program that names none) has no way
	// to a conversation.
	ways := func() int { return strings.Count(strings.Join(tt.Texts(), "\n"), "Open its own conversation") }
	before := ways()
	if err := tt.Click("Sub-agent · gpt-6.2-sol"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if after := ways(); after != before {
		t.Errorf("%d ways to a conversation once gpt-6.2-sol's card opened, %d before", after, before)
	}

	// A column kept from before 0.0.22 (it names the parent and the
	// card) shows the conversation too.
	b, bm := newApp(t, "/session/a-lead", false)
	bt := window(t, b.View, 1440, 5000)
	frames(bt, 2)
	item := ""
	for _, it := range detail(t, bm, "a-lead").Items {
		if it.Sub != nil && it.Sub.ToolCall == "a-explore" {
			item = it.ID
		}
	}
	openBeside(b, subColumnID("a-lead", item))
	frames(bt, 4)
	if !bt.HasText("The form posts to /auth/login. Following it to the Go side.") || !bt.HasText("Opened by Coordinator · read-only") {
		t.Errorf("an old column does not show the conversation: %q", bt.Texts())
	}
	// Ids round-trip, odd characters and all.
	if p, it, ok := parseSubColumn(subColumnID("a~b/c", "x y")); !ok || p != "a~b/c" || it != "x y" {
		t.Errorf("round trip: %q %q %v", p, it, ok)
	}
	if _, _, ok := parseSubColumn("a-lead"); ok {
		t.Error("a conversation's id read as a sub-agent's")
	}
}
