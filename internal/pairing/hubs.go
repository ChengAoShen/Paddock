package pairing

import (
	"path/filepath"
	"sort"
	"time"
)

// HubRecord is what a device remembers about a Hub it paired with.
type HubRecord struct {
	ID         string    `json:"id"`   // Hub Ed25519 key: relay room
	Name       string    `json:"name"` // Hub's name
	Key        string    `json:"key"`  // Hub X25519 static key
	Addrs      []string  `json:"addrs,omitempty"`
	Relay      string    `json:"relay,omitempty"`
	RelayToken string    `json:"relay_token,omitempty"` // dev:<id> token
	DeviceID   string    `json:"device_id"`
	Perm       Perm      `json:"perm"`
	PairedAt   time.Time `json:"paired_at"`
}

// KeyBytes is the decoded Hub static key.
func (h *HubRecord) KeyBytes() []byte { k, _ := DecodeKey(h.Key); return k }

// Hubs is a device's list of paired Hubs, kept in HubsFile.
type Hubs struct{ path string }

// OpenHubs uses dir/hubs.json.
func OpenHubs(dir string) *Hubs { return &Hubs{path: filepath.Join(dir, HubsFile)} }

type hubsFile struct {
	Hubs []*HubRecord `json:"hubs"`
}

// List returns the paired Hubs, most recent first.
func (s *Hubs) List() ([]HubRecord, error) {
	var f hubsFile
	if err := withLock(s.path, func() error { return readJSON(s.path, &f) }); err != nil {
		return nil, err
	}
	out := make([]HubRecord, 0, len(f.Hubs))
	for _, h := range f.Hubs {
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PairedAt.After(out[j].PairedAt) })
	return out, nil
}

// Get returns one Hub by ID, or the most recent one for "".
func (s *Hubs) Get(id string) (*HubRecord, error) {
	list, err := s.List()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if id == "" || list[i].ID == id || list[i].Name == id {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// Put adds or replaces a Hub record.
func (s *Hubs) Put(h HubRecord) error {
	return withLock(s.path, func() error {
		var f hubsFile
		if err := readJSON(s.path, &f); err != nil {
			return err
		}
		for i, x := range f.Hubs {
			if x.ID == h.ID {
				f.Hubs[i] = &h
				return writeJSON(s.path, &f)
			}
		}
		f.Hubs = append(f.Hubs, &h)
		return writeJSON(s.path, &f)
	})
}

// Update edits a Hub record in place.
func (s *Hubs) Update(id string, fn func(h *HubRecord)) error {
	return withLock(s.path, func() error {
		var f hubsFile
		if err := readJSON(s.path, &f); err != nil {
			return err
		}
		for _, x := range f.Hubs {
			if x.ID == id {
				fn(x)
				return writeJSON(s.path, &f)
			}
		}
		return ErrNotFound
	})
}

// Remove forgets a Hub.
func (s *Hubs) Remove(id string) error {
	return withLock(s.path, func() error {
		var f hubsFile
		if err := readJSON(s.path, &f); err != nil {
			return err
		}
		for i, x := range f.Hubs {
			if x.ID == id {
				f.Hubs = append(f.Hubs[:i], f.Hubs[i+1:]...)
				return writeJSON(s.path, &f)
			}
		}
		return ErrNotFound
	})
}
