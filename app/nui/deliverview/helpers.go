package deliverview

import (
	"context"
	"path"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Title is a deliverable's title; the Hub's own English names for a tool's
// screenshot are translated.
func Title(d client.Deliverable) string {
	if d.Title == "Screenshot" {
		return nui.T(d.Title)
	}
	return d.Title
}

// fileKey names a deliverable's bytes: the version is in the key, so a
// workspace change alone neither reads nor decodes them again.
func fileKey(kind string, d client.Deliverable) string {
	return nui.KeepPrefix + kind + ":" + client.DeliverableRef(d) + ":" + strconv.Itoa(d.Version)
}

// file reads a deliverable's bytes.
func file(p *nui.Page, d client.Deliverable) *nui.Loaded[[]byte] {
	return nui.Load(p, fileKey("file", d), func(ctx context.Context, src client.Source) ([]byte, error) {
		_, b, err := src.File(ctx, client.DeliverableRef(d))
		return b, err
	})
}

// CardSide is the longest side a deliverable's card decodes its image at
// (a 210 pt card on a 2x screen).
const CardSide = 480

// Thumb decodes an image deliverable at most side pixels on its longer
// side (0: whole), off the main thread: what a card or a strip shows, not
// the whole picture (a screenshot decoded whole is 20 MB and more). One off
// screen for 5 minutes is let go (nui.App.markStale).
func Thumb(p *nui.Page, d client.Deliverable, side int) *nui.Loaded[ui.ImageSource] {
	return nui.Load(p, fileKey("image"+strconv.Itoa(side), d), func(ctx context.Context, src client.Source) (ui.ImageSource, error) {
		_, b, err := src.File(ctx, client.DeliverableRef(d))
		if err != nil {
			return nil, err
		}
		img, _, err := nui.DecodePicture(b, side)
		return img, err
	})
}

// loaded shows view of what d read, a placeholder until then, or why it
// could not be read.
func loaded[T any](d *nui.Loaded[T], view func(T)) {
	ui.Show(d.Ready, func() {
		ui.Show(func() bool { return d.Get().Err != nil }, func() {
			notLoaded(func() string {
				if err := d.Get().Err; err != nil {
					return nui.ErrText(err)
				}
				return ""
			})
		}, func() { view(ui.Untrack(d.Value)) })
	}, func() { nui.Loading() })
}

func notLoaded(why func() string) {
	nui.Empty(func() string { return nui.T("Could not load: {0}", why()) }, nil)
}

// saveName is the file name a deliverable saves as.
func saveName(d client.Deliverable) string {
	if d.Path != "" && !strings.Contains(d.Path, "://") {
		return path.Base(d.Path)
	}
	return d.Title
}

// find is deliverable id in w.
func find(w *client.Workspace, id string) (client.Deliverable, bool) {
	if w != nil {
		for _, d := range w.Deliverables {
			if d.ID == id {
				return d, true
			}
		}
	}
	return client.Deliverable{}, false
}

// copyText puts text on the clipboard and says so.
func copyText(p *nui.Page, text string) {
	ui.Current().WriteClipboard(text)
	p.App.Toast(nui.T("Copied"))
}
