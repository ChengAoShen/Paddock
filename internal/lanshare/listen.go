package lanshare

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ListenFile is what the Hub's own sharing listener is doing, written by
// the Hub (which opens it) and read by the gateway (which reports it): the
// two may be separate processes, and only the Hub knows whether the port
// it listens on is its own. Written when that changes, never at rest.
const ListenFile = "share-listen.json"

// Listen is the Hub's sharing listener: where it listens, or why it does
// not (the switch is then turned off: the person turns it on to retry).
type Listen struct {
	Addr  string    `json:"addr,omitempty"` // where it listens
	Port  int       `json:"port,omitempty"`
	InUse bool      `json:"in_use,omitempty"` // the port is another program's
	Error string    `json:"error,omitempty"`  // why it does not listen (or stopped)
	At    time.Time `json:"at"`
}

// LoadListen reads the Hub's listener state; none when it has not opened
// one.
func LoadListen(home string) Listen {
	var l Listen
	if b, err := os.ReadFile(filepath.Join(home, ListenFile)); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

// SaveListen records the Hub's listener state.
func SaveListen(home string, l Listen) error {
	if l.At.IsZero() {
		l.At = time.Now().UTC()
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	path := filepath.Join(home, ListenFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ClearListen removes the record: the Hub listens no more.
func ClearListen(home string) error {
	err := os.Remove(filepath.Join(home, ListenFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// AddrInUse says whether err is a listen refused because another program
// holds the address.
func AddrInUse(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	s := strings.ToLower(err.Error())
	// Windows: WSAEADDRINUSE, "Only one usage of each socket address…"
	return strings.Contains(s, "address already in use") || strings.Contains(s, "only one usage of each socket address")
}
