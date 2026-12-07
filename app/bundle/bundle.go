// Package bundle holds the page bundle built into the shell: the frontend
// that Vite writes to dist/ (npm --prefix frontend run build). It is what
// the app serves until a newer, signed bundle is downloaded.
package bundle

import (
	"embed"
	"encoding/json"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Files returns the built-in pages and their version (dist/version.json).
// Before the frontend is built, the pages are a placeholder saying so.
func Files() (fs.FS, string) {
	sub, _ := fs.Sub(dist, "dist")
	var v struct {
		Version string `json:"version"`
	}
	if b, err := fs.ReadFile(sub, "version.json"); err == nil {
		_ = json.Unmarshal(b, &v)
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return placeholder{}, "0.0.0"
	}
	if v.Version == "" {
		v.Version = "0.0.0"
	}
	return sub, v.Version
}

type placeholder struct{}

func (placeholder) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}
