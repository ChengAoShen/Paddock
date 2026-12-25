//go:build !js

package pagetest

import (
	"context"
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
