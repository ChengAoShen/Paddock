package boardtest

import (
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

// board opens the sample's board at a size and language, for pictures.
func board(t *testing.T, w, h int, lang, start string) (*ui.Tester, *nui.App) {
	t.Helper()
	client.Language, client.EnglishRoles = lang, lang == "en"
	nui.SetLang(lang)
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() {
		a.Close()
		b.Close()
		nui.SetLang("en")
		client.Language, client.EnglishRoles = "en", true
	})
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	tt := ui.NewTester(a.View, w, h)
	steps(tt, 30)
	return tt, a
}

func steps(tt *ui.Tester, n int) {
	for range n {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
}

// zoomTo pinches the graph, at its middle, to the zoom k.
func zoomTo(tt *ui.Tester, k float32) {
	d := graph.Debug()
	tt.Pinch(d.Root.X+d.Root.W/2, d.Root.Y+d.Root.H/2, k/d.K)
	steps(tt, 4)
}

func shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		return
	}
	tt.SetScale(2)
	tt.Frame()
	if f, err := os.Create(filepath.Join(dir, name+".png")); err == nil {
		png.Encode(f, tt.Image())
		f.Close()
	}
	tt.SetScale(1)
	tt.Frame()
}

// Pictures of the board's Graph at its default view and at the zooms
// around its levels of detail, in Chinese, wide and narrow, for a person
// to look at: NUI_SHOTS=dir go test ./nui/pages/board/graph/boardtest -run TestGraphZoomShots.
func TestGraphZoomShots(t *testing.T) {
	if os.Getenv("NUI_SHOTS") == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, sz := range [][2]int{{1440, 900}, {1000, 760}} {
		tt, _ := board(t, sz[0], sz[1], "zh", "/board")
		shot(t, tt, fmt.Sprintf("zoom-%d-fit-%.0f", sz[0], graph.Debug().K*100))
		for _, k := range []float32{0.4, 0.5, 0.55, 0.6, 0.7, 1} {
			zoomTo(tt, k)
			shot(t, tt, fmt.Sprintf("zoom-%d-%03.0f", sz[0], k*100))
		}
	}
}

// Pictures of the board's other views and its toolbar (zh and en, wide
// and narrow).
func TestBoardViewShots(t *testing.T) {
	if os.Getenv("NUI_SHOTS") == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, lang := range []string{"zh", "en"} {
		for _, sz := range [][2]int{{1440, 900}, {1000, 760}} {
			for _, v := range []string{"graph", "timeline", "columns"} {
				tt, _ := board(t, sz[0], sz[1], lang, "/board?view="+v)
				shot(t, tt, fmt.Sprintf("view-%s-%s-%d", v, lang, sz[0]))
			}
		}
	}
}
