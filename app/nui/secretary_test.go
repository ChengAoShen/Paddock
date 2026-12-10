package nui_test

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
	"paddock/app/nui"
)

func mockOf(t *testing.T, b *nui.SourceBackend) *client.Mock {
	t.Helper()
	m, ok := b.Source().(*client.Mock)
	if !ok {
		t.Fatal("not the sample")
	}
	return m
}

func secretaryOf(t *testing.T, b *nui.SourceBackend) *client.Secretary {
	t.Helper()
	w, _ := b.Source().Workspace(context.Background())
	if w.Secretary == nil {
		t.Fatal("no secretary")
	}
	return w.Secretary
}

// Off (the default), the board's panel still opens on Approvals; the
// secretary is the first tab and leads to
// Settings › Secretary, where it is turned on.
func TestSecretaryOffEntry(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/board?view=columns")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("npm install @simplewebauthn/browser@13") {
		t.Fatalf("the panel is not on Approvals: %q", tt.Texts())
	}
	if r, ok := tt.Find("Secretary Bot"); !ok || r.H != 26 || r.W <= 30 || !slices.Contains(tt.Texts(), "Secretary") {
		t.Fatalf("no labeled 26px secretary entry: %+v %v, %q", r, ok, tt.Texts())
	}
	if err := tt.Click("Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.Router.Path() != "/settings" || !tt.HasText("Watches every team and tells you what needs you. Off, it uses no quota.") {
		t.Fatalf("not in Settings › Secretary: %s %q", a.Router.Path(), tt.Texts())
	}
	if tt.HasText("What it may do") {
		t.Fatal("its settings show while off")
	}
	if err := tt.Click("Turn Secretary Bot on"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if s := secretaryOf(t, b); !s.Enabled || s.Session == "" || s.Lang != "en" {
		t.Fatalf("not on: %+v", s)
	}
	for _, want := range []string{"What it may do", "Advise only", "Brief me", "Agent program", "Reset conversation"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in Settings › Secretary", want)
		}
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "native-secretary-settings.png"))
	}
	if err := tt.Click("Let it stop and resume agents"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s := secretaryOf(t, b); !s.Control || !s.Enabled {
		t.Fatalf("toggle not saved: %+v", s)
	}
}

func TestSecretaryEntryResponsive(t *testing.T) {
	for _, tc := range []struct {
		name, lang, label string
		width             int
		labeled           bool
	}{
		{"english", "en", "Secretary", 1440, true},
		{"chinese", "zh", "秘书", 1440, true},
		{"compact", "en", "Secretary", 1300, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, "/board?view=columns")
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			t.Cleanup(func() { nui.SetLang("en") })
			tt := ui.NewTester(a.View, tc.width, 900)
			tt.Frame()
			tt.Frame()
			r, ok := tt.Find(nui.T("Secretary Bot"))
			if !ok || r.H != 26 || (r.W > 30) != tc.labeled || slices.Contains(tt.Texts(), tc.label) != tc.labeled {
				t.Fatalf("secretary entry at width %d: %+v %v, %q", tc.width, r, ok, tt.Texts())
			}
			if dir := os.Getenv("NUI_SHOTS"); dir != "" && tc.labeled {
				tt.Move(r.X+r.W-6, r.Y+r.H/2)
				tt.Frame()
				shot(t, tt, filepath.Join(dir, "native-secretary-entry-"+tc.lang+".png"))
			}
		})
	}
}

// On: the tab, first, is not the default; it shows what the secretary
// last said and the rule it proposes. Send stays on the board, and Open
// shows its conversation without worktree tools. An approval shows
// the secretary's suggestion, and Take it answers so.
func TestSecretaryTab(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/board?view=columns")
	m := mockOf(t, b)
	m.SetSecretary(true)
	tt := ui.NewTester(a.View, 1440, 2600)
	tt.Frame()
	tt.Frame()
	// The board's state outlives the test: leave the Approvals tab on.
	t.Cleanup(func() { a.Go("/board"); tt.Frame(); _ = tt.Click("Approvals"); tt.Frame() })
	if !tt.HasText("Secretary Bot") || !tt.HasText("npm install @simplewebauthn/browser@13") {
		t.Fatalf("tabs: %q", tt.Texts())
	}
	// The suggestion on the approval, and Take it.
	var line string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Secretary Bot suggests: allow") {
			line = s
		}
	}
	if !strings.Contains(line, "The plan pins this version") || !tt.HasText("Secretary Bot suggests: deny — It deletes fixtures") {
		t.Fatalf("no suggestion lines: %q", tt.Texts())
	}
	before, _ := b.Source().Workspace(context.Background())
	if err := tt.Click("Take it"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	w, _ := b.Source().Workspace(context.Background())
	if len(w.Approvals) != len(before.Approvals)-1 {
		t.Fatal("Take it did not answer")
	}
	for _, ap := range w.Approvals {
		if ap.Suggestion != nil && ap.ID != "ap-1" && ap.ID != "ap-6" {
			t.Fatalf("a suggestion on %s", ap.ID)
		}
	}

	if err := tt.Click("Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Two agents are blocked:") || !tt.HasText("Secretary Bot proposes a rule") || !tt.HasText("Always allow go test ./... in this repo?") {
		t.Fatalf("the tab: %q", tt.Texts())
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "native-secretary-tab.png"))
	}
	if s := secretaryOf(t, b); s.Unread != 0 {
		t.Errorf("shown, still unread: %d", s.Unread)
	}
	if err := tt.Click("Add the rule"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s := secretaryOf(t, b); len(s.Proposals) != 0 {
		t.Fatal("the proposal stays")
	}
	rules, _ := m.Rules(context.Background())
	if rules[len(rules)-1].Pattern != "go test ./..." {
		t.Fatalf("no rule: %+v", rules[len(rules)-1])
	}

	if err := tt.Click("Message Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	const message = "What's going on?"
	tt.Type(message)
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/board" {
		t.Fatalf("Send took the board to %s", got)
	}
	checkSentOnce := func(message string) {
		t.Helper()
		detail, err := m.Session(context.Background(), client.MockSecretaryID)
		if err != nil {
			t.Fatal(err)
		}
		sent := 0
		for _, item := range detail.Items {
			if item.Kind == "user" && item.Text == message {
				sent++
			}
		}
		for _, queued := range detail.Queue {
			if queued.Text == message {
				sent++
			}
		}
		if sent != 1 {
			t.Fatalf("sent %q %d times, want 1", message, sent)
		}
	}
	checkSentOnce(message)
	for deadline := time.Now().Add(5 * time.Second); !tt.HasText("Status: the passkey team is halfway") && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	if got := a.Router.Path(); got != "/board" || !tt.HasText("Status: the passkey team is halfway") {
		t.Fatalf("no reply on the board at %s: %q", got, tt.Texts())
	}
	if err := tt.Click("Message Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	const enterMessage = "What needs approval?"
	tt.Type(enterMessage)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	checkSentOnce(enterMessage)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	checkSentOnce(enterMessage)
	if got := a.Router.Path(); got != "/board" {
		t.Fatalf("Enter took the board to %s", got)
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.Router.Path() != "/session/"+client.MockSecretaryID {
		t.Fatalf("not in its conversation: %s", a.Router.Path())
	}
	for _, gone := range []string{"Split", "Changes", "Agent tree"} {
		if _, ok := tt.Find(gone); ok {
			t.Errorf("the secretary's page has %q", gone)
		}
	}
	if !tt.HasText("Paddock: what newly needs you") {
		t.Errorf("the brief is not folded: %q", tt.Texts())
	}
}

// On a phone, the board starts with one Secretary row: off, "Not set up",
// opening Settings › Secretary; on, its last line and an unread dot,
// opening its conversation.
func TestPhoneSecretaryRow(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/board")
	tt := ui.NewTester(a.PhoneView("/board"), 402, 874)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Not set up") {
		t.Fatalf("no row: %q", tt.Texts())
	}
	row, _ := tt.Find("Secretary Bot")
	appr, ok := tt.Find("npm install @simplewebauthn/browser@13")
	if ok && appr.Y < row.Y {
		t.Error("the row is not above the approvals")
	}
	if err := tt.Click("Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Turn Secretary Bot on") && !tt.HasText("Watches every team and tells you what needs you. Off, it uses no quota.") {
		t.Fatalf("not in Settings: %q", tt.Texts())
	}

	a2, b2 := newApp(t, "/board")
	mockOf(t, b2).SetSecretary(true)
	tt = ui.NewTester(a2.PhoneView("/board"), 402, 874)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Two agents are blocked") || tt.HasText("Not set up") {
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
	a.Go("/session/" + client.MockSecretaryID)
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"Checked the overview and approvals · Left a suggestion", "Checked the overview and messages · Sent a message to Security review"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q: %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"paddock · overview", "paddock · suggest", "paddock · send_message"} {
		if tt.HasText(gone) {
			t.Errorf("a card %q is shown", gone)
		}
	}
	if err := tt.Click("Checked the overview and messages · Sent a message to Security review"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("paddock · read_messages") || !tt.HasText("paddock · send_message") {
		t.Errorf("the steps are not shown: %q", tt.Texts())
	}
	nui.SetLang("zh")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("查看了总览和审批 · 留下了建议") {
		t.Errorf("zh: %q", tt.Texts())
	}
	nui.SetLang("en")
}

func TestSecretaryConversationApproval(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/session/"+client.MockSecretaryID)
	m := mockOf(t, b)
	m.SetSecretary(true)
	m.SetSecretaryActionSample()
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	if !tt.HasText("Approve once") || !tt.HasText("Deny") {
		t.Fatalf("approval actions missing: %q", tt.Texts())
	}
	if err := tt.Click("Approve once"); err != nil {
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
	a, b := newApp(t, "/session/"+client.MockSecretaryID)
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
	if !tt.HasText("Approvals already answered") || tt.HasText("Approve once") || tt.HasText("Deny") {
		t.Fatalf("already answered card: %q", tt.Texts())
	}
}

func TestSecretaryConversationApprovalPhoneTargets(t *testing.T) {
	tt := phoneSample(t, "/session/"+client.MockSecretaryID, "zh", (*client.Mock).SetSecretaryActionSample)
	for _, label := range []string{"Approve once", "Deny"} {
		el, ok := tt.AccessByRole(ui.RoleButton, nui.T(label))
		if !ok || el.Bounds.H < 44 || el.Bounds.W < 44 {
			t.Errorf("%q needs a 44 × 44 touch target: %+v, found %v", label, el.Bounds, ok)
		}
	}
}
