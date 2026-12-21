package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func u7Phone(t *testing.T, path string) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: path, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.PhoneView(path), 390, 844)
	for range 4 {
		tt.Frame()
	}
	return a, tt
}

// Me holds what the five tabs do not (SPEC §9): the resources, the
// deliverables and Settings; each row opens its page with a way back.
func TestPhoneMeHoldsTheRest(t *testing.T) {
	_, tt := u7Phone(t, "/me")
	for _, s := range []string{"Resources", "Quotas", "Agent programs", "Devices", "Extensions", "Reports", "Deliverables", "Settings"} {
		if !tt.HasText(nui.T(s)) {
			t.Errorf("no %q on Me: %q", s, tt.Texts())
		}
	}
	if err := tt.Click(nui.T("Quotas")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText(nui.T("Back")) {
		t.Errorf("Quotas under Me has no way back: %q", tt.Texts())
	}
}

// The phone's Board is a tab like the others (SPEC §3): the large title
// "Board", Filters and New beside it, the four views across the width;
// the sample workspace is in the filter sheet, not beside the title.
func TestPhoneBoardHead(t *testing.T) {
	a, tt := u7Phone(t, "/board")
	for _, s := range []string{"Board", "Teams", "Graph", "Timeline", "Columns"} {
		if !tt.HasText(nui.T(s)) && !tt.HasText(s) {
			t.Errorf("no %q on the phone board: %q", s, tt.Texts())
		}
	}
	if tt.HasText(nui.T("Team board")) {
		t.Error("the phone board still says Team board")
	}
	// The last segment's label sits in the right quarter: the switch spans
	// the width, its segments sharing it.
	if r, ok := tt.Find(nui.T("Columns")); !ok || r.X < 390*3/4-20 {
		t.Errorf("the view switch does not span the width: Columns at %+v", r)
	}
	if err := tt.Click(nui.T("Filters")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText(nui.T("Leave the sample")) || !tt.HasText(nui.T("All projects")) {
		t.Errorf("the filter sheet lacks projects or the sample: %q", tt.Texts())
	}
	_ = a
}

// The phone's Conversations are grouped as the computer's sidebar is
// (SPEC §9): project → task → member, the Secretary Bot pinned above.
func TestPhoneConversationsTree(t *testing.T) {
	a, _ := u7Phone(t, "/sessions")
	tt := ui.NewTester(a.PhoneView("/sessions"), 390, 1800)
	for range 4 {
		tt.Frame()
	}
	for _, s := range []string{"Secretary Bot", "Paddock", "Research", "Passkey sign-in for the web app", "Backend"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the phone's Conversations: %q", s, tt.Texts())
		}
	}
	proj, _ := tt.Find("Research")
	// The task's row in the tree (the Inbox above may name it too).
	var task ui.Rect
	for _, e := range tt.AccessAll() {
		if e.Name == "Make the quota tests pass" && e.Bounds.Y > proj.Y && (task.H == 0 || e.Bounds.Y < task.Y) {
			task = e.Bounds
		}
	}
	member, ok := tt.Find("Round 2")
	if !ok || !(proj.Y < task.Y && task.Y < member.Y) {
		t.Errorf("not project → task → member: %v %v %v", proj, task, member)
	}
}

// A short conversation on a phone keeps its line to type in at the foot
// of the screen: no wide empty band under it (owner 12-13 01:48 2(e)).
func TestPhoneConversationComposerAtFoot(t *testing.T) {
	_, tt := u7Phone(t, "/session/a-review")
	r, ok := tt.Find(nui.T("Send a message"))
	if !ok {
		t.Fatalf("no composer: %q", tt.Texts())
	}
	if r.Y < 844-160 {
		t.Errorf("the composer sits at %v of 844: an empty band under it", r.Y)
	}
}

// The plan's switch spans the phone's width, and the new plan's sheet
// keeps its choices inside it (owner 12-13 01:48 2(b)).
func TestPhonePlanFitsTheWidth(t *testing.T) {
	_, tt := u7Phone(t, "/plan")
	if r, ok := tt.Find(nui.T("Rules")); !ok || r.X < 390/2 {
		t.Errorf("the Calendar | Rules switch does not span the width: Rules at %+v", r)
	}
	if err := tt.Click(nui.T("New plan")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	for _, s := range []string{"When something happens", "One deadline"} {
		r, ok := tt.Find(nui.T(s))
		if !ok {
			t.Fatalf("no %q in the new plan's sheet: %q", s, tt.Texts())
		}
		if r.X+r.W > 390 {
			t.Errorf("%q runs out of the sheet: ends at %v", s, r.X+r.W)
		}
	}
}

// Every device opens on the Overview: Settings offers no start page.
func TestPhoneSettingsHasNoStartChoice(t *testing.T) {
	_, tt := u7Phone(t, "/settings?section=general")
	tt.SetSize(390, 2400)
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText(nui.T("Theme")) {
		t.Fatalf("not the general settings: %q", tt.Texts())
	}
	if tt.HasText("Use Overview as home page") || tt.HasText("把首页设为总览") {
		t.Error("Settings offers a start page choice")
	}
}
