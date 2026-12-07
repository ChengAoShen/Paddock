// Package edit changes agents' config files in place: one key at a time,
// leaving every other byte (comments, order, indentation) as it was.
//
// Each format (JSON/JSONC, TOML, YAML, dotenv) is opened as a Doc addressed
// by key paths. Values are Go values (string, bool, numbers, maps, slices),
// encoded in the file's own style, or Raw text taken from a Get, which is
// written back verbatim; that is how a wiring is undone key by key.
package edit

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Format names a config file syntax.
type Format string

const (
	JSON Format = "json" // JSON or JSONC (comments, trailing commas)
	TOML Format = "toml"
	YAML Format = "yaml"
	Env  Format = "env" // KEY=VALUE lines
)

// Raw is text in the document's own syntax, written as it is.
type Raw string

// Doc is an open config document.
type Doc interface {
	// Get returns the raw text of the value at path.
	Get(path ...string) (Raw, bool)
	// Has reports whether path names a value or a table/object.
	Has(path ...string) bool
	// Str returns the value at path decoded as a string.
	Str(path ...string) (string, bool)
	// Set writes v at path, creating parents as needed.
	Set(v any, path ...string) error
	// Delete removes path; a missing path is not an error.
	Delete(path ...string) error
	// Bytes is the document as it stands.
	Bytes() []byte
}

// Open parses data in format f. Empty data is an empty document.
func Open(f Format, data []byte) (Doc, error) {
	switch f {
	case JSON:
		return openJSON(data)
	case TOML:
		return openTOML(data)
	case YAML:
		return openYAML(data)
	case Env:
		return openEnv(data), nil
	}
	return nil, fmt.Errorf("edit: unknown format %q", f)
}

// FormatOf guesses a file's format from its name.
func FormatOf(path string) Format {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".toml":
		return TOML
	case ".yaml", ".yml":
		return YAML
	case ".env":
		return Env
	}
	if filepath.Base(path) == ".env" {
		return Env
	}
	return JSON
}

// Read returns a file's bytes; a missing file is nil with no error.
func Read(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

// WriteAtomic replaces path with data through a temp file and a rename in
// the same folder, so a reader never sees half a file. A symlinked config
// (dotfile managers) is written where the link leads, and the file keeps
// its permissions.
func WriteAtomic(path string, data []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".paddock-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op after the rename
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- helpers shared by the formats ----

// newline is the document's line ending.
func newline(b []byte) string {
	if bytes.Contains(b, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// lineStart is the offset of the line holding i.
func lineStart(b []byte, i int) int {
	for i > 0 && b[i-1] != '\n' {
		i--
	}
	return i
}

// lineEnd is the offset just past the newline ending the line holding i.
func lineEnd(b []byte, i int) int {
	for i < len(b) && b[i] != '\n' {
		i++
	}
	if i < len(b) {
		i++
	}
	return i
}

// indentAt is the leading whitespace of the line holding i.
func indentAt(b []byte, i int) string {
	s := lineStart(b, i)
	e := s
	for e < len(b) && (b[e] == ' ' || b[e] == '\t') {
		e++
	}
	return string(b[s:e])
}

// splice replaces b[from:to] with s.
func splice(b []byte, from, to int, s string) []byte {
	out := make([]byte, 0, len(b)-(to-from)+len(s))
	out = append(out, b[:from]...)
	out = append(out, s...)
	return append(out, b[to:]...)
}

// unit guesses one level of indentation from the first indented line.
func unit(b []byte) string {
	for _, l := range strings.Split(string(b), "\n") {
		t := strings.TrimLeft(l, " \t")
		if t == "" || len(t) == len(l) {
			continue
		}
		ind := l[:len(l)-len(t)]
		if ind[0] == '\t' {
			return "\t"
		}
		if len(ind) <= 8 {
			return ind
		}
	}
	return "  "
}

// nest wraps v in one map per key of rest: nest(["a","b"], 1) is {a:{b:1}}.
func nest(rest []string, v any) any {
	for i := len(rest) - 1; i >= 0; i-- {
		v = map[string]any{rest[i]: v}
	}
	return v
}
