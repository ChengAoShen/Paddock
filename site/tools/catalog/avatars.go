package main

// The entries' icons: the GitHub avatar of each entry's owner, small, in
// the app's library page (app/nui/pages/library/icons), so that opening
// Extensions asks the network for nothing. github.com/<owner>.png answers
// without a token and outside the API's quota. Each is squared, laid on
// white where it is see-through, brought to 64 px and kept as whichever of
// PNG and JPEG is smaller.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paddock/internal/library"
)

const (
	avatarBase = "https://github.com"
	avatarSide = 64
	// avatarMax bounds what all of them add to the app.
	avatarMax = 1 << 20
)

// avatarOwners are the owners of c's entries, in lower case.
func avatarOwners(c library.Catalog) []string {
	var out []string
	for _, it := range c.Items {
		o := it.Icon
		if o == "" {
			o, _, _ = strings.Cut(it.Repo, "/")
		}
		if o = strings.ToLower(o); o != "" {
			out = append(out, o)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// fetchAvatars brings the avatars of the published catalog's owners into
// cfg.icons: the missing ones, or with all every one again. One that
// cannot be fetched keeps what is there (else the app shows a letter), and
// the ones of owners gone from the catalog are removed.
func fetchAvatars(cfg config, base string, all bool, log io.Writer) error {
	var c library.Catalog
	if err := readJSON(filepath.Join(cfg.out, "v1.json"), &c); err != nil {
		return err
	}
	owners := avatarOwners(c)
	if err := os.MkdirAll(cfg.icons, 0o755); err != nil {
		return err
	}
	have, err := os.ReadDir(cfg.icons)
	if err != nil {
		return err
	}
	kept := map[string]bool{}
	for _, f := range have {
		if slices.Contains(owners, f.Name()) {
			kept[f.Name()] = true
		} else if err := os.Remove(filepath.Join(cfg.icons, f.Name())); err != nil {
			return err
		}
	}
	hc := &http.Client{Timeout: 30 * time.Second}
	got := 0
	for _, o := range owners {
		if kept[o] && !all {
			continue
		}
		b, err := avatar(hc, base, o)
		if err != nil {
			fmt.Fprintf(log, "avatar of %s: %v\n", o, err)
			continue
		}
		if err := os.WriteFile(filepath.Join(cfg.icons, o), b, 0o644); err != nil {
			return err
		}
		got++
	}
	total, n := int64(0), 0
	err = filepath.WalkDir(cfg.icons, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		total, n = total+fi.Size(), n+1
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(log, "%s: %d avatars for %d owners, %d fetched, %d bytes\n", cfg.icons, n, len(owners), got, total)
	if total > avatarMax {
		return fmt.Errorf("the avatars take %d bytes, over the %d the app allows", total, avatarMax)
	}
	return nil
}

func avatar(hc *http.Client, base, owner string) ([]byte, error) {
	resp, err := hc.Get(base + "/" + owner + ".png?size=128")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	src, _, err := image.Decode(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return smallIcon(src)
}

// smallIcon is src's middle square at avatarSide on white, encoded.
func smallIcon(src image.Image) ([]byte, error) {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	if side == 0 {
		return nil, errors.New("an empty picture")
	}
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	n := min(side, avatarSide)
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			// The mean of the pixels it covers.
			fx, tx := x0+x*side/n, x0+(x+1)*side/n
			fy, ty := y0+y*side/n, y0+(y+1)*side/n
			var r, g, bl, count uint64
			for sy := fy; sy < ty; sy++ {
				for sx := fx; sx < tx; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA() // premultiplied
					white := uint64(0xffff - ca)
					r, g, bl, count = r+uint64(cr)+white, g+uint64(cg)+white, bl+uint64(cb)+white, count+1
				}
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(r / count >> 8), uint8(g / count >> 8), uint8(bl / count >> 8), 255})
		}
	}
	var best []byte
	keep := func(b []byte, err error) error {
		if err == nil && (best == nil || len(b) < len(best)) {
			best = b
		}
		return err
	}
	var jp, pn bytes.Buffer
	err := jpeg.Encode(&jp, dst, &jpeg.Options{Quality: 88})
	if err := keep(jp.Bytes(), err); err != nil {
		return nil, err
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	err = enc.Encode(&pn, asPaletted(dst))
	return best, keep(pn.Bytes(), err)
}

// asPaletted is m with a palette when it has at most 256 colors, else m.
func asPaletted(m *image.RGBA) image.Image {
	seen := map[color.RGBA]uint8{}
	pal := make(color.Palette, 0, 256)
	out := image.NewPaletted(m.Rect, nil)
	for y := range m.Rect.Dy() {
		for x := range m.Rect.Dx() {
			c := m.RGBAAt(x, y)
			i, ok := seen[c]
			if !ok {
				if len(pal) == 256 {
					return m
				}
				i = uint8(len(pal))
				seen[c] = i
				pal = append(pal, c)
			}
			out.SetColorIndex(x, y, i)
		}
	}
	out.Palette = pal
	return out
}
