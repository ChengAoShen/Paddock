package deliverables

import (
	"context"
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

// imageSet is the viewer's set of ds: their images, in their order.
func imageSet(p *nui.Page, w *client.Workspace, ds []client.Deliverable) []kit.ViewerItem {
	var out []kit.ViewerItem
	for _, d := range ds {
		if d.Kind == "image" {
			out = append(out, kit.ViewerItem{Ref: "dlv:" + d.ID, Title: title(d), Path: kit.DeliverableFile(p, w, d)})
		}
	}
	return out
}

// imageLoader reads the set's images: whole through image's cache, a
// thumbnail decoded small.
func imageLoader(p *nui.Page, w *client.Workspace) kit.ViewerLoad {
	return func(ref string, thumb bool) (ui.ImageSource, bool) {
		id, _ := strings.CutPrefix(ref, "dlv:")
		var d client.Deliverable
		for _, x := range w.Deliverables {
			if x.ID == id {
				d = x
			}
		}
		if d.ID == "" {
			return nil, false
		}
		if !thumb {
			img := image(p, d)
			return img.Value, !img.Ready
		}
		img := nui.Load(p.App, "thumb:"+ref+":"+itoa(d.Version), func(ctx context.Context, s client.Source) (ui.ImageSource, error) {
			_, b, err := s.File(ctx, ref)
			if err != nil {
				return nil, err
			}
			img, _, err := nui.DecodePicture(b, thumbSide)
			return img, err
		})
		return img.Value, !img.Ready
	}
}
