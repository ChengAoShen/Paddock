package deliverview

import (
	"context"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// title is a deliverable's title; the Hub's own English names for a tool's
// screenshot are translated.
func title(d client.Deliverable) string {
	switch d.Title {
	case "Screenshot":
		return nui.T(d.Title)
	}
	return d.Title
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// file reads a deliverable's bytes.
func file(p *nui.Page, d client.Deliverable) nui.Data[fileData] {
	ref := client.DeliverableRef(d)
	// the version is in the key: a workspace change alone reads nothing
	return nui.Load(p.App, nui.KeepPrefix+"file:"+ref+":"+itoa(d.Version), func(ctx context.Context, s client.Source) (fileData, error) {
		mime, b, err := s.File(ctx, ref)
		return fileData{mime: mime, data: b}, err
	})
}

type fileData struct {
	mime string
	data []byte
}

// image decodes an image deliverable, off the main thread.
func image(p *nui.Page, d client.Deliverable) nui.Data[ui.ImageSource] {
	ref := client.DeliverableRef(d)
	return nui.Load(p.App, nui.KeepPrefix+"image:"+ref+":"+itoa(d.Version), func(ctx context.Context, s client.Source) (ui.ImageSource, error) {
		_, b, err := s.File(ctx, ref)
		if err != nil {
			return nil, err
		}
		img, _, err := nui.DecodePicture(b, 0)
		return img, err
	})
}

// thumbOf decodes an image deliverable at most side pixels on its longer
// side, off the main thread: what a card or a strip shows, not the whole
// picture (a screenshot decoded whole is 20 MB and more). The version is
// in the key, so a workspace change alone neither reads nor decodes it
// again; a card off screen for 5 minutes lets it go (nui.App.markStale).
func thumbOf(p *nui.Page, d client.Deliverable, side int) nui.Data[ui.ImageSource] {
	ref := client.DeliverableRef(d)
	return nui.Load(p.App, nui.KeepPrefix+"thumb:"+itoa(side)+":"+ref+":"+itoa(d.Version), func(ctx context.Context, s client.Source) (ui.ImageSource, error) {
		_, b, err := s.File(ctx, ref)
		if err != nil {
			return nil, err
		}
		img, _, err := nui.DecodePicture(b, side)
		return img, err
	})
}

// saveName is the file name a deliverable saves as.
func saveName(d client.Deliverable) string {
	if d.Path != "" && !strings.Contains(d.Path, "://") {
		return path.Base(d.Path)
	}
	return d.Title
}
