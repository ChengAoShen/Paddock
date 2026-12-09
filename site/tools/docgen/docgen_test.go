package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// The committed pages are what docgen makes from site/docs-src and the
// agent programs' records: nothing edited by hand, nothing left stale.
func TestPagesAreCurrent(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	want, err := build(root)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, dir := range outDirs {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(root, path)
				have[rel] = true
			}
			return nil
		})
	}
	stale := false
	for path, b := range want {
		got, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || !bytes.Equal(got, b) {
			t.Errorf("%s is not what docgen makes", path)
			stale = true
		}
		delete(have, path)
	}
	for path := range have {
		t.Errorf("%s is not docgen's", path)
		stale = true
	}
	if stale {
		t.Log("run: go run ./site/tools/docgen (from the repository's root)")
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Hub and machines": "hub-and-machines", "Ask before changes (default)": "ask-before-changes-default", "额度池": "额度池"} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}
