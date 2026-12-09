package pairing

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The Hub reads the registry every two seconds: a file that did not change
// is not read again under the lock (no lock file made and removed each
// time), and a change by another process is seen at the next read.
func TestRegistryReadUnchanged(t *testing.T) {
	dir := t.TempDir()
	h, _ := NewHub("h")
	reg, other := OpenRegistry(dir), OpenRegistry(dir)
	pair := func(r *Registry, name string) {
		off, err := r.CreateOffer(h, OfferOptions{Addrs: []string{"x:1"}})
		if err != nil {
			t.Fatal(err)
		}
		d, _ := NewDevice(name)
		if _, err := r.CompletePairing(PairRequest{OfferID: off.ID, PublicKey: d.Noise.Public, Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	idOf := func(name string) string {
		list, _ := other.Devices()
		for _, d := range list {
			if d.Name == name {
				return d.ID
			}
		}
		t.Fatalf("no device %q", name)
		return ""
	}
	pair(other, "one")
	if list, err := reg.Devices(); err != nil || len(list) != 1 {
		t.Fatalf("%v %+v", err, list)
	}
	// another process holds the lock: a read of the unchanged file does
	// not wait for it
	lock := filepath.Join(dir, DevicesFile) + ".lock"
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if list, err := reg.Devices(); err != nil || len(list) != 1 || time.Since(start) > time.Second {
		t.Fatalf("unchanged read: %v %+v after %v", err, list, time.Since(start))
	}
	os.Remove(lock)
	pair(other, "two")
	if list, err := reg.Devices(); err != nil || len(list) != 2 {
		t.Fatalf("a change not seen: %v %+v", err, list)
	}
	// a change that keeps the file's size (view and full are both 4
	// letters) is seen too
	if err := other.SetPerm(idOf("one"), PermView); err != nil {
		t.Fatal(err)
	}
	reg.Devices()
	if err := other.SetPerm(idOf("one"), PermFull); err != nil {
		t.Fatal(err)
	}
	list, _ := reg.Devices()
	for _, d := range list {
		if d.Name == "one" && d.Perm != PermFull {
			t.Fatalf("a permission change not seen: %+v", d)
		}
	}
}
