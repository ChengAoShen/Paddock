package agentd

import (
	"errors"
	"fmt"
)

// A conversation that may use the browser has one small tool for it from
// the start, on the team bus (internal/mcpbus, browser.go); its tool list
// never changes. Meta.Browser records whether it has used the browser,
// for the page.
const (
	BrowserReady = "ready" // it can have the browser; not used yet
	BrowserOn    = "on"    // it used the browser (or the person turned it on)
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

// AttachBrowser turns the browser on for a conversation by the person's
// hand (POST /v1/sessions/{id}/browser); its tools stay the same.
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
