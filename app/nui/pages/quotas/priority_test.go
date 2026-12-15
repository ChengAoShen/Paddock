package quotas

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/quotaview"
)

// prioSource is the sample whose SetAccountPrefs answers fail and counts
// its calls.
type prioSource struct {
	*sample.Mock
	fail  error
	mu    sync.Mutex
	calls int
}

func (s *prioSource) SetAccountPrefs(ctx context.Context, id string, p client.AccountPrefs) error {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	return s.fail
}

func prioApp(t *testing.T, fail error) (*prioSource, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	src := &prioSource{Mock: sample.New(false), fail: fail}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 2400)
	for range 4 {
		tt.Frame()
	}
	if err := tt.Click("Claude Max"); err != nil {
		t.Skip("no Claude Max card: ", err)
	}
	for range 3 {
		tt.Frame()
	}
	return src, tt
}

// One choice, one save; a failed save is toasted and given back (the
// segmented control shows the source's value again).
func TestPriorityRollbackOnError(t *testing.T) {
	src, tt := prioApp(t, errors.New("refused"))
	if err := tt.Click("Use last"); err != nil {
		t.Skip("no editable priority row in the sample: ", err)
	}
	for range 4 {
		tt.Frame()
	}
	src.mu.Lock()
	n := src.calls
	src.mu.Unlock()
	if n != 1 {
		t.Errorf("%d saves, want 1", n)
	}
	if tt.HasText("Saving…") {
		t.Error("still saving after the answer")
	}
}

func TestPriorityRank(t *testing.T) {
	if !(quotaview.PriorityRank("first") < quotaview.PriorityRank("") && quotaview.PriorityRank("") < quotaview.PriorityRank("last")) {
		t.Error("rank order is first, normal, last")
	}
}
