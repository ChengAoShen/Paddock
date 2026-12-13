package session

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// An image opened larger shows in the app's one viewer (kit.ImageViewer,
// SPEC §11.1) over every image of the conversation as far as it is
// loaded, not only the message's: the tools' images, the person's
// attachments and the image deliverables, in the order they came, each
// picture once.

// viewerSet is a conversation's images for the viewer, built while the
// viewer is open and again only when the items change.
type viewerSet struct {
	n, lastImages int
	last          string
	items         []kit.ViewerItem
	alias         map[string]string // any ref of a picture -> the set's ref
}

// openImage opens the viewer at ref.
func (st *state) openImage(ref string) { st.viewer.Show(ref) }

// imageKey is what makes two attachments the same picture.
func imageKey(a client.Attachment) string {
	if a.Hash != "" {
		return "att:" + a.Hash
	}
	return imageRef(a)
}

// toolImageTitle is a tool's image's name: the file it read, else the
// tool's title.
func toolImageTitle(tc *client.ToolCall) string {
	t := strings.TrimSpace(tc.Title)
	if rest, ok := strings.CutPrefix(t, "Read "); ok && rest != "" {
		return filepath.Base(rest)
	}
	return t
}

// conversationImages is the set of items (the conversation's, as loaded).
func conversationImages(p *nui.Page, st *state, w *client.Workspace) *viewerSet {
	items := st.viewSrc
	vs := &st.vset
	last, lastImages := "", 0
	if n := len(items); n > 0 {
		it := &items[n-1]
		last, lastImages = it.ID, len(it.Images)
		if it.Tool != nil {
			lastImages += len(it.Tool.Images)
		}
	}
	if vs.items != nil && vs.n == len(items) && vs.last == last && vs.lastImages == lastImages {
		return vs
	}
	*vs = viewerSet{n: len(items), last: last, lastImages: lastImages, alias: map[string]string{}}
	seen := map[string]string{}
	add := func(key, ref, title, path string) {
		if ref == "" {
			return
		}
		if first, ok := seen[key]; ok {
			vs.alias[ref] = first
			return
		}
		if _, ok := vs.alias[ref]; ok { // another picture by the same bytes
			seen[key] = vs.alias[ref]
			return
		}
		seen[key] = ref
		vs.alias[ref] = ref
		vs.items = append(vs.items, kit.ViewerItem{Ref: ref, Title: title, Path: path})
	}
	for i := range items {
		it := &items[i]
		for _, a := range it.Images {
			add(imageKey(a), imageRef(a), nui.T("Image"), "")
		}
		if it.Tool != nil {
			title := toolImageTitle(it.Tool)
			for _, a := range it.Tool.Images {
				add(imageKey(a), imageRef(a), title, "")
			}
		}
		if it.Deliverable != "" && w != nil {
			for _, d := range w.Deliverables {
				if d.ID == it.Deliverable && d.Kind == "image" {
					ref := "dlv:" + d.ID
					add(ref, ref, d.Title, kit.DeliverableFile(p, w, d))
				}
			}
		}
	}
	if vs.items == nil {
		vs.items = []kit.ViewerItem{}
	}
	return vs
}

// imageViewer shows st's viewer while it is open.
func imageViewer(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	if !st.viewer.Open {
		return
	}
	vs := conversationImages(p, st, w)
	items := vs.items
	if to, ok := vs.alias[st.viewer.Ref]; ok {
		st.viewer.Ref = to
	} else if kit.ViewerIndex(items, st.viewer.Ref) < 0 {
		// An image the items do not hold (a deliverable a link names).
		title := nui.T("Image")
		if id, ok := strings.CutPrefix(st.viewer.Ref, "dlv:"); ok && w != nil {
			for _, d := range w.Deliverables {
				if d.ID == id {
					title = d.Title
				}
			}
		}
		items = append(items[:len(items):len(items)], kit.ViewerItem{Ref: st.viewer.Ref, Title: title})
	}
	kit.ImageViewer(c, p, &st.viewer, items, kit.ViewerOpts{Load: func(ref string, thumb bool) (ui.ImageSource, bool) {
		pic := pictureOf(p, ref)
		if thumb {
			pic = thumbOf(p, ref)
		}
		return pic.img, pic.loading
	}})
}
