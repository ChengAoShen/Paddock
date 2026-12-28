package session

import (
	"slices"
	"strings"
	"testing"
	"time"

	"paddock/app/nui/nuitest"
)

// A consultation is one quiet line with the advisor's model, which opens
// to the question and the answer; the advisor's held review is a line that
// opens to its review; the sidebar has the advisor under the lead.
func TestAdvisorLinesInTheConversation(t *testing.T) {
	a, _ := newApp(t, "/session/a-retry", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	line := "Consulted the advisor · claude-opus-5-5"
	if !tt.HasText(line) {
		t.Fatalf("no %q in %q", line, tt.Texts())
	}
	q := "Is a retry loop inside poll() the right place, given the 2 s budget?"
	if tt.HasText(q) {
		t.Fatal("the question shows before the line is opened")
	}
	if err := tt.Click(line); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(q) || !tt.HasText("The advisor's answer") {
		t.Fatalf("the consultation did not open: %q", tt.Texts())
	}

	held := "The advisor asked for changes"
	if !tt.HasText(held) {
		t.Fatalf("no %q in %q", held, tt.Texts())
	}
	if tt.HasText("Advisor's review") {
		t.Fatal("the review shows before the line is opened")
	}
	if err := tt.Click(held); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Advisor's review") {
		t.Fatalf("the held note did not open: %q", tt.Texts())
	}

	// The sidebar's tree has the advisor under the lead.
	if !tt.HasText("Advisor") {
		t.Errorf("the sidebar has no advisor row: %q", tt.Texts())
	}
}

// The advisor's own conversation has no worktree tools: its ⋯ menu has
// find and compact, no changes or terminal; Paddock's consult messages
// are folded.
func TestAdvisorConversation(t *testing.T) {
	a, _ := newApp(t, "/session/a-retry-adv", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	if tt.HasText("Changes") || tt.HasText("Terminal") || tt.HasText("Add an agent…") {
		t.Errorf("a worktree's tools on the advisor's page: %q", tt.Texts())
	}
	if !tt.HasText("A consultation") {
		t.Errorf("Paddock's consult message is not folded: %q", tt.Texts())
	}
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := menuTexts(tt)
	if !slices.Contains(menu, "Find in conversation") || !slices.Contains(menu, "Compact now") {
		t.Errorf("menu %q", menu)
	}
	for _, s := range menu {
		if strings.Contains(s, "terminal") || strings.Contains(s, "Terminal") || strings.Contains(s, "Changes") ||
			strings.Contains(s, "Split") || strings.Contains(s, "Ask the advisor") {
			t.Errorf("%q in the advisor's menu %q", s, menu)
		}
	}
}

// "Ask the advisor…" in the ⋯ menu asks a question; the answer comes as a
// line of the conversation.
func TestAskTheAdvisor(t *testing.T) {
	a, m := newApp(t, "/session/a-retry", false)
	m.SetTurnTime(5 * time.Millisecond)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	// Asked from the advisor's card, not the ⋯ (PLAN-整修 (git history) 3.1).
	if err := tt.Click("The advisor asked for changes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Ask the advisor…"); err != nil {
		t.Fatalf("no ask on the advisor's card: %v in %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Type("Is the mutex needed?")
	tt.Frame()
	if err := tt.Click("Ask"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		showing(t, a, "a-retry").list.ScrollToEnd() // the open card pushed the end out of view
		tt.Frame()
		if tt.HasText("The advisor answered") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no answer in %q", tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
	}
	showing(t, a, "a-retry").list.ScrollToEnd()
	for range 5 {
		tt.Frame()
	}
	if err := tt.Click("The advisor answered"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Is the mutex needed?") {
		t.Errorf("the answer does not open to the question: %q", tt.Texts())
	}

	// A conversation of a team without an advisor is not offered it.
	b, _ := newApp(t, "/session/a-lead", false)
	bt := window(t, b.View, 1440, 900)
	bt.Frame()
	_ = bt.Click("More")
	bt.Frame()
	if slices.Contains(menuTexts(bt), "Ask the advisor…") {
		t.Errorf("offered with no advisor: %q", menuTexts(bt))
	}
	nuitest.Click(t, bt, "Team")
	if !slices.Contains(menuTexts(bt), "Add an advisor…") {
		t.Errorf("no Add an advisor… in the ⋯ menu: %q", menuTexts(bt))
	}
	if err := bt.Click("Add an advisor…"); err != nil {
		t.Fatal(err)
	}
	bt.Frame()
	// With an advisor now, the ⋯ adds no second one (it is asked from its
	// card, not the ⋯: PLAN-整修 (git history) 3.1).
	for range 3 {
		bt.Frame()
	}
	_ = bt.Click("More")
	bt.Frame()
	if slices.Contains(menuTexts(bt), "Add an advisor…") || slices.Contains(menuTexts(bt), "Ask the advisor…") {
		t.Errorf("after adding, the menu %q", menuTexts(bt))
	}
}
