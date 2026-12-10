package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// What conversation records (internal/team, docs/archive/CONCEPTS-愿景-2026-11.md §5.4) need from
// agentd: retitling a session, removing one for good, and knowing when a
// session's agent runs in its own terminal interface (turns typed there
// are read from the agent's history into the conversation tree).

// TerminalObserver is an optional interface of the Extension: it is told
// when a local session enters terminal mode (on) — the agent's interface
// is running, continuing the conversation conv — and when the interface
// has exited (off).
type TerminalObserver interface {
	TerminalMode(meta Meta, conv string, on bool)
}

func (m *Manager) terminalMode(meta Meta, conv string, on bool) {
	if o, ok := m.extension().(TerminalObserver); ok {
		o.TerminalMode(meta, conv, on)
	}
}

// SetTitle changes a session's title (on its machine for a node's).
func (m *Manager) SetTitle(ctx context.Context, id, title string) (Meta, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Meta{}, badRequest(errors.New("give a title"))
	}
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return Meta{}, err
		}
		var meta Meta
		if err := api.Do(ctx, "PUT", "/v1/sessions/"+local+"/title", map[string]string{"title": title}, &meta); err != nil {
			return meta, err
		}
		return remoteMeta(id, meta, m), nil
	}
	if s := m.get(id); s != nil {
		s.mu.Lock()
		s.meta.Title, s.meta.TitleKept = title, true
		s.mu.Unlock()
		s.save()
		return s.Meta(), nil
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return Meta{}, notFound(fmt.Errorf("no session %s", id))
	}
	meta.Title, meta.TitleKept, meta.Updated = title, true, time.Now().UTC()
	if err := m.store.Save(meta); err != nil {
		return meta, err
	}
	return m.termStatus(meta), nil
}

// Remove deletes a session for good: its agent is stopped, its terminals
// killed, and its directory (meta, event log, agent log) and index entry
// removed. A node's session is removed from the Hub's copy only; the
// node keeps its own until removed there.
func (m *Manager) Remove(ctx context.Context, id string) error {
	if !validID(id) {
		return badRequest(fmt.Errorf("bad session id %q", id))
	}
	if m.remote(id) == nil {
		if s := m.get(id); s != nil {
			s.stop()
		}
		m.mu.Lock()
		var ts []*Term
		for k, t := range m.terms {
			if strings.HasPrefix(k, id+"/") {
				ts = append(ts, t)
				delete(m.terms, k)
			}
		}
		m.mu.Unlock()
		for _, t := range ts {
			t.mu.Lock()
			t.onExit = nil
			t.mu.Unlock()
			t.Kill()
		}
	}
	m.views.forget(id)
	return m.store.Remove(id)
}

// Remove deletes a session's directory and index entry.
func (s *Store) Remove(id string) error {
	if !validID(id) {
		return fmt.Errorf("bad session id %q", id)
	}
	if err := os.RemoveAll(s.Dir(id)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.readIndex()
	if err != nil {
		return err
	}
	out := list[:0]
	found := false
	for _, x := range list {
		if x.ID == id {
			found = true
			continue
		}
		out = append(out, x)
	}
	if !found {
		return nil
	}
	return writeIndex(s.root, out)
}

func writeIndex(root string, list []Meta) error {
	b, _ := json.MarshalIndent(list, "", "  ")
	return writeAtomic(filepath.Join(root, "index.json"), b)
}

func (m *Manager) recordRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /v1/sessions/{id}/title", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Title string `json:"title"`
		}
		if !decode(w, r, &req) {
			return
		}
		meta, err := m.SetTitle(r.Context(), r.PathValue("id"), req.Title)
		reply(w, meta, err)
	})
}
