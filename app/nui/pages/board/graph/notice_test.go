package graph

import (
	"context"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// subWaits is the sample with a sub-agent waiting for the person too.
type subWaits struct{ *sample.Mock }

func (s subWaits) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err == nil {
		it := client.AttentionForSession(w, "a-frontend")[0]
		it.ID, it.SessionID = "sub", "a-tests"
		w.Attention = append(w.Attention[:len(w.Attention):len(w.Attention)], it)
	}
	return w, err
}

// What needs the person stands at the end of a card's first line, in the
// card and clear of its name, at each level of detail; small cards say the
// number.
func TestGraphNoticeClearOfTheName(t *testing.T) {
	app, _ := nuitest.App(t, subWaits{sample.New(false)}, "zh", "/board")
	tt, g := open(t, app, 1440, 900)
	const id = "a-frontend"
	for _, c := range []struct {
		name, id string
		k        float32
	}{{"45", id, .45}, {"60", id, .6}, {"100", id, 1}, {"150", id, 1.5}, {"sub-60", "a-tests", .6}, {"sub-100", "a-tests", 1}} {
		n := centre(t, tt, g, c.id, c.k)
		frames(tt, 20, 16e6)
		nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "notice-"+c.name)
		items := client.AttentionForSession(app.Workspace(), c.id)
		label := nui.AttentionLabel(items[0])
		if len(items) > 1 {
			label = nui.T("Needs your attention · {0}", len(items))
		}
		tl, br := screen(g, n.X, n.Y), screen(g, n.X+n.W, n.Y+n.H)
		found := false
		for _, x := range tt.AccessAll() {
			b := x.Bounds
			if x.Name != label || b.X < tl.X || b.X+b.W > br.X+1 || b.Y < tl.Y || b.Y+b.H > br.Y+1 {
				continue
			}
			found = true
			if b.X+b.W/2 < (tl.X+br.X)/2 {
				t.Errorf("%s: the notice %v is not at the right of %v %v", c.name, b, tl, br)
			}
			for _, y := range tt.AccessAll() {
				if y.Name == clipName(n.Agent.Name) && y.Role != ui.RoleButton && y.Bounds.X > tl.X+2 && y.Bounds.Y >= tl.Y && y.Bounds.X+y.Bounds.W <= br.X && y.Bounds.X < b.X && y.Bounds.X+y.Bounds.W > b.X+.5 {
					t.Errorf("%s: the notice %v covers the name %v", c.name, b, y.Bounds)
				}
			}
		}
		if !found {
			t.Errorf("%s: no %q in the card %v %v", c.name, label, tl, br)
		}
	}
}
