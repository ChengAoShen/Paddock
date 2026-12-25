package session

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/nuitest"
)

func imageRead(id, path string, images ...client.Attachment) client.Item {
	return client.Item{ID: id, Kind: "tool", Tool: &client.ToolCall{
		Kind: "read", Status: "completed", Title: "Read " + path, Images: images,
	}}
}

func TestImageRunGrouping(t *testing.T) {
	a := client.Attachment{Hash: "a", URL: "att:a"}
	b := client.Attachment{Hash: "b", URL: "att:b"}
	items := []client.Item{
		imageRead("first", "a.png", a),
		imageRead("second", "b.png", b, client.Attachment{Hash: "a", URL: "dlv:duplicate"}),
		{Kind: "agent"},
		imageRead("third", "a.png", a),
	}
	if end := imageRunEnd(items, 0, nil, nil); end != 2 {
		t.Fatalf("image run ends at %d, want 2", end)
	}
	if got := imageRefs([]*client.Item{&items[0], &items[1]}, nil); !slices.Equal(got, []string{"att:a", "att:b"}) {
		t.Fatalf("image refs = %v, want [att:a att:b]", got)
	}
	if end := imageRunEnd(items, 0, map[string]bool{"second": true}, nil); end != 1 {
		t.Fatalf("anchored call included in run ending at %d", end)
	}
	items[1].Tool.Status = "failed"
	if end := imageRunEnd(items, 0, nil, nil); end != 1 {
		t.Fatalf("failed call included in run ending at %d", end)
	}
}

func TestImageRunSingularTitle(t *testing.T) {
	nui.SetLang("en")
	a := client.Attachment{Hash: "same"}
	first := imageRead("first", "a.png", a)
	second := imageRead("second", "b.png", a)
	run := []*client.Item{&first, &second}
	count := len(imageRefs(run, nil))
	if got := imageRunTitle(run, count); got != "Read 1 image" {
		t.Fatalf("title = %q, want Read 1 image", got)
	}
	second.Tool.Kind = "fetch"
	if got := imageRunTitle(run, count); got != "Showed 1 image" {
		t.Fatalf("title = %q, want Showed 1 image", got)
	}
}

func imageConversation(t *testing.T, phone bool) *nui.App {
	t.Helper()
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		var items []client.Item
		for i, id := range []string{"d-shot", "mock-design", "d-pricing", "d-shot", "mock-design", "d-pricing", "d-shot", "d-shot"} {
			mime, data, err := m.File(context.Background(), "att:"+id)
			if err != nil {
				t.Fatal(err)
			}
			hash := fmt.Sprintf("sample-%d", min(i, 6))
			items = append(items, imageRead(hash+fmt.Sprint(i), fmt.Sprintf("screen-%d.png", i+1),
				client.Attachment{Hash: hash, Mime: mime, URL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}))
		}
		return with{m, func(d *client.SessionDetail) {
			d.Busy, d.Items = false, items
		}}
	}, "/session/a-frontend", phone)
	return a
}

func TestImageGallery(t *testing.T) {
	a := imageConversation(t, false)
	tt := window(t, a.View, 1440, 900)
	frames(tt, 4)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v in %q", err, tt.Texts())
		}
		frames(tt, 2)
	}
	if tt.HasText("Read screen-1.png") {
		t.Fatal("individual calls visible in the folded group")
	}
	set := func() []kit.ViewerItem {
		return conversationImages(showing(t, a, "a-frontend").p, showing(t, a, "a-frontend").tl.Peek().all, a.Workspace()).items
	}
	click("Image")
	st := pageStateOf(a).states["a-frontend"]
	// The fixture's eight reads show three pictures (the same bytes under
	// other hashes): the viewer shows each picture once.
	if len(set()) != 3 {
		t.Fatalf("dialog includes %d images, want 3", len(set()))
	}
	before := kit.ViewerIndex(set(), st.viewer.Ref())
	tt.Key(0, ui.KeyRight)
	frames(tt, 2)
	if kit.ViewerIndex(set(), st.viewer.Ref()) != before+1 {
		t.Fatalf("right arrow moved from %d to %d", before, kit.ViewerIndex(set(), st.viewer.Ref()))
	}
	click("Previous image")
	if kit.ViewerIndex(set(), st.viewer.Ref()) != before {
		t.Fatalf("previous button moved to %d, want %d", kit.ViewerIndex(set(), st.viewer.Ref()), before)
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2)
	click("+2")
	if tt.HasText("+2") {
		t.Fatal("overflow tile stayed after expansion")
	}
	click("Read 7 images")
	for i := 1; i <= 8; i++ {
		title := fmt.Sprintf("Read screen-%d.png", i)
		if !tt.HasText(title) {
			t.Fatalf("expanded group is missing %q in %q", title, tt.Texts())
		}
	}
}

func TestImageConversationShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, v := range []struct {
		name, lang string
		w, h       int
		phone      bool
	}{
		{"zh-1440", "zh", 1440, 900, false},
		{"zh-1000", "zh", 1000, 800, false},
		{"en-1440", "en", 1440, 900, false},
		{"zh-phone-390", "zh", 390, 844, true},
	} {
		t.Run(v.name, func(t *testing.T) {
			a := imageConversation(t, v.phone)
			a.SaveSettings(func(s *nui.Settings) { s.Language = v.lang })
			nui.SetLang(v.lang)
			client.SetLanguage(v.lang, true)
			t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
			view := a.View
			if v.phone {
				view = a.PhoneView("/session/a-frontend")
			}
			tt := window(t, view, float32(v.w), float32(v.h))
			if v.phone {
				tt.SetInsets(47, 0, 34, 0)
			}
			tt.SetScale(2)
			frames(tt, 4)
			nuitest.SavePNG(t, filepath.Join(dir, "image-conversation-"+v.name+".png"), tt.Image())
			if err := tt.Click(nui.T("Image")); err != nil {
				t.Fatal(err)
			}
			frames(tt, 4)
			nuitest.SavePNG(t, filepath.Join(dir, "image-viewer-"+v.name+".png"), tt.Image())
			r, ok := tt.Find(nui.T("Image preview"))
			if !ok || r.W < 200 || r.H < 200 || (v.phone && r.W != float32(v.w)) {
				t.Fatalf("viewer viewport missing or too small: %+v", r)
			}
			if v.phone {
				tt.Pinch(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 2.5)
			} else {
				tt.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, -250)
			}
			frames(tt, 2)
			if pageStateOf(a).states["a-frontend"].viewer.Scale() == 0 {
				t.Fatal("zoom gesture did not reach the viewer")
			}
			nuitest.SavePNG(t, filepath.Join(dir, "image-viewer-zoomed-"+v.name+".png"), tt.Image())
			st := pageStateOf(a).states["a-frontend"]
			x, y := r.X+r.W/2, r.Y+r.H/2
			before, _ := st.viewer.Pan()
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x + 60, Y: y})
			tt.Release(ui.Point{X: x + 60, Y: y})
			frames(tt, 2)
			if x, _ := st.viewer.Pan(); x == before {
				t.Fatal("drag did not pan the zoomed image")
			}
			labels := []string{"100%", "Fit image", "Close"}
			if v.phone {
				labels = []string{"Close"} // a phone zooms by pinching: no 100% or Fit buttons
			}
			for _, label := range labels {
				if err := tt.Click(nui.T(label)); err != nil {
					t.Fatal(err)
				}
				frames(tt, 2)
				if label == "100%" && st.viewer.Scale() != 1 || label == "Fit image" && st.viewer.Scale() != 0 || label == "Close" && st.viewer.IsOpen() {
					t.Fatalf("%s did not update the viewer: %+v", label, st.viewer.Scale())
				}
			}
			if err := tt.Click(nui.T("Image")); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			if v.phone {
				// a phone closes it with a swipe down
				x, y := r.X+r.W/2, r.Y+r.H/2
				tt.Press(ui.Point{X: x, Y: y}, 0)
				for dy := float32(30); dy <= 180; dy += 30 {
					tt.MoveTo(ui.Point{X: x, Y: y + dy})
				}
				tt.Release(ui.Point{X: x, Y: y + 180})
			} else {
				// a click beside the image (the viewer's backdrop): its corner
				tt.ClickAt(ui.Point{X: r.X + 3, Y: r.Y + 3})
			}
			frames(tt, 2)
			if st.viewer.IsOpen() {
				t.Fatal("backdrop click (swipe down on a phone) did not close the viewer")
			}
		})
	}
}
