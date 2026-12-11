package quotas

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// joinedSample is the sample as another machine's Hub, seen with perm;
// adding a key answers as a Hub from before devices could manage its
// pool, when old.
type joinedSample struct {
	*client.Mock
	perm  string
	old   bool
	added []string
}

func (h *joinedSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Source, cp.Hub.Name, cp.Hub.Perm = "hub", "Mini", h.perm
		w = &cp
	}
	return w, err
}

func (h *joinedSample) AddProvider(ctx context.Context, preset, plan, key string) (string, error) {
	if h.old {
		return "", &client.RefusedError{Hub: "Mini", Raw: `forbidden: device permission is "full"`, OldHub: true}
	}
	h.added = append(h.added, preset)
	return preset, nil
}

func joinedApp(t *testing.T, src client.Source, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })

	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	tt.Frame()
	return a, tt
}

// With full permission on the Hub, a joined machine sees the Hub's
// subscriptions as the Hub's and adds a key to them.
func TestJoinedFull(t *testing.T) {
	src := &joinedSample{Mock: client.NewMock(false), perm: "full"}
	a, tt := joinedApp(t, src, "/quotas")
	if !tt.HasText("Mini's pool, shared by every machine") || !tt.HasText("Add subscription") {
		t.Fatalf("%q", tt.Texts())
	}
	if tt.HasText("Managing subscriptions needs full permission on Mini") {
		t.Fatal("a full device told it lacks permission")
	}
	if err := tt.Click("Add subscription"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Add a subscription or API key") {
		t.Fatalf("no sheet: %q", tt.Texts())
	}
	pageStateOf(a).addForm.vendor = "deepseek"
	pageStateOf(a).addForm.key = "sk-test-123"
	presetsLoaded(a, t, tt)
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	// The key is sent on a goroutine; the form is cleared in the frame
	// that applies its answer.
	frameUntil(t, tt, func() bool { return pageStateOf(a).addForm.key == "" })
	if len(src.added) != 1 || src.added[0] != "deepseek" {
		t.Fatalf("added %v", src.added)
	}
	if pageStateOf(a).addForm.key != "" {
		t.Fatal("the key stays in the app once sent")
	}
}

// An older Hub refuses: the sheet says to update it, not the Hub's words.
func TestJoinedOldHub(t *testing.T) {
	src := &joinedSample{Mock: client.NewMock(false), perm: "full", old: true}
	a, tt := joinedApp(t, src, "/quotas?add=1")
	pageStateOf(a).addForm.vendor = "deepseek"
	pageStateOf(a).addForm.key = "sk-test-123"
	presetsLoaded(a, t, tt)
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	want := "Update Paddock on Mini to manage subscriptions from here; until then add them on that machine"
	frameUntil(t, tt, func() bool { return tt.HasText(want) })
	if !tt.HasText(want) || tt.HasText(`forbidden: device permission is "full"`) {
		t.Fatalf("%q", tt.Texts())
	}
}

// frameUntil draws frames until ok, for at most ten seconds: a fixed
// number of frames was too few on a loaded machine.
func frameUntil(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok() && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		tt.Frame()
	}
}

// With less than full, the Hub's subscriptions show, with no way to
// change them and one line saying why.
func TestJoinedApprove(t *testing.T) {
	src := &joinedSample{Mock: client.NewMock(false), perm: "approve"}
	_, tt := joinedApp(t, src, "/quotas?add=1")
	if !tt.HasText("Mini's pool, shared by every machine") || !tt.HasText("Managing subscriptions needs full permission on Mini") {
		t.Fatalf("%q", tt.Texts())
	}
	for _, s := range []string{"Add subscription", "Add a subscription or API key", "Account order"} {
		if tt.HasText(s) || tt.Click(s) == nil {
			t.Errorf("%q offered without full permission", s)
		}
	}
	if !tt.HasText("ChatGPT Pro") {
		t.Fatalf("the accounts are not shown: %q", tt.Texts())
	}
}
