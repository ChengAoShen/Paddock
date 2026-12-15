// Package tempfiles sweeps what Paddock leaves in the system's temporary
// folder when a process ends before it tidies up: the app's copies of web
// deliverables (paddock-deliverables/<id>-<version>) and the folders the
// library and the save dialog make (paddock-skill-zip-*, paddock-skill-git-*,
// paddock-catalog-*, paddock-save-*). Only these names are touched, only
// when older than MaxAge, and a link is never followed nor removed. The
// Claude bridge's own folders (ClaudePrefix) go after a day, once the
// process that made them is gone (SweepClaude).
package tempfiles

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxAge is how old a leftover must be before it is removed.
const MaxAge = 7 * 24 * time.Hour

// Deliverables is the folder (in the temporary folder) of the app's copies
// of web deliverables, one folder per version.
const Deliverables = "paddock-deliverables"

// prefixes name the folders Paddock makes directly in the temporary folder
// and removes itself when it ends normally.
var prefixes = []string{"paddock-skill-zip-", "paddock-skill-git-", "paddock-catalog-", "paddock-save-"}

// Result is what a sweep removed.
type Result struct {
	Removed int   `json:"removed"`
	Bytes   int64 `json:"bytes"`
}

// Sweep removes the leftovers in os.TempDir() older than MaxAge at now,
// and the Claude bridge's left by a process that is gone (SweepClaude).
func Sweep(now time.Time) Result {
	r := SweepDir(os.TempDir(), now)
	r.Removed += sweepClaude(os.TempDir(), now)
	return r
}

// SweepDir is Sweep in dir.
func SweepDir(dir string, now time.Time) Result {
	var r Result
	ents, err := os.ReadDir(dir)
	if err != nil {
		return r
	}
	old := func(fi fs.FileInfo) bool { return now.Sub(fi.ModTime()) >= MaxAge }
	remove := func(path string) {
		n := Size(path)
		if os.RemoveAll(path) == nil {
			r.Removed++
			r.Bytes += n
		}
	}
	for _, e := range ents {
		name := e.Name()
		path := filepath.Join(dir, name)
		fi, err := os.Lstat(path)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if name == Deliverables {
			// each version's folder by its own age; the folder itself stays
			subs, _ := os.ReadDir(path)
			for _, s := range subs {
				sp := filepath.Join(path, s.Name())
				if si, err := os.Lstat(sp); err == nil && si.Mode()&os.ModeSymlink == 0 && now.Sub(newest(sp, si.ModTime())) >= MaxAge {
					remove(sp)
				}
			}
			continue
		}
		for _, p := range prefixes {
			if strings.HasPrefix(name, p) && len(name) > len(p) && old(fi) {
				remove(path)
				break
			}
		}
	}
	return r
}

// newest is the latest modification under path (a copy written again
// into its old folder counts as new).
func newest(path string, t time.Time) time.Time {
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil {
			if fi, err := d.Info(); err == nil && fi.ModTime().After(t) {
				t = fi.ModTime()
			}
		}
		return nil
	})
	return t
}

// Bytes is how much Paddock's leftovers in os.TempDir() hold now (any age),
// the Claude bridge's folders (paddock-claude-*) included.
func Bytes() int64 {
	dir := os.TempDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var n int64
	for _, e := range ents {
		name := e.Name()
		ours := name == Deliverables || strings.HasPrefix(name, "paddock-claude-")
		for _, p := range prefixes {
			ours = ours || strings.HasPrefix(name, p)
		}
		if ours && e.IsDir() && e.Type()&os.ModeSymlink == 0 {
			n += Size(filepath.Join(dir, name))
		}
	}
	return n
}

// Size is the bytes of the regular files under path (links not followed).
func Size(path string) int64 {
	var n int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}
