package store

import (
	"os"
	"path/filepath"
	"testing"
)

// A session started in a checkout Paddock cloned keeps "clone" as the
// checkout's source, whichever is recorded first.
func TestCheckoutSessionKeepsClone(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.ProjectForCheckout("local", "/x/proj", "", "clone")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectForCheckout("local", "/x/proj", "", "session"); err != nil {
		t.Fatal(err)
	}
	if c, err := s.Checkout(p.ID, "local"); err != nil || c.Source != "clone" {
		t.Fatalf("checkout %+v %v, want source clone", c, err)
	}
	if _, err := s.ProjectForCheckout("local", "/x/other", "", "session"); err != nil {
		t.Fatal(err)
	}
}

// The same folder under another spelling (a link in its path: macOS's
// /var and /private/var) is the same checkout: recorded by a session it
// keeps its path and "clone" (a CI runner's temp folder showed this).
func TestCheckoutSameFolderOtherSpelling(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "proj"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here")
	}
	viaLink, direct := filepath.Join(link, "proj"), filepath.Join(real, "proj")
	p, err := s.ProjectForCheckout("local", viaLink, "https://example.com/r.git", "clone")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectForCheckout("local", direct, "https://example.com/r.git", "session"); err != nil {
		t.Fatal(err)
	}
	if c, err := s.Checkout(p.ID, "local"); err != nil || c.Source != "clone" || c.Path != viaLink {
		t.Fatalf("checkout %+v %v, want clone at %s", c, err, viaLink)
	}
}
