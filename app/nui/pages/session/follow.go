package session

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// glideQuiet is how long the conversation must have been still for its
// end to glide to what comes next.
const glideQuiet = time.Second

// followGlide is the list's FollowAnimation: the end glides up to what
// was added (ui.Smooth) when the conversation had been still, and shows
// it at once while a turn streams (items coming, or the last one growing,
// within glideQuiet of the change before). A glide that never ends asks
// for a frame at the display's rate for the whole turn: on a phone that
// was most of the CPU a streaming conversation took.
func (st *state) followGlide(items []client.Item, now time.Time) *ui.Animation {
	sig := len(items) << 32
	if n := len(items); n > 0 {
		sig += len(items[n-1].Text) + len(items[n-1].ID)
	}
	if sig != st.followSig {
		busy := !st.followAt.IsZero() && now.Sub(st.followAt) < glideQuiet
		st.followSig, st.followAt = sig, now
		if busy {
			st.followBusy = true
			return nil
		}
		st.followBusy = false
		return &ui.Smooth
	}
	if st.followBusy {
		return nil
	}
	return &ui.Smooth
}
