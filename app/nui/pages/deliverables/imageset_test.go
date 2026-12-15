package deliverables

import (
	"testing"

	"paddock/app/nui"
	"paddock/app/nui/deliverview"
	"paddock/app/nui/kit"
)

func refsOf(items []kit.ViewerItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Ref)
	}
	return out
}

// The page's viewer pages through the images the filters show, and only
// those: a filter that hides one takes it out of the set.
func TestViewerSetFollowsFilter(t *testing.T) {
	a, tt := zhApp(t, "/deliverables", 1440)
	p := &nui.Page{App: a}
	set := func() []string {
		w := a.Workspace()
		return refsOf(deliverview.ImageSet(p, w, shown(a, w)))
	}
	has := func(refs []string, r string) bool {
		for _, x := range refs {
			if x == r {
				return true
			}
		}
		return false
	}
	all := set()
	if !has(all, "dlv:d-shot") || !has(all, "dlv:d-pricing") {
		t.Fatalf("set %v lacks the presented images", all)
	}
	pageStateOf(a).convF = "a-frontend"
	frames(tt)
	if got := set(); !has(got, "dlv:d-shot") || has(got, "dlv:d-pricing") {
		t.Errorf("a-frontend's: %v", got)
	}
	pageStateOf(a).convF, pageStateOf(a).typeF = "all", "doc"
	frames(tt)
	if got := set(); len(got) != 0 {
		t.Errorf("documents only: %v", got)
	}
	pageStateOf(a).typeF = "all"
	deliverview.ImageViewer(a).Show("dlv:d-shot")
	frames(tt)
	if !tt.HasText("通行密钥登录（截图）") || !deliverview.ImageViewer(a).Open {
		t.Fatalf("viewer did not open: %q", tt.Texts())
	}
}
