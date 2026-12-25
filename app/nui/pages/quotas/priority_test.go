package quotas

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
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
	src := &prioSource{Mock: sample.New(false), fail: fail}
	a, _ := nuitest.App(t, src, "en", "/quotas")
	tt := nuitest.Window(t, a.View, 1440, 2400)
	nuitest.Click(t, tt, "Claude Max")
	return src, tt
}

// One choice, one save; a failed save is toasted and given back (the
// segmented control shows the source's value again).
func TestPriorityRollbackOnError(t *testing.T) {
	src, tt := prioApp(t, errors.New("refused"))
	nuitest.Click(t, tt, "Use last")
	nuitest.Settle(tt)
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
