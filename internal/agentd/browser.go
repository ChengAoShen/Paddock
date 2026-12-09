package agentd

import (
	"errors"
	"fmt"
)

// A conversation starts without the browser's tools: its agent is given
// one small tool that adds them, on the team bus (internal/mcpbus,
// browser.go). Meta.Browser records where that stands, so that a
// conversation that has used the browser has its tools again after the
// Hub restarts, and the page shows it.
const (
	BrowserReady = "ready" // it can have the browser; not used yet
	BrowserOn    = "on"    // its tools are added
)

// BrowserNote is the line the conversation shows when the browser's tools
// are added to it.
const BrowserNote = "Browser tools added"

// SetBrowser records what the session's browser is (Meta.Browser). When
// it turns on, the conversation says so.
func (m *Manager) SetBrowser(id, state string) error {
	if s := m.get(id); s != nil {
		s.mu.Lock()
		was := s.meta.Browser
		s.meta.Browser = state
		s.mu.Unlock()
		if was == state {
			return nil
		}
		s.save()
		if state == BrowserOn {
			s.publish(EventNotice, map[string]string{"message": BrowserNote, "note": "browser"})
		}
		return nil
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return fmt.Errorf("no session %s", id)
	}
	if meta.Browser == state {
		return nil
	}
	meta.Browser = state
	return m.store.Save(meta)
}

// AttachBrowser adds the browser's tools to a conversation by the
// person's hand (POST /v1/sessions/{id}/browser).
func (m *Manager) AttachBrowser(id string) error {
	meta, err := m.Session(id)
	if err != nil {
		return err
	}
	if meta.Browser == "" {
		return errors.New("this conversation has no browser: let agents use it on the Browser page (it needs Node.js), then start the conversation again")
	}
	return m.SetBrowser(id, BrowserOn)
}
