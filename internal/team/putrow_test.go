package team

import (
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// putRow writes a session row as it is (a test's fixture). An agentd
// session's status is not kept in the store (store.OwnStatus): use
// putLive for a row whose program status the test needs.
func putRow(db *store.Store, x store.Session) error {
	_, err := db.UpdateSession(x.ID, func(s *store.Session) { *s = x })
	return err
}

// putLive writes a session row and, for an agentd session, makes agentd
// (as the Hub reads it: Hub.Meta, Hub.metas) say its status: the fixture
// of a program that runs, with no program behind it.
func putLive(h *Hub, x store.Session) error {
	if err := putRow(h.db, x); err != nil {
		return err
	}
	if store.OwnStatus(x.Kind, x.Status) || x.Status == "" {
		return nil
	}
	h.fixMu.Lock()
	defer h.fixMu.Unlock()
	if h.fixtures == nil {
		h.fixtures = map[string]agentd.Meta{}
	}
	meta := agentd.Meta{ID: x.ID, Agent: x.Agent, Model: x.Model, Dir: x.Dir, Repo: x.Repo, Title: x.Title, Status: x.Status, Created: x.Created}
	switch x.Kind { // as agentd records the Hub's own sessions (ingest.go fromMeta)
	case store.KindSecretary:
		meta.Role = agentd.RoleSecretary
	case store.KindAdvisor:
		meta.Role = agentd.RoleAdvisor
	case store.KindSide:
		meta.SideOf = x.Parent
	}
	h.fixtures[x.ID] = meta
	return nil
}
