package agentd

// Moving a running conversation to another way of reaching its model. A
// session of a program on its own sign-in (Antigravity, say) given a
// model only the pool serves is started again through the gateway and
// resumes the same conversation, with a line in the conversation saying
// so.
//
// 0.0.22's direct sessions of Claude Code and Codex, and their moves
// between accounts, are gone (0.0.23): those two always go through the
// pool, and a session recorded as direct moves to the pool when it is
// resumed (poolNow).

import (
	"context"
	"errors"
	"slices"
	"time"

	"paddock/internal/agentcfg"
)

// EventAccountSwitch is a session moving to another way of reaching its
// model: AccountSwitch. 0.0.22's logs also have its moves between
// accounts.
const EventAccountSwitch = "account_switch"

// AccountSwitch is EventAccountSwitch's data: one line in the
// conversation.
type AccountSwitch struct {
	// From and To are the accounts' names (0.0.22); Route is "gateway"
	// when the session now goes through the gateway; Model the model it
	// runs on then.
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Route string `json:"route,omitempty"`
	Model string `json:"model,omitempty"`
	// Why: model (a model only the pool serves was chosen); 0.0.22 also
	// wrote quota, person, back and refused.
	Why    string    `json:"why"`
	Window string    `json:"window,omitempty"`
	Until  time.Time `json:"until,omitzero"`
}

// poolNow moves meta to the pool when it is a direct session of Claude
// Code or Codex recorded before 0.0.23: the same conversation goes on
// through the gateway. It reports whether it changed meta.
func poolNow(meta *Meta) bool {
	if !agentcfg.AlwaysPool(meta.Agent) || meta.Gateway || !IsLocalNode(meta.Node) {
		return false
	}
	meta.Gateway, meta.Only = true, ""
	return true
}

// errNotLive: the session stopped meanwhile.
var errNotLive = errors.New("the session is not running")

// moveSession starts session id's program again with its meta changed
// (another way to its model) and the same conversation resumed; sw is
// told in the conversation. What waited in the queue waits again.
func (m *Manager) moveSession(id string, change func(*Meta), sw AccountSwitch) error {
	s := m.get(id)
	if s == nil {
		return errNotLive
	}
	s.mu.Lock()
	queue := slices.Clone(s.queue)
	s.queue = nil
	s.mu.Unlock()
	s.stop()
	meta, err := m.store.Load(id)
	if err != nil {
		return err
	}
	change(&meta)
	meta.Allowance = nil
	if err := m.store.Save(meta); err != nil {
		return err
	}
	if _, err := m.Resume(context.Background(), id); err != nil {
		return err
	}
	ns := m.get(id)
	if ns == nil {
		return errNotLive
	}
	ns.publish(EventAccountSwitch, sw)
	for _, p := range queue {
		_ = ns.enqueue(p, false)
	}
	return nil
}

// afterTurn makes the move a turn's end called for: the program started
// again for its mode (programquirks.go), or on the model of another way
// chosen while the turn ran. Run once the turn has ended, off the turn's
// goroutine (the move stops the program).
func (s *Session) afterTurn() {
	id := s.Meta().ID
	if s.bypassAfterTurn() {
		return
	}
	s.mu.Lock()
	model := s.routeModel
	s.routeModel = ""
	if model != "" {
		s.moving = true
	}
	s.mu.Unlock()
	if model == "" {
		return
	}
	go func() {
		if err := s.m.routeTo(id, model); err != nil {
			s.m.log.Warn("moving to the model chosen", "session", id, "err", err)
			s.mu.Lock()
			s.moving = false
			s.mu.Unlock()
			s.poke()
		}
	}()
}

// routeChange says how choosing model moves session meta: "gateway" (a
// session on its program's own sign-in given a model only the pool
// serves: another vendor's model or a group), or "" (the model is taken
// in place). A session through the gateway stays there for its own
// vendor's models too. Only programs Paddock starts on the gateway
// itself, with a vendor of their own.
func routeChange(meta Meta, model string) string {
	if agentcfg.Vendor(meta.Agent) == "" || !agentcfg.LaunchWired(meta.Agent) || !IsLocalNode(meta.Node) {
		return ""
	}
	if !meta.Gateway && agentcfg.Borrowed(meta.Agent, model) {
		return "gateway"
	}
	return ""
}

// routeByModel moves the session when model is reached another way
// (routeChange): now when it is idle, when its turn ends when it is
// running. handled: the model is not set in place.
func (s *Session) routeByModel(model string) (Meta, bool, error) {
	meta := s.Meta()
	if routeChange(meta, model) == "" {
		return Meta{}, false, nil
	}
	s.mu.Lock()
	busy := s.running || s.meta.Status == StatusRunning || s.meta.Status == StatusWaiting
	if busy {
		s.routeModel = model
	}
	s.mu.Unlock()
	if busy {
		return s.Meta(), true, nil
	}
	if err := s.m.routeTo(meta.ID, model); err != nil {
		return Meta{}, true, err
	}
	m, err := s.m.Session(meta.ID)
	return m, true, err
}

// routeTo starts session id's program again on model through the
// gateway. The same conversation is resumed; a line says so.
func (m *Manager) routeTo(id, model string) error {
	s := m.get(id)
	if s == nil {
		return errNotLive
	}
	if routeChange(s.Meta(), model) == "" {
		return nil
	}
	return m.moveSession(id, func(meta *Meta) {
		meta.Gateway, meta.Only, meta.Model = true, "", model
	}, AccountSwitch{Route: "gateway", Why: "model", Model: model})
}
