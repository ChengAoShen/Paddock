package deliverview

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Image deliverables open in the app's one viewer (kit.ImageViewer, SPEC
// §11.1): on this page over every image the filters show, on the
// Overview's widget over the images it lists.

// thumbSide is how large a thumbnail of the viewer's strip is decoded.
const thumbSide = 240

// ImageSet is the images among ds, for the image viewer, in their order.
func ImageSet(p *nui.Page, w *client.Workspace, ds []client.Deliverable) []kit.ViewerItem {
	var out []kit.ViewerItem
	for _, d := range ds {
		if d.Kind == "image" {
			out = append(out, kit.ViewerItem{Ref: "dlv:" + d.ID, Title: Title(d), Path: kit.DeliverableFile(p, w, d)})
		}
	}
	return out
}

// ImageLoader loads the images of the viewer: whole, a thumbnail decoded
// small.
func ImageLoader(p *nui.Page) kit.ViewerLoad {
	return func(ref string, thumb bool) func() (ui.ImageSource, bool) {
		id, _ := strings.CutPrefix(ref, "dlv:")
		d, ok := find(ui.Untrack(p.Workspace), id)
		if !ok {
			return func() (ui.ImageSource, bool) { return nil, false }
		}
		side := 0
		if thumb {
			side = thumbSide
		}
		img := Thumb(p, d, side)
		return func() (ui.ImageSource, bool) { v := img.Get(); return v.Value, !v.Ready }
	}
}
