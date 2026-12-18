package claudetui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tinyWebP is a 1 by 1 WebP (the standard library writes none).
const tinyWebP = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

// TestRealPromptTakesImages drives the real Claude Code's interactive mode:
// words, then a PNG, a JPEG, a GIF and a WebP pasted as their paths, each
// shown taken as "[Image #n]". Nothing is sent, so no model is asked.
// Skipped unless PADDOCK_REAL_CLAUDE names the claude binary; set
// CLAUDE_CONFIG_DIR to try an account's config folder. It runs in a
// temporary folder, which Claude Code then lists in its config's
// .claude.json "projects": remove that entry afterwards.
func TestRealPromptTakesImages(t *testing.T) {
	bin := os.Getenv("PADDOCK_REAL_CLAUDE")
	if bin == "" {
		t.Skip("PADDOCK_REAL_CLAUDE is not set")
	}
	work, images := t.TempDir(), t.TempDir()
	box := image.NewPaletted(image.Rect(0, 0, 16, 16), color.Palette{color.RGBA{200, 30, 30, 255}})
	var p, j, g bytes.Buffer
	if png.Encode(&p, box) != nil || jpeg.Encode(&j, box, nil) != nil || gif.Encode(&g, box, nil) != nil {
		t.Fatal("encode")
	}
	w, _ := base64.StdEncoding.DecodeString(tinyWebP)
	var pieces []Piece
	pieces = append(pieces, Piece{Text: "what colours are these?\n\n"})
	for i, b := range [][]byte{p.Bytes(), j.Bytes(), g.Bytes(), w} {
		f := filepath.Join(images, fmt.Sprintf("image-%d%s", i+1, []string{".png", ".jpg", ".gif", ".webp"}[i]))
		if err := os.WriteFile(f, b, 0o600); err != nil {
			t.Fatal(err)
		}
		pieces = append(pieces, Piece{Image: f})
	}
	term, err := StartTerm(bin, []string{"--model", "haiku", "--permission-mode", "default"}, Env(os.Environ(), nil), work)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Stop()
	d := NewDriver(term, nil, images)
	if err := d.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.toPrompt(); err != nil {
		t.Fatal(err)
	}
	marker := 0
	for _, pc := range pieces {
		if pc.Image == "" {
			marker, err = d.typeText(pasteable(pc.Text), marker)
		} else {
			marker, err = d.pasteImage(pc.Image, marker)
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, d.T.Now())
		}
	}
	if marker != 4 || !strings.Contains(d.Prompt(), "[Image #4]") {
		t.Fatalf("marker %d, prompt %q", marker, d.Prompt())
	}
	t.Logf("prompt: %s", d.Prompt())
	_ = d.T.Keys("\x03\x03") // the words go unsent
}
