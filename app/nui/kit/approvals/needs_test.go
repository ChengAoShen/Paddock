package approvals_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// hub is the sample as a Hub's workspace this device may do perm on.
type hub struct {
	*sample.Mock
	perm string
}

func (h hub) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Source, cp.Hub.Perm, cp.Hub.Online = "hub", h.perm, true
	return &cp, err
}

func phone(t *testing.T, perm string, w float32) (*nui.App, *sample.Mock, *ui.Tester) {
	t.Helper()
	m := sample.New(false)
	a, _ := nuitest.App(t, hub{m, perm}, "en", "/needs", nui.Platform{OS: "ios", Phone: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.PhoneView("/needs"), w, 1400)
	tt.SetInsets(62, 0, 34, 0)
	nuitest.Settle(tt)
	return a, m, tt
}

// tap opens the row of approval id.
func tap(t *testing.T, a *nui.App, tt *ui.Tester, id string) {
	t.Helper()
	for _, it := range a.Workspace().Attention {
		if it.ApprovalID == id {
			nuitest.Click(t, tt, it.Title)
			return
		}
	}
	t.Fatalf("no item for %s", id)
}

func button(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	n, ok := tt.AccessByRole(ui.RoleButton, name)
	return n, ok && n.Bounds.H > 0
}

func has(a *nui.App, id string) bool {
	for _, x := range waiting(a) {
		if x == id {
			return true
		}
	}
	return false
}

// A row opens the item on the sheet; answering it answers it alone, and the
// sheet stays on it until Next: the same tap, twice, does not reach the one
// after it.
func TestNeedsSheetAnswersOne(t *testing.T) {
	a, _, tt := phone(t, "full", 402)
	n := len(waiting(a))
	tap(t, a, tt, "ap-6")
	nuitest.Want(t, tt, "Dangerous", "rm -rf internal/auth/testdata/legacy", nui.T("Item {0} of {1}", 1, client.NeedsYouOf(a.Workspace())))
	if _, ok := button(tt, "Always allow…"); ok {
		t.Error("a dangerous request offers Always allow")
	}
	b, ok := button(tt, "Allow once")
	if !ok {
		t.Fatalf("no Allow once: %q", tt.Texts())
	}
	tt.ClickAt(b.Bounds.Center())
	tt.ClickAt(b.Bounds.Center())
	nuitest.Settle(tt)
	if got := len(waiting(a)); got != n-1 || has(a, "ap-6") {
		t.Fatalf("two taps in one place answered %d", n-got)
	}
	nuitest.Want(t, tt, "Answered")
	nuitest.Click(t, tt, "Next one")
	nuitest.Gone(t, tt, "Answered")
	if _, ok := button(tt, "Close"); !ok {
		t.Error("Next closed the sheet")
	}
}

// Answered on another device while its card shows, it leaves the sheet, and
// a tap already on its way answers nothing.
func TestNeedsSheetAnsweredElsewhere(t *testing.T) {
	a, m, tt := phone(t, "full", 402)
	tap(t, a, tt, "ap-1")
	b, ok := button(tt, "Allow once")
	if !ok {
		t.Fatal("no Allow once")
	}
	if err := m.Answer(context.Background(), "ap-1", "allow_once"); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	nuitest.Settle(tt)
	n := len(waiting(a))
	nuitest.Want(t, tt, "Dealt with elsewhere")
	tt.ClickAt(b.Bounds.Center())
	nuitest.Settle(tt)
	if got := len(waiting(a)); got != n {
		t.Fatalf("the late tap answered %d more", n-got)
	}
}

// Deny asks for a reason in the buttons' place, and Cancel comes back; a
// refresh keeps the sheet and what is written.
func TestNeedsSheetDeny(t *testing.T) {
	a, _, tt := phone(t, "full", 402)
	tap(t, a, tt, "ap-1")
	nuitest.Click(t, tt, "Deny")
	if _, ok := button(tt, "Allow once"); ok {
		t.Error("Allow once stays beside the reason")
	}
	nuitest.Click(t, tt, "Why, or what to do instead")
	tt.Type("use the lock file")
	a.Refresh()
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "use the lock file", "Deny and tell the agent")
	nuitest.Click(t, tt, "Cancel")
	if _, ok := button(tt, "Allow once"); !ok || !has(a, "ap-1") {
		t.Error("Cancel does not come back to the buttons")
	}
	nuitest.Click(t, tt, "Always allow…")
	nuitest.Click(t, tt, "This tool", "Always allow")
	if has(a, "ap-1") {
		t.Error("Always allow answered nothing")
	}
}

// A device that may only look sees what waits and no way to answer; one that
// may approve has the buttons.
func TestNeedsSheetByPermission(t *testing.T) {
	for perm, answers := range map[string]bool{"view": false, "approve": true} {
		a, _, tt := phone(t, perm, 402)
		tap(t, a, tt, "ap-1")
		for _, name := range []string{"Allow once", "Deny", "Always allow…"} {
			if _, ok := button(tt, name); ok != answers {
				t.Errorf("%s: %s shows: %v", perm, name, ok)
			}
		}
		if said := tt.HasText("This device can only view"); said == answers {
			t.Errorf("%s: says it can only view: %v", perm, said)
		}
	}
}

// A question is answered on the sheet, and an item with nothing to answer
// (an agent stopped by an error) has the way to its conversation.
func TestNeedsSheetOthers(t *testing.T) {
	a, _, tt := phone(t, "full", 360)
	tap(t, a, tt, "ap-8")
	nuitest.Want(t, tt, "Asked you a question")
	if b, ok := button(tt, "Send answers"); !ok || !b.Disabled {
		t.Errorf("answers can go before they are given: %+v", b)
	}
	for _, ap := range a.Workspace().Approvals {
		if ap.ID != "ap-8" {
			continue
		}
		for _, q := range ap.Questions {
			if len(q.Options) > 0 {
				nuitest.Click(t, tt, q.Options[0].Label)
			}
		}
	}
	nuitest.Click(t, tt, "Send answers")
	if has(a, "ap-8") {
		t.Error("the answers did not go")
	}
	nuitest.Click(t, tt, "Close")
	for _, it := range a.Workspace().Attention {
		if it.Kind == client.AttentionBlocked {
			nuitest.Click(t, tt, it.Detail, "Open conversation")
			nuitest.Want(t, tt, "/session "+it.SessionID)
			return
		}
	}
	t.Error("the sample has nothing stopped")
}

// Whatever is on the sheet, what a finger taps is at least 44 high and in
// the window, on the narrowest phone.
func TestNeedsSheetTargets(t *testing.T) {
	a, _, tt := phone(t, "full", 360)
	for _, ap := range a.Workspace().Approvals {
		tap(t, a, tt, ap.ID)
		for _, n := range tt.AccessAll() {
			if n.Role != ui.RoleButton && n.Role != ui.RoleRadio && n.Role != ui.RoleCheckBox || n.Bounds.H == 0 {
				continue
			}
			if b := n.Bounds; b.H < nui.PhoneTap || b.X < 0 || b.X+b.W > 360 {
				t.Errorf("%s (%s): %q is %v", ap.ID, ap.Kind, n.Name, b)
			}
		}
		nuitest.Click(t, tt, "Close")
	}
}
