package quotas

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// poolSample is the sample as the Hub "Mini" seen from a joined machine
// with perm, whose network has sign-ins on other machines: one in the
// pool already, one on two machines, a Claude Code one, a Copilot one.
type poolSample struct {
	*client.Mock
	perm     string
	mu       sync.Mutex
	imported []client.MachineSignIn
}

var (
	codexStudio  = client.MachineSignIn{Machine: "studio", Node: "studio", Kind: "codex", Account: "dev@example.com", Key: "k-dev", Copy: true}
	codexLaptop  = client.MachineSignIn{Machine: "laptop", Kind: "codex", Account: "dev@example.com", Key: "k-dev", Copy: true}
	pooledStudio = client.MachineSignIn{Machine: "studio", Node: "studio", Kind: "codex", Account: "pooled@example.com", Key: "k-pooled", Copy: true}
	claudeStudio = client.MachineSignIn{Machine: "studio", Node: "studio", Kind: "claude", Account: "max@example.com", Key: "k-claude"}
	copilotGPU   = client.MachineSignIn{Machine: "gpu", Node: "gpu", Kind: "copilot", Account: "octo", Key: "k-octo", Copy: true}
)

func (h *poolSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Source, cp.Hub.Name, cp.Hub.Perm = "hub", "Mini", h.perm
	cp.Accounts = append([]client.Account(nil), w.Accounts...)
	cp.Accounts = append(cp.Accounts,
		client.Account{ID: "codex/a1", Provider: "codex", Kind: "codex", Label: "pooled@example.com", Key: "k-pooled", Machine: "desk", Category: "subscription", Icon: "openai"})
	cp.SignIns = []client.MachineSignIn{codexStudio, codexLaptop, pooledStudio, claudeStudio, copilotGPU}
	h.mu.Lock()
	for _, s := range h.imported {
		cp.Accounts = append(cp.Accounts, client.Account{ID: s.Kind + "/" + s.Key, Provider: s.Kind, Kind: s.Kind, Label: s.Account,
			Key: s.Key, Machine: s.Machine, Category: "subscription"})
	}
	h.mu.Unlock()
	return &cp, err
}

func (h *poolSample) ImportSignIn(ctx context.Context, s client.MachineSignIn) (*client.PoolImport, error) {
	h.mu.Lock()
	h.imported = append(h.imported, s)
	h.mu.Unlock()
	return &client.PoolImport{Account: s.Account, Added: true}, nil
}

func (h *poolSample) RescanAccounts(context.Context) (int, bool, error) { return 0, false, nil }

func (h *poolSample) importedNow() []client.MachineSignIn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]client.MachineSignIn(nil), h.imported...)
}

// poolApp is joinedApp with what the person chose about the offers set
// before the first frame (so no toast asks, when quiet).
func poolApp(t *testing.T, src client.Source, start string, quiet bool) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	resetAdd()
	poolAsk.open, poolAsk.err, poolAsk.busy = false, "", false
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	if quiet {
		later := map[string]string{}
		for _, s := range []client.MachineSignIn{codexStudio, codexLaptop, pooledStudio, claudeStudio, copilotGPU} {
			later[s.ID()] = "later"
		}
		a.SavePref(poolPrefs, later)
	}
	tt := ui.NewTester(a.View, 1440, 2600) // the section is below the cards
	tt.Frame()
	tt.Frame()
	return a, tt
}

// The pool is the Hub's, said so; each signed-in account shows the
// machine it was signed in on; the sign-ins on other machines not in it
// are listed once each, and adding one asks first, then copies it.
func TestPoolSection(t *testing.T) {
	src := &poolSample{Mock: client.NewMock(false), perm: "full"}
	_, tt := poolApp(t, src, "/quotas", true)
	for _, want := range []string{"Mini's pool, shared by every machine", "On other machines, not in the pool",
		"dev@example.com", "ChatGPT · studio", "max@example.com", "Sign in on Mini", "octo", "GitHub Copilot · gpu", "desk"} {
		if !tt.HasText(want) {
			t.Errorf("no %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("These are Mini's subscriptions") {
		t.Error("the old heading")
	}
	if tt.HasText("ChatGPT · laptop") {
		t.Error("an account found on two machines is listed twice")
	}
	n := 0
	for _, l := range tt.Texts() {
		if l == "pooled@example.com" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("pooled@example.com shows %d times: once, as a card of the pool", n)
	}
	if tt.Click("Add to the pool") != nil {
		t.Fatalf("no Add to the pool: %q", tt.Texts())
	}
	tt.Frame()
	want := "Paddock copies studio's ChatGPT sign-in to Mini over the encrypted link. Agents on every machine can then use it."
	if !tt.HasText(want) {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	if len(src.importedNow()) != 0 {
		t.Fatal("copied before the confirmation")
	}
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && len(src.importedNow()) == 0; i++ {
		tt.Frame()
	}
	got := src.importedNow()
	if len(got) != 1 || got[0] != codexStudio {
		t.Fatalf("imported %+v", got)
	}
	for i := 0; i < 50 && !tt.HasText("Added dev@example.com to the pool"); i++ {
		tt.Frame()
	}
	tt.Frame() // the toast can show in the frame the dialog closes in
	if !tt.HasText("Added dev@example.com to the pool") || tt.HasText(want) {
		t.Fatalf("%q", tt.Texts())
	}
	if tt.HasText("ChatGPT · studio") {
		t.Fatal("the account added is still offered")
	}
}

// An account in the pool is not offered (pooled@example.com is a card,
// not a row of the section).
func TestPoolOffersNotPooled(t *testing.T) {
	src := &poolSample{Mock: client.NewMock(false), perm: "full"}
	w, _ := src.Workspace(context.Background())
	for _, s := range w.PoolOffers() {
		if s.Key == "k-pooled" {
			t.Fatal("a pooled account offered")
		}
	}
}

// A Claude Code sign-in cannot be copied: its button opens the Hub's
// sign-in, for Claude.
func TestPoolSignInOnHub(t *testing.T) {
	src := &poolSample{Mock: client.NewMock(false), perm: "full"}
	a, tt := poolApp(t, src, "/quotas", true)
	if err := tt.Click("Sign in on Mini"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Add a subscription or API key") ||
		tt.HasText("You sign in here and the account is kept on Mini") || tt.HasText("Sign in opens the sign-in page in your browser") || addForm.vendor != "claude" {
		t.Fatalf("%q", tt.Texts())
	}
	buttons := []string{}
	for _, label := range tt.Texts() {
		if label == "Sign in" || label == "Cancel" {
			buttons = append(buttons, label)
		}
	}
	// Texts includes the accessibility label and visible text for each button.
	if !slices.Equal(buttons, []string{"Sign in", "Sign in", "Cancel", "Cancel"}) {
		t.Fatalf("sign-in actions: %q", buttons)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.Router.Location() != "/quotas" || tt.HasText("Add a subscription or API key") {
		t.Fatalf("Cancel left %q: %q", a.Router.Location(), tt.Texts())
	}
}

// A toast asks once about a sign-in newly found: Not now is remembered,
// and the same sign-in is not asked about again.
func TestPoolToastNotNow(t *testing.T) {
	src := &poolSample{Mock: client.NewMock(false), perm: "full"}
	a, tt := poolApp(t, src, "/board", false)
	ask := "studio has a ChatGPT sign-in that is not in the pool. Add it?"
	if !tt.HasText(ask) {
		t.Fatalf("no toast: %q", tt.Texts())
	}
	if err := tt.Click("Not now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(ask) {
		t.Fatal("the toast stays")
	}
	m := map[string]string{}
	a.LoadPref(poolPrefs, &m)
	if m[codexStudio.ID()] != "later" {
		t.Fatalf("not remembered: %v", m)
	}
	for i := 0; i < 4; i++ {
		a.Refresh()
		tt.Frame()
		if tt.HasText(ask) {
			t.Fatal("asked again")
		}
		if err := tt.Click("Not now"); err != nil {
			break // the next ones were asked about, once each
		}
		tt.Frame()
	}
	if len(src.importedNow()) != 0 {
		t.Fatal("added without asking")
	}
}

// The toast's Add opens the confirmation on the Subscriptions page.
func TestPoolToastAdd(t *testing.T) {
	src := &poolSample{Mock: client.NewMock(false), perm: "full"}
	_, tt := poolApp(t, src, "/board", false)
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Paddock copies studio's ChatGPT sign-in to Mini over the encrypted link. Agents on every machine can then use it.") {
		t.Fatalf("%q", tt.Texts())
	}
	if len(src.importedNow()) != 0 {
		t.Fatal("added before the confirmation")
	}
}

// Without full permission the sign-ins show, with no way to add them and
// no toast.
func TestPoolApprove(t *testing.T) {
	src := &poolSample{Mock: client.NewMock(false), perm: "approve"}
	_, tt := poolApp(t, src, "/quotas", false)
	if !tt.HasText("On other machines, not in the pool") || !tt.HasText("dev@example.com") {
		t.Fatalf("%q", tt.Texts())
	}
	for _, s := range []string{"Add to the pool", "Sign in on Mini", "Not now"} {
		if tt.HasText(s) {
			t.Errorf("%q offered without full permission", s)
		}
	}
}
