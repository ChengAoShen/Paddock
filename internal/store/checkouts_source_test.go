package store

import (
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
