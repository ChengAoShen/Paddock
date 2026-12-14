package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"paddock/internal/pool"
)

// The stickies are kept on disk beside the state file (stickies.json), so
// a Hub restarted mid-conversation sends its next turn to the account that
// holds its prompt cache rather than wherever routing would start a new
// one (magpie's affinity save). At most stickMax, the newest, each kept
// stickTTL as in memory; written a moment after a change (stickSaveDelay),
// not on every request.

const stickMax = 4096

var stickSaveDelay = 2 * time.Second

// stickiesFile is where the stickies of a gateway whose state is saved at
// statePath are kept.
func stickiesFile(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "stickies.json")
}

type stickDoc struct {
	Key      string    `json:"key"`
	Provider string    `json:"provider"`
	Model    string    `json:"model"`
	Account  string    `json:"account"`
	Tier     string    `json:"tier,omitempty"`
	Via      string    `json:"via,omitempty"`
	At       time.Time `json:"at"`
}

// open reads the stickies saved at path, those not expired, and saves
// there from then on.
func (s *stickies) open(path string) {
	var docs []stickDoc
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &docs)
	}
	now := pool.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = path
	for _, d := range docs {
		if d.Key == "" || now.Sub(d.At) > stickTTL {
			continue
		}
		if cur, ok := s.m[d.Key]; ok && !cur.at.Before(d.At) {
			continue
		}
		s.m[d.Key] = stick{provider: d.Provider, model: d.Model, account: d.Account, tier: d.Tier, via: d.Via, at: d.At}
	}
}

// changedLocked schedules a save, once, stickSaveDelay from now. s.mu is held.
func (s *stickies) changedLocked() {
	if s.path == "" || s.pending {
		return
	}
	s.pending = true
	time.AfterFunc(stickSaveDelay, func() { _ = s.save() })
}

// save writes the live stickies, the newest stickMax, atomically.
func (s *stickies) save() error {
	now := pool.Now()
	s.mu.Lock()
	path := s.path
	s.pending = false
	docs := make([]stickDoc, 0, len(s.m))
	for k, v := range s.m {
		if now.Sub(v.at) > stickTTL {
			continue
		}
		docs = append(docs, stickDoc{Key: k, Provider: v.provider, Model: v.model, Account: v.account, Tier: v.tier, Via: v.via, At: v.at})
	}
	s.mu.Unlock()
	if path == "" {
		return nil
	}
	slices.SortFunc(docs, func(a, b stickDoc) int { return b.At.Compare(a.At) })
	if len(docs) > stickMax {
		docs = docs[:stickMax]
	}
	b, err := json.Marshal(docs)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
