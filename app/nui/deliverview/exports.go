// Package deliverview shows a deliverable: the viewer (images, markdown,
// code, diffs, PDFs in a web view, web pages in the browser), its menu,
// renaming, sharing and annotations. The Deliverables page lists them and
// shows one here beside the list; a conversation shows one in its side
// panel and annotates its changes with the same parts. It is not a page:
// pages import it, and it imports none.
package deliverview

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Title is a deliverable's title; the Hub's own English names for a
// tool's screenshot are translated.
func Title(d client.Deliverable) string { return title(d) }

// Viewer shows d; inset, in the Deliverables page's pane (closing it goes
// back to the list).
func Viewer(c *ui.Context, p *nui.Page, d client.Deliverable, inset bool) { viewer(c, p, d, inset) }

// Open opens d: in the viewer, the browser or its program.
func Open(c *ui.Context, p *nui.Page, w *client.Workspace, d client.Deliverable, replace bool) {
	open(c, p, w, d, replace)
}

// Menu is d's "⋯" and right-click menu.
func Menu(c *ui.Context, p *nui.Page, w *client.Workspace, d client.Deliverable) func(m *ui.Menu) {
	return menu(c, p, w, d)
}

// MoreButton is d's "⋯" button.
func MoreButton(c *ui.Context, p *nui.Page, d client.Deliverable) { moreButton(c, p, d) }

// EventTag is the plan event d belongs to, as a tag (none when none).
func EventTag(c *ui.Context, w *client.Workspace, d client.Deliverable) { deadlineTag(c, w, d) }

// ImageSet is the images among ds, for the image viewer.
func ImageSet(p *nui.Page, w *client.Workspace, ds []client.Deliverable) []kit.ViewerItem {
	return imageSet(p, w, ds)
}

// ImageLoader loads an image of the viewer.
func ImageLoader(p *nui.Page, w *client.Workspace) kit.ViewerLoad { return imageLoader(p, w) }

// Dialogs are the rename and share dialogs, drawn where they were asked
// for (viewerID: the share dialog's viewer).
func Dialogs(c *ui.Context, p *nui.Page, viewerID string) {
	renameDialog(c, p)
	shareDialog(c, p, viewerID)
}

// Image is an image deliverable decoded, off the main thread.
func Image(p *nui.Page, d client.Deliverable) nui.Data[ui.ImageSource] { return image(p, d) }

// CardSide is the longest side a deliverable's card decodes its image at
// (a 210 pt card on a 2x screen).
const CardSide = 480

// Thumb is an image deliverable decoded at most side pixels on its
// longer side, for a card.
func Thumb(p *nui.Page, d client.Deliverable, side int) nui.Data[ui.ImageSource] {
	return thumbOf(p, d, side)
}
