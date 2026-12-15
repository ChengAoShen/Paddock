package agentd

import "fmt"

// SetBus records the set of `paddock` tools a conversation was first
// given (Meta.Bus).
func (m *Manager) SetBus(id, set string) error {
	if s := m.get(id); s != nil {
		s.mu.Lock()
		was := s.meta.Bus
		s.meta.Bus = set
		s.mu.Unlock()
		if was != set {
			s.save()
		}
		return nil
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return fmt.Errorf("no session %s", id)
	}
	if meta.Bus == set {
		return nil
	}
	meta.Bus = set
	return m.store.Save(meta)
}
