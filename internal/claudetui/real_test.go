package claudetui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
			marker, err = d.typeText(splitTexts([]string{pasteable(pc.Text)})[0], marker)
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

// TestRealLongConversation tells the real Claude Code a conversation as
// long as one compacted at 1M tokens (2.2 MB of words, 36 images among
// them), against a stand-in API, in a config folder of its own: no account
// and no model is used. It says how long the prompt took to send it, and
// fails past two minutes or when words went missing. Skipped unless
// PADDOCK_REAL_CLAUDE names the claude binary.
func TestRealLongConversation(t *testing.T) {
	bin := os.Getenv("PADDOCK_REAL_CLAUDE")
	if bin == "" {
		t.Skip("PADDOCK_REAL_CLAUDE is not set")
	}
	got := make(chan string, 8)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		t.Logf("%s: %d bytes, %d images", r.URL, len(b), strings.Count(string(b), `"type":"image"`))
		// the turn itself, not a side request (a title) told the words
		if len(b) > 1<<20 && strings.Contains(string(b), `"type":"image"`) {
			select {
			case got <- string(b):
			default:
			}
		}
		http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"stand-in"}}`, 400)
	}))
	defer api.Close()
	work, _ := filepath.EvalSymlinks(t.TempDir())
	images, config := t.TempDir(), t.TempDir()
	b, _ := json.Marshal(map[string]any{"hasCompletedOnboarding": true, "theme": "dark",
		"projects": map[string]any{work: map[string]any{"hasTrustDialogAccepted": true}}})
	if err := os.WriteFile(filepath.Join(config, ".claude.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	box := image.NewPaletted(image.Rect(0, 0, 16, 16), color.Palette{color.RGBA{200, 30, 30, 255}})
	var pic bytes.Buffer
	_ = png.Encode(&pic, box)
	var pieces []Piece
	n := 0
	for i := range 37 {
		var text strings.Builder
		for text.Len() < 60<<10 {
			n++
			fmt.Fprintf(&text, "mark%06d: 这是对话里的一行 and some of a tool's output, as long as a line is.\n", n)
		}
		pieces = append(pieces, Piece{Text: text.String()})
		if i < 36 {
			f := filepath.Join(images, fmt.Sprintf("image-%d.png", i))
			if err := os.WriteFile(f, pic.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			pieces = append(pieces, Piece{Image: f})
		}
	}
	env := Env(os.Environ(), []string{"CLAUDE_CONFIG_DIR=" + config, "ANTHROPIC_BASE_URL=" + api.URL, "ANTHROPIC_AUTH_TOKEN=stand-in",
		"DISABLE_AUTO_COMPACT=1", "DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		// as the bridge sets it: else a title is asked for too, told every word
		"CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1"},
		"ANTHROPIC_CUSTOM_HEADERS", "CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SSE_PORT", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_CHILD_SESSION")
	term, err := StartTerm(bin, []string{"--model", "claude-opus-5-6[1m]", "--permission-mode", "default", "--tools", ""}, env, work)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Stop()
	d := NewDriver(term, nil, images)
	if err := d.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	sent := make(chan error, 1)
	go func() { sent <- d.Send(pieces) }()
	select {
	case body := <-got:
		took := time.Since(start)
		missing := 0
		for i := 1; i <= n; i++ {
			if !strings.Contains(body, fmt.Sprintf("mark%06d", i)) {
				missing++
			}
		}
		t.Logf("sent in %s: %d bytes, %d of %d lines missing, %d images", took, len(body), missing, n, strings.Count(body, `"type":"image"`))
		if missing > 0 || took > 2*time.Minute {
			t.Fail()
		}
	case err := <-sent:
		t.Fatalf("not sent after %s: %v\nPROMPT %q\nSCREEN\n%s", time.Since(start), err, d.Prompt(), term.Now())
	case <-time.After(6 * time.Minute):
		t.Fatalf("nothing sent in 6 minutes\n%s", term.Now())
	}
}
