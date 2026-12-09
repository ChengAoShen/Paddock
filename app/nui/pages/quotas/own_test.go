package quotas

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
)

// ownSample is the sample whose Claude account is the user's own Claude
// Code login, lately signed in as another person.
type ownSample struct {
	*client.Mock
	pooled []bool
	out    bool
}

func (s *ownSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Accounts = nil
	for _, a := range w.Accounts {
		if a.ID == "claude/max" {
			a.Label = "b@example.com"
			if s.out {
				continue
			}
		}
		cp.Accounts = append(cp.Accounts, a)
	}
	cp.OwnLogins = []client.OwnLogin{{Provider: "claude", Kind: "claude", Account: "claude/max", Label: "b@example.com",
		Pooled: !s.out, Was: "a@example.com", Changed: time.Now().Add(-time.Hour)}}
	return &cp, err
}

func (s *ownSample) SetOwnLoginPooled(ctx context.Context, kind string, pooled bool) error {
	s.pooled = append(s.pooled, pooled)
	s.out = !pooled
	return nil
}

// The own login is named on its card; who left the pool when it changed
// person is said; it is kept out from its menu and put back from the
// line that says it is out.
func TestOwnLogin(t *testing.T) {
	src := &ownSample{Mock: client.NewMock(false)}
	_, tt := joinedApp(t, src, "/quotas")
	if !tt.HasText("Your own Claude Code login") {
		t.Fatalf("no own chip: %q", tt.Texts())
	}
	if !tt.HasText("a@example.com left the pool. Your own Claude Code login is now b@example.com.") {
		t.Fatalf("no notice: %q", tt.Texts())
	}
	if ownChange(&client.Workspace{}, client.OwnLogin{Kind: "claude", Was: "a@x", Changed: time.Now()}) != "a@x left the pool: your own Claude Code login is signed out." {
		t.Fatal("signed-out wording")
	}
	w := &client.Workspace{Accounts: []client.Account{{Provider: "claude", Label: "a@x"}}}
	if ownChange(w, client.OwnLogin{Provider: "claude", Kind: "claude", Was: "a@x", Label: "b@x", Changed: time.Now()}) != "Your own Claude Code login changed from a@x to b@x." {
		t.Fatal("still-in-pool wording")
	}

	// Kept out (the card's menu sets it): a line says so, and puts it back.
	src = &ownSample{Mock: client.NewMock(false), out: true}
	_, tt = joinedApp(t, src, "/quotas")
	if !tt.HasText("Your own Claude Code login is kept out of the pool.") {
		t.Fatalf("no kept-out line: %q", tt.Texts())
	}
	if err := tt.Click("Put it in the pool"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n := len(src.pooled); n != 1 || !src.pooled[0] {
		t.Fatalf("set %v", src.pooled)
	}
}
