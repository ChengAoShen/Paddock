package quotas

import (
	"context"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/app/nui/quotaview"
)

// ownSample is the sample whose Claude account is this machine's own
// Claude Code login, lately signed in as another person.
type ownSample struct {
	*sample.Mock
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

// In the pool, the own login is a row like any other ("Own login"),
// first of its vendor's, with its switch on and the change of person on
// it; the switch takes it out. Out, its row is dimmed, says who is signed
// in there, and the switch puts it in.
func TestOwnLogin(t *testing.T) {
	src := &ownSample{Mock: sample.New(false)}
	_, tt := joinedApp(t, src, "/quotas")
	openDetail(t, tt, "b@example.com") // the switch and the chips are in its popover
	for _, s := range []string{"Found on this machine", "This machine's Claude Code login", "In the pool",
		"a@example.com left the pool. This machine's Claude Code login is now b@example.com.", "19% left"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	countQuotaLines := func(tt *ui.Tester) int {
		count := 0
		for _, text := range tt.Texts() {
			if pctOnly.MatchString(text) { // a card's window: "19%"
				count++
			}
		}
		return count
	}
	tt.Key(0, ui.KeyEscape) // the popover closed: count the cards' lines
	nuitest.Settle(tt)
	inPool := countQuotaLines(tt)
	openDetail(t, tt, "b@example.com")
	texts := tt.Texts()
	if slices.Index(texts, "b@example.com") > slices.Index(texts, "ChatGPT Pro") {
		t.Fatal("the own login is not first")
	}
	if tt.HasText("Not in the pool") {
		t.Fatal("an own login in the pool said it is out")
	}
	nuitest.Click(t, tt, "Put this machine's Claude Code login in the pool")
	nuitest.Settle(tt)
	if n := len(src.pooled); n != 1 || src.pooled[0] {
		t.Fatalf("set %v", src.pooled)
	}

	if quotaview.OwnChange(&client.Workspace{}, client.OwnLogin{Kind: "claude", Was: "a@x", Pooled: true, Changed: time.Now()}) != "a@x left the pool: this machine's Claude Code login is signed out." {
		t.Fatal("signed-out wording")
	}
	w := &client.Workspace{Accounts: []client.Account{{Provider: "claude", Label: "a@x"}}}
	if quotaview.OwnChange(w, client.OwnLogin{Provider: "claude", Kind: "claude", Was: "a@x", Label: "b@x", Pooled: true, Changed: time.Now()}) != "This machine's Claude Code login changed from a@x to b@x." {
		t.Fatal("still-in-pool wording")
	}
	if quotaview.OwnChange(w, client.OwnLogin{Kind: "grok", Was: "a@x", Label: "b@x", Changed: time.Now()}) != "This machine's Grok Build login changed from a@x to b@x." {
		t.Fatal("kept-out wording")
	}

	// Kept out: dimmed, who is there, and the switch puts it in.
	src = &ownSample{Mock: sample.New(false), out: true}
	_, tt = joinedApp(t, src, "/quotas")
	for _, s := range []string{"b@example.com", "This machine's Claude Code login changed from a@example.com to b@example.com."} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if got := countQuotaLines(tt); got != inPool-2 {
		t.Fatalf("want the two quota lines removed with the account: had %d, now %d", inPool, got)
	}
	nuitest.Click(t, tt, "Put this machine's Claude Code login in the pool")
	nuitest.Settle(tt)
	if n := len(src.pooled); n != 1 || !src.pooled[0] {
		t.Fatalf("set %v", src.pooled)
	}
}

// The sample shows the own logins of every kind found, in the pool and
// out; one put in joins the pool's accounts.
func TestOwnLoginsInSample(t *testing.T) {
	src := sample.New(false)
	_, tt := joinedApp(t, src, "/quotas")
	for _, s := range []string{"Found on this machine", "me@gmail.com", "me@example.com",
		"Paddock cannot sign in to Antigravity itself: this login is the way to use it.",
		"This machine's Codex login changed from work@example.com to me@example.com."} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	nuitest.Click(t, tt, "Put this machine's Antigravity login in the pool")
	nuitest.Settle(tt)
	w, _ := src.Workspace(context.Background())
	if !slices.ContainsFunc(w.Accounts, func(a client.Account) bool { return a.ID == "antigravity/own" && a.Own }) {
		t.Fatal("put in, not in the pool")
	}
}

// On a phone the list is one column and the switch is there.
func TestOwnLoginsOnPhone(t *testing.T) {
	tt := phoneApp(t, 2400)
	for _, s := range []string{"Found on this machine", "me@gmail.com"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if _, ok := tt.Find("Put this machine's Antigravity login in the pool"); !ok {
		t.Fatal("no switch on the phone")
	}
}

// Own logins kept out of the pool are no accounts of the pool: the
// summary counts the pool's only (the sample's 10, less the one taken out).
func TestOwnOutNotCounted(t *testing.T) {
	_, tt := joinedApp(t, &ownSample{Mock: sample.New(false), out: true}, "/quotas")
	texts := tt.Texts()
	i := slices.Index(texts, "Accounts")
	if i < 0 || texts[i-1] != "9" || texts[i+1] != "8" || texts[i+2] != "Available" {
		t.Fatalf("9 accounts, 8 of them available: %q", texts[:12])
	}
}

// On a phone Refresh is an icon of the head's size, as Add beside it: its
// icon was given the button's size (30), drawn as large as the title.
func TestRefreshOnPhoneIsSmall(t *testing.T) {
	tt := phoneApp(t, 874)
	r, ok := tt.Find("Refresh")
	if !ok {
		t.Fatalf("no Refresh: %q", tt.Texts())
	}
	if r.H > 32 || r.W > 32 {
		t.Errorf("Refresh is %vx%v", r.W, r.H)
	}
}

var pctOnly = regexp.MustCompile(`^[0-9]+%$`)

func phoneApp(t *testing.T, h float32) *ui.Tester {
	t.Helper()
	a, _ := nuitest.App(t, sample.New(false), "en", "/quotas", nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	return nuitest.Window(t, a.PhoneView("/quotas"), 402, h)
}

// openDetail opens the details of the account named title, as clicking its
// card does.
func openDetail(t *testing.T, tt *ui.Tester, title string) {
	t.Helper()
	nuitest.Click(t, tt, title)
}
