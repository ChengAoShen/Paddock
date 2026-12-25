package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/kit"
)

// The viewer opened on one message's image pages through every image of
// the conversation: the person's attachments and the tools' images of
// other messages, each picture once.
func TestViewerSetSpansMessages(t *testing.T) {
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		items := []client.Item{
			{ID: "u1", Kind: "user", Text: "look", Images: []client.Attachment{{Hash: "one", URL: "att:d-shot"}}},
			{ID: "g1", Kind: "agent", Text: "Looking."},
			imageRead("r1", "mock.png", client.Attachment{Hash: "two", URL: "att:mock-design"}),
			{ID: "g2", Kind: "agent", Text: "And another."},
			{ID: "u2", Kind: "user", Text: "and this", Images: []client.Attachment{
				{Hash: "three", URL: "att:d-pricing"}, {Hash: "one", URL: "att:d-shot"}}},
		}
		return with{m, func(d *client.SessionDetail) { d.Busy, d.Items = false, items }}
	}, "/session/a-frontend", false)
	tt := window(t, a.View, 1440, 900)
	frames(tt, 4)
	st := pageStateOf(a).states["a-frontend"]
	st.openImage("att:d-pricing")
	frames(tt, 3)
	want := []string{"att:d-shot", "att:mock-design", "att:d-pricing"}
	cv := showing(t, a, "a-frontend")
	set := conversationImages(cv.p, cv.tl.Peek().all, a.Workspace()).items
	if len(set) != len(want) {
		t.Fatalf("set %v, want %v", set, want)
	}
	for i, r := range want {
		if set[i].Ref != r {
			t.Fatalf("set[%d] = %s, want %s", i, set[i].Ref, r)
		}
	}
	if !tt.HasText("3 / 3") {
		t.Fatalf("no 3 / 3 in %q", tt.Texts())
	}
	tt.Key(0, ui.KeyLeft)
	frames(tt, 2)
	if st.viewer.Ref() != "att:mock-design" || !tt.HasText("mock.png") {
		t.Fatalf("← went to %s", st.viewer.Ref())
	}
	tt.Key(0, ui.KeyLeft)
	frames(tt, 2)
	if kit.ViewerIndex(set, st.viewer.Ref()) != 0 {
		t.Fatalf("← again went to %s", st.viewer.Ref())
	}
}
