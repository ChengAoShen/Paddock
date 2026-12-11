package session

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// cardShown: the approval card's Allow once is drawn inside the window.
func cardShown(tt *ui.Tester, h float32) bool {
	for _, x := range tt.AccessAll() {
		if x.Name == "Allow once" && x.Bounds.H > 0 && x.Bounds.Y > 0 && x.Bounds.Y+x.Bounds.H < h {
			return true
		}
	}
	return false
}

// The line over the composer only points to the approval waiting: no
// Allow or Deny there; its Show it scrolls the conversation to the card,
// which is answered where it is.
func TestApprovalStripGoesToTheCard(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	// Its own first (ap-2), then the two others of its own; a member's
	// line counts only its own (the team's are on the lead's).
	line := "Waiting for your approval: Edit internal/auth/passkey.go · 2 more"
	if !tt.HasText(line) {
		t.Fatalf("no %q in %q", line, tt.Texts())
	}
	scrollUp(a, tt, 0)
	if cardShown(tt, 900) {
		t.Fatal("the card is in sight at the conversation's start: nothing to test")
	}
	// The card out of sight, nothing in the window answers it.
	for _, x := range tt.AccessAll() {
		if (x.Name == "Deny" || x.Name == "Allow once") && x.Bounds.H > 0 && x.Bounds.Y > 0 && x.Bounds.Y < 900 {
			t.Errorf("%q in the window with the card out of sight (the strip answers?)", x.Name)
		}
	}
	if err := tt.Click("Show it"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tt.Advance(time.Second)
		tt.Frame()
	}
	if !cardShown(tt, 900) {
		t.Fatalf("Show it did not go to the card: %q", tt.Texts())
	}
}

// An approval of another agent of the team: the line is in the lead's
// conversation too, and Show it opens the agent's conversation beside it,
// at the card.
func TestApprovalStripOpensTheTeammate(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	var line string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Waiting for your approval: ") {
			line = s
		}
	}
	if line == "" {
		t.Fatalf("no approval line in the lead's conversation: %q", tt.Texts())
	}
	if err := tt.Click("Show it"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tt.Advance(time.Second)
		tt.Frame()
	}
	path := a.Router.Path()
	if path != "/session/a-frontend" && path != "/session/a-backend" {
		t.Fatalf("Show it went to %q", path)
	}
	if ids := columnsOf(a).ids; !slices.Contains(ids, "a-lead") || len(ids) != 2 {
		t.Errorf("the columns are %q: the teammate's should open beside the lead's", ids)
	}
	if !cardShown(tt, 900) {
		t.Errorf("the teammate's card is not in sight: %q", tt.Texts())
	}
}
