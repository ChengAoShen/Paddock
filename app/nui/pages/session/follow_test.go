package session

import (
	"testing"
	"time"

	"paddock/app/client"
)

// The end glides to an item that comes after a still moment, and shows at
// once those that come while a turn streams.
func TestFollowGlideOnlyAfterQuiet(t *testing.T) {
	st := &state{}
	t0 := time.Unix(1000, 0)
	items := []client.Item{{ID: "a", Text: "hi"}}
	if st.followGlide(items, t0) == nil {
		t.Fatal("the first item does not glide")
	}
	items = append(items, client.Item{ID: "b"})
	if st.followGlide(items, t0.Add(200*time.Millisecond)) != nil {
		t.Fatal("an item 200 ms after the last glides")
	}
	items[1].Text = "growing"
	if st.followGlide(items, t0.Add(400*time.Millisecond)) != nil {
		t.Fatal("the last item growing while streaming glides")
	}
	if st.followGlide(items, t0.Add(3*time.Second)) != nil {
		t.Fatal("a build with nothing new turned the glide back on mid-way")
	}
	items = append(items, client.Item{ID: "c"})
	if st.followGlide(items, t0.Add(5*time.Second)) == nil {
		t.Fatal("an item after a still moment does not glide")
	}
}
