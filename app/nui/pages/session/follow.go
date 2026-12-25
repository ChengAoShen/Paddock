package session

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// glideQuiet is how long the conversation must have been still for its end
// to glide to what comes next.
const glideQuiet = time.Second

// atOnce is a glide over before it began: the list has no way back from
// gliding to showing its end at once.
var atOnce = ui.Animation{Duration: time.Nanosecond}

// follow has the list's end glide up to what was added (ui.Smooth) when the
// conversation had been still, and show it at once while a turn streams
// (items coming, or the last one growing, within glideQuiet of the change
// before). A glide that never ends asks for a frame at the display's rate
// for the whole turn: on a phone that was most of the CPU a streaming
// conversation took.
func (cv *convo) follow() {
	c := ui.Current()
	var last time.Time
	ui.Watch(func() int { return endSig(cv.tl.Get().items) }, func(_, _ int) {
		now := c.Now()
		if !last.IsZero() && now.Sub(last) < glideQuiet {
			cv.list.FollowAnimation(atOnce)
		} else {
			cv.list.FollowAnimation(ui.Smooth)
		}
		last = now
	})
}

// endSig tells the end of a conversation from what it was before.
func endSig(items []client.Item) int {
	sig := len(items) << 32
	if n := len(items); n > 0 {
		sig += len(items[n-1].Text) + len(items[n-1].ID)
	}
	return sig
}
