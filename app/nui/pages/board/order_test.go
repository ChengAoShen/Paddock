package board

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
	"paddock/app/nui/pages/board/graph"
)

// The person's own order holds in the timeline and the columns: two tasks
// waiting for them show in the order given, either way round.
func TestManualOrderInTheOtherViews(t *testing.T) {
	const passkey, pricing = "Passkey sign-in for the web app", "Pricing page: three variants, pick the best"
	for _, view := range []string{"columns", "timeline"} {
		a, m, tt := boardAppAt(t, "en", "/board?view="+view, 1440)
		w := workspace(t, m)
		ids, names := map[string]string{}, map[string]string{passkey: "Coordinator", pricing: "Pricing pick"} // a team goes by its lead's name
		project := ""
		for _, x := range w.Tasks {
			if x.Title == passkey || x.Title == pricing {
				ids[names[x.Title]], project = "t:"+x.ID, "p:"+x.ProjectID
			}
		}
		if len(ids) != 2 {
			t.Fatalf("the sample's tasks: %v", ids)
		}
		for _, order := range [][2]string{{names[passkey], names[pricing]}, {names[pricing], names[passkey]}} {
			graph.SetPrefs(a, func(p *graph.Prefs) {
				p.Sort = graph.SortManual
				p.Manual[graph.ByProject] = &graph.Arranged{Cols: [][]string{{project}}, Rows: map[string][][]string{project: {{ids[order[0]], ids[order[1]]}}}}
			})
			nuitest.Settle(tt)
			var y [2]float32
			for i, title := range order {
				y[i] = onPage(tt, title).Y
			}
			if y[0] == 0 || y[1] == 0 || y[0] >= y[1] {
				t.Errorf("%s: %q at %v, %q at %v", view, order[0], y[0], order[1], y[1])
			}
		}
	}
}

// Pictures of a fold in the whole board, in Chinese and dark, for a look.
func TestFoldPictures(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS is not set")
	}
	t.Setenv("PADDOCK_MOCK_AGENTS", "150")
	a, _ := nuitest.App(t, sample.New(false), "zh", "/board")
	tt := nuitest.Window(t, a.View, 1440, 900, ui.TesterOptions{Dark: true})
	nuitest.Shot(t, tt, dir, "zh-dark-before")
	tt.ClickAt(onPage(tt, "折叠整个区域").Center())
	for range 40 {
		tt.Advance(16 * time.Millisecond)
	}
	nuitest.Shot(t, tt, dir, "zh-dark-after")
	tt.RightClickAt(onPage(tt, "Research").Center())
	tt.Frame()
	nuitest.Shot(t, tt, dir, "zh-dark-menu")
}

// onPage is where name first shows on the page (1440 wide), not in the
// sidebar nor in the column at its right.
func onPage(tt *ui.Tester, name string) (r ui.Rect) {
	for _, a := range tt.AccessAll() {
		if strings.Contains(a.Name, name) && a.Bounds.X > 230 && a.Bounds.X < 1080 && (r.H == 0 || a.Bounds.Y < r.Y) {
			r = a.Bounds
		}
	}
	return r
}
