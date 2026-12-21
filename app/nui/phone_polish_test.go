package nui_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// phoneSample opens path, in lang, in the phone's view of the sample (the Secretary
// on), 402 × 874.
func phoneSample(t *testing.T, path, lang string, setup ...func(*sample.Mock)) *ui.Tester {
	t.Helper()
	nui.SetLang(lang)
	client.SetLanguage(lang, lang != "zh")
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	m := sample.New(false)
	m.SetSecretary(true)
	for _, fn := range setup {
		fn(m)
	}
	b := nui.NewSourceBackend(m, nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: path, Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTesterWith(a.PhoneView(path), 402, 874, ui.TesterOptions{})
	for range 6 {
		tt.Frame()
	}
	return tt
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
	more, ok := tt.Access(nui.T("More"))
	if !ok {
		t.Fatalf("no head: %q", tt.Texts())
	}
	list, ok := tt.AccessByRole(ui.RoleList, nui.T("Conversation"))
	if !ok {
		list, ok = tt.Access(nui.T("Conversation"))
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
	if gap := first - (more.Bounds.Y + more.Bounds.H); gap > 50 {
		t.Errorf("the first line is %.0f under the head (%v, list %v)", gap, more.Bounds, list.Bounds)
	}
}

// Folded, the phone Inbox's approvals show three cards whole, none cut
// under "Show all".
func TestPhoneApprovalsFoldWhole(t *testing.T) {
	tt := phoneSample(t, "/sessions", "en")
	n := 0
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == nui.T("Deny") {
			n++
		}
	}
	if n != 3 {
		t.Errorf("%d cards folded, want 3", n)
	}
	if !tt.HasText(nui.T("Show all {0}", 12)) { // 8 requests and the Secretary's 4 proposals (a team among them), as a Hub lists them
		t.Errorf("no Show all: %q", tt.Texts())
	}
}
