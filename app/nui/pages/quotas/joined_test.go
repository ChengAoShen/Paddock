package quotas

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// joinedSample is the sample as another machine's Hub, seen with perm;
// adding a key is refused, when refuse.
type joinedSample struct {
	*sample.Mock
	perm   string
	refuse bool
	added  []string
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
	if h.refuse {
		return "", &client.RefusedError{Hub: "Mini", Code: "hub_only", Raw: "refused: only the Hub itself may PUT /paddock/providers"}
	}
	h.added = append(h.added, preset)
	return preset, nil
}

func joinedApp(t *testing.T, src client.Source, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, "en", start)
	return a, nuitest.Window(t, a.View, 1440, 1000)
}

// typeKey picks DeepSeek in the add sheet and types a key.
func typeKey(t *testing.T, tt *ui.Tester) {
	t.Helper()
	nuitest.Click(t, tt, "Choose a vendor", "DeepSeek", "API key")
	tt.Type("sk-test-123")
	nuitest.Settle(tt)
}

// clickIn clicks the button named exactly name.
func clickIn(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	b, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q: %q", name, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
	nuitest.Settle(tt)
}

// With full permission on the Hub, a joined machine sees the Hub's
// subscriptions as the Hub's and adds a key to them.
func TestJoinedFull(t *testing.T) {
	src := &joinedSample{Mock: sample.New(false), perm: "full"}
	a, tt := joinedApp(t, src, "/quotas")
	if !tt.HasText("Mini's pool, shared by every machine") || !tt.HasText("Add subscription") {
		t.Fatalf("%q", tt.Texts())
	}
	if tt.HasText("Managing subscriptions needs full permission on Mini") {
		t.Fatal("a full device told it lacks permission")
	}
	nuitest.Click(t, tt, "Add subscription")
	nuitest.Settle(tt)
	if !tt.HasText("Add a subscription or API key") {
		t.Fatalf("no sheet: %q", tt.Texts())
	}
	typeKey(t, tt)
	clickIn(t, tt, "Add")
	frameUntil(t, tt, func() bool { return a.Router.Location() == "/quotas" })
	if len(src.added) != 1 || src.added[0] != "deepseek" {
		t.Fatalf("added %v", src.added)
	}
}

// The Hub refuses: the sheet says so in plain words, not the Hub's.
func TestJoinedRefused(t *testing.T) {
	src := &joinedSample{Mock: sample.New(false), perm: "full", refuse: true}
	_, tt := joinedApp(t, src, "/quotas?add=1")
	typeKey(t, tt)
	clickIn(t, tt, "Add")
	want := "Mini does not allow this from another machine"
	frameUntil(t, tt, func() bool { return tt.HasText(want) })
	if !tt.HasText(want) || tt.HasText("refused: only the Hub itself") {
		t.Fatalf("%q", tt.Texts())
	}
}

// frameUntil draws frames until ok, for at most ten seconds: a fixed
// number of frames was too few on a loaded machine.
func frameUntil(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok() && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		nuitest.Settle(tt)
	}
}

// With less than full, the Hub's subscriptions show, with no way to
// change them and one line saying why.
func TestJoinedApprove(t *testing.T) {
	src := &joinedSample{Mock: sample.New(false), perm: "approve"}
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
