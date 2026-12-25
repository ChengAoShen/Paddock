package session

import (
	"path/filepath"
	"reflect"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// viewerSet is a conversation's images for the viewer.
type viewerSet struct {
	items []kit.ViewerItem
	alias map[string]string // any ref of a picture -> the set's ref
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
func conversationImages(p *nui.Page, items []client.Item, w *client.Workspace) viewerSet {
	vs := viewerSet{alias: map[string]string{}}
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
	return vs
}

// imageViewer is the viewer of images, those of items, opened at a ref.
func imageViewer(p *nui.Page, v *kit.Viewer, items func() []client.Item) {
	set := ui.NewMemoFunc(func() viewerSet {
		if !v.IsOpen() {
			return viewerSet{} // built while the viewer is open
		}
		return conversationImages(p, items(), p.Workspace())
	}, func(a, b viewerSet) bool { return reflect.DeepEqual(a, b) })
	// The same picture by another ref is the set's.
	ui.Watch(func() string {
		if to := set.Get().alias[v.Ref()]; to != v.Ref() {
			return to
		}
		return ""
	}, func(to, _ string) {
		if to != "" {
			v.Show(to)
		}
	})
	kit.ImageViewer(p, v, func() []kit.ViewerItem { return set.Get().holding(v.Ref(), p.Workspace()) }, kit.ViewerOpts{Load: func(ref string, thumb bool) func() (ui.ImageSource, bool) {
		pic := pictureOf
		if thumb {
			pic = thumbOf
		}
		look := pic(p, ref)
		return func() (ui.ImageSource, bool) { l := look(); return l.img, l.loading }
	}})
}

// holding is the set with ref in it: an image the items do not hold (a
// deliverable a link names) goes at its end.
func (vs viewerSet) holding(ref string, w *client.Workspace) []kit.ViewerItem {
	if ref == "" || vs.alias[ref] != "" {
		return vs.items
	}
	title := nui.T("Image")
	if id, ok := strings.CutPrefix(ref, "dlv:"); ok && w != nil {
		for _, d := range w.Deliverables {
			if d.ID == id {
				title = d.Title
			}
		}
	}
	return append(vs.items[:len(vs.items):len(vs.items)], kit.ViewerItem{Ref: ref, Title: title})
}
