package session

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit/approvals"
)

func press(t *testing.T, tt *ui.Tester, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := tt.Click(n); err != nil {
			t.Fatalf("%v in %q", err, tt.Texts())
		}
		frames(tt, 3)
	}
}

func button(tt *ui.Tester, name string) (ui.Rect, bool) {
	for _, n := range tt.AccessAll() {
		if n.Name == name && n.Bounds.H > 0 && n.Role != ui.RoleText {
			return n.Bounds, true
		}
	}
	return ui.Rect{}, false
}

// A phone's conversation has its whole name in the bar and one line under
// it; a long name takes nothing from the line's Changes. What a finger taps
// is 44 high and inside the window, at any width.
func TestPhoneHead(t *testing.T) {
	for _, w := range []float32{430, 402, 360, 320} {
		a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
			return with{m, func(d *client.SessionDetail) { d.Agent.Name = "A very long agent name that cannot fit in the row" }}
		}, "/session/a-backend", true)
		tt := window(t, a.PhoneView("/session/a-backend"), w, 874)
		tt.SetInsets(62, 0, 34, 0)
		frames(tt, 3)
		for _, s := range []string{"Back", "More", "Changes 3", "Attach", "Allow once"} {
			r, ok := button(tt, s)
			if !ok {
				t.Fatalf("%v: no %q in %q", w, s, tt.Texts())
			}
			if r.H < nui.PhoneTap || r.X < 0 || r.X+r.W > w {
				t.Errorf("%v: %q is %v", w, s, r)
			}
		}
	}
}

// This agent's approval is over the composer, once on the page; answered,
// the next takes its place, and a second tap there right after does not
// answer it; later one does.
func TestPhoneApprovalOverComposer(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", true)
	tt := window(t, a.PhoneView("/session/a-backend"), 402, 874)
	tt.SetInsets(62, 0, 34, 0)
	frames(tt, 3)
	n := 0
	for _, x := range tt.AccessAll() {
		if x.Name == "Allow once" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d cards to answer on the page", n)
	}
	waiting := func() int {
		return len(approvals.Waiting(a, a.Workspace(), func(ap client.Approval) bool { return ap.SessionID == "a-backend" }))
	}
	was := waiting()
	if was < 2 {
		t.Fatalf("the sample's Backend waits for %d", was)
	}
	r, _ := button(tt, "Allow once")
	tt.ClickAt(r.Center())
	tt.Frame()
	r, ok := button(tt, "Allow once")
	if !ok {
		t.Fatalf("the next did not come: %q", tt.Texts())
	}
	tt.ClickAt(r.Center())
	frames(tt, 3)
	if got := waiting(); got != was-1 {
		t.Fatalf("two taps answered %d", was-got)
	}
	tt.Advance(time.Second)
	tt.Frame()
	press(t, tt, "Allow once")
	if got := waiting(); got != was-2 {
		t.Errorf("later the card takes no tap: %d answered", was-got)
	}
}

// A lead's page says how many of its team wait, and opens them on the
// sheet; with the keyboard up only the composer is over it.
func TestPhoneTeamWaits(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", true)
	tt := window(t, a.PhoneView("/session/a-lead"), 402, 874)
	tt.SetInsets(62, 0, 34, 0)
	frames(tt, 3)
	press(t, tt, "6 in the team wait for you")
	if !tt.HasText("Item 1 of 6") || !tt.HasText("Allow once") {
		t.Fatalf("no sheet: %q", tt.Texts())
	}
	press(t, tt, "Close")
	tt.SetInsets(62, 0, 336, 0)
	frames(tt, 3)
	if tt.HasText("6 in the team wait for you") {
		t.Error("the line stays over the keyboard")
	}
	if r, ok := button(tt, "Attach"); !ok || r.Y+r.H > 874-336 {
		t.Errorf("the composer is under the keyboard: %v", r)
	}
}

// The composer is one line until it is written in; growing, it keeps the
// input, its text and the focus, as a refresh does. While an input method
// composes, Enter ends the composition and sends nothing; the arrow sends,
// and Stop, which takes its place, is not the second tap of the same press.
func TestPhoneComposer(t *testing.T) {
	for _, w := range []float32{402, 360} {
		a, m := newAppOn(t, idle, "/session/a-backend", true)
		m.SetTurnTime(time.Minute)
		tt := window(t, a.PhoneView("/session/a-backend"), w, 874)
		tt.SetInsets(62, 0, 34, 0)
		frames(tt, 3)
		cp := pageStateOf(a).states["a-backend"].comp
		press(t, tt, "Send a message")
		before := len(detail(t, m, "a-backend").Items)
		tt.Compose("xian", 4)
		tt.Key(0, ui.KeyEnter)
		frames(tt, 2)
		if n := len(detail(t, m, "a-backend").Items); n != before {
			t.Fatalf("Enter while composing sent a message")
		}
		tt.Compose("", 0)
		cp.text.Set("")
		tt.Type("ab")
		a.Refresh()
		a.Reload("session:a-backend")
		frames(tt, 3)
		tt.Type("cd")
		frames(tt, 2)
		if got := cp.text.Peek(); got != "abcd" {
			t.Fatalf("the draft or the focus was lost: %q", got)
		}
		send, ok := button(tt, "Send")
		if !ok || send.H < nui.PhoneTap || send.X+send.W > w {
			t.Fatalf("Send: %v %v", send, ok)
		}
		cp.ats.Add(nui.NewAttachment("shot.png", pngBytes()))
		frames(tt, 3)
		send, _ = button(tt, "Send")
		tt.ClickAt(send.Center())
		tt.ClickAt(send.Center())
		frames(tt, 3)
		d := detail(t, m, "a-backend")
		if len(d.Items) == before || !turnRuns(d) {
			t.Errorf("two taps on Send: %d items were %d, runs %v", len(d.Items), before, turnRuns(d))
		}
	}
}

// The ⋯ has what the header and the strips have on a computer; its plan and
// Rename open sheets.
func TestPhoneMenu(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", true)
	tt := window(t, a.PhoneView("/session/a-lead"), 402, 874)
	frames(tt, 3)
	press(t, tt, "More")
	for _, s := range []string{"Side question", "Background · 2", "Plan 2/6", "Context 62%", "Find in conversation", "Rename…"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the ⋯: %q", s, menuTexts(tt))
		}
	}
	for _, x := range tt.Texts() {
		if len(x) > 8 && x[:8] == "Plan 2/6" {
			press(t, tt, x)
			break
		}
	}
	if !tt.HasText("Security review sign-off") {
		t.Errorf("no plan: %q", tt.Texts())
	}
	press(t, tt, "Close", "More", "Rename…")
	a.Refresh()
	frames(tt, 2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Boss")
	press(t, tt, "Save")
	if got := detail(t, m, "a-lead").Agent.Name; got != "Boss" {
		t.Errorf("renamed %q", got)
	}
}

// lookOnly is the sample as a Hub's this device may only look at.
type lookOnly struct{ *sample.Mock }

func (s lookOnly) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Source, cp.Hub.Perm = "hub", "view"
		w = &cp
	}
	return w, err
}

// A device that may only look has the approval and no answer to it, no
// composer, and a ⋯ of what only shows.
func TestPhoneLookOnly(t *testing.T) {
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { return lookOnly{m} }, "/session/a-backend", true)
	tt := window(t, a.PhoneView("/session/a-backend"), 402, 874)
	frames(tt, 3)
	if !tt.HasText("Edit internal/auth/passkey.go") {
		t.Errorf("the approval does not show: %q", tt.Texts())
	}
	for _, s := range []string{"Allow once", "Deny", "Always allow…", "Attach"} {
		if _, ok := button(tt, s); ok {
			t.Errorf("%q on a device that may only look", s)
		}
	}
	press(t, tt, "More")
	if !tt.HasText("Find in conversation") || tt.HasText("Rename…") {
		t.Errorf("its ⋯: %q", menuTexts(tt))
	}
}
