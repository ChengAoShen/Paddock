package lanshare

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// StoreFile keeps, on the lending Hub, each borrowing machine's limits
// and what it used, by its device id. Never a request or an answer.
const StoreFile = "sharepeers.json"

// Limits a borrowing machine may use a day (0: no limit).
type Limits struct {
	RequestsDay int   `json:"requests_day,omitempty"`
	TokensDay   int64 `json:"tokens_day,omitempty"`
}

// Use is what was used, a day or in all.
type Use struct {
	Date      string `json:"date,omitempty"` // YYYY-MM-DD, local time
	Requests  int    `json:"requests"`
	TokensIn  int64  `json:"tokens_in"`
	TokensOut int64  `json:"tokens_out"`
}

// Tokens is in and out together.
func (u Use) Tokens() int64 { return u.TokensIn + u.TokensOut }

type peerUse struct {
	Limits   Limits    `json:"limits"`
	Days     []Use     `json:"days,omitempty"` // the last keepDays days, oldest first
	Total    Use       `json:"total"`
	LastUsed time.Time `json:"last_used,omitzero"`
}

const keepDays = 31

// saveEvery bounds how often use is written while machines borrow: the
// disk stays quiet, and a crash loses at most this much of the counts.
const saveEvery = time.Minute

// Store is the lender's record of its borrowers.
type Store struct {
	path string

	mu    sync.Mutex
	peers map[string]*peerUse
	dirty bool
	saved time.Time
	now   func() time.Time
}

// OpenStore reads StoreFile under home (missing is empty).
func OpenStore(home string) *Store {
	s := &Store{path: filepath.Join(home, StoreFile), peers: map[string]*peerUse{}, now: time.Now}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.peers)
	}
	return s
}

func day(t time.Time) string { return t.Format("2006-01-02") }

func (s *Store) peer(id string) *peerUse {
	p := s.peers[id]
	if p == nil {
		p = &peerUse{}
		s.peers[id] = p
	}
	return p
}

// today is p's use today (the last day, when it is today).
func (p *peerUse) today(now time.Time) *Use {
	d := day(now)
	if n := len(p.Days); n > 0 && p.Days[n-1].Date == d {
		return &p.Days[n-1]
	}
	p.Days = append(p.Days, Use{Date: d})
	if len(p.Days) > keepDays {
		p.Days = p.Days[len(p.Days)-keepDays:]
	}
	return &p.Days[len(p.Days)-1]
}

// LimitError says a machine has used what it may today, and when it may
// again (local midnight).
type LimitError struct {
	What  string // "requests" or "tokens"
	Limit int64
	Until time.Time
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("this machine may use %d %s a day of the shared pool; it may again at %s",
		e.Limit, e.What, e.Until.Format("15:04"))
}

// Admit counts a request of machine id, or refuses it past a limit.
func (s *Store) Admit(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	p := s.peer(id)
	t := p.today(now)
	y, m, d := now.Date()
	midnight := time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())
	if l := p.Limits.RequestsDay; l > 0 && t.Requests >= l {
		return &LimitError{What: "requests", Limit: int64(l), Until: midnight}
	}
	if l := p.Limits.TokensDay; l > 0 && t.Tokens() >= l {
		return &LimitError{What: "tokens", Limit: l, Until: midnight}
	}
	t.Requests++
	p.Total.Requests++
	p.LastUsed = now
	s.touch(now)
	return nil
}

// Used adds the tokens an answer to machine id used.
func (s *Store) Used(id string, in, out int64) {
	if in == 0 && out == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	p := s.peer(id)
	t := p.today(now)
	t.TokensIn += in
	t.TokensOut += out
	p.Total.TokensIn += in
	p.Total.TokensOut += out
	s.touch(now)
}

// touch notes a change, written when saveEvery has passed since the last
// write (Flush writes the rest).
func (s *Store) touch(now time.Time) {
	s.dirty = true
	if now.Sub(s.saved) >= saveEvery {
		_ = s.saveLocked()
	}
}

// PeerUse is one machine's limits and use, for the list.
type PeerUse struct {
	Limits   Limits    `json:"limits"`
	Today    Use       `json:"today"`
	Total    Use       `json:"total"`
	LastUsed time.Time `json:"last_used,omitzero"`
}

// Get is machine id's limits and use.
func (s *Store) Get(id string) PeerUse {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.peers[id]
	if p == nil {
		return PeerUse{}
	}
	out := PeerUse{Limits: p.Limits, Total: p.Total, LastUsed: p.LastUsed}
	if n := len(p.Days); n > 0 && p.Days[n-1].Date == day(s.now()) {
		out.Today = p.Days[n-1]
	}
	return out
}

// SetLimits sets machine id's limits, written at once.
func (s *Store) SetLimits(id string, l Limits) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.peer(id).Limits = l
	s.dirty = true
	return s.saveLocked()
}

// Forget drops machine id (removed from the list).
func (s *Store) Forget(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.peers[id]; !ok {
		return nil
	}
	delete(s.peers, id)
	s.dirty = true
	return s.saveLocked()
}

// Flush writes what is not written yet.
func (s *Store) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	if !s.dirty {
		return nil
	}
	b, err := json.MarshalIndent(s.peers, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	s.dirty, s.saved = false, s.now()
	return nil
}
