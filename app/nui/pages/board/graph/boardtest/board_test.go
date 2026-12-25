// Package boardtest tests the graph inside the real board page (package
// board, which builds on package graph): what the window shows.
package boardtest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/all"
	"paddock/app/nui/pages/board/graph"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }

// board opens the sample's board at a size and language.
func board(t *testing.T, w, h int, lang, start string) (*ui.Tester, *nui.App) {
	t.Helper()
	client.SetLanguage(lang, lang == "en")
	nui.SetLang(lang)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() {
		a.Close()
		b.Close()
		nui.SetLang("en")
		client.SetLanguage("en", true)
	})
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	tt := ui.NewTester(a.View, float32(w), float32(h))
	steps(tt, 30)
	return tt, a
}

func steps(tt *ui.Tester, n int) {
	for range n {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
}

func run(t *testing.T, w, h int, lang string, dark, animate bool, more func(tt *ui.Tester), fold ...graph.FoldBase) (*ui.Tester, graph.DebugInfo) {
	t.Helper()
	client.SetLanguage(lang, lang == "en")
	nui.SetLang(lang)
	b := nui.NewSourceBackend(sample.New(animate), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)
	if len(fold) > 0 {
		graph.QuickFold(a, fold[0])
	}
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	tt := ui.NewTesterWith(a.View, float32(w), float32(h), ui.TesterOptions{Dark: dark})
	for i := 0; i < 40; i++ {
		if animate {
			time.Sleep(40 * time.Millisecond)
		}
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	if more != nil {
		more(tt)
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, fmt.Sprintf("board-graph-%dx%d-%s-%v-%s.png", w, h, lang, dark, t.Name()[len("TestGraphInBoard/"):])), tt.Image())
	}
	return tt, graph.Debug(a)
}

func TestGraphInBoard(t *testing.T) {
	for _, sz := range [][2]int{{1440, 900}, {1180, 800}, {1080, 760}} {
		for _, lang := range []string{"en", "zh"} {
			for _, pan := range []bool{false, true} {
				name := fmt.Sprintf("%dx%d-%s-pan%v", sz[0], sz[1], lang, pan)
				t.Run(name, func(t *testing.T) {
					if testing.Short() && !(sz[0] == 1440 && lang == "en" && !pan) && !(sz[0] == 1080 && lang == "zh" && pan) {
						t.Skip("short: the widest fit and the narrowest pan stand for the rest")
					}
					var more func(tt *ui.Tester)
					if pan {
						more = func(tt *ui.Tester) {
							for i := 0; i < 12; i++ {
								tt.Scroll(ui.Point{X: float32(sz[0]) / 2, Y: float32(sz[1]) / 2}, 30, 60)
								tt.Advance(16 * time.Millisecond)
								tt.Frame()
							}
							for i := 0; i < 20; i++ {
								tt.Advance(50 * time.Millisecond)
								tt.Frame()
							}
						}
					}
					_, d := run(t, sz[0], sz[1], lang, sz[0] == 1440, sz[0] == 1440 && !pan, more)
					if len(d.Nodes) == 0 {
						t.Fatal("no graph")
					}
					if !pan {
						for _, n := range d.Nodes {
							h := d.Home // the first view frames it: all, or the team kept open
							if n.X < h.X-1 || n.Y < h.Y-1 || n.X+n.W > h.X+h.W+1 || n.Y+n.H > h.Y+h.H+1 {
								continue
							}
							if !d.Built[n.ID] {
								t.Errorf("%s (%s) not built at fit", n.ID, n.Kind)
							}
						}
					}
					// Heads: under the toolbar, never on each other.
					band := d.Root.Y + 60
					var keys []string
					for k, r := range d.Heads {
						keys = append(keys, k)
						if r.Y < band-0.5 {
							t.Errorf("head %s at y %v, over the toolbar (to %v)", k, r.Y, band)
						}
						if r.H > 60 {
							t.Errorf("head %s %v high: not at the zoom's scale", k, r.H)
						}
					}
					for i, a := range keys {
						for _, b := range keys[i+1:] {
							ra, rb := d.Heads[a], d.Heads[b]
							if ra.X < rb.X+rb.W && rb.X < ra.X+ra.W && ra.Y < rb.Y+rb.H && rb.Y < ra.Y+ra.H {
								t.Errorf("heads %s %v and %s %v overlap", a, ra, b, rb)
							}
						}
					}
				})
			}
		}
	}
}
