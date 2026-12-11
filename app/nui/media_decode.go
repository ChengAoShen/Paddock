package nui

import (
	"github.com/egoist/mygo/ui"
)

// DecodePicture is the one image decoder for every page of the app
// (conversation thumbnails, inline cards, zoom viewer, deliverables).
// Bitmaps scale down to maxSide when maxSide > 0; SVGs fall through to
// ui.DecodeImage so vector graphics render natively everywhere instead of
// turning into placeholder boxes on one page while working on another.
func DecodePicture(b []byte, maxSide int) (ui.ImageSource, int64, error) {
	if maxSide > 0 {
		if bmp, err := ui.DecodeBitmapScaled(b, maxSide); err == nil && bmp != nil {
			return bmp, bitmapBytes(bmp, 0), nil
		}
	} else {
		if bmp, err := ui.DecodeBitmap(b); err == nil && bmp != nil {
			return bmp, bitmapBytes(bmp, len(b)), nil
		}
	}
	img, err := ui.DecodeImage(b)
	if err != nil || img == nil {
		return nil, 0, err
	}
	if bmp, ok := img.(*ui.Bitmap); ok {
		return bmp, bitmapBytes(bmp, len(b)), nil
	}
	// Vector image (SVG): memory footprint is proportional to the source.
	return img, int64(len(b)), nil
}

func bitmapBytes(bmp *ui.Bitmap, kept int) int64 {
	if bmp == nil {
		return int64(kept)
	}
	w, h := bmp.Size()
	return int64(w)*int64(h)*4 + int64(kept)
}
