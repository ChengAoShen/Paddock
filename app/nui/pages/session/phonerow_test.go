package session

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The composer with an image attached while a turn runs (Stop, Queue and
// its chevron in the row) has no two controls over each other in a narrow
// desktop window (a phone's: TestPhoneComposer), with Stop and Queue always
// in the row and the thumbnail clear of it; for a Claude agent in bypass (the gold mode pill, the effort pill) as for Codex.
// NUI_SHOTS=dir saves each. -short runs every 7th of the 64 cases: each
// look and language, with the agents, modes and drafts in turn.
func TestComposerRowWithImage(t *testing.T) {
	n := 0
	for _, lang := range []string{"en", "zh"} {
		for _, wide := range []int{390, 480, 600, 760} {
			for _, id := range []string{"a-backend", "a-pv-claude"} {
				for _, mode := range []string{"ask", "bypass"} {
					for _, draft := range []string{"", "and the docs"} {
						name := fmt.Sprintf("desktop-%s-%d-%s-%s-draft%v", lang, wide, id, mode, draft != "")
						n++
						if testing.Short() && n%7 != 1 {
							continue
						}
						t.Run(name, func(t *testing.T) {
							composerRowCase(t, name, lang, id, mode, draft, wide)
						})
					}
				}
			}
		}
	}
}

func composerRowCase(t *testing.T, name, lang, id, mode, draft string, wide int) {
	pillLang(t, lang)
	a, m := newApp(t, "/session/"+id, false)
	m.SetTurnTime(time.Minute)
	tt := window(t, a.View, float32(wide), 812)
	frames(tt, 3)
	if err := m.Prompt(t.Context(), id, client.PromptInput{Text: "first thing"}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetMode(t.Context(), id, mode, 30); err != nil {
		t.Fatal(err)
	}
	a.Reload("session:" + id)
	st := pageStateOf(a).states[id]
	st.comp.ats.Add(nui.NewAttachment("shot.png", pngBytes()))
	st.comp.text.Set(draft)
	frames(tt, 5)
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "composer-row-"+name+".png"), tt.Image())
	}
	// The row's end: Queue with a draft, the round Stop without.
	end := nui.T("Queue")
	if draft == "" {
		end = nui.T("Stop")
	}
	var q ui.Rect
	found := false
	for _, e := range tt.AccessAll() {
		if e.Name == end && e.Bounds.W > 0 {
			q, found = e.Bounds, true
		}
	}
	if !found {
		t.Fatalf("no %q in %q", end, tt.Texts())
	}
	mid := q.Y + q.H/2
	var in []ui.AccessInfo
	var thumb ui.Rect
	for _, e := range tt.AccessAll() {
		if e.Name == nui.T("Remove") {
			thumb = e.Bounds
		}
		if e.Role != ui.RoleButton && e.Role != ui.RoleMenuButton || e.Bounds.W <= 0 {
			continue
		}
		if e.Bounds.Y < mid && mid < e.Bounds.Y+e.Bounds.H {
			in = append(in, e)
		}
	}
	has := map[string]bool{}
	for i, x := range in {
		has[x.Name] = true
		if x.Bounds.X < 0 || x.Bounds.X+x.Bounds.W > float32(wide) {
			t.Errorf("%q at %v is off a window %d wide", x.Name, x.Bounds, wide)
		}
		for _, y := range in[i+1:] {
			// Half a point of rounding where two touch.
			if x.Bounds.X+.5 < y.Bounds.X+y.Bounds.W && y.Bounds.X+.5 < x.Bounds.X+x.Bounds.W {
				t.Errorf("%q at %v is over %q at %v", x.Name, x.Bounds, y.Name, y.Bounds)
			}
		}
	}
	want := []string{"Stop"}
	if draft != "" {
		want = append(want, "Queue", "More ways to send")
	}
	for _, s := range want {
		if !has[nui.T(s)] {
			t.Errorf("no %q in the row: %v", s, in)
		}
	}
	// The thumbnail and its remove button stay above the row.
	if thumb.H > 0 && thumb.Y+thumb.H > q.Y && thumb.Y < q.Y+q.H {
		t.Errorf("the thumbnail's remove at %v reaches the row at %v", thumb, q)
	}
}
