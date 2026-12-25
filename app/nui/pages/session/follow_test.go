package session

import (
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// The end glides to an item that comes after a still moment, and shows at
// once those that come while a turn streams.
func TestFollowGlideOnlyAfterQuiet(t *testing.T) {
	var items []client.Item
	for i := range 40 {
		items = append(items, client.Item{ID: string(rune('A' + i)), Kind: "user", Text: "one of many messages"})
	}
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy, d.Items, d.Agent.Status = false, append([]client.Item(nil), items...), client.StatusIdle
		}}
	}, "/session/a-docs", false)
	tt := win(t, a, 1440, 900)
	tt.Advance(3 * time.Second)
	list := showing(t, a, "a-docs").list
	add := func(id string) (gliding bool) {
		items = append(items, client.Item{ID: id, Kind: "user", Text: "one more"})
		a.Reload("session:a-docs")
		tt.Frame()
		tt.Advance(16 * time.Millisecond) // one shown at once is there by the next frame
		tt.Frame()
		r0, ok := tt.Find("one more")
		tt.Advance(100 * time.Millisecond)
		r1, _ := tt.Find("one more")
		if !ok || !list.AtEnd() {
			t.Fatalf("%s: the end is not followed", id)
		}
		return r0 != r1
	}
	if !add("x") {
		t.Error("an item after a still moment does not glide")
	}
	if add("y") {
		t.Error("an item right after another glides")
	}
	tt.Advance(3 * time.Second)
	if !add("z") {
		t.Error("an item after a still moment does not glide, once others came at once")
	}
}
