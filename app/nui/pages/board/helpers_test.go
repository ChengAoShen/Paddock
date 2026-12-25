package board

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// boardAt opens src's window at start, w wide.
func boardAt(t *testing.T, src client.Source, lang, start string, w float32) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, lang, start)
	return a, nuitest.Window(t, a.View, w, 1600)
}

func boardAppAt(t *testing.T, lang, start string, w float32) (*nui.App, *sample.Mock, *ui.Tester) {
	t.Helper()
	m := sample.New(false)
	a, tt := boardAt(t, m, lang, start, w)
	return a, m, tt
}

func steps(tt *ui.Tester, n int) {
	for range n {
		tt.Advance(16 * time.Millisecond)
	}
}

func workspace(t *testing.T, m client.Source) *client.Workspace {
	t.Helper()
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func count(tt *ui.Tester, is func(string) bool) int {
	n := 0
	for _, s := range tt.Texts() {
		if is(s) {
			n++
		}
	}
	return n
}
