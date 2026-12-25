package session

import (
	"context"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Items before the window the Hub keeps of a conversation are read a page
// at a time: as the person scrolls up to them, by a button, and for a
// search.

// olderRow is "Load earlier messages".
func (cv *convo) olderRow() {
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		nui.Btn(nui.T("Load earlier messages"), "restore", nui.BtnGhost, nui.BtnSm).Disabled(cv.st.loadingOlder).OnClick(cv.loadOlder)
	})
}

// olderAsNeeded reads the page before as the list's top comes in view.
func (cv *convo) olderAsNeeded(place *ui.ScrollState) {
	type at struct {
		top     bool
		older   bool
		loading bool
		n       int
	}
	ui.Watch(func() at {
		t := cv.tl.Get()
		y := place.Y()
		top := place.MaxY() >= 0 && y < 60
		if first, last := cv.list.Visible(); last == 0 || first > 0 {
			top = false
		}
		return at{top, t.older, cv.st.loadingOlder.Get(), len(cv.st.earlier.Get())}
	}, func(v, _ at) {
		if v.top && v.older && !v.loading {
			cv.loadOlder()
		}
	})
}

// loadOlder reads the items before the first one shown from the Hub, a page
// at a time.
func (cv *convo) loadOlder() {
	st, items := cv.st, cv.tl.Peek().all
	if st.loadingOlder.Peek() || len(items) == 0 {
		return
	}
	h, ok := cv.app.Backend().Source().(client.HistoryOps)
	if !ok {
		st.noMore.Set(true)
		return
	}
	st.loadingOlder.Set(true)
	id, before := cv.id, items[0].ID
	nui.Async(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		got, err := h.Older(ctx, id, before, 100)
		cancel()
		cv.app.Update(func() {
			st.loadingOlder.Set(false)
			if err != nil || len(got) == 0 {
				st.noMore.Set(true)
				return
			}
			st.earlier.Set(append(slices.Clip(got), st.earlier.Peek()...))
		})
	})
}
