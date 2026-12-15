package session

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func TestSideActionHover(t *testing.T) {
	defer nui.SetLang("en")
	for _, lang := range []string{"en", "zh"} {
		for _, width := range []int{328, 358} {
			t.Run(fmt.Sprintf("%s/%d", lang, width), func(t *testing.T) {
				nui.SetLang(lang)
				tt := ui.NewTester(func(c *ui.Context) {
					ui.Column(c).Padding(16).Children(func() {
						answerActions(c, nil, nil, &client.Item{Text: "Sample answer"}, true, true)
					})
				}, width+32, 130)
				tt.Frame()
				for i, name := range []string{"Copy", "Insert into the conversation", "Continue as its own conversation"} {
					label := nui.T(name)
					button, ok := tt.AccessByRole(ui.RoleButton, label)
					if !ok || button.Bounds.W == 0 || button.Bounds.H == 0 {
						t.Fatalf("missing side action %q", label)
					}
					b := button.Bounds
					after := assertHoverBox(t, tt, b, label)
					if dir := os.Getenv("NUI_SHOTS"); dir != "" {
						file := fmt.Sprintf("side-action-%d-%s-width-%d.png", i+1, lang, width)
						nuitest.SavePNG(t, filepath.Join(dir, file), after)
					}
				}
			})
		}
	}
}

// assertHoverBox compares the paint change with the button's visible rect
// at the tester's default scale of 1 DIP per pixel.
func assertHoverBox(t *testing.T, tt *ui.Tester, b ui.Rect, label string) *image.RGBA {
	t.Helper()
	tt.Move(-10, -10)
	tt.Frame()
	before := tt.Image()
	tt.Move(b.X+b.W/2, b.Y+b.H/2)
	tt.Frame()
	after := tt.Image()
	box := image.Rect(int(b.X), int(b.Y), int(b.X+b.W), int(b.Y+b.H))
	var changed image.Rectangle
	area := box.Inset(-4).Intersect(after.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				changed = changed.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if changed.Empty() || !changed.In(box.Inset(-2)) || !box.Inset(2).In(changed) {
		t.Errorf("%q hover changed %v, want %v within 2 pixels", label, changed, box)
	}
	return after
}

func TestReviewRuleHoverShot(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	defer nui.SetLang("en")
	// The review rule is in the Codex group of ⋯ (SPEC-界面: only Codex
	// conversations have it), so a Codex teammate's conversation.
	const path = "/session/a-backend"
	for _, lang := range []string{"en", "zh"} {
		for _, phone := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/phone=%v", lang, phone), func(t *testing.T) {
				a, _ := newApp(t, path, phone)
				a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
				view, w, h := a.View, 1440, 900
				if phone {
					view, w, h = a.PhoneView(path), 390, 844
				}
				tt := ui.NewTester(view, w, h)
				tt.Frame()
				if err := tt.Click(nui.T("More")); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				label := nui.T("Add a review…")
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q in %q", label, tt.Texts())
				}
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				tt.Frame()
				file := fmt.Sprintf("review-rule-hover-%s-phone-%v.png", lang, phone)
				nuitest.SavePNG(t, filepath.Join(dir, file), tt.Image())
			})
		}
	}
}
