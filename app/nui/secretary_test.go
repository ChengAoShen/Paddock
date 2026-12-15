package nui_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func mockOf(t *testing.T, b *nui.SourceBackend) *sample.Mock {
	t.Helper()
	m, ok := b.Source().(*sample.Mock)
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

// The board's right panel has no Secretary Bot tab (SPEC §3): it opens on
// Approvals, on or off. An approval still shows the secretary's suggestion,
// and Take it answers so.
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
	if !tt.HasText("npm install @simplewebauthn/browser@13") {
		t.Fatalf("the panel is not on Approvals: %q", tt.Texts())
	}
	if slices.Contains(tt.Texts(), "Bot") || tt.HasText("Message Secretary Bot") {
		t.Fatalf("the board still has a Secretary Bot tab: %q", tt.Texts())
	}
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
}

// On a phone, Conversations starts with one Secretary row: off, "Not on",
// opening Settings › Secretary Bot; on, its last line and an unread dot,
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

	a2, b2 := newApp(t, "/sessions")
	mockOf(t, b2).SetSecretary(true)
	tt = ui.NewTester(a2.PhoneView("/sessions"), 402, 874)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Two agents are blocked") || tt.HasText("Not on") {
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
	a, b := newApp(t, "/session/"+sample.MockSecretaryID)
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
	if !tt.HasText("Approvals already answered") || tt.HasText("Approve once") || tt.HasText("Deny") {
		t.Fatalf("already answered card: %q", tt.Texts())
	}
}

func TestSecretaryConversationApprovalPhoneTargets(t *testing.T) {
	tt := phoneSample(t, "/session/"+sample.MockSecretaryID, "zh", (*sample.Mock).SetSecretaryActionSample)
	for _, label := range []string{"Approve once", "Deny"} {
		el, ok := tt.AccessByRole(ui.RoleButton, nui.T(label))
		if !ok || el.Bounds.H < 44 || el.Bounds.W < 44 {
			t.Errorf("%q needs a 44 × 44 touch target: %+v, found %v", label, el.Bounds, ok)
		}
	}
}

// approveOnly is the sample as a phone paired with approve rights sees it.
type approveOnly struct{ *sample.Mock }

func (s approveOnly) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		w.Hub.Perm = "approve"
	}
	return w, err
}

// A phone that may only approve cannot turn the Bot on: its row says the
// Hub's computer does, and a tap stays put (it used to land on Settings'
// General, as if the row did nothing).
func TestPhoneSecretaryRowApproveOnly(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(approveOnly{sample.New(false)}, nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/sessions", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.PhoneView("/sessions"), 402, 874)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Not on · turned on from the Hub's computer") {
		t.Fatalf("no row: %q", tt.Texts())
	}
	if err := tt.Click("Secretary Bot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if tt.HasText("Turn Secretary Bot on") || tt.HasText("Appearance") {
		t.Fatalf("went to Settings: %q", tt.Texts())
	}
}
