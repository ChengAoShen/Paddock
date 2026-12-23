package nui_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

type emptyOnlineSource struct {
	*sample.Mock
}

func (s *emptyOnlineSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err != nil {
		return nil, err
	}
	w.Source = "hub"
	w.Hub.Online = true
	w.Hub.Perm = "full"
	w.Tasks = nil
	w.Agents = nil
	w.Approvals = nil
	w.Attention = nil
	return w, nil
}

func TestPhoneOnboardingPasteLinkAndEmptyBoardGuidance(t *testing.T) {
	nui.SetLang("en")
	t.Run("phone onboarding paste link", func(t *testing.T) {
		b := nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, OS: "android", Sample: true})
		a := nui.New(b, nui.Options{Start: "/onboarding", Sync: true})
		t.Cleanup(a.Close)
		tt := ui.NewTester(a.PhoneView("/onboarding"), 393, 852)
		settle(tt)
		if err := tt.Click("Continue"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if !tt.HasText("Or paste a pairing link") {
			t.Fatalf("missing Android/phone paste-link option: %q", tt.Texts())
		}
		if err := tt.Click("Or paste a pairing link"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if !tt.HasText("Use camera instead") || !tt.HasText("Pair") {
			t.Fatalf("expected paste-link input and Pair button: %q", tt.Texts())
		}
	})

	t.Run("empty online board guidance", func(t *testing.T) {
		src := &emptyOnlineSource{Mock: sample.New(false)}
		b := nui.NewSourceBackend(src, nui.Platform{Phone: true, OS: "android"})
		a := nui.New(b, nui.Options{Start: "/board", Sync: true})
		t.Cleanup(a.Close)
		tt := ui.NewTester(a.PhoneView("/board"), 393, 852)
		settle(tt)
		// The Teams view is the conversations: their empty state.
		if !tt.HasText("No conversations yet") || !tt.HasText("Start agents in a project, or import past conversations") {
			t.Fatalf("missing empty board guidance: %q", tt.Texts())
		}
		if !tt.HasText("New") || !tt.HasText("Import external conversations") {
			t.Fatalf("missing empty board actions: %q", tt.Texts())
		}
	})
}
