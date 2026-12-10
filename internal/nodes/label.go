package nodes

import (
	"errors"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"
)

// SetLabel renames a machine as shown ("local" is the Hub itself); its
// id, which sessions refer to, stays. An empty label goes back to the
// default (the computer's name, or the node's id).
func (h *Hub) SetLabel(name, label string) error {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > 64 {
		return errors.New("a name of 64 characters at most")
	}
	if name == "local" {
		path := filepath.Join(h.opts.Home, "nodes", "local-label")
		if label == "" {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(label+"\n"), 0o600)
	}
	n := h.node(name)
	if n == nil {
		return errors.New("no node " + name)
	}
	n.mu.Lock()
	n.rec.Label = label
	rec := n.rec
	n.mu.Unlock()
	return h.reg.put(rec)
}

// localLabel is the Hub's own name as shown: the one the user gave, else
// the computer's name.
func (h *Hub) localLabel() string {
	if b, err := os.ReadFile(filepath.Join(h.opts.Home, "nodes", "local-label")); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			return s
		}
	}
	return ComputerName()
}

// ComputerName is the name the system shows for this computer (macOS's
// Sharing name), else the host name without ".local".
func ComputerName() string { return computerName() }

var computerName = sync.OnceValue(func() string {
	if runtime.GOOS == "darwin" {
		if out, err := proc.Hide(exec.Command("scutil", "--get", "ComputerName")).Output(); err == nil {
			if s := strings.TrimSpace(string(out)); s != "" {
				return s
			}
		}
	}
	host, _ := os.Hostname()
	return strings.TrimSuffix(host, ".local")
})
