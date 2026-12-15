package nui_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func TestBoardViews(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/board?view=columns")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Needs you", "In progress", "To accept", "Finished", "New", "Approvals", "Quota", "Remembered approvals ›"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Timeline"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Query("view"); got != "timeline" {
		t.Errorf("view %q after clicking Timeline", got)
	}
	if !tt.HasText("now") {
		t.Errorf("no now tag on the timeline: %q", tt.Texts())
	}
	// Team messages.
	if err := tt.Click("Team messages"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Live") {
		t.Errorf("no messages tab: %q", tt.Texts())
	}
}

func TestBoardApprove(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/board?view=columns")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Approvals"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	before := len(a.Workspace().Approvals)
	if err := tt.Click("Allow once"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if after := len(a.Workspace().Approvals); after != before-1 {
		t.Errorf("approvals %d → %d after Allow once", before, after)
	}
}

func TestShortPaths(t *testing.T) {
	for in, want := range map[string]string{
		"Wants to edit internal/auth/passkey.go": "Wants to edit passkey.go",
		"GET https://stripe.com/docs/api please": "GET stripe.com/…/api please",
		"Reading passkey_test.go":                "Reading passkey_test.go",
		"see https://stripe.com/pricing":         "see https://stripe.com/pricing",
	} {
		if got := nui.ShortPaths(in); got != want {
			t.Errorf("ShortPaths(%q) = %q, want %q", in, got, want)
		}
	}
	if nui.SubAgents(1) != "1 sub-agent" || nui.SubAgents(2) != "2 sub-agents" {
		t.Errorf("sub-agents: %q %q", nui.SubAgents(1), nui.SubAgents(2))
	}
}

// TestBoardToolbarFits: at every width from 1080 to 1920, in English and
// Chinese, nothing in the board's toolbar overlaps. -short looks every
// 120 DIPs, the ends included.
func TestBoardToolbarFits(t *testing.T) {
	step := 40
	if testing.Short() {
		step = 120
	}
	for _, lang := range []string{"en", "zh"} {
		for _, view := range []string{"graph", "columns", "timeline"} {
			a, _ := newApp(t, "/board?view="+view)
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			for w := 1080; w <= 1920; w += step {
				tt := ui.NewTester(a.View, w, 900)
				tt.Frame()
				tt.Frame()
				tt.Frame()
				bar, ok := tt.Access(nui.T("Board"))
				if !ok {
					t.Fatalf("%s %d: no toolbar", lang, w)
				}
				want := map[string]bool{nui.T("Graph"): true, nui.T("Timeline"): true, nui.T("Columns"): true, nui.T("Project"): true,
					nui.T("Status"): true, nui.T("Agent type"): true, nui.T("Machine"): true, nui.T("Sort"): true, nui.T("Layout"): true,
					nui.T("Filters"): true, nui.T("New"): true, nui.T("New team"): true, nui.T("Clear filters"): true, nui.T("Approvals and team messages"): true}
				var boxes []ui.Rect
				var names []string
				b := bar.Bounds
				for _, el := range tt.AccessAll() {
					r := el.Bounds
					if !want[el.Name] || r.W <= 0 || r.Y < b.Y || r.Y+r.H > b.Y+b.H {
						continue
					}
					boxes = append(boxes, r)
					names = append(names, el.Name)
				}
				if len(boxes) < 6 {
					t.Errorf("%s %s %d: only %q in the bar", lang, view, w, names)
				}
				for i := range boxes {
					r := boxes[i]
					if r.X < b.X-0.5 || r.X+r.W > b.X+b.W+0.5 {
						t.Errorf("%s %s %d: %q out of the bar %v / %v", lang, view, w, names[i], r, b)
					}
					for j := i + 1; j < len(boxes); j++ {
						q := boxes[j]
						if r.X < q.X+q.W-0.5 && q.X < r.X+r.W-0.5 {
							t.Errorf("%s %s %d: %q overlaps %q (%v, %v)", lang, view, w, names[i], names[j], r, q)
						}
					}
				}
			}
			a.Close()
		}
	}
}

// TestBoardShots renders the board to PNGs, for comparing with the web
// pages: NUI_SHOTS=<dir> go test ./nui -run TestBoardShots.
func TestBoardShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, tc := range []struct {
		name, path, lang string
		dark, phone      bool
		w, h             int
	}{
		{"board-columns-dark", "/board?view=columns", "en", true, false, 1440, 900},
		{"board-columns-light", "/board?view=columns", "en", false, false, 1440, 900},
		{"board-timeline-light", "/board?view=timeline", "en", false, false, 1440, 900},
		{"board-timeline-dark", "/board?view=timeline", "en", true, false, 1440, 900},
		{"board-graph-zh-dark", "/board", "zh", true, false, 1440, 900},
		{"board-columns-zh-light", "/board?view=columns", "zh", false, false, 1440, 900},
		{"board-columns-1080", "/board?view=columns", "en", false, false, 1080, 800},
		{"board-graph-1180", "/board", "en", false, false, 1180, 800},
		{"board-graph-1180-zh", "/board", "zh", false, false, 1180, 800},
		{"board-phone-dark", "/board", "en", true, true, 402, 874},
		{"board-phone-light", "/board", "en", false, true, 402, 874},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, tc.path)
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			view := a.View
			if tc.phone {
				view = a.PhoneView(tc.path)
			}
			tt := ui.NewTesterWith(view, tc.w, tc.h, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			tt.Frame()
			tt.Frame()
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, "native-"+tc.name+".png"), tt.Image())
		})
	}
}
