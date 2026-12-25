package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui/nuitest"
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
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	// Its own first (ap-2), then the two others of its own; a member's
	// line counts only its own (the team's are on the lead's).
	// While that card is in view the line is not about it (B23).
	line := "Waiting for your approval: Edit internal/auth/passkey.go · 2 more"
	if cardShown(tt, 900) && tt.HasText(line) {
		t.Errorf("the line repeats the card in view: %q", line)
	}
	scrollUp(t, a, tt, 0)
	if !tt.HasText(line) {
		t.Fatalf("no %q in %q", line, tt.Texts())
	}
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

// An approval of another agent of the team: the lead's line says whose it
// is, and Show it opens its card on a sheet with Allow and Deny, in the
// lead's own conversation; Open its conversation goes there.
func TestApprovalStripOpensTheTeammate(t *testing.T) {
	for _, phone := range []bool{false, true} {
		a, _ := newApp(t, "/session/a-lead", phone)
		tt := window(t, a.View, 1440, 900)
		if phone {
			tt = window(t, a.View, 393, 852)
		}
		tt.Frame()
		var line string
		for _, s := range tt.Texts() {
			if strings.Contains(s, " is waiting for your approval: ") {
				line = s
			}
		}
		if line == "" {
			t.Fatalf("phone=%v: no line naming whose request it is: %q", phone, tt.Texts())
		}
		if err := tt.Click("Show it"); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			tt.Advance(time.Second)
			tt.Frame()
		}
		if path := a.Router.Path(); path != "/session/a-lead" {
			t.Fatalf("phone=%v: Show it left the lead's conversation for %q", phone, path)
		}
		if !tt.HasText("Open its conversation") || !cardShown(tt, 900) {
			t.Fatalf("phone=%v: no sheet with the card: %q", phone, tt.Texts())
		}
		shot(t, tt, fmt.Sprintf("approval-sheet-phone%v.png", phone))
		// Its conversation is a button away.
		if err := tt.Click("Open its conversation"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 4)
		if path := a.Router.Path(); path == "/session/a-lead" || !strings.HasPrefix(path, "/session/") {
			t.Errorf("phone=%v: Open its conversation went to %q", phone, path)
		}
	}
}

// Whoever answers it (the Hub drops it from the waiting), the sheet and the
// line go from the pane: an answer elsewhere, or a timeout.
func TestApprovalSheetGoesWhenAnsweredElsewhere(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Show it"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if !tt.HasText("Open its conversation") {
		t.Fatalf("no sheet: %q", tt.Texts())
	}
	w, _ := m.Workspace(t.Context())
	for _, ap := range w.Approvals {
		if err := m.Answer(t.Context(), ap.ID, "deny"); err != nil {
			t.Fatal(err)
		}
	}
	a.Refresh()
	for range 6 {
		tt.Advance(time.Second)
		tt.Frame()
	}
	if tt.HasText("Open its conversation") {
		t.Errorf("the sheet stays after every approval is answered")
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "waiting for your approval") && len(s) < 140 {
			t.Errorf("the line stays: %q", s)
		}
	}
}

// shot saves the window as a PNG under PADDOCK_SHOTS, when it is set.
func shot(t *testing.T, tt *ui.Tester, name string) {
	if dir := os.Getenv("PADDOCK_SHOTS"); dir != "" {
		frames(tt, 20)
		nuitest.SavePNG(t, filepath.Join(dir, name), tt.Image())
	}
}

// An approval of this conversation whose card is not among its items
// (not loaded, or none was made): Show it opens the card on a sheet rather
// than doing nothing.
func TestApprovalStripWithoutACardOpensASheet(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	// ap-2 has its card in the conversation; answered, the next waiting
	// one (a read) has none.
	if err := m.Answer(t.Context(), "ap-2", "deny"); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	frames(tt, 4)
	if cardShown(tt, 900) {
		t.Fatal("a card is in sight before Show it: nothing to test")
	}
	if err := tt.Click("Show it"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Advance(time.Second)
		tt.Frame()
	}
	if !cardShown(tt, 900) {
		t.Fatalf("Show it did nothing for an approval without a card: %q", tt.Texts())
	}
}
