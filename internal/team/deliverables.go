package team

import (
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/store"
)

// deliverableKinds maps file extensions Paddock picks up by itself to
// deliverable kinds.
var deliverableKinds = map[string]string{
	".png": "image", ".jpg": "image", ".jpeg": "image", ".gif": "image", ".webp": "image", ".svg": "image",
	".pdf": "pdf", ".html": "html", ".htm": "html", ".md": "markdown",
}

func kindOf(path string) string {
	if k, ok := deliverableKinds[strings.ToLower(filepath.Ext(path))]; ok {
		return k
	}
	return "file"
}

func mimeOf(path string, data []byte) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return "text/markdown"
	case ".svg":
		return "image/svg+xml"
	}
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); t != "" {
		if i := strings.IndexByte(t, ';'); i >= 0 {
			t = t[:i]
		}
		return t
	}
	return ""
}

// noiseDirs are folders whose files are never picked up by themselves:
// dependencies, caches and build output (presenting one still works).
var noiseDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"__pycache__": true, "venv": true,
}

// noise reports whether a file a tool wrote sits in a dependency, cache,
// build or hidden folder (or is hidden itself), judged by its path inside
// the session's folder (by the whole path when outside it).
func noise(dir, p string) bool {
	rel := p
	if dir != "" {
		if r, err := filepath.Rel(dir, p); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			rel = r
		}
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if noiseDirs[part] || (strings.HasPrefix(part, ".") && part != "." && part != "..") {
			return true
		}
	}
	return false
}

// inside reports whether p is dir or a path under it (links resolved on
// either side when they can be).
func inside(dir, p string) bool {
	if dir == "" {
		return false
	}
	under := func(d, q string) bool {
		r, err := filepath.Rel(d, q)
		return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
	}
	if under(filepath.Clean(dir), filepath.Clean(p)) {
		return true
	}
	rd, err := filepath.EvalSymlinks(dir)
	if err != nil {
		rd = dir
	}
	rp, err := filepath.EvalSymlinks(p)
	if err != nil {
		rp = p
	}
	return under(rd, rp)
}

// tempDirs are folders for temporary files: what lies there is never a
// deliverable by itself.
func tempDirs() []string {
	return []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}
}

// inTemp reports whether p is in a temporary folder.
func inTemp(p string) bool {
	if p == "" || !filepath.IsAbs(p) {
		return false
	}
	for _, d := range tempDirs() {
		if d != "" && inside(d, p) {
			return true
		}
	}
	return false
}

// autoPick reports whether a file a tool wrote is picked up by itself:
// images, PDFs and pages in the session's folder, outside its dependency,
// build and hidden folders (and outside temporary folders, unless the
// session's folder is one). Markdown, and anything elsewhere, becomes a
// deliverable only when presented.
func autoPick(dir, p string) bool {
	k, ok := deliverableKinds[strings.ToLower(filepath.Ext(p))]
	if !ok || k == "markdown" {
		return false
	}
	return inside(dir, p) && !noise(dir, p) && (inTemp(dir) || !inTemp(p))
}

// workingFile reports whether a deliverable is a working file a tool
// wrote and no one presented: Markdown, or a file in a temporary folder.
// Old rows of these are left out of lists and counts (not deleted).
func workingFile(d store.Deliverable) bool {
	if d.Path == "" || len(d.Versions) == 0 {
		return false
	}
	for _, v := range d.Versions {
		if v.Source != "auto" {
			return false
		}
	}
	return d.Kind == "markdown" || inTemp(d.Path)
}

// withoutWorkingFiles drops workingFile ones from a list.
func withoutWorkingFiles(list []store.Deliverable) []store.Deliverable {
	out := list[:0]
	for _, d := range list {
		if !workingFile(d) {
			out = append(out, d)
		}
	}
	return out
}

// remote reports whether a session runs on another machine (a node).
func remote(x store.Session) bool { return x.Device != "" && x.Device != "local" }

// readSessionFile reads a file in a session's working directory, through
// agentd when the session runs on another machine.
func (h *Hub) readSessionFile(x store.Session, p string) (string, []byte, error) {
	if remote(x) {
		data, err := h.m.ReadFile(x.ID, p)
		if err != nil {
			return "", nil, fmt.Errorf("%s: %w", p, err)
		}
		return p, data, nil
	}
	full, err := acp.Confine(x.Dir, p)
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", p, err)
	}
	data, err := os.ReadFile(full)
	return full, data, err
}
