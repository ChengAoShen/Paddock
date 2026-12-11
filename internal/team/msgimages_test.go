package team

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"paddock/internal/store"
)

func TestMessageImagePaths(t *testing.T) {
	text := "Saved ![chart](out/chart.png) and [see](plots/a.JPG), `x/b.webp`, also /abs/c.svg.\n" +
		"Not these: ![r](https://example.com/r.png) data:image/png;base64,AAAA.png file:///etc/x.png notes.md\n" +
		"Again out/chart.png and shots/d.jpeg."
	got := messageImagePaths(text)
	want := []string{"out/chart.png", "plots/a.JPG", "x/b.webp", "/abs/c.svg", "shots/d.jpeg"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	var many []string
	for i := 0; i < 10; i++ {
		many = append(many, fmt.Sprintf("i%d.png", i))
	}
	if got := messageImagePaths(strings.Join(many, " ")); len(got) != maxMessageImages {
		t.Errorf("cap: %v", got)
	}
}

func TestWorkspaceImage(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	write := func(p string, n int) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "out/chart.png"), 8)
	write(filepath.Join(outside, "secret.png"), 8)
	write(filepath.Join(root, "big.png"), maxMessageImage+1)
	os.Symlink(outside, filepath.Join(root, "link"))
	os.Symlink(filepath.Join(outside, "secret.png"), filepath.Join(root, "out/s.png"))
	row := store.Session{Dir: root}
	cases := map[string]bool{
		"out/chart.png":                      true,
		filepath.Join(root, "out/chart.png"): true,
		"missing.png":                        false,
		"big.png":                            false,
		"../" + filepath.Base(outside) + "/secret.png": false,
		filepath.Join(outside, "secret.png"):           false,
		"link/secret.png":                              false,
		"out/s.png":                                    false,
		"out":                                          false,
	}
	for p, ok := range cases {
		if got := workspaceImage(row, p) != ""; got != ok {
			t.Errorf("%s: accepted %v, want %v", p, got, ok)
		}
	}
	// The worktree is part of the workspace.
	wt := t.TempDir()
	write(filepath.Join(wt, "w.png"), 8)
	if got := workspaceImage(store.Session{Dir: root, Worktree: wt}, "w.png"); got != filepath.Join(wt, "w.png") {
		t.Errorf("worktree: %q", got)
	}
}

func TestMessageImagesDeliver(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.png"), []byte("\x89PNG\r\n\x1a\nA"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.png"), []byte("\x89PNG\r\n\x1a\nB"), 0o644)
	e.put(t, store.Session{ID: "s1", Dir: dir})
	row := e.row(t, "s1")
	// A tool call made a.png first.
	if _, err := e.h.dlv.deliverFile(row, filepath.Join(dir, "a.png"), "", "auto"); err != nil {
		t.Fatal(err)
	}
	msg := store.Message{Content: []store.Block{{Type: "text", Text: "Done: ![a](a.png) and `b.png`, but not http://x.io/c.png or ../nope.png"}}}
	e.h.deliverMessageImages(row, msg)
	e.h.deliverMessageImages(row, msg) // unchanged: no new version
	ds, _ := e.h.db.Deliverables("", "s1")
	if len(ds) != 2 {
		t.Fatalf("deliverables %+v", ds)
	}
	for _, d := range ds {
		if d.Latest != 1 || d.Kind != "image" {
			t.Errorf("%+v", d)
		}
		src := d.Versions[0].Source
		// a.png, written by a tool, counts as delivered once named.
		if src != "message" || d.Versions[0].PresentedBy != "s1" {
			t.Errorf("%s source %q", d.Path, src)
		}
	}
	// A changed file is a new version.
	os.WriteFile(filepath.Join(dir, "b.png"), []byte("\x89PNG\r\n\x1a\nB2"), 0o644)
	e.h.deliverMessageImages(row, msg)
	ds, _ = e.h.db.Deliverables("", "s1")
	for _, d := range ds {
		if strings.HasSuffix(d.Path, "b.png") && d.Latest != 2 {
			t.Errorf("b.png latest %d", d.Latest)
		}
	}
}
