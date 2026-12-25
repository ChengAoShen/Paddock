//go:build !js

package pagetest

// These open a conversation.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A teammate's request its lead handles shows in the teammate's
// conversation as such, with Allow and Deny to step in: not "Answered".
func TestRoutedRequestInConversation(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/session/a-review")
	tt := ui.NewTester(a.View, 1440, 2400)
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("Coordinator is handling it") { // the lead, by its name
		t.Fatalf("no handling line in %q", tt.Texts())
	}
	if tt.HasText("Answered") {
		t.Fatal("a request the lead still handles reads as answered")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Allow"); !ok {
		t.Fatal("no Allow to step in")
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "routed-in-conversation-en.png"), tt.Image())
	}
}

// The conversation handed off reads as history: no composer, no Resume;
// one line says where the work went and opens it.
func TestHandedOffConversationOpensItsSuccessor(t *testing.T) {
	a, _, nid := handedOffApp(t, "/session/a-docs")
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	for _, s := range []string{"Resume", "Send a message", "Send"} {
		if tt.HasText(s) {
			t.Errorf("%q in a handed-off conversation: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Handed off to Claude Code: continue there"); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/"+nid {
		t.Errorf("path %q, want the successor %q", got, nid)
	}
}

// The conversation that took over opens the earlier one beside it, as a
// column: both are in view.
func TestHandedOverFromOpensBeside(t *testing.T) {
	a, _, nid := handedOffApp(t, "/session/a-docs")
	a.Router.Replace("/session/" + nid)
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	var line string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Handed over from ") {
			line = s
		}
	}
	if line == "" {
		t.Fatalf("no line to the earlier conversation: %q", tt.Texts())
	}
	if err := tt.Click(line); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	if got := a.Router.Path(); got != "/session/a-docs" {
		t.Fatalf("path %q, want the earlier conversation", got)
	}
	if !nui.SessionColumns(a) || !tt.HasText("Handed off to Claude Code: continue there") {
		t.Fatalf("the earlier conversation did not open beside: %q", tt.Texts())
	}
}

// Opening a session records it, which answers a finished turn.
func TestSessionOpenedAnswersAFinish(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/session/a-flaky")
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if inboxHas(a, "a-flaky") {
		t.Fatal("the session page showed, its finish is still unread")
	}
	if !inboxHas(a, "a-frontend") {
		t.Fatal("a question stays until it is answered")
	}
}

// On the phone a conversation shorter than the screen starts under its
// head: the Secretary's first line came under a band of nothing.
func TestPhoneConversationStartsAtTheTop(t *testing.T) {
	// The brief is shorter than the screen in Chinese, without the
	// sample's proposed plan card (which makes it longer).
	tt := phoneSample(t, "/session/"+sample.MockSecretaryID, "zh", func(m *sample.Mock) {
		if err := m.AnswerWith(context.Background(), client.AnswerInput{ID: "proposal-plan-pp-1", Decision: client.DecisionDismiss}); err != nil {
			t.Fatal(err)
		}
	})
	list, ok := tt.AccessByRole(ui.RoleList, nui.T("Conversation"))
	if !ok {
		list, ok = tt.AccessNamed(nui.T("Conversation"))
	}
	if !ok {
		t.Fatalf("no conversation")
	}
	first := float32(1e9)
	for _, e := range tt.AccessAll() {
		b := e.Bounds
		if (e.Role == ui.RoleText || e.Role == ui.RoleButton) && b.W > 0 && b.Y > list.Bounds.Y && b.Y < first && b.X >= list.Bounds.X {
			first = b.Y
		}
	}
	if gap := first - list.Bounds.Y; gap > 50 {
		t.Errorf("the first line is %.0f under the head (%v)", gap, list.Bounds)
	}
}

// On a phone, Conversations starts with one Secretary row: off, "Not on",
// opening Settings › Secretary Bot; on, an unread dot,
// opening its conversation.
func TestPhoneSecretaryRow(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/sessions")
	tt := ui.NewTester(a.PhoneView("/sessions"), 402, 874)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Not on") {
		t.Fatalf("no row: %q", tt.Texts())
	}
	if err := tt.Click("Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Turn Secretary Bot on") && !tt.HasText("Watches every team and tells you what needs you. Off, it uses no quota.") {
		t.Fatalf("not in Settings: %q", tt.Texts())
	}

	a2, b2 := newApp(t, "/sessions")
	mockOf(t, b2).SetSecretary(true)
	tt = ui.NewTester(a2.PhoneView("/sessions"), 402, 874)
	tt.Frame()
	tt.Frame()
	if tt.HasText("Not on") {
		t.Fatalf("on: %q", tt.Texts())
	}
	if _, ok := tt.Find("Unread"); !ok {
		t.Error("no unread dot")
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "native-secretary-phone.png"))
	}
	if err := tt.Click("Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("What is blocked right now?") {
		t.Fatalf("not in its conversation: %q", tt.Texts())
	}
	_ = b
}

// In the Secretary Bot's conversation its own calls are quiet lines, not
// cards; a click opens the calls.
func TestSecretaryQuietCalls(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/board?view=columns")
	m := mockOf(t, b)
	m.SetSecretary(true)
	tt := ui.NewTester(a.View, 1440, 2600)
	tt.Frame()
	a.Go("/session/" + sample.MockSecretaryID)
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"Checked the overview and what needs you · Left a suggestion", "Checked the overview and quotas · Sent a message to Security review"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q: %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"paddock · overview", "paddock · suggest", "paddock · send_message"} {
		if tt.HasText(gone) {
			t.Errorf("a card %q is shown", gone)
		}
	}
	if err := tt.Click("Checked the overview and quotas · Sent a message to Security review"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("paddock · quotas") || !tt.HasText("paddock · send_message") {
		t.Errorf("the steps are not shown: %q", tt.Texts())
	}
	a.SaveSettings(func(x *nui.Settings) { x.Language = "zh" })
	tt.Frame()
	tt.Frame()
	if !tt.HasText("查看了总览和需要你的事 · 留下了建议") {
		t.Errorf("zh: %q", tt.Texts())
	}
	nui.SetLang("en")
}

func TestSecretaryConversationApproval(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/session/"+sample.MockSecretaryID)
	m := mockOf(t, b)
	m.SetSecretary(true)
	m.SetSecretaryActionSample()
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	if !tt.HasText("Allow once") || !tt.HasText("Deny") {
		t.Fatalf("approval actions missing: %q", tt.Texts())
	}
	if err := tt.Click("Allow once"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	w, _ := m.Workspace(context.Background())
	for _, ap := range w.Approvals {
		if ap.ID == "ap-1" {
			t.Fatal("suggestion did not answer ap-1")
		}
	}
	if !tt.HasText("Suggestion approved") {
		t.Fatalf("approval result missing: %q", tt.Texts())
	}
}

func TestSecretaryConversationApprovalAnsweredElsewhere(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/session/"+sample.MockSecretaryID)
	m := mockOf(t, b)
	m.SetSecretary(true)
	m.SetSecretaryActionSample()
	if err := m.Answer(context.Background(), "ap-1", "reject_once"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	if !tt.HasText("Approvals already answered") || tt.HasText("Allow once") || tt.HasText("Deny") {
		t.Fatalf("already answered card: %q", tt.Texts())
	}
}

func TestSecretaryConversationApprovalPhoneTargets(t *testing.T) {
	tt := phoneSample(t, "/session/"+sample.MockSecretaryID, "zh", (*sample.Mock).SetSecretaryActionSample)
	for _, label := range []string{"Allow once", "Deny"} {
		el, ok := tt.AccessByRole(ui.RoleButton, nui.T(label))
		if !ok || el.Bounds.H < 44 || el.Bounds.W < 44 {
			t.Errorf("%q needs a 44 × 44 touch target: %+v, found %v", label, el.Bounds, ok)
		}
	}
}

// On a phone a reply is selected as in most apps: a long press chooses a
// word (no menu of Paddock's), the same finger moved on extends the
// selection, Select All takes that reply alone, and Copy under it copies
// the whole reply.
func TestPhoneReplySelects(t *testing.T) {
	m := sample.New(false)
	pl := nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"}
	b := nui.NewSourceBackend(m, pl)
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/session/a-backend", Sync: true})
	defer a.Close()
	tt := ui.NewTesterWith(a.PhoneView("/session/a-backend"), 390, 844, ui.TesterOptions{})
	for range 4 {
		tt.Frame()
	}
	reply := ""
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Handlers and the credential store") {
			reply = s
		}
	}
	r, ok := tt.Find(reply)
	if reply == "" || !ok {
		t.Fatalf("no reply on screen: %q", tt.Texts())
	}
	x, y := r.X+20, r.Y+10
	tt.FingerDown(ui.Point{X: x, Y: y})
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	if tt.Menu() != nil {
		t.Fatalf("a long press opened a menu: %q", tt.Menu())
	}
	tt.Key(ui.Cmd, ui.KeyC)
	word := tt.Clipboard()
	if word == "" || strings.Contains(word, " ") {
		t.Fatalf("a long press chose %q, want one word", word)
	}
	ex, ey := r.X+r.W-10, r.Y+r.H-10
	tt.FingerMove(ui.Point{X: ex, Y: ey})
	tt.Frame()
	tt.FingerUp(ui.Point{X: ex, Y: ey})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); len(got) <= len(word)+20 || !strings.HasPrefix(got, word) {
		t.Fatalf("held and moved: chose %q (the word was %q)", got, word)
	}
	// Select All: this reply, not the conversation.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); !strings.Contains(got, "Handlers and the credential store") || strings.Contains(got, "docs/auth.md") {
		t.Fatalf("Select All chose %q", got)
	}
	// Copy under the reply: the whole of it.
	tt.SetClipboard("")
	copies := 0
	for _, s := range tt.Texts() {
		if s == "Copy message" {
			copies++
		}
	}
	if copies == 0 || slices.Contains(tt.Texts(), "Fork from here") {
		t.Fatalf("copy buttons %d, texts %q", copies, tt.Texts())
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

func inboxHas(a *nui.App, id string) bool {
	return slices.ContainsFunc(a.Inbox(), func(i client.InboxItem) bool { return i.SessionID == id })
}
