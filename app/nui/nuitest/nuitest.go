// Package nuitest is what the view tests share: saving the pictures they
// render (NUI_SHOTS and the other *_SHOTS folders) for a person to look at.
package nuitest

import (
	"image"
	"image/png"
	"os"
	"testing"
)

// SavePNG writes img to path as a PNG; t fails when it cannot.
func SavePNG(t testing.TB, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
