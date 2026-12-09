package boardtest

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

// Pictures of the real board's Graph with a card selected (after a
// hand-off, for the history in its panel), for a person to look at:
// NUI_SHOTS=dir go test ./nui/pages/board/graph/boardtest -run TestGraphSelectedShots.
func TestGraphSelectedShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, lang := range []string{"zh", "en"} {
		for _, sz := range [][2]int{{1440, 900}, {1000, 760}} {
			client.Language, client.EnglishRoles = lang, lang == "en"
			nui.SetLang(lang)
			b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: "/board", Sync: true})
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			tt := ui.NewTester(a.View, sz[0], sz[1])
			step := func(n int) {
				for range n {
					tt.Advance(50 * time.Millisecond)
					tt.Frame()
				}
			}
			step(10)
			var nid string
			a.Do(func(ctx context.Context, s client.Source) error {
				var err error
				nid, err = s.(client.TeamOps).Handoff(ctx, "a-lead", client.HandoffInput{Agent: "codex", How: "history"})
				return err
			}, nil)
			step(20)
			d := graph.Debug()
			clicked := false
			for _, n := range d.Nodes {
				if n.Agent == nil || n.Agent.ID != nid {
					continue
				}
				if r, ok := tt.Find(graph.CardName(*n.Agent)); ok && r.X >= d.Root.X {
					tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
					clicked = true
				}
			}
			if !clicked { // the new lead's tree folded at this size: another card
				t.Logf("%s %d: the new lead's card is not shown", lang, sz[0])
				for _, n := range d.Nodes {
					if n.Agent == nil || clicked {
						continue
					}
					if r, ok := tt.Find(graph.CardName(*n.Agent)); ok && r.X >= d.Root.X {
						tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
						clicked = true
					}
				}
			}
			step(30)
			tt.SetScale(2)
			tt.Frame()
			if f, err := os.Create(filepath.Join(dir, fmt.Sprintf("graph-selected-%s-%d.png", lang, sz[0]))); err == nil {
				png.Encode(f, tt.Image())
				f.Close()
			}
			a.Close()
			b.Close()
		}
	}
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
}
