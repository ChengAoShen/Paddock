package tempfiles

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Only Paddock's own names older than a week go; a deliverable copy
// folder goes by its own age and the folder holding them stays; a link
// and other programs' folders are never touched.
func TestSweepDir(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := now.Add(-8 * 24 * time.Hour)
	mk := func(rel string, mod time.Time) string {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "f"), []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(filepath.Join(p, "f"), mod, mod)
		_ = os.Chtimes(p, mod, mod)
		return p
	}
	oldCopy := mk(filepath.Join(Deliverables, "d1-1"), old)
	newCopy := mk(filepath.Join(Deliverables, "d2-1"), now)
	oldZip := mk("paddock-skill-zip-123", old)
	newZip := mk("paddock-save-9", now)
	other := mk("someone-else", old)
	bare := mk("paddock-catalog-", old) // the prefix alone is not ours
	target := mk("target", old)
	if err := os.Symlink(target, filepath.Join(dir, "paddock-save-link")); err != nil {
		t.Fatal(err)
	}

	r := SweepDir(dir, now)
	if r.Removed != 2 || r.Bytes != 10 {
		t.Errorf("result %+v", r)
	}
	for p, gone := range map[string]bool{oldCopy: true, oldZip: true, newCopy: false, newZip: false, other: false, bare: false, target: false,
		filepath.Join(dir, Deliverables): false, filepath.Join(dir, "paddock-save-link"): false} {
		_, err := os.Lstat(p)
		if gone != os.IsNotExist(err) {
			t.Errorf("%s: gone %v, want %v", p, !gone, gone)
		}
	}
}
