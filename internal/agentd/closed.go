package agentd

import "net/http"

// Closer is an Extension that may close sessions for good (the Hub's
// hand-off: the conversation goes on in the session that took it over).
// Closed says why a session must not be resumed or prompted again, nil when
// it may.
type Closer interface {
	Closed(id string) error
}

// refusedClosed is the installed extension's Closed for id, as a 409.
func (m *Manager) refusedClosed(id string) error {
	x := m.extension()
	if x == nil {
		return nil
	}
	c, ok := x.(Closer)
	if !ok {
		return nil
	}
	if err := c.Closed(id); err != nil {
		return &httpError{http.StatusConflict, err}
	}
	return nil
}
