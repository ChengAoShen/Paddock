package client

import (
	"context"
	"errors"
	"fmt"
)

// Attacher moves agents that already run in the team hierarchy (the
// board's graph: a line dragged from one agent to another, or "Move
// under…"). The rules are agentd's (internal/team/attach.go): the parent
// may not be the agent itself or below it; a solo parent leads a new
// team; what is below the agent moves with it, and a lead's whole team
// with the lead.
type Attacher interface {
	// AttachAgent makes session work under parent.
	AttachAgent(ctx context.Context, session, parent string) error
	// DetachAgent takes session out of its team: under no one again.
	DetachAgent(ctx context.Context, session string) error
}

// CanAttach says whether agent id may be put under parent in w, and if not
// why: the pages dim the agents it may not go under.
func CanAttach(w *Workspace, id, parent string) error {
	if w == nil {
		return errors.New("no workspace")
	}
	byID := map[string]*Agent{}
	for i := range w.Agents {
		byID[w.Agents[i].ID] = &w.Agents[i]
	}
	a, p := byID[id], byID[parent]
	switch {
	case a == nil || p == nil:
		return errors.New("no such agent")
	case id == parent:
		return errors.New("an agent cannot work under itself")
	case a.Role == RoleSubagent || p.Role == RoleSubagent:
		return errors.New("sub-agents are run by their agent")
	case a.ParentID == parent && a.TaskID == p.TaskID:
		return fmt.Errorf("%s already works under %s", a.Name, p.Name)
	}
	for x, n := p, 0; x != nil && n < 256; n++ {
		if x.ParentID == id {
			return fmt.Errorf("%s works under %s", p.Name, a.Name)
		}
		if x.ParentID == "" || x.ParentID == x.ID {
			break
		}
		x = byID[x.ParentID]
	}
	return nil
}

// CanDetach says whether agent id works under another (and so can be
// taken out of its team).
func CanDetach(w *Workspace, id string) bool {
	if w == nil {
		return false
	}
	for _, a := range w.Agents {
		if a.ID == id {
			return a.ParentID != "" && a.Role != RoleSubagent
		}
	}
	return false
}

func (l *Live) AttachAgent(ctx context.Context, id, parent string) error {
	_, err := l.agentd.Op(ctx, id, "attach", map[string]any{"parent": parent})
	l.notify(Change{Kind: "workspace"})
	return err
}

func (l *Live) DetachAgent(ctx context.Context, id string) error {
	_, err := l.agentd.Op(ctx, id, "detach", map[string]any{})
	l.notify(Change{Kind: "workspace"})
	return err
}
