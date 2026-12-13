package quotas

import (
	"context"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/quotaview"
)

// ownSample is the sample whose Claude account is this machine's own
// Claude Code login, lately signed in as another person.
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

// In the pool, the own login is a card like any other, first in the list,
// marked as this machine's, with its switch on and the change of person
// on it; the switch takes it out. Out, its card is dimmed, says who is
// signed in there, and the switch puts it in.
func TestOwnLogin(t *testing.T) {
	src := &ownSample{Mock: client.NewMock(false)}
	a, tt := joinedApp(t, src, "/quotas")
	openDetail(a, tt, "claude/max") // the switch and the chips are in its popover
	for _, s := range []string{"Found on this machine", "This machine's Claude Code login", "In the pool", "Added through Paddock",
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
	a.Router.Replace("/quotas") // the popover closed: count the cards' lines
	accountsStateOf(a).detail = ""
	tt.Frame()
	tt.Frame()
	inPool := countQuotaLines(tt)
	openDetail(a, tt, "claude/max")
	texts := tt.Texts()
	if slices.Index(texts, "b@example.com") > slices.Index(texts, "ChatGPT Pro") {
		t.Fatal("the own login is not first")
	}
	if tt.HasText("Not in the pool") {
		t.Fatal("an own login in the pool said it is out")
	}
	if err := tt.Click("Put this machine's Claude Code login in the pool"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	src = &ownSample{Mock: client.NewMock(false), out: true}
	_, tt = joinedApp(t, src, "/quotas")
	for _, s := range []string{"b@example.com", "Not in the pool", "This machine's Claude Code login changed from a@example.com to b@example.com."} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if got := countQuotaLines(tt); got != inPool-2 {
		t.Fatalf("want the two quota lines removed with the account: had %d, now %d", inPool, got)
	}
	if err := tt.Click("Put this machine's Claude Code login in the pool"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n := len(src.pooled); n != 1 || !src.pooled[0] {
		t.Fatalf("set %v", src.pooled)
	}
}

// The sample shows the own logins of every kind found, in the pool and
// out; one put in joins the pool's accounts.
func TestOwnLoginsInSample(t *testing.T) {
	src := client.NewMock(false)
	_, tt := joinedApp(t, src, "/quotas")
	for _, s := range []string{"Found on this machine", "Added through Paddock", "me@gmail.com", "me@example.com",
		"Paddock cannot sign in to Antigravity itself: this login is the way to use it.",
		"This machine's Codex login changed from work@example.com to me@example.com."} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Put this machine's Antigravity login in the pool"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	w, _ := src.Workspace(context.Background())
	if !slices.ContainsFunc(w.Accounts, func(a client.Account) bool { return a.ID == "antigravity/own" && a.Own }) {
		t.Fatal("put in, not in the pool")
	}
}

// On a phone the list is one column and the switch is there.
func TestOwnLoginsOnPhone(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })

	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.PhoneView("/quotas"), 402, 2400)
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Found on this machine", "me@gmail.com", "Not in the pool"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if _, ok := tt.Find("Put this machine's Antigravity login in the pool"); !ok {
		t.Fatal("no switch on the phone")
	}
}

// Own logins kept out of the pool are no accounts of the pool: the
// summary counts the pool's only (the sample's 9, less the one taken out).
func TestOwnOutNotCounted(t *testing.T) {
	_, tt := joinedApp(t, &ownSample{Mock: client.NewMock(false), out: true}, "/quotas")
	texts := tt.Texts()
	i := slices.Index(texts, "Accounts")
	if i < 0 || texts[i-1] != "8" || texts[i+1] != "7" || texts[i+2] != "Available" {
		t.Fatalf("8 accounts, 7 of them available: %q", texts[:12])
	}
}

// On a phone Refresh is an icon of the head's size, as Add beside it: its
// icon was given the button's size (30), drawn as large as the title.
func TestRefreshOnPhoneIsSmall(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)

	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.PhoneView("/quotas"), 402, 874)
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("Refresh")
	if !ok {
		t.Fatalf("no Refresh: %q", tt.Texts())
	}
	if r.H > 32 || r.W > 32 {
		t.Errorf("Refresh is %vx%v", r.W, r.H)
	}
}

var pctOnly = regexp.MustCompile(`^[0-9]+%$`)

// accountsStateOf is the quotas page's state in a test.
func accountsStateOf(a *nui.App) *state {
	return nui.StateOf(a, "pages.quotas.accounts", func() *state { return &state{filter: "all"} })
}

// openDetail opens an account's details over the page, as clicking its
// card does.
func openDetail(a *nui.App, tt *ui.Tester, id string) {
	accountsStateOf(a).detail = id
	tt.Frame()
	tt.Frame()
}
